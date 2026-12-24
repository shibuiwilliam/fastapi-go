package transport

import (
	"fmt"
	"math"
	"time"
)

// ParseTimeout decodes the value of a grpc-timeout header: at most eight digits and one unit
// letter (H, M, S, m for milliseconds, u for microseconds, n for nanoseconds), as in
// PROTOCOL-HTTP2.md. A value that overflows a time.Duration saturates at the largest one.
func ParseTimeout(s string) (time.Duration, error) {
	n := len(s)
	if n < 2 {
		return 0, fmt.Errorf("timeout %q is too short", s)
	}
	if n > 9 {
		return 0, fmt.Errorf("timeout %q is too long", s)
	}
	var unit time.Duration
	switch s[n-1] {
	case 'H':
		unit = time.Hour
	case 'M':
		unit = time.Minute
	case 'S':
		unit = time.Second
	case 'm':
		unit = time.Millisecond
	case 'u':
		unit = time.Microsecond
	case 'n':
		unit = time.Nanosecond
	default:
		return 0, fmt.Errorf("timeout %q has an unknown unit", s)
	}
	var v int64
	for i := 0; i < n-1; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("timeout %q is not a number followed by a unit", s)
		}
		v = v*10 + int64(c-'0')
	}
	if v > math.MaxInt64/int64(unit) {
		return time.Duration(math.MaxInt64), nil
	}
	return unit * time.Duration(v), nil
}
