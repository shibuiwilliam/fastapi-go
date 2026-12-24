package graphql

// Regression tests of the review of P10-04 (the executor as a target of attack):
// the cost of the analysis before the execution, the overflow of the complexity,
// a panic on the goroutine of the caller, and the amplification of an error
// message. Each one fails on the executor that was reviewed.

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// within runs f and fails the test when it takes longer than the budget. A slow f
// keeps running in its goroutine (the test has failed by then).
func within(t *testing.T, budget time.Duration, what string, f func() string) string {
	t.Helper()
	type result struct {
		out string
		d   time.Duration
	}
	ch := make(chan result, 1)
	go func() {
		start := time.Now()
		out := f()
		ch <- result{out, time.Since(start)}
	}()
	select {
	case r := <-ch:
		if r.d > budget {
			t.Errorf("%s took %v, budget %v", what, r.d, budget)
		}
		return r.out
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not finish in 5s (the analysis is exponential)", what)
		return ""
	}
}

// The analysis of a document is linear in its size ---------------------------------

type dmNode struct {
	Name string `json:"name"`
}

func diamondSchema() *Schema {
	s := NewSchema()
	Query(s, "t", func(ctx context.Context, in struct{}) (*dmNode, error) { return nil, nil })
	Field[dmNode](s, "t", func(ctx context.Context, src *dmNode, in struct{}) (*dmNode, error) { return nil, nil })
	return s
}

// diamondQuery is F_i { a: t { ...F_{i+1} } b: t { ...F_{i+1} } } chained n times:
// 2 KB of text that expands to 2^n fields.
func diamondQuery(n int) string {
	var b strings.Builder
	b.WriteString("{ a: t { ...F0 } b: t { ...F0 } }")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, " fragment F%d on dmNode { a: t { ...F%d } b: t { ...F%d } }", i, i+1, i+1)
	}
	fmt.Fprintf(&b, " fragment F%d on dmNode { name }", n)
	return b.String()
}

