// Package exec is the GraphQL executor (docs/design/graphql.md section 8.4).
//
// An [Engine] is built once from a model.Schema. [Engine.Execute] runs one
// request: it gets the document (parse and validate with gqlparser, cached),
// picks the operation, coerces the variables (graphql-js wording), checks the
// limits and executes the selection set. Queries run their sibling fields in
// goroutines under a bound on the resolver code that runs at the same time;
// mutations run the root fields one after the other. The result is a tree that
// is written once it is complete, so that null propagation, the order of
// "errors" and the bytes of "data" do not depend on the scheduling.
//
// The package does not import core: a resolver is an opaque value that
// implements [Resolver], and the dependency injection of a resolver's input is
// a small interface ([Inputs]) that the graphql package implements on top of the
// core bridge.
package exec
