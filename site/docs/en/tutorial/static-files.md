# Static Files

You can serve static files, such as images, CSS, and JavaScript, from a directory. The `staticfiles` package has the handler for it. You mount the handler at a path of your app.

/// tip
If you need to host a frontend, use `app.Frontend` instead. It serves the files of a built frontend, and handles routing on the client side. Read about it in [Frontend](frontend.md).
///

## Use the static files handler { #use-the-static-files-handler }

* Import `staticfiles`.
* Create a handler with `staticfiles.New`, and tell it where the files are with `staticfiles.Dir`.
* Mount the handler at a path with `app.Mount`.

{* examples/static-files/main.go region[static] hl[3] *}

`staticfiles.Handler` is an `http.Handler`. `Mount` takes any `http.Handler`, so you can mount the handlers of other libraries in the same way.

The example program calls `newApp("static")`. The directory `static` is relative to the working directory of the process, and it must exist when the app starts, or `staticfiles.New` panics.

/// warning | Everything in the directory is public
The handler serves every file below the directory, including files whose names start with a dot, such as `.env`, and backups of editors. Point `staticfiles.Dir` at a directory that holds only what you want to publish.
///

### What is "mounting" { #what-is-mounting }

"Mounting" means adding a complete, independent application at a specific path. The mounted application handles all the sub-paths.

This is different from an `APIRouter`. A mounted application is independent, so the OpenAPI document and the docs of your main app do not include anything from it. This example has no routes, so its OpenAPI document has no paths:

{* compat/testdata/golden/static-files/001/responses.json case[openapi] *}

You can read more about mounting in [Sub Applications](../advanced/sub-applications.md).

## Details { #details }

The first argument of `Mount`, `"/static"`, is the path where the handler is mounted. Any path that starts with `/static` is handled by it. The handler sees only the part below the mount path.

`staticfiles.Dir("static")` is the name of the directory with your files.

The option `fastapi.Name("static")` gives the mount a name that the app can use internally.

The name lets the app build the URL of a file. The parameter `path` is the rest of the path below the mount, so this call returns the path `/static/sample.txt`:

{* examples/static-files/main_test.go region[url-path-for] *}

You can change all of these to fit your app.

## What the handler answers { #what-the-handler-answers }

For this example, say that the directory has the file `sample.txt`. A `GET` request for it gets the file, with the headers that let a client cache it and ask for a range:

{* compat/testdata/golden/static-files/001/responses.json case[file] headers[content-type,content-length,accept-ranges] *}

The values of `ETag` and `Last-Modified` come from the file. A `HEAD` request gets the same headers without the body.

A client can ask for a part of a file with the `Range` header, and gets `206`:

{* compat/testdata/golden/static-files/001/responses.json case[range-prefix] headers[content-type,content-length,content-range] *}

When the client already has the file, it can ask with `If-None-Match` or `If-Modified-Since`, and gets `304` without a body:

{* compat/testdata/golden/static-files/001/responses.json case[not-modified] *}

A file that does not exist, and a directory, get `404`. This is the same JSON answer as for any other unknown path:

{* compat/testdata/golden/static-files/001/responses.json case[missing] *}

The handler serves only `GET` and `HEAD`. Another method gets `405`, with the header `Allow: GET, HEAD`:

{* compat/testdata/golden/static-files/001/responses.json case[post] headers[content-type,allow] *}

A request for the mount path without the trailing slash is redirected with status `307` to the path with it:

{* compat/testdata/golden/static-files/001/responses.json case[mount-no-slash] headers[location] *}

The errors are `HTTPException` errors raised inside the app, so the exception handlers of your app answer them. See [Handling Errors](handling-errors.md). Middleware, such as [CORS](cors.md), sees the responses.

## Options { #options }

You pass options to `staticfiles.New`:

| Option | What it does | Default |
|---|---|---|
| `staticfiles.HTML(true)` | HTML mode. A request for a directory is answered with its `index.html`, and a page that is not found with `404.html`, when the source has one. | off |
| `staticfiles.CheckDir(false)` | Skips the check, at construction, that the directory exists. A request that arrives while the directory is still missing is a server error, not a `404`. | on |
| `staticfiles.ModTime(t)` | The modification time for files that have none, such as the files of an `embed.FS`. | the creation time of the handler |
| `staticfiles.FollowSymlinks(true)` | Follows a symbolic link even when it leads out of the directory. | off |

`staticfiles.Open` is `New` that returns an error instead of panicking.

/// danger | Symbolic links
By default the handler follows a symbolic link only while it stays inside the directory. With `FollowSymlinks(true)`, a link in the directory can expose any file that the process can read. Do not use it for a directory with content that you do not trust, such as uploads.
///

### Embedded files { #embedded-files }

The files do not have to be on disk. `staticfiles.FS(fsys)` serves any `fs.FS`, for example an `embed.FS`, and you can narrow it with `fs.Sub`. The files of an `embed.FS` have no modification time, so the handler uses its creation time, and each replica of your app then has a different `ETag`. Give the replicas the build time with `staticfiles.ModTime`, so that they agree. `staticfiles.Union(sources...)` searches several sources in order, and serves the first match.

### Safe paths { #safe-paths }

The handler never serves a file outside the directory. It treats a path with `..`, with an empty segment (`//`), with a NUL byte, with a backslash, or with invalid UTF-8 as a file that does not exist. A `.` segment is dropped.

## More info { #more-info }

The godoc of the `staticfiles` package has the full list of options and the rules for paths.

## Recap { #recap }

- Create a handler with `staticfiles.New(staticfiles.Dir(dir))`, and mount it with `app.Mount(path, handler)`.
- A mounted handler is independent: it is not part of the OpenAPI document.
- The handler serves `GET` and `HEAD`, with ranges and conditional requests, and answers `404` and `405` as JSON through your exception handlers.
- Everything in the directory is public. Use `staticfiles.FS` for embedded files.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Options, not arguments.** FastAPI uses `StaticFiles(directory="static", html=True)`. FastAPI Go uses `staticfiles.New(staticfiles.Dir("static"), staticfiles.HTML(true))`. `check_dir` and `follow_symlink` are `CheckDir` and `FollowSymlinks`.
* **Constructor panics.** `staticfiles.New` panics when the directory does not exist, as Starlette raises a `RuntimeError`. Use `staticfiles.Open` to get an error.
* **No `packages=`.** The Python packages argument has no counterpart. Use `staticfiles.Union(...)` with `staticfiles.FS(...)` and `embed.FS`.
* **Strict paths.** Starlette normalizes `/static//sample.txt` and serves the file. FastAPI Go answers `404`, because an empty segment would make a second URL for the same file, which can get around caches and access rules.
* **Symbolic links.** By default, a link that leads out of the directory is `404`, as in Starlette. FastAPI Go is stricter in one case: a link with an absolute target is `404` even when the target is inside the directory. Use relative targets.
* **Files without a time.** For a file system without modification times, such as `embed.FS`, `Last-Modified` and `ETag` use the creation time of the handler. Use `ModTime` for a value that is the same in every replica.
* **Unexpected file system errors.** The handler does not write a `500` for an error that it did not expect. It panics, and the outermost layer of the app answers `500`. Used without an app, as a plain `http.Handler`, the server closes the connection.

See also: [Compatibility differences](../compatibility/differences.md) and [Sub Applications](../advanced/sub-applications.md).
