package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *Server) handleArchiveSource(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	writeRemoval(w, s.db.ArchiveSource(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "sourceID"), u.ID))
}

func (s *Server) handleDeleteCredential(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	writeRemoval(w, s.db.DeleteCredential(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "credentialID"), u.ID))
}

func (s *Server) handleDeleteProxy(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	writeRemoval(w, s.db.DeleteProxy(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "proxyID"), u.ID))
}

func writeRemoval(w http.ResponseWriter, err error) {
	var dep *storage.DependencyError
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusNotFound, "not_found", "Resource not found or already archived.", nil)
	case errors.As(err, &dep):
		writeError(w, http.StatusConflict, "resource_in_use", dep.Error(), map[string]string{"reference": dep.Reference, "hint": dep.Hint})
	case errors.As(err, &pgErr) && pgErr.Code == "23503":
		writeError(w, http.StatusConflict, "resource_in_use", "Remove dependent resource links before deleting.", nil)
	default:
		writeError(w, http.StatusInternalServerError, "db_error", "Could not remove resource.", nil)
	}
}

func writeSourceConflict(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, storage.ErrMissingReference):
		writeError(w, http.StatusConflict, "missing_reference", err.Error(), nil)
	case errors.Is(err, storage.ErrArchived), errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusConflict, "source_unavailable", "Source is archived, missing or unavailable for this operation.", nil)
	default:
		return false
	}
	return true
}
