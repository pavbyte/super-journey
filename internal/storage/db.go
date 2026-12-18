package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	Pool *pgxpool.Pool
	// Only the shared platform pipeline needs a remote binding check.
	control *DB
}

// ConnectPlatform rejects swapped, legacy mixed, and BYO databases, even
// when different connection strings happen to point to the same database.
func ConnectPlatform(ctx context.Context, control *DB, url string) (*DB, error) {
	var ok bool
	if err := control.Pool.QueryRow(ctx, `SELECT to_regclass('public.tenant_infra') IS NOT NULL
		AND to_regclass('public.ingestra_split_incomplete') IS NULL
		AND to_regclass('public.sources') IS NULL`).Scan(&ok); err != nil {
		return nil, fmt.Errorf("check control schema: %w", err)
	}
	if !ok {
		return nil, fmt.Errorf("DATABASE_URL needs the control-only schema; check migrations and legacy cutover")
	}
	pipeline, err := Connect(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect platform pipeline: %w", err)
	}
	err = pipeline.Pool.QueryRow(ctx, `SELECT to_regclass('public.sources') IS NOT NULL
		AND to_regclass('public.ingestra_split_incomplete') IS NULL
		AND to_regclass('public.delivery_jobs') IS NOT NULL
		AND to_regclass('public.projects') IS NULL
		AND to_regclass('public.ingestra_owner') IS NULL
		AND to_regclass('public.users') IS NULL`).Scan(&ok)
	if err != nil || !ok {
		pipeline.Close()
		if err != nil {
			return nil, fmt.Errorf("check pipeline schema: %w", err)
		}
		return nil, fmt.Errorf("PIPELINE_DATABASE_URL needs the shared pipeline schema; check migrations")
	}
	pipeline.control = control
	return pipeline, nil
}

func Connect(ctx context.Context, databaseURL string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 20
	cfg.MinConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &DB{Pool: pool}, nil
}

func (d *DB) Close() { d.Pool.Close() }

var ErrInactivePlatform = errors.New("platform binding is not active")

type projectTx struct {
	pgx.Tx
	project string
}

// WithProjectTx holds a shared control lock until the pipeline commit.
// The switch path locks the same project FOR UPDATE before checking idle.
// Read the binding in a second statement so a wait sees the winner's commit,
// including the first switch, when no tenant_infra row existed yet.
func (d *DB) WithProjectTx(ctx context.Context, project string, fn func(pgx.Tx) error) error {
	if d.control == nil {
		return d.WithTx(ctx, fn) // BYO uses its local transactional triggers.
	}
	return d.control.WithTx(ctx, func(gate pgx.Tx) error {
		var id string
		err := gate.QueryRow(ctx, `SELECT id FROM projects WHERE id=$1 FOR SHARE`, project).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInactivePlatform
		}
		if err != nil {
			return err
		}
		var active bool
		if err := gate.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM tenant_infra
			WHERE project_id=$1 AND (mode <> 'platform' OR status <> 'ready'))`, project).Scan(&active); err != nil {
			return err
		}
		if !active {
			return ErrInactivePlatform
		}
		return d.WithTx(ctx, func(tx pgx.Tx) error {
			return fn(projectTx{Tx: tx, project: project})
		})
	})
}

func (d *DB) WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
