// Package model is the GraphQL type model of the graphql package: it maps Go
// types to GraphQL types (docs/design/graphql.md §8.3), keeps the result in an
// ordered form, prints it as SDL in the format of graphql-js printSchema
// (§8.3.9) and loads the SDL with gqlparser to validate the schema.
//
// The model is built once, at Schema.Build time. Reflection is used here and
// only here: the executor works from the compiled model. The types of gqlparser
// stay inside this package (and the executor); they never reach the public API.
package model
