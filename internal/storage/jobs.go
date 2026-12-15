package storage

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/jackc/pgx/v5"
)

type DeliveryJob struct {
	LeaseToken        string          `json:"-"`
	ID                string          `json:"id"`
	ProjectID         string          `json:"project_id"`
	SourceID          string          `json:"source_id"`
	ProcessingID      string          `json:"processing_id"`
	BindingOrActionID string          `json:"binding_or_action_id"`
	Kind              string          `json:"kind"`
	Status            string          `json:"status"`
	AttemptCount      int             `json:"attempt_count"`
	MaxAttempts       int             `json:"max_attempts"`
	NextAttemptAt     time.Time       `json:"next_attempt_at"`
	ConfigVersion     int             `json:"config_version"`
	Input             json.RawMessage `json:"input"`
	FailureCategory   *string         `json:"failure_category,omitempty"`
	CorrelationID     string          `json:"correlation_id"`
	EventID           *string         `json:"event_id,omitempty"`
	ChildID           *string         `json:"child_id,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

type DeliveryAttempt struct {
	ID              string     `json:"id"`
	JobID           string     `json:"job_id"`
	AttemptNumber   int        `json:"attempt_number"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	Status          string     `json:"status"`
	HTTPStatus      *int       `json:"http_status,omitempty"`
	ProxyRef        *string    `json:"proxy_ref,omitempty"`
	DurationMS      *int       `json:"duration_ms,omitempty"`
	FailureCategory *string    `json:"failure_category,omitempty"`
	ErrorMessage    *string    `json:"error_message,omitempty"`
	ResponseSnippet *string    `json:"response_snippet,omitempty"`
}

func (d *DB) EnqueueJob(ctx context.Context, tx pgx.Tx, job *DeliveryJob) error {
	if job.ID == "" {
		job.ID = ids.New("job")
	}
	q := d.Pool
	var err error
	if tx != nil {
		_, err = tx.Exec(ctx, `
			INSERT INTO delivery_jobs (
				id, project_id, source_id, processing_id, binding_or_action_id, kind, status,
				max_attempts, config_version, input, correlation_id, event_id, child_id
			) VALUES ($1,$2,$3,$4,$5,$6,'pending',$7,$8,$9,$10,$11,$12)
			ON CONFLICT (processing_id, binding_or_action_id) DO NOTHING`,
			job.ID, job.ProjectID, job.SourceID, job.ProcessingID, job.BindingOrActionID, job.Kind,
			job.MaxAttempts, job.ConfigVersion, job.Input, job.CorrelationID, job.EventID, job.ChildID)
	} else {
		_, err = q.Exec(ctx, `
			INSERT INTO delivery_jobs (
				id, project_id, source_id, processing_id, binding_or_action_id, kind, status,
				max_attempts, config_version, input, correlation_id, event_id, child_id
			) VALUES ($1,$2,$3,$4,$5,$6,'pending',$7,$8,$9,$10,$11,$12)
			ON CONFLICT (processing_id, binding_or_action_id) DO NOTHING`,
			job.ID, job.ProjectID, job.SourceID, job.ProcessingID, job.BindingOrActionID, job.Kind,
			job.MaxAttempts, job.ConfigVersion, job.Input, job.CorrelationID, job.EventID, job.ChildID)
	}
	return err
}

type ActionRef struct {
	ProjectID string `json:"project_id"`
	JobID     string `json:"job_id"`
}

// Pending HTTP jobs are the transactional outbox. Reserve a short publication
// window, not an execution lease: even a successful send must be replayable
// until the caller records receipt. A crash never strands a pending job.
func (d *DB) ReserveActions(ctx context.Context, projectID string) ([]ActionRef, error) {
	rows, err := d.Pool.Query(ctx, `
		WITH due AS (
			SELECT id FROM delivery_jobs
			WHERE kind='http_action' AND status='pending' AND next_attempt_at <= now()
			  AND ($1::text='' OR project_id=$1)
			ORDER BY next_attempt_at, id LIMIT 32 FOR UPDATE SKIP LOCKED
		)
		UPDATE delivery_jobs j SET next_attempt_at=now()+interval '30 seconds'
		FROM due WHERE j.id=due.id RETURNING j.project_id, j.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []ActionRef
	for rows.Next() {
		var ref ActionRef
		if err := rows.Scan(&ref.ProjectID, &ref.JobID); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

// Only a Kafka receipt makes an outbox row executable. Duplicate receipts
// cannot reset backoff, steal a lease, or reopen a terminal job.
func (d *DB) ReceiveAction(ctx context.Context, ref ActionRef) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE delivery_jobs SET status='retry_wait', next_attempt_at=now(), updated_at=now()
		WHERE id=$1 AND project_id=$2 AND kind='http_action' AND status='pending'`,
		ref.JobID, ref.ProjectID)
	return err
}

