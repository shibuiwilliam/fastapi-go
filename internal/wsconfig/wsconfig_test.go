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
