package main

import (
	"context"

	"github.com/ingestra/ingestra/internal/actions"
	"github.com/ingestra/ingestra/internal/dataplane"
	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/polling"
	"github.com/ingestra/ingestra/internal/tenancy"
)

func main() { dataplane.Main("apicaller", serve) }

func serve(ctx context.Context, rt *dataplane.Runtime) error {
	return rt.Supervise(ctx, func(ctx context.Context, b *tenancy.Binding) error {
		consumer, err := b.Kafka.Consumer("ingestra-apicaller", []string{events.TopicActions})
		if err != nil {
			return err
		}
		defer consumer.Close()
		factory := httpclient.NewFactory(rt.Config.DevMode)
		poller := polling.Poller{DB: b.DB, Kafka: b.Kafka, Box: rt.Box, HTTP: factory, Log: rt.Log, Concurrency: rt.Config.PollConcurrency}
		worker := actions.Worker{DB: b.DB, Box: rt.Box, HTTP: factory, Log: rt.Log, Concurrency: rt.Config.DeliveryConcurrency}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan struct{})
		go func() { defer close(done); poller.Run(ctx) }()
		worker.Run(ctx, consumer)
		cancel()
		<-done
		return nil
	})
}
