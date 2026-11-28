package jobs

import (
	"context"
	"log/slog"
	"time"
)

const emailWorkerInterval = 2 * time.Second

// EmailProcessor claims and processes a bounded batch of work in MongoDB.
type EmailProcessor interface {
	ProcessEmailJobs(ctx context.Context) (int, error)
}

// RunEmailWorker processes due account emails until the server shuts down.
func RunEmailWorker(ctx context.Context, processor EmailProcessor, ticks <-chan time.Time, log *slog.Logger) {
	if ticks == nil {
		ticker := time.NewTicker(emailWorkerInterval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for ctx.Err() == nil {
		_, err := processor.ProcessEmailJobs(ctx)
		if err != nil && ctx.Err() == nil {
			// Provider errors may carry a recipient or echo part of the message.
			log.WarnContext(ctx, "auth email delivery pass encountered an error")
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
		}
	}
}
