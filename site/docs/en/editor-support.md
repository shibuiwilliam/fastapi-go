# Editor Support

FastAPI Go has no editor extension of its own. It does not need one for most of what an editor helps with, because the handlers, the input structs, and the registration functions are ordinary typed Go code, and `gopls`, the language server of Go, understands them. For the part that is not Go code, the struct tags, use `fastapi-go vet`.

This page lists what each tool does for FastAPI Go code, and what it does not do.

## What `gopls` gives you { #what-gopls-gives-you }

Any editor that uses `gopls` works the same way: Visual Studio Code with the Go extension, GoLand, Neovim, Emacs, Helix, and others.

* **Types in the registration.** `fastapi.Get` is generic over the input and output types of the handler, and `gopls` shows the types that it inferred from your function. For the handler of the [Quick Start](quickstart.md), the signature help of `fastapi.Get(app, "/", root)` reads `Get(r core.Registrar, path string, h func(ctx context.Context, in struct{}) (Message, error), opts []core.RouteOption)`, with your own `In` and `Out`.
* **Documentation on hover.** The public functions and types have doc comments that name the FastAPI feature that they correspond to, for example `Get registers a GET operation (FastAPI: @app.get)`. The same text is available with `go doc github.com/shibuiwilliam/fastapi-go Get`.
* **A wrong handler is a compile error.** A function that does not have the shape `func(ctx context.Context, in In) (Out, error)` does not compile. For `fastapi.Get(app, "/", func() {})`, `gopls` reports `type func() of (func() literal) does not match func(ctx context.Context, in In) (Out, error) (cannot infer In and Out)`.
* **Go to definition and find references.** From a route registration you can jump to the handler and to its input struct, and from a handler you can find the line that registers it. This is how you find the routes of a handler, since there are no decorators to search for.
* **Completion** of the names of the `fastapi` package and of the fields of your structs, as for any Go package.
* **The syntax of a tag.** `gopls` runs the `structtag` check of `go vet`, so a tag that is not valid, such as `` `query: "q"` `` with a space after the colon, is underlined: `struct field tag ... not compatible with reflect.StructTag.Get: bad syntax for struct tag value`.

## What it does not give you { #what-it-does-not-give-you }

* **No completion or check of the tag names.** To the language server a tag is a string. It does not suggest `max_length`, and it does not warn about `maxlength`. Use [`fastapi-go vet`](cli/vet.md).
* **No route explorer or route search.** The FastAPI extension for Visual Studio Code and Cursor shows the routes of the app in a tree, and searches them. For FastAPI Go, use these:
    * the `/docs` page of the running app, which lists every route;
    * the route table that the app logs when it starts in debug mode (see [Dev and Run](cli/dev-and-run.md#debug-mode));
    * `fastapi-go openapi --indent 2`, which writes the full document (see [Exporting OpenAPI, Proto, and SDL](cli/export.md)).
* **No link from a test call to its route.** A path in a string, such as `c.Get("/items/5")`, is not connected to the registration. Search for the path.

## Check the tags with `fastapi-go vet` { #check-the-tags-with-fastapi-go-vet }

The analyzer finds what `gopls` cannot: misspelled tag names, constraints that do not fit the type of the field, and path parameters that do not match the path. For this struct, `gopls check` prints nothing, and `fastapi-go vet` prints the mistake:

```text
main.go:12:17: unknown tag "maxlength"; did you mean "max_length"? (unknown tags are ignored, so a misspelled constraint would be lost)
```

`gopls` does not run custom analyzers. To see the result close to the code, run the check from the editor in one of these ways:

* **A task or a command.** Run `fastapi-go vet` in the terminal of the editor, or define a task that runs it. The output lines have the form `file:line:column: message`, which many editors can turn into clickable problems.
* **`go vet` with a tool.** `go vet -vettool=$(which fastapi-go-vet) ./...` runs the standard checks and this one together. If your editor lets you set the flags of `go vet`, pass `-vettool` there.
* **A pre-commit hook and CI.** See [Use it in CI and editors](cli/vet.md#use-it-in-ci-and-editors).

The analyzer is also published as a package, `analyzer.Analyzer` in `github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet/analyzer`, for tools that run `go/analysis` analyzers. This page does not describe a setup for one of those tools, because none was tested.

## Tips for tags { #tips-for-tags }

* **Spell the name of the tag out when it matters.** A field with an empty name, such as `query:""`, takes its name from the Go field name in snake case, so `ItemID` becomes `item_id`. A rename of the field in your editor changes the name of the parameter that clients see. Give the name explicitly (`query:"item_id"`) for a public API.
* **Test each route.** `vet` and the startup check find mistakes in the declarations. A test that sends a valid and an invalid request to each route finds the rest. See [Testing](tutorial/testing.md).

## Differences from FastAPI { #differences-from-fastapi }

* **No extension, no application discovery.** FastAPI has an extension that discovers the app and lists its path operations, and a `[tool.fastapi]` setting for the entry point. In FastAPI Go the program starts in `main`, and `gopls` already knows the code, so there is nothing to configure.
* **Tag names are checked by a separate tool.** Python sees `Query(max_length=5)` as a call and checks the argument names. Go sees a string, so `fastapi-go vet` checks it.
* **Navigation uses the Go tools.** You jump from a registration to a handler with go to definition, instead of the route explorer of the extension.

See also: [Intentional differences](compatibility/differences.md).
