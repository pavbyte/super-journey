package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/ids"
)

func (s *Server) handleListConnections(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	rows, err := s.db.Pool.Query(r.Context(), `
		SELECT id, project_id, name, kind, config, credential_id, enabled, created_at
		FROM connections WHERE project_id=$1 ORDER BY name`, pid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	defer rows.Close()
	type conn struct {
		ID           string          `json:"id"`
		ProjectID    string          `json:"project_id"`
		Name         string          `json:"name"`
		Kind         string          `json:"kind"`
		Config       json.RawMessage `json:"config"`
		CredentialID *string         `json:"credential_id,omitempty"`
		Enabled      bool            `json:"enabled"`
		CreatedAt    time.Time       `json:"created_at"`
	}
	out := make([]conn, 0)
	for rows.Next() {
		var c conn
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Name, &c.Kind, &c.Config, &c.CredentialID, &c.Enabled, &c.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": out})
}

func (s *Server) handleCreateConnection(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	var body struct {
		Name         string          `json:"name"`
		Kind         string          `json:"kind"`
		Config       json.RawMessage `json:"config"`
		CredentialID *string         `json:"credential_id"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Name == "" || (body.Kind != "postgres" && body.Kind != "kafka") {
		writeError(w, http.StatusBadRequest, "invalid_request", "name and kind=postgres|kafka required", nil)
		return
	}
	if len(body.Config) == 0 {
		body.Config = []byte("{}")
	}
	// Never accept plaintext passwords in config; require credential_id for secrets.
	var cfg map[string]any
	_ = json.Unmarshal(body.Config, &cfg)
	for _, k := range []string{"password", "sasl_password", "secret"} {
		if _, ok := cfg[k]; ok {
			writeError(w, http.StatusBadRequest, "invalid_config", "put secrets in credentials, not connection config", nil)
			return
		}
	}
	id := ids.New("conn")
	tag, err := s.db.Pool.Exec(r.Context(), `
		INSERT INTO connections (id, project_id, name, kind, config, credential_id)
		SELECT $1,$2,$3,$4,$5,$6 WHERE $6::text IS NULL OR EXISTS (
			SELECT FROM credentials WHERE project_id=$2 AND id=$6 FOR KEY SHARE)`, id, pid, body.Name, body.Kind, body.Config, body.CredentialID)
	if err == nil && tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "missing_reference", "Select a credential in this project.", nil)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "connection.create", "connection", id, map[string]string{"name": body.Name, "kind": body.Kind})
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": body.Name, "kind": body.Kind})
}

func (s *Server) handleListDestinations(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	rows, err := s.db.Pool.Query(r.Context(), `
		SELECT id, project_id, source_id, name, kind, connection_id, config, enabled, created_at
		FROM destinations WHERE project_id=$1 ORDER BY created_at DESC`, pid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	defer rows.Close()
	type dest struct {
		ID           string          `json:"id"`
		ProjectID    string          `json:"project_id"`
		SourceID     string          `json:"source_id"`
		Name         string          `json:"name"`
		Kind         string          `json:"kind"`
		ConnectionID *string         `json:"connection_id,omitempty"`
		Config       json.RawMessage `json:"config"`
		Enabled      bool            `json:"enabled"`
		CreatedAt    time.Time       `json:"created_at"`
	}
	out := make([]dest, 0)
	for rows.Next() {
		var d dest
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.SourceID, &d.Name, &d.Kind, &d.ConnectionID, &d.Config, &d.Enabled, &d.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
			return
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"destinations": out})
}

func (s *Server) handleCreateDestination(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	var body struct {
		SourceID     string          `json:"source_id"`
		Name         string          `json:"name"`
		Kind         string          `json:"kind"`
		ConnectionID *string         `json:"connection_id"`
		Config       json.RawMessage `json:"config"`
	}
	if err := decodeJSON(r, &body); err != nil || body.SourceID == "" || body.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "source_id and name required", nil)
		return
	}
	if body.Kind != "postgres" && body.Kind != "kafka" && body.Kind != "http" {
		writeError(w, http.StatusBadRequest, "invalid_request", "kind must be postgres|kafka|http", nil)
		return
	}
	if len(body.Config) == 0 {
		body.Config = []byte("{}")
	}
	id := ids.New("dst")
	_, err := s.db.Pool.Exec(r.Context(), `
		INSERT INTO destinations (id, project_id, source_id, name, kind, connection_id, config)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, pid, body.SourceID, body.Name, body.Kind, body.ConnectionID, body.Config)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "destination.create", "destination", id, map[string]string{"name": body.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": body.Name, "kind": body.Kind})
}
