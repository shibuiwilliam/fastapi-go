// Package racecheck tells tests whether the race detector is on, so that a
// time-dependent test can widen its limit there.
//
// It is for tests only: no production package imports it. The race detector
// slows CPU-bound code by 5 to 20 times (more on a loaded 2-core CI runner), so
// a limit that is tight enough to catch quadratic behaviour without -race can
// fail with -race. Prefer a test that compares the time at two input sizes (the
// ratio does not depend on the machine) and use Scale only for the absolute
// backstop.
package racecheck

import "time"

// Factor is the multiplier that Scale applies when the race detector is on.
const Factor = 10

// Scale returns d, or Factor times d when the race detector is on.
func Scale(d time.Duration) time.Duration {
	if Enabled {
		return d * Factor
	}
	return d
}
