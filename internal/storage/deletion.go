package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/jackc/pgx/v5"
)

var ErrMissingReference = errors.New("credential or proxy is unavailable in this project; refresh and select another")
var ErrArchived = errors.New("archived sources are read-only")

type DependencyError struct {
	Reference string
	Hint      string
}

func (e *DependencyError) Error() string {
	return fmt.Sprintf("Used by %s. %s", e.Reference, e.Hint)
}

type references struct {
	credentials []string
	proxies     []string
}

func draftReferences(d sources.Draft) references {
	var refs references
	credential := func(id string) {
		if id != "" {
			refs.credentials = append(refs.credentials, id)
		}
	}
	proxy := func(id string) {
		if id != "" && id != "direct" {
			refs.proxies = append(refs.proxies, id)
		}
	}
	pairs := func(items []sources.KV) {
		for _, item := range items {
			credential(item.CredentialRef)
		}
	}
	proxy(d.ProxyRef)
	pairs(d.Headers)
	pairs(d.Query)
	if d.Auth != nil {
		credential(d.Auth.CredentialRef)
	}
	if d.Webhook != nil {
		credential(d.Webhook.CredentialRef)
	}
	for _, a := range d.Actions {
		proxy(a.ProxyRef)
		credential(a.CredentialRef)
		pairs(a.Headers)
	}
	return refs
}

// Like an FK for JSON references: a concurrent deletion either observes the
// committed writer or wins first and the writer sees a missing project row.
func (r references) lock(ctx context.Context, tx pgx.Tx, project string) error {
	for _, group := range []struct {
		table string
		ids   []string
	}{
		{"credentials", r.credentials}, {"proxies", r.proxies},
	} {
		if len(group.ids) == 0 {
			continue
		}
		var ok bool
		err := tx.QueryRow(ctx, `SELECT count(*)=(SELECT count(DISTINCT id) FROM unnest($2::text[]) ids(id))
			FROM (SELECT id FROM `+group.table+` WHERE project_id=$1 AND id=ANY($2) FOR KEY SHARE) locked`,
			project, group.ids).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return ErrMissingReference
		}
	}
	return nil
}

func auditRemoval(ctx context.Context, tx pgx.Tx, project, user, action, kind, id, name string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_logs(id,project_id,user_id,action,resource_type,resource_id,details)
		VALUES ($1,$2,$3,$4,$5,$6,jsonb_build_object('name',$7::text))`,
		ids.New("aud"), project, user, action, kind, id, name)
	return err
}

func (d *DB) ArchiveSource(ctx context.Context, project, id, user string) error {
	return d.WithProjectTx(ctx, project, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `UPDATE sources SET status='archived', updated_at=now()
			WHERE project_id=$1 AND id=$2 AND status<>'archived' RETURNING name`, project, id).Scan(&name); err != nil {
			return err
		}
		if err := setIntake(ctx, tx, project, id, false); err != nil {
			return err
		}
		return auditRemoval(ctx, tx, project, user, "source.archive", "source", id, name)
	})
}

func (d *DB) DeleteCredential(ctx context.Context, project, id, user string) error {
	return d.deleteResource(ctx, project, id, user, "credential", "credentials")
}

func (d *DB) DeleteProxy(ctx context.Context, project, id, user string) error {
	return d.deleteResource(ctx, project, id, user, "proxy", "proxies")
}

func (d *DB) deleteResource(ctx context.Context, project, id, user, kind, table string) error {
	return d.WithProjectTx(ctx, project, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM `+table+` WHERE project_id=$1 AND id=$2 FOR UPDATE`, project, id).Scan(&name); err != nil {
			return err
		}
		// Use a fresh statement snapshot after waiting for any concurrent writers.
		if kind == "credential" {
			var link, owner string
			err := tx.QueryRow(ctx, `SELECT 'proxy',name FROM proxies WHERE project_id=$1 AND credential_id=$2
				UNION ALL SELECT 'connection',name FROM connections WHERE project_id=$1 AND credential_id=$2 LIMIT 1`, project, id).Scan(&link, &owner)
			if err == nil {
				return &DependencyError{fmt.Sprintf("%s %q", link, owner), "Remove the credential link or delete the dependent resource first."}
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if err := checkDependencies(ctx, tx, project, kind, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE project_id=$1 AND id=$2`, project, id); err != nil {
			return err
		}
		return auditRemoval(ctx, tx, project, user, kind+".delete", kind, id, name)
	})
}

// A single snapshot covers transitions from accepted events to mapped
// children to jobs. Only actions are executable after intake has finished;
// never interpret arbitrary event payloads or template bodies as references.
func checkDependencies(ctx context.Context, tx pgx.Tx, project, kind, id string) error {
	rows, err := tx.Query(ctx, `
		SELECT 'draft',name,draft FROM sources WHERE project_id=$1 AND status<>'archived'
		UNION ALL
		SELECT 'published source',s.name,v.snapshot FROM sources s JOIN source_versions v
			ON v.source_id=s.id AND v.version=s.active_version WHERE s.project_id=$1 AND s.status<>'archived'
		UNION ALL
		SELECT 'pending event for',s.name,jsonb_build_object('actions',v.snapshot->'actions')
			FROM sources s JOIN source_versions v ON v.source_id=s.id
			WHERE s.project_id=$1 AND EXISTS (SELECT FROM event_index e
				WHERE e.project_id=$1 AND e.source_id=s.id AND e.config_version=v.version AND
				(e.status='accepted' OR EXISTS(SELECT FROM event_children c
					WHERE c.parent_event_id=e.event_id AND c.project_id=$1 AND c.status='mapped')))
		UNION ALL
		SELECT 'delivery job for',coalesce(s.name,j.id),jsonb_build_object('actions',jsonb_build_array(j.input->'action'))
			FROM delivery_jobs j LEFT JOIN sources s ON s.id=j.source_id AND s.project_id=j.project_id
			WHERE j.project_id=$1 AND j.status IN ('pending','running','retry_wait','failed','dead_letter')`, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var usage, name string
		var draft sources.Draft
		if err := rows.Scan(&usage, &name, &draft); err != nil {
			return err
		}
		refs := draftReferences(draft)
		values := refs.credentials
		if kind == "proxy" {
			values = refs.proxies
		}
		for _, value := range values {
			if value != id {
				continue
			}
			hint := "Remove the reference and republish, or archive the source."
			switch usage {
			case "pending event for":
				hint = "Wait for accepted events to finish processing."
			case "delivery job for":
				hint = "Wait for deliveries to finish or retry failed deliveries successfully."
			}
			return &DependencyError{fmt.Sprintf("%s %q", usage, name), hint}
		}
	}
	return rows.Err()
}

func lockJobReferences(ctx context.Context, tx pgx.Tx, job *DeliveryJob) error {
	var input struct {
		Action sources.ActionConfig `json:"action"`
	}
	if err := json.Unmarshal(job.Input, &input); err != nil {
		return err
	}
	return draftReferences(sources.Draft{Actions: []sources.ActionConfig{input.Action}}).lock(ctx, tx, job.ProjectID)
}
