package routing

import (
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/racecheck"
)

type slugDashConvertor struct{ slugConvertor }

func (slugDashConvertor) Regex() string { return "[a-z0-9-]+" }

// attackLimit is the allowed time of one Match on the attacks below. The real
// cost is 5-15 ms (see BenchmarkMatchAttacks); the generous limit leaves room
// for a busy CI machine while still failing on quadratic behaviour (seconds to
// minutes). The race detector makes the same work 10 to 20 times slower, so the
// limit is widened there; TestAttackMatchIsLinear is the precise check.
var attackLimit = racecheck.Scale(time.Second)

func attackRegistry(t testing.TB) *Registry {
	t.Helper()
	reg := NewRegistry()
	if err := reg.Register("slug", slugDashConvertor{}); err != nil {
		t.Fatal(err)
	}
	return reg
}

type attack struct {
	name, pattern, subject string
}

func attacks() []attack { return attacksScaled(1) }

// attacksScaled is attacks with every subject k times as long as the base size.
func attacksScaled(k int) []attack {
	return []attack{
		{"regex-adjacent-literal", "/{a:slug}-{b:slug}", "/" + strings.Repeat("a-", k*50000) + "!"},
		{"adjacent-int", "/{a:int}{b:int}", "/" + strings.Repeat("1", k*100000) + "x"},
		{"three-path", "/{a:path}/x/{b:path}/y/{c:path}/z", "/" + strings.Repeat("/x/", k*3000)},
		{"five-str", "/{a}{b}{c}{d}{e}{f}/end", "/" + strings.Repeat("a", k*100000)},
		{"path-dash", "/{a:path}-{b}-{c}-{d}-{e}", "/" + strings.Repeat("a-", k*50000)},
		{"float-adjacent", "/{a:float}{b:float}{c:float}", "/" + strings.Repeat("1.", k*40000) + "x"},
		{"regex-middle", "/{a:slug}/q/{b:slug}", "/" + strings.Repeat("a", k*100000)},
		{"regex-long-literal", "/{a:slug}--{b:int}", "/" + strings.Repeat("a-", k*50000)},
	}
}

func TestAttackMatchIsFast(t *testing.T) {
	t.Parallel()
	reg := attackRegistry(t)
	for _, a := range attacks() {
		t.Run(a.name, func(t *testing.T) {
			p, err := reg.Compile(a.pattern)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			var ps Params
			p.Match(a.subject, &ps) // result irrelevant, time matters
			if d := time.Since(start); d > attackLimit {
				t.Errorf("one Match took %v (limit %v)", d, attackLimit)
			}
			if ps.Len() != 0 && !p.Match(a.subject, new(Params)) {
				t.Error("failed match left params behind")
			}
		})
	}
}

// The time of one Match grows linearly with the subject: making the subject four
// times as long must not make the match 16 times as long (quadratic) or worse.
// The ratio does not depend on the speed of the machine or on the race detector,
// unlike an absolute limit. A factor of four, with a limit of eight times, keeps a
// wide gap between linear (4) and quadratic (16): on a busy CI machine with the race
// detector, GC pauses and parallel subtests moved a factor-of-two ratio from 2 to
// 3.25, which is why the limit is not tight.
func TestAttackMatchIsLinear(t *testing.T) {
	t.Parallel()
	reg := attackRegistry(t)
	small, large := attacksScaled(1), attacksScaled(4)
	for i, a := range small {
		t.Run(a.name, func(t *testing.T) {
			p, err := reg.Compile(a.pattern)
			if err != nil {
				t.Fatal(err)
			}
			timeOf := func(subject string) time.Duration {
				best := time.Hour
				for range 5 {
					start := time.Now()
					p.Match(subject, new(Params))
					best = min(best, time.Since(start))
				}
				return best
			}
			ts, tl := timeOf(a.subject), timeOf(large[i].subject)
			// linear is about 4, quadratic about 16; the constant absorbs timer noise.
			if limit := ts*8 + 10*time.Millisecond; tl > limit {
				t.Errorf("subject of %d bytes took %v, of %d bytes took %v (limit %v): more than linear",
					len(a.subject), ts, len(large[i].subject), tl, limit)
			}
		})
	}
}

