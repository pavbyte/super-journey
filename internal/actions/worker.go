package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"sync"
	"time"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Worker struct {
	DB          *storage.DB
	Box         *crypto.Box
	HTTP        *httpclient.Factory
	Log         *slog.Logger
	Owner       string
	Concurrency int
}

func (w *Worker) Run(ctx context.Context, consumer *kafka.Client) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.deliver(ctx, consumer.ProjectID)
	}()
	consumer.Consume(ctx, w.Log, func(ctx context.Context, rec *kgo.Record) error {
		return w.receive(ctx, consumer, rec)
	})
	cancel()
	<-done
}

func (w *Worker) receive(ctx context.Context, consumer *kafka.Client, rec *kgo.Record) error {
	var cmd events.ActionCommand
	if json.Unmarshal(rec.Value, &cmd) != nil || cmd.SchemaVersion != 1 ||
		cmd.JobID == "" || !consumer.Accepts(cmd.ProjectID) {
		return nil
	}
	return w.DB.ReceiveAction(ctx, storage.ActionRef{ProjectID: cmd.ProjectID, JobID: cmd.JobID})
}

func (w *Worker) deliver(ctx context.Context, projectID string) {
	if w.Concurrency <= 0 {
		w.Concurrency = 8
	}
	if w.Owner == "" {
		w.Owner = ids.New("deliver")
	}
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	sem := make(chan struct{}, w.Concurrency)
	var workers sync.WaitGroup
	defer workers.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			free := cap(sem) - len(sem)
			if free == 0 {
				continue
			}
			jobs, err := w.DB.ClaimJobs(ctx, projectID, w.Owner, free, 60*time.Second)
			if err != nil {
				w.Log.Error("claim jobs", "err", err)
				continue
			}
			for _, job := range jobs {
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				workers.Add(1)
				go func(job storage.DeliveryJob) {
					defer workers.Done()
					defer func() { <-sem }()
					w.execute(ctx, job)
				}(job)
			}
		}
	}
}

