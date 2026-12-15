package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/ids"
)

// Capture session: stores a pasted/imported sample without triggering actions.
func (s *Server) handleCreateCapture(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	var body struct {
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Payload) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "payload required", nil)
		return
	}
	if !json.Valid(body.Payload) {
		writeError(w, http.StatusBadRequest, "invalid_json", "payload must be JSON", nil)
		return
	}
	id := ids.New("smp")
	_, err := s.db.Pool.Exec(r.Context(), `
		INSERT INTO sample_payloads (id, project_id, source_id, payload, metadata, expires_at)
		VALUES ($1,$2,$3,$4,$5,now() + interval '1 hour')`,
		id, pid, sid, body.Payload, mustJSON(map[string]any{"source": "capture", "user_id": u.ID}))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "source.capture", "source", sid, map[string]string{"sample_id": id})
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         id,
		"expires_at": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		"side_effects": false,
	})
}

func (s *Server) handleListSamples(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	rows, err := s.db.Pool.Query(r.Context(), `
		SELECT id, payload, metadata, expires_at, created_at
		FROM sample_payloads
		WHERE project_id=$1 AND source_id=$2 AND expires_at > now()
		ORDER BY created_at DESC LIMIT 20`, pid, sid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	defer rows.Close()
	type sample struct {
		ID        string          `json:"id"`
		Payload   json.RawMessage `json:"payload"`
		Metadata  json.RawMessage `json:"metadata"`
		ExpiresAt time.Time       `json:"expires_at"`
		CreatedAt time.Time       `json:"created_at"`
	}
	var out []sample
	for rows.Next() {
		var s sample
		if err := rows.Scan(&s.ID, &s.Payload, &s.Metadata, &s.ExpiresAt, &s.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
			return
		}
		out = append(out, s)
	}
	writeJSON(w, http.StatusOK, map[string]any{"samples": out})
}
