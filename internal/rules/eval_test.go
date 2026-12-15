package rules

import (
	"testing"

	"github.com/ingestra/ingestra/internal/sources"
)

func TestChangedToFirstSeenSuppressed(t *testing.T) {
	triggers := []sources.TriggerConfig{{
		ID: "t1", Match: "all", FireOnFirstSeen: false,
		Conditions: []sources.Condition{
			{Field: "alert_state", Op: "changed_to", Value: "firing"},
			{Field: "severity", Op: "eq", Value: "critical"},
		},
	}}
	out := EvaluateTriggers(triggers, EvalInput{
		Mapped:    map[string]any{"alert_state": "firing", "severity": "critical"},
		OldFields: map[string]any{},
		FirstSeen: true,
	})
	if out[0].Matched {
		t.Fatal("first seen should not fire changed_to by default")
	}
}

func TestChangedToTransition(t *testing.T) {
	triggers := []sources.TriggerConfig{{
		ID: "t1", Match: "all",
		Conditions: []sources.Condition{
			{Field: "alert_state", Op: "changed_to", Value: "firing"},
			{Field: "severity", Op: "eq", Value: "critical"},
		},
	}}
	out := EvaluateTriggers(triggers, EvalInput{
		Mapped:    map[string]any{"alert_state": "firing", "severity": "critical"},
		OldFields: map[string]any{"alert_state": "normal", "severity": "critical"},
		FirstSeen: false,
	})
	if !out[0].Matched {
		t.Fatalf("expected match, got %+v", out[0])
	}
}

func TestRepeatedFiringNoChange(t *testing.T) {
	triggers := []sources.TriggerConfig{{
		ID: "t1", Match: "all",
		Conditions: []sources.Condition{
			{Field: "alert_state", Op: "changed_to", Value: "firing"},
			{Field: "severity", Op: "eq", Value: "critical"},
		},
	}}
	out := EvaluateTriggers(triggers, EvalInput{
		Mapped:    map[string]any{"alert_state": "firing", "severity": "critical"},
		OldFields: map[string]any{"alert_state": "firing", "severity": "critical"},
		FirstSeen: false,
	})
	if out[0].Matched {
		t.Fatal("repeated firing should not match changed_to")
	}
}

func TestNewEntity(t *testing.T) {
	triggers := []sources.TriggerConfig{{
		ID: "t1", Match: "all",
		Conditions: []sources.Condition{{Op: "new_entity"}},
	}}
	out := EvaluateTriggers(triggers, EvalInput{FirstSeen: true, Mapped: map[string]any{"id": "1"}})
	if !out[0].Matched {
		t.Fatal("expected new_entity match")
	}
}
