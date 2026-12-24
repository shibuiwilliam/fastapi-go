package schema

import (
	"fmt"
	"strconv"
	"strings"
)

// notImplemented is the panic value used by the P0-05 API stubs.
const notImplemented = "schema: not implemented (P0-05 API stub)"

// Loc is an error location: strings (field names, aliases) and ints (indexes),
// for example Loc{"body", "items", 0, "price"} (pydantic: loc).
type Loc []any

// ErrorDetail is one validation error in pydantic's format (pydantic_core:
// ErrorDetails). FastAPI serializes it without the url key.
type ErrorDetail struct {
	// Type is the error type, a stable identifier such as "missing",
	// "int_parsing" or "string_too_short" (pydantic: type).
	Type string `json:"type"`
	// Loc is the location of the error: the source ("body", "query", ...), then
	// the field names and the list indexes down to the failing value (pydantic:
	// loc).
	Loc Loc `json:"loc"`
	// Msg is the human-readable message (pydantic: msg).
	Msg string `json:"msg"`
	// Input is the value that failed validation (pydantic: input).
	Input any `json:"input"`
	// Ctx holds the values the message was rendered from, such as the bound of
	// a constraint; nil when the error type has none (pydantic: ctx).
	Ctx map[string]any `json:"ctx,omitempty"`
}

// ValidationError is a list of validation errors (pydantic: ValidationError).
type ValidationError struct {
	details []ErrorDetail
}

// NewValidationError returns a *ValidationError with the given details.
func NewValidationError(details ...ErrorDetail) *ValidationError {
	return &ValidationError{details: details}
}

// Errors returns the details in order.
func (e *ValidationError) Errors() []ErrorDetail { return e.details }

// errorURLPrefix is the documentation URL pydantic appends to every built-in
// error in str(ValidationError) (the pydantic major.minor version is part of it).
const errorURLPrefix = "https://errors.pydantic.dev/2.14/v/"

// Error implements error. The text follows pydantic's str(ValidationError):
//
//	2 validation errors
//	query.limit
//	  Input should be a valid integer, unable to parse string as an integer [type=int_parsing, input_value='x', input_type=str]
//	    For further information visit https://errors.pydantic.dev/2.14/v/int_parsing
//	...
//
// A location has its items joined by "." (an item containing "." is quoted with
// backticks); the first line has no "for <title>" part because a
// ValidationError does not know the model it came from. The input is shown
// through Python's repr, shortened to 50 bytes with "..." in the middle. Errors
// whose type is not a pydantic-core one (custom errors and the ip_* errors, which
// pydantic raises as PydanticCustomError) have no documentation line.
func (e *ValidationError) Error() string {
	var b strings.Builder
	n := len(e.details)
	b.WriteString(strconv.Itoa(n))
	b.WriteString(" validation error")
	if n != 1 {
		b.WriteByte('s')
	}
	for i := range e.details {
		b.WriteByte('\n')
		writeLine(&b, &e.details[i])
	}
	return b.String()
}

// writeLine writes one error in pydantic's pretty format (PyLineError::pretty).
func writeLine(b *strings.Builder, d *ErrorDetail) {
	if len(d.Loc) > 0 {
		for i, it := range d.Loc {
			if i > 0 {
				b.WriteByte('.')
			}
			s := fmt.Sprint(it)
			if str, ok := it.(string); ok && strings.Contains(str, ".") {
				s = "`" + s + "`"
			}
			b.WriteString(s)
		}
		b.WriteByte('\n')
	}
	b.WriteString("  ")
	b.WriteString(d.Msg)
	b.WriteString(" [type=")
	b.WriteString(d.Type)
	if d.Type != "default_factory_not_called" {
		b.WriteString(", input_value=")
		b.WriteString(truncateRepr(pyRepr(d.Input), 50))
		b.WriteString(", input_type=")
		b.WriteString(pyTypeName(d.Input))
	}
	b.WriteByte(']')
	if spec := lookupError(d.Type); spec != nil && spec.Core {
		b.WriteString("\n    For further information visit ")
		b.WriteString(errorURLPrefix)
		b.WriteString(d.Type)
	}
}

// truncateRepr shortens s to about limit bytes the way pydantic-core's
// write_truncated_to_limited_bytes does: the first ceil(limit/2) bytes, "...",
// then the last ceil(limit/2)-1 bytes, both cut on character boundaries.
func truncateRepr(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	mid := (limit + 1) / 2
	head := mid
	for head > 0 && !isRuneStart(s, head) {
		head--
	}
	tail := len(s) - (mid - 1)
	for tail < len(s) && !isRuneStart(s, tail) {
		tail++
	}
	return s[:head] + "..." + s[tail:]
}

func isRuneStart(s string, i int) bool { return i >= len(s) || s[i]&0xC0 != 0x80 }

// CustomError is an error with its own type and message template, returned from
// Validate methods to control the reported type (pydantic: PydanticCustomError).
// The message template uses {name} placeholders filled from Ctx.
type CustomError struct {
	Type    string
	Message string
	Ctx     map[string]any
}

// NewCustomError returns a *CustomError.
func NewCustomError(typ, message string, ctx map[string]any) *CustomError {
	return &CustomError{Type: typ, Message: message, Ctx: ctx}
}

// Error implements error. It returns the message with every {name} placeholder
// replaced by the str() of the Ctx value (PydanticCustomError.format_message).
func (e *CustomError) Error() string { return formatCustomMessage(e.Message, e.Ctx) }
