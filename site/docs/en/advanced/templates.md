# Templates

You can render HTML pages from your app with templates. The `templating` package renders `html/template` templates as responses, and it adds a `url_for` function that builds the URL of a named route. FastAPI Go does not ship a template engine of its own: Go's standard `html/template` does the work.

## Set up the templates { #set-up-the-templates }

Create a `templating.Templates` for a directory with `templating.NewDir`. A handler returns the result of its method `TemplateResponse`. It takes the request, the name of the template, and a map of values for the template:

{* examples/templates/main.go region[app] hl[4,6,8,9,10] *}

This app also mounts a directory of static files, so that the page can link to a style sheet. See [Static files](../tutorial/static-files.md).

Three details of the handler matter:

- The input struct has a `*fastapi.Request` field. `TemplateResponse` needs it, because `url_for` builds URLs from the request.
- The result type is `*templating.TemplateResponse`, and `fastapi.ResponseClass[fastapi.HTMLResponse]()` tells OpenAPI that the route answers with HTML, so the interactive docs show it as `text/html`.
- The template is rendered inside `TemplateResponse`, before any byte is written. A missing template or an error in the template is returned as an `error`. Return it from the handler and it becomes a `500` response, not a half-written page.

## Write the template { #write-the-template }

The template is a file in the directory that you gave to `NewDir`:

{* examples/templates/templates/item.html *}

The syntax is Go's `html/template`, not Jinja2. `{{ .id }}` prints the value `id` of the map that the handler passed. `url_for` is a function that `templating` adds. Its first argument is `$`, the data of the template, which carries the request. The next arguments are the name of the route and pairs of a parameter name and its value:

- `url_for $ "static" "path" "/styles.css"` is the URL of the static file, from the mount named `static`.
- `url_for $ "read_item" "id" .id` is the URL of the route `read_item`, which is the name that the route got from `fastapi.Name("read_item")`.

The result of `url_for` is an absolute URL, with the scheme and host of the request. To print only the path, read its `Path`, as the second template of the example does:

{* examples/templates/templates/item_path.html *}

/// tip
Put names on the routes that templates link to, with `fastapi.Name`. Then a change in a path does not break the pages.
///

## Run it { #run-it }

Run the example from the root of the repository, so that it finds the `templates` and `static` directories:

```sh
go run ./examples/templates
```

Open `http://127.0.0.1:8000/items/foo`. The page links to the static file and to itself:

{* compat/testdata/golden/templates/001/responses.json case[item] *}

The URLs follow the request. A request over `https` produces `https` URLs:

{* compat/testdata/golden/templates/001/responses.json case[https] show[response] *}

## Escaping { #escaping }

`html/template` escapes every value for the place where it appears: as text, inside an attribute, in a URL, in JavaScript, or in CSS. The escaping is always on, for every template name. For example, the id `a b` in the `href` of the example is written as a URL, so the space is percent-encoded (`a%20b`), while the same id as the text of the link is written as HTML. Jinja2 escapes only the HTML characters, so for a value that has a space, a quote, or a non-ASCII character in a URL, the link differs from the one that FastAPI writes. The difference is deliberate, and it is the safer one.

/// danger | Do not mark user input as safe
Values of the types `template.HTML`, `template.HTMLAttr`, `template.JS`, `template.CSS`, `template.JSStr`, `template.Srcset`, and `template.URL` are written without escaping, because the types say that they are already safe. Never convert user input to one of them. If you do, a visitor can put a script in your page. Keep user input as a plain `string` and let the template escape it.
///

## Directories and the lookup { #directories-and-the-lookup }

`NewDir` opens its directory with `os.OpenRoot`. A template name with `..`, a leading `/`, or a backslash is "not found". A symbolic link that leaves the directory is "not found" too, while a link that stays inside is followed. A template name that comes from a request therefore cannot read a file outside the directory. Still, do not let a request choose the name of a template without a list of the allowed names.

To read the templates from several directories, use `templating.New(templating.Dirs(a, b))`. To read them from an `embed.FS`, pass it to `templating.New`, which builds a single binary that carries its templates. The options include:

| Option | What it does |
|---|---|
| `templating.Funcs` | Adds functions to the template, as `template.FuncMap`. |
| `templating.ContextProcessors` | Adds values to the context of every `TemplateResponse` from functions of the request. Their values replace the ones that the handler passed. |
| `templating.Layouts` | Names files (glob patterns) that are parsed into every template, so a page can use their `define`d templates and override their `block`s. This is the counterpart of Jinja2's `extends` and `include`. |
| `templating.Delims` | Changes the `{{` and `}}` delimiters. |
| `templating.AutoReload` | Reads the files again on every render, for development. |

/// warning
Do not pass `os.DirFS` to `templating.New` for a directory that is not fully trusted. `os.DirFS` follows symbolic links that lead out of the directory, and `New` cannot prevent it. `NewDir` and `Dirs` can, because they use `os.Root`.
///

`TemplateResponse` also takes response options. `templating.WithBackground` attaches background tasks that run after the response is sent.

/// warning | A template called with other data
`$` is the data of the template that is running. In a template that you call with another value, as in `{{ template "row" .item }}`, `$` is `.item`, and `url_for $` fails with "no request in the template context". Call the template with the whole context, `{{ template "row" . }}`, or pass data that carries the request.
///

## Recap { #recap }

- Create `templating.NewDir("templates")`, return `tpl.TemplateResponse(request, "name.html", map[string]any{...})`, and set `fastapi.ResponseClass[fastapi.HTMLResponse]()`.
- Templates are Go `html/template` files. `url_for $ "route" "param" value` builds absolute URLs, and `.Path` gives the path only.
- Values are escaped by context. Do not wrap user input in `template.HTML` and the like.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **`html/template`, not Jinja2.** The syntax is different (`{{ .id }}` and `{{ url_for $ "read_item" "id" .id }}` instead of `{{ id }}` and `{{ url_for('read_item', id=id) }}`), and so are the filters and the control structures. Port your templates by hand.
* **Escaping is contextual and always on.** Jinja2 in Starlette escapes HTML for `.html` files. `html/template` also escapes for attributes, URLs, JavaScript, and CSS. A path value with a space, a quote, or a non-ASCII character is percent-encoded in an `href`, where Jinja2 only escapes the HTML characters. The golden files mark these cases as intentional differences.
* **The request is passed to the call.** FastAPI uses `templates.TemplateResponse(request=request, name=..., context=...)`. FastAPI Go uses `tpl.TemplateResponse(request, name, ctx)`. The template data is a copy of the map. Starlette changes the map that you pass.
* **Errors are returned.** A missing template or a template error comes back as an `error` before any byte is written.
* **`url_for` takes pairs.** The route name is followed by name and value pairs, and the first argument is `$` (or the request).
* **Template lookup is confined.** The directory is opened with `os.OpenRoot`, so a name or a link cannot lead out of it.

See also: [Intentional differences](../compatibility/differences.md).
