package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/jackc/pgx/v5"
)

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func (d *DB) ListProjects(ctx context.Context, userID string, isAdmin bool) ([]Project, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(m.role,'admin') FROM projects p
		LEFT JOIN project_members m ON m.project_id=p.id AND m.user_id=$1
		WHERE m.user_id IS NOT NULL OR $2 ORDER BY p.name, p.id`, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Project, 0)
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Role); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) CreateProject(ctx context.Context, name, userID string) (*Project, error) {
	p := &Project{ID: ids.New("prj"), Name: name, Role: "admin"}
	err := d.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO projects (id, name) VALUES ($1,$2)`, p.ID, p.Name); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO project_members (project_id, user_id, role) VALUES ($1,$2,'admin')`, p.ID, userID)
		return err
	})
	return p, err
}

type Credential struct {
	ID        string          `json:"id"`
	ProjectID string          `json:"project_id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Metadata  json.RawMessage `json:"metadata"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"created_at"`
}

func (d *DB) CreateCredential(ctx context.Context, projectID, name, kind string, ciphertext, nonce []byte, keyID string, metadata json.RawMessage) (*Credential, error) {
	id := ids.New("cred")
	if metadata == nil {
		metadata = []byte("{}")
	}
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO credentials (id, project_id, name, kind, encrypted_value, key_id, nonce, metadata)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, projectID, name, kind, ciphertext, keyID, nonce, metadata)
	if err != nil {
		return nil, err
	}
	return &Credential{ID: id, ProjectID: projectID, Name: name, Kind: kind, Metadata: metadata, Enabled: true, CreatedAt: time.Now().UTC()}, nil
}

func (d *DB) ListCredentials(ctx context.Context, projectID string) ([]Credential, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, project_id, name, kind, metadata, enabled, created_at
		FROM credentials WHERE project_id=$1 ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Credential
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Name, &c.Kind, &c.Metadata, &c.Enabled, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetCredentialSecret(ctx context.Context, projectID, credID string) (ciphertext, nonce []byte, keyID string, kind string, err error) {
	err = d.Pool.QueryRow(ctx, `
		SELECT encrypted_value, nonce, key_id, kind FROM credentials
		WHERE id=$1 AND project_id=$2 AND enabled=true`, credID, projectID).
		Scan(&ciphertext, &nonce, &keyID, &kind)
	return
}

type Proxy struct {
	ID               string    `json:"id"`
	ProjectID        string    `json:"project_id"`
	Name             string    `json:"name"`
	Kind             string    `json:"kind"`
	Host             string    `json:"host"`
	Port             int       `json:"port"`
	CredentialID     *string   `json:"credential_id,omitempty"`
	Enabled          bool      `json:"enabled"`
	ConnectTimeoutMS int       `json:"connect_timeout_ms"`
	Version          int       `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
}

func (d *DB) CreateProxy(ctx context.Context, p *Proxy) error {
	p.ID = ids.New("proxy")
	p.Version = 1
	return d.WithProjectTx(ctx, p.ProjectID, func(tx pgx.Tx) error {
		if p.CredentialID != nil {
			if err := (references{credentials: []string{*p.CredentialID}}).lock(ctx, tx, p.ProjectID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
		INSERT INTO proxies (id, project_id, name, kind, host, port, credential_id, enabled, connect_timeout_ms, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			p.ID, p.ProjectID, p.Name, p.Kind, p.Host, p.Port, p.CredentialID, p.Enabled, p.ConnectTimeoutMS, p.Version)
		return err
	})
}

func (d *DB) ListProxies(ctx context.Context, projectID string) ([]Proxy, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, project_id, name, kind, host, port, credential_id, enabled, connect_timeout_ms, version, created_at
		FROM proxies WHERE project_id=$1 ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Proxy
	for rows.Next() {
		var p Proxy
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.Name, &p.Kind, &p.Host, &p.Port, &p.CredentialID, &p.Enabled, &p.ConnectTimeoutMS, &p.Version, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) GetProxy(ctx context.Context, projectID, proxyID string) (*Proxy, error) {
	var p Proxy
	err := d.Pool.QueryRow(ctx, `
		SELECT id, project_id, name, kind, host, port, credential_id, enabled, connect_timeout_ms, version, created_at
		FROM proxies WHERE id=$1 AND project_id=$2`, proxyID, projectID).
		Scan(&p.ID, &p.ProjectID, &p.Name, &p.Kind, &p.Host, &p.Port, &p.CredentialID, &p.Enabled, &p.ConnectTimeoutMS, &p.Version, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (d *DB) CreateSource(ctx context.Context, projectID, name, sourceType string, draft sources.Draft) (*sources.Source, error) {
	id := ids.New("src")
	raw, _ := json.Marshal(draft)
	err := d.WithProjectTx(ctx, projectID, func(tx pgx.Tx) error {
		if err := draftReferences(draft).lock(ctx, tx, projectID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
		INSERT INTO sources (id, project_id, name, source_type, status, draft)
		VALUES ($1,$2,$3,$4,'draft',$5)`, id, projectID, name, sourceType, raw)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &sources.Source{ID: id, ProjectID: projectID, Name: name, SourceType: sourceType, Status: "draft", Draft: draft}, nil
}

