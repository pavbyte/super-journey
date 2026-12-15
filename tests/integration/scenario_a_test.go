package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"
)

func liveAdmin(t *testing.T) (string, *http.Client) {
	t.Helper()
	if os.Getenv("INGESTRA_LIVE") != "1" {
		t.Skip("set INGESTRA_LIVE=1 to run against disposable services")
	}
	base := strings.TrimRight(env("INGESTRA_BASE_URL", "http://127.0.0.1:8080"), "/")
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 75 * time.Second}
	mustPost(t, client, base+"/api/v1/auth/login", map[string]string{
		"email": env("BOOTSTRAP_ADMIN_USER", "admin"), "password": env("BOOTSTRAP_ADMIN_PASSWORD", "changeme-local-only"),
	})
	return base, client
}

func liveProject(t *testing.T) (string, *http.Client, string) {
	t.Helper()
	base, client := liveAdmin(t)
	project := mustPost(t, client, base+"/api/v1/projects", map[string]string{
		"name": fmt.Sprintf("integration-%d", time.Now().UnixNano()),
	})
	id, _ := project["id"].(string)
	if id == "" {
		t.Fatal("missing project id")
	}
	t.Logf("created disposable project %s", id)
	return base, client, id
}

func TestScenarioA_PollTriggerTwoActions(t *testing.T) {
	base, client, projectID := liveProject(t)
	alerts := env("MOCK_ALERTS_URL", "http://127.0.0.1:18080")
	proxyHost := env("MOCK_PROXY_HOST", "127.0.0.1")
	proxyPort := 18888

	// reset mocks
	mustPost(t, client, alerts+"/control/state", map[string]string{"state": "normal"})
	mustPost(t, client, "http://127.0.0.1:18082/control/fail", map[string]int{"count": 1})

	proxy := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/proxies", map[string]any{
		"name": fmt.Sprintf("internal-proxy-%d", time.Now().UnixNano()),
		"kind": "http", "host": proxyHost, "port": proxyPort,
	})
	proxyID := proxy["id"].(string)

	credInc := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/credentials", map[string]any{
		"name": fmt.Sprintf("cred-incident-%d", time.Now().UnixNano()), "kind": "bearer", "secret": "synthetic-incident",
	})
	credNotify := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/credentials", map[string]any{
		"name": fmt.Sprintf("cred-notify-%d", time.Now().UnixNano()), "kind": "bearer", "secret": "synthetic-notify",
	})
	_ = credInc
	_ = credNotify

	draft := map[string]any{
		"source_type": "api_poll", "method": "GET", "url": alerts + "/alerts",
		"proxy_ref": proxyID, "interval_sec": 5, "timeout_sec": 10, "raw_retention": "7d",
		"mapping": map[string]any{
			"record_selector": "$.data.alerts[*]",
			"entity_key":      []string{"alert_id"},
			"fields": []map[string]any{
				{"path": "$.id", "name": "alert_id", "type": "string", "required": true, "persist": true},
				{"path": "$.state", "name": "alert_state", "type": "string", "required": true, "persist": true},
				{"path": "$.labels.severity", "name": "severity", "type": "string"},
				{"path": "$.labels.service", "name": "service", "type": "string"},
			},
		},
		"triggers": []map[string]any{{
			"id": "trg_critical_firing", "name": "critical firing", "match": "all",
			"conditions": []map[string]any{
				{"field": "alert_state", "op": "changed_to", "value": "firing"},
				{"field": "severity", "op": "eq", "value": "critical"},
			},
			"fire_on_first_seen": false, "actions": []string{"act_incident", "act_notification"},
		}},
		"actions": []map[string]any{
			{
				"id": "act_incident", "name": "incident", "method": "POST",
				"url": "http://127.0.0.1:18081/api/incidents", "proxy_ref": proxyID,
				"body":            map[string]any{"alert_id": "{{event.alert_id}}", "state": "{{event.alert_state}}"},
				"timeout_seconds": 10, "max_attempts": 3, "idempotency_header": "Idempotency-Key",
			},
			{
				"id": "act_notification", "name": "notify", "method": "POST",
				"url": "http://127.0.0.1:18082/api/send", "proxy_ref": "direct",
				"body":            map[string]any{"service": "{{event.service}}", "severity": "{{event.severity}}"},
				"timeout_seconds": 10, "max_attempts": 5,
			},
		},
	}

	src := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources", map[string]any{
		"name": fmt.Sprintf("alerts-%d", time.Now().UnixNano()), "source_type": "api_poll", "draft": draft,
	})
	sourceID := src["id"].(string)

	// Manual test must not create jobs
	jobsBefore := countJobs(t, client, base, projectID)
	testRes := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+sourceID+"/test", map[string]any{})
	if int(testRes["status"].(float64)) != 200 {
		t.Fatalf("test status: %v", testRes["status"])
	}
	time.Sleep(2 * time.Second)
	if countJobs(t, client, base, projectID) != jobsBefore {
		t.Fatal("manual test created delivery jobs")
	}

	mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+sourceID+"/publish", map[string]any{})
	t.Cleanup(func() {
		mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+sourceID+"/pause", map[string]any{})
	})

	// wait for first poll with normal (establishes state, no fire)
	waitForPoll(t, client, base, projectID, sourceID, 45*time.Second)

	mustPost(t, client, alerts+"/control/state", map[string]string{"state": "firing"})
	deadline := time.Now().Add(60 * time.Second)
	var incidentJobs, notifyJobs int
	for time.Now().Before(deadline) {
		incidentJobs, notifyJobs = countActionJobs(t, client, base, projectID, sourceID)
		if incidentJobs >= 1 && notifyJobs >= 1 {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if incidentJobs != 1 || notifyJobs != 1 {
		t.Fatalf("expected exactly one job per action, got incident=%d notify=%d", incidentJobs, notifyJobs)
	}

	// repeated firing should not create more
	mustPost(t, client, alerts+"/control/state", map[string]string{"state": "firing"})
	time.Sleep(12 * time.Second)
	incidentJobs2, notifyJobs2 := countActionJobs(t, client, base, projectID, sourceID)
	if incidentJobs2 != 1 || notifyJobs2 != 1 {
		t.Fatalf("repeated firing created extra jobs: incident=%d notify=%d", incidentJobs2, notifyJobs2)
	}

	// proxy should have seen incident traffic; notification is direct
	proxyCapture := mustGetRaw(t, client, "http://127.0.0.1:18888/_capture")
	if !bytes.Contains(proxyCapture, []byte("18081")) && !bytes.Contains(proxyCapture, []byte("/api/incidents")) {
		t.Fatalf("expected proxy to observe incident requests, got %s", proxyCapture)
	}

	// wait for notify retry success after initial 503
	waitJobStatus(t, client, base, projectID, sourceID, "act_notification", "succeeded", 60*time.Second)
	waitJobStatus(t, client, base, projectID, sourceID, "act_incident", "succeeded", 30*time.Second)

	mustPost(t, client, alerts+"/control/state", map[string]string{"state": "resolved"})
	time.Sleep(10 * time.Second)
	incidentJobs3, notifyJobs3 := countActionJobs(t, client, base, projectID, sourceID)
	if incidentJobs3 != 1 || notifyJobs3 != 1 {
		t.Fatalf("resolution should not fire this trigger: incident=%d notify=%d", incidentJobs3, notifyJobs3)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func mustPost(t *testing.T, client *http.Client, url string, body any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := client.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		t.Fatalf("POST %s -> %d %s", url, resp.StatusCode, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func mustGet(t *testing.T, client *http.Client, url string) map[string]any {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		t.Fatalf("GET %s -> %d %s", url, resp.StatusCode, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func mustGetRaw(t *testing.T, client *http.Client, url string) []byte {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return raw
}

func countJobs(t *testing.T, client *http.Client, base, projectID string) int {
	t.Helper()
	out := mustGet(t, client, base+"/api/v1/projects/"+projectID+"/delivery-jobs")
	return len(asSlice(out["jobs"]))
}

func countActionJobs(t *testing.T, client *http.Client, base, projectID, sourceID string) (incident, notify int) {
	t.Helper()
	out := mustGet(t, client, base+"/api/v1/projects/"+projectID+"/delivery-jobs")
	for _, j := range asSlice(out["jobs"]) {
		m := j.(map[string]any)
		if m["source_id"] != sourceID {
			continue
		}
		switch m["binding_or_action_id"] {
		case "act_incident":
			incident++
		case "act_notification":
			notify++
		}
	}
	return
}

func asSlice(v any) []any {
	if v == nil {
		return nil
	}
	out, _ := v.([]any)
	return out
}

func waitForPoll(t *testing.T, client *http.Client, base, projectID, sourceID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		out := mustGet(t, client, base+"/api/v1/projects/"+projectID+"/poll-executions")
		for _, e := range asSlice(out["executions"]) {
			m := e.(map[string]any)
			if m["source_id"] == sourceID && m["status"] == "succeeded" {
				// Poll completion only confirms ingress. Wait for the separate
				// processor to map the baseline before changing the upstream.
				if id, _ := m["event_id"].(string); id != "" {
					event := mustGet(t, client, base+"/api/v1/projects/"+projectID+"/events/"+id)
					if len(asSlice(event["children"])) == 2 {
						return
					}
				}
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("timed out waiting for both mapped alerts from the baseline poll")
}

func waitJobStatus(t *testing.T, client *http.Client, base, projectID, sourceID, action, status string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		out := mustGet(t, client, base+"/api/v1/projects/"+projectID+"/delivery-jobs")
		for _, j := range asSlice(out["jobs"]) {
			m := j.(map[string]any)
			if m["source_id"] == sourceID && m["binding_or_action_id"] == action && m["status"] == status {
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("timed out waiting for %s=%s", action, status)
}
