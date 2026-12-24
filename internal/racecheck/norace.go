//go:build !race

package racecheck

// Enabled reports whether the program was built with the race detector.
const Enabled = false
