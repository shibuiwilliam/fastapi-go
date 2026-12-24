package core

import (
	"fmt"
	"reflect"
	"runtime/debug"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The build side of the extension bridge (export_ext.go): asking the extension for its
// entries once, and checking them with the routes at Build.

// extOf returns the ExtInputs of an API or WebSocket route, nil for any other.
func extOf(rr *resolvedRoute) *ExtInputs {
	if rr == nil || rr.entry == nil {
		return nil
	}
	if k := rr.entry.kind; k != routeAPI && k != routeWebSocket {
		return nil
	}
	return rr.entry.cfg.ext
}

// prepare calls ExtSpec.Prepare and analyses the input types, once. What is wrong with
// them is in x.errs (Build reports it); an entry whose input cannot be analysed has a nil
// x.deps[i] and is not compiled.
func (x *ExtInputs) prepare() {
	x.once.Do(func() {
		defer func() {
			if v := recover(); v != nil {
				x.errs = append(x.errs, fmt.Errorf("fastapi: ExtSpec.Prepare panicked: %v\n%s", v, debug.Stack()))
				x.entries, x.deps = nil, nil
			}
		}()
		entries, err := x.spec.Prepare()
		x.errs = params.FlattenErrors(x.errs, err)
		x.entries = entries
		x.deps = make([]*params.Dependant, len(entries))
		for i, e := range entries {
			if e.In == nil || e.In.Kind() != reflect.Struct {
				what := "nil"
				if e.In != nil {
					what = reflectx.TypeString(e.In)
				}
				x.errs = append(x.errs, fmt.Errorf("fastapi: %s: the input type %s must be a struct", e.Label, what))
				continue
			}
			dep, err := params.DependantOf(e.In)
			if err == nil {
				err = dep.Prepare()
			}
			if err == nil && x.spec.Owned != nil {
				dep, err = dep.Without(x.spec.Owned)
			}
			if err != nil {
				for _, sub := range params.FlattenErrors(nil, err) {
					x.errs = append(x.errs, fmt.Errorf("fastapi: %s: %w", e.Label, sub))
				}
				continue
			}
			x.deps[i] = dep
		}
	})
}

// extUnit is entry i of x as route rr serves it.
type extUnit struct {
	rr *resolvedRoute
	x  *ExtInputs
	i  int
}

// extUnits is what the Build check of the dependencies adds for the routes that have an
// ExtInputs: the entries to compile, and the errors of preparing them (once per ExtInputs).
type extUnits struct {
	units []extUnit
	errs  []error
}

// extUnits collects the entries of the routes that have an ExtInputs, in route order.
func (a *App) extUnits(routes []*resolvedRoute) (u extUnits) {
	prepared := map[*ExtInputs]bool{}
	for _, rr := range routes {
		x := extOf(rr)
		if x == nil {
			continue
		}
		x.prepare()
		if !prepared[x] {
			prepared[x] = true
			u.errs = append(u.errs, x.errs...)
		}
		for i := range x.entries {
			if x.deps[i] != nil {
				u.units = append(u.units, extUnit{rr: rr, x: x, i: i})
			}
		}
	}
	// The ExtInputs that belong to the App (AttachExtInputs) are served as the App's own.
	for _, at := range a.attachedExts() {
		x := at.x
		x.prepare()
		if !prepared[x] {
			prepared[x] = true
			u.errs = append(u.errs, x.errs...)
		}
		for i := range x.entries {
			if x.deps[i] != nil {
				u.units = append(u.units, extUnit{rr: at.rr, x: x, i: i})
			}
		}
	}
	return u
}

// maxExtRoutesShown limits the routes named in an error of ExtSpec.Check, as the routes of
// a dependency error are limited.
const maxExtRoutesShown = 5

// check runs ExtSpec.Check on the compiled graph of every unit (graphs[k] is the graph of
// units[k], nil if it could not be compiled, which the dependency errors already say). An
// error with the same text for the same entry on several routes is one error that names
// the routes.
func (u extUnits) check(graphs []*depgraph.Graph) (errs []error) {
	type key struct {
		x   *ExtInputs
		i   int
		msg string
	}
	type found struct {
		err    error
		label  string
		routes []string
	}
	index := map[key]*found{}
	var order []*found
	for k, unit := range u.units {
		x := unit.x
		if x.spec.Check == nil || graphs[k] == nil {
			continue
		}
		for _, err := range checkSafely(x, unit.i, graphs[k]) {
			kk := key{x, unit.i, err.Error()}
			f := index[kk]
			if f == nil {
				f = &found{err: err, label: x.entries[unit.i].Label}
				index[kk] = f
				order = append(order, f)
			}
			f.routes = append(f.routes, unit.rr.entry.label())
		}
	}
	for _, f := range order {
		shown, more := f.routes, ""
		if len(shown) > maxExtRoutesShown {
			more = fmt.Sprintf(" and %d more", len(shown)-maxExtRoutesShown)
			shown = shown[:maxExtRoutesShown]
		}
		errs = append(errs, fmt.Errorf("fastapi: %s (%s%s): %w", f.label, strings.Join(shown, ", "), more, f.err))
	}
	return errs
}

// checkSafely calls ExtSpec.Check, turning a panic into an error.
func checkSafely(x *ExtInputs, i int, g *depgraph.Graph) (errs []error) {
	defer func() {
		if v := recover(); v != nil {
			errs = append(errs, fmt.Errorf("ExtSpec.Check panicked: %v\n%s", v, debug.Stack()))
		}
	}()
	for _, err := range x.spec.Check(x.entries[i], g) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}
