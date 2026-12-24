# Writing Documentation

This page explains how to write and check a page of the documentation. It covers the style, the page structure, how Go code and output are included from the repository, and the commands that check a change.

## Before you start { #before-you-start }

Read the [design of the documentation site](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/public-docs.md) (Japanese). Appendix A of that document has one row per page. A page has a row there before anyone writes it.

## Add a page { #add-a-page }

1. Open an issue first, and ask a maintainer. A pull request does not edit the design documents, so the maintainer adds the row of the page to appendix A of the design document, with the path, the FastAPI page, the examples, and the facts. Start to write after the row exists.
2. Add the page to the `nav` in `site/mkdocs.yml`.
3. Create the file under `site/docs/en/`. Start it with a stub front matter, which marks the page as unfinished:

```text
---
stub: true
---
```

4. Write the page, as described in the rest of this guide.
5. Remove the `stub` front matter, and check the page:

```sh
make docs-check
go run ./tools/docscheck -strict contributing/writing-docs.md
```

The check runs on the whole repository. When you give it a page path, it prints only the findings for that page.

## Page structure { #page-structure }

- Start with one `#` heading. Put one or two sentences after it that say what the page is for.
- The `#` heading of a page in the compatibility matrix is in Title Case. The `##` to `####` headings are in sentence case.
- Use `##`, `###`, and `####` headings only. Do not skip a level, and do not use `#####`.
- Give every heading from `##` to `####` an explicit id, such as `## Run it { #run-it }`. Use lowercase letters, digits, and hyphens. The id must be unique in the page. The Japanese page uses the same id.

## Style { #style }

- Write to the reader as "you", in the present tense and the active voice. Give steps as short imperative sentences.
- Say why before what, in one sentence.
- Keep one idea in each sentence and three or four sentences in each paragraph.
- Use American spelling and the serial comma.
- Do not use emoji.
- Do not copy text or code from the FastAPI documentation.
- Avoid these words and phrases: `simply`, `just` (in the sense of "only"), `obviously`, `of course`, `easy`, `easily`, `please note`, `in order to` (write `to`), `utilize` (write `use`), `e.g.` (write `for example`), `i.e.` (write `that is`), and `etc.`.

## Code and output { #code-and-output }

- Include Go code from `examples/`. Do not write a Go block by hand. Include a region with a directive on its own line:

```text
{* examples/quickstart/main.go region[routes] *}
```

- The options are `region[a,b]` (the named regions, joined in order), `hl[2,5:7]` (lines to highlight, counted within the snippet), `title["main.go"]`, `lang[go]`, and `full[true]` (the whole file, in a folded block).
- To see a snippet with line numbers, run:

```sh
go run ./tools/docsmacro show examples/quickstart/main.go region[routes]
```

- Mark a region in an example with a line `//docs:start name`, and end it with a line `//docs:end name`. Use lowercase letters, digits, and hyphens for the name. If you want a doc comment inside the region, put a blank line between the start marker and the doc comment.
- Adding or moving a marker does not change the code. Any other change to an example is a code change and needs the same review as other code.
- Show HTTP responses and OpenAPI fragments from the golden files in `compat/testdata/golden/`. Do not write output by hand. Keep an included block under 60 lines; `make docs-check` warns about longer blocks.
- Python blocks are allowed only in a FastAPI comparison, such as the Differences section.
- Screenshots must come from this project's own examples, not from FastAPI. Generate them with `make docs-screenshots PAGE=<page>`, which needs uv and a Playwright browser. Keep each image at 960 px wide and under 300 KB.

## Golden output { #golden-output }

Show an HTTP response or a piece of OpenAPI from the golden files in `compat/testdata/golden/`. Those files were recorded from FastAPI, so the page shows what FastAPI returns and what the tests check that FastAPI Go returns. Use a directive on its own line:

```text
{* compat/testdata/golden/body/001/responses.json case[only-required] *}
{* compat/testdata/golden/body/001/responses.json case[only-name] show[response] *}
{* compat/testdata/golden/body/001/responses.json case[only-name] headers[content-type,allow] *}
{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Item] *}
```

