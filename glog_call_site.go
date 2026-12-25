package glog

import (
	"runtime"
	"sync"
)

// The file and line each log line names. runtime.Caller makes a runtime.Frames
// for every lookup, about 240 bytes, which was most of what a line allocated.
// The lookup gives the same answer for the same program counter for as long as
// the process runs, so the answers of recent call sites are kept.

// The call sites kept. A fixed limit of the process's one logger, the same on
// every platform: the table is 8 KiB, part of the binary's data, and never
// grows. Two sites that share a slot take turns in it, each at the cost of a
// lookup.
const callSiteCount = 256

var callSites callSiteTable

type callSite struct {
	// the program counter runtime.Callers gives, 0 for an empty slot
	pc   uintptr
	line int
	file string
}

// The last call site of each slot. Safe for concurrent use.
type callSiteTable struct {
	stateLock sync.Mutex
	sites     [callSiteCount]callSite
}

// The file and line of pc, as runtime.CallersFrames gives them.
func (self *callSiteTable) lookup(pc uintptr) (file string, line int, ok bool) {
	// the high bits of the product mix every bit of pc
	slot := &self.sites[uint64(pc)*0x9e3779b97f4a7c15>>32%callSiteCount]
	kept := func() callSite {
		self.stateLock.Lock()
		defer self.stateLock.Unlock()
		return *slot
	}()
	if kept.pc == pc {
		return kept.file, kept.line, true
	}
	frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	if frame.PC == 0 {
		return "", 0, false
	}
	self.stateLock.Lock()
	defer self.stateLock.Unlock()
	*slot = callSite{pc: pc, line: frame.Line, file: frame.File}
	return frame.File, frame.Line, true
}

// The file and line of the call depth frames above the caller, as
// runtime.Caller(depth) gives them there.
func callerFileLine(depth int) (file string, line int, ok bool) {
	var pcs [1]uintptr
	if runtime.Callers(depth+2, pcs[:]) < 1 {
		return "", 0, false
	}
	return callSites.lookup(pcs[0])
}
