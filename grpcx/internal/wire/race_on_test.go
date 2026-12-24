//go:build race

package wire_test

// raceEnabled: under the race detector sync.Pool drops objects at random and the
// allocation counts are not stable.
const raceEnabled = true
