// Package schema is the Pydantic-equivalent layer: type compilation, validation,
// lax type coercion, Pydantic-compatible error reporting, serialization and
// JSON Schema generation.
//
// Compile turns a Go type into a *Type, the shared, immutable and cached type
// model (kind, fields, constraints, Opt state, recursive references, hooks) that
// the decoder, validator, serializer and JSON Schema generator are built on.
package schema
