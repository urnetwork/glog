//go:build race

package glog

// raceEnabled reports whether the test binary was built with -race, under which
// the race detector's own allocations make a line's allocation count meaningless.
const raceEnabled = true
