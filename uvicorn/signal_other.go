//go:build !unix

package uvicorn

import "os"

// raiseSignal does nothing where a process cannot be ended by a signal it
// sends itself (Windows): Main exits with 128 plus the signal number instead.
func raiseSignal(os.Signal) {}
