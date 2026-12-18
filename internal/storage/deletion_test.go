package storage

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestArchiveDependencies(t *testing.T) {
	dsn := os.Getenv("INGESTRA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set INGESTRA_TEST_DATABASE_URL for PostgreSQL tests")
	}
	for _, mode := range []string{"pipeline", "tenant"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			blocked := func(err error, reason string) {
				t.Helper()
				var dep *DependencyError
				if !errors.As(err, &dep) || !strings.Contains(dep.Reference, reason) {
					t.Fatalf("want dependency %q; got %v", reason, err)
				}
			}
			cfg, err := pgxpool.ParseConfig(dsn)
			check(err)
			schema := strings.ToLower(ids.New("deletion"))
			cfg.ConnConfig.RuntimeParams["search_path"] = schema
			pool, err := pgxpool.NewWithConfig(ctx, cfg)
			check(err)
			defer pool.Close()
			db := &DB{Pool: pool}
			exec := func(sql string) { t.Helper(); _, err := pool.Exec(ctx, sql); check(err) }
			exec("CREATE SCHEMA " + schema)
			defer pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
			migrate := func(file string) {
				raw, err := os.ReadFile("../../migrations/" + mode + "/" + file + ".sql")
				check(err)
				up, _, _ := strings.Cut(string(raw), "-- +goose Down")
				exec(strings.ReplaceAll(up, "CREATE EXTENSION IF NOT EXISTS pgcrypto;", ""))
			}
			if mode == "pipeline" {
				migrate("001_init")
				migrate("002_destinations")
				exec(`CREATE TABLE projects(id text primary key); INSERT INTO projects VALUES ('p');
					CREATE TABLE tenant_infra(project_id text,mode text,status text)`)
				db.control = &DB{Pool: pool}
			} else {
				migrate("001_pipeline")
				migrate("002_fence")
				migrate("003_poll_interval")
				exec(`INSERT INTO projects(id,enabled) VALUES ('p',true)`)
			}
			exec(`INSERT INTO credentials(id,project_id,name,kind,encrypted_value,nonce) VALUES ('c','p','key','bearer','abc','abc');
				INSERT INTO proxies(id,project_id,name,kind,host,port,credential_id) VALUES ('x','p','gateway','http','localhost',8080,'c')`)
			deleteCred := func() error { return db.DeleteCredential(ctx, "p", "c", "user") }
			deleteProxy := func() error { return db.DeleteProxy(ctx, "p", "x", "user") }
			blocked(deleteCred(), "gateway")
			d := sources.DefaultPollDraft()
			d.Mapping = &sources.MappingConfig{}
			d.Actions = []sources.ActionConfig{{ProxyRef: "x", CredentialRef: "c", Headers: []sources.KV{{CredentialRef: "c"}}}}
			src, err := db.CreateSource(ctx, "p", "orders", "api_poll", d)
			check(err)
			blocked(deleteProxy(), "draft")
			_, err = db.PublishSource(ctx, "p", src.ID, "user")
			check(err)
			check(db.UpdateSourceDraft(ctx, "p", src.ID, sources.DefaultPollDraft()))
			blocked(deleteProxy(), "published source")
			event := &EventRow{EventID: "e", ProjectID: "p", SourceID: src.ID, ConfigVersion: 1, SourceType: "api_poll", ReceivedAt: time.Now(), Status: "accepted"}
			check(db.AdmitEvent(ctx, event))
			check(db.ArchiveSource(ctx, "p", src.ID, "user"))
			if !errors.Is(db.AdmitEvent(ctx, event), pgx.ErrNoRows) {
				t.Fatal("archived intake accepted")
			}
			if _, err = db.PublishSource(ctx, "p", src.ID, "user"); !errors.Is(err, ErrArchived) {
				t.Fatalf("republish: %v", err)
			}
			if db.SetSourceStatus(ctx, "p", src.ID, "active") == nil {
				t.Fatal("archived source resumed")
			}
			blocked(deleteProxy(), "pending event")
			check(db.InsertChild(ctx, nil, &ChildRow{ChildID: "ch", ParentEventID: "e", ProjectID: "p", SourceID: src.ID, Status: "mapped"}))
			exec("UPDATE event_index SET status='mapped'")
			blocked(deleteProxy(), "pending event")
			check(db.EnqueueJob(ctx, nil, &DeliveryJob{ProjectID: "p", SourceID: src.ID, ConfigVersion: 1, Kind: "http_action", Input: []byte(`{"action":{"proxy_ref":"x","credential_ref":"c"}}`)}))
			exec("UPDATE event_children SET status='evaluated'; UPDATE delivery_jobs SET status='dead_letter'")
			blocked(deleteProxy(), "delivery job")
			exec("UPDATE delivery_jobs SET status='succeeded'")
			check(deleteProxy())
			check(deleteCred())
			if _, err = db.CreateSource(ctx, "p", "stale", "api_poll", d); !errors.Is(err, ErrMissingReference) {
				t.Fatalf("stale save: %v", err)
			}
			var ok bool
			check(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_logs WHERE user_id='user')=3 AND
				NOT EXISTS(SELECT FROM poll_schedules WHERE enabled) AND EXISTS(SELECT FROM source_versions)`).Scan(&ok))
			if !ok {
				t.Fatal("archive audit, history or intake state incorrect")
			}
		})
	}
}
