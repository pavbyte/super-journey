package integration_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func webhookURL(t *testing.T, client *http.Client, base, projectID, suffix string) string {
	t.Helper()
	infra := mustGet(t, client, base+"/api/v1/projects/"+projectID+"/infra")
	root, _ := infra["webhook_base_url"].(string)
	u, err := url.Parse(root)
	if err != nil || u.Host == "" || strings.TrimRight(u.Path, "/") != "/webhooks/"+projectID {
		t.Fatalf("invalid webhook_base_url for project %s", projectID)
	}
	return strings.TrimRight(root, "/") + "/" + suffix
}

// Keep the control-plane login cookie off ingress requests, even on localhost.
var ingress = &http.Client{Timeout: 20 * time.Second}

func TestWebhook_AckOnlyAfterKafkaAndAuth(t *testing.T) {
	base, client, projectID := liveProject(t)

	secret := "synthetic-webhook-key"
	cred := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/credentials", map[string]any{
		"name": fmt.Sprintf("wh-cred-%d", time.Now().UnixNano()), "kind": "api_key", "secret": secret,
	})
	path := fmt.Sprintf("demo/delivery-%d", time.Now().UnixNano())
	endpoint := webhookURL(t, client, base, projectID, path)
	draft := map[string]any{
		"source_type": "webhook", "raw_retention": "7d",
		"webhook": map[string]any{
			"path_suffix": path, "method": "POST", "auth_kind": "api_key",
			"credential_ref": cred["id"], "response_status": 202, "max_body_bytes": 1048576,
		},
		"mapping": map[string]any{
			"record_selector": "$",
			"entity_key":      []string{"message_id"},
			"fields": []map[string]any{
				{"path": "$.messageId", "name": "message_id", "type": "string", "required": true},
				{"path": "$.status", "name": "status", "type": "string", "required": true},
				{"path": "$.errorCode", "name": "error_code", "type": "string"},
			},
		},
		"triggers": []map[string]any{},
		"actions":  []map[string]any{},
	}
	src := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources", map[string]any{
		"name": fmt.Sprintf("webhook-%d", time.Now().UnixNano()), "source_type": "webhook", "draft": draft,
	})
	sourceID := src["id"].(string)
	mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+sourceID+"/publish", map[string]any{})

	payload := []byte(`{"messageId":"MSG-DEMO-001","status":"FAILED","timestamp":"2026-12-12T00:00:00Z","errorCode":"DEMO_TIMEOUT","recipient":"REDACTED"}`)

	// unauthorized
	resp, err := ingress.Post(endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// malformed JSON
	req, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader([]byte(`{bad`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", secret)
	resp, err = ingress.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 malformed, got %d", resp.StatusCode)
	}

	// oversized
	big := bytes.Repeat([]byte("a"), 2<<20)
	body := append([]byte(`{"x":"`), append(big, []byte(`"}`)...)...)
	req, _ = http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", secret)
	resp, err = ingress.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d %s", resp.StatusCode, raw)
	}

	// capture must not create jobs
	jobsBefore := countJobs(t, client, base, projectID)
	mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+sourceID+"/capture", map[string]any{
		"payload": json.RawMessage(payload),
	})
	time.Sleep(1 * time.Second)
	if countJobs(t, client, base, projectID) != jobsBefore {
		t.Fatal("capture created delivery jobs")
	}

	// valid ingest
	req, _ = http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", secret)
	resp, err = ingress.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d %s", resp.StatusCode, raw)
	}
	var ack map[string]any
	_ = json.Unmarshal(raw, &ack)
	if ack["event_id"] == nil || ack["event_id"] == "" {
		t.Fatalf("missing event_id in ack: %s", raw)
	}

	// pause rejects with 503
	mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+sourceID+"/pause", map[string]any{})
	req, _ = http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", secret)
	resp, err = ingress.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when paused, got %d", resp.StatusCode)
	}
}

func TestWebhook_HMACAuth(t *testing.T) {
	base, client, projectID := liveProject(t)

	secret := "hmac-secret-demo"
	cred := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/credentials", map[string]any{
		"name": fmt.Sprintf("hmac-%d", time.Now().UnixNano()), "kind": "api_key", "secret": secret,
	})
	path := fmt.Sprintf("hmac/%d", time.Now().UnixNano())
	draft := map[string]any{
		"source_type": "webhook", "raw_retention": "3d",
		"webhook": map[string]any{
			"path_suffix": path, "method": "POST", "auth_kind": "hmac_sha256",
			"credential_ref": cred["id"], "response_status": 200,
		},
	}
	src := mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources", map[string]any{
		"name": fmt.Sprintf("hmac-src-%d", time.Now().UnixNano()), "source_type": "webhook", "draft": draft,
	})
	mustPost(t, client, base+"/api/v1/projects/"+projectID+"/sources/"+src["id"].(string)+"/publish", map[string]any{})

	payload := []byte(`{"ok":true}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))
	endpoint := webhookURL(t, client, base, projectID, path)
	req, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", "sha256="+sig)
	resp, err := ingress.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d %s", resp.StatusCode, b)
	}
}