func (d *DB) GetSource(ctx context.Context, projectID, sourceID string) (*sources.Source, error) {
	return getSource(ctx, d.Pool, projectID, sourceID)
}

func getSource(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, projectID, sourceID string) (*sources.Source, error) {
	var s sources.Source
	var draft []byte
	var active *int
	var created, updated time.Time
	err := q.QueryRow(ctx, `
		SELECT id, project_id, name, source_type, status, draft, active_version, created_at, updated_at
		FROM sources WHERE id=$1 AND project_id=$2`, sourceID, projectID).
		Scan(&s.ID, &s.ProjectID, &s.Name, &s.SourceType, &s.Status, &draft, &active, &created, &updated)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(draft, &s.Draft); err != nil {
		return nil, err
	}
	s.ActiveVersion = active
	s.CreatedAt = created.UTC().Format(time.RFC3339Nano)
	s.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
	return &s, nil
}

func (d *DB) ListSources(ctx context.Context, projectID string) ([]sources.Source, error) {
	return d.ListSourcesByArchive(ctx, projectID, false)
}

func (d *DB) ListSourcesByArchive(ctx context.Context, projectID string, archived bool) ([]sources.Source, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, project_id, name, source_type, status, draft, active_version, created_at, updated_at
		FROM sources WHERE project_id=$1 AND (status='archived')=$2 ORDER BY name`, projectID, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sources.Source{}
	for rows.Next() {
		var s sources.Source
		var draft []byte
		var active *int
		var created, updated time.Time
		if err := rows.Scan(&s.ID, &s.ProjectID, &s.Name, &s.SourceType, &s.Status, &draft, &active, &created, &updated); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(draft, &s.Draft)
		s.ActiveVersion = active
		s.CreatedAt = created.UTC().Format(time.RFC3339Nano)
		s.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) UpdateSourceDraft(ctx context.Context, projectID, sourceID string, draft sources.Draft) error {
	raw, _ := json.Marshal(draft)
	return d.WithProjectTx(ctx, projectID, func(tx pgx.Tx) error {
		if err := draftReferences(draft).lock(ctx, tx, projectID); err != nil {
			return err
		}
		ct, err := tx.Exec(ctx, `
		UPDATE sources SET draft=$1, updated_at=now() WHERE id=$2 AND project_id=$3 AND status != 'archived'`,
			raw, sourceID, projectID)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
}

func (d *DB) PublishSource(ctx context.Context, projectID, sourceID, userID string) (int, error) {
	var version int
	err := d.WithProjectTx(ctx, projectID, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM sources WHERE project_id=$1 AND id=$2 FOR UPDATE`, projectID, sourceID).Scan(&status); err != nil {
			return err
		}
		if status == "archived" {
			return ErrArchived
		}
		src, err := getSource(ctx, tx, projectID, sourceID)
		if err != nil {
			return err
		}
		if err := draftReferences(src.Draft).lock(ctx, tx, projectID); err != nil {
			return err
		}
		next := 1
		if src.ActiveVersion != nil {
			next = *src.ActiveVersion + 1
		}
		// also check max version
		var maxVer *int
		_ = tx.QueryRow(ctx, `SELECT MAX(version) FROM source_versions WHERE source_id=$1`, sourceID).Scan(&maxVer)
		if maxVer != nil && *maxVer >= next {
			next = *maxVer + 1
		}
		snap, _ := json.Marshal(src.Draft)
		if _, err := tx.Exec(ctx, `
			INSERT INTO source_versions (source_id, version, snapshot, published_by)
			VALUES ($1,$2,$3,$4)`, sourceID, next, snap, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sources SET status='active', active_version=$1, updated_at=now() WHERE id=$2`, next, sourceID); err != nil {
			return err
		}
		if src.SourceType == "api_poll" || src.Draft.SourceType == "api_poll" {
			interval := src.Draft.IntervalSec
			if interval < 1 {
				return fmt.Errorf("interval_sec minimum is 1")
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO poll_schedules (source_id, project_id, next_due_at, interval_sec, enabled)
				VALUES ($1,$2,now(),$3,true)
				ON CONFLICT (source_id) DO UPDATE SET
					interval_sec=EXCLUDED.interval_sec, enabled=true, next_due_at=now(), updated_at=now()`,
				sourceID, projectID, interval)
			if err != nil {
				return err
			}
		}
		if src.Draft.Webhook != nil && src.Draft.Webhook.PathSuffix != "" {
			method := src.Draft.Webhook.Method
			if method == "" {
				method = "POST"
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO webhook_routes (source_id, project_id, path_suffix, method, enabled)
				VALUES ($1,$2,$3,$4,true)
				ON CONFLICT (source_id) DO UPDATE SET path_suffix=EXCLUDED.path_suffix, method=EXCLUDED.method, enabled=true`,
				sourceID, projectID, src.Draft.Webhook.PathSuffix, method)
			if err != nil {
				return err
			}
		}
		version = next
		return nil
	})
	return version, err
}

func (d *DB) SetSourceStatus(ctx context.Context, projectID, sourceID, status string) error {
	if status != "active" && status != "paused" {
		return fmt.Errorf("invalid source status")
	}
	return d.WithProjectTx(ctx, projectID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sources SET status=$1, updated_at=now()
			WHERE id=$2 AND project_id=$3 AND active_version IS NOT NULL AND status<>'archived'`, status, sourceID, projectID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return setIntake(ctx, tx, projectID, sourceID, status == "active")
	})
}

