//go:build race

package fastapi

// raceEnabled: the race detector makes sync.Pool drop items, which costs allocations.
const raceEnabled = true
