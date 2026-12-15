package tenancy

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

type Input struct {
	Mode         string   `json:"mode"`
	PGHost       string   `json:"pg_host"`
	PGPort       int      `json:"pg_port"`
	PGDatabase   string   `json:"pg_database"`
	PGUser       string   `json:"pg_user"`
	PGPassword   string   `json:"pg_password"`
	PGTLS        bool     `json:"pg_tls"`
	KafkaBrokers []string `json:"kafka_brokers"`
	KafkaTLS     bool     `json:"kafka_tls"`
	SASLUser     string   `json:"sasl_user"`
	SASLPassword string   `json:"sasl_password"`
	TopicPrefix  string   `json:"topic_prefix"`
	CACert       string   `json:"ca_cert"`
}

var (
	hostName   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$`)
	prefixName = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,127}$`)
	errPG      = errors.New("tenant Postgres connection or ownership check failed")
	errKafka   = errors.New("tenant Kafka connection failed")
)

func validHost(host string) bool {
	return hostName.MatchString(host) || net.ParseIP(host) != nil
}

func (in Input) validate(dev bool) error {
	if in.Mode == "platform" {
		return nil
	}
	if in.Mode != "byo" {
		return errors.New("mode must be platform or byo")
	}
	if !validHost(in.PGHost) || in.PGPort < 1 || in.PGPort > 65535 ||
		strings.TrimSpace(in.PGDatabase) == "" || strings.TrimSpace(in.PGUser) == "" ||
		strings.ContainsAny(in.PGDatabase+in.PGUser+in.PGPassword, "\x00") {
		return errors.New("invalid Postgres connection fields")
	}
	if !dev && (!in.PGTLS || !in.KafkaTLS) {
		return errors.New("Postgres and Kafka TLS are required outside development")
	}
	if (in.SASLUser == "") != (in.SASLPassword == "") || strings.ContainsAny(in.SASLUser+in.SASLPassword, "\x00") {
		return errors.New("provide both SASL username and password")
	}
	if len(in.KafkaBrokers) == 0 || len(in.KafkaBrokers) > 32 {
		return errors.New("provide 1 to 32 Kafka brokers")
	}
	for _, addr := range in.KafkaBrokers {
		host, port, err := net.SplitHostPort(addr)
		n, parseErr := strconv.ParseUint(port, 10, 16)
		if err != nil || !validHost(host) || parseErr != nil || n == 0 {
			return errors.New("Kafka brokers must be host:port")
		}
	}
	if in.TopicPrefix != "" && !prefixName.MatchString(in.TopicPrefix) {
		return errors.New("invalid topic prefix")
	}
	return nil
}

// The fixed-length final component prevents a custom base from selecting
// another project's namespace, including when brokers are shared.
func (in Input) prefix(project string) string {
	base := strings.TrimRight(in.TopicPrefix, ".")
	if base == "" {
		base = "ingestra"
	}
	return fmt.Sprintf("%s.%x.", base, sha256.Sum256([]byte(project)))
}

// Check the resolved address on every dial, including broker metadata redirects.
func publicOnly(_ context.Context, _, addr string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(addr)
	ip := ap.Addr().Unmap()
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() ||
		netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
		return errors.New("non-public tenant endpoint")
	}
	return nil
}

func (r *Router) postgres(ctx context.Context, project string, in Input, provision bool) (*storage.DB, *tls.Config, *net.Dialer, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if in.CACert != "" {
		tlsCfg.RootCAs = x509.NewCertPool()
		if !tlsCfg.RootCAs.AppendCertsFromPEM([]byte(in.CACert)) {
			return nil, nil, nil, errors.New("invalid CA certificate")
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !r.dev {
		dialer.ControlContext = publicOnly
	}
	cfg, err := pgxpool.ParseConfig("sslmode=disable")
	if err != nil {
		return nil, nil, nil, errPG
	}
	c := cfg.ConnConfig
	c.Host, c.Port, c.Database = in.PGHost, uint16(in.PGPort), in.PGDatabase
	c.User, c.Password = in.PGUser, in.PGPassword
	c.Fallbacks, c.DialFunc, c.ConnectTimeout = nil, dialer.DialContext, 5*time.Second
	c.RuntimeParams = map[string]string{"search_path": "public"}
	if in.PGTLS {
		c.TLSConfig = tlsCfg.Clone()
		c.TLSConfig.ServerName = in.PGHost
	}
	cfg.MaxConns, cfg.MinConns = 5, 0
	if !provision {
		cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			if verifyOwner(ctx, conn, project) != nil {
				return errPG
			}
			var ok bool
			if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.projects
				WHERE singleton AND id=$1) AND to_regclass('public.tenant_infra') IS NULL`, project).Scan(&ok); err != nil || !ok {
				return errPG
			}
			return nil
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, nil, nil, errPG
	}
	if pool.Ping(ctx) != nil {
		pool.Close()
		return nil, nil, nil, errPG
	}
	return &storage.DB{Pool: pool}, tlsCfg, dialer, nil
}

func (r *Router) connect(ctx context.Context, project string, in Input, provision bool) (*resources, error) {
	if err := in.validate(r.dev); err != nil {
		return nil, err
	}
	db, tlsCfg, dialer, err := r.postgres(ctx, project, in, provision)
	if err != nil {
		return nil, err
	}
	dial := dialer.DialContext
	if in.KafkaTLS {
		dial = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext
	}
	opts := []kgo.Opt{kgo.Dialer(dial)}
	if in.SASLUser != "" {
		opts = append(opts, kgo.SASL(plain.Auth{User: in.SASLUser, Pass: in.SASLPassword}.AsMechanism()))
	}
	client, err := kafka.New(in.KafkaBrokers, opts...)
	if err != nil {
		db.Close()
		return nil, errKafka
	}
	client.ProjectID, client.Prefix = project, in.prefix(project)
	res := &resources{db: db, kafka: client}
	if client.Ping(ctx) != nil {
		res.close()
		return nil, errKafka
	}
	return res, nil
}
