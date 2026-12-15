package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/ingestra/ingestra/internal/tenancy"
)

// WebhookHandler is mounted only by cmd/ingest. Resolve the project before
// reading route configuration: BYO route names never enter the SaaS database.
func WebhookHandler(router *tenancy.Router, box *crypto.Box) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		project, path, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/webhooks/"), "/")
		if !ok || project == "" || len(project) > 128 {
			http.NotFound(w, r)
			return
		}
		b, err := router.Resolve(r.Context(), project)
		if err != nil {
			writeError(w, 503, "infra_unavailable", "Project infrastructure unavailable", nil)
			return
		}
		defer b.Close()
		s := Server{db: b.DB, kafka: b.Kafka, box: box}
		s.handleWebhook(w, r, project, path)
	}
}

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request, projectID, path string) {
	path = strings.Trim(path, "/")
	if path == "" || strings.Contains(path, "..") {
		writeError(w, http.StatusNotFound, "not_found", "webhook not found", nil)
		return
	}
	method := r.Method
	var sourceID string
	var enabled bool
	err := s.db.Pool.QueryRow(r.Context(), `
		SELECT source_id, enabled FROM webhook_routes
		WHERE method=$1 AND path_suffix=$2 AND project_id=$3`, method, path, projectID).Scan(&sourceID, &enabled)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "webhook not found", nil)
		return
	}
	if !enabled {
		writeError(w, http.StatusServiceUnavailable, "paused", "endpoint paused", nil)
		return
	}
	src, err := s.db.GetSource(r.Context(), projectID, sourceID)
	if err != nil || src.ActiveVersion == nil || src.Status != "active" {
		writeError(w, http.StatusServiceUnavailable, "paused", "source not active", nil)
		return
	}
	draft, err := s.db.GetSourceVersion(r.Context(), sourceID, *src.ActiveVersion)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_error", "version unavailable", nil)
		return
	}
	maxBody := int64(1 << 20)
	if draft.Webhook != nil && draft.Webhook.MaxBodyBytes > 0 {
		maxBody = draft.Webhook.MaxBodyBytes
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_error", "failed to read body", nil)
		return
	}
	if int64(len(raw)) > maxBody {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "body exceeds limit", nil)
		return
	}
	if !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "invalid_json", "body must be JSON", nil)
		return
	}
	if draft.Webhook != nil {
		if ok, code, msg := s.authenticateWebhook(r.Context(), projectID, draft.Webhook, r, raw); !ok {
			writeError(w, code, "unauthorized", msg, nil)
			return
		}
	}
	if s.kafka == nil {
		writeError(w, http.StatusServiceUnavailable, "broker_unavailable", "kafka unavailable", nil)
		return
	}

	eventID := ids.New("evt")
	corr := ids.New("corr")
	env := events.Envelope{
		SchemaVersion: 1,
		EventID:       eventID,
		ProjectID:     projectID,
		SourceID:      sourceID,
		SourceType:    "webhook",
		ConfigVersion: *src.ActiveVersion,
		ReceivedAt:    time.Now().UTC(),
		CorrelationID: corr,
		Metadata: map[string]any{
			"content_type": r.Header.Get("Content-Type"),
			"path":         path,
		},
		Payload: raw,
	}
	value, _ := json.Marshal(env)
	topic := events.RawTopicForTier(draft.RawRetention)
	part, off, err := s.kafka.Produce(r.Context(), topic, []byte(sourceID), value, map[string]string{
		"event_id": eventID, "correlation_id": corr,
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "broker_unavailable", "kafka produce failed", nil)
		return
	}
	p32, o64 := part, off
	topic = s.kafka.Topic(topic)
	_ = s.db.InsertEvent(r.Context(), &storage.EventRow{
		EventID: eventID, ProjectID: projectID, SourceID: sourceID, SourceType: "webhook",
		ConfigVersion: *src.ActiveVersion, ReceivedAt: env.ReceivedAt, CorrelationID: corr,
		Status: "accepted", KafkaTopic: &topic, KafkaPartition: &p32, KafkaOffset: &o64,
		Metadata: mustJSON(env.Metadata),
	})

	status := http.StatusAccepted
	if draft.Webhook != nil && draft.Webhook.ResponseStatus > 0 {
		status = draft.Webhook.ResponseStatus
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, map[string]string{"event_id": eventID, "status": "accepted"})
}

func (s *Server) authenticateWebhook(ctx context.Context, projectID string, wh *sources.WebhookConfig, r *http.Request, body []byte) (bool, int, string) {
	kind := wh.AuthKind
	if kind == "" || kind == "none" {
		return false, http.StatusForbidden, "no-auth webhooks require explicit admin approval (not enabled in V1 default)"
	}
	if wh.CredentialRef == "" {
		return false, http.StatusUnauthorized, "credential not configured"
	}
	ct, nonce, _, _, err := s.db.GetCredentialSecret(ctx, projectID, wh.CredentialRef)
	if err != nil {
		return false, http.StatusUnauthorized, "credential unavailable"
	}
	plain, err := s.box.Decrypt(ct, nonce)
	if err != nil {
		return false, http.StatusUnauthorized, "credential unavailable"
	}
	secret := string(plain)
	switch kind {
	case "api_key":
		if r.Header.Get("X-API-Key") != secret && r.URL.Query().Get("api_key") != secret {
			return false, http.StatusUnauthorized, "invalid api key"
		}
	case "bearer":
		authz := r.Header.Get("Authorization")
		if !strings.HasPrefix(authz, "Bearer ") || strings.TrimPrefix(authz, "Bearer ") != secret {
			return false, http.StatusUnauthorized, "invalid bearer token"
		}
	case "hmac_sha256":
		sig := r.Header.Get("X-Signature")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		expected := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(strings.TrimPrefix(sig, "sha256=")), []byte(expected)) && sig != expected {
			return false, http.StatusUnauthorized, "invalid signature"
		}
	default:
		return false, http.StatusUnauthorized, "unsupported auth"
	}
	return true, 0, ""
}
