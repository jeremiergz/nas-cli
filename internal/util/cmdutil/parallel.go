package cmdutil

import (
	"context"
	"io"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"golang.org/x/sync/errgroup"
)

// Used when neither the command nor --max-concurrent-threads sets a limit.
const defaultMaxConcurrentGoroutines = 1000

// NewGroup returns a group for independent tasks that must all run even if one of them fails.
// At most limit tasks run at once. If limit is not positive, --max-concurrent-threads applies instead.
// Use [LimitOrDefault] for limits that --max-concurrent-threads must be able to override.
func NewGroup(limit int) *errgroup.Group {
	eg := &errgroup.Group{}
	eg.SetLimit(parallelLimit(limit))
	return eg
}

// NewGroupWithContext returns a group for tasks that are useless on their own:
// the returned context is cancelled as soon as one of them fails. Its limit works as in [NewGroup].
func NewGroupWithContext(ctx context.Context, limit int) (*errgroup.Group, context.Context) {
	eg, ctx := errgroup.WithContext(ctx)
	eg.SetLimit(parallelLimit(limit))
	return eg, ctx
}

// LimitOrDefault returns --max-concurrent-threads if it is set, or else the given default.
func LimitOrDefault(defaultLimit int) int {
	if MaxConcurrentGoroutines > 0 {
		return MaxConcurrentGoroutines
	}
	return defaultLimit
}

// parallelLimit never returns 0, which would make a group block forever.
func parallelLimit(limit int) int {
	if limit > 0 {
		return limit
	}
	return LimitOrDefault(defaultMaxConcurrentGoroutines)
}

// RunWithProgress runs the tasks added by queue, showing the trackers that they append to the writer.
//
// A failed task does not cancel the others, as that would interrupt files being written. The progress
// is rendered one last time before returning, whether tasks failed or not.
func RunWithProgress(
	out io.Writer,
	trackersCount int,
	limit int,
	queue func(eg *errgroup.Group, pw progress.Writer),
) error {
	pw := newProgressWriter(out, trackersCount)
	rendered := make(chan struct{})
	go func() {
		defer close(rendered)
		pw.Render()
	}()

	eg := NewGroup(limit)
	queue(eg, pw)
	err := eg.Wait()

	for {
		// Has no effect until rendering has started, hence the retries.
		pw.Stop()
		select {
		case <-rendered:
			return err
		case <-time.After(10 * time.Millisecond):
		}
	}
}
