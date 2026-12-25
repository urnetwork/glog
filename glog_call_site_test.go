package glog

import (
	"reflect"
	"runtime"
	"testing"
)

// A log file that keeps nothing, so a line's own allocations are all there are.
type discardLog struct{}

func (self discardLog) Write(b []byte) (int, error) { return len(b), nil }
func (self discardLog) Flush() error                { return nil }
func (self discardLog) Sync() error                 { return nil }
func (self discardLog) filenames() []string         { return nil }

// A line names its call site without looking it up again: past the first line
// of a site, a line allocates its arguments' list and little more. Each line
// looked its site up with runtime.Caller, about 240 bytes of a line's 264.
func TestLogLineDoesNotLookUpItsCallSiteAgain(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates for every line")
	}
	setFlags()
	defer sinks.file.swap(sinks.file.swap(severityWriters{discardLog{}, discardLog{}, discardLog{}, discardLog{}}))
	line := func() {
		Infof("[rpc]%s", "synthetic line")
	}
	line()
	const count = 1000
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	var before runtime.MemStats
	var after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for range count {
		line()
	}
	runtime.ReadMemStats(&after)
	byteCount := float64(after.TotalAlloc-before.TotalAlloc) / count
	t.Logf("a line allocates %.0f bytes", byteCount)
	if 64 < byteCount {
		t.Errorf("a line allocates %.0f bytes, over 64", byteCount)
	}
}

//go:noinline
func callSiteHere(depth int) (string, int, bool, string, int, bool) {
	file, line, ok := callerFileLine(depth)
	_, wantFile, wantLine, wantOk := runtime.Caller(depth)
	return file, line, ok, wantFile, wantLine, wantOk
}

func inlinedCallSite(depth int) (string, int, bool, string, int, bool) {
	return callSiteHere(depth)
}

// The answer is runtime.Caller's, the first time and again, in an inlined
// caller, up the stack and past its end; depth 0 is the call itself, so the two
// differ there by the lines between them.
func TestCallSiteIsRuntimeCallers(t *testing.T) {
	for range 2 {
		for depth := 1; depth < 8; depth += 1 {
			for _, call := range []func(int) (string, int, bool, string, int, bool){callSiteHere, inlinedCallSite} {
				file, line, ok, wantFile, wantLine, wantOk := call(depth)
				if file != wantFile || line != wantLine || ok != wantOk {
					t.Errorf("depth %d: %s:%d %t, want %s:%d %t", depth, file, line, ok, wantFile, wantLine, wantOk)
				}
			}
		}
	}
}

// Many more program counters than the table keeps, each asked for twice in a
// row and again after the rest: each is answered as runtime.CallersFrames
// does, also once another took its slot, and the table keeps its size.
func TestCallSitesPastTheTableAreLookedUpAgain(t *testing.T) {
	table := &callSiteTable{}
	entry := reflect.ValueOf(TestCallSitesPastTheTableAreLookedUpAgain).Pointer()
	for range 2 {
		for pc := entry + 1; pc < entry+8*callSiteCount; pc += 1 {
			frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
			for range 2 {
				file, line, ok := table.lookup(pc)
				if ok != (frame.PC != 0) || ok && (file != frame.File || line != frame.Line) {
					t.Fatalf("pc %#x: %s:%d %t, want %s:%d", pc, file, line, ok, frame.File, frame.Line)
				}
			}
		}
	}
}
