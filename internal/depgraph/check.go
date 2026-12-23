package depgraph

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The Build check of the dependencies: every definition error of the provider
// registrations, and every problem of the dependency graph of every route (a type
// that nothing provides, a cycle, a scope violation), reported together.
//
// The graph itself is compiled in graph.go (CompileGraph); this file collects
// its problems across routes, so that a problem that many routes meet is one error
// that names them. The registries a route sees (its chain) are assembled by
// package core, which knows the routers.

// maxRequirersShown limits the routes named in a dependency error.
const maxRequirersShown = 5

// Requirer is who needs a dependency: the field of an input struct, or an option,
// of a route; Via names the provider whose In holds the field.
type Requirer struct {
	// Route is the label of the route.
	Route string
	// Field is the field ("pvListIn.DB") or the option ("Dependencies(...)").
	Field string
	// Via names the provider whose In holds the field, "" for a field of the
	// route's own input.
	Via string
}

func (r Requirer) String() string {
	if r.Via != "" {
		return fmt.Sprintf("%s (%s, in %s)", r.Route, r.Field, r.Via)
	}
	return fmt.Sprintf("%s (%s)", r.Route, r.Field)
}

// findingKey identifies one distinct problem: a missing type, an invalid struct
// dependency, or a message (a cycle, a scope error), whichever routes meet it.
type findingKey struct {
	kind ProbKind
	typ  reflect.Type
	msg  string
}

// finding is one distinct problem, with who needs it.
type finding struct {
	key findingKey
	// err is the analysis error of a struct dependency.
	err       error
	requirers []Requirer
	seen      map[Requirer]bool
	// hints are registered types that look like what the requirers meant.
	hints []reflect.Type
}

// depChecker compiles the dependency graphs of the routes of one App and
// collects their problems.
type depChecker struct {
	seenSet  map[*ProviderSet]bool
	found    map[findingKey]*finding
	order    []*finding
	registry []error
}

// Check returns the definition errors of the providers and of the dependency
// graphs of routes: types nothing provides, cycles, scope violations (FastAPI has
// no counterpart; it fails while it solves the request). It is run by the Build
// check of core.
//
// registries are the provider registries to check even if no route needs them:
// the App's own, the webhooks router's and those of the routers reached through
// IncludeRouter. The registries of each route's own chain are checked too, since
// the same router included under different parents has different chains. The
// graphs are compiled to be checked: graphs[i] is the graph of routes[i] (nil
// where CompileGraph returns none) and is for that check only; the request path
// compiles its own.
func Check(registries []*ProviderSet, routes []*Route) (graphs []*Graph, errs []error) {
	c := &depChecker{seenSet: map[*ProviderSet]bool{}, found: map[findingKey]*finding{}}
	for _, s := range registries {
		c.addSet(s)
	}
	graphs = make([]*Graph, len(routes))
	for i, r := range routes {
		// The route sees the routers of its include path, which differs for the
		// same router included under different parents.
		for _, s := range r.Chain {
			c.addSet(s)
		}
		g, probs := CompileGraph(r)
		graphs[i] = g
		for _, p := range probs {
			c.add(p)
		}
	}

	errs = c.registry
	for _, f := range c.order {
		errs = append(errs, f.report())
	}
	return graphs, errs
}

// addSet collects the registration errors of s, once.
func (c *depChecker) addSet(s *ProviderSet) {
	if c.seenSet[s] {
		return
	}
	c.seenSet[s] = true
	c.registry = append(c.registry, s.Load().Errs...)
}

// add records a problem of a route.
func (c *depChecker) add(p Problem) {
	k := findingKey{kind: p.Kind, typ: p.Typ, msg: p.Msg}
	f := c.found[k]
	if f == nil {
		f = &finding{key: k, err: p.Err, seen: map[Requirer]bool{}}
		c.found[k] = f
		c.order = append(c.order, f)
	}
	if !f.seen[p.Req] {
		f.seen[p.Req] = true
		f.requirers = append(f.requirers, p.Req)
	}
	for _, h := range p.Hints {
		if !slices.Contains(f.hints, h) {
			f.hints = append(f.hints, h)
		}
	}
}

// maxHints limits the "did you mean" candidates.
const maxHints = 3

// nearTypes returns the types registered in chain that t is probably confused
// with, in registration order (innermost registry first). Dependency types match
// exactly, so these are the usual slips: T for *T (or the reverse), a registered
// implementation for the interface a field asks for (or the reverse), and a
// distinct named type with the same underlying type.
func nearTypes(chain ProviderChain, t reflect.Type) (out []reflect.Type) {
	for _, set := range chain {
		for _, p := range set.Load().Order {
			k := p.Key
			if k != t && !slices.Contains(out, k) && looksLike(t, k) {
				out = append(out, k)
				if len(out) == maxHints {
					return out
				}
			}
		}
	}
	return out
}

func looksLike(want, have reflect.Type) bool {
	switch {
	case want.Kind() == reflect.Pointer && want.Elem() == have, have.Kind() == reflect.Pointer && have.Elem() == want:
		return true
	case want.Kind() == reflect.Interface && want.NumMethod() > 0 && have.Implements(want):
		return true
	case have.Kind() == reflect.Interface && have.NumMethod() > 0 && want.Implements(have):
		return true
	}
	// A defined type with the same underlying type: convertible, and of the same
	// kind (int and string are convertible to each other, but nobody means one by
	// the other).
	return want.Kind() == have.Kind() && want.Kind() != reflect.Interface && want.Kind() != reflect.Pointer &&
		want.Name() != "" && have.Name() != "" && want.ConvertibleTo(have)
}

// report is the error of a finding: one per problem, naming the requirers.
func (f *finding) report() error {
	shown, more := f.requirers, ""
	if len(shown) > maxRequirersShown {
		more = fmt.Sprintf("\n  ... and %d more", len(shown)-maxRequirersShown)
		shown = shown[:maxRequirersShown]
	}
	var b strings.Builder
	switch f.key.kind {
	case ProbStruct:
		fmt.Fprintf(&b, "fastapi: struct dependency %s is not valid: %v", reflectx.TypeString(f.key.typ), f.err)
	case ProbMissing:
		fmt.Fprintf(&b, "fastapi: no provider for type %s: register one with fastapi.Provide, ProvideWithCleanup or ProvideValue (on the App or a router), or make it a struct dependency", reflectx.TypeString(f.key.typ))
	default:
		fmt.Fprintf(&b, "fastapi: %s", f.key.msg)
	}
	b.WriteString("\n  required by:")
	for _, r := range shown {
		b.WriteString("\n    ")
		b.WriteString(r.String())
	}
	b.WriteString(more)
	if len(f.hints) > 0 {
		names := make([]string, len(f.hints))
		for i, h := range f.hints {
			names[i] = reflectx.TypeString(h)
		}
		fmt.Fprintf(&b, "\n  did you mean %s? (registered: %s; a dependency type must match exactly: T, *T, an interface and the type that implements it are different keys)",
			names[0], strings.Join(names, ", "))
	}
	return errors.New(b.String())
}
