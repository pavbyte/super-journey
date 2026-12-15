package polling

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/ids"
	kafkaclient "github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
)

type Poller struct {
	DB          *storage.DB
	Kafka       *kafkaclient.Client
	Box         *crypto.Box
	HTTP        *httpclient.Factory
	Log         *slog.Logger
	Owner       string
	Concurrency int
}

func (p *Poller) Run(ctx context.Context) {
	if p.Concurrency <= 0 {
		p.Concurrency = 4
	}
	if p.Owner == "" {
		p.Owner = ids.New("worker")
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	sem := make(chan struct{}, p.Concurrency)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.claimAndRun(ctx, sem)
		}
	}
}

func (p *Poller) claimAndRun(ctx context.Context, sem chan struct{}) {
	rows, err := p.DB.Pool.Query(ctx, `
		WITH cte AS (
			SELECT source_id FROM poll_schedules
			WHERE enabled=true AND next_due_at <= now()
			  AND ($3::text='' OR project_id=$3)
			  AND (lease_expires_at IS NULL OR lease_expires_at < now())
			ORDER BY next_due_at
			FOR UPDATE SKIP LOCKED
			LIMIT 10
		)
		UPDATE poll_schedules s SET
			lease_owner=$1,
			lease_token=$2,
			lease_expires_at=now() + interval '60 seconds',
			updated_at=now()
		FROM cte WHERE s.source_id=cte.source_id
		RETURNING s.source_id, s.project_id`, p.Owner, ids.New("lease"), p.Kafka.ProjectID)
	if err != nil {
		p.Log.Error("claim polls", "err", err)
		return
	}
	defer rows.Close()
	type due struct {
		SourceID, ProjectID string
	}
	var batch []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.SourceID, &d.ProjectID); err != nil {
			continue
		}
		batch = append(batch, d)
	}
	for _, d := range batch {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		go func(d due) {
			defer func() { <-sem }()
			p.execute(ctx, d.ProjectID, d.SourceID)
		}(d)
	}
}

func (p *Poller) execute(ctx context.Context, projectID, sourceID string) {
	start := time.Now().UTC()
	execID := ids.New("poll")
	src, err := p.DB.GetSource(ctx, projectID, sourceID)
	if err != nil || src.ActiveVersion == nil || src.Status != "active" {
		p.release(ctx, sourceID, false)
		return
	}
	draft, err := p.DB.GetSourceVersion(ctx, sourceID, *src.ActiveVersion)
	if err != nil {
		p.failExec(ctx, execID, projectID, sourceID, *src.ActiveVersion, start, "config", err.Error(), draft)
		p.release(ctx, sourceID, true)
		return
	}
	proxyRef := draft.ProxyRef
	result, err := p.doRequest(ctx, projectID, draft)
	finished := time.Now().UTC()
	dur := int(finished.Sub(start).Milliseconds())
	if err != nil {
		msg := err.Error()
		pe := &storage.PollExecution{
			ID: execID, ProjectID: projectID, SourceID: sourceID, ConfigVersion: *src.ActiveVersion,
			StartedAt: start, FinishedAt: &finished, Status: "failed", DurationMS: &dur, ProxyRef: &proxyRef,
			FailureCategory: strPtr("network"), ErrorMessage: &msg,
		}
		_ = p.DB.InsertPollExecution(ctx, pe)
		p.release(ctx, sourceID, true)
		return
	}
	accepted := acceptedStatus(draft, result.Status)
	if !accepted || !json.Valid(result.Body) {
		cat := "http_status"
		if !json.Valid(result.Body) {
			cat = "invalid_json"
		}
		msg := fmt.Sprintf("status=%d", result.Status)
		pe := &storage.PollExecution{
			ID: execID, ProjectID: projectID, SourceID: sourceID, ConfigVersion: *src.ActiveVersion,
			StartedAt: start, FinishedAt: &finished, Status: "failed", HTTPStatus: &result.Status,
			DurationMS: &dur, ProxyRef: &proxyRef, FailureCategory: &cat, ErrorMessage: &msg,
		}
		_ = p.DB.InsertPollExecution(ctx, pe)
		p.release(ctx, sourceID, true)
		return
	}

	eventID := ids.New("evt")
	corr := ids.New("corr")
	env := events.Envelope{
		SchemaVersion: 1, EventID: eventID, ProjectID: projectID, SourceID: sourceID,
		SourceType: "api_poll", ConfigVersion: *src.ActiveVersion, ReceivedAt: start,
		CorrelationID: corr, Metadata: map[string]any{"content_type": "application/json", "http_status": result.Status},
		Payload: result.Body,
	}
	value, _ := json.Marshal(env)
	topic := events.RawTopicForTier(draft.RawRetention)
	part, off, err := p.Kafka.Produce(ctx, topic, []byte(sourceID), value, map[string]string{
		"event_id": eventID, "correlation_id": corr,
	})
	if err != nil {
		msg := err.Error()
		pe := &storage.PollExecution{
			ID: execID, ProjectID: projectID, SourceID: sourceID, ConfigVersion: *src.ActiveVersion,
			StartedAt: start, FinishedAt: &finished, Status: "failed", HTTPStatus: &result.Status,
			DurationMS: &dur, ProxyRef: &proxyRef, FailureCategory: strPtr("broker"), ErrorMessage: &msg,
		}
		_ = p.DB.InsertPollExecution(ctx, pe)
		p.release(ctx, sourceID, true)
		return
	}
	topic = p.Kafka.Topic(topic)
	_ = p.DB.InsertEvent(ctx, &storage.EventRow{
		EventID: eventID, ProjectID: projectID, SourceID: sourceID, SourceType: "api_poll",
		ConfigVersion: *src.ActiveVersion, ReceivedAt: start, CorrelationID: corr, Status: "accepted",
		KafkaTopic: &topic, KafkaPartition: &part, KafkaOffset: &off, Metadata: mustJSON(env.Metadata),
	})
	pe := &storage.PollExecution{
		ID: execID, ProjectID: projectID, SourceID: sourceID, ConfigVersion: *src.ActiveVersion,
		StartedAt: start, FinishedAt: &finished, Status: "succeeded", HTTPStatus: &result.Status,
		DurationMS: &dur, ProxyRef: &proxyRef, EventID: &eventID,
	}
	_ = p.DB.InsertPollExecution(ctx, pe)
	p.release(ctx, sourceID, true)
}

