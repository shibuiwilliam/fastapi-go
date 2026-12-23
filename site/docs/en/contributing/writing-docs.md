# Writing Documentation

This page explains how to write and check a page of the documentation. It covers the style, the page structure, how Go code and output are included from the repository, and the commands that check a change.

## Before you start { #before-you-start }

Read the [design of the documentation site](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/public-docs.md) (Japanese). Appendix A of that document has one row per page. A page must have a row before you write it.

## Add a page { #add-a-page }

1. Add a row to appendix A of the design document. Fill in the ID, the path, the FastAPI page, the examples, and the facts.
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

## Commands { #commands }

| Command | What it does |
|---|---|
| `make docs-check` | Checks the sources: includes, links, nav, the design appendix, the compatibility matrix, headings, code blocks, the glossary, and front matter. It needs only Go. `make verify` runs it too. |
| `make docs` | Builds the site with MkDocs in strict mode, once for each language. It needs uv. |
| `make docs-serve` | Serves the site on `127.0.0.1:8008`. Use `DOCS_LANG=ja` for the Japanese site. |
| `go run ./tools/docsmacro stage` | Writes the staged sources and one `mkdocs.yml` per language to `site/build/stage`. Add `-watch` to stage again on each change. |
| `go run ./tools/docsmacro show <file> region[...]` | Prints a snippet with line numbers. |

## Links { #links }

- Link to other pages with a relative path to the `.md` file, such as `../tutorial/first-steps.md`. Add `#id` for a heading.
- Do not link with a site path such as `/tutorial/body/`, or with `.html`.
- Name the target in the link text. Do not write "here", "this", or "click here".
- Link to a file in the repository with its GitHub URL on `main`. When the file is in Japanese, add "(Japanese)" after the link.

## Japanese translations { #japanese-translations }

The English page comes first. A Japanese translation is added later, under `site/docs/ja/`, with the same structure and ids. See [Translations](translations.md).
