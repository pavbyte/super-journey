package tenancy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func testBox(t *testing.T) *crypto.Box {
	t.Helper()
	box, err := crypto.NewBox(strings.Repeat("!", 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestInput(t *testing.T) {
	var in Input
	if err := json.Unmarshal([]byte(`{"mode":"byo","pg_host":"postgres","pg_port":5432,
		"pg_database":"tenant","pg_user":"tenant","pg_password":"secret","pg_tls":true,
		"kafka_brokers":["kafka:9092"],"kafka_tls":true,"sasl_user":"u","sasl_password":"p",
		"topic_prefix":"custom."}`), &in); err != nil {
		t.Fatal(err)
	}
	if err := in.validate(false); err != nil {
		t.Fatal(err)
	}
	if in.prefix("a") == in.prefix("b") || !strings.HasPrefix(in.prefix("a"), "custom.") || !strings.HasSuffix(in.prefix("a"), ".") {
		t.Fatal("topic namespace is not project scoped")
	}
	for _, change := range []func(*Input){
		func(i *Input) { i.PGHost = "/tmp" },
		func(i *Input) { i.PGPort = 65536 },
		func(i *Input) { i.PGTLS = false },
		func(i *Input) { i.KafkaTLS = false },
		func(i *Input) { i.KafkaBrokers = []string{"host"} },
		func(i *Input) { i.SASLUser = "" },
		func(i *Input) { i.TopicPrefix = "x/y" },
		func(i *Input) { i.Mode = "" },
	} {
		bad := in
		change(&bad)
		if bad.validate(false) == nil {
			t.Fatal("accepted invalid configuration")
		}
	}
	for _, addr := range []string{"127.0.0.1:123", "10.0.0.1:456", "[::1]:123", "169.254.169.254:80", "[::ffff:192.168.0.1]:5432"} {
		if publicOnly(t.Context(), "tcp", addr, nil) == nil {
			t.Fatalf("accepted %s", addr)
		}
	}
}

func TestBindingAuthentication(t *testing.T) {
	r := New(nil, testBox(t), nil, true, nil)
	rec := record{key: key{"one", 2}, keyID: r.box.KeyID()}
	raw, err := json.Marshal(envelope{rec.key, Input{Mode: "byo", PGPassword: "sensitive"}})
	if err != nil {
		t.Fatal(err)
	}
	rec.ciphertext, rec.nonce, err = r.box.Encrypt(raw)
	if err != nil {
		t.Fatal(err)
	}
	if in, err := r.decode(rec); err != nil || in.PGPassword != "sensitive" {
		t.Fatal("decrypt failed")
	}
	for _, change := range []func(*record){
		func(v *record) { v.Project = "two" },
		func(v *record) { v.Version++ },
		func(v *record) { v.nonce = nil },
		func(v *record) { v.keyID = "different" },
	} {
		bad := rec
		change(&bad)
		if _, err := r.decode(bad); !errors.Is(err, errBinding) {
			t.Fatal("accepted invalid binding")
		}
	}
}

// Opt in with a disposable Postgres admin URL (CREATE DATABASE required)
// and Kafka broker. Creates project-specific Kafka topics on that broker.
func TestRouterIntegration(t *testing.T) {
	adminURL, broker := os.Getenv("TENANCY_TEST_PG"), os.Getenv("TENANCY_TEST_KAFKA")
	if adminURL == "" || broker == "" {
		t.Skip("set TENANCY_TEST_PG and TENANCY_TEST_KAFKA")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := url.Parse(adminURL)
	check(err)
	if (cfg.Scheme != "postgres" && cfg.Scheme != "postgresql") || cfg.Query().Has("dbname") || cfg.Query().Has("database") {
		t.Fatal("use a Postgres URL with the database in the path")
	}
	admin, err := pgx.Connect(ctx, adminURL)
	check(err)
	defer admin.Close(context.Background())
	c := admin.Config()
	newDatabase := func() string {
		name := strings.ToLower(ids.New("test"))
		quoted := pgx.Identifier{name}.Sanitize()
		_, err := admin.Exec(ctx, "CREATE DATABASE "+quoted)
		check(err)
		t.Cleanup(func() {
			cleanup, err := pgx.Connect(context.Background(), adminURL)
			if err != nil {
				t.Error(err)
				return
			}
			defer cleanup.Close(context.Background())
			if _, err = cleanup.Exec(context.Background(), "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
				t.Error(err)
			}
		})
		return name
	}
	databaseURL := func(name string) string {
		u := *cfg
		u.Path = "/" + name
		return u.String()
	}
	migrateDB := func(name, dir string) {
		t.Helper()
		db, err := storage.Connect(ctx, databaseURL(name))
		check(err)
		defer db.Close()
		sqlDB := stdlib.OpenDBFromPool(db.Pool)
		defer sqlDB.Close()
		provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, os.DirFS("../../migrations/"+dir))
		check(err)
		_, err = provider.Up(ctx)
		check(err)
	}
	controlName, pipelineName := newDatabase(), newDatabase()
	migrateDB(controlName, "control")
	migrateDB(pipelineName, "pipeline")
	db, err := storage.Connect(ctx, databaseURL(controlName))
	check(err)
	defer db.Close()
	if duplicate, err := storage.ConnectPlatform(ctx, db, databaseURL(controlName)); err == nil {
		duplicate.Close()
		t.Fatal("accepted control database as platform pipeline")
	}
	pipeline, err := storage.ConnectPlatform(ctx, db, databaseURL(pipelineName))
	check(err)
	defer pipeline.Close()
	pool := db.Pool
	var split bool
	check(pool.QueryRow(ctx, `SELECT to_regclass('sources') IS NULL AND to_regclass('delivery_jobs') IS NULL
		AND to_regclass('credentials') IS NULL`).Scan(&split))
	if !split {
		t.Fatal("pipeline tables present in control database")
	}
	check(pipeline.Pool.QueryRow(ctx, `SELECT to_regclass('projects') IS NULL AND to_regclass('users') IS NULL
		AND to_regclass('sessions') IS NULL AND to_regclass('project_members') IS NULL
		AND to_regclass('tenant_infra') IS NULL AND to_regclass('tenant_byo_bindings') IS NULL
		AND to_regclass('audit_logs') IS NOT NULL`).Scan(&split))
	if !split {
		t.Fatal("unexpected platform pipeline schema")
	}
	project := ids.New("prj")
	_, err = pool.Exec(ctx, `INSERT INTO projects(id,name) VALUES ($1,'one'),('other','two')`, project)
	check(err)
	platform := &kafka.Client{}
	r := New(db, testBox(t), platform, true, pipeline)
	b, err := r.Resolve(ctx, project)
	check(err)
	if b.DB != pipeline || b.Kafka != platform || b.Version != 0 {
		t.Fatal("incorrect platform routing")
	}
	b.Close()
	if _, err = r.Resolve(ctx, "unknown"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unknown project routed")
	}
	in := Input{Mode: "byo", PGHost: c.Host, PGPort: int(c.Port), PGDatabase: newDatabase(),
		PGUser: c.User, PGPassword: c.Password, KafkaBrokers: []string{broker}}
	bad := in
	for _, name := range []string{pipelineName, controlName} {
		bad.PGDatabase = name
		if !errors.Is(r.Test(ctx, project, bad), errDedicated) {
			t.Fatalf("non-dedicated database %s not rejected", name)
		}
	}
	check(r.Test(ctx, project, in))
	_, err = pipeline.Pool.Exec(ctx, `INSERT INTO sources(id,project_id,name,source_type)
		VALUES ('early',$1,'early','webhook')`, project)
	check(err)
	_, err = pipeline.PublishSource(ctx, project, "early", "control-user")
	check(err)
	if err := r.Apply(ctx, project, in); !errors.Is(err, errBusy) {
		t.Fatalf("active platform source should prevent switch: %v", err)
	}
	check(pipeline.SetSourceStatus(ctx, project, "early", "paused"))
	_, err = pipeline.Pool.Exec(ctx, `INSERT INTO delivery_jobs
		(id,project_id,source_id,processing_id,binding_or_action_id,kind,config_version,input,correlation_id)
		VALUES ('job',$1,'early','processing','action','http_action',1,'{}','correlation')`, project)
	check(err)
	if err := r.Apply(ctx, project, in); !errors.Is(err, errBusy) {
		t.Fatalf("pending platform delivery should prevent switch: %v", err)
	}
	_, err = pipeline.Pool.Exec(ctx, `UPDATE delivery_jobs SET status='succeeded' WHERE id='job'`)
	check(err)
	check(r.Apply(ctx, project, in))
	if _, err = pipeline.PublishSource(ctx, project, "early", "control-user"); err == nil {
		t.Fatal("stale platform publish succeeded")
	}
	if err = pipeline.SetSourceStatus(ctx, project, "early", "active"); err == nil {
		t.Fatal("stale platform resume succeeded")
	}
	if err = pipeline.EnqueueJob(ctx, nil, &storage.DeliveryJob{ProjectID: project}); !errors.Is(err, storage.ErrInactivePlatform) {
		t.Fatalf("expected inactive platform enqueue rejection, got %v", err)
	}
	if err = pipeline.ManualRetryJob(ctx, project, "job"); !errors.Is(err, storage.ErrInactivePlatform) {
		t.Fatalf("expected inactive platform retry rejection, got %v", err)
	}
	status, err := r.Status(ctx, project)
	check(err)
	if status.Status != "ready" || status.Mode != "byo" || status.TopicPrefix != in.prefix(project) || status.LastCheckedAt == nil {
		t.Fatal("bad status")
	}
	rec, err := load(ctx, pool, project)
	check(err)
	if bytes.Contains(rec.ciphertext, []byte(in.PGDatabase)) {
		t.Fatal("plaintext stored")
	}
	leases := make(chan *Binding, 8)
	for range cap(leases) {
		go func() {
			b, err := r.Resolve(ctx, project)
			if err != nil {
				t.Error(err)
			}
			leases <- b
		}()
	}
	one := <-leases
	if one == nil {
		t.Fatal("missing first lease")
	}
	defer one.Close()
	for i := 1; i < cap(leases); i++ {
		other := <-leases
		if other == nil || one.DB != other.DB || one.Kafka != other.Kafka {
			t.Fatal("concurrent resolves did not share clients")
		}
		other.Close()
		other.Close()
	}
	if one.DB == db || one.DB == pipeline || one.Kafka.ProjectID != project || one.Kafka.Prefix != status.TopicPrefix || len(one.Kafka.Opts) == 0 {
		t.Fatal("incorrect BYO routing or caching")
	}
	var isolated bool
	check(one.DB.Pool.QueryRow(ctx, `SELECT current_database()=$1 AND to_regclass('users') IS NULL
		AND to_regclass('sessions') IS NULL AND to_regclass('tenant_infra') IS NULL AND to_regclass('destinations') IS NOT NULL`, in.PGDatabase).Scan(&isolated))
	if !isolated {
		t.Fatal("unexpected tenant schema")
	}
	if !errors.Is(r.Apply(ctx, "other", in), errDedicated) {
		t.Fatal("tenant database reused")
	}
	if _, err = r.Resolve(ctx, "other"); !errors.Is(err, errBinding) {
		t.Fatal("failed BYO silently fell back")
	}
	_, err = one.DB.Pool.Exec(ctx, `INSERT INTO sources(id,project_id,name,source_type,status,active_version)
		VALUES ('source',$1,'x','webhook','active',1)`, project)
	check(err)
	if err := r.Apply(ctx, project, Input{Mode: "platform"}); !errors.Is(err, errBusy) {
		t.Fatalf("active BYO source should prevent switch: %v", err)
	}
	_, err = one.DB.Pool.Exec(ctx, `UPDATE sources SET status='paused'`)
	check(err)
	if !errors.Is(r.Apply(ctx, project, bad), errDedicated) {
		t.Fatal("invalid replacement accepted")
	}
	if _, err = r.Resolve(ctx, project); !errors.Is(err, errBinding) {
		t.Fatal("old cache used after failed replacement")
	}
	check(r.Apply(ctx, project, in))
	check(r.Apply(ctx, project, Input{Mode: "platform"}))
	if _, err = one.DB.Pool.Exec(ctx, `UPDATE sources SET status='active'`); err == nil {
		t.Fatal("stale BYO publish succeeded")
	}
	final, err := r.Resolve(ctx, project)
	check(err)
	defer final.Close()
	if final.DB != pipeline || final.Version <= one.Version {
		t.Fatal("stale binding after switch")
	}
	check(final.DB.SetSourceStatus(ctx, project, "early", "active"))
	var audited bool
	check(pool.QueryRow(ctx, `SELECT count(DISTINCT action)=3 FROM audit_logs WHERE project_id=$1
		AND action IN ('infra.test','infra.connect','infra.migrate')`, project).Scan(&audited))
	if !audited {
		t.Fatal("missing audit records")
	}
}
