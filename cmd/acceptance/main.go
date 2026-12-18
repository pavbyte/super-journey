package main

import (
	"context"

	"github.com/ingestra/ingestra/internal/dataplane"
	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/polling"
	"github.com/ingestra/ingestra/internal/tenancy"
)

func main() { dataplane.Main("acceptance", serve) }

func serve(ctx context.Context, rt *dataplane.Runtime) error {
	return rt.Supervise(ctx, func(ctx context.Context, b *tenancy.Binding) error {
		poller := polling.Poller{
			DB: b.DB, Kafka: b.Kafka, Box: rt.Box, HTTP: httpclient.NewFactory(rt.Config.DevMode),
			Log: rt.Log, Concurrency: rt.Config.PollConcurrency,
		}
		poller.Run(ctx)
		return nil
	})
}