func TestDiamondFragmentsAreAnalysedInLinearTime(t *testing.T) {
	t.Parallel()
	q := diamondQuery(30)
	if len(q) > 3000 {
		t.Fatalf("the query is %d bytes", len(q))
	}
	for _, tc := range []struct {
		name   string
		limits exec.Limits
		want   string // a substring of the response
	}{
		{"no limits", exec.Limits{}, `{"data":{"a":null,"b":null}}`},
		{"SafeLimits", exec.SafeLimits(), `Query depth 32 exceeds the maximum allowed depth of 12.`},
		{"depth only", exec.Limits{MaxDepth: 12}, `Query depth 32 exceeds the maximum allowed depth of 12.`},
		{"complexity only", exec.Limits{MaxComplexity: 5000}, `exceeds the maximum allowed complexity of 5000.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := engineOf(t, diamondSchema(), func(c *exec.Config) { c.Limits = tc.limits })
			got := within(t, time.Second, tc.name, func() string { return run(t, e, q, "") })
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// Ten members, each with a field of the interface type itself: the look-ahead of the
// planner must not expand k^depth selections.
type (
	hNodeI  interface{ isH() }
	HFields struct {
		Name   string `json:"name"`
		Parent hNodeI `json:"parent"`
	}
	h0 struct{ HFields }
	h1 struct{ HFields }
	h2 struct{ HFields }
	h3 struct{ HFields }
	h4 struct{ HFields }
	h5 struct{ HFields }
	h6 struct{ HFields }
	h7 struct{ HFields }
	h8 struct{ HFields }
	h9 struct{ HFields }
)

func (h0) isH() {}
func (h1) isH() {}
func (h2) isH() {}
func (h3) isH() {}
func (h4) isH() {}
func (h5) isH() {}
func (h6) isH() {}
func (h7) isH() {}
func (h8) isH() {}
func (h9) isH() {}

func recursiveAbstractSchema() *Schema {
	s := NewSchema()
	Interface[hNodeI, HFields](s, Member[h0](), Member[h1](), Member[h2](), Member[h3](), Member[h4](),
		Member[h5](), Member[h6](), Member[h7](), Member[h8](), Member[h9]())
	Query(s, "node", func(ctx context.Context, in struct{}) (hNodeI, error) {
		return h0{HFields{Name: "x", Parent: h1{HFields{Name: "y"}}}}, nil
	})
	return s
}

func TestRecursiveAbstractSelectionIsPlannedInLinearTime(t *testing.T) {
	t.Parallel()
	const depth = 20
	q := "{ node " + strings.Repeat("{ parent ", depth) + "{ name }" + strings.Repeat(" }", depth) + " }"
	for _, tc := range []struct {
		name   string
		limits exec.Limits
		want   string
	}{
		{"no limits", exec.Limits{}, `{"data":{"node":{"parent":{"parent":null}}}}`},
		{"SafeLimits", exec.SafeLimits(), `exceeds the maximum allowed depth of 12.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := engineOf(t, recursiveAbstractSchema(), func(c *exec.Config) { c.Limits = tc.limits })
			got := within(t, time.Second, tc.name, func() string { return run(t, e, q, "") })
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
	// a depth that is allowed, with the data
	e := engineOf(t, recursiveAbstractSchema(), func(c *exec.Config) { c.Limits = exec.SafeLimits() })
	got := within(t, time.Second, "allowed", func() string {
		return run(t, e, `{ node { name parent { name parent { name } } } }`, "")
	})
	if want := `{"data":{"node":{"name":"x","parent":{"name":"y","parent":null}}}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The complexity does not wrap around ------------------------------------------------

type ovKid struct {
	Name string `json:"name"`
}

func TestComplexityDoesNotOverflow(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "roots", func(ctx context.Context, in struct {
		First int `arg:"first" default:"1"`
	}) ([]ovKid, error) {
		return nil, nil
	}, ListSizeArg("first"))
	Field[ovKid](s, "kids", func(ctx context.Context, src *ovKid, in struct {
		First int `arg:"first" default:"1"`
	}) ([]ovKid, error) {
		return nil, nil
	}, ListSizeArg("first"))
	e := engineOf(t, s, func(c *exec.Config) { c.Limits.MaxComplexity = 5000 })
	const big = 2147483647
	for levels := 3; levels <= 4; levels++ {
		q := "{ roots(first: 2147483647) " + strings.Repeat("{ kids(first: 2147483647) ", levels-1) + "{ name }" + strings.Repeat(" }", levels-1) + " }"
		t.Run(fmt.Sprintf("%d levels", levels), func(t *testing.T) {
			got := run(t, e, q, "")
			if !strings.Contains(got, "exceeds the maximum allowed complexity of 5000.") || strings.Contains(got, "complexity -") {
				t.Errorf("a product of %d must not wrap around: %s", big, got)
			}
		})
	}
	// the same through a variable
	q := `query ($n: Int) { roots(first: $n) { kids(first: $n) { kids(first: $n) { name } } } }`
	got := run(t, e, q, `{"n": 2147483647}`)
	if !strings.Contains(got, "exceeds the maximum allowed complexity of 5000.") || strings.Contains(got, "complexity -") {
		t.Errorf("variables: %s", got)
	}
}

// A panic on the goroutine of the caller ---------------------------------------------

// panicInputs panics in Solve for every resolver that needs injection, or, with
// inBind, in the binding of the arguments that Solve asks for.
type panicInputs struct{ inBind bool }

func (p panicInputs) Solve(ctx context.Context, f *model.Field, bind func(in reflect.Value) []schema.ErrorDetail) (reflect.Value, []schema.ErrorDetail, error) {
	if !p.inBind {
		panic("provider boom")
	}
	impl := f.Impl.(*resolverImpl)
	in := reflect.New(impl.in).Elem()
	bind(in)
	return in, nil, nil
}

type boomArg struct {
	V int `json:"v"`
}

func (*boomArg) Validate() error { panic("validate boom") }

func panicSchema(doneA, doneB *atomic.Bool) *Schema {
	s := NewSchema()
	Query(s, "slowA", func(ctx context.Context, in struct{}) (string, error) {
		time.Sleep(60 * time.Millisecond)
		doneA.Store(true)
		return "a", nil
	})
	Query(s, "slowB", func(ctx context.Context, in struct{}) (string, error) {
		time.Sleep(60 * time.Millisecond)
		doneB.Store(true)
		return "b", nil
	})
	Query(s, "withProvider", func(ctx context.Context, in struct {
		Who string `header:"x-who"`
	}) (*string, error) {
		return nil, nil
	})
	Query(s, "validated", func(ctx context.Context, in struct {
		Input boomArg `arg:"input"`
	}) (*string, error) {
		return nil, nil
	})
	Query(s, "validatedInjected", func(ctx context.Context, in struct {
		Who   string  `header:"x-who"`
		Input boomArg `arg:"input"`
	}) (*string, error) {
		return nil, nil
	})
	return s
}

func TestPanicOfTheCallerIsAFieldErrorAndTheChildrenAreJoined(t *testing.T) {
	leakCheck(t)
	for _, tc := range []struct {
		name   string
		inputs exec.Inputs
		field  string
		args   string
	}{
		{"provider", panicInputs{}, "withProvider", ""},
		{"bind in the injected input", panicInputs{inBind: true}, "validatedInjected", `(input: {v: 1})`},
		{"bind without injection", panicInputs{}, "validated", `(input: {v: 1})`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doneA, doneB atomic.Bool
			e := engineOf(t, panicSchema(&doneA, &doneB), func(c *exec.Config) {
				c.Inputs = tc.inputs
				c.MaskErrors = true
			})
			f := tc.field + tc.args
			var first string
			// the position of the failing field does not change the response
			for i, order := range []string{
				"slowA slowB " + f, f + " slowA slowB", "slowA " + f + " slowB",
			} {
				doneA.Store(false)
				doneB.Store(false)
				ctx, rep := quiet()
				var got string
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Errorf("order %q: Execute panicked: %v", order, r)
						}
					}()
					got = runCtx(ctx, t, e, exec.Request{Query: "{ " + order + " }"})
				}()
				if !doneA.Load() || !doneB.Load() {
					t.Errorf("order %q: Execute returned before the siblings ended (A=%v B=%v)", order, doneA.Load(), doneB.Load())
				}
				if rep.count() != 1 {
					t.Errorf("order %q: reported %d, want 1", order, rep.count())
				}
				for _, want := range []string{`"slowA":"a"`, `"slowB":"b"`, `"` + tc.field + `":null`, `"message":"Internal Server Error"`, `"path":["` + tc.field + `"]`} {
					if !strings.Contains(got, want) {
						t.Errorf("order %q: missing %s in %s", order, want, got)
					}
				}
				// the errors have the same text in every order (the locations differ)
				norm := got
				if a, b, c := strings.Index(got, `"locations"`), strings.Index(got, `"path"`), strings.Index(got, `"data"`); a >= 0 && b > a && c > b {
					norm = got[:a] + got[b:c]
				}
				if i == 0 {
					first = norm
				} else if norm != first {
					t.Errorf("order %q: errors differ:\n got  %s\n want %s", order, norm, first)
				}
			}
		})
	}
}

func TestPanicInTheMiddleOfAListJoinsTheElements(t *testing.T) {
	leakCheck(t)
	type row struct {
		N int `json:"n"`
	}
	var finished atomic.Int32
	s := NewSchema()
	Query(s, "rows", func(ctx context.Context, in struct{}) ([]*row, error) { return []*row{{1}, {2}, {3}, {4}}, nil })
	Field[row](s, "slow", func(ctx context.Context, src *row, in struct{}) (int, error) {
		time.Sleep(40 * time.Millisecond)
		finished.Add(1)
		return src.N, nil
	})
	Field[row](s, "guarded", func(ctx context.Context, src *row, in struct {
		Who string `header:"x-who"`
	}) (*string, error) {
		return nil, nil
	})
	e := engineOf(t, s, func(c *exec.Config) { c.Inputs = panicInputs{} })
	ctx, _ := quiet()
	var got string
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("Execute panicked: %v", r)
			}
		}()
		got = runCtx(ctx, t, e, exec.Request{Query: `{ rows { slow guarded } }`})
	}()
	if finished.Load() != 4 {
		t.Errorf("Execute returned with %d of 4 elements finished", finished.Load())
	}
	if !strings.Contains(got, `"guarded":null`) || strings.Count(got, `"path":["rows"`) != 4 {
		t.Errorf("got %s", got)
	}
}

// The amplification of an error --------------------------------------------------------

type bigIn struct {
	Name string `json:"name"`
}

func TestVariableErrorsDoNotRepeatAHugeValue(t *testing.T) {
	t.Parallel()
	s := NewSchema()
	Query(s, "q", func(ctx context.Context, in struct {
		Input bigIn `arg:"input"`
	}) (string, error) {
		return "", nil
	})
	e := engineOf(t, s)
	var b strings.Builder
	b.WriteString(`{"in": {"name": "` + strings.Repeat("x", 1<<20) + `"`)
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, `, "unknown%d": [1,2,3,[4,[5,[6]]]]`, i)
	}
	b.WriteString("}}")
	got := run(t, e, `query ($in: bigInInput!) { q(input: $in) }`, b.String())
	if n := strings.Count(got, `is not defined by type`); n != 50 {
		t.Errorf("%d unknown-field errors, want 50 (the limit of the errors)", n)
	}
	if !strings.Contains(got, "Too many errors processing variables") {
		t.Errorf("no limit message: %.300s", got)
	}
	if len(got) > 40_000 {
		t.Errorf("the response is %d bytes: the value is printed in full in every error", len(got))
	}
	// the value is still recognisable, and the string is cut
	if !strings.Contains(got, `got invalid value {\"name\":\"xxxxxxxx`) {
		t.Errorf("the value is not shown: %.300s", got)
	}
}

// The plan knows that a resolver is below a field also through fragments, type
// conditions and directives, so that the elements are still completed in parallel
// (the memo of the look-ahead must give the answer of the collection it replaced).
func TestParallelismThroughFragmentsAndAbstractTypes(t *testing.T) {
	type row struct {
		N int `json:"n"`
	}
	for _, tc := range []struct {
		name, query, vars string
	}{
		{"fragment", `{ rows { ...F } } fragment F on row { slow }`, ""},
		{"inline fragment", `{ rows { ... on row { slow } } }`, ""},
		{"nested fragments", `{ rows { ...A } } fragment A on row { ...B } fragment B on row { n slow }`, ""},
		{"include", `query ($on: Boolean!) { rows { ... @include(if: $on) { slow } } }`, `{"on": true}`},
		{"same key merged", `{ rows { n } rows { slow } }`, ""},
		{"through an interface", `{ pets { ...P } } fragment P on hPet { slow }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := NewSchema()
				Query(s, "rows", func(ctx context.Context, in struct{}) ([]row, error) { return []row{{1}, {2}, {3}, {4}}, nil })
				Query(s, "pets", func(ctx context.Context, in struct{}) ([]hPet, error) {
					return []hPet{hDog{HPetFields{"a"}}, hDog{HPetFields{"b"}}, hCat{HPetFields{"c"}}}, nil
				})
				Interface[hPet, HPetFields](s, Member[hDog](), Member[hCat]())
				Field[row](s, "slow", func(ctx context.Context, src *row, in struct{}) (int, error) {
					time.Sleep(slow)
					return src.N, nil
				})
				Field[HPetFields](s, "slow", func(ctx context.Context, src *HPetFields, in struct{}) (string, error) {
					time.Sleep(slow)
					return src.Name, nil
				})
				e := engineOf(t, s)
				start := time.Now()
				got := run(t, e, tc.query, tc.vars)
				if elapsed := time.Since(start); elapsed != slow {
					t.Errorf("elapsed %v, want %v (the elements ran one after the other)\n%s", elapsed, slow, got)
				}
				if strings.Contains(got, "errors") {
					t.Errorf("response %s", got)
				}
			})
		})
	}
}

type (
	hPet       interface{ isHPet() }
	HPetFields struct {
		Name string `json:"name"`
	}
	hDog struct{ HPetFields }
	hCat struct{ HPetFields }
)

func (hDog) isHPet() {}
func (hCat) isHPet() {}