- `case[name]` picks a response from `responses.json`, and the request with the same name from the `scenario.json` in `compat/cases/` for the same page and variant. Several names are joined with commas.
- `show[request]` or `show[response]` shows only one of the two. The default is both.
- `headers[a,b]` chooses the response headers to show. The default is `content-type` only. `headers[*]` shows all of them.
- `path[$.a.b]` picks a part of `openapi.json`. The path syntax is `$`, `.key`, and `[n]`.
- A JSON body keeps the key order and the number spelling of the golden file.
- You cannot include a request that is marked `skip` in the scenario, because its golden is not what FastAPI Go returns. You also cannot include a part of OpenAPI that overlaps a `known_openapi_diffs` entry of the same variant. The check reports both as errors.

Keep the shown output under 60 lines. Select less with `case` or `path`. See [Compatibility Tests](testing/compat.md) for how golden files are made.

<!-- The id below is deliberate: docscheck treats a section with the id differences-from-fastapi as a page's Differences section, and this page only describes the form. -->

## Differences from FastAPI { #comparison-sections }

A page that describes a FastAPI feature ends with a section titled `Differences from FastAPI`. Use this form:

```text
## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Declaring the body.** FastAPI reads a parameter typed as a Pydantic model. FastAPI Go reads the struct field tagged `body:""`.
```

The line `{* @fastapi *}` is on the tutorial, advanced, and how-to pages. It is generated from the status in the compatibility matrix, so do not write the status by hand. Each bullet has a short bold title and one or two sentences. End the section with a link to [Compatibility differences](../compatibility/differences.md).

## Glossary { #glossary }

Use the words in the [glossary](../about/glossary.md). Its table has a Term, Meaning, FastAPI / Python, Avoid, and Japanese column. The check reports the words in the Avoid column. Words in the FastAPI / Python column are allowed only in a FastAPI comparison: the Differences section, a `fastapi` admonition, the migration pages, and the Python to Go page.

## Admonitions { #admonitions }

Use the `///` syntax:

```text
/// tip | Title
Text of the note.
///
```

The types are `note`, `tip`, `info`, `warning`, `danger`, `details`, and `fastapi`. The `fastapi` type is a short FastAPI comparison. Do not use `!!!`.

## API reference index { #api-reference-index }

The pages under `reference/` for the packages have an index of the API that a tool writes from the godoc. Between the lines `<!-- docsref:start -->` and `<!-- docsref:end -->`, the command rewrites the whole table of types, functions, constants, and variables. The text outside the lines is yours.

```sh
make docs-ref
```

- Do not edit the text between the lines. Change the doc comment in the Go code, and run the command again.
- Run it whenever you change a doc comment or the public API. `make docs-check` fails when the index is out of date, and when a public name is not on a reference page (check C14).
- The reference page for the root package is made from the names in `tools/facadegen/api.txt`. See [Adding Public API](adding/public-api.md).

## Commands { #commands }

| Command | What it does |
|---|---|
| `make docs-check` | Checks the sources: includes, links, nav, the design appendix, the compatibility matrix, headings, code blocks, the glossary, and front matter. It needs only Go. `make verify` runs it too. |
| `make docs` | Builds the site with MkDocs in strict mode, once for each language. It needs uv. |
| `make docs-serve` | Serves the site on `127.0.0.1:8008`. Use `DOCS_LANG=ja` for the Japanese site. |
| `go run ./tools/docsmacro stage` | Writes the staged sources and one `mkdocs.yml` per language to `site/build/stage`. Add `-watch` to stage again on each change. |
| `go run ./tools/docsmacro show <file> region[...]` | Prints a snippet with line numbers. |
| `make docs-ref` | Rewrites the API index in `site/docs/en/reference/<package>.md` from the godoc. Run it after you change a doc comment or the public API. |
| `go run ./tools/docsmacro readme` | Rewrites the code blocks of `README.md` that sit between `docsmacro:begin` and `docsmacro:end` markers from the examples they name. Add `-check` to fail instead of writing. Check C18 runs the same comparison. |

## Links { #links }

