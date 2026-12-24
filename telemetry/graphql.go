package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// GraphQL operations (docs/design/telemetry.md section 4). The graphql package finds the
// RequestObserver of the request in the context, as core and grpcx do, and asks it for the
// span of each operation through the two methods below. They are the methods of
// graphql.TraceObserver, written with basic types only, so this package does not import
// graphql (which depends on a GraphQL parser) and graphql does not import OpenTelemetry.
//
// The spans follow the GraphQL semantic conventions of the schema (1.44.0), which are in the
// development stability level:
//
//   - the operation: a span named "{graphql.operation.type} {graphql.operation.name}"
//     (just the type for an anonymous operation) with the attributes graphql.operation.type
//     and graphql.operation.name, and graphql.document only with [GraphQLDocument]. It is an
//     internal span below the endpoint span of the route that serves the schema: the HTTP
//     request already has its server span. A subscription is one span for its whole life;
//     the events have none.
//   - a resolver (graphql.TraceFields): a span named after the schema coordinate
//     ("Query.item") with graphql.field.coordinate, graphql.field.name, graphql.field.type
//     (the return type) and graphql.field.path ("items.0.name"). The conventions have no
//     field spans, so these names follow the OpenTelemetry GraphQL instrumentation of
//     JavaScript.
//
// The operation span is created before the document is parsed, so that the steps of the
// compilation (the operations "graphql.parse" and "graphql.validate", spans named
// "fastapi.graphql.parse" and "fastapi.graphql.validate") are below it, and it takes its
// name and attributes when it ends, when the operation is known.

// GraphQLOperation starts the span of one GraphQL operation (graphql.TraceObserver).
func (s *reqState) GraphQLOperation(ctx context.Context, document string) (context.Context, func(opType, opName string, failure error)) {
	if s.opTracer == nil {
		return ctx, noGraphQLEnd
	}
	ctx, span := s.opTracer.Start(ctx, "graphql")
	return ctx, func(opType, opName string, failure error) {
		attrs := make([]attribute.KeyValue, 0, 3)
		name := "graphql"
		if opType != "" {
			name = opType
			attrs = append(attrs, attribute.String("graphql.operation.type", opType))
		}
		if opName != "" {
			if opType != "" {
				name += " " + opName
			}
			attrs = append(attrs, attribute.String("graphql.operation.name", opName))
		}
		if s.t.cfg.graphQLDocument && document != "" {
			attrs = append(attrs, attribute.String("graphql.document", document))
		}
		span.SetName(name)
		span.SetAttributes(attrs...)
		if failure != nil {
			span.SetAttributes(attribute.String("error.type", errorType(failure)))
			span.SetStatus(codes.Error, "")
		}
		span.End()
	}
}

func noGraphQLEnd(string, string, error) {}

// GraphQLField starts the span of one resolver call (graphql.TraceObserver).
func (s *reqState) GraphQLField(ctx context.Context, coordinate, parentType, field, returnType, path string) (context.Context, func(failure error)) {
	if s.opTracer == nil {
		return ctx, noEnd
	}
	ctx, span := s.opTracer.Start(ctx, coordinate, trace.WithAttributes(
		attribute.String("graphql.field.coordinate", coordinate),
		attribute.String("graphql.field.name", field),
		attribute.String("graphql.field.type", returnType),
		attribute.String("graphql.field.path", path),
	))
	_ = parentType // part of the coordinate
	return ctx, func(failure error) {
		if failure != nil {
			span.SetAttributes(attribute.String("error.type", errorType(failure)))
			span.SetStatus(codes.Error, "")
		}
		span.End()
	}
}
