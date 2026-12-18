package main

import (
	"context"

	"github.com/ingestra/ingestra/internal/actions"
	"github.com/ingestra/ingestra/internal/dataplane"
	"github.com/ingestra/ingestra/internal/events"
	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/tenancy"
)

func main() { dataplane.Main("vendorconnect", serve) }

func serve(ctx context.Context, rt *dataplane.Runtime) error {
	return rt.Supervise(ctx, func(ctx context.Context, b *tenancy.Binding) error {
		consumer, err := b.Kafka.Consumer("ingestra-vendorconnect", []string{events.TopicActions})
		if err != nil {
			return err
		}
		defer consumer.Close()
		worker := actions.Worker{
			DB: b.DB, Box: rt.Box, HTTP: httpclient.NewFactory(rt.Config.DevMode),
			Log: rt.Log, Concurrency: rt.Config.DeliveryConcurrency,
		}
		worker.Run(ctx, consumer)
		return nil
	})
}
