package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/jackc/pgx/v5"
)

func audit(ctx context.Context, tx pgx.Tx, project, action string, ok bool) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_logs(id,project_id,action,resource_type,resource_id,details)
		VALUES ($1,$2,$3,'tenant_infra',$2,jsonb_build_object('success',$4::boolean))`,
		ids.New("aud"), project, "infra."+action, ok)
	return err
}

// Test never claims a database, creates topics or changes the active binding.
func (r *Router) Test(ctx context.Context, project string, in Input) error {
	if _, err := load(ctx, r.db.Pool, project); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := in.validate(r.dev)
	if err == nil {
		if in.Mode == "platform" {
			if r.pipeline.Pool.Ping(ctx) != nil {
				err = errPG
			} else if r.producer == nil || r.producer.Ping(ctx) != nil {
				err = errors.New("platform Kafka connection failed")
			}
		} else {
			var res *resources
			res, err = r.connect(ctx, project, in, true)
			if err == nil {
				if checkOwner(ctx, res.db, project, false) != nil {
					err = errDedicated
				}
				res.close()
			}
		}
	}
	logCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if logErr := r.db.WithTx(logCtx, func(tx pgx.Tx) error {
		return audit(logCtx, tx, project, "test", err == nil)
	}); logErr != nil {
		return logErr
	}
	return err
}

// During a failed replacement the previous encrypted connection remains
// available solely to re-check the old database before switching away.
func (r *Router) guard(ctx context.Context, rec record) error {
	if rec.Mode == "byo" && (rec.bindingVersion != 0 || rec.Status.Status == "ready") {
		if rec.Status.Status != "ready" {
			rec.Version = rec.bindingVersion
		}
		old, err := r.decode(rec)
		if err != nil || old.validate(r.dev) != nil {
			return errBinding
		}
		tenant, _, _, err := r.postgres(ctx, rec.Project, old, false)
		if err != nil {
			return err
		}
		defer tenant.Close()
		// Close the publish gate before switching. The tenant triggers also
		// lock this row, so activity that won the race is visible below.
		err = tenant.WithTx(ctx, func(remote pgx.Tx) error {
			tag, err := remote.Exec(ctx, `UPDATE projects SET enabled=false WHERE id=$1`, rec.Project)
			if err != nil || tag.RowsAffected() != 1 {
				return errPG
			}
			return idle(ctx, remote, rec.Project)
		})
		if err != nil && !errors.Is(err, errBusy) {
			return errPG
		}
		return err
	}
	return idle(ctx, r.pipeline.Pool, rec.Project)
}

var errBusy = errors.New("pause active published sources and drain outstanding deliveries before switching infrastructure")

// PublicMessage excludes driver diagnostics and customer connection details.
func PublicMessage(err error) string {
	for _, known := range []error{errBusy, errPG, errKafka, errDedicated, errBinding} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "Check connection fields, TLS, database ownership and topic permissions, then retry."
}

func idle(ctx context.Context, db querier, project string) error {
	var busy bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sources
		WHERE project_id=$1 AND status='active' AND active_version IS NOT NULL)
		OR EXISTS(SELECT 1 FROM delivery_jobs WHERE project_id=$1
			AND status IN ('pending','running','retry_wait'))`, project).Scan(&busy)
	if err != nil {
		return errors.New("cannot verify existing tenant activity")
	}
	if busy {
		return errBusy
	}
	return nil
}

