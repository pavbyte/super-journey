package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/config"
	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/httpclient"
	kafkaclient "github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/ingestra/ingestra/internal/tenancy"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Server struct {
	tenants  *tenancy.Router
	cfg      *config.Config
	control  *storage.DB
	db       *storage.DB
	auth     *auth.Service
	box      *crypto.Box
	httpFact *httpclient.Factory
	kafka    *kafkaclient.Client
	log      *slog.Logger
}

func NewServer(cfg *config.Config, control, pipeline *storage.DB, box *crypto.Box, kafka *kafkaclient.Client, log *slog.Logger) *Server {
	return &Server{
		tenants:  tenancy.New(control, box, kafka, cfg.DevMode, pipeline),
		cfg:      cfg,
		control:  control,
		db:       pipeline,
		auth:     auth.NewService(control, cfg.CookieSecure),
		box:      box,
		httpFact: httpclient.NewFactory(cfg.DevMode),
		kafka:    kafka,
		log:      log,
	}
}

func (s *Server) Auth() *auth.Service { return s.auth }

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", s.handleReady)
	r.Handle("/metrics", promhttp.Handler())

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.handleLogin)
		r.Post("/auth/signup", s.handleSignup)
		r.Post("/auth/logout", s.handleLogout)
		r.Post("/invitations/accept", s.handleAcceptInvite)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Get("/auth/me", s.handleMe)
			r.Get("/projects", s.handleListProjects)
			r.Post("/projects", s.handleCreateProject)

			r.Route("/projects/{projectID}", func(r chi.Router) {
				r.Use(s.requireProjectAccess)
				r.Group(func(r chi.Router) {
					r.Use(requireProjectAdmin)
					r.Get("/members", s.handleListMembers)
					r.Post("/members", s.handleAddMember)
					r.Patch("/members/{userID}", s.handleChangeMember)
					r.Delete("/members/{userID}", s.handleRemoveMember)
					r.Post("/invitations", s.handleInvite)
					r.Delete("/invitations/{inviteID}", s.handleRevokeInvite)
					r.Delete("/sources/{sourceID}", s.pipeline((*Server).handleArchiveSource))
					r.Delete("/credentials/{credentialID}", s.pipeline((*Server).handleDeleteCredential))
					r.Delete("/proxies/{proxyID}", s.pipeline((*Server).handleDeleteProxy))
					r.Post("/infra/test", s.infraChange(false))
					r.Post("/infra/apply", s.infraChange(true))
				})
				r.Get("/infra", s.infraStatus)
				r.Get("/overview", s.pipeline((*Server).handleOverview))

				r.Get("/credentials", s.pipeline((*Server).handleListCredentials))
				r.Post("/credentials", s.pipeline((*Server).handleCreateCredential))

				r.Get("/proxies", s.pipeline((*Server).handleListProxies))
				r.Post("/proxies", s.pipeline((*Server).handleCreateProxy))
				r.Post("/proxies/{proxyID}/test", s.pipeline((*Server).handleTestProxy))

				r.Get("/connections", s.pipeline((*Server).handleListConnections))
				r.Post("/connections", s.pipeline((*Server).handleCreateConnection))
				r.Get("/destinations", s.pipeline((*Server).handleListDestinations))
				r.Post("/destinations", s.pipeline((*Server).handleCreateDestination))

				r.Get("/sources", s.pipeline((*Server).handleListSources))
				r.Post("/sources", s.pipeline((*Server).handleCreateSource))
				r.Get("/sources/{sourceID}", s.pipeline((*Server).handleGetSource))
				r.Patch("/sources/{sourceID}", s.pipeline((*Server).handleUpdateSource))
				r.Post("/sources/{sourceID}/test", s.pipeline((*Server).handleTestSource))
				r.Post("/sources/{sourceID}/capture", s.pipeline((*Server).handleCreateCapture))
				r.Get("/sources/{sourceID}/samples", s.pipeline((*Server).handleListSamples))
				r.Post("/sources/{sourceID}/mapping/preview", s.pipeline((*Server).handleMappingPreview))
				r.Post("/sources/{sourceID}/triggers/preview", s.pipeline((*Server).handleTriggersPreview))
				r.Post("/sources/{sourceID}/publish", s.pipeline((*Server).handlePublishSource))
				r.Post("/sources/{sourceID}/pause", s.pipeline((*Server).handlePauseSource))
				r.Post("/sources/{sourceID}/resume", s.pipeline((*Server).handleResumeSource))

				r.Get("/events", s.pipeline((*Server).handleListEvents))
				r.Get("/events/{eventID}", s.pipeline((*Server).handleGetEvent))
				r.Post("/events/{eventID}/replay", s.pipeline((*Server).handleReplay))
				r.Get("/poll-executions", s.pipeline((*Server).handleListPollExecutions))
				r.Get("/delivery-jobs", s.pipeline((*Server).handleListJobs))
				r.Get("/delivery-jobs/{jobID}/attempts", s.pipeline((*Server).handleListAttempts))
				r.Post("/delivery-jobs/{jobID}/retry", s.pipeline((*Server).handleRetryJob))
				r.Get("/audit-logs", s.pipeline((*Server).handleAuditLogs))
			})
		})
	})

	// Serve SPA if present (absolute paths; avoid filepath.Join dropping webRoot on absolute URL paths)
	webRoot, err := filepath.Abs(filepath.Join("web", "dist"))
	if err == nil {
		if st, err := os.Stat(webRoot); err == nil && st.IsDir() {
			r.Get("/*", func(w http.ResponseWriter, req *http.Request) {
				rel := strings.TrimPrefix(filepath.Clean(req.URL.Path), string(filepath.Separator))
				if rel == "." || rel == "" {
					rel = "index.html"
				}
				full := filepath.Join(webRoot, rel)
				if !strings.HasPrefix(full, webRoot+string(filepath.Separator)) && full != webRoot {
					http.NotFound(w, req)
					return
				}
				if info, err := os.Stat(full); err == nil && !info.IsDir() {
					http.ServeFile(w, req, full)
					return
				}
				http.ServeFile(w, req, filepath.Join(webRoot, "index.html"))
			})
		}
	}

	return r
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com data:; script-src 'self'; img-src 'self' data:; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.control.Pool.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "control database unavailable", nil)
		return
	}
	if err := s.db.Pool.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "pipeline database unavailable", nil)
		return
	}
	if s.kafka != nil {
		if err := s.kafka.Ping(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, "not_ready", "kafka unavailable", nil)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.CookieName)
		if err != nil || c.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "login required", nil)
			return
		}
		u, err := s.auth.UserFromSession(r.Context(), c.Value)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid session", nil)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
	})
}

