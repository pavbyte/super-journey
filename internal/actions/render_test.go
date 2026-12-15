package actions

import (
	"encoding/json"
	"testing"

	"github.com/ingestra/ingestra/internal/sources"
)

func TestRenderPreservesTypes(t *testing.T) {
	action := sources.ActionConfig{
		Method: "POST",
		URL:    "https://incident.example.com/api/incidents",
		Body: map[string]any{
			"alert_id": "{{event.alert_id}}",
			"state":    "{{event.alert_state}}",
			"note":     "alert {{event.alert_id}} is {{event.alert_state}}",
		},
		IdempotencyHeader: "Idempotency-Key",
	}
	method, url, headers, body, err := RenderAction(action, map[string]any{
		"alert_id":    "A-101",
		"alert_state": "firing",
	}, "idem-1")
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" {
		t.Fatal(method)
	}
	if url != "https://incident.example.com/api/incidents" {
		t.Fatal(url)
	}
	if headers["Idempotency-Key"] != "idem-1" {
		t.Fatal(headers)
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["alert_id"] != "A-101" {
		t.Fatalf("%v", parsed)
	}
	if parsed["note"] != "alert A-101 is firing" {
		t.Fatalf("note=%v", parsed["note"])
	}
}

func TestRejectCredentialsInURL(t *testing.T) {
	_, _, _, _, err := RenderAction(sources.ActionConfig{
		URL: "https://user:pass@evil.example.com/x",
	}, map[string]any{}, "")
	if err == nil {
		t.Fatal("expected error")
	}
}
