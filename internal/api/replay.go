package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/mapping"
	"github.com/ingestra/ingestra/internal/rules"
	"github.com/ingestra/ingestra/internal/sources"
)

// Isolated replay preview: no live state mutation and no HTTP side effects.
func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	eid := chi.URLParam(r, "eventID")
	var body struct {
		Mode string `json:"mode"` // original | latest
	}
	_ = decodeJSON(r, &body)
	if body.Mode == "" {
		body.Mode = "original"
	}

	ev, err := s.db.GetEvent(r.Context(), pid, eid)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found", nil)
		return
	}
	if ev.KafkaTopic == nil || ev.KafkaOffset == nil || ev.KafkaPartition == nil {
		writeError(w, http.StatusGone, "raw_unavailable", "raw locator missing or expired", nil)
		return
	}

	var draft *sources.Draft
	if body.Mode == "latest" {
		src, err := s.db.GetSource(r.Context(), pid, ev.SourceID)
		if err != nil || src.ActiveVersion == nil {
			writeError(w, http.StatusBadRequest, "no_active_version", "latest config unavailable", nil)
			return
		}
		draft, err = s.db.GetSourceVersion(r.Context(), ev.SourceID, *src.ActiveVersion)
		if err != nil {
			writeError(w, http.StatusBadRequest, "config_error", err.Error(), nil)
			return
		}
	} else {
		draft, err = s.db.GetSourceVersion(r.Context(), ev.SourceID, ev.ConfigVersion)
		if err != nil {
			writeError(w, http.StatusBadRequest, "config_error", err.Error(), nil)
			return
		}
	}

	// Prefer stored sample / children mapped preview; raw Kafka fetch is best-effort.
	children, _ := s.db.ListChildren(r.Context(), eid)
	var payload json.RawMessage
	_ = s.db.Pool.QueryRow(r.Context(), `
		SELECT payload FROM sample_payloads
		WHERE project_id=$1 AND source_id=$2 AND expires_at > now()
		ORDER BY created_at DESC LIMIT 1`, pid, ev.SourceID).Scan(&payload)

	result := map[string]any{
		"mode":            body.Mode,
		"side_effects":    false,
		"event_id":        eid,
		"config_version":  draft,
		"kafka_locator": map[string]any{
			"topic": *ev.KafkaTopic, "partition": *ev.KafkaPartition, "offset": *ev.KafkaOffset,
		},
		"children_existing": children,
		"note":              "Default replay is isolated preview only; no destinations or actions are executed.",
	}

	if draft.Mapping != nil && len(payload) > 0 {
		mapped, err := mapping.Apply(payload, draft.Mapping)
		if err != nil {
			result["mapping_error"] = err.Error()
		} else {
			result["mapping_preview"] = mapped
			if len(mapped.Records) > 0 && len(draft.Triggers) > 0 {
				trig := rules.EvaluateTriggers(draft.Triggers, rules.EvalInput{
					Mapped: mapped.Records[0], OldFields: map[string]any{}, FirstSeen: false,
				})
				result["trigger_preview"] = trig
			}
		}
	}

	s.db.Audit(r.Context(), pid, u.ID, "event.replay_preview", "event", eid, map[string]any{"mode": body.Mode})
	writeJSON(w, http.StatusOK, result)
}
