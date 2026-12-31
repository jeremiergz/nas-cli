package cmdutil

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jedib0t/go-pretty/v6/progress"
)

// SyncBuffer is a bytes.Buffer that is safe to write to from a command's output copier
// while another goroutine reads its progress.
type SyncBuffer struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	read int
}

func (b *SyncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns the whole output.
func (b *SyncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Unread returns the output written since the last call.
func (b *SyncBuffer) Unread() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	unread := string(b.buf.Bytes()[b.read:])
	b.read = b.buf.Len()
	return unread
}

var progressLineRegexp = regexp.MustCompile(`\d+%`)

// Messages returns the output without its progress lines, to explain why a command failed.
func (b *SyncBuffer) Messages() string {
	var messages []string
	for line := range strings.FieldsFuncSeq(b.String(), func(r rune) bool { return r == '\n' || r == '\r' }) {
		if strings.TrimSpace(line) != "" && !progressLineRegexp.MatchString(line) {
			messages = append(messages, line)
		}
	}
	return strings.Join(messages, "\n")
}

// WatchProgress calls onOutput with the new output of a running command at each refresh interval,
// until the tracker is done. It does not block.
func WatchProgress(tracker *progress.Tracker, output *SyncBuffer, onOutput func(output string)) {
	refreshInterval := RefreshInterval()
	go func() {
		defer ExitOnPanic()
		for !tracker.IsDone() {
			onOutput(output.Unread())
			time.Sleep(refreshInterval)
		}
	}()
}
