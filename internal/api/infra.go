package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/tenancy"
)

// Bind only a request-local copy. Authentication always uses the control DB.
func (s *Server) pipeline(handle func(*Server, http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := s.tenants.Resolve(r.Context(), chi.URLParam(r, "projectID"))
		if err != nil {
			writeError(w, 503, "infra_unavailable", "Project infrastructure is not ready", nil)
			return
		}
		defer b.Close()
		local := *s
		local.db, local.kafka = b.DB, b.Kafka
		if id := chi.URLParam(r, "sourceID"); id != "" && (r.Method == http.MethodPost || r.Method == http.MethodPatch) {
			src, err := local.db.GetSource(r.Context(), chi.URLParam(r, "projectID"), id)
			if err != nil {
				writeError(w, 404, "not_found", "Source not found", nil)
				return
			}
			if src.Status == "archived" {
				writeError(w, 409, "archived", "Archived sources are read-only", nil)
				return
			}
		}
		handle(&local, w, r)
	}
}

func (s *Server) infraStatus(w http.ResponseWriter, r *http.Request) {
	project := chi.URLParam(r, "projectID")
	status, err := s.tenants.Status(r.Context(), project)
	if err != nil {
		writeError(w, 503, "infra_unavailable", "Cannot load infrastructure settings", nil)
		return
	}
	writeJSON(w, 200, struct {
		tenancy.Status
		WebhookBase string `json:"webhook_base_url"`
	}{status, strings.TrimRight(s.cfg.PublicWebhookBaseURL, "/") + "/webhooks/" + project})
}

func (s *Server) infraChange(apply bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		var in tenancy.Input
		if decodeJSON(r, &in) != nil {
			writeError(w, 400, "invalid_request", "Invalid infrastructure settings", nil)
			return
		}
		change := s.tenants.Test
		if apply {
			change = s.tenants.Apply
		}
		if err := change(r.Context(), chi.URLParam(r, "projectID"), in); err != nil {
			writeError(w, 400, "infra_error", tenancy.PublicMessage(err), nil)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}
