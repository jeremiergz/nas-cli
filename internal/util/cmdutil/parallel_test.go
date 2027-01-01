package cmdutil

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeremiergz/nas-cli/internal/config"
)

func Test_ParallelLimit(t *testing.T) {
	previous := MaxConcurrentGoroutines
	t.Cleanup(func() { MaxConcurrentGoroutines = previous })

	tests := map[string]struct {
		limit, max, want int
	}{
		"explicit limit":      {limit: 2, max: 10, want: 2},
		"no limit uses max":   {limit: 0, max: 10, want: 10},
		"never blocks":        {limit: 0, max: 0, want: defaultMaxConcurrentGoroutines},
		"negative is ignored": {limit: -5, max: -1, want: defaultMaxConcurrentGoroutines},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			MaxConcurrentGoroutines = tt.max
			assert.Equal(t, tt.want, parallelLimit(tt.limit))
		})
	}
}

func Test_LimitOrDefault(t *testing.T) {
	previous := MaxConcurrentGoroutines
	t.Cleanup(func() { MaxConcurrentGoroutines = previous })

	tests := map[string]struct {
		max, want int
	}{
		"not set":             {max: 0, want: 16},
		"lower than default":  {max: 4, want: 4},
		"higher than default": {max: 100, want: 100},
		"negative is ignored": {max: -1, want: 16},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			MaxConcurrentGoroutines = tt.max
			assert.Equal(t, tt.want, LimitOrDefault(16))
		})
	}
}

func Test_RunWithProgress_Renders_All_Tasks_When_One_Fails(t *testing.T) {
	wantErr := errors.New("failed")
	out := &SyncBuffer{}
	var completed atomic.Int32

	err := RunWithProgress(out, 3, 1, func(eg *Group, pw progress.Writer) {
		for _, name := range []string{"first", "second", "third"} {
			eg.Go(func() error {
				tracker := &progress.Tracker{Message: name, Total: 100}
				pw.AppendTracker(tracker)
				if name == "first" {
					tracker.MarkAsErrored()
					return wantErr
				}
				tracker.MarkAsDone()
				completed.Add(1)
				return nil
			})
		}
	})

	assert.ErrorIs(t, err, wantErr)
	assert.Equal(t, int32(2), completed.Load())
	assert.Contains(t, out.String(), "first")
	assert.Contains(t, out.String(), "second")
	assert.Contains(t, out.String(), "third")
}

func Test_Group_Returns_All_Errors_Of_Independent_Tasks(t *testing.T) {
	first, second := errors.New("first"), errors.New("second")
	eg := NewGroup(0)
	eg.Go(func() error { return first })
	eg.Go(func() error { return nil })
	eg.Go(func() error { return second })

	err := eg.Wait()
	assert.ErrorIs(t, err, first)
	assert.ErrorIs(t, err, second)
	assert.NoError(t, NewGroup(0).Wait())
}

func Test_RunWithProgress_Prints_Redirected_Lines_Once(t *testing.T) {
	viper.Set(config.KeyTermRefreshInterval, time.Millisecond)
	t.Cleanup(viper.Reset)
	out := &SyncBuffer{}

	require.NoError(t, RunWithProgress(out, 1, 1, func(eg *Group, pw progress.Writer) {
		tracker := &progress.Tracker{Message: "task", Total: 100}
		pw.AppendTracker(tracker)
		eg.Go(func() error {
			time.Sleep(20 * time.Millisecond)
			tracker.MarkAsDone()
			return nil
		})
	}))

	assert.Equal(t, 1, strings.Count(out.String(), "task"))
	assert.NotContains(t, out.String(), text.EraseLine.Sprint())
}

func Test_RunWithProgress_Returns_Without_Tasks(t *testing.T) {
	assert.NoError(t, RunWithProgress(&SyncBuffer{}, 0, 0, func(*Group, progress.Writer) {}))
}
