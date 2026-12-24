# Learn

This section teaches the Go that FastAPI Go uses. If you know FastAPI, most of the ideas carry over. The Go-specific parts are explained here.

Start with [Installation](../install.md) and the [Quick Start](../quickstart.md). To run the app while you edit it, see [Dev and Run](../cli/dev-and-run.md).

## Pages { #pages }

- [Go Types for FastAPI Developers](go-types.md) covers struct tags, pointers, `Opt`, and generics.
- [Concurrency and Goroutines](concurrency.md) covers the `context.Context`, background tasks, and the order in which dependencies resolve.
- [Python to Go Cheat Sheet](python-to-go.md) lists the FastAPI names and their Go counterparts.

## Differences from FastAPI { #differences-from-fastapi }

- **Types first.** The framework reads the Go types for validation, the schema, and the dependencies. Learn the types before the framework.
- **Some Go knowledge is needed.** Structs, `error` values, and `context.Context` appear in every handler.

See also: [Compatibility differences](../compatibility/differences.md).
