// Package jsonx abstracts JSON encoding and decoding and provides ordered objects.
//
// It is the single JSON layer of the framework (CLAUDE.md section 12: the
// experimental encoding/json/v2 is not used). The package covers four things.
//
//   - A [Codec] abstraction with a default implementation on top of
//     encoding/json that follows Starlette's JSONResponse,
//     json.dumps(ensure_ascii=False, allow_nan=False, separators=(",", ":")),
//     for everything except number formatting: compact separators, no HTML
//     escaping, U+2028 / U+2029 written raw, and NaN / Infinity rejected with
//     an error. Floats reached through typed Go values use encoding/json's
//     format (1.0 is written as 1); only values inside an [Object] and
//     [AppendPyFloat] use Python's repr format (1.0). The schema serializer
//     (P1-08) does not use this codec for typed model output; it writes floats
//     itself in one of two formats: pydantic-core's JSON writer (response_model
//     fast path: "0.00001", "1e-6", null for NaN) or Python's repr (explicit
//     response class and jsonable_encoder: "1e-05", NaN is an error).
//   - [Object], an insertion-ordered JSON object (a Python dict) used where key
//     order is observable, notably the OpenAPI document.
//   - [Parse] / [ParseOrdered], a decoder that reproduces Python json.loads:
//     the same grammar, the same error messages and the same character-based
//     error positions that FastAPI reports in its json_invalid errors.
//   - [StripNulls] / [MarshalOmitNull], which drop null-valued object members
//     recursively, as jsonable_encoder(exclude_none=True) does.
package jsonx
