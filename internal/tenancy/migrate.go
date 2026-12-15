package tenancy

import (
	"context"
	"errors"

	"github.com/ingestra/ingestra/internal/storage"
	"github.com/ingestra/ingestra/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

var errDedicated = errors.New("use an empty dedicated Postgres database or this project's existing tenant database")

// Claim an empty database before Goose creates its version table. The marker
// survives a failed migration so only this project can resume provisioning.
func checkOwner(ctx context.Context, db *storage.DB, project string, claim bool) error {
	return db.WithTx(ctx, func(tx pgx.Tx) error {
		if claim {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(72962072)`); err != nil {
				return errDedicated
			}
		}
		var empty, owned bool
		if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (
			SELECT 1 FROM pg_class WHERE relnamespace='public'::regnamespace
		), to_regclass('public.ingestra_owner') IS NOT NULL AND
			to_regclass('public.tenant_infra') IS NULL AND to_regclass('public.users') IS NULL`).Scan(&empty, &owned); err != nil {
			return errDedicated
		}
		if empty {
			if !claim {
				return nil
			}
			if _, err := tx.Exec(ctx, `CREATE TABLE public.ingestra_owner (
				singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton), project_id TEXT NOT NULL)`); err != nil {
				return errDedicated
			}
			if _, err := tx.Exec(ctx, `INSERT INTO public.ingestra_owner(project_id) VALUES ($1)`, project); err != nil {
				return errDedicated
			}
			return nil
		}
		if !owned {
			return errDedicated
		}
		return verifyOwner(ctx, tx, project)
	})
}

func verifyOwner(ctx context.Context, q querier, project string) error {
	var id string
	if err := q.QueryRow(ctx, `SELECT project_id FROM public.ingestra_owner WHERE singleton
		AND to_regclass('public.tenant_infra') IS NULL AND to_regclass('public.users') IS NULL`).Scan(&id); err != nil || id != project {
		return errDedicated
	}
	return nil
}

func migrate(ctx context.Context, db *storage.DB, project string) error {
	if checkOwner(ctx, db, project, true) != nil {
		return errDedicated
	}
	// Validate ownership on every new migration connection, even after reconnect.
	sqlDB := stdlib.OpenDB(*db.Pool.Config().ConnConfig, stdlib.OptionAfterConnect(func(ctx context.Context, conn *pgx.Conn) error {
		return verifyOwner(ctx, conn, project)
	}))
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.Tenant(), goose.WithDisableGlobalRegistry(true))
	failed := errors.New("tenant database migration failed")
	if err != nil {
		return failed
	}
	if _, err := provider.Up(ctx); err != nil {
		return failed
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO public.projects(id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, project); err != nil {
		return failed
	}
	return nil
}
