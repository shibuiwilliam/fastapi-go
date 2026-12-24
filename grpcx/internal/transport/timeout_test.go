package transport

import (
	"math"
	"testing"
	"time"
)

func TestParseTimeout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"1H", time.Hour, false},
		{"30M", 30 * time.Minute, false},
		{"5S", 5 * time.Second, false},
		{"100m", 100 * time.Millisecond, false},
		{"10u", 10 * time.Microsecond, false},
		{"7n", 7 * time.Nanosecond, false},
		{"0S", 0, false},
		{"99999999n", 99999999 * time.Nanosecond, false},
		{"99999999H", time.Duration(math.MaxInt64), false}, // saturates instead of overflowing
		{"", 0, true},
		{"1", 0, true},
		{"S", 0, true},
		{"100000000S", 0, true}, // 9 digits: the spec allows 8
		{"10x", 0, true},
		{"-1S", 0, true},
		{"+1S", 0, true},
		{"1.5S", 0, true},
		{"1 S", 0, true},
		{"1s", 0, true}, // lower-case s is not a unit (m, u, n are)
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := ParseTimeout(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseTimeout(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("ParseTimeout(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func FuzzParseTimeout(f *testing.F) {
	for _, s := range []string{"1H", "5S", "100m", "99999999n", "", "1", "x", "00000001S", "123456789S", "-1S"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := ParseTimeout(s)
		if err != nil {
			return
		}
		if d < 0 {
			t.Fatalf("ParseTimeout(%q) = %v, negative", s, d)
		}
		if len(s) > 9 {
			t.Fatalf("ParseTimeout(%q) accepted more than eight digits", s)
		}
	})
}
