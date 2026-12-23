package exceptions

// notImplemented is the panic value used by the P0-05 API stubs of the
// Error methods. Every body that panics with it is replaced by a real
// implementation in P2-09 (see docs/design/api.md). It duplicates the constant
// of package core, which keeps the stubs of the exception handlers.
const notImplemented = "fastapi: not implemented (P0-05 API stub)"
