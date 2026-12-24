package exec

import (
	"sync"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// ResolveInfo describes the field a resolver is running for (graphql-js:
// GraphQLResolveInfo; Strawberry: Info). It is exported by the graphql package as
// graphql.ResolveInfo; [InfoFrom] reads it from the context of a resolver.
type ResolveInfo struct {
	FieldName     string // the name in the schema
	Alias         string // the key in the response (FieldName when there is no alias)
	ParentType    string // "Query", "Item", ...
	ReturnType    string // "[Review!]!", ...
	Path          []any  // the response path: strings and ints
	OperationName string
	OperationType string // "query", "mutation" or "subscription"

	selected func() []string
	once     sync.Once
	names    []string
}

// SelectedFields returns the names of the fields that are selected directly under
// the field (fragments and @skip / @include are applied, without duplicates, in
// the order of the selection). It is empty for a field of a scalar type.
func (i *ResolveInfo) SelectedFields() []string {
	if i == nil {
		return nil
	}
	i.once.Do(func() {
		if i.selected != nil {
			i.names = i.selected()
		}
	})
	return append([]string(nil), i.names...)
}

// Config configures an [Engine].
type Config struct {
	// MaxParallelism bounds the resolver code that runs at the same time in one
	// operation. 0 means [DefaultMaxParallelism]; 1 runs one at a time.
	MaxParallelism int
	// Limits are the query limits; the zero value is "unlimited".
	Limits Limits
	// DisableIntrospection rejects __schema and __type (graphql-js:
	// NoSchemaIntrospectionCustomRule).
	DisableIntrospection bool
	// DocumentCacheSize is the number of parsed documents kept; 0 means 1000, a
	// negative number turns the cache off.
	DocumentCacheSize int
	// MaskErrors hides the message of an error that is not a *Error.
	MaskErrors bool
	// Presenter maps the error of a resolver (see [ErrorPresenter]).
	Presenter ErrorPresenter
	// Inputs builds the input of the resolvers that need dependency injection. When
	// nil, such a resolver fails with an internal error.
	Inputs Inputs
}

// Limits are the limits on a query (docs/design/graphql.md 8.4.11). A value of 0
// is unlimited; the default of a Mount is unlimited too, as in graphql-js and
// Strawberry.
//
// The executor starts a goroutine for each element of a list whose elements have
// resolvers (so that a DataLoader sees all the keys before it sends a batch), so
// the size of such a list is the number of goroutines. MaxComplexity, with a
// ListSizeArg on the list fields, is what bounds the sizes that a client can ask
// for; without it, bound the lists in the resolvers.
type Limits struct {
	MaxTokens     int
	MaxDepth      int
	MaxComplexity int
	// DefaultListSize multiplies the children of a list field when the size is not
	// known: the field has no ListSizeArg, or the argument is not given and has no
	// integer default. 0 means 1.
	DefaultListSize int
}

// SafeLimits returns the limits of graphql.SafeLimits().
func SafeLimits() Limits {
	return Limits{MaxTokens: 15000, MaxDepth: 12, MaxComplexity: 5000, DefaultListSize: 10}
}

// Request is one GraphQL request.
type Request struct {
	Query         string
	OperationName string
	// Variables is the "variables" object: a *jsonx.Object (as the parser makes it),
	// a map[string]any, or nil.
	Variables any
	// AllowedOperations, when not nil, limits the kinds of operation that may run (a
	// GET allows only queries). An operation of another kind is a request error.
	AllowedOperations []model.Op
}

// Response is the result of [Engine.Execute].
type Response struct {
	// Data is the JSON of "data"; HasData is false for a request error (the
	// response has no "data" key).
	Data    []byte
	HasData bool
	Errors  []*ResponseError
	// Extensions is the "extensions" of the response.
	Extensions map[string]any
	// OperationType is "query", "mutation" or "subscription"; empty when no
	// operation was selected.
	OperationType string
	// OperationName is the name of the operation that was selected; empty for an
	// anonymous one and when none was selected.
	OperationName string

	// told: the tracer was told about the errors as the errors of a field (Failed), so
	// it is not told again that the request failed.
	told bool
}

// AppendJSON appends the response object: errors, data, extensions (the order of
// graphql-js v16).
func (r *Response) AppendJSON(dst []byte) []byte {
	dst = append(dst, '{')
	first := true
	if len(r.Errors) > 0 {
		dst = append(dst, `"errors":[`...)
		for i, e := range r.Errors {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = e.AppendJSON(dst)
		}
		dst = append(dst, ']')
		first = false
	}
	if r.HasData {
		if !first {
			dst = append(dst, ',')
		}
		dst = append(dst, `"data":`...)
		dst = append(dst, r.Data...)
		first = false
	}
	if len(r.Extensions) > 0 {
		if !first {
			dst = append(dst, ',')
		}
		dst = append(dst, `"extensions":`...)
		dst = appendExtensions(dst, r.Extensions)
	}
	return append(dst, '}')
}

// JSON returns the response as JSON.
func (r *Response) JSON() []byte { return r.AppendJSON(nil) }
