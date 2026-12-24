# How To - Recipes

These pages answer one question each, such as how to turn the docs off or how to test with a database. Most of them are independent of each other, so read the ones that apply to your project and skip the rest. If you are new to the framework, start with the [Tutorial](../tutorial/index.md).

## The recipes { #the-recipes }

- [General](general.md): pointers to the pages that answer common questions.
- [GraphQL](graphql.md): how to use the built-in `graphql` package instead of an external library.
- [Custom Request and Route Behavior](custom-request-and-route.md): change how a route reads the request or answers, with a middleware or an exception handler.
- [Conditional OpenAPI from Settings and Env Vars](conditional-openapi.md): turn the document and the docs off with a setting.
- [Extending OpenAPI](extending-openapi.md): change the generated document.
- [Separate OpenAPI Schemas for Input and Output or Not](separate-openapi-schemas.md): one schema or two for a model.
- [Custom Docs UI Static Assets (Self-Hosting)](custom-docs-ui-assets.md): serve the docs scripts and styles yourself.
- [Configure Swagger UI](configure-swagger-ui.md): set the parameters of Swagger UI.
- [Testing a Database](testing-database.md): give every test its own database.
- [Use Old 403 Authentication Error Status Codes](authentication-error-status-code.md): answer a missing credential with `403`.
- [Migrate from Pydantic v1 to Pydantic v2](migrate-from-pydantic-v1-to-pydantic-v2.md): why FastAPI Go has nothing to migrate.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The order.** The recipes follow the order of FastAPI's how-to section.
* **The style.** The Go recipes use options, struct tags, and middleware where FastAPI uses arguments, class attributes, and subclasses. The page of each recipe has its own section on the differences.

See also: [Intentional differences](../compatibility/differences.md).