func (w *Worker) execute(ctx context.Context, job storage.DeliveryJob) {
	start := time.Now().UTC()
	var input struct {
		Action  sources.ActionConfig `json:"action"`
		Event   map[string]any       `json:"event"`
		Trigger string               `json:"trigger"`
	}
	if err := json.Unmarshal(job.Input, &input); err != nil {
		msg := err.Error()
		_ = w.finishAttempt(ctx, job, start, "failed", nil, nil, strPtr("invalid_input"), &msg, nil)
		_ = w.DB.CompleteJob(ctx, job, "dead_letter", strPtr("invalid_input"))
		return
	}
	idem := job.ProcessingID + ":" + job.BindingOrActionID
	method, rawURL, headers, body, err := RenderAction(input.Action, input.Event, idem)
	if err != nil {
		msg := err.Error()
		_ = w.finishAttempt(ctx, job, start, "failed", nil, &input.Action.ProxyRef, strPtr("render"), &msg, nil)
		_ = w.DB.CompleteJob(ctx, job, "dead_letter", strPtr("render"))
		return
	}
	timeout := time.Duration(input.Action.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	var pc *httpclient.ProxyConfig
	proxyRef := input.Action.ProxyRef
	if proxyRef != "" && proxyRef != "direct" {
		proxy, err := w.DB.GetProxy(ctx, job.ProjectID, proxyRef)
		if err != nil || !proxy.Enabled {
			msg := "proxy unavailable"
			_ = w.finishAttempt(ctx, job, start, "failed", nil, &proxyRef, strPtr("proxy"), &msg, nil)
			w.scheduleRetryOrFail(ctx, job, "proxy")
			return
		}
		pc = &httpclient.ProxyConfig{ID: proxy.ID, Version: proxy.Version, Kind: proxy.Kind, Host: proxy.Host, Port: proxy.Port}
		if proxy.CredentialID != nil {
			if ct, nonce, _, _, err := w.DB.GetCredentialSecret(ctx, job.ProjectID, *proxy.CredentialID); err == nil {
				if plain, err := w.Box.Decrypt(ct, nonce); err == nil {
					var basic struct{ Username, Password string }
					if json.Unmarshal(plain, &basic) == nil {
						pc.User, pc.Pass = basic.Username, basic.Password
					}
				}
			}
		}
	}
	client, err := w.HTTP.Client(pc, timeout)
	if err != nil {
		msg := err.Error()
		_ = w.finishAttempt(ctx, job, start, "failed", nil, &proxyRef, strPtr("client"), &msg, nil)
		w.scheduleRetryOrFail(ctx, job, "client")
		return
	}
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		msg := err.Error()
		_ = w.finishAttempt(ctx, job, start, "failed", nil, &proxyRef, strPtr("request"), &msg, nil)
		_ = w.DB.CompleteJob(ctx, job, "dead_letter", strPtr("request"))
		return
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resolve := httpclient.ProjectCredentials(ctx, w.DB, w.Box, job.ProjectID)
	if err = resolve.ApplyHeaderRefs(req, input.Action.Headers); err == nil {
		err = resolve.ApplyAuth(req, &sources.AuthRef{CredentialRef: input.Action.CredentialRef})
	}
	if err != nil {
		msg := err.Error()
		_ = w.finishAttempt(ctx, job, start, "failed", nil, &proxyRef, strPtr("credential"), &msg, nil)
		w.scheduleRetryOrFail(ctx, job, "credential")
		return
	}
	resp, err := client.Do(req)
	finished := time.Now().UTC()
	dur := int(finished.Sub(start).Milliseconds())
	if err != nil {
		msg := err.Error()
		_ = w.finishAttempt(ctx, job, start, "failed", nil, &proxyRef, strPtr("network"), &msg, &dur)
		w.scheduleRetryOrFail(ctx, job, "network")
		return
	}
	defer resp.Body.Close()
	snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	snippet := string(snippetBytes)
	success := isSuccess(input.Action, resp.StatusCode)
	if success {
		_ = w.finishAttempt(ctx, job, start, "succeeded", &resp.StatusCode, &proxyRef, nil, nil, &dur)
		_ = w.DB.CompleteJob(ctx, job, "succeeded", nil)
		return
	}
	cat := "http_status"
	retryable := resp.StatusCode == 408 || resp.StatusCode == 429 || resp.StatusCode >= 500
	msg := "http " + http.StatusText(resp.StatusCode)
	_ = w.finishAttempt(ctx, job, start, "failed", &resp.StatusCode, &proxyRef, &cat, &msg, &dur)
	_ = snippet
	if retryable {
		w.scheduleRetryOrFail(ctx, job, cat)
		return
	}
	_ = w.DB.CompleteJob(ctx, job, "failed", &cat)
}

func (w *Worker) finishAttempt(ctx context.Context, job storage.DeliveryJob, start time.Time, status string, httpStatus *int, proxyRef *string, failure, msg *string, dur *int) error {
	finished := time.Now().UTC()
	if dur == nil {
		d := int(finished.Sub(start).Milliseconds())
		dur = &d
	}
	return w.DB.InsertAttempt(ctx, &storage.DeliveryAttempt{
		JobID: job.ID, AttemptNumber: job.AttemptCount, StartedAt: start, FinishedAt: &finished,
		Status: status, HTTPStatus: httpStatus, ProxyRef: proxyRef, DurationMS: dur,
		FailureCategory: failure, ErrorMessage: msg,
	})
}

func (w *Worker) scheduleRetryOrFail(ctx context.Context, job storage.DeliveryJob, category string) {
	if job.AttemptCount >= job.MaxAttempts {
		_ = w.DB.CompleteJob(ctx, job, "dead_letter", &category)
		return
	}
	backoff := time.Duration(math.Pow(2, float64(job.AttemptCount))) * time.Second
	jitter := time.Duration(rand.Intn(500)) * time.Millisecond
	_ = w.DB.RetryJob(ctx, job, backoff+jitter, category)
}

func isSuccess(a sources.ActionConfig, status int) bool {
	if len(a.SuccessStatuses) == 0 {
		return status >= 200 && status < 300
	}
	for _, s := range a.SuccessStatuses {
		if s == status {
			return true
		}
	}
	return false
}

func strPtr(s string) *string { return &s }
