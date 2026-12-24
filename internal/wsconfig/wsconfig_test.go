package wsconfig

import (
	"net/http"
	"testing"
)

func TestWithAndFrom(t *testing.T) {
	t.Parallel()
	r, _ := http.NewRequest(http.MethodGet, "http://x/", nil)
	if From(r.Context()) != nil {
		t.Fatal("a configuration out of nothing")
	}
	cfg := &Config{MaxQueue: 3}
	r2 := With(r, cfg)
	if got := From(r2.Context()); got != cfg {
		t.Errorf("From = %v", got)
	}
	if From(r.Context()) != nil {
		t.Error("the original request was changed")
	}
}

func TestRefuse(t *testing.T) {
	t.Parallel()
	r, _ := http.NewRequest(http.MethodGet, "http://x/", nil)
	Refuse(r.Context(), 1008, "no hook") // nothing installed: no effect
	var code int
	var reason string
	r2 := With(r, &Config{Refused: func(c int, s string) { code, reason = c, s }})
	Refuse(r2.Context(), 1008, "policy")
	if code != 1008 || reason != "policy" {
		t.Fatalf("Refused got %d %q", code, reason)
	}
	Refuse(With(r, &Config{}).Context(), 1, "x") // a configuration without the hook
}
