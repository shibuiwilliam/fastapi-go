package params

import (
	"errors"
	"fmt"
	"testing"
)

type multiErr []error

func (m multiErr) Error() string   { return "multi" }
func (m multiErr) Unwrap() []error { return m }

func TestFlattenErrors(t *testing.T) {
	t.Parallel()
	a, b, c := errors.New("a"), errors.New("b"), errors.New("c")
	tests := []struct {
		name string
		dst  []error
		err  error
		want []error
	}{
		{"nil", nil, nil, nil},
		{"single", nil, a, []error{a}},
		{"join", nil, errors.Join(a, b), []error{a, b}},
		{"nested join", nil, errors.Join(a, errors.Join(b, c)), []error{a, b, c}},
		{"custom Unwrap []error", nil, multiErr{a, multiErr{b}}, []error{a, b}},
		{"appends to dst", []error{c}, errors.Join(a, b), []error{c, a, b}},
		// A single-wrap error is not split: only Unwrap() []error is.
		{"wrapped single", nil, fmt.Errorf("w: %w", a), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := FlattenErrors(tt.dst, tt.err)
			if tt.name == "wrapped single" {
				if len(got) != 1 || got[0].Error() != "w: a" {
					t.Fatalf("got %v", got)
				}
				return
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("[%d] = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
