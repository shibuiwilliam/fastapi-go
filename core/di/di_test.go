package di

import (
	"reflect"
	"testing"
)

type depT struct{}

func TestSecurityScopesScopeStr(t *testing.T) {
	t.Parallel()
	// FastAPI: SecurityScopes.scope_str is " ".join(scopes).
	for _, tc := range []struct {
		scopes []string
		want   string
	}{
		{nil, ""},
		{[]string{"me"}, "me"},
		{[]string{"items", "me"}, "items me"},
	} {
		if got := (SecurityScopes{Scopes: tc.scopes}).ScopeStr(); got != tc.want {
			t.Errorf("ScopeStr(%v) = %q, want %q", tc.scopes, got, tc.want)
		}
	}
}

func TestSpecOf(t *testing.T) {
	t.Parallel()
	if s := SpecOf(Dependency{}); s.Type != nil || s.Scopes != nil || s.Scope != "" || s.UseCache != nil {
		t.Errorf("SpecOf(zero) = %+v", s)
	}
	s := SpecOf(Dep[depT]())
	if s.Type != reflect.TypeFor[depT]() || s.Scopes != nil || s.Scope != "" || s.UseCache != nil {
		t.Errorf("SpecOf(Dep) = %+v", s)
	}
	s = SpecOf(Dep[depT](UseCache(false), DepScope(ScopeFunction)))
	if s.UseCache == nil || *s.UseCache || s.Scope != ScopeFunction {
		t.Errorf("SpecOf(Dep with options) = %+v", s)
	}
	s = SpecOf(Security[depT]("a", "b"))
	if s.Type != reflect.TypeFor[depT]() || !reflect.DeepEqual(s.Scopes, []string{"a", "b"}) {
		t.Errorf("SpecOf(Security) = %+v", s)
	}
}

func TestProvideSettings(t *testing.T) {
	t.Parallel()
	if c := ProvideSettings(nil); c != (ProvideConfig{}) {
		t.Errorf("no options = %+v", c)
	}
	got := ProvideSettings([]ProvideOption{ProvideScope(ScopeLifespan), nil, ProvideMaxConcurrency(3), Concurrent(true)})
	want := ProvideConfig{Scope: ScopeLifespan, MaxConcurrency: 3, MaxConcurrencySet: true, Concurrent: true}
	if got != want {
		t.Errorf("options = %+v, want %+v", got, want)
	}
	// ProvideMaxConcurrency(0) is recorded as set, so that the caller can reject it.
	if c := ProvideSettings([]ProvideOption{ProvideMaxConcurrency(0)}); !c.MaxConcurrencySet || c.MaxConcurrency != 0 {
		t.Errorf("ProvideMaxConcurrency(0) = %+v", c)
	}
	// The last option of a kind wins.
	if c := ProvideSettings([]ProvideOption{ProvideScope(ScopeRequest), ProvideScope(ScopeFunction)}); c.Scope != ScopeFunction {
		t.Errorf("scope = %q", c.Scope)
	}
}

// DepMaxConcurrency: copies of one Dependency share the declaration, another Dep call is a
// declaration of its own, and no option means no limit.
func TestDepMaxConcurrencyIdentity(t *testing.T) {
	t.Parallel()
	a := Dep[int](DepMaxConcurrency(2))
	b := a
	c := Dep[int](DepMaxConcurrency(2))
	sa, sb, sc := SpecOf(a), SpecOf(b), SpecOf(c)
	if !sa.MaxConcurrencySet || sa.MaxConcurrency != 2 || sa.Limit == nil || sa.Limit != sb.Limit || sa.Limit == sc.Limit {
		t.Fatalf("specs: %+v %+v %+v", sa, sb, sc)
	}
	if s := SpecOf(Dep[int]()); s.MaxConcurrencySet || s.Limit != nil {
		t.Fatalf("no option: %+v", s)
	}
}
