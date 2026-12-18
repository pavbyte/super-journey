package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/jackc/pgx/v5"
)

type memberError struct {
	status        int
	code, message string
}

func (e *memberError) Error() string { return e.message }

var (
	notProjectAdmin = &memberError{403, "forbidden", "project admin required"}
	alreadyMember   = &memberError{409, "already_member", "account is already a project member"}
	invalidRole     = &memberError{400, "invalid_role", "choose viewer, operator or admin"}
	invalidBody     = &memberError{400, "invalid_json", "invalid request body"}
)

func writeMemberError(w http.ResponseWriter, err error) {
	var problem *memberError
	switch {
	case errors.As(err, &problem):
		writeError(w, problem.status, problem.code, problem.message, nil)
	case errors.Is(err, auth.ErrEmailTaken):
		writeError(w, 409, "email_taken", "account already exists; sign in to accept", nil)
	case errors.Is(err, auth.ErrInvalidEmail), errors.Is(err, auth.ErrWeakPassword):
		writeError(w, 400, "invalid_request", err.Error(), nil)
	default:
		writeError(w, 500, "membership_failed", "could not process project membership", nil)
	}
}

type memberTx struct {
	ctx            context.Context
	tx             pgx.Tx
	project, actor string
}

// All membership and invite operations, including redemption, lock the project
// first. Check authority in a separate statement so a waiter sees committed changes.
func (m memberTx) lock() error {
	var id string
	return m.tx.QueryRow(m.ctx, `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, m.project).Scan(&id)
}

func (m memberTx) isAdmin(user string) (bool, error) {
	var ok bool
	err := m.tx.QueryRow(m.ctx, `SELECT EXISTS (
		SELECT FROM users u LEFT JOIN project_members pm ON pm.user_id=u.id AND pm.project_id=$1
		WHERE u.id=$2 AND COALESCE(pm.role,u.role)='admin')`, m.project, user).Scan(&ok)
	return ok, err
}

func (m memberTx) audit(action, kind, id string, details map[string]string) error {
	_, err := m.tx.Exec(m.ctx, `INSERT INTO audit_logs
		(id,project_id,user_id,action,resource_type,resource_id,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, ids.New("aud"), m.project, m.actor, action, kind, id, details)
	return err
}

func (s *Server) withMemberAdmin(w http.ResponseWriter, r *http.Request, fn func(memberTx) error) bool {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeMemberError(w, notProjectAdmin)
		return false
	}
	err := s.control.WithTx(r.Context(), func(tx pgx.Tx) error {
		m := memberTx{r.Context(), tx, chi.URLParam(r, "projectID"), u.ID}
		if err := m.lock(); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notProjectAdmin
			}
			return err
		}
		admin, err := m.isAdmin(u.ID)
		if err != nil {
			return err
		}
		if !admin {
			return notProjectAdmin
		}
		return fn(m)
	})
	if err != nil {
		writeMemberError(w, err)
		return false
	}
	return true
}

type memberInfo struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	Role      string     `json:"role"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	members, invites := []memberInfo{}, []memberInfo{}
	if s.withMemberAdmin(w, r, func(m memberTx) error {
		rows, err := m.tx.Query(m.ctx, `SELECT u.id,u.email,pm.role,NULL::timestamptz AS expires_at
			FROM project_members pm JOIN users u ON u.id=pm.user_id WHERE pm.project_id=$1
			UNION ALL SELECT id,email,role,expires_at FROM project_invites
			WHERE project_id=$1 AND expires_at>clock_timestamp() ORDER BY email`, m.project)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item memberInfo
			if err := rows.Scan(&item.ID, &item.Email, &item.Role, &item.ExpiresAt); err != nil {
				return err
			}
			if item.ExpiresAt == nil {
				members = append(members, item)
			} else {
				invites = append(invites, item)
			}
		}
		return rows.Err()
	}) {
		writeJSON(w, 200, map[string]any{"members": members, "invitations": invites})
	}
}

func validMemberRole(role string) bool {
	return role == "viewer" || role == "operator" || role == "admin"
}

func memberInput(r *http.Request) (memberInfo, error) {
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if decodeJSON(r, &body) != nil {
		return memberInfo{}, invalidBody
	}
	if body.Role == "" {
		body.Role = "viewer"
	}
	if !validMemberRole(body.Role) {
		return memberInfo{}, invalidRole
	}
	email, err := auth.NormalizeEmail(body.Email)
	return memberInfo{Email: email, Role: body.Role}, err
}

func (m memberTx) addMember(user, role string) error {
	tag, err := m.tx.Exec(m.ctx, `INSERT INTO project_members (project_id,user_id,role)
		VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, m.project, user, role)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return alreadyMember
	}
	// A new explicit role can shadow a platform admin's fallback.
	if role != "admin" {
		if err := m.revokeInvites("", "", user); err != nil {
			return err
		}
	}
	return m.audit("member.add", "project_member", user, map[string]string{"new_role": role})
}

func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request) {
	body, err := memberInput(r)
	if err != nil {
		writeMemberError(w, err)
		return
	}
	if s.withMemberAdmin(w, r, func(m memberTx) error {
		err := m.tx.QueryRow(m.ctx, `SELECT id FROM users WHERE lower(email)=$1`, body.Email).Scan(&body.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &memberError{404, "user_not_found", "account not found; send an invitation instead"}
		}
		if err != nil {
			return err
		}
		if err := m.addMember(body.ID, body.Role); err != nil {
			return err
		}
		return m.revokeInvites("", body.Email, "")
	}) {
		writeJSON(w, 201, body)
	}
}

func (s *Server) handleChangeMember(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role string `json:"role"`
	}
	if decodeJSON(r, &body) != nil {
		writeMemberError(w, invalidBody)
		return
	}
	if !validMemberRole(body.Role) {
		writeMemberError(w, invalidRole)
		return
	}
	s.updateMember(w, r, body.Role)
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	s.updateMember(w, r, "")
}

func (s *Server) updateMember(w http.ResponseWriter, r *http.Request, role string) {
	user := chi.URLParam(r, "userID")
	if s.withMemberAdmin(w, r, func(m memberTx) error {
		var old string
		err := m.tx.QueryRow(m.ctx, `SELECT role FROM project_members WHERE project_id=$1 AND user_id=$2`, m.project, user).Scan(&old)
		if errors.Is(err, pgx.ErrNoRows) {
			return &memberError{404, "member_not_found", "member not found"}
		}
		if err != nil {
			return err
		}
		if old == role {
			return nil
		}
		if old == "admin" {
			var another bool
			if err := m.tx.QueryRow(m.ctx, `SELECT EXISTS (SELECT FROM project_members
				WHERE project_id=$1 AND user_id<>$2 AND role='admin')`, m.project, user).Scan(&another); err != nil {
				return err
			}
			if !another {
				return &memberError{409, "last_admin", "promote another admin first"}
			}
			if err := m.revokeInvites("", "", user); err != nil {
				return err
			}
		}
		action := "member.change_role"
		if role == "" {
			action = "member.remove"
			_, err = m.tx.Exec(m.ctx, `DELETE FROM project_members WHERE project_id=$1 AND user_id=$2`, m.project, user)
		} else {
			_, err = m.tx.Exec(m.ctx, `UPDATE project_members SET role=$3 WHERE project_id=$1 AND user_id=$2`, m.project, user, role)
		}
		if err != nil {
			return err
		}
		return m.audit(action, "project_member", user, map[string]string{"previous_role": old, "new_role": role})
	}) {
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}
