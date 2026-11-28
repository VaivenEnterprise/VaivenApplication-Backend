package jobs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type emailProcessorFunc func(context.Context) (int, error)

func (f emailProcessorFunc) ProcessEmailJobs(ctx context.Context) (int, error) { return f(ctx) }

func TestRunEmailWorkerPassesAndSafeLog(t *testing.T) {
	var logs bytes.Buffer
	ticks := make(chan time.Time, 1)
	ticks <- time.Now()
	close(ticks)
	passes := 0
	processor := emailProcessorFunc(func(context.Context) (int, error) {
		passes++
		return 0, errors.New("recipient@example.com code 12345678")
	})
	RunEmailWorker(context.Background(), processor, ticks, slog.New(slog.NewTextHandler(&logs, nil)))
	require.Equal(t, 2, passes)
	require.Contains(t, logs.String(), "auth email delivery pass encountered an error")
	require.NotContains(t, logs.String(), "recipient@example.com")
	require.NotContains(t, logs.String(), "12345678")
}
