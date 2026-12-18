package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

const CookieName = "ingestra_session"

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string
}

type Session struct {
	ID        string
	UserID    string
	ExpiresAt time.Time
}

type Service struct {
	db            *storage.DB
	cookieSecure  bool
	sessionTTL    time.Duration
	bcryptCost    int
}

func NewService(db *storage.DB, cookieSecure bool) *Service {
	return &Service{
		db:           db,
		cookieSecure: cookieSecure,
		sessionTTL:   24 * time.Hour,
		bcryptCost:   bcrypt.DefaultCost,
	}
}

func (s *Service) BootstrapAdmin(ctx context.Context, email, password string) error {
	var count int
	if err := s.db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return err
	}
	uid := ids.New("usr")
	pid := ids.New("prj")
	_, err = s.db.Pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, role) VALUES ($1,$2,$3,'admin')`,
		uid, email, string(hash))
	if err != nil {
		return err
	}
	_, err = s.db.Pool.Exec(ctx, `
		INSERT INTO projects (id, name) VALUES ($1, 'Default')`, pid)
	if err != nil {
		return err
	}
	_, err = s.db.Pool.Exec(ctx, `
		INSERT INTO project_members (project_id, user_id, role) VALUES ($1,$2,'admin')`,
		pid, uid)
	return err
}

var (
	ErrEmailTaken   = errors.New("an account with this email already exists")
	ErrInvalidEmail = errors.New("enter a valid email address")
	ErrWeakPassword = errors.New("password must be at least 8 characters")
)

func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return "", ErrInvalidEmail
	}
	return email, nil
}

// PrepareSignup does the expensive password hashing before taking project locks.
func (s *Service) PrepareSignup(email, password string) (*User, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if len(password) < 8 || len(password) > 72 {
		return nil, ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return nil, err
	}
	return &User{ID: ids.New("usr"), Email: email, PasswordHash: string(hash), Role: "operator"}, nil
}

// RegisterAccount creates only the account and session. The caller supplies
// either a new workspace or the invited membership in the same transaction.
func (s *Service) RegisterAccount(ctx context.Context, tx pgx.Tx, u *User) (*Session, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO users (id, email, password_hash, role)
		SELECT $1,$2,$3,'operator' WHERE NOT EXISTS (SELECT FROM users WHERE lower(email)=$2)
		ON CONFLICT (email) DO NOTHING`, u.ID, u.Email, u.PasswordHash)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrEmailTaken
	}
	return s.newSession(ctx, tx, u.ID)
}

// Signup creates a self-serve account and workspace.
func (s *Service) Signup(ctx context.Context, email, password, workspace string) (*Session, *User, error) {
	u, err := s.PrepareSignup(email, password)
	if err != nil {
		return nil, nil, err
	}
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		workspace = "My workspace"
	}
	var sess *Session
	pid := ids.New("prj")
	err = s.db.WithTx(ctx, func(tx pgx.Tx) error {
		sess, err = s.RegisterAccount(ctx, tx, u)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO projects (id, name) VALUES ($1,$2)`, pid, workspace); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO project_members (project_id, user_id, role) VALUES ($1,$2,'admin')`, pid, u.ID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return sess, u, nil
}

type sessionWriter interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func (s *Service) newSession(ctx context.Context, db sessionWriter, userID string) (*Session, error) {
	sid, err := randomID()
	if err != nil {
		return nil, err
	}
	exp := time.Now().UTC().Add(s.sessionTTL)
	if _, err = db.Exec(ctx, `INSERT INTO sessions (id, user_id, expires_at) VALUES ($1,$2,$3)`, sid, userID, exp); err != nil {
		return nil, err
	}
	return &Session{ID: sid, UserID: userID, ExpiresAt: exp}, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (*Session, *User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var u User
	err := s.db.Pool.QueryRow(ctx, `
		SELECT id, email, password_hash, role FROM users WHERE lower(email)=$1`, email).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role)
	if err != nil {
		return nil, nil, errors.New("invalid credentials")
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return nil, nil, errors.New("invalid credentials")
	}
	sess, err := s.newSession(ctx, s.db.Pool, u.ID)
	if err != nil {
		return nil, nil, err
	}
	return sess, &u, nil
}

func (s *Service) Logout(ctx context.Context, sessionID string) error {
	_, err := s.db.Pool.Exec(ctx, `DELETE FROM sessions WHERE id=$1`, sessionID)
	return err
}

func (s *Service) UserFromSession(ctx context.Context, sessionID string) (*User, error) {
	var u User
	var exp time.Time
	err := s.db.Pool.QueryRow(ctx, `
		SELECT u.id, u.email, u.password_hash, u.role, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id=$1`, sessionID).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &exp)
	if err != nil {
		return nil, errors.New("unauthorized")
	}
	if time.Now().UTC().After(exp) {
		_ = s.Logout(ctx, sessionID)
		return nil, errors.New("session expired")
	}
	return &u, nil
}

func (s *Service) SetSessionCookie(w http.ResponseWriter, sess *Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    sess.ID,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
		Expires:  sess.ExpiresAt,
	})
}

func (s *Service) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
		MaxAge:   -1,
	})
}

func (s *Service) HasProjectAccess(ctx context.Context, userID, projectID string) (string, bool) {
	var role string
	err := s.db.Pool.QueryRow(ctx, `
		SELECT COALESCE(m.role,'admin') FROM projects p
		JOIN users u ON u.id=$1
		LEFT JOIN project_members m ON m.user_id=u.id AND m.project_id=p.id
		WHERE p.id=$2 AND (m.user_id IS NOT NULL OR u.role='admin')`,
		userID, projectID).Scan(&role)
	return role, err == nil
}

type ctxKey int

const userKey ctxKey = 1

func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

func UserFromContext(ctx context.Context) (*User, bool) {
	u, ok := ctx.Value(userKey).(*User)
	return u, ok
}

func randomID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
