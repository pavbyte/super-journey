package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// All v5 application IDs are explicit, including audit IDs. Copy in FK order,
// without joining tenant_infra: a BYO project may still own dormant data.
var v5Tables = map[string][]string{
	"control": {
		"users", "projects", "project_members", "sessions", "tenant_infra", "tenant_byo_bindings", "audit_logs",
	},
	"pipeline": {
		"credentials", "proxies", "sources", "source_versions", "poll_schedules", "poll_executions",
		"event_index", "event_children", "processed_events", "entity_state", "trigger_state",
		"delivery_jobs", "delivery_attempts", "sample_payloads", "webhook_routes", "connections",
		"destinations", "audit_logs",
	},
}

// Stop all writers before running. Never modify the source. Because independent
// servers cannot commit atomically, fence both destinations until both commits
// succeed. On failure discard the destinations and retry with fresh databases.
func splitV5(ctx context.Context, targets []target) error {
	url := os.Getenv("LEGACY_DATABASE_URL")
	if url == "" {
		return fmt.Errorf("split-v5 requires LEGACY_DATABASE_URL pointing to the offline mixed v5 database")
	}
	source, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer source.Close(ctx)
	tx, err := source.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var version, sequence int64
	if err := tx.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil {
		return err
	}
	if version != 5 {
		return fmt.Errorf("expected legacy goose version 5, got %d", version)
	}
	// The only sequence in v5 belongs to Goose. Keep its high-water mark
	// but not its version rows: the destinations have independent histories.
	if err := tx.QueryRow(ctx, `SELECT last_value FROM goose_db_version_id_seq`).Scan(&sequence); err != nil {
		return err
	}
	for _, t := range targets {
		if _, err := t.db.ExecContext(ctx, `CREATE TABLE ingestra_split_incomplete ()`); err != nil {
			return fmt.Errorf("%s: %w", t.role, err)
		}
	}
	for _, t := range targets {
		if err := goose.Up(t.db, t.dir); err != nil {
			return err
		}
		if err := copyRole(ctx, tx, t, sequence); err != nil {
			return fmt.Errorf("%s: %w", t.role, err)
		}
	}
	for _, t := range targets {
		if _, err := t.db.ExecContext(ctx, `DROP TABLE ingestra_split_incomplete`); err != nil {
			return err
		}
	}
	return nil
}

func copyRole(ctx context.Context, source pgx.Tx, t target, sequence int64) error {
	conn, err := t.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range v5Tables[t.role] {
		filter := ""
		if table == "audit_logs" {
			filter = " WHERE action LIKE 'infra.%'"
			if t.role == "pipeline" {
				filter = " WHERE action NOT LIKE 'infra.%'"
			}
		}
		err := conn.Raw(func(driver any) error {
			dest := driver.(*stdlib.Conn).Conn()
			return streamTable(ctx, source.Conn(), dest, table, filter)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `SELECT setval('goose_db_version_id_seq', greatest(last_value, $1::bigint))
		FROM goose_db_version_id_seq`, sequence); err != nil {
		return err
	}
	return tx.Commit()
}

// Both schemas retain v5 column order and types. Stream binary COPY so large
// event tables need neither an in-memory buffer nor plaintext temporary files.
func streamTable(ctx context.Context, source, dest *pgx.Conn, table, filter string) error {
	r, w := io.Pipe()
	done := make(chan error, 1)
	var sent int64
	go func() {
		tag, err := source.PgConn().CopyTo(ctx, w, "COPY (SELECT * FROM "+table+filter+") TO STDOUT (FORMAT binary)")
		sent = tag.RowsAffected()
		w.CloseWithError(err)
		done <- err
	}()
	tag, err := dest.PgConn().CopyFrom(ctx, r, "COPY "+table+" FROM STDIN (FORMAT binary)")
	r.CloseWithError(err)
	sourceErr := <-done
	if err != nil {
		return err
	}
	if sourceErr != nil {
		return sourceErr
	}
	if sent != tag.RowsAffected() {
		return fmt.Errorf("sent %d rows, received %d", sent, tag.RowsAffected())
	}
	fmt.Printf("%s: %d rows\n", table, sent)
	return nil
}
