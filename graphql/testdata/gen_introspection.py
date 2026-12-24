"""Generates the introspection goldens of the graphql package from graphql-core.

    uv run --no-project --with graphql-core==3.2.7 python -I gen_introspection.py

For each <name>.graphql (the SDL goldens of the schema tests) it writes
introspection_<name>.json, the result of the standard introspection query that
graphql-core builds with every option on, run against build_schema(<sdl>). The Go
test runs the same query (introspection_query.graphql) on the executor and compares
the two (introspection_test.go). Development only: the Go tests never run Python.
"""

import json
import pathlib

from graphql import build_schema, get_introspection_query, graphql_sync

HERE = pathlib.Path(__file__).resolve().parent
NAMES = ["shop", "abstract", "resolvers"]

query = get_introspection_query(
    descriptions=True,
    specified_by_url=True,
    directive_is_repeatable=True,
    schema_description=True,
    input_value_deprecation=True,
)
(HERE / "introspection_query.graphql").write_text(query)

CASES = [
    ("shop", "type-item", '{ __type(name: "Item") { kind name description fields { name isDeprecated deprecationReason args { name defaultValue } type { kind name ofType { kind name ofType { kind name } } } } } }', None),
    ("shop", "type-item-deprecated", '{ __type(name: "Item") { fields(includeDeprecated: true) { name isDeprecated deprecationReason } } }', None),
    ("shop", "type-item-deprecated-var", 'query($d: Boolean) { __type(name: "Item") { fields(includeDeprecated: $d) { name } } }', {"d": True}),
    ("shop", "type-item-deprecated-null-var", 'query($d: Boolean) { __type(name: "Item") { fields(includeDeprecated: $d) { name } } }', {}),
    ("shop", "type-enum", '{ __type(name: "Category") { kind name enumValues { name isDeprecated } fields { name } } }', None),
    ("shop", "type-input", '{ __type(name: "ItemFilter") { kind inputFields { name defaultValue type { kind name ofType { kind name } } } fields { name } } }', None),
    ("shop", "type-scalar", '{ a: __type(name: "DateTime") { kind name description specifiedByURL } b: __type(name: "Int") { kind name specifiedByURL } }', None),
    ("shop", "type-unknown", '{ __type(name: "Nope") { name } }', None),
    ("shop", "type-introspection", '{ __type(name: "__Type") { kind name fields { name } } t: __type(name: "__TypeKind") { enumValues { name } } }', None),
    ("shop", "is-one-of", '{ a: __type(name: "ItemFilterInput") { isOneOf } b: __type(name: "Item") { isOneOf } c: __type(name: "Int") { isOneOf } }', None),
    ("shop", "schema-roots", '{ __schema { queryType { name } mutationType { name } subscriptionType { name } } }', None),
    ("shop", "schema-directives", '{ __schema { directives { name isRepeatable locations args { name type { kind name ofType { kind name } } defaultValue } } } }', None),
    ("shop", "typename", '{ __typename __schema { __typename queryType { __typename name } types { __typename } } __type(name: "Item") { __typename } }', None),
    ("shop", "fragments", '{ __schema { ...S } } fragment S on __Schema { queryType { ...T } } fragment T on __Type { name kind ... on __Type { fields { name } } }', None),
    ("shop", "skip-include", 'query($s: Boolean!) { __schema { queryType @skip(if: $s) { name } mutationType @include(if: $s) { name } } }', {"s": True}),
    ("shop", "alias", '{ q: __schema { root: queryType { n: name } } }', None),
    ("abstract", "interface", '{ __type(name: "Node") { kind name interfaces { name } possibleTypes { kind name } fields { name type { kind name ofType { kind name } } } } }', None),
    ("abstract", "union", '{ __type(name: "SearchResult") { kind name possibleTypes { name } fields { name } interfaces { name } } }', None),
    ("abstract", "object-implements", '{ __type(name: "User") { kind interfaces { name } possibleTypes { name } } }', None),
    ("abstract", "schema-description", '{ __schema { description } }', None),
    ("resolvers", "deprecated-args", '{ __type(name: "Query") { fields { name args { name defaultValue isDeprecated } } } }', None),
]

cases = []
for schema_name, case, q, variables in CASES:
    schema = build_schema((HERE / f"{schema_name}.graphql").read_text())
    r = graphql_sync(schema, q, variable_values=variables)
    assert r.errors is None, (case, r.errors)
    cases.append({"schema": schema_name, "name": case, "query": q, "variables": variables, "data": r.data})
(HERE / "introspection_cases.json").write_text(json.dumps(cases, indent=2, ensure_ascii=False) + "\n")
print("wrote introspection_cases.json")

# The descriptions of the introspection types, the built-in directives and their members,
# as graphql-core words them (the prelude of gqlparser has typos and older wording).
# They are written as a Go table that internal/exec/introspect.go applies (run gofmt -w on it afterwards).
tiny = graphql_sync(build_schema("type Query { a: Int }"), query).data["__schema"]
texts = {}
for t in tiny["types"]:
    if not t["name"].startswith("__"):
        continue
    if t["description"]:
        texts[t["name"]] = t["description"]
    for f in t["fields"] or []:
        if f["description"]:
            texts[f"{t['name']}.{f['name']}"] = f["description"]
        for a in f["args"]:
            if a["description"]:
                texts[f"{t['name']}.{f['name']}({a['name']})"] = a["description"]
    for v in t["enumValues"] or []:
        if v["description"]:
            texts[f"{t['name']}.{v['name']}"] = v["description"]
for d in tiny["directives"]:
    if d["description"]:
        texts["@" + d["name"]] = d["description"]
    for a in d["args"]:
        if a["description"]:
            texts[f"@{d['name']}({a['name']})"] = a["description"]
lines = [
    "// Code generated by graphql/testdata/gen_introspection.py from graphql-core 3.2.7; DO NOT EDIT.",
    "",
    "package exec",
    "",
    "// introDescriptions are the descriptions that graphql-js v16 gives the introspection",
    "// types, the specified directives and their members. The keys are \"__Type\",",
    "// \"__Type.field\", \"__Type.field(arg)\", \"__TypeKind.VALUE\", \"@directive\" and",
    "// \"@directive(arg)\".",
    "var introDescriptions = map[string]string{",
]
for k in sorted(texts):
    lines.append(f"\t{json.dumps(k)}: {json.dumps(texts[k])},")
lines.append("}")
out = HERE.parent / "internal" / "exec" / "introspect_texts.go"
out.write_text("\n".join(lines) + "\n")
print("wrote", out.relative_to(HERE.parent))

for name in NAMES:
    sdl = (HERE / f"{name}.graphql").read_text()
    schema = build_schema(sdl)
    result = graphql_sync(schema, query)
    assert result.errors is None, result.errors
    text = json.dumps({"data": result.data}, indent=2, ensure_ascii=False) + "\n"
    (HERE / f"introspection_{name}.json").write_text(text)
    print("wrote", f"introspection_{name}.json")
