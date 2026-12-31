package logsink_test

// What the formatting buffers keep after a burst of long lines logged at once:
// every line formats into a buffer the package reuses, and a burst of stack
// dumps (lines of MaxLogMessageLen) from many goroutines at once used to leave
// one long buffer for each of them pooled after the lines were written.

import (
	"runtime"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urnetwork/glog/v2026/internal/logsink"
)

// A text sink whose Emit waits at a barrier, so every line of a burst holds its
// formatted buffer at the same time.
type barrierTextSink struct {
	entered *sync.WaitGroup
	release chan struct{}
}

func (*barrierTextSink) Enabled(*logsink.Meta) bool { return true }

func (self *barrierTextSink) Emit(meta *logsink.Meta, data []byte) (int, error) {
	self.entered.Done()
	<-self.release
	return len(data), nil
}

// A text sink that writes nothing.
type discardTextSink struct{}

func (discardTextSink) Enabled(*logsink.Meta) bool { return true }

func (discardTextSink) Emit(meta *logsink.Meta, data []byte) (int, error) {
	return len(data), nil
}

// The live heap after the last collection.
func liveHeapByteCount() int64 {
	samples := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(samples)
	return int64(samples[0].Value.Uint64())
}

// What a burst may leave behind: the buffers the package keeps for reuse
// (at most a few of a few KiB), with room for the test's own noise. A burst of
// 64 stack dumps used to leave 64 buffers of 32 KiB, about 2 MiB.
const concurrentLongLinesKeptByteBound = 256 * 1024

// 64 lines of MaxLogMessageLen, each held at a barrier inside its sink so all
// 64 hold their buffers at once, then released. After one collection the
// package keeps at most a bound of them, whatever the burst: a line's buffer
// that grew past what the package reuses is left to the collector.
func TestConcurrentLongLinesKeepNoLongBuffers(t *testing.T) {
	originalTextSinks := logsink.TextSinks
	originalStructuredSinks := logsink.StructuredSinks
	t.Cleanup(func() {
		logsink.TextSinks = originalTextSinks
		logsink.StructuredSinks = originalStructuredSinks
	})
	logsink.StructuredSinks = nil
	newMeta := func() *logsink.Meta {
		return &logsink.Meta{
			Time:     time.Now(),
			File:     "burst.go",
			Line:     1,
			Severity: logsink.Info,
		}
	}
	const lineCount = 64
	text := strings.Repeat("x", logsink.MaxLogMessageLen)

	// warm the formatting path with one line of each length, so the first
	// line's own allocations are not counted
	logsink.TextSinks = []logsink.Text{discardTextSink{}}
	logsink.Printf(newMeta(), "%s", "short")
	logsink.Printf(newMeta(), "%s", text)
	runtime.GC()
	runtime.GC()
	before := liveHeapByteCount()

	var entered sync.WaitGroup
	entered.Add(lineCount)
	sink := &barrierTextSink{entered: &entered, release: make(chan struct{})}
	logsink.TextSinks = []logsink.Text{sink}
	var logged sync.WaitGroup
	logged.Add(lineCount)
	for range lineCount {
		go func() {
			defer logged.Done()
			logsink.Printf(newMeta(), "%s", text)
		}()
	}
	entered.Wait()
	close(sink.release)
	logged.Wait()
	logsink.TextSinks = []logsink.Text{discardTextSink{}}
	// one collection: a sync.Pool moves what it holds to its victim cache,
	// which still keeps it
	runtime.GC()
	keptByteCount := liveHeapByteCount() - before

	t.Logf("%d lines of %d bytes at once: %d bytes kept after one collection", lineCount, len(text), keptByteCount)
	if concurrentLongLinesKeptByteBound < keptByteCount {
		t.Fatalf("%d lines of %d bytes at once left %d bytes kept after one collection, over %d",
			lineCount, len(text), keptByteCount, concurrentLongLinesKeptByteBound)
	}
}
