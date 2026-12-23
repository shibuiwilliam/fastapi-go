package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/sql-databases/* against the real FastAPI's answers
// (SQLModel + SQLite): the whole sequence of creates, reads, updates and deletes, one
// database per case.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "sql-databases", tutorials, nil)
}
