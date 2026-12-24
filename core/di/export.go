package di

import "reflect"

// This file holds the identifiers that the framework's own packages (core)
// need from the unexported state of this package. Each one is marked
// //fastapi:internal: it is not part of the public API and may change at any
// time. The public types get no extra methods for this, because the root
// package re-exports them as aliases.

// DependencySpec is the content of a [Dependency], as [SpecOf] returns it.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type DependencySpec struct {
	// Type is the dependency type; nil for a zero Dependency.
	Type reflect.Type
	// Scopes are the OAuth2 scopes of a [Security] dependency.
	Scopes []string
	// Scope is the scope set with [DepScope]; "" when not set.
	Scope Scope
	// UseCache is the value set with [UseCache]; nil when not set.
	UseCache *bool
	// MaxConcurrency is the limit set with [DepMaxConcurrency]; MaxConcurrencySet
	// tells 0 (an error) from no option. Limit identifies the declaration (the same
	// for every copy of the Dependency), nil when there is no limit.
	MaxConcurrency    int
	MaxConcurrencySet bool
	Limit             any
}

// SpecOf returns what d was created with ([Dep], [Security] and their
// options).
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func SpecOf(d Dependency) DependencySpec {
	spec := DependencySpec{
		Type: d.typ, Scopes: d.scopes, Scope: d.cfg.scope, UseCache: d.cfg.useCache,
		MaxConcurrency: d.cfg.maxConc, MaxConcurrencySet: d.cfg.maxConcSet,
	}
	if d.cfg.limit != nil {
		spec.Limit = d.cfg.limit
	}
	return spec
}

// ProvideConfig is the result of applying [ProvideOption] values, as
// [ProvideSettings] returns it.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type ProvideConfig struct {
	// Scope is the default scope of the provider; "" when not set.
	Scope Scope
	// MaxConcurrency is the limit given to [ProvideMaxConcurrency]; MaxConcurrencySet
	// tells ProvideMaxConcurrency(0) (an error) from no option.
	MaxConcurrency    int
	MaxConcurrencySet bool
	Concurrent        bool
}

// ProvideSettings applies opts in order to a zero [ProvideConfig] and returns
// it. A nil option is skipped.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func ProvideSettings(opts []ProvideOption) ProvideConfig {
	var c ProvideConfig
	for _, o := range opts {
		if o != nil {
			o.applyProvide(&c)
		}
	}
	return c
}
