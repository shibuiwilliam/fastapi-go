package graphql

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// ResolveInfo describes the field that a resolver is running for (graphql-js:
// GraphQLResolveInfo; Strawberry: Info). Read it with [InfoFromContext].
//
// FieldName is the name in the schema, Alias the key in the response, ParentType
// and ReturnType the type names ("Query", "[Review!]!"), Path the response path
// (strings and ints), OperationName and OperationType ("query", "mutation") the
// operation. SelectedFields returns the names that the query selects directly
// under the field, with fragments and @skip / @include applied: a resolver can use
// it to load only what is asked for.
type ResolveInfo = exec.ResolveInfo

// InfoFromContext returns the info of the field that ctx was made for. It is nil
// outside of a resolver (a provider's context carries none, so that the values it
// caches do not depend on the field that happened to ask first).
func InfoFromContext(ctx context.Context) *ResolveInfo { return exec.InfoFrom(ctx) }