func (s *Server) requireProjectAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := auth.UserFromContext(r.Context())
		pid := chi.URLParam(r, "projectID")
		role, ok := s.auth.HasProjectAccess(r.Context(), u.ID, pid)
		if !ok || !allowsProjectMethod(role, r.Method) {
			writeError(w, http.StatusForbidden, "forbidden", "no project access", nil)
			return
		}
		ctx := context.WithValue(r.Context(), projectRoleKey, role)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func allowsProjectMethod(role, method string) bool {
	switch role {
	case "admin":
		return true
	case "operator":
		return method == http.MethodGet || method == http.MethodPost || method == http.MethodPatch
	case "viewer":
		return method == http.MethodGet
	default:
		return false
	}
}

func requireProjectAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(projectRoleKey) != "admin" {
			writeError(w, http.StatusForbidden, "forbidden", "Project administrator required", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey int

const projectRoleKey ctxKey = 1

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	sess, u, err := s.auth.Login(r.Context(), body.Email, body.Password)
	if err != nil {
		time.Sleep(200 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid credentials", nil)
		return
	}
	s.auth.SetSessionCookie(w, sess)
	writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{"id": u.ID, "email": u.Email, "role": u.Role}})
}

func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email     string `json:"email"`
		Password  string `json:"password"`
		Workspace string `json:"workspace"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid request body", nil)
		return
	}
	sess, u, err := s.auth.Signup(r.Context(), body.Email, body.Password, body.Workspace)
	switch {
	case errors.Is(err, auth.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email_taken", err.Error(), nil)
		return
	case errors.Is(err, auth.ErrInvalidEmail), errors.Is(err, auth.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
		return
	case err != nil:
		s.log.Error("signup failed", "err", err)
		writeError(w, http.StatusInternalServerError, "signup_failed", "could not create account", nil)
		return
	}
	s.auth.SetSessionCookie(w, sess)
	writeJSON(w, http.StatusCreated, map[string]any{"user": map[string]string{"id": u.ID, "email": u.Email, "role": u.Role}})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		_ = s.auth.Logout(r.Context(), c.Value)
	}
	s.auth.ClearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"id": u.ID, "email": u.Email, "role": u.Role})
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	list, err := s.control.ListProjects(r.Context(), u.ID, u.Role == "admin")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": list})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	if u.Role == "viewer" {
		writeError(w, http.StatusForbidden, "forbidden", "viewers cannot create projects", nil)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "name required", nil)
		return
	}
	p, err := s.control.CreateProject(r.Context(), body.Name, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func readBodyLimited(r *http.Request, max int64) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, max))
}

func prettyJSON(raw []byte) json.RawMessage {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	b, _ := json.Marshal(v)
	return b
}
