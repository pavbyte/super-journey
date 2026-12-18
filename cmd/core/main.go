package main

import (
	"context"
	"sync"

	"github.com/ingestra/ingestra/internal/dataplane"
	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/scheduler"
	"github.com/ingestra/ingestra/internal/tenancy"
)

func main() { dataplane.Main("core", serve) }

func serve(ctx context.Context, rt *dataplane.Runtime) error {
	return rt.Supervise(ctx, func(ctx context.Context, b *tenancy.Binding) error {
		raw, err := b.Kafka.Consumer("ingestra-mapper", []string{events.TopicRaw1d, events.TopicRaw3d, events.TopicRaw7d, events.TopicRaw30d})
		if err != nil {
			return err
		}
		defer raw.Close()
		normalized, err := b.Kafka.Consumer("ingestra-evaluator", []string{events.TopicNormalized})
		if err != nil {
			return err
		}
		defer normalized.Close()
		mapper := events.Processor{DB: b.DB, Kafka: b.Kafka, Log: rt.Log}
		evaluator := events.Evaluator{DB: b.DB, Kafka: b.Kafka, Log: rt.Log}
		cleanup := scheduler.RetentionCleanup{DB: b.DB, Log: rt.Log}
		if b == rt.Platform {
			cleanup.Control = rt.Control
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); defer cancel(); mapper.Run(ctx, raw) }()
		go func() { defer wg.Done(); cleanup.Run(ctx) }()
		evaluator.Run(ctx, normalized)
		cancel()
		wg.Wait()
		return nil
	})
}
