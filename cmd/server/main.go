package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ingestra/ingestra/internal/api"
	"github.com/ingestra/ingestra/internal/config"
	"github.com/ingestra/ingestra/internal/crypto"
	kafkaclient "github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	ctx := context.Background()
	control, err := storage.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("control database unavailable")
		os.Exit(1)
	}
	defer control.Close()
	pipeline, err := storage.ConnectPlatform(ctx, control, cfg.PipelineDatabaseURL)
	if err != nil {
		log.Error("pipeline database unavailable")
		os.Exit(1)
	}
	defer pipeline.Close()

	box, err := crypto.NewBox(cfg.EncryptionKey, "v1")
	if err != nil {
		log.Error("crypto", "err", err)
		os.Exit(1)
	}

	kc, err := kafkaclient.New(cfg.KafkaBrokers)
	if err != nil {
		log.Error("kafka", "err", err)
		os.Exit(1)
	}
	defer kc.Close()
	ensureCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	if err := kc.EnsureTopics(ensureCtx); err != nil {
		log.Warn("ensure topics", "err", err)
	}
	cancel()

	srvAPI := api.NewServer(cfg, control, pipeline, box, kc, log)
	if err := srvAPI.Auth().BootstrapAdmin(ctx, cfg.BootstrapAdminUser, cfg.BootstrapAdminPassword); err != nil {
		log.Error("bootstrap admin", "err", err)
		os.Exit(1)
	}

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srvAPI.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Info("server listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http server", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	log.Info("server stopped")
}
