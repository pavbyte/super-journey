package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

type target struct {
	role string
	dir  string
	db   *sql.DB
}

func run() error {
	root, command := "migrations", "up"
	args := os.Args[1:]
	if len(args) == 2 {
		root, args = args[0], args[1:]
	}
	if len(args) == 1 {
		command = args[0]
	}
	if len(args) > 1 || (command != "up" && command != "down" && command != "status" && command != "split-v5") {
		return fmt.Errorf("usage: migrate [migration-root] [up|down|status|split-v5]")
	}
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if os.Getenv("DATABASE_URL") == "" || os.Getenv("PIPELINE_DATABASE_URL") == "" ||
		os.Getenv("DATABASE_URL") == os.Getenv("PIPELINE_DATABASE_URL") {
		return fmt.Errorf("DATABASE_URL and PIPELINE_DATABASE_URL must specify separate databases")
	}
	control, err := open("DATABASE_URL")
	if err != nil {
		return err
	}
	defer control.Close()
	pipeline, err := open("PIPELINE_DATABASE_URL")
	if err != nil {
		return err
	}
	defer pipeline.Close()
	targets := []target{
		{"control", filepath.Join(root, "control"), control},
		{"pipeline", filepath.Join(root, "pipeline"), pipeline},
	}
	for _, t := range targets {
		if err := t.check(command == "split-v5"); err != nil {
			return fmt.Errorf("%s: %w", t.role, err)
		}
	}
	if command == "split-v5" {
		return splitV5(context.Background(), targets)
	}
	for _, t := range targets {
		fmt.Fprintln(os.Stderr, t.role, command)
		switch command {
		case "up":
			// Recheck after control setup in case both URLs alias one database.
			if err = t.check(false); err == nil {
				err = goose.Up(t.db, t.dir)
			}
		case "down":
			err = goose.Down(t.db, t.dir)
		case "status":
			err = goose.Status(t.db, t.dir)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", t.role, err)
		}
	}
	return nil
}

func open(key string) (*sql.DB, error) {
	db, err := sql.Open("pgx", os.Getenv(key))
	if err != nil {
		return nil, err
	}
	for range 30 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = db.PingContext(ctx)
		cancel()
		if err == nil {
			return db, nil
		}
		time.Sleep(time.Second)
	}
	db.Close()
	return nil, fmt.Errorf("%s: %w", key, err)
}

func (t target) check(fresh bool) error {
	var control, pipeline, incomplete, occupied bool
	err := t.db.QueryRow(`SELECT
		to_regclass('projects') IS NOT NULL OR to_regclass('users') IS NOT NULL,
		to_regclass('sources') IS NOT NULL OR to_regclass('delivery_jobs') IS NOT NULL,
		to_regclass('ingestra_split_incomplete') IS NOT NULL,
		EXISTS (SELECT FROM pg_tables WHERE schemaname = current_schema())`).
		Scan(&control, &pipeline, &incomplete, &occupied)
	if err != nil {
		return err
	}
	switch {
	case incomplete:
		return fmt.Errorf("incomplete split; retry split-v5 with two new empty databases")
	case control && pipeline:
		return fmt.Errorf("mixed or dedicated schema detected; for legacy v5 stop writers and run split-v5 into fresh databases")
	case fresh && occupied:
		return fmt.Errorf("split-v5 requires empty destinations")
	case t.role == "control" && pipeline, t.role == "pipeline" && control:
		return fmt.Errorf("wrong database role")
	}
	return nil
}
