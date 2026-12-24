# General - How To - Recipes

This page collects pointers to the pages of this site that answer common questions. Each entry says what you want to do and where to read about it.

## Data and responses { #data-and-responses }

- **Return only some of the fields of a model, for example to hide a password.** Declare a second struct as the response model. See [Response Model - Return Type](../tutorial/response-model.md) and [Extra Models](../tutorial/extra-models.md).
- **Turn any value into something that JSON can hold.** See [JSON Compatible Encoder](../tutorial/encoder.md).
- **Choose the status code of a response.** See [Response Status Code](../tutorial/response-status-code.md).
- **Return an error to the client.** See [Handling Errors](../tutorial/handling-errors.md).
- **Send a response that you built yourself.** See [Return a Response Directly](../advanced/response-directly.md).

## Documentation and OpenAPI { #documentation-and-openapi }

- **Add tags, a summary, a description, or a response description, or mark a route as deprecated.** See [Path Operation Configuration](../tutorial/path-operation-configuration.md).
- **Set the title, the version, the contact, and the URLs of the docs.** See [Metadata and Docs URLs](../tutorial/metadata.md).
- **Turn the docs off in production.** See [Conditional OpenAPI from Settings and Env Vars](conditional-openapi.md).
- **Change how Swagger UI looks or behaves.** See [Configure Swagger UI](configure-swagger-ui.md).
- **Load the docs scripts and styles from your own server or another CDN.** See [Custom Docs UI Static Assets (Self-Hosting)](custom-docs-ui-assets.md).
- **Add something to the OpenAPI document that no option reaches.** See [Extending OpenAPI](extending-openapi.md).
- **Describe more responses, or set options of an operation by hand.** See [Additional Responses in OpenAPI](../advanced/additional-responses.md) and [Path Operation Advanced Configuration](../advanced/path-operation-advanced-configuration.md).
- **Decide whether a model has one schema or two, for input and for output.** See [Separate OpenAPI Schemas for Input and Output or Not](separate-openapi-schemas.md).
- **Generate a client for your API from the document.** See [Generating SDKs](../advanced/generate-clients.md).

## Security { #security }

- **Protect routes with a token or a password.** See [Security](../tutorial/security/index.md).
- **Answer a missing credential with another status code.** See [Use Old 403 Authentication Error Status Codes](authentication-error-status-code.md).
- **Allow a browser on another origin to call the API.** See [CORS (Cross-Origin Resource Sharing)](../tutorial/cors.md).

## Request handling { #request-handling }

- **Change how a request is read, or add something to the answer of a group of routes.** See [Custom Request and Route Behavior](custom-request-and-route.md) and [Middleware](../tutorial/middleware.md).
- **Do work after the response is sent.** See [Background Tasks](../tutorial/background-tasks.md).
- **Run code at startup and shutdown, or keep a resource for the whole life of the app.** See [Lifespan Dependencies](../advanced/lifespan.md).
- **Read configuration from the environment.** See [Settings and Environment Variables](../advanced/settings.md).
- **Run the app behind a reverse proxy.** See [Behind a Proxy](../advanced/behind-a-proxy.md).

## Testing and debugging { #testing-and-debugging }

- **Call your app from a test.** See [Testing](../tutorial/testing.md).
- **Replace a dependency in a test.** See [Testing Dependencies with Overrides](../advanced/testing-dependencies.md).
- **Give every test its own database.** See [Testing a Database](testing-database.md).
- **Run the app in a debugger.** See [Debugging](../tutorial/debugging.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A list of links.** This page has no behavior of its own, so there is nothing to compare. Each page that it links to has its own section on the differences from FastAPI.

See also: [Intentional differences](../compatibility/differences.md).
