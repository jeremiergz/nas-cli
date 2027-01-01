package cmdutil

import (
	"context"
	"errors"
	"io"
	"math"
	"sync"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"golang.org/x/sync/errgroup"

	"github.com/jeremiergz/nas-cli/internal/ui"
)

// Used when neither the command nor --max-concurrent-threads sets a limit.
const defaultMaxConcurrentGoroutines = 1000

// Group is an [errgroup.Group] whose tasks end the output of the application if they panic.
type Group struct {
	group *errgroup.Group

	// Whether tasks are independent, in which case all of their errors are returned instead of the first one.
	independent bool
	mu          sync.Mutex
	errs        []error
}

// Go works as in [errgroup.Group.Go].
func (g *Group) Go(task func() error) {
	g.group.Go(func() error {
		defer ExitOnPanic()
		err := task()
		if err != nil && g.independent {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.errs = append(g.errs, err)
			return nil
		}
		return err
	})
}

// Wait waits for all tasks. It returns the errors of all independent tasks, or else the first error.
func (g *Group) Wait() error {
	// Must come first: tasks add to errs until they are all done.
	err := g.group.Wait()
	return errors.Join(append(g.errs, err)...)
}

// NewGroup returns a group for independent tasks that must all run even if one of them fails.
// At most limit tasks run at once. If limit is not positive, --max-concurrent-threads applies instead.
// Use [LimitOrDefault] for limits that --max-concurrent-threads must be able to override.
func NewGroup(limit int) *Group {
	eg := &errgroup.Group{}
	eg.SetLimit(parallelLimit(limit))
	return &Group{group: eg, independent: true}
}

// NewGroupWithContext returns a group for tasks that are useless on their own:
// the returned context is cancelled as soon as one of them fails. Its limit works as in [NewGroup].
func NewGroupWithContext(ctx context.Context, limit int) (*Group, context.Context) {
	eg, ctx := errgroup.WithContext(ctx)
	eg.SetLimit(parallelLimit(limit))
	return &Group{group: eg}, ctx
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
	queue func(eg *Group, pw progress.Writer),
) error {
	pw := newProgressWriter(out, trackersCount)
	if !ui.IsTerminal(out) {
		// Lines cannot be redrawn there, so they are only printed at the end.
		pw.SetUpdateFrequency(math.MaxInt64)
	}
	rendered := make(chan struct{})
	go func() {
		defer close(rendered)
		defer ExitOnPanic()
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
