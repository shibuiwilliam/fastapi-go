# Frontend

You can serve a static frontend with `app.Frontend()`, or with `router.Frontend()` on a router. This is for the tools that generate static files, such as React with Vite, Astro, Vue, Svelte, Angular, and Solid.

These tools have a build step, with a command like this:

```sh
npm run build
```

The step writes a directory, usually `dist/`, with the files of your frontend. `Frontend` serves that directory and follows the conventions that these frameworks need.

The app tries its routes first. The files of the frontend are checked only when no route matched the request, so your API is not affected.

## Serve a frontend { #serve-a-frontend }

After the build, you have a directory, for example `dist`, next to your program:

```text
.
├── go.mod
├── main.go
└── dist
    ├── index.html
    └── assets
        └── app.js
```

Pass the directory to `Frontend`. `fastapi.FrontendDir` says that the files are in a directory of the operating system:

{* examples/frontend/main.go region[tutorial001] hl[3] *}

The path `/` is the place where the frontend starts. The example runs with `go run ./examples/frontend`, and it serves the directory `dist` of the current directory. Make that directory first. If it does not exist, the app does not start. See [Check the directory](#check-the-directory).

A request for a file of the build returns the file. For `/`, the answer is `index.html`:

{* compat/testdata/golden/frontend/001/responses.json case[root] headers[content-type,etag] *}

The answer for a file such as `/assets/app.js` is the same as the one of [static files](static-files.md). It has the `Content-Type`, the `ETag`, and the `Last-Modified` of the file. The server also handles `Range` requests and conditional requests:

{* compat/testdata/golden/frontend/001/responses.json case[js] headers[content-type,etag] *}

{* compat/testdata/golden/frontend/001/responses.json case[range] headers[content-range] *}

{* compat/testdata/golden/frontend/001/responses.json case[if-none-match] *}

A path of a directory without a trailing slash gets a redirect to the path with the slash, and the path with the slash serves the `index.html` of the directory:

{* compat/testdata/golden/frontend/001/responses.json case[guide-redirect] headers[location] *}

Only `GET` and `HEAD` requests read the build. Another method on a file of the build is a `405`, and on a path that is not a file, a `404`. Both answers come from the error handlers of the app, so they are JSON by default.

/// tip | Your routes win
If a route of your app has the same path as a file, the route answers. The files of the frontend are served only when nothing else matched. See [Routes come first](#routes-come-first).
///

## Client-side routing { #client-side-routing }

Many frontends use client-side routing, and the **single-page apps** (SPAs) among them. A path such as `/dashboard/settings` is not a file. The frontend framework handles it in the browser.

When a browser opens such a URL directly, the server must answer with `index.html`, so that the framework can take over. Use the fallback `fastapi.FallbackIndexHTML`:

{* examples/frontend/main.go region[tutorial002] hl[3] *}

The fallback applies to `GET` and `HEAD` requests that ask for HTML, as a browser does when it navigates. These are the requests with an `Accept` header that includes `text/html` or `application/xhtml+xml`, with a quality other than `0`. A browser sends this header when the user types a URL:

{* compat/testdata/golden/frontend/002/responses.json case[missing-nav] headers[content-type] *}

Requests that do not ask for HTML are not navigations. A missing script, style sheet, or image, and a request with `Accept: */*`, still get a `404`:

{* compat/testdata/golden/frontend/002/responses.json case[missing-asset-js-accept] *}

A request with another method, such as `POST`, to a path that only the fallback would match, also gets a `404`.

/// tip
The default fallback is `fastapi.FallbackAuto`. In most cases, you do not need to set the fallback. See [Fallback auto](#fallback-auto).
///

This is what you want for many frontends that route in the browser, for example React with TanStack Router, Vue, Angular, SvelteKit, and Solid.

## Custom 404 page { #custom-404-page }

You can also serve a static `404.html` for the paths that do not exist:

{* examples/frontend/main.go region[tutorial003] hl[3] *}

The answer keeps the status `404`:

{* compat/testdata/golden/frontend/003/responses.json case[missing-nav] headers[content-type] *}

Now the app never serves `index.html` for a missing path. It serves the `404.html` file.

This is for the tools that write one static HTML file for each page, such as Astro.

## Fallback auto { #fallback-auto }

By default, `Frontend` uses `fastapi.FallbackAuto`:

* If the directory has a `404.html`, a missing path gets that file with the status `404`.
* Otherwise, if the directory has an `index.html`, a missing path of a navigation request gets `index.html`, which is what many client-side routers expect.
* Otherwise, the answer is the normal `404`.

In most cases, you can write `app.Frontend("/", fastapi.FrontendDir("dist"))` without a fallback. With a `404.html` in the build, the missing path gets that page:

{* compat/testdata/golden/frontend/001-with-404/responses.json case[missing-nav] headers[content-type] *}

## Disable the fallback { #disable-the-fallback }

If you do not want a fallback file, pass `fastapi.FallbackNone`:

{* examples/frontend/main.go region[tutorial005] hl[3] *}

A missing path then returns the normal `404` of the app, even for a navigation request:

{* compat/testdata/golden/frontend/005/responses.json case[missing-nav] *}

## Check the directory { #check-the-directory }

By default, `Frontend` checks the directory when the app is built. The directory must exist, and a fallback file that you named, such as `index.html` for `FallbackIndexHTML`, must be in it. If not, `Build` reports an error, and the app does not start. This catches a missing frontend before you deploy.

When the environment variable `FASTAPI_ENV` is `development`, the check is off, and the app only logs a warning when the directory is missing. This lets you start the backend before you build the frontend. The command `fastapi-go dev` sets this variable for you, unless it is already set. See [Dev and Run](../cli/dev-and-run.md).

Use `fastapi.WithFrontendCheckDir(true)` to always check, or `fastapi.WithFrontendCheckDir(false)` to never check. This is for a build that another step writes after the app was created:

{* examples/frontend/main.go region[tutorial006] hl[3] *}

The server reads the directory at each request, so a build that you make later is served from then on. If the directory is still missing when a request needs it, the request fails with a server error.

## Use it with a router { #use-it-with-a-router }

You can register a frontend on a router, and include the router with a prefix:

{* examples/frontend/main.go region[tutorial004] hl[3,5,6] *}

The frontend is now at `/app`. The path `/app/` serves the `index.html`, and the path `/app` redirects to `/app/`:

{* compat/testdata/golden/frontend/004/responses.json case[root] headers[content-type] *}

The prefix limits the frontend to its paths. A request outside of it is not served by the frontend:

{* compat/testdata/golden/frontend/004/responses.json case[outside-root] *}

## Routes come first { #routes-come-first }

The app answers in this order. First it tries the routes, in the order in which you registered them, and the mounted apps. Then, if the path matches a route with another method, it answers `405`. Then it tries the redirect for the trailing slash. Only a request that none of these matched goes to a frontend. When several frontends match, the one with the longest path wins.

So a route, a mount, and the documentation pages always win over the files, even if you registered the frontend first. This example has a route at `/assets/dynamic` and a frontend at `/`:

{* examples/frontend/main_test.go region[shadow-route,shadow-frontend] *}

The route answers, although the frontend would also serve the path `/assets/dynamic` if the directory had such a file:

{* compat/testdata/golden/frontend/007/responses.json case[route-shadows-file] *}

The order of registration does not matter. Here the frontend is registered first, and the route still answers the path `/assets/app.js`, although the directory has a file with that name. A path that no route matches, such as `/assets/style.css`, goes to the frontend:

{* examples/frontend/main_test.go region[frontend-first] hl[2,3] *}

The frontend does not appear in the OpenAPI document.

## Dependencies and middleware { #dependencies-and-middleware }

The responses of a frontend go through the app, so the middleware of the app applies to them.

The dependencies of the app, of the router, and of the include also run for a frontend. Use this to protect a frontend with cookie authentication or a similar check. They can set headers on the response, and add background tasks, as they do for a route. They run for `GET` and `HEAD` requests, the methods that read the build.

This example has two frontends. The dependency `guard` requires the query parameter `token`:

{* examples/frontend/main_test.go region[guard-provider] *}

The router `private` has the dependency `guard`, and the router `public` has none. The app has a dependency `stamp`, which sets the header `x-stamp`. The include of `private` adds `mark`, which sets the header `x-mark`:

{* examples/frontend/main_test.go region[guarded-frontend] hl[1,5] *}

A request without the token fails, as for any route:

{* compat/testdata/golden/frontend/008/responses.json case[no-token] *}

A wrong token gives the error of the dependency:

{* compat/testdata/golden/frontend/008/responses.json case[bad-token] *}

With the right token, the file is served, and the dependencies have set their headers:

{* compat/testdata/golden/frontend/008/responses.json case[ok-file] headers[content-type,x-stamp,x-mark] *}

The dependencies protect the missing paths too, so a navigation request without the token does not get `index.html`:

{* compat/testdata/golden/frontend/008/responses.json case[no-token-missing-nav] *}

The frontend under `/public` has no check, and answers without a token:

{* compat/testdata/golden/frontend/008/responses.json case[public-file] headers[content-type] *}

## Embed the build { #embed-the-build }

`fastapi.FrontendDir` reads the files from the disk. To put the build in your binary, use `fastapi.FrontendFS` with any `fs.FS`, such as an `embed.FS` that you narrow to the build directory with `fs.Sub`. The program then needs no files next to it. Files in an `embed.FS` have no modification time, so the frontend uses the time at which it was registered for `Last-Modified`.

/// warning | Symbolic links in `FrontendFS`
`FrontendDir` refuses a symbolic link that leads out of the directory. `FrontendFS` trusts the file system that you give it. With `os.DirFS(dir)`, a link inside `dir` that points to `/etc` exposes the files of `/etc`. Prefer `FrontendDir` or an `embed.FS`, and do not serve a directory with content that you do not trust.
///

Everything in the directory is served, dotfiles included. Keep files that are not for the public out of the build directory.

## Static build output only { #static-build-output-only }

`Frontend` serves the files that your frontend build has already generated. It does not run server-side rendering. It is for the frameworks that generate static files, and not for those that need to render on the server at each request.

## Recap { #recap }

* Build your frontend, and serve its directory with `app.Frontend("/", fastapi.FrontendDir("dist"))`.
* The routes of your app come first. The frontend answers only what no route matched.
* `FallbackIndexHTML` is for client-side routing, `Fallback404HTML` is for a custom `404` page, and `FallbackNone` turns the fallback off. The default, `FallbackAuto`, picks `404.html` or `index.html` for you.
* Use `WithFrontendCheckDir(false)` when the build is made after the app is created.
* The dependencies and the middleware of the app apply to the frontend.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Source and options.** FastAPI writes `app.frontend("/", directory="dist", fallback="index.html", check_dir=False)`. FastAPI Go writes `app.Frontend("/", fastapi.FrontendDir("dist"), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML), fastapi.WithFrontendCheckDir(false))`. The fallback is one of `FallbackAuto`, `FallbackIndexHTML`, `Fallback404HTML`, and `FallbackNone`, and `FallbackNone` plays the part of `fallback=None`.
* **Embedded builds.** `fastapi.FrontendFS` serves any `fs.FS`, for example an `embed.FS`. FastAPI serves a directory only. Unlike `FrontendDir`, `FrontendFS` follows the symbolic links of the file system that you give it.
* **Stricter file names.** A path with `..`, `//`, a NUL character, a backslash, or invalid UTF-8 is treated as a missing file, and goes to the fallback. FastAPI normalizes the path and serves the file.
* **Quality values.** An `Accept` quality such as `q=0.9` is read as ASCII digits. Python's `float()` also accepts digits of other scripts, and FastAPI Go does not.
* **Order of cleanup.** A dependency with the function scope runs its cleanup before the response is written. FastAPI keeps both exit stacks open around the whole response.
* **`check_dir="auto"`.** The default is the same: the check is off only when `FASTAPI_ENV` is `development`. `fastapi-go dev` sets that variable, like `fastapi dev` does.

See also: [Compatibility differences](../compatibility/differences.md), [Static Files](static-files.md), and [Bigger Applications - Multiple Files](bigger-applications.md).
