package fastapi

import (
	"io"
	"log/slog"
	"os"
	"testing"
)

// The tests exercise the server-error paths on purpose; keep their log output
// out of the test log.
func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}
