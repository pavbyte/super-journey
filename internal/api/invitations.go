package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/ingestra/ingestra/internal/auth"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/jackc/pgx/v5"
)

var (
	invalidInvite  = &memberError{400, "invalid_invitation", "invitation is invalid or expired"}
	wrongRecipient = &memberError{403, "wrong_recipient", "use the invited email address"}
	loginRequired  = &memberError{401, "unauthorized", "sign in to accept this invitation"}
)

// Revoke by invitation ID, recipient or issuer, recording each deleted link.
func (m memberTx) revokeInvites(id, email, issuer string) error {
	tag, err := m.tx.Exec(m.ctx, `WITH revoked AS (
		DELETE FROM project_invites WHERE project_id=$1 AND
			(id=NULLIF($2,'') OR email=NULLIF($3,'') OR inviter_id=NULLIF($4,''))
		RETURNING id,email,role)
		INSERT INTO audit_logs (id,project_id,user_id,action,resource_type,resource_id,details)
		SELECT 'aud_' || gen_random_uuid()::text,$1,$5,'invitation.revoke','project_invite',id,
			jsonb_build_object('email',email,'role',role) FROM revoked`, m.project, id, email, issuer, m.actor)
	if err != nil {
		return err
	}
	if id != "" && tag.RowsAffected() == 0 {
		return &memberError{404, "invite_not_found", "invitation not found"}
	}
	return nil
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request) {
	if s.withMemberAdmin(w, r, func(m memberTx) error {
		return m.revokeInvites(chi.URLParam(r, "inviteID"), "", "")
	}) {
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request) {
	body, err := memberInput(r)
	if err != nil {
		writeMemberError(w, err)
		return
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		writeMemberError(w, err)
		return
	}
	token := hex.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	if s.withMemberAdmin(w, r, func(m memberTx) error {
		var exists bool
		if err := m.tx.QueryRow(m.ctx, `SELECT EXISTS (SELECT FROM project_members pm JOIN users u ON pm.user_id=u.id
			WHERE pm.project_id=$1 AND lower(u.email)=$2)`, m.project, body.Email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return alreadyMember
		}
		if err := m.revokeInvites("", body.Email, ""); err != nil {
			return err
		}
		id := ids.New("inv")
		if _, err := m.tx.Exec(m.ctx, `INSERT INTO project_invites (id,project_id,email,role,inviter_id,token_digest)
			VALUES ($1,$2,$3,$4,$5,$6)`, id, m.project, body.Email, body.Role, m.actor, digest[:]); err != nil {
			return err
		}
		return m.audit("invitation.create", "project_invite", id, map[string]string{"email": body.Email, "role": body.Role})
	}) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 201, map[string]string{"token": token})
	}
}

type acceptRequest struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleAcceptInvite(w http.ResponseWriter, r *http.Request) {
	var body acceptRequest
	if decodeJSON(r, &body) != nil {
		writeMemberError(w, invalidBody)
		return
	}
	project, session, err := s.acceptInvite(r, body)
	if err != nil {
		writeMemberError(w, err)
		return
	}
	if session != nil {
		s.auth.SetSessionCookie(w, session)
	}
	writeJSON(w, 200, map[string]string{"project_id": project})
}

func (s *Server) acceptInvite(r *http.Request, body acceptRequest) (string, *auth.Session, error) {
	ctx := r.Context()
	if len(body.Token) != 64 {
		return "", nil, invalidInvite
	}
	digest := sha256.Sum256([]byte(body.Token))
	// Locate the project and reject invalid links before hashing a password.
	// The authoritative check is the conditional DELETE after locking below.
	var project, email string
	err := s.control.Pool.QueryRow(ctx, `SELECT project_id,email FROM project_invites
		WHERE token_digest=$1 AND expires_at>clock_timestamp()`, digest[:]).Scan(&project, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, invalidInvite
	}
	if err != nil {
		return "", nil, err
	}

	var user *auth.User
	cookie, cookieErr := r.Cookie(auth.CookieName)
	signup := errors.Is(cookieErr, http.ErrNoCookie)
	if signup {
		if body.Email == "" && body.Password == "" {
			return "", nil, loginRequired
		}
		if strings.ToLower(strings.TrimSpace(body.Email)) != email {
			return "", nil, wrongRecipient
		}
		user, err = s.auth.PrepareSignup(body.Email, body.Password)
		if err != nil {
			return "", nil, err
		}
	} else {
		if cookieErr != nil {
			return "", nil, loginRequired
		}
		user, err = s.auth.UserFromSession(ctx, cookie.Value)
		if err != nil {
			return "", nil, loginRequired
		}
		if strings.ToLower(user.Email) != email {
			return "", nil, wrongRecipient
		}
		if body.Email != "" || body.Password != "" {
			return "", nil, &memberError{400, "already_signed_in", "accept with your current account or sign out first"}
		}
	}

	var session *auth.Session
	err = s.control.WithTx(ctx, func(tx pgx.Tx) error {
		m := memberTx{ctx, tx, project, user.ID}
		if err := m.lock(); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidInvite
			}
			return err
		}
		var id, role, issuer string
		err := tx.QueryRow(ctx, `DELETE FROM project_invites WHERE project_id=$1 AND token_digest=$2
			AND email=$3 AND expires_at>clock_timestamp() RETURNING id,role,inviter_id`, project, digest[:], email).Scan(&id, &role, &issuer)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalidInvite
		}
		if err != nil {
			return err
		}
		admin, err := m.isAdmin(issuer)
		if err != nil {
			return err
		}
		if !admin {
			return invalidInvite
		}
		if signup {
			session, err = s.auth.RegisterAccount(ctx, tx, user)
			if err != nil {
				return err
			}
		}
		if err := m.addMember(user.ID, role); err != nil {
			return err
		}
		return m.audit("invitation.accept", "project_invite", id, map[string]string{"role": role, "inviter_id": issuer})
	})
	if err != nil {
		return "", nil, err
	}
	return project, session, nil
}
