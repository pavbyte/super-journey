package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/tenancy"
	"github.com/jackc/pgx/v5"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestBYO_FullPipelineIsolationAndSwitchGuard(t *testing.T) {
	if os.Getenv("INGESTRA_LIVE") != "1" || os.Getenv("INGESTRA_BYO_LIVE") != "1" {
		t.Skip("requires INGESTRA_LIVE=1 and INGESTRA_BYO_LIVE=1; see README.md")
	}
	tenantURL := os.Getenv("BYO_DATABASE_URL")
	controlURL := os.Getenv("DATABASE_URL")
	platformURL := os.Getenv("PIPELINE_DATABASE_URL")
	brokers := os.Getenv("BYO_KAFKA_BROKERS")
	if tenantURL == "" || controlURL == "" || platformURL == "" || brokers == "" {
		t.Fatal("set BYO_DATABASE_URL, DATABASE_URL, PIPELINE_DATABASE_URL and BYO_KAFKA_BROKERS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	control, err := pgx.Connect(ctx, controlURL)
	if err != nil {
		t.Fatal("cannot connect to DATABASE_URL")
	}
	defer control.Close(context.Background())
	platform, err := pgx.Connect(ctx, platformURL)
	if err != nil {
		t.Fatal("cannot connect to PIPELINE_DATABASE_URL")
	}
	defer platform.Close(context.Background())
	var isolated bool
	if err := control.QueryRow(ctx, `SELECT to_regclass('sources') IS NULL AND to_regclass('credentials') IS NULL
		AND to_regclass('delivery_jobs') IS NULL AND to_regclass('event_index') IS NULL`).Scan(&isolated); err != nil || !isolated {
		t.Fatalf("expected control database without pipeline tables: %v", err)
	}
	if err := platform.QueryRow(ctx, `SELECT to_regclass('projects') IS NULL AND to_regclass('users') IS NULL
		AND to_regclass('tenant_infra') IS NULL AND to_regclass('sources') IS NOT NULL`).Scan(&isolated); err != nil || !isolated {
		t.Fatalf("expected pipeline database without control tables: %v", err)
	}
	tenant, err := pgx.Connect(ctx, tenantURL)
	if err != nil {
		t.Fatal("cannot connect to BYO_DATABASE_URL")
	}
	defer tenant.Close(context.Background())
	cfg := tenant.Config()
	if cfg.TLSConfig != nil {
		t.Fatal("this local development test requires BYO_DATABASE_URL with sslmode=disable")
	}
	input := tenancy.Input{
		Mode: "byo", PGHost: cfg.Host, PGPort: int(cfg.Port), PGDatabase: cfg.Database,
		PGUser: cfg.User, PGPassword: cfg.Password, KafkaBrokers: strings.Split(brokers, ","),
		TopicPrefix: "integration",
	}
	checkEmpty := func() {
		t.Helper()
		var empty bool
		err := tenant.QueryRow(ctx, `SELECT NOT EXISTS (
			SELECT 1 FROM pg_class WHERE relnamespace='public'::regnamespace)`).Scan(&empty)
		if err != nil || !empty {
			t.Fatal("BYO database must be empty until /infra/apply")
		}
	}
	checkEmpty()
	base, client, pid := liveProject(t)
	project := base + "/api/v1/projects/" + pid
	var exists bool
	if err := control.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, pid).Scan(&exists); err != nil || !exists {
		t.Fatal("DATABASE_URL does not contain the new control-plane project")
	}
	mustPost(t, client, project+"/infra/test", input)
	checkEmpty()
	if mustGet(t, client, project+"/infra")["mode"] != "platform" {
		t.Fatal("testing connectivity changed the active binding")
	}
	mustPost(t, client, project+"/infra/apply", input)
	infra := mustGet(t, client, project+"/infra")
	prefix, _ := infra["topic_prefix"].(string)
	if infra["mode"] != "byo" || infra["status"] != "ready" || !strings.HasPrefix(prefix, "integration.") || prefix == "integration." {
		t.Fatal("expected a ready BYO binding with a project-specific topic prefix")
	}

	const suffix = "integration/incident"
	const key = "synthetic-tenant-key"
	incident := env("MOCK_INCIDENT_URL", "http://127.0.0.1:18081")
	cred := mustPost(t, client, project+"/credentials", map[string]string{
		"name": "ingress", "kind": "api_key", "secret": key,
	})
	draft := map[string]any{
		"source_type": "webhook", "raw_retention": "1d",
		"webhook": map[string]any{"path_suffix": suffix, "method": "POST", "auth_kind": "api_key",
			"credential_ref": cred["id"], "response_status": 202},
		"mapping": map[string]any{
			"record_selector": "$", "entity_key": []string{"marker"},
			"fields": []map[string]any{{"path": "$.marker", "name": "marker", "type": "string", "required": true, "persist": true}},
		},
		"triggers": []map[string]any{{"id": "always", "actions": []string{"incident"}}},
		"actions": []map[string]any{{"id": "incident", "method": "POST", "url": incident + "/api/incidents",
			"proxy_ref": "direct", "timeout_seconds": 10, "max_attempts": 3,
			"body": map[string]string{"marker": "{{event.marker}}"}}},
	}
	src := mustPost(t, client, project+"/sources", map[string]any{
		"name": "byo-webhook", "source_type": "webhook", "draft": draft,
	})
	sid := src["id"].(string)
	source := project + "/sources/" + sid
	mustPost(t, client, source+"/publish", map[string]any{})
	paused := false
	t.Cleanup(func() {
		if !paused {
			mustPost(t, client, source+"/pause", map[string]any{})
		}
	})

	// A failed switch must leave the existing binding usable by all processes.
	res, err := client.Post(project+"/infra/apply", "application/json", strings.NewReader(`{"mode":"platform"}`))
	if err != nil {
		t.Fatal(err)
	}
	reason, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if (res.StatusCode != http.StatusConflict && res.StatusCode != http.StatusBadRequest) || !bytes.Contains(reason, []byte("pause active published sources")) {
		t.Fatalf("expected active-source switch refusal, got %d %s", res.StatusCode, reason)
	}
	current := mustGet(t, client, project+"/infra")
	if current["mode"] != "byo" || current["status"] != "ready" || current["topic_prefix"] != prefix {
		t.Fatal("refused switch changed the BYO binding")
	}
	payload, _ := json.Marshal(map[string]string{"marker": pid})
	req, err := http.NewRequest(http.MethodPost, webhookURL(t, client, base, pid, suffix), bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", key)
	ack, err := ingress.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer ack.Body.Close()
	var accepted struct {
		ID string `json:"event_id"`
	}
	if ack.StatusCode != http.StatusAccepted || json.NewDecoder(ack.Body).Decode(&accepted) != nil || accepted.ID == "" {
		t.Fatalf("expected webhook acknowledgement with event ID, got HTTP %d", ack.StatusCode)
	}
	waitJobStatus(t, client, base, pid, sid, "incident", "succeeded", 90*time.Second)
	var captures []struct {
		Body struct{ Marker string }
	}
	if err := json.Unmarshal(mustGetRaw(t, ingress, incident+"/_capture"), &captures); err != nil {
		t.Fatal(err)
	}
	var matches int
	for _, c := range captures {
		if c.Body.Marker == pid {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("expected one incident with this project's marker, got %d", matches)
	}

	var partition int32
	var offset int64
	err = tenant.QueryRow(ctx, `SELECT e.kafka_partition, e.kafka_offset FROM event_index e
		JOIN event_children c ON c.parent_event_id=e.event_id
		JOIN processed_events p ON p.child_id=c.child_id
		JOIN delivery_jobs j ON j.processing_id=p.processing_id AND j.event_id=e.event_id
		JOIN delivery_attempts a ON a.job_id=j.id
		WHERE e.project_id=$1 AND e.source_id=$2 AND e.event_id=$3 AND c.mapped->>'marker'=$1
		AND j.status='succeeded' AND a.http_status=201`, pid, sid, accepted.ID).Scan(&partition, &offset)
	if err != nil {
		t.Fatalf("missing tenant pipeline records for %s: %v", accepted.ID, err)
	}
	verifyRawRecord(t, input.KafkaBrokers, prefix+"raw.1d", partition, offset, pid, sid, accepted.ID)
	for _, table := range []string{"credentials", "sources", "webhook_routes", "event_index", "event_children", "processed_events", "entity_state", "delivery_jobs", "audit_logs"} {
		if err := platform.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+table+" WHERE project_id=$1)", pid).Scan(&exists); err != nil || exists {
			t.Fatalf("expected no platform %s rows for %s: present=%v err=%v", table, pid, exists, err)
		}
	}
	mustPost(t, client, source+"/pause", map[string]any{})
	paused = true
	credentialURL := project + "/credentials/" + cred["id"].(string)
	iamCall(t, client, "DELETE", credentialURL, nil, 409)
	iamCall(t, client, "DELETE", source, nil, 200)
	iamCall(t, client, "POST", source+"/resume", nil, 409)
	iamCall(t, client, "DELETE", credentialURL, nil, 200)
	if err := tenant.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sources s
		JOIN webhook_routes w ON w.source_id=s.id JOIN event_index e ON e.source_id=s.id
		WHERE s.id=$1 AND s.status='archived' AND NOT w.enabled AND e.event_id=$2)`, sid, accepted.ID).Scan(&exists); err != nil || !exists {
		t.Fatalf("archiving must stop intake without losing event history: %v", err)
	}
	mustPost(t, client, project+"/infra/apply", tenancy.Input{Mode: "platform"})
	if mustGet(t, client, project+"/infra")["mode"] != "platform" || len(asSlice(mustGet(t, client, project+"/sources")["sources"])) != 0 {
		t.Fatal("expected empty platform view after pausing and switching back")
	}
	// A positive write proves that the pipeline checked above is the one used by the API.
	platformCred := mustPost(t, client, project+"/credentials", map[string]string{
		"name": "platform-only", "kind": "api_key", "secret": "synthetic-platform-key",
	})
	if err := platform.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM credentials c JOIN audit_logs a
		ON a.project_id=c.project_id AND a.resource_id=c.id
		WHERE c.project_id=$1 AND c.id=$2 AND a.action='credential.create')`, pid, platformCred["id"]).Scan(&exists); err != nil || !exists {
		t.Fatalf("missing platform credential or audit record: %v", err)
	}
	if err := control.QueryRow(ctx, `SELECT bool_and(action LIKE 'infra.%') AND bool_or(action='infra.test')
		FROM audit_logs WHERE project_id=$1`, pid).Scan(&isolated); err != nil || !isolated {
		t.Fatalf("expected only infrastructure audit records in control: %v", err)
	}
}

// Read only the indexed record, without joining or advancing any worker group.
func verifyRawRecord(t *testing.T, brokers []string, topic string, partition int32, offset int64, pid, sid, eid string) {
	t.Helper()
	reader, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{
		topic: {partition: kgo.NewOffset().At(offset)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fetch := reader.PollRecords(ctx, 1)
	records := fetch.Records()
	if len(records) != 1 || records[0].Offset != offset {
		t.Fatalf("missing BYO Kafka record at %s/%d/%d: %v", topic, partition, offset, fetch.Errors())
	}
	var event events.Envelope
	if json.Unmarshal(records[0].Value, &event) != nil || event.ProjectID != pid || event.SourceID != sid || event.EventID != eid {
		t.Fatal("BYO Kafka record does not match the acknowledged event")
	}
}
