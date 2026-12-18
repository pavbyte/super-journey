package storage

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ingestra/ingestra/internal/sources"
	"github.com/jackc/pgx/v5"
)

// A record's source must belong to its declared project even on shared Kafka.
func (d *DB) EventSourceVersion(ctx context.Context, projectID, sourceID string, version int) (*sources.Draft, error) {
	var draft sources.Draft
	err := d.Pool.QueryRow(ctx, `
		SELECT v.snapshot FROM source_versions v JOIN sources s ON s.id=v.source_id
		WHERE s.project_id=$1 AND v.source_id=$2 AND v.version=$3`,
		projectID, sourceID, version).Scan(&draft)
	return &draft, err
}

type EventRow struct {
	EventID        string          `json:"event_id"`
	ProjectID      string          `json:"project_id"`
	SourceID       string          `json:"source_id"`
	SourceType     string          `json:"source_type"`
	ConfigVersion  int             `json:"config_version"`
	ReceivedAt     time.Time       `json:"received_at"`
	CorrelationID  string          `json:"correlation_id"`
	Status         string          `json:"status"`
	KafkaTopic     *string         `json:"kafka_topic,omitempty"`
	KafkaPartition *int32          `json:"kafka_partition,omitempty"`
	KafkaOffset    *int64          `json:"kafka_offset,omitempty"`
	Metadata       json.RawMessage `json:"metadata"`
}

