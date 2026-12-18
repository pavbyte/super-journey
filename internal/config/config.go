package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr               string
	DatabaseURL            string
	PipelineDatabaseURL    string
	KafkaBrokers           []string
	EncryptionKey          string // base64 or hex 32-byte key
	SessionSecret          string
	BootstrapAdminUser     string
	BootstrapAdminPassword string
	PublicBaseURL          string
	PublicWebhookBaseURL   string
	CookieSecure           bool
	DevMode                bool
	Role                   string
	PollConcurrency        int
	DeliveryConcurrency    int
	ShutdownTimeout        time.Duration
}

func Load() (*Config, error) {
	cfg := &Config{
		HTTPAddr:               env("HTTP_ADDR", ":8080"),
		DatabaseURL:            os.Getenv("DATABASE_URL"),
		PipelineDatabaseURL:    os.Getenv("PIPELINE_DATABASE_URL"),
		KafkaBrokers:           splitCSV(env("KAFKA_BROKERS", "localhost:9092")),
		EncryptionKey:          os.Getenv("ENCRYPTION_KEY"),
		SessionSecret:          os.Getenv("SESSION_SECRET"),
		BootstrapAdminUser:     env("BOOTSTRAP_ADMIN_USER", "admin"),
		BootstrapAdminPassword: os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
		PublicBaseURL:          env("PUBLIC_BASE_URL", "http://localhost:8080"),
		PublicWebhookBaseURL:   env("PUBLIC_WEBHOOK_BASE_URL", "http://localhost:8081"),
		CookieSecure:           envBool("COOKIE_SECURE", false),
		DevMode:                envBool("DEV_MODE", true),
		Role:                   env("INGESTRA_ROLE", "server"),
		PollConcurrency:        envInt("POLL_CONCURRENCY", 4),
		DeliveryConcurrency:    envInt("DELIVERY_CONCURRENCY", 8),
		ShutdownTimeout:        time.Duration(envInt("SHUTDOWN_TIMEOUT_SEC", 20)) * time.Second,
	}
	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if strings.TrimSpace(cfg.PipelineDatabaseURL) == "" || cfg.PipelineDatabaseURL == cfg.DatabaseURL {
		return nil, fmt.Errorf("PIPELINE_DATABASE_URL is required and must point to a separate database")
	}
	if cfg.EncryptionKey == "" {
		return nil, fmt.Errorf("ENCRYPTION_KEY is required (32-byte key, base64)")
	}
	if cfg.SessionSecret == "" {
		return nil, fmt.Errorf("SESSION_SECRET is required")
	}
	if cfg.BootstrapAdminPassword == "" {
		return nil, fmt.Errorf("BOOTSTRAP_ADMIN_PASSWORD is required (no default password)")
	}
	return cfg, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envInt(k string, def int) int {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
