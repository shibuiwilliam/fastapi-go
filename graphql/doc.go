// Package graphql provides a code-first GraphQL server that shares models,
// dependency injection and validation with the REST layer.
//
// The schema is built from Go types (Strawberry's approach): a Go struct is an
// object type, an input struct (or a struct used as an argument) is an input
// object, a type that implements schema.Enum is an enum, a Go interface
// registered with [Union] or [Interface] is a union or an interface. Names,
// descriptions and deprecations come from the same struct tags the REST layer
// reads, plus a few graphql tags.
//
// # Strawberry correspondence
//
//	graphql.NewSchema          strawberry.Schema
//	graphql.AutoCamelCase      StrawberryConfig(auto_camel_case=...)
//	graphql.Object             @strawberry.type
//	graphql.Input              @strawberry.input
//	graphql.Enum               @strawberry.enum
//	graphql.Scalar             strawberry.scalar
//	graphql.Union              strawberry.union
//	graphql.Interface          @strawberry.interface
//	graphql.ID                 strawberry.ID
//	graphql.Description        description=...
//	graphql.Deprecated         deprecation_reason=...
//	graphql.TypeName           name=...
//	graphql.Query              a field of the Query class (@strawberry.field)
//	graphql.Mutation           @strawberry.mutation
//	graphql.Subscription       @strawberry.subscription
//	graphql.Field, Method      a resolver method of a type (@strawberry.field)
//	graphql.Dependencies       permission_classes / dependencies=[...]
//
// # Resolvers
//
// A resolver is a function func(ctx context.Context, in In) (Out, error)
// registered with [Query], [Mutation] or [Subscription] (which returns an
// iter.Seq2[Out, error]), or, for a field of an object type, with [Field],
// [Method] or [MethodArgs]. In is a struct, like the input of a REST route: its
// arg:"name" fields, and its path, query, body, form and file fields, are the
// GraphQL arguments (constraint tags such as ge and max_length apply), its
// depends and security fields are resolved by the same dependency injection as
// REST, and header and cookie fields are read from the HTTP request. Of the
// injected types only fastapi.HTTPConnection and fastapi.SecurityScopes are
// allowed. Definition errors are reported by [Schema.Build].
//
// The schema is described and validated by [Schema.Build]; [Schema.SDL] returns
// it in the format of graphql-js printSchema.
package graphql
