package racecheck_test

import (
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/racecheck"
)

func TestScale(t *testing.T) {
	t.Parallel()
	want := time.Second
	if racecheck.Enabled {
		want = racecheck.Factor * time.Second
	}
	if got := racecheck.Scale(time.Second); got != want {
		t.Errorf("Scale(1s) = %v, want %v (Enabled=%v)", got, want, racecheck.Enabled)
	}
}
