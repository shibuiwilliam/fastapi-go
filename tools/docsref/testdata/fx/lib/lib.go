// Package lib is the sub-package fixture. It has every kind of declaration,
// e.g. types, functions, constants and variables.
package lib

import (
	"context"
	"errors"
	"fmt"
)

// Mode selects a mode (e.g. fast or slow). The second sentence is not shown.
type Mode uint8

// The modes.
const (
	// ModeFast is the fast mode.
	ModeFast Mode = iota
	ModeSlow
	modeHidden
)

// Version is the version of the fixture (a quoted "value", i.e. text).
const Version = "1.0"

// ErrNope is returned for nothing.
var ErrNope = errors.New("nope")

// Timeout is a variable without a documented type.
var Timeout = 30

// Config configures things.
type Config struct {
	// Name is the name. It is required.
	Name   string
	Port   int // Port is the port; zero means the default.
	hidden int
	Base
	Tags   map[string]string `json:"tags"`
	Inline struct {
		A int
	}
	Fn func(ctx context.Context, n int) error
}

// Base is embedded in Config.
type Base struct{ ID int }

// Run runs c (FastAPI: run). It returns when ctx ends.
func (c *Config) Run(ctx context.Context, opts ...Option) error { return nil }

// String implements fmt.Stringer.
func (c Config) String() string { return "" }

func (c *Config) unexported() {}

// Option is a functional option.
type Option func(*Config)

// New creates a Config.
func New[T any](x T) *Config { return nil }

// Store is a key-value store.
type Store interface {
	fmt.Stringer
	// Get returns the value for key.
	Get(key string) (string, bool)
	Put(key, value string)
	private()
}

// Alias is another name for Config.
type Alias = Config

// Set is a set of comparable values.
type Set[T comparable] map[T]struct{}

// Num constrains numbers.
type Num interface{ ~int | ~float64 }

// Sum adds the numbers (a pipe | in prose).
func Sum[T ~int | ~float64](xs ...T) T { var z T; return z }

// Convert converts a value with a callback.
//
// Unstable: engine API of the fixture. It may change in any release.
func Convert(
	a, b int,
	c func(int) error,
	d ...string,
) (int, error) {
	return 0, nil
}

// Old does the old thing.
//
// Deprecated: use New instead.
func Old() {}

// Both is unstable and deprecated: a Markdown-hostile description with *stars*, <angle> brackets, a_b and _lead and [Config] links and [Config.Run] ones.
func Both() {}

func unexported() {}
