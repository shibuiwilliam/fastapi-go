package schema

// notImplemented is the panic value used by the P0-05 API stubs.
const notImplemented = "schema: not implemented (P0-05 API stub)"

// Loc is an error location: strings (field names, aliases) and ints (indexes),
// for example Loc{"body", "items", 0, "price"} (pydantic: loc).
type Loc []any

// ErrorDetail is one validation error in pydantic's format (pydantic_core:
// ErrorDetails). FastAPI serializes it without the url key.
type ErrorDetail struct {
	Type  string         `json:"type"`
	Loc   Loc            `json:"loc"`
	Msg   string         `json:"msg"`
	Input any            `json:"input"`
	Ctx   map[string]any `json:"ctx,omitempty"`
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

// Error implements error.
func (e *ValidationError) Error() string { panic(notImplemented) }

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

// Error implements error.
func (e *CustomError) Error() string { panic(notImplemented) }
