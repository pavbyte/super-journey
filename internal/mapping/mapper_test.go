package mapping

import (
	"testing"

	"github.com/ingestra/ingestra/internal/sources"
)

func TestApplyArraySelector(t *testing.T) {
	payload := []byte(`{
		"status":"success",
		"data":{"alerts":[
			{"id":"A-101","state":"firing","labels":{"severity":"critical","service":"payments"},"value":"95.2"},
			{"id":"A-102","state":"normal","labels":{"severity":"warning","service":"orders"},"value":"75.0"}
		]}
	}`)
	cfg := &sources.MappingConfig{
		RecordSelector: "$.data.alerts[*]",
		EntityKey:      []string{"alert_id"},
		Fields: []sources.FieldMapping{
			{Path: "$.id", Name: "alert_id", Type: "string", Required: true, Persist: true},
			{Path: "$.state", Name: "alert_state", Type: "string", Required: true, Persist: true},
			{Path: "$.labels.severity", Name: "severity", Type: "string"},
			{Path: "$.labels.service", Name: "service", Type: "string"},
			{Path: "$.value", Name: "metric_value", Type: "number"},
		},
	}
	res, err := Apply(payload, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(res.Records))
	}
	if res.Records[0]["alert_id"] != "A-101" {
		t.Fatalf("unexpected id: %v", res.Records[0]["alert_id"])
	}
	if res.Records[0]["severity"] != "critical" {
		t.Fatalf("unexpected severity: %v", res.Records[0]["severity"])
	}
	ek, err := EntityKeyValue(res.Records[0], cfg.EntityKey)
	if err != nil || ek == "" {
		t.Fatalf("entity key: %v %v", ek, err)
	}
}

func TestRequiredMissing(t *testing.T) {
	payload := []byte(`{"data":{"alerts":[{"state":"firing"}]}}`)
	cfg := &sources.MappingConfig{
		RecordSelector: "$.data.alerts[*]",
		EntityKey:      []string{"alert_id"},
		Fields: []sources.FieldMapping{
			{Path: "$.id", Name: "alert_id", Type: "string", Required: true},
			{Path: "$.state", Name: "alert_state", Type: "string", Required: true},
		},
	}
	res, err := Apply(payload, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("expected mapping error, got %+v records=%d", res.Errors, len(res.Records))
	}
}

func TestDuplicateNamesRejected(t *testing.T) {
	cfg := &sources.MappingConfig{
		RecordSelector: "$",
		EntityKey:      []string{"a"},
		Fields: []sources.FieldMapping{
			{Path: "$.a", Name: "a", Type: "string"},
			{Path: "$.b", Name: "a", Type: "string"},
		},
	}
	_, err := Apply([]byte(`{"a":1,"b":2}`), cfg)
	if err == nil {
		t.Fatal("expected duplicate name error")
	}
}
