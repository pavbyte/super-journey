package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/mapping"
	"github.com/ingestra/ingestra/internal/rules"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
)

func (s *Server) handleListCredentials(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	list, err := s.db.ListCredentials(r.Context(), pid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credentials": list})
}

func (s *Server) handleCreateCredential(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	var body struct {
		Name     string          `json:"name"`
		Kind     string          `json:"kind"`
		Secret   string          `json:"secret"`
		Username string          `json:"username,omitempty"`
		Metadata json.RawMessage `json:"metadata,omitempty"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Name == "" || body.Secret == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "name and secret required", nil)
		return
	}
	if body.Kind == "" {
		body.Kind = "bearer"
	}
	payload := body.Secret
	if body.Kind == "basic" && body.Username != "" {
		b, _ := json.Marshal(map[string]string{"username": body.Username, "password": body.Secret})
		payload = string(b)
	}
	ct, nonce, err := s.box.Encrypt([]byte(payload))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", err.Error(), nil)
		return
	}
	meta := body.Metadata
	if meta == nil {
		meta = []byte(`{"masked":"********"}`)
	}
	c, err := s.db.CreateCredential(r.Context(), pid, body.Name, body.Kind, ct, nonce, s.box.KeyID(), meta)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "credential.create", "credential", c.ID, map[string]string{"name": c.Name})
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleListProxies(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	list, err := s.db.ListProxies(r.Context(), pid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proxies": list})
}

func (s *Server) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	var body storage.Proxy
	if err := decodeJSON(r, &body); err != nil || body.Name == "" || body.Host == "" || body.Port == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "name, host, port required", nil)
		return
	}
	body.ProjectID = pid
	if body.Kind == "" {
		body.Kind = "http"
	}
	if body.ConnectTimeoutMS == 0 {
		body.ConnectTimeoutMS = 5000
	}
	body.Enabled = true
	if err := s.db.CreateProxy(r.Context(), &body); err != nil {
		if writeSourceConflict(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "proxy.create", "proxy", body.ID, map[string]string{"name": body.Name})
	writeJSON(w, http.StatusCreated, body)
}

func (s *Server) handleTestProxy(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	proxyID := chi.URLParam(r, "proxyID")
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &body); err != nil || body.URL == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "approved url required", nil)
		return
	}
	if _, err := httpclient.ValidateURLOrigin(body.URL); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error(), nil)
		return
	}
	p, err := s.db.GetProxy(r.Context(), pid, proxyID)
	if err != nil || !p.Enabled {
		writeError(w, http.StatusBadRequest, "proxy_unavailable", "proxy not found or disabled", nil)
		return
	}
	pc, err := s.resolveProxyConfig(r.Context(), pid, p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "proxy_config", err.Error(), nil)
		return
	}
	client, err := s.httpFact.Client(pc, 10*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "client_error", err.Error(), nil)
		return
	}
	start := time.Now()
	resp, err := client.Get(body.URL)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "duration_ms": dur, "category": "network"})
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	writeJSON(w, http.StatusOK, map[string]any{"ok": resp.StatusCode < 500, "http_status": resp.StatusCode, "duration_ms": dur})
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	list, err := s.db.ListSourcesByArchive(r.Context(), pid, r.URL.Query().Get("archived") == "true")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": list})
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	var body struct {
		Name       string         `json:"name"`
		SourceType string         `json:"source_type"`
		Draft      *sources.Draft `json:"draft,omitempty"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "name required", nil)
		return
	}
	if body.SourceType == "" {
		body.SourceType = "api_poll"
	}
	draft := sources.DefaultPollDraft()
	if body.Draft != nil {
		draft = *body.Draft
	}
	draft.SourceType = body.SourceType
	src, err := s.db.CreateSource(r.Context(), pid, body.Name, body.SourceType, draft)
	if err != nil {
		if writeSourceConflict(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleGetSource(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	src, err := s.db.GetSource(r.Context(), pid, sid)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found", nil)
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) handleUpdateSource(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	var body struct {
		Draft sources.Draft `json:"draft"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid draft", nil)
		return
	}
	if err := s.db.UpdateSourceDraft(r.Context(), pid, sid, body.Draft); err != nil {
		if writeSourceConflict(w, err) {
			return
		}
		writeError(w, http.StatusBadRequest, "update_failed", err.Error(), nil)
		return
	}
	src, _ := s.db.GetSource(r.Context(), pid, sid)
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) handleTestSource(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	src, err := s.db.GetSource(r.Context(), pid, sid)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found", nil)
		return
	}
	if src.Draft.URL == "" {
		writeError(w, http.StatusBadRequest, "invalid_config", "url required", nil)
		return
	}
	result, err := s.RunHTTPTest(r.Context(), pid, &src.Draft)
	if err != nil {
		writeError(w, http.StatusBadRequest, "test_failed", err.Error(), nil)
		return
	}
	// Store sample for mapping, no actions
	_, _ = s.db.Pool.Exec(r.Context(), `
		INSERT INTO sample_payloads (id, project_id, source_id, payload, metadata, expires_at)
		VALUES ($1,$2,$3,$4,$5,now() + interval '24 hours')`,
		ids.New("smp"), pid, sid, result.Body, mustJSON(map[string]any{"http_status": result.Status, "duration_ms": result.DurationMS}))
	u, _ := auth.UserFromContext(r.Context())
	s.db.Audit(r.Context(), pid, u.ID, "source.test", "source", sid, map[string]any{"http_status": result.Status})
	writeJSON(w, http.StatusOK, result)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (s *Server) handleMappingPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Payload json.RawMessage        `json:"payload"`
		Mapping *sources.MappingConfig `json:"mapping"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Mapping == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "payload and mapping required", nil)
		return
	}
	res, err := mapping.Apply(body.Payload, body.Mapping)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mapping_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTriggersPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mapped    map[string]any          `json:"mapped"`
		OldFields map[string]any          `json:"old_fields"`
		FirstSeen bool                    `json:"first_seen"`
		Triggers  []sources.TriggerConfig `json:"triggers"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid body", nil)
		return
	}
	if body.OldFields == nil {
		body.OldFields = map[string]any{}
	}
	out := rules.EvaluateTriggers(body.Triggers, rules.EvalInput{
		Mapped: body.Mapped, OldFields: body.OldFields, FirstSeen: body.FirstSeen,
	})
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}

func (s *Server) handlePublishSource(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	src, err := s.db.GetSource(r.Context(), pid, sid)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found", nil)
		return
	}
	if err := validateDraftForPublish(&src.Draft); err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", err.Error(), nil)
		return
	}
	ver, err := s.db.PublishSource(r.Context(), pid, sid, u.ID)
	if err != nil {
		if writeSourceConflict(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "publish_failed", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "source.publish", "source", sid, map[string]any{"version": ver})
	writeJSON(w, http.StatusOK, map[string]any{"version": ver, "status": "active"})
}

func validateDraftForPublish(d *sources.Draft) error {
	if d.SourceType == "api_poll" || d.SourceType == "" {
		if d.URL == "" {
			return errStr("url required")
		}
		if _, err := httpclient.ValidateURLOrigin(d.URL); err != nil {
			return err
		}
		if d.IntervalSec < 1 {
			return errStr("interval_sec minimum is 1")
		}
		if d.ProxyRef == "" {
			return errStr("proxy_ref required (direct or named)")
		}
	}
	if d.SourceType == "webhook" {
		if d.Webhook == nil || strings.Trim(d.Webhook.PathSuffix, "/") == "" {
			return errStr("webhook path_suffix required")
		}
	}
	if d.Mapping != nil {
		if _, err := mapping.Apply([]byte(`{}`), d.Mapping); err != nil {
			// empty root may fail array selector; only validate field names
			names := map[string]struct{}{}
			for _, f := range d.Mapping.Fields {
				if f.Name == "" {
					return errStr("mapping field name required")
				}
				if _, ok := names[f.Name]; ok {
					return errStr("duplicate mapping field name")
				}
				names[f.Name] = struct{}{}
			}
		}
	}
	actionIDs := map[string]struct{}{}
	for _, a := range d.Actions {
		if a.ID == "" || a.URL == "" {
			return errStr("action id and url required")
		}
		if _, err := httpclient.ValidateURLOrigin(a.URL); err != nil {
			return err
		}
		if a.ProxyRef == "" {
			return errStr("action proxy_ref required")
		}
		actionIDs[a.ID] = struct{}{}
	}
	for _, t := range d.Triggers {
		if t.ID == "" {
			return errStr("trigger id required")
		}
		for _, aid := range t.ActionIDs {
			if _, ok := actionIDs[aid]; !ok {
				return errStr("trigger references unknown action " + aid)
			}
		}
	}
	return nil
}

type errStr string

func (e errStr) Error() string { return string(e) }

func (s *Server) handlePauseSource(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	if err := s.db.SetSourceStatus(r.Context(), pid, sid, "paused"); err != nil {
		if writeSourceConflict(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "pause_failed", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "source.pause", "source", sid, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "paused"})
}

func (s *Server) handleResumeSource(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	sid := chi.URLParam(r, "sourceID")
	if err := s.db.SetSourceStatus(r.Context(), pid, sid, "active"); err != nil {
		if writeSourceConflict(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, "resume_failed", err.Error(), nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "source.resume", "source", sid, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "active"})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	list, err := s.db.ListEvents(r.Context(), pid, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}

func (s *Server) handleGetEvent(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	eid := chi.URLParam(r, "eventID")
	ev, err := s.db.GetEvent(r.Context(), pid, eid)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "event not found", nil)
		return
	}
	children, _ := s.db.ListChildren(r.Context(), eid)
	writeJSON(w, http.StatusOK, map[string]any{"event": ev, "children": children})
}

func (s *Server) handleListPollExecutions(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	list, err := s.db.ListPollExecutions(r.Context(), pid, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"executions": list})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	list, err := s.db.ListJobs(r.Context(), pid, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": list})
}

func (s *Server) handleListAttempts(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobID")
	list, err := s.db.ListAttempts(r.Context(), chi.URLParam(r, "projectID"), jobID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempts": list})
}

func (s *Server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	pid := chi.URLParam(r, "projectID")
	jobID := chi.URLParam(r, "jobID")
	if err := s.db.ManualRetryJob(r.Context(), pid, jobID); err != nil {
		writeError(w, http.StatusBadRequest, "retry_failed", "job not eligible for retry", nil)
		return
	}
	s.db.Audit(r.Context(), pid, u.ID, "job.retry", "delivery_job", jobID, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "pending"})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	var events, jobsPending, jobsFailed, polls int
	_ = s.db.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM event_index WHERE project_id=$1`, pid).Scan(&events)
	_ = s.db.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM delivery_jobs WHERE project_id=$1 AND status IN ('pending','retry_wait','running')`, pid).Scan(&jobsPending)
	_ = s.db.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM delivery_jobs WHERE project_id=$1 AND status IN ('failed','dead_letter')`, pid).Scan(&jobsFailed)
	_ = s.db.Pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM poll_executions WHERE project_id=$1 AND started_at > now() - interval '1 hour'`, pid).Scan(&polls)
	writeJSON(w, http.StatusOK, map[string]any{
		"events_total": events,
		"jobs_pending": jobsPending,
		"jobs_failed":  jobsFailed,
		"polls_1h":     polls,
	})
}

func (s *Server) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "projectID")
	rows, err := s.db.Pool.Query(r.Context(), `
		SELECT id, project_id, user_id, action, resource_type, resource_id, details, created_at
		FROM audit_logs WHERE project_id=$1 ORDER BY created_at DESC LIMIT 100`, pid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	defer rows.Close()
	type row struct {
		ID           string          `json:"id"`
		ProjectID    *string         `json:"project_id"`
		UserID       *string         `json:"user_id"`
		Action       string          `json:"action"`
		ResourceType *string         `json:"resource_type"`
		ResourceID   *string         `json:"resource_id"`
		Details      json.RawMessage `json:"details"`
		CreatedAt    time.Time       `json:"created_at"`
	}
	var out []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.ProjectID, &x.UserID, &x.Action, &x.ResourceType, &x.ResourceID, &x.Details, &x.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
			return
		}
		out = append(out, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit_logs": out})
}