- Link to other pages with a relative path to the `.md` file, such as `../tutorial/first-steps.md`. Add `#id` for a heading.
- Do not link with a site path such as `/tutorial/body/`, or with `.html`.
- Name the target in the link text. Do not write "here", "this", or "click here".
- Link to a file in the repository with its GitHub URL on `main`. When the file is in Japanese, add "(Japanese)" after the link.

## Internal references { #internal-references }

Readers of the site and of the files at the repository root (`README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, `CHANGELOG.md`, and `NOTICE`) cannot look up the names that the maintainers use in their own planning documents. Do not write them in a public page:

- The IDs of decisions, tasks, questions, and risks, and the short symbols that the design documents use for their rules (a letter or two, a hyphen, and a number).
- Names from the internal workflow, such as the names of the verification tiers and the risk classes, or the name of the report that an agent writes.
- A section number of an internal document as the only reference, such as "see section 12 of the project guide".

Say what the decision is, in plain English. If a reader needs the reason, link to the whole decision log, with "(Japanese)" after the link. Do not link to one decision. A link to an internal document is fine when the link text names the document.

`make docs-check` reports an ID as an error and a workflow name as a warning (check C19). The check skips fenced code blocks, inline code, HTML comments, front matter, and the generated API index of the reference pages. In `CHANGELOG.md` it reads only the part between the `releases` region markers. A note that is only for authors goes in an HTML comment.

Use the same care with commands. A `make` target that you name, in an `sh` block or in inline code, must exist in the `Makefile` (check C20).

## Japanese translations { #japanese-translations }

The English page comes first. A Japanese translation is added later, under `site/docs/ja/`, with the same structure and ids. See [Translations](translations.md).

## Check IDs { #check-ids }

`make docs-check` prints each finding with an ID in brackets, such as `[C03]`. Use this list to find the rule. An error fails the check. A warning fails it only with `-strict`.

| ID | What it checks |
|---|---|
| C01 | Include directives: the syntax, a path under an allowed root, an existing file, defined regions, and `hl` lines that fit the snippet. |
| C02 | Golden output: the case exists in both files, it is not skipped, the path exists and does not overlap a known OpenAPI difference, and the output is at most 60 lines (a longer output is a warning). |
| C03 | Links: relative links to `.md` files that resolve, anchors that exist, no site paths or `.html`, GitHub links to files that exist in the repository, and link text that says where the link goes. |
| C04 | Navigation: `mkdocs.yml` uses the supported form, every entry has a file, and every page is in the navigation. |
| C05 | Pages: the design appendix has one row for each page, with unique IDs, and its paths match the navigation. |
| C06 | Compatibility: every row of the compatibility matrix has a page, and the pages that need it have the "Differences from FastAPI" section. |
| C07 | Examples: every example is included by a page, every example that a page row lists is included, and defined regions are used (an unused region is a warning). |
| C08 | Headings: one `#` heading at the top, no skipped levels, and an explicit unique id on `##` to `####`. |
| C09 | Code blocks: a language on every fence, an allowed language, no hand-written Go, and Python only in a FastAPI comparison. |
| C10 | Glossary: no word from the Avoid column outside code and FastAPI comparisons. |
| C11 | Style: the avoided phrases, emoji, and the old admonition syntax. |
| C12 | Images: alt text, a relative path, an existing file, an allowed format, and a size under the limit. |
| C13 | Front matter: one block at the top, no duplicate keys, and only allowed keys. |
| C14 | Reference: every name of the facade list and every public name of the public packages is on a reference page. |
| C15 | Translations: a Japanese page has an English source, the same structure, and a current `source_hash`. |
| C16 | Stubs: a page that is still a stub. This is an error only for a release check. |
| C17 | Configuration: `site_url` and `repo_url` match the module path, only the allowed plugins, and no path settings. |
| C18 | README: the code blocks between the `docsmacro` markers match the examples they name. |
| C19 | Internal references: no internal IDs or workflow names in a public page. See [Internal references](#internal-references). |
| C20 | Make targets: every `make` target in a page exists in the `Makefile`. |
