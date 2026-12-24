package graphql

import "github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"

// Error is the error that a resolver returns to control what the client sees
// (graphql-js: GraphQLError; Strawberry: a raised exception with extensions;
// Apollo Server: GraphQLError with extensions.code). The executor finds it with
// errors.As, so a resolver may wrap it.
//
// Message is the "message" of the entry in the response's "errors" list,
// Extensions its "extensions" ("code" is written first, the other keys in
// ascending order), and Err the cause, which is not sent to the client.
//
//	return nil, &graphql.Error{Message: "not allowed", Extensions: map[string]any{"code": "FORBIDDEN"}}
type Error = exec.Error

// ErrorPresenter turns the error of a resolver into the error that is sent to the
// client (Apollo Server: formatError; Strawberry: process_errors). A presenter that
// returns nil leaves the error to the default mapping.
type ErrorPresenter = exec.ErrorPresenter
