package graphql

import (
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// engine builds the executor of the schema (docs/design/graphql.md 8.4). The
// schema is built first; the engine resolves every type and prepares every
// resolver, so a mistake in a resolver's input is reported here and not by the
// first request. Mount (P10-08) creates one engine per mount with its options;
// P10-04 has no public entry point, the tests and the transports use this.
func (s *Schema) engine(cfg exec.Config) (*exec.Engine, error) {
	if err := s.Build(); err != nil {
		return nil, err
	}
	return exec.New(s.built, cfg)
}
