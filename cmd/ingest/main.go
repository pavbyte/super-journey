package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/ingestra/ingestra/internal/api"
	"github.com/ingestra/ingestra/internal/dataplane"
)

func main() { dataplane.Main("ingest", serve) }

func serve(ctx context.Context, rt *dataplane.Runtime) error {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8081"
	}
	mux := http.NewServeMux()
	mux.Handle("/webhooks/", api.WebhookHandler(rt.Router, rt.Box))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		probe, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if rt.Control.Pool.Ping(probe) != nil || rt.Platform.DB.Pool.Ping(probe) != nil || rt.Platform.Kafka.Ping(probe) != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	})
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	rt.Log.Info("ingress listening", "addr", addr)
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), rt.Config.ShutdownTimeout)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
