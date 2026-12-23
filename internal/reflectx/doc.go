// Package reflectx parses struct tags, converts names, and builds field plans.
//
// It is the analysis layer shared by the parameter compiler, the schema
// compiler and the DI planner. Everything here runs at registration / Build()
// time; the request path uses the plans it produces and never calls back into
// tag parsing.
//
//   - names.go: snake_case / kebab-case conversion and ports of the Python
//     behaviour FastAPI's derived names depend on (str.title(), re.sub(r"\W")),
//     used for summary, operationId and field titles.
//   - funcname.go: endpoint names from Go function values (closures detected).
//   - tags.go: a strict struct-tag lexer and the parsers for the source tags,
//     constraint tags, defaults, documentation tags and model-level
//     configuration (docs/design/api.md §4).
//   - field.go: Plan (an input struct's analysed fields), ModelOf (body and
//     param models) and the injection-type classification.
//
// Definition errors are returned as values (*FieldError, joined), never
// panicked; the registration layer decides whether to panic or to hand them
// to Build().
package reflectx
