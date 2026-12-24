# Adding Features

This section explains how to add a feature to FastAPI Go: a public function or type, a middleware, a security scheme, a schema type, or a struct tag. This page has the checklist that every feature goes through. The other pages cover what is specific to each kind.

## Before you add a feature { #before-you-add-a-feature }

1. Check the [compatibility matrix](../../compatibility/matrix.md). It shows which FastAPI pages FastAPI Go supports and in what state. A feature that FastAPI has and the matrix lists as missing is a good candidate. A feature that FastAPI does not have needs a stronger reason.
2. Read the reference implementation. The source and the tests of FastAPI, Starlette, uvicorn, and Pydantic decide what the behavior must be, not your memory and not the documentation. `make ref` fetches the pinned versions into `.ref/`. See [Development Setup](../setup.md).
3. Open an issue first, and describe what you want to add and why. This is required for a public API, a change of behavior that differs from FastAPI, a new dependency, and a new default or limit. A maintainer decides these, as described in [Recording Decisions](decisions.md). A small bug fix or a test does not need an issue.

## Checklist { #checklist }

Go through the list before you open a pull request. The pull request template has the same items.

1. **Write the tests first.** Take the expected values from the reference implementation. For anything that you can observe over HTTP, add a case to the compatibility tests; see [Compatibility Tests](../testing/compat.md). Run the tests and see them fail before you write the code.
2. **Write the code in the right place.** [Repository Layout](../repository-layout.md) says where each kind of code goes, and [Dependency Policy](../dependency-policy.md) says what the core packages may import.
3. **Write the godoc.** Every exported identifier has a doc comment. The first sentence starts with the name, and the comment names the FastAPI or Starlette counterpart, or says that FastAPI has none. [Adding Public API](public-api.md) has the details.
4. **Add the public API in the right way.** A new name in the root package is listed in the facade and generated. Follow the steps in [Adding Public API](public-api.md).
5. **Add or update the example.** A feature that a tutorial page teaches has one directory in `examples/`, with a test. The documentation includes the code from there; it does not copy it. See [Writing Documentation](../writing-docs.md).
6. **Update the documentation.** Update the page that describes the feature. If you need a new page, ask a maintainer first. A page has a row in the design of the site before you write it, as described in [Add a page](../writing-docs.md#add-a-page).
7. **Record the difference from FastAPI.** If the behavior differs on purpose, say so in the "Compatibility notes" part of the pull request. A maintainer records it.
8. **Add a changelog entry.** A change that users can see gets a line under "Unreleased" in `CHANGELOG.md`. See [Releasing](../release.md).
9. **Run the checks.** `make verify` runs formatting, vet, the build, the tests with the race detector, the linter, and the documentation checks. See [Development Workflow](../workflow.md).

## Guides { #guides }

- [Adding Public API](public-api.md): naming rules, where the code goes, the facade, and what the compatibility promise covers.
- [Adding Middleware](middleware.md): the two kinds of middleware, their order, and how to add a standard one.
- [Adding a Security Scheme](security-scheme.md): what must match FastAPI, the shape of a scheme, and the security review.
- [Adding a Schema Type](schema-type.md): decoding, error messages, and JSON Schema for a new type.
- [Adding a Struct Tag](struct-tag.md): where tags are parsed, and why the vet tool changes with them.
- [Recording Decisions](decisions.md): when a decision is needed, and how to propose one.