func (d *DB) ClaimJobs(ctx context.Context, projectID, owner string, limit int, lease time.Duration) ([]DeliveryJob, error) {
	token := ids.New("lease")
	rows, err := d.Pool.Query(ctx, `
		WITH cte AS (
			SELECT id FROM delivery_jobs
			WHERE kind='http_action' AND ($5::text='' OR project_id=$5)
			  AND (status='retry_wait' OR (status='running' AND lease_expires_at < now()))
			  AND next_attempt_at <= now()
			  AND (lease_expires_at IS NULL OR lease_expires_at < now())
			ORDER BY next_attempt_at
			FOR UPDATE SKIP LOCKED
			LIMIT $1
		)
		UPDATE delivery_jobs j SET
			status='running',
			lease_owner=$2,
			lease_token=$3,
			lease_expires_at=now()+make_interval(secs => $4::double precision +
				GREATEST(0, (j.input->'action'->>'timeout_seconds')::double precision)),
			attempt_count=j.attempt_count+1,
			updated_at=now()
		FROM cte WHERE j.id=cte.id
		RETURNING j.id, j.project_id, j.source_id, j.processing_id, j.binding_or_action_id, j.kind, j.status,
			j.attempt_count, j.max_attempts, j.next_attempt_at, j.config_version, j.input,
			j.failure_category, j.correlation_id, j.event_id, j.child_id, j.created_at, j.updated_at`,
		limit, owner, token, lease.Seconds(), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryJob
	for rows.Next() {
		j := DeliveryJob{LeaseToken: token}
		if err := rows.Scan(&j.ID, &j.ProjectID, &j.SourceID, &j.ProcessingID, &j.BindingOrActionID, &j.Kind, &j.Status,
			&j.AttemptCount, &j.MaxAttempts, &j.NextAttemptAt, &j.ConfigVersion, &j.Input,
			&j.FailureCategory, &j.CorrelationID, &j.EventID, &j.ChildID, &j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (d *DB) CompleteJob(ctx context.Context, job DeliveryJob, status string, failure *string) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE delivery_jobs SET status=$2, failure_category=$3, lease_owner=NULL, lease_token=NULL,
			lease_expires_at=NULL, updated_at=now() WHERE id=$1 AND lease_token=$4`, job.ID, status, failure, job.LeaseToken)
	return err
}

func (d *DB) RetryJob(ctx context.Context, job DeliveryJob, after time.Duration, failure string) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE delivery_jobs SET status='retry_wait', next_attempt_at=now()+make_interval(secs => $2),
			failure_category=$3, lease_owner=NULL, lease_token=NULL, lease_expires_at=NULL, updated_at=now()
		WHERE id=$1 AND lease_token=$4`, job.ID, after.Seconds(), failure, job.LeaseToken)
	return err
}

func (d *DB) InsertAttempt(ctx context.Context, a *DeliveryAttempt) error {
	if a.ID == "" {
		a.ID = ids.New("att")
	}
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO delivery_attempts (
			id, job_id, attempt_number, started_at, finished_at, status, http_status, proxy_ref,
			duration_ms, failure_category, error_message, response_snippet
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		a.ID, a.JobID, a.AttemptNumber, a.StartedAt, a.FinishedAt, a.Status, a.HTTPStatus, a.ProxyRef,
		a.DurationMS, a.FailureCategory, a.ErrorMessage, a.ResponseSnippet)
	return err
}

func (d *DB) ListJobs(ctx context.Context, projectID string, limit int) ([]DeliveryJob, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT id, project_id, source_id, processing_id, binding_or_action_id, kind, status,
			attempt_count, max_attempts, next_attempt_at, config_version, input,
			failure_category, correlation_id, event_id, child_id, created_at, updated_at
		FROM delivery_jobs WHERE project_id=$1 ORDER BY created_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DeliveryJob, 0)
	for rows.Next() {
		var j DeliveryJob
		if err := rows.Scan(&j.ID, &j.ProjectID, &j.SourceID, &j.ProcessingID, &j.BindingOrActionID, &j.Kind, &j.Status,
			&j.AttemptCount, &j.MaxAttempts, &j.NextAttemptAt, &j.ConfigVersion, &j.Input,
			&j.FailureCategory, &j.CorrelationID, &j.EventID, &j.ChildID, &j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (d *DB) ListAttempts(ctx context.Context, projectID, jobID string) ([]DeliveryAttempt, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, job_id, attempt_number, started_at, finished_at, status, http_status, proxy_ref,
			duration_ms, failure_category, error_message, response_snippet
		FROM delivery_attempts WHERE job_id=$1 AND EXISTS
		(SELECT 1 FROM delivery_jobs WHERE id=$1 AND project_id=$2) ORDER BY attempt_number`, jobID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeliveryAttempt
	for rows.Next() {
		var a DeliveryAttempt
		if err := rows.Scan(&a.ID, &a.JobID, &a.AttemptNumber, &a.StartedAt, &a.FinishedAt, &a.Status, &a.HTTPStatus, &a.ProxyRef,
			&a.DurationMS, &a.FailureCategory, &a.ErrorMessage, &a.ResponseSnippet); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *DB) ManualRetryJob(ctx context.Context, projectID, jobID string) error {
	ct, err := d.Pool.Exec(ctx, `
		UPDATE delivery_jobs SET status='retry_wait', next_attempt_at=now(), updated_at=now()
		WHERE id=$1 AND project_id=$2 AND status IN ('failed','dead_letter','retry_wait')`, jobID, projectID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
