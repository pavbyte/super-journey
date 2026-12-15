package tenancy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/ids"
	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	r := New(nil, testBox(t), nil, true)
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
	url, broker := os.Getenv("TENANCY_TEST_PG"), os.Getenv("TENANCY_TEST_KAFKA")
	if url == "" || broker == "" {
		t.Skip("set TENANCY_TEST_PG and TENANCY_TEST_KAFKA")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	admin, err := pgx.Connect(ctx, url)
	check(err)
	defer admin.Close(context.Background())
	c := admin.Config()
	newDatabase := func() string {
		name := strings.ToLower(ids.New("test"))
		quoted := pgx.Identifier{name}.Sanitize()
		_, err := admin.Exec(ctx, "CREATE DATABASE "+quoted)
		check(err)
		t.Cleanup(func() {
			cleanup, err := pgx.Connect(context.Background(), url)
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
	cfg, err := pgxpool.ParseConfig(url)
	check(err)
	cfg.ConnConfig.Database = newDatabase()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	check(err)
	defer pool.Close()
	db := &storage.DB{Pool: pool}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, os.DirFS("../../migrations"))
	check(err)
	_, err = provider.Up(ctx)
	check(err)
	project := ids.New("prj")
	_, err = pool.Exec(ctx, `INSERT INTO projects(id,name) VALUES ($1,'one'),('other','two')`, project)
	check(err)
	platform := &kafka.Client{}
	r := New(db, testBox(t), platform, true)
	b, err := r.Resolve(ctx, project)
	check(err)
	if b.DB != db || b.Kafka != platform || b.Version != 0 {
		t.Fatal("incorrect platform routing")
	}
	b.Close()
	if _, err = r.Resolve(ctx, "unknown"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unknown project routed")
	}
	in := Input{Mode: "byo", PGHost: c.Host, PGPort: int(c.Port), PGDatabase: newDatabase(),
		PGUser: c.User, PGPassword: c.Password, KafkaBrokers: []string{broker}}
	bad := in
	bad.PGDatabase = cfg.ConnConfig.Database
	if !errors.Is(r.Test(ctx, project, bad), errDedicated) {
		t.Fatal("control database not rejected")
	}
	check(r.Test(ctx, project, in))
	check(r.Apply(ctx, project, in))
	if _, err = pool.Exec(ctx, `INSERT INTO sources(id,project_id,name,source_type,status,active_version)
		VALUES ('late',$1,'late','webhook','active',1)`, project); err == nil {
		t.Fatal("stale platform publish succeeded")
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
	if one.DB == db || one.Kafka.ProjectID != project || one.Kafka.Prefix != status.TopicPrefix || len(one.Kafka.Opts) == 0 {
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
	if r.Apply(ctx, project, Input{Mode: "platform"}) == nil {
		t.Fatal("active source switch allowed")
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
	if final.DB != db || final.Version <= one.Version {
		t.Fatal("stale binding after switch")
	}
	var audited bool
	check(pool.QueryRow(ctx, `SELECT count(DISTINCT action)=3 FROM audit_logs WHERE project_id=$1
		AND action IN ('infra.test','infra.connect','infra.migrate')`, project).Scan(&audited))
	if !audited {
		t.Fatal("missing audit records")
	}
}