func TestAttackTableLookupIsNearLinear(t *testing.T) {
	t.Parallel()
	reg := attackRegistry(t)
	// Many candidate routes under the same prefix, every one of them hostile.
	var b TableBuilder
	const routes = 24
	for i := 0; i < routes; i++ {
		for _, a := range attacks()[:3] {
			p, err := reg.Compile(a.pattern)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.Add(Entry{Pattern: p, Scopes: ScopeHTTP}); err != nil {
				t.Fatal(err)
			}
		}
	}
	tb := b.Build()
	for _, a := range attacks()[:3] {
		// The cost of one hostile route, then of 24 of them: the total must be
		// about 24 times the single cost (each Match has its own linear
		// budget), not more.
		p, _ := reg.Compile(a.pattern)
		start := time.Now()
		p.Match(a.subject, new(Params))
		single := time.Since(start)
		start = time.Now()
		tb.Lookup(ScopeHTTP, a.subject, "GET", new(Params))
		d := time.Since(start)
		// Only the routes whose pattern is a.pattern are candidates that run long;
		// the others are cheap or equally bounded.
		if limit := 24*3*single*3 + attackLimit; d > limit {
			t.Errorf("%s: Lookup over %d hostile routes took %v (single Match %v, limit %v)", a.name, routes*3, d, single, limit)
		}
	}
}

func TestBudgetExhaustionMeansNoMatch(t *testing.T) {
	t.Parallel()
	// Python would find this match after enough backtracking; the Go matcher
	// gives up when the work budget runs out and reports "no match".
	p := mustCompile(t, "/{a}-{b}-{c}")
	subject := "/" + strings.Repeat("x-", 200) + "y-z"
	if _, ok := matchMap(p, subject); !ok {
		t.Fatal("must match with the default budget")
	}
	q := mustCompile(t, "/{a}-{b}-{c}")
	q.budget = 1
	var ps Params
	if q.Match(subject, &ps) || ps.Len() != 0 {
		t.Error("exhausted budget must be a clean mismatch")
	}
}

func TestBudgetScalesWithPathLength(t *testing.T) {
	t.Parallel()
	// A legitimate match that needs a lot of backtracking relative to the
	// pattern still succeeds when the path is long, because the budget is
	// proportional to the path length.
	p := mustCompile(t, "/{a}{b}{c}{d}/end")
	long := "/" + strings.Repeat("a", 50000) + "/end"
	got, ok := matchMap(p, long)
	if !ok || len(got["a"]) != 49997 {
		t.Errorf("ok=%v len(a)=%d", ok, len(got["a"]))
	}
}

func TestRegexParamLengthCap(t *testing.T) {
	t.Parallel()
	reg := attackRegistry(t)
	p, err := reg.Compile("/{a:slug}")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Match("/"+strings.Repeat("a", maxRegexParam), new(Params)) {
		t.Error("a parameter of exactly the cap length matches")
	}
	if p.Match("/"+strings.Repeat("a", maxRegexParam+1), new(Params)) {
		t.Error("a custom-convertor parameter over the cap never matches")
	}
	q, _ := reg.Compile("/{a:slug}/x")
	if q.Match("/"+strings.Repeat("a", maxRegexParam+1)+"/x", new(Params)) {
		t.Error("a custom-convertor parameter over the cap never matches (with a following literal)")
	}
}

func BenchmarkMatchAttacks(b *testing.B) {
	reg := attackRegistry(b)
	for _, a := range attacks() {
		p, err := reg.Compile(a.pattern)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(a.name, func(b *testing.B) {
			var ps Params
			b.ReportAllocs()
			for b.Loop() {
				ps.Reset()
				p.Match(a.subject, &ps)
			}
		})
	}
}