type httpResult struct {
	Status int
	Body   []byte
}

func (p *Poller) doRequest(ctx context.Context, projectID string, draft *sources.Draft) (*httpResult, error) {
	req, err := httpclient.NewPollRequest(ctx, draft, httpclient.ProjectCredentials(ctx, p.DB, p.Box, projectID))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(draft.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	var pc *httpclient.ProxyConfig
	if draft.ProxyRef != "" && draft.ProxyRef != "direct" {
		proxy, err := p.DB.GetProxy(ctx, projectID, draft.ProxyRef)
		if err != nil || !proxy.Enabled {
			return nil, fmt.Errorf("proxy unavailable")
		}
		pc = &httpclient.ProxyConfig{ID: proxy.ID, Version: proxy.Version, Kind: proxy.Kind, Host: proxy.Host, Port: proxy.Port}
		if proxy.CredentialID != nil {
			ct, nonce, _, _, err := p.DB.GetCredentialSecret(ctx, projectID, *proxy.CredentialID)
			if err == nil {
				if plain, err := p.Box.Decrypt(ct, nonce); err == nil {
					var basic struct{ Username, Password string }
					if json.Unmarshal(plain, &basic) == nil && basic.Username != "" {
						pc.User, pc.Pass = basic.Username, basic.Password
					}
				}
			}
		}
	}
	client, err := p.HTTP.Client(pc, timeout)
	if err != nil {
		return nil, err
	}
	resp, err := httpclient.DoPoll(client, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return &httpResult{Status: resp.StatusCode, Body: body}, nil
}

func (p *Poller) release(ctx context.Context, sourceID string, advance bool) {
	if advance {
		// Use the current published interval, even if it changed mid-request.
		// Advance to the next scheduled tick, skipping missed polls.
		_, err := p.DB.Pool.Exec(ctx, `
			UPDATE poll_schedules SET next_due_at=
				date_bin(make_interval(secs => interval_sec), now(), next_due_at)
				+ make_interval(secs => interval_sec),
				lease_owner=NULL, lease_token=NULL, lease_expires_at=NULL, updated_at=now()
			WHERE source_id=$1`, sourceID)
		if err != nil {
			p.Log.Error("advance poll schedule", "source", sourceID, "err", err)
		}
		return
	}
	_, _ = p.DB.Pool.Exec(ctx, `
		UPDATE poll_schedules SET lease_owner=NULL, lease_token=NULL, lease_expires_at=NULL, updated_at=now()
		WHERE source_id=$1`, sourceID)
}

func (p *Poller) failExec(ctx context.Context, id, projectID, sourceID string, ver int, start time.Time, cat, msg string, draft *sources.Draft) {
	finished := time.Now().UTC()
	dur := int(finished.Sub(start).Milliseconds())
	var proxy *string
	if draft != nil {
		proxy = &draft.ProxyRef
	}
	_ = p.DB.InsertPollExecution(ctx, &storage.PollExecution{
		ID: id, ProjectID: projectID, SourceID: sourceID, ConfigVersion: ver,
		StartedAt: start, FinishedAt: &finished, Status: "failed", DurationMS: &dur,
		ProxyRef: proxy, FailureCategory: &cat, ErrorMessage: &msg,
	})
}

func acceptedStatus(d *sources.Draft, status int) bool {
	if len(d.AcceptedStatus) == 0 {
		return status >= 200 && status < 300
	}
	for _, s := range d.AcceptedStatus {
		if s == status {
			return true
		}
	}
	return false
}

func strPtr(s string) *string { return &s }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