type ChildRow struct {
	ChildID       string          `json:"child_id"`
	ParentEventID string          `json:"parent_event_id"`
	ProjectID     string          `json:"project_id"`
	SourceID      string          `json:"source_id"`
	EntityKey     *string         `json:"entity_key,omitempty"`
	Mapped        json.RawMessage `json:"mapped"`
	Status        string          `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
}

// Reserve the event before sending to Kafka. FOR SHARE serializes admission
// with archive, pause and publish without holding a lock across broker I/O.
func (d *DB) AdmitEvent(ctx context.Context, e *EventRow) error {
	if e.Metadata == nil {
		e.Metadata = []byte("{}")
	}
	return d.WithProjectTx(ctx, e.ProjectID, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `SELECT id FROM sources WHERE project_id=$1 AND id=$2
			AND status='active' AND active_version=$3 FOR SHARE`, e.ProjectID, e.SourceID, e.ConfigVersion).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
		INSERT INTO event_index (
			event_id, project_id, source_id, source_type, config_version, received_at,
			correlation_id, status, kafka_topic, kafka_partition, kafka_offset, metadata
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			e.EventID, e.ProjectID, e.SourceID, e.SourceType, e.ConfigVersion, e.ReceivedAt,
			e.CorrelationID, e.Status, e.KafkaTopic, e.KafkaPartition, e.KafkaOffset, e.Metadata)
		return err
	})
}

func (d *DB) InsertChild(ctx context.Context, tx pgx.Tx, c *ChildRow) error {
	exec := d.Pool.Exec
	if tx != nil {
		exec = tx.Exec
	}
	if c.Mapped == nil {
		c.Mapped = []byte("{}")
	}
	_, err := exec(ctx, `
		INSERT INTO event_children (child_id, parent_event_id, project_id, source_id, entity_key, mapped, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (child_id) DO NOTHING`,
		c.ChildID, c.ParentEventID, c.ProjectID, c.SourceID, c.EntityKey, c.Mapped, c.Status)
	return err
}

func (d *DB) ListEvents(ctx context.Context, projectID string, limit int) ([]EventRow, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT event_id, project_id, source_id, source_type, config_version, received_at,
			correlation_id, status, kafka_topic, kafka_partition, kafka_offset, metadata
		FROM event_index WHERE project_id=$1 ORDER BY received_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		if err := rows.Scan(&e.EventID, &e.ProjectID, &e.SourceID, &e.SourceType, &e.ConfigVersion, &e.ReceivedAt,
			&e.CorrelationID, &e.Status, &e.KafkaTopic, &e.KafkaPartition, &e.KafkaOffset, &e.Metadata); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) GetEvent(ctx context.Context, projectID, eventID string) (*EventRow, error) {
	var e EventRow
	err := d.Pool.QueryRow(ctx, `
		SELECT event_id, project_id, source_id, source_type, config_version, received_at,
			correlation_id, status, kafka_topic, kafka_partition, kafka_offset, metadata
		FROM event_index WHERE event_id=$1 AND project_id=$2`, eventID, projectID).
		Scan(&e.EventID, &e.ProjectID, &e.SourceID, &e.SourceType, &e.ConfigVersion, &e.ReceivedAt,
			&e.CorrelationID, &e.Status, &e.KafkaTopic, &e.KafkaPartition, &e.KafkaOffset, &e.Metadata)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (d *DB) ListChildren(ctx context.Context, parentEventID string) ([]ChildRow, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT child_id, parent_event_id, project_id, source_id, entity_key, mapped, status, created_at
		FROM event_children WHERE parent_event_id=$1 ORDER BY created_at`, parentEventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChildRow
	for rows.Next() {
		var c ChildRow
		if err := rows.Scan(&c.ChildID, &c.ParentEventID, &c.ProjectID, &c.SourceID, &c.EntityKey, &c.Mapped, &c.Status, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) TryMarkProcessed(ctx context.Context, tx pgx.Tx, processingID, projectID, sourceID, childID string, configVersion int) (bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO processed_events (processing_id, project_id, source_id, child_id, config_version)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
		processingID, projectID, sourceID, childID, configVersion)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

type EntityState struct {
	Fields      map[string]any
	FirstSeenAt time.Time
	UpdatedAt   time.Time
	Exists      bool
}

func (d *DB) LockEntityState(ctx context.Context, tx pgx.Tx, projectID, sourceID string, gen int, entityKey string) (*EntityState, error) {
	var fields []byte
	var first, updated time.Time
	err := tx.QueryRow(ctx, `
		SELECT fields, first_seen_at, updated_at FROM entity_state
		WHERE project_id=$1 AND source_id=$2 AND state_generation=$3 AND entity_key=$4
		FOR UPDATE`, projectID, sourceID, gen, entityKey).Scan(&fields, &first, &updated)
	if err == pgx.ErrNoRows {
		return &EntityState{Fields: map[string]any{}, Exists: false}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	_ = json.Unmarshal(fields, &m)
	return &EntityState{Fields: m, FirstSeenAt: first, UpdatedAt: updated, Exists: true}, nil
}

func (d *DB) UpsertEntityState(ctx context.Context, tx pgx.Tx, projectID, sourceID string, gen int, entityKey string, fields map[string]any) error {
	raw, _ := json.Marshal(fields)
	_, err := tx.Exec(ctx, `
		INSERT INTO entity_state (project_id, source_id, state_generation, entity_key, fields)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (project_id, source_id, state_generation, entity_key)
		DO UPDATE SET fields=EXCLUDED.fields, updated_at=now()`,
		projectID, sourceID, gen, entityKey, raw)
	return err
}

func (d *DB) CheckCooldown(ctx context.Context, tx pgx.Tx, projectID, sourceID, triggerID, entityKey string, cooldownSec int) (suppressed bool, err error) {
	if cooldownSec <= 0 {
		return false, nil
	}
	var until *time.Time
	err = tx.QueryRow(ctx, `
		SELECT cooldown_until FROM trigger_state
		WHERE project_id=$1 AND source_id=$2 AND trigger_id=$3 AND entity_key=$4
		FOR UPDATE`, projectID, sourceID, triggerID, entityKey).Scan(&until)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if until != nil && until.After(time.Now().UTC()) {
		return true, nil
	}
	return false, nil
}

func (d *DB) MarkTriggerFired(ctx context.Context, tx pgx.Tx, projectID, sourceID, triggerID, entityKey string, cooldownSec int) error {
	var cooldown any
	if cooldownSec > 0 {
		cooldown = time.Now().UTC().Add(time.Duration(cooldownSec) * time.Second)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO trigger_state (project_id, source_id, trigger_id, entity_key, last_fired_at, cooldown_until)
		VALUES ($1,$2,$3,$4,now(),$5)
		ON CONFLICT (project_id, source_id, trigger_id, entity_key)
		DO UPDATE SET last_fired_at=now(), cooldown_until=EXCLUDED.cooldown_until`,
		projectID, sourceID, triggerID, entityKey, cooldown)
	return err
}

type PollExecution struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"project_id"`
	SourceID        string     `json:"source_id"`
	ConfigVersion   int        `json:"config_version"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	Status          string     `json:"status"`
	HTTPStatus      *int       `json:"http_status,omitempty"`
	DurationMS      *int       `json:"duration_ms,omitempty"`
	ProxyRef        *string    `json:"proxy_ref,omitempty"`
	FailureCategory *string    `json:"failure_category,omitempty"`
	ErrorMessage    *string    `json:"error_message,omitempty"`
	EventID         *string    `json:"event_id,omitempty"`
}

func (d *DB) InsertPollExecution(ctx context.Context, e *PollExecution) error {
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO poll_executions (
			id, project_id, source_id, config_version, started_at, finished_at, status,
			http_status, duration_ms, proxy_ref, failure_category, error_message, event_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		e.ID, e.ProjectID, e.SourceID, e.ConfigVersion, e.StartedAt, e.FinishedAt, e.Status,
		e.HTTPStatus, e.DurationMS, e.ProxyRef, e.FailureCategory, e.ErrorMessage, e.EventID)
	return err
}

func (d *DB) ListPollExecutions(ctx context.Context, projectID string, limit int) ([]PollExecution, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT id, project_id, source_id, config_version, started_at, finished_at, status,
			http_status, duration_ms, proxy_ref, failure_category, error_message, event_id
		FROM poll_executions WHERE project_id=$1 ORDER BY started_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PollExecution, 0)
	for rows.Next() {
		var e PollExecution
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.SourceID, &e.ConfigVersion, &e.StartedAt, &e.FinishedAt, &e.Status,
			&e.HTTPStatus, &e.DurationMS, &e.ProxyRef, &e.FailureCategory, &e.ErrorMessage, &e.EventID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