func setIntake(ctx context.Context, tx pgx.Tx, projectID, sourceID string, enabled bool) error {
	if _, err := tx.Exec(ctx, `UPDATE poll_schedules SET enabled=$1, updated_at=now()
			WHERE source_id=$2 AND project_id=$3`, enabled, sourceID, projectID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE webhook_routes SET enabled=$1 WHERE source_id=$2 AND project_id=$3`, enabled, sourceID, projectID)
	return err
}

func (d *DB) GetSourceVersion(ctx context.Context, sourceID string, version int) (*sources.Draft, error) {
	var snap []byte
	err := d.Pool.QueryRow(ctx, `
		SELECT snapshot FROM source_versions WHERE source_id=$1 AND version=$2`, sourceID, version).Scan(&snap)
	if err != nil {
		return nil, err
	}
	var dft sources.Draft
	if err := json.Unmarshal(snap, &dft); err != nil {
		return nil, err
	}
	return &dft, nil
}

func (d *DB) Audit(ctx context.Context, projectID, userID, action, resourceType, resourceID string, details any) {
	raw, _ := json.Marshal(details)
	_, _ = d.Pool.Exec(ctx, `
		INSERT INTO audit_logs (id, project_id, user_id, action, resource_type, resource_id, details)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, ids.New("aud"), projectID, userID, action, resourceType, resourceID, raw)
}
