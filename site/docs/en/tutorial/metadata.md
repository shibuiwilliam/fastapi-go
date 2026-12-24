# Metadata and Docs URLs

You can set the metadata of your API, and change the URLs where the interactive docs and the OpenAPI document are served. This page shows the options of `fastapi.New` that do it, and the metadata of tags.

## Metadata for the API { #metadata-for-the-api }

These options set fields of the OpenAPI document. The interactive docs show them too:

| Option | Type | Description |
|---|---|---|
| `fastapi.Title(s)` | `string` | The title of the API. The default is `FastAPI`. |
| `fastapi.Summary(s)` | `string` | A short summary of the API. |
| `fastapi.Description(s)` | `string` | A longer description of the API. It can use Markdown. |
| `fastapi.Version(s)` | `string` | The version of your own API, not of OpenAPI, for example `2.5.0`. The default is `0.1.0`. |
| `fastapi.TermsOfService(url)` | `string` | A URL to the terms of service of the API. |
| `fastapi.Contact(c)` | `openapi.Contact` | The contact information of the API. It has the fields `Name`, `URL`, and `Email`. |
| `fastapi.License(l)` | `openapi.License` | The license of the API. It has the fields `Name` (required), `Identifier`, and `URL`. |

`Summary` and `Description` are also options of a route, where they set the summary and the description of one operation. See [Path Operation Configuration](path-operation-configuration.md).

You pass the options to `fastapi.New`. The description of this example is a Go string, with Markdown in it:

{* examples/metadata/main.go region[description] *}

The function `metadataApp` creates the app with all the options. It takes the license as a parameter, because the next sections use two different licenses:

{* examples/metadata/main.go region[metadata-app] hl[2:14] *}

The first license has a `URL`:

{* examples/metadata/main.go region[tutorial001] *}

/// tip
You can write Markdown in `Description`, and the docs render it.
///

With these options, the `info` of the OpenAPI document is:

{* compat/testdata/golden/metadata/001/openapi.json path[$.info] *}

The interactive docs at `/docs` and `/redoc` show the same values.

/// note
When a contact or license URL has the scheme `http` or `https` and no path, the document writes it with a trailing `/`. `http://example.com` becomes `http://example.com/`.
///

## License identifier { #license-identifier }

OpenAPI 3.1.0 also lets you describe the license with an `Identifier`, an [SPDX](https://spdx.org/licenses/) license expression, instead of a `URL`. The specification says that the two fields exclude each other, so set only one of them. FastAPI Go does not check this, as FastAPI does not: if you set both, there is no error, and both are written to the document.

{* examples/metadata/main.go region[tutorial001-1] hl[2] *}

{* compat/testdata/golden/metadata/001_1/openapi.json path[$.info.license] *}

## Metadata for tags { #metadata-for-tags }

You can add metadata for the tags that group your routes. Use the option `fastapi.OpenAPITags`. It takes one `openapi.Tag` for each tag. The fields of a tag are:

* `Name` (required): the same name that you use in the `fastapi.Tags` option of the routes and of the routers.
* `Description`: a short description of the tag. It can use Markdown, and the docs show it.
* `ExternalDocs`: a pointer to an `openapi.ExternalDocumentation`, with the fields `Description` and `URL`.

### Create metadata for tags { #create-metadata-for-tags }

This example has the tags `users` and `items`. It creates the metadata for them, and passes it to `fastapi.OpenAPITags`:

{* examples/metadata/main.go region[tutorial004] hl[2:15] *}

The descriptions can use Markdown. In the docs, `login` is shown in bold, and `fancy` in italics.

/// tip
You do not need to add metadata for every tag that you use.
///

### Use your tags { #use-your-tags }

Give the tags to your routes with the option `fastapi.Tags`:

{* examples/metadata/main.go region[tutorial004] hl[16,17] *}

/// note
Read more about tags in [Path Operation Configuration](path-operation-configuration.md#tags).
///

### Check the docs { #check-the-docs }

The OpenAPI document now has the `tags` list, and each route has the name of its tag:

{* compat/testdata/golden/metadata/004/openapi.json path[$.tags] *}

The docs show this metadata under each tag.

### Order of tags { #order-of-tags }

The order of the `openapi.Tag` values also decides the order of the tags in the docs. `users` comes before `items` here, although `items` is first in alphabetical order, because you listed its metadata first. Calling `OpenAPITags` again appends more tags to the list.

## OpenAPI URL { #openapi-url }

By default, the OpenAPI document is served at `/openapi.json`. Change it with the option `fastapi.OpenAPIURL`. For example, to serve it at `/api/v1/openapi.json`:

{* examples/metadata/main.go region[tutorial002] hl[2] *}

The old path is gone, and the new one answers:

{* compat/testdata/golden/metadata/002/responses.json case[openapi-default-url] *}

{* compat/testdata/golden/metadata/002/responses.json case[openapi-custom-url] *}

To turn the document off completely, pass an empty string: `fastapi.OpenAPIURL("")`. That also turns off the docs pages that use it.

## Docs URLs { #docs-urls }

FastAPI Go serves two interactive documentation interfaces:

* **Swagger UI**, at `/docs`. Set its URL with `fastapi.DocsURL`, and turn it off with `fastapi.DocsURL("")`.
* **ReDoc**, at `/redoc`. Set its URL with `fastapi.RedocURL`, and turn it off with `fastapi.RedocURL("")`.

For example, to serve Swagger UI at `/documentation` and to turn ReDoc off:

{* examples/metadata/main.go region[tutorial003] hl[2] *}

The default path now answers `404`:

{* compat/testdata/golden/metadata/003/responses.json case[docs-default] *}

And `/redoc` is off as well:

{* compat/testdata/golden/metadata/003/responses.json case[redoc] *}

## Recap { #recap }

- Set the title, summary, description, version, terms of service, contact, and license with options of `fastapi.New`.
- Describe the license with a `URL` or with an `Identifier`, not both.
- Add metadata for tags with `fastapi.OpenAPITags`. Their order is the order in the docs.
- Move the OpenAPI document and the docs with `OpenAPIURL`, `DocsURL`, and `RedocURL`. An empty string turns the URL off.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Options, not keyword arguments.** FastAPI uses `FastAPI(title="...", license_info={...})`. FastAPI Go uses `fastapi.New(fastapi.Title("..."), fastapi.License(openapi.License{...}))`. The contact, the license, and the tags are the structs `openapi.Contact`, `openapi.License`, and `openapi.Tag`, not dictionaries.
* **An empty string turns a URL off.** FastAPI uses `None` for `openapi_url`, `docs_url`, and `redoc_url`. FastAPI Go uses `""`.
* **Same documents.** The OpenAPI documents of the examples on this page are the same as the ones that FastAPI produces, and so is the HTML of the docs pages. The only difference is in a title that contains `&`, `<`, `>`, `"`, or `'`. FastAPI writes the title into the HTML as it is, and FastAPI Go escapes all five characters. Inside a JavaScript string it writes `'` and `&` as `\u0027` and `\u0026`. The page renders the same.

See also: [Compatibility differences](../compatibility/differences.md), [Path Operation Configuration](path-operation-configuration.md), and [Extending OpenAPI](../how-to/extending-openapi.md).
