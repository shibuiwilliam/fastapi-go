# Conditional OpenAPI from Settings and Env Vars

You may want the OpenAPI document and the interactive docs in development, and not in production. This page turns them on or off with a setting that comes from an environment variable.

## Why turn the docs off { #why-turn-the-docs-off }

In production, the docs can show more than you want to publish: every route, every parameter, and the schemas of your models. You can serve them only to your own team, for example behind a proxy. When you do not need them at all, turn them off in the app.

/// warning
Turning the docs off hides the description of the API. It does not protect the routes. Someone who knows a route can still call it, so the routes need [authentication](../tutorial/security/index.md) either way.
///

## The URL is the switch { #the-url-is-the-switch }

The option `fastapi.OpenAPIURL` sets the URL of the OpenAPI document, which is `/openapi.json` by default. When you set it to the empty string, the app serves no document, and the pages that depend on it go away too: `/docs`, `/redoc`, and `/docs/oauth2-redirect`. A request to one of these paths gets the normal `404` answer, `{"detail":"Not Found"}`. Your own routes are not affected.

You can also turn off only one page. `fastapi.DocsURL("")` removes `/docs` and its redirect page, and `fastapi.RedocURL("")` removes `/redoc`. The document stays.

## Read the URL from the settings { #read-the-url-from-the-settings }

Put the URL in a settings struct, so that the environment decides. The page [Settings and Environment Variables](../advanced/settings.md) explains `settings.Load` in full. Here, the struct has one field:

{* examples/conditional-openapi/main.go region[settings] *}

The `default` tag is the value when the variable is not set. The `env` tag names the variable. Without it, the name would come from the field name `OpenAPIURL` in upper snake case, which is `OPEN_APIURL`, and that is not the name that you want.

Next, give the value to the app. Nothing else changes in the app:

{* examples/conditional-openapi/main.go region[root,app] *}

Load the settings when the program starts, and stop if they are wrong:

{* examples/conditional-openapi/main.go region[main] *}

## Check it { #check-it }

Run the example from the root of the repository. With no variable set, the document and the docs are on:

```sh
go run ./examples/conditional-openapi
```

Then set the variable to the empty string. The route `/` still answers, and `/openapi.json`, `/docs`, and `/redoc` answer `404`:

```sh
OPENAPI_URL= go run ./examples/conditional-openapi
```

A variable that is set to an empty value counts as set, so the empty string reaches the app. To move the document to another URL, set a path, for example `OPENAPI_URL=/api/openapi.json`. The docs page follows it, because the page loads the document from that URL.

/// info | The document is not built when the URL is empty
`Build` generates the OpenAPI document at startup only when the URL is not empty. With the URL empty, a type that cannot have a schema is not reported when the app starts. Run your tests with the docs on, so that such a mistake is found before production.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Settings are a struct.** FastAPI reads the URL from a `BaseSettings` class. FastAPI Go reads it from a struct that `settings.Load` fills, with the `env` and `default` tags.
* **An empty string, not `None`.** FastAPI turns the docs off with `openapi_url=None`. In Go, the string option takes `""`.
* **The environment name is explicit.** The derived name of the field `OpenAPIURL` is `OPEN_APIURL`, so the example names the variable with the `env` tag.

See also: [Metadata and Docs URLs](../tutorial/metadata.md) and [Intentional differences](../compatibility/differences.md).
