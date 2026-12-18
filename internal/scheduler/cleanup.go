package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/ingestra/ingestra/internal/storage"
)

// RetentionCleanup periodically removes expired samples and aged history rows.
type RetentionCleanup struct {
	Control *storage.DB // Only the shared platform worker cleans up sessions.
	DB      *storage.DB
	Log     *slog.Logger
}

func (c *RetentionCleanup) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	c.once(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.once(ctx)
		}
	}
}

func (c *RetentionCleanup) once(ctx context.Context) {
	if _, err := c.DB.Pool.Exec(ctx, `DELETE FROM sample_payloads WHERE expires_at < now()`); err != nil {
		c.Log.Error("cleanup samples", "err", err)
	}
	if c.Control != nil {
		if _, err := c.Control.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
			c.Log.Error("cleanup sessions", "err", err)
		}
	}
	// Bound high-volume history (defaults suitable for local/dev).
	if _, err := c.DB.Pool.Exec(ctx, `
		DELETE FROM delivery_attempts WHERE started_at < now() - interval '30 days'`); err != nil {
		c.Log.Error("cleanup attempts", "err", err)
	}
	if _, err := c.DB.Pool.Exec(ctx, `
		DELETE FROM poll_executions WHERE started_at < now() - interval '30 days'`); err != nil {
		c.Log.Error("cleanup poll executions", "err", err)
	}
	if _, err := c.DB.Pool.Exec(ctx, `
		DELETE FROM processed_events WHERE processed_at < now() - interval '14 days'`); err != nil {
		c.Log.Error("cleanup processed ledger", "err", err)
	}
}
