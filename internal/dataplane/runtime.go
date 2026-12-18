// Package dataplane manages service lifecycle and independent tenant leases.
package dataplane

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ingestra/ingestra/internal/config"
	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/ingestra/ingestra/internal/tenancy"
)

type Runtime struct {
	Config   *config.Config
	Box      *crypto.Box
	Control  *storage.DB
	Router   *tenancy.Router
	Platform *tenancy.Binding
	Log      *slog.Logger
}

func Main(role string, serve func(context.Context, *Runtime) error) {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", role)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	cfg, err := config.Load()
	if err != nil {
		log.Error("configuration", "err", err)
		os.Exit(1)
	}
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
		log.Error("invalid encryption key")
		os.Exit(1)
	}
	producer, err := kafka.New(cfg.KafkaBrokers)
	if err != nil {
		log.Error("invalid Kafka configuration")
		os.Exit(1)
	}
	defer producer.Close()
	rt := &Runtime{Config: cfg, Box: box, Log: log, Control: control,
		Router:   tenancy.New(control, box, producer, cfg.DevMode, pipeline),
		Platform: &tenancy.Binding{DB: pipeline, Kafka: producer}}
	if err := serve(ctx, rt); err != nil {
		log.Error("service stopped", "err", err)
		os.Exit(1)
	}
}

type generation struct {
	project string
	version int64
}

// One shared platform group, plus one independent group per ready BYO binding.
// Never start a platform consumer for a failed or stale BYO lookup.
func (rt *Runtime) Supervise(ctx context.Context, run func(context.Context, *tenancy.Binding) error) error {
	var wg sync.WaitGroup
	active := make(map[generation]context.CancelFunc)
	done := make(chan generation)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	defer wg.Wait()
	for ctx.Err() == nil {
		want := map[generation]bool{{}: true}
		rows, err := rt.Control.Pool.Query(ctx, `SELECT project_id,version FROM tenant_infra WHERE mode='byo' AND status='ready'`)
		if err == nil {
			for rows.Next() {
				var g generation
				if err = rows.Scan(&g.project, &g.version); err != nil {
					break
				}
				want[g] = true
			}
			rows.Close()
			if err == nil {
				err = rows.Err()
			}
		}
		if err != nil {
			rt.Log.Warn("tenant discovery unavailable")
			want = map[generation]bool{{}: true}
		}
		for g, stop := range active {
			if !want[g] {
				stop()
			}
		}
		for g := range want {
			if active[g] != nil {
				continue
			}
			child, stop := context.WithCancel(ctx)
			active[g] = stop
			wg.Add(1)
			go func(g generation) {
				defer wg.Done()
				defer func() {
					select {
					case done <- g:
					case <-ctx.Done():
					}
				}()
				b := rt.Platform
				if g.project != "" {
					lease, err := rt.Router.Resolve(child, g.project)
					if err != nil {
						rt.Log.Warn("binding unavailable", "project", g.project)
						return
					}
					defer lease.Close()
					if lease.Version != g.version || lease.Kafka.ProjectID != g.project {
						return
					}
					b = lease
				} else {
					setup, cancel := context.WithTimeout(child, 15*time.Second)
					err := b.Kafka.EnsureTopics(setup)
					cancel()
					if err != nil {
						rt.Log.Warn("platform topic setup failed")
						return
					}
				}
				rt.Log.Info("pipeline started", "project", g.project, "generation", g.version)
				if err := run(child, b); err != nil {
					rt.Log.Error("pipeline stopped", "project", g.project)
				}
			}(g)
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return nil
			case g := <-done:
				active[g]()
				delete(active, g)
			case <-tick.C:
				break wait
			}
		}
	}
	return nil
}
