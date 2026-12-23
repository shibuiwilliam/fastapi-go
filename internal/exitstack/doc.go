// Package exitstack provides a LIFO cleanup stack with error propagation.
//
// It is the Go counterpart of Python's contextlib.AsyncExitStack as used by
// FastAPI. FastAPI keeps one stack per request scope for yield dependencies:
// scope["fastapi_function_astack"] (closed right after the endpoint returns,
// before the response is sent) and scope["fastapi_inner_astack"] (closed after
// the response has been sent). In FastAPI Go each of those is a separate
// [Stack] value; this package only implements the stack itself and is
// agnostic about when it is closed.
//
// Semantics, relative to AsyncExitStack:
//
//   - Callbacks run in reverse registration order (LIFO).
//   - Every callback receives the error currently "in flight". It starts as
//     the error passed to [Stack.Close] (the handler's error) and, whenever a
//     callback fails, becomes errors.Join(new, previous). The new error comes
//     first so errors.As / errors.Is find it before older ones (Python: a new
//     exception raised in __aexit__ replaces the current one and chains the
//     old one as __context__).
//   - A failing or panicking callback never prevents the remaining callbacks
//     from running.
//   - Callbacks cannot suppress the in-flight error (Python's __aexit__
//     returning True). In Go a cleanup reports only its own failures.
//   - Callbacks run with a context detached from cancellation
//     ([context.WithoutCancel]) so that cleanup still happens after the
//     client disconnected or the request deadline expired. Context values are
//     preserved.
//   - Close is idempotent. Concurrent callers wait for the first Close to
//     finish; a callback that closes its own stack with the context it was
//     given gets nil immediately (no deadlock).
package exitstack