// Serialize changes per project, including the first apply when there is
// no tenant_infra row yet. Commit pending before performing external writes.
func (r *Router) reserve(ctx context.Context, project, mode string) (key, error) {
	k := key{Project: project}
	var refused error
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE id=$1 FOR UPDATE`, project).Scan(&k.Project); err != nil {
			return err
		}
		rec, err := load(ctx, tx, project)
		if err != nil {
			return err
		}
		if rec.Status.Status == "pending" && rec.LastCheckedAt != nil && time.Since(*rec.LastCheckedAt) < 2*time.Minute {
			return errors.New("tenant provisioning in progress")
		}
		if mode == "platform" && rec.Mode == "platform" {
			return audit(ctx, tx, project, "platform", true)
		}
		if refused = r.guard(ctx, rec); refused != nil {
			return audit(ctx, tx, project, "switch", false)
		}
		status := "pending"
		if mode == "platform" {
			status = "ready"
		}
		err = tx.QueryRow(ctx, `INSERT INTO tenant_infra(project_id,mode,status,version,last_checked_at)
			VALUES ($1,$2,$3,1,clock_timestamp()) ON CONFLICT(project_id) DO UPDATE SET
			mode=excluded.mode,status=excluded.status,version=tenant_infra.version+1,
			last_checked_at=excluded.last_checked_at RETURNING version`, project, mode, status).Scan(&k.Version)
		if err != nil {
			return err
		}
		if mode == "platform" {
			if _, err := tx.Exec(ctx, `DELETE FROM tenant_byo_bindings WHERE project_id=$1`, project); err != nil {
				return err
			}
		}
		return audit(ctx, tx, project, "switch."+mode, true)
	})
	if err != nil {
		return key{}, err
	}
	return k, refused
}

func (r *Router) Apply(ctx context.Context, project string, in Input) error {
	if err := in.validate(r.dev); err != nil {
		return err
	}
	if in.Mode == "byo" && r.box == nil {
		return errBinding
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	k, err := r.reserve(ctx, project, in.Mode)
	if err != nil || in.Mode == "platform" {
		return err
	}
	res, err := r.connect(ctx, project, in, true)
	connected := err == nil
	if connected {
		defer res.close()
		err = migrate(ctx, res.db, project)
	}
	migrated := err == nil
	if migrated && res.kafka.EnsureTopics(ctx) != nil {
		err = errors.New("tenant Kafka topic provisioning failed")
	}
	if err == nil {
		if tag, enableErr := res.db.Pool.Exec(ctx, `UPDATE projects SET enabled=true WHERE id=$1 AND singleton`, project); enableErr != nil || tag.RowsAffected() != 1 {
			err = errPG
		}
	}
	// Persist a terminal state even when the HTTP request times out. Only
	// the generation that acquired the reservation may publish its binding.
	finish, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if finishErr := r.db.WithTx(finish, func(tx pgx.Tx) error {
		status := "error"
		if err == nil {
			status = "ready"
		}
		tag, e := tx.Exec(finish, `UPDATE tenant_infra SET status=$3,last_checked_at=clock_timestamp()
			WHERE project_id=$1 AND version=$2 AND mode='byo' AND status='pending'`, project, k.Version, status)
		if e != nil || tag.RowsAffected() != 1 {
			return errBinding
		}
		if e = audit(finish, tx, project, "connect", connected); e != nil {
			return e
		}
		if connected {
			if e = audit(finish, tx, project, "migrate", migrated); e != nil {
				return e
			}
		}
		if err == nil {
			raw, e := json.Marshal(envelope{Key: k, Input: in})
			if e != nil {
				return errBinding
			}
			ciphertext, nonce, e := r.box.Encrypt(raw)
			if e != nil {
				return errBinding
			}
			_, e = tx.Exec(finish, `INSERT INTO tenant_byo_bindings(project_id,version,key_id,ciphertext,nonce)
				VALUES ($1,$2,$3,$4,$5) ON CONFLICT(project_id) DO UPDATE SET version=excluded.version,
				key_id=excluded.key_id,ciphertext=excluded.ciphertext,nonce=excluded.nonce`,
				project, k.Version, r.box.KeyID(), ciphertext, nonce)
			if e != nil {
				return errBinding
			}
		}
		return audit(finish, tx, project, "apply", err == nil)
	}); finishErr != nil {
		return finishErr
	}
	return err
}
