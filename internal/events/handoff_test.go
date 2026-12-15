package events

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestRejectForeignEventsBeforeLookup(t *testing.T) {
	c := &kafka.Client{ProjectID: "tenant"}
	rec := &kgo.Record{Value: []byte(`{"project_id":"other"}`)}
	if err := (&Processor{Kafka: c}).handleRaw(t.Context(), c, rec); err != nil {
		t.Fatal(err)
	}
	if err := (&Evaluator{Kafka: c}).handleNormalized(t.Context(), c, rec); err != nil {
		t.Fatal(err)
	}
}

func TestActionHandoff(t *testing.T) {
	dsn := os.Getenv("INGESTRA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set INGESTRA_TEST_DATABASE_URL to run Postgres handoff test")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	check(err)
	schema := strings.ToLower(ids.New("handoff"))
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	check(err)
	defer pool.Close()
	db := &storage.DB{Pool: pool}
	exec := func(sql string) {
		t.Helper()
		_, err := pool.Exec(ctx, sql)
		check(err)
	}
	exec("CREATE SCHEMA " + schema)
	defer pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	migration, err := os.ReadFile("../../migrations/001_init.sql")
	check(err)
	up, _, _ := strings.Cut(string(migration), "-- +goose Down")
	exec(strings.ReplaceAll(up, "CREATE EXTENSION IF NOT EXISTS pgcrypto;", ""))
	exec(`INSERT INTO projects(id,name) VALUES ('p','project');
		INSERT INTO sources(id,project_id,name,source_type) VALUES ('s','p','src','webhook');
		INSERT INTO source_versions(source_id,version,snapshot) VALUES
		('s',1,'{"triggers":[{"id":"t","actions":["a"]}],"actions":[{"id":"a"}]}')`)
	c := &kafka.Client{ProjectID: "p"}
	e := &Evaluator{DB: db, Kafka: c}
	record := &kgo.Record{Value: []byte(`{"project_id":"p","source_id":"s","child_id":"child","config_version":1,"mapped":{"k":1}}`)}
	for range 2 {
		check(e.handleNormalized(ctx, c, record))
	}
	claim := func(project string, want int) []storage.DeliveryJob {
		t.Helper()
		jobs, err := db.ClaimJobs(ctx, project, "test", 10, time.Minute)
		check(err)
		if len(jobs) != want {
			t.Fatalf("claimed %d jobs, want %d", len(jobs), want)
		}
		return jobs
	}
	reserve := func(project string, want int) []storage.ActionRef {
		t.Helper()
		refs, err := db.ReserveActions(ctx, project)
		check(err)
		if len(refs) != want {
			t.Fatalf("reserved %d jobs, want %d", len(refs), want)
		}
		return refs
	}
	claim("", 0)
	reserve("other", 0)
	ref := reserve("p", 1)[0]
	reserve("p", 0)
	// Simulate a core crash before the send and subsequent reservation expiry.
	exec("UPDATE delivery_jobs SET next_attempt_at=now()")
	check(db.ReceiveAction(ctx, storage.ActionRef{ProjectID: "other", JobID: ref.JobID}))
	claim("", 0)
	if reserve("", 1)[0] != ref {
		t.Fatal("republication lost original job identity")
	}
	check(db.ReceiveAction(ctx, ref))
	claim("other", 0)
	job := claim("p", 1)[0]
	check(db.RetryJob(ctx, job, time.Hour, "network"))
	check(db.ReceiveAction(ctx, ref))
	claim("", 0)
	exec("UPDATE delivery_jobs SET next_attempt_at=now()")
	retry := claim("", 1)[0]
	if retry.AttemptCount != 2 {
		t.Fatal("lost attempt count")
	}
	check(db.CompleteJob(ctx, job, "failed", nil)) // stale worker
	check(db.CompleteJob(ctx, retry, "succeeded", nil))
	check(db.ReceiveAction(ctx, ref))
	claim("", 0)
	reserve("", 0)
	jobs, err := db.ListJobs(ctx, "p", 10)
	check(err)
	if len(jobs) != 1 || jobs[0].Status != "succeeded" {
		t.Fatal("incorrect terminal state")
	}
}
