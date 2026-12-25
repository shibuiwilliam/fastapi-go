# Design of the public documentation (P14-01)

- Status: design (P14-01, 2026-12-23). Draft additions to the decision log are in §9 (D-076 to D-082). Items that need user confirmation are in §10.1.
- Scope: the structure, multiple languages, build and publishing, inclusion of code and output, automated checks (`tools/docscheck`), writing conventions, and page design (appendix A) of the public documentation site (`site/`).
- Premises (decided; not changed in this document): D-071 (the structure follows FastAPI; code is included from `examples/`; output comes from golden files; facts are limited to `api.md`, `compat.md`, godoc, and `examples/`; internal documents are not duplicated but summarized and linked; all 99 rows of the compatibility matrix have a corresponding page; `tools/docscheck` uses only the standard library), D-072 (English is primary at `site/docs/en/`, Japanese is added at `site/docs/ja/`; mkdocs-material; GitHub Pages), D-075 (no custom domain; no SECURITY contact), `CLAUDE.md` §12 (the public site is primarily English; the internal `docs/` is Japanese).
- When to read: all tasks of P14 (the implementation of P14-02, the conventions of P14-03, writing and review of each page, the contributor design of P14-19, and the Japanese version of P14-29). When adding, moving, or removing pages, correct appendix A first (P-6 in §1.2).
- Primary sources used as the basis (checked on 2026-12-23):
  - FastAPI: `.ref/fastapi/docs/en/mkdocs.yml` (nav and extensions), `.ref/fastapi/docs/en/docs/**` (page structure and style; `{* ../../docs_src/... hl[...] *}`; heading `{ #id }`), `.ref/fastapi/scripts/docs.py` (per-language builds; insertion of `missing-translation.md` into untranslated pages; `non_translated_sections`), `scripts/doc_parsing_utils.py` (structure checks for translations), `scripts/translate.py` (`list_outdated`), `scripts/playwright/` (screenshot generation), `.github/workflows/build-docs.yml`.
  - mkdocs-material: the official documentation (`theme.language`, `extra.alternate`, and Stay on page under "Changing the language"; `lang` under "Built-in search plugin"), the changelog (maintenance mode in 9.7.0; Python 3.11 or later required in 9.8.0; **EOL on 2027-05-05**), PyPI (9.8.2 = 2026-11-19, 9.8.3 = 2026-12-17), `material/templates/base.html` (outputs `<link rel="alternate" hreflang>` from `extra.alternate`).
  - MkDocs: 1.6.1 (2024-08-30; 2.0 exists only as a dev version), `INHERIT` (settings inheritance; dicts are deep-merged, lists are replaced, paths are not rewritten), `validation` (1.5 to 1.6).
  - mkdocs-static-i18n: 1.3.1 (2026-02-20), `docs_structure` (`suffix` / `folder`), `fallback_to_default`, `languages[].nav_translations`.
  - Zensical: reads `mkdocs.yml` as is, but "does not run arbitrary MkDocs plugins" (compatibility/mkdocs/plugins).
  - uv: `[tool.uv] exclude-newer` (an RFC 3339 time, or a period).
  - GitHub Pages: `actions/configure-pages`, `upload-pages-artifact`, `deploy-pages`; permissions `pages: write` and `id-token: write`; environment `github-pages`.

---

## 1. Readers, page policy, and the site-wide nav

### 1.1 Readers and chapters

| Readers | Chapters (under `site/docs/en/`) | Model (FastAPI) |
|---|---|---|
| Users (Go engineers who build Web APIs with FastAPI Go; both people who know FastAPI and people who do not) | `index`, `features`, `install`, `quickstart`, `learn/`, `tutorial/`, `advanced/`, `graphql/`, `grpc/`, `cli/`, `editor-support`, `deployment/`, `how-to/`, `reference/`, `migration/`, `compatibility/`, `about/`, `release-notes` | `index.md`, `features.md`, `learn/`, `python-types.md`, `async.md`, `tutorial/`, `advanced/`, `fastapi-cli.md`, `editor-support.md`, `deployment/`, `how-to/`, `reference/`, `about/`, `release-notes.md` |
| Contributors | `contributing/` (P14-19 details this in §7 and appendix A.10 of this document) | `contributing.md`, `help-fastapi.md`, `translations.md`, `management.md`, `ai-development.md` |

The chapter order keeps the order of the FastAPI nav. Go-specific chapters (GraphQL, gRPC, CLI) go where FastAPI places `fastapi-cli.md` (after the advanced guide and before deployment). The migration and compatibility chapters for readers who know FastAPI (`migration/`, `compatibility/`) are placed as independent tabs after the reference.

### 1.2 Page policy

- **P-1 (matching paths)**: the 99 pages of the compatibility matrix (`docs/compat.md` §3) go at the **same relative paths as FastAPI** (for example, `tutorial/body.md` → `site/docs/en/tutorial/body.md`. The public URL is `…/tutorial/body/`). Replacing the domain of a FastAPI URL reaches the corresponding page. Pages on Python-specific topics (`advanced/advanced-python-types.md`, `advanced/dataclasses.md`, `advanced/wsgi.md`, `how-to/migrate-from-pydantic-v1-to-pydantic-v2.md`) also go at the same paths, and state the Go alternative or the reason for "not supported" (the titles may be changed to suit Go). This makes it possible to check mechanically, by path existence alone, that each matrix row has a corresponding page (C06 in §5).
  - Reason: readers coming from FastAPI can find the corresponding page by URL. No redirect plugin is needed (it could be incompatible with Zensical; §3.8).
  - Trade-off: Python words remain in URLs, such as `advanced-python-types`. Accept this, and make clear in the title and body that the content is about Go.
- **P-2 (titles)**: the H1 of matrix pages uses the same English as the FastAPI H1 (for example, `Request Body`). Only Python-specific topics are adapted to Go (for example, `Plain Structs Instead of Dataclasses`).
- **P-3 (one purpose per page)**: do not go beyond the scope of one FastAPI page. When Go-specific notes become long, add a page to the Go-specific chapter and link to it.
- **P-4 (Go-specific chapters)**: features that FastAPI does not have (GraphQL, gRPC, CLI and vet, Go-specific deployment topics, migration, and compatibility) go in independent chapters. Do not add Go-specific pages to the FastAPI chapters (tutorial, advanced, how-to), so that the one-to-one match with the matrix holds.
- **P-5 (differences from FastAPI)**: matrix pages, and pages outside the matrix whose `Differences` column in appendix A has key points (such as `learn/go-types.md`, which replaces a FastAPI page), get a "Differences from FastAPI" section (§6.7, C06).
- **P-6 (design first)**: add, move, or delete a page only after adding (or correcting) a row in appendix A of this document. `docscheck` checks that the nav and appendix A match (C05). The writing owner (docs) does not add pages on their own.

### 1.3 nav

Use `navigation.tabs` and `navigation.indexes` in mkdocs-material, and make the top level tabs. FastAPI uses an empty string `""` for section names, but display in mkdocs-material cannot be guaranteed, so **sections get an English title, and pages are written only as paths without titles** (page titles are taken from H1; the Japanese version shows the translated H1). The Japanese section titles are given in `site/i18n/ja/nav.tsv` (§2.2).

Write the nav in `site/mkdocs.yml`, limited to the following subset that `docscheck` can read (C04 in §5): `- path.md`, and `- Section Title:` with nested lists indented by two spaces. Do not use `- Title: path.md` (explicit title) or external URLs.

```yaml
nav:
  - FastAPI Go: index.md          # the only exception: the title of the top page (same form as FastAPI)
  - features.md
  - Learn:
    - learn/index.md
    - install.md
    - quickstart.md
    - Go for FastAPI developers:
      - learn/go-types.md
      - learn/concurrency.md
      - learn/python-to-go.md
    - Tutorial - User Guide:
      - tutorial/index.md
      - tutorial/first-steps.md
      # … 51 pages in the same order as the FastAPI nav (order in appendix A.2)
      - Dependencies:
        - tutorial/dependencies/index.md
        # …
      - Security:
        - tutorial/security/index.md
        # …
    - Advanced User Guide:
      - advanced/index.md
      # … 36 pages in the same order as the FastAPI nav (order in appendix A.3)
    - GraphQL:
      - graphql/index.md
      # … (appendix A.4)
    - gRPC:
      - grpc/index.md
      # …
    - CLI and Tools:
      - cli/index.md
      # …
      - editor-support.md
    - Deployment:
      - deployment/index.md
      # … (appendix A.5)
    - How To - Recipes:
      - how-to/index.md
      # … 12 pages in the same order as the FastAPI nav (order in appendix A.6)
  - Reference:
    - reference/index.md
    # … (appendix A.7)
  - Coming from FastAPI:
    - migration/index.md
    # …
    - Compatibility:
      - compatibility/index.md
      - compatibility/matrix.md
      - compatibility/differences.md
  - Contributing:
    - contributing/index.md
    # … (appendix A.10)
  - About:
    - about/index.md
    # … (appendix A.9)
  - release-notes.md
```

The full nav (all entries) is written by P14-02, in the order of the tables in appendix A (the table in each section of appendix A is arranged in nav order). Only `- FastAPI Go: index.md` may have an explicit title (the exception to C04).

### 1.4 Handling of FastAPI pages outside the compatibility matrix

The 99 matrix pages go at the same paths as in P-1. Other FastAPI pages are handled as follows ("not supported" means no page is created. This table is the authority for the reason, and `about/faq.md` mentions it if needed).

| FastAPI page | Handling | FastAPI Go page | Reason |
|---|---|---|---|
| `index.md`, `features.md`, `learn/index.md` | Covered | Same path | |
| `python-types.md` | Replaced | `learn/go-types.md` | Replace the introduction to Python type hints with an introduction to Go types, struct tags, pointers, `Opt[T]`, and generics |
| `async.md` | Replaced | `learn/concurrency.md` | Explain goroutines, `context.Context`, and sequential execution by default with parallelism as opt-in (`architecture.md` §7), in place of `async`/`await` |
| `virtual-environments.md` | Replaced | `install.md` | Go modules and the toolchain (`go 1.25` in `go.mod`), in place of venv |
| `environment-variables.md` | Not supported | (covered in `advanced/settings.md` and `deployment/concepts.md`) | The content is mainly Python-specific (`os.getenv`, PATH and venv), so Go users do not need a separate page |
| `fastapi-cli.md` | Replaced | `cli/index.md`, `cli/dev-and-run.md` | `fastapi dev/run` → `fastapi-go dev/run` (P12-02) |
| `editor-support.md` | Replaced | `editor-support.md` | gopls and `fastapi-go vet`, in place of the VS Code extension |
| `ai-development.md` | Different purpose | `contributing/ai-development.md` | FastAPI covers "having an AI agent write FastAPI apps". This project describes "developing this project with AI assistance" and what it expects from external contributors (P14-24) |
| `deployment/*` (8 pages) | Covered | Same-named pages in `deployment/` | |
| `deployment/fastapicloud.md` | Not supported | — | It is guidance for a specific commercial service, which does not apply to this project |
| `reference/*` | Replaced | `reference/*` (different granularity) | The authority for the API reference is pkg.go.dev (godoc). The site provides overviews, tables, and navigation (P14-17) |
| `resources/index.md`, `fastapi-people.md`, `external-links.md`, `newsletter.md` | Not supported | — | Guidance that depends on the size of the community; there is no content as of v0.1.0 |
| `help-fastapi.md` | Replaced | `about/help.md` | |
| `contributing.md`, `translations.md`, `management.md` | Replaced | `contributing/index.md`, `contributing/translations.md` (the content of `management.md` is a section of `contributing/index.md`) | |
| `project-generation.md` | Replaced | `cli/new.md` | Replace the template guidance with scaffold generation by `fastapi-go new` |
| `about/index.md`, `alternatives.md`, `history-design-future.md`, `benchmarks.md` | Covered | Under `about/` (such as `about/alternatives.md`) | Outside the matrix, so the paths are free. Group them in the About chapter |
| `release-notes.md` | Covered | `release-notes.md` | The authority is `CHANGELOG.md` (P14-25). Copied by the inclusion in §4.5 |
| `_llm-test.md`, `agent-banner.md`, `translation-banner.md` | Not supported | — | Internal to FastAPI |

---

## 2. Multiple languages

### 2.1 Choice of approach

Two options were compared, and **option B (a build per language) is adopted**.

| Aspect | Option A: mkdocs-static-i18n (`docs_structure: folder`, one build) | Option B: a build per language (FastAPI's approach; staging is done by Go's `tools/docsmacro`) |
|---|---|---|
| Match with the model | FastAPI does not use it | Same as FastAPI's `scripts/docs.py` (`stage_zensical_docs`): copy English, overwrite only the pages that have translations, insert the untranslated notice into pages without one, and write and build the settings for each language |
| mkdocs-material recommendation | — | The official documentation recommends "putting a separate project for each language in a subfolder and connecting them with a language selector" (because each HTML document is in one language) |
| Display of untranslated pages | `fallback_to_default: true` (default) shows the English content, but there is no documented way to tell a "fallback page" from the template, so a banner cannot be shown | Staging inserts the notice banner and the `i18n_fallback: true` metadata (§2.3) |
| Compatibility with Zensical (the successor to mkdocs-material) | Zensical does not run arbitrary MkDocs plugins, so it would need to be rebuilt when migrating | FastAPI uses the same approach with Zensical. Only the generator needs to be replaced (§3.8) |
| Dependencies | One more Python package (1.3.1, 2026-02) | None added. Staging uses the same Go tool as code inclusion (§4) |
| Build time | One build | One build per language (about ten-odd seconds for two languages; not a problem) |
| nav translation | `nav_translations` | Staging writes a nav with section names replaced by `site/i18n/ja/nav.tsv` |
| Language switching | `reconfigure_material` creates `extra.alternate` | Staging writes `extra.alternate`. Stay on page in mkdocs-material 9.7 and later moves to the page at the same path (untranslated pages are always movable, because the fallback is at the same path) |

- Trade-off of option B: `mkdocs serve` watches the staged directory, so a resident process is needed to re-stage source changes (`docsmacro stage -watch`, §3.4). The settings have two layers, "base settings plus per-language differences" (MkDocs `INHERIT`).
- Layout is `site/docs/en/` and `site/docs/ja/` (folder structure), as in D-072. In option B this is the input to staging as is. The suffix structure (`body.ja.md`) is not adopted.

### 2.2 Directories and staging

```
site/docs/en/**            English (the source). All pages, images, and CSS
site/docs/ja/**            Japanese translations only (same relative paths as English). No images here (the English ones are used)
site/i18n/languages.tsv    code<TAB>name<TAB>enabled<TAB>search_lang   e.g. ja<TAB>日本語<TAB>false<TAB>ja,en
site/i18n/ja/nav.tsv       English section name<TAB>Japanese section name
site/i18n/ja/strings.tsv   key<TAB>value (site_description, generated text in §4.5, etc.)
site/i18n/ja/missing-translation.md    Notice for untranslated pages
site/i18n/ja/outdated-translation.md   Notice for outdated translations
site/i18n/ja/translation-note.md       Note on translated pages (the English version is the authority, with a link to it)
```

`docsmacro stage` creates `site/build/stage/L/` for each language L (§3.1, §4.6).

1. Copy `site/docs/en/` to `site/build/stage/L/docs/` (including images and CSS. The Japanese version uses the same images).
2. If L is not `en`, for each page P:
   - If `site/docs/L/P` exists, replace the page with it and insert `translation-note.md` right after H1. If the `source_hash` in the front matter differs from the current hash of the English version (§2.6), also insert `outdated-translation.md`.
   - If not, keep the English, insert `missing-translation.md` right after H1, and add `i18n_fallback: true` to the front matter.
   - However, sections that are not translated (`reference/`, `release-notes.md`, `compatibility/matrix.md`) do not get a notice inserted (the same idea as `non_translated_sections` in FastAPI. Generated tables are in each language with the wording in §4.5).
3. Expand the inclusion directives (§4). Snippets are resolved per language (`site/snippets/L/`, otherwise `site/snippets/en/`).
4. Insert a "being written" notice into pages with `stub: true` (C16 in §5).
5. Write the per-language settings `site/build/stage/L/mkdocs.yml` (§3.3). If L is not `en`, write the whole nav with section names replaced by `nav.tsv` (MkDocs `INHERIT` replaces lists, so the nav must be written in full).

Output: English is at the site root (`https://<owner>.github.io/fastapi-go/`), and Japanese is at `…/fastapi-go/ja/`.

### 2.3 Untranslated pages and outdated translations

- Untranslated: show the English content at the same path on the Japanese site, with the notice "このページはまだ日本語に翻訳されていません。英語版を表示しています。" (This page has not been translated into Japanese yet. The English version is shown.) (`missing-translation.md`), the same handling as FastAPI. To avoid duplicate pages in search engines, the template override (the `extrahead` block of `site/overrides/main.html`) outputs `<meta name="robots" content="noindex, follow">` for pages with `page.meta.i18n_fallback`.
- Outdated translation: a page whose `source_hash` differs from the English version keeps showing the translation, with the notice "英語版が更新されています。内容が古い可能性があります。" (The English version has been updated. The content may be out of date.) and a link to the English version. `docscheck` reports this as a warning (C15).
- Translation note: translated pages show, in `/// details`, that the English version is the authority and a link to it (the same idea as FastAPI's `translation-banner.md`. The P14-29 translations are made by AI and reviewed by people, so that is stated too).

### 2.4 Language switching, hreflang, and anchors

- Language selector: staging writes `extra.alternate` (`name`, `link`, `lang`; mkdocs-material 7.0 and later) in the per-language settings. `link` is an absolute URL of the site (based on `site_url`). While only English exists (until P14-29), it is not written (no selector is shown).
- Moving between pages: Stay on page in mkdocs-material 9.7 and later (an experimental feature, no settings needed) keeps the reader on the page at the same path after switching.
- hreflang: mkdocs-material's `base.html` outputs `<link rel="alternate" hreflang>` from `extra.alternate`, but the targets are the **roots** of each language. In P14-29, override the `site_meta` block and replace this with per-page alternates (only for translated pages; fallback pages are not output). Not needed for v0.1.0 (English only).
- **Fixed anchors**: anchors generated automatically from Japanese headings do not match the English version (the `toc` slugify drops non-ASCII characters). As in FastAPI, **every h2 to h4 heading in the English version gets an explicit id** (`## Run it { #run-it }`, `attr_list`). The Japanese version uses the same ids as the English version (C08, C15). This makes the cross-page link `../tutorial/body.md#run-it` work in both languages.

### 2.5 Search

- Use only the built-in search plugin of mkdocs-material (since builds are per language, the index is also per language).
- English: `lang: en` (default).
- Japanese: `lang: [ja, en]`. Word splitting for Japanese is done on the client side (official documentation: Japanese and Korean are currently split on the client side). `en` is listed as well for code identifiers and fallback English pages (JavaScript grows by about 15 to 30 KB per language). `separator` uses the default (calculated from the site language).
- Zensical ignores `lang` and uses the theme's language (a difference at migration; §3.8).

### 2.6 Translation sync checks

Following `check_translation` in FastAPI's `scripts/doc_parsing_utils.py` (compares inclusions, heading permalinks, links, and code blocks with the English version) and `list_outdated` in `scripts/translate.py` (compares the time of the last git commit), C15 of `docscheck` checks the following.

| Item | Content | Severity |
|---|---|---|
| Orphan | `site/docs/ja/P` has no English version `site/docs/en/P` | error |
| Sections not translated | `site/docs/ja/` contains `reference/`, `release-notes.md`, or `compatibility/matrix.md` (same as FastAPI's `ensure_non_translated`) | error |
| Structure | The order of inclusion directives, the order of heading ids, the multiset of link targets, and the number and language of code blocks are the same as in the English version (translating comments inside code blocks is allowed) | error |
| Staleness | The `source_hash` in the front matter does not match the first 12 characters of the SHA-256 of the normalized English source (front matter removed, line endings converted to LF, trailing whitespace removed) | warning |
| Missing | Pages without a Japanese version | info (the count and list are output together) |
| nav | A section name is missing from `nav.tsv` | error (when Japanese is enabled) |

- Reason for using a hash to judge staleness: git time comparison does not work in shallow CI clones (`fetch-depth: 1`), and, as with a hash, it cannot tell apart minor fixes to the English version. A hash behaves deterministically both locally and in CI. After a translator has brought the page back in line with the English version, rewrite `source_hash` with `go run ./tools/docsmacro stamp site/docs/ja/<P>`.
- Translation terms follow the glossary (the "Japanese" column of `about/glossary.md`; §6.5). They are not checked by machine (they are checked in review).

### 2.7 Enabling the Japanese version (P14-29)

1. Set `enabled=true` for `ja` in `site/i18n/languages.tsv`.
2. Write the three files `nav.tsv`, `strings.tsv`, and the notices (P14-02 puts in the templates).
3. Add per-page hreflang and `noindex` to `site/overrides/main.html` (§2.3, §2.4).
4. Add translated pages in order. Untranslated pages appear through the fallback. Write the procedure in `contributing/translations.md` (FastAPI's `translations.md` is the model).

---

## 3. Build and publishing

### 3.1 Directory layout

```
site/
├── mkdocs.yml            Base settings (English). nav, theme, extensions, validation. Not built directly; used through INHERIT from docsmacro stage
├── pyproject.toml        Python environment for development only (uv). Not a Go dependency
├── uv.lock
├── .python-version       3.12 (same as compat/python)
├── docs/
│   ├── en/               English pages, img/, css/
│   └── ja/               Japanese translations (§2.2)
├── i18n/                 Language list, translations of nav and text, notices (§2.2)
├── snippets/en/          Markdown fragments shared between pages (§4.5). snippets/ja/ holds their translations
├── overrides/            Theme overrides (main.html; minimal)
├── docscheck/            docscheck settings (allow list, banned expressions; §5.3)
├── screenshots/          Screenshot generation scripts (Playwright; §6.8)
└── build/                gitignored. stage/<lang>/ (expanded Markdown and per-language mkdocs.yml), html/ (published output)
tools/docsmacro/          staging, expansion of inclusions, helper commands (Go, stdlib only; §4.6)
tools/docscheck/          automated checks (Go, stdlib only; §5)
tools/internal/docsfmt/   parsing shared by both tools (Markdown scanning, directives, nav, appendix A tables, compat.md §3)
```

- Do not put Go files in `site/` (it is outside `go build ./...`).
- For `tools/docsmacro`, `tools/docscheck`, and `tools/internal/docsfmt`, the depguard `core` rule (only the standard library and this module) applies as is.
- Add `site/build/` to `.gitignore` (P14-02).

### 3.2 Python environment and version pinning

`site/pyproject.toml` (written the same way as `compat/python/pyproject.toml`; `package = false`):

```toml
[project]
name = "fastapi-go-docs"
version = "0.0.0"
description = "Documentation site builder for FastAPI Go (development only)"
requires-python = ">=3.11"          # mkdocs-material 9.8.0 and later require 3.11 or later
dependencies = [
    "mkdocs==1.6.1",                # 2.0 is dev-only, and mkdocs-material restricts it to <2
    "mkdocs-material==9.8.2",
]

[dependency-groups]
screenshots = ["playwright==<chosen by P14-02 under the rule below>"]

[tool.uv]
package = false
exclude-newer = "2026-12-09T00:00:00Z"   # 14 days before the day the lock is made (rule below)
```

- **Version rule**: pin direct dependencies with `==`. The version is "the latest stable version uploaded at least 14 days before the day the lock is made". Write the UTC time of "the day the lock is made minus 14 days" in `[tool.uv] exclude-newer`, so that the same rule also applies to transitive dependencies (pymdown-extensions, Pygments, Markdown, and so on). Commit `uv.lock`, and build with `uv sync --locked` / `uv run --locked`.
  - Selection as of 2026-12-23: mkdocs-material **9.8.2** (2026-11-19. 9.8.3 is from 2026-12-17, less than 14 days old. The 9.8.3 fix is for a vulnerability in the privacy plugin, which this site does not use), mkdocs **1.6.1**. If the P14-02 work date shifts, choose again under the same rule.
  - Do not use a relative period (`exclude-newer = "14 days"`). Lock reproducibility depends on the uv version, and the local uv (0.8 series) may not support it.
- Update procedure (`make docs-lock`): rewrite `exclude-newer`, choose the `==` versions of direct dependencies again under the rule, run `uv lock`, and confirm that `make docs` passes. Do this once a quarter, or when a security fix is released.
- `uv` version: in CI, pin with `pip install uv==<version>` (the same way as the existing `compat` job), under the same 14-day rule.

### 3.3 Basic settings of `mkdocs.yml`

`site/mkdocs.yml` **does not contain settings that hold paths** (`INHERIT` does not rewrite paths; `docs_dir`, `site_dir`, and `theme.custom_dir` are written in the per-language settings). Setting keys are limited to those confirmed in the official mkdocs-material and MkDocs documentation.

```yaml
site_name: FastAPI Go
site_description: <written by P14-04. One English sentence>
site_url: https://<owner>.github.io/fastapi-go/      # match the module path in go.mod (C17)
repo_url: https://github.com/<owner>/fastapi-go
repo_name: <owner>/fastapi-go
edit_uri: edit/main/site/docs/en/
copyright: <§3.7>
theme:
  name: material
  language: en
  logo: img/logo.svg            # prepared in P14-04. The favicon is the same
  favicon: img/favicon.png
  palette: <a three-state toggle as in FastAPI (system / light / dark). Colors are decided by P14-02>
  features:                      # chosen from the features in FastAPI's mkdocs.yml
    - content.code.annotate
    - content.code.copy
    - content.tabs.link
    - content.tooltips
    - navigation.footer
    - navigation.indexes
    - navigation.instant
    - navigation.path
    - navigation.tabs
    - navigation.tabs.sticky
    - navigation.top
    - navigation.tracking
    - search.highlight
    - search.share
    - search.suggest
    - toc.follow
  icon:
    repo: octicons/mark-github-24
plugins:
  - search                       # only the built-in search (§3.8)
markdown_extensions:             # FastAPI's configuration with the inclusion extensions (mdx_include, markdown_include_variants, macros) removed
  abbr: null
  attr_list: null
  footnotes: null
  md_in_html: null
  tables: null
  toc:
    permalink: true
  pymdownx.betterem: null
  pymdownx.caret: null
  pymdownx.highlight:
    line_spans: __span
  pymdownx.inlinehilite: null
  pymdownx.keys: null
  pymdownx.mark: null
  pymdownx.tilde: null
  pymdownx.superfences:
    custom_fences:
      - name: mermaid
        class: mermaid
        format: !!python/name:pymdownx.superfences.fence_code_format ''
  pymdownx.blocks.admonition:
    types: [note, tip, info, warning, danger, fastapi]   # fastapi is a custom type (§6.3)
  pymdownx.blocks.details: null
  pymdownx.blocks.tab:
    alternate_style: true
validation:                      # MkDocs 1.6. CI fails on warnings with --strict
  nav:
    omitted_files: warn
    not_found: warn
    absolute_links: warn
  links:
    not_found: warn
    anchors: warn
    absolute_links: warn
    unrecognized_links: warn
extra_css:
  - css/custom.css               # icon and color of the fastapi admonition type
nav: <§1.3>
```

Per-language settings (generated by `docsmacro stage`. The example is Japanese):

```yaml
INHERIT: ../../../mkdocs.yml
docs_dir: docs
site_dir: ../../html/ja                 # English is ../../html
site_url: https://<owner>.github.io/fastapi-go/ja/
edit_uri: edit/main/site/docs/ja/       # fallback pages do not show the edit button (overrides check page.meta.i18n_fallback)
theme:
  language: ja
  custom_dir: ../../../overrides
plugins:
  - search:
      lang: [ja, en]
extra:
  alternate:
    - {name: English, link: https://<owner>.github.io/fastapi-go/, lang: en}
    - {name: 日本語, link: https://<owner>.github.io/fastapi-go/ja/, lang: ja}
nav: <the whole nav with section names replaced by nav.tsv>
```

- Build order: build English first (to clean `site_dir`). Then build the other languages into `html/<lang>/`.
- `docsmacro` reads only the `site_url` and `nav` lines of the base settings (it does not parse all of the YAML; the nav is limited to the subset in §1.3). The per-language settings it generates are simple YAML, so they can be written by building strings in Go.

### 3.4 Make targets

| Target | Content | Requirements |
|---|---|---|
| `make docs-check` | `go run ./tools/docscheck` (§5) | Go only. **Included in `make verify`** (`verify-quick` runs it when `site/`, `examples/`, `compat/`, `docs/compat.md`, `docs/design/public-docs.md`, or `tools/facadegen/api.txt` changes) |
| `make docs` | `docs-check` → `uv sync --locked` (`site/`) → `go run ./tools/docsmacro stage` → for each enabled language, `uv run --locked mkdocs build --strict -f site/build/stage/<lang>/mkdocs.yml`. Output goes to `site/build/html/` | Go, uv (uv provides Python) |
| `make docs-serve` | `DOCS_LANG ?= en`. Runs `docsmacro stage -lang $(DOCS_LANG) -watch` in the background (stopped on exit), and `mkdocs serve -f site/build/stage/$(DOCS_LANG)/mkdocs.yml --dev-addr 127.0.0.1:8008` | Same as above |
| `make docs-lock` | The `uv lock` step of the update procedure in §3.2 | uv |
| `make docs-screenshots` | `uv run --locked --group screenshots python -I site/screenshots/run.py $(PAGE)` (§6.8). Not run in CI | uv, Playwright browsers |

- Do not put `make docs` in `make verify`, because it requires Python and uv (like `make compat`, it is for development and CI only).

### 3.5 GitHub Actions

Because `docscheck` runs with Go alone, it goes into the existing `ci.yml`, and the builds and publishing that use Python go into a new `docs.yml`.

- Add a `docs-check` job to `ci.yml` (`actions/setup-go` with 1.25, `make docs-check`. No path filtering: changes to the public API or `compat.md` also change C06 and C14).
- `.github/workflows/docs.yml` (new; P14-02):

```yaml
name: Docs
on:
  pull_request:
    paths: [site/**, examples/**, compat/cases/**, compat/testdata/**, docs/compat.md, docs/benchmarks.md,
            docs/design/public-docs.md, tools/docsmacro/**, tools/docscheck/**, tools/internal/docsfmt/**,
            CHANGELOG.md, Makefile, .github/workflows/docs.yml]
  push:
    branches: [main]
    paths: <same>
  workflow_dispatch:
permissions:
  contents: read
concurrency:
  group: docs-${{ github.ref }}
  cancel-in-progress: true
jobs:
  build:
    # checkout → setup-go 1.25 → setup-python 3.12 → pip install uv==<version> → make docs
    # only on a push to main, actions/configure-pages and actions/upload-pages-artifact (path: site/build/html)
  deploy:
    needs: build
    # disabled until P14-28. P14-28 removes `&& false` (it is a settings change, so it is kept as a code diff)
    if: ${{ github.event_name != 'pull_request' && github.ref == 'refs/heads/main' && false }}
    permissions:
      pages: write
      id-token: write
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}
    concurrency:
      group: pages
      cancel-in-progress: false
    # actions/deploy-pages (id: deployment)
```

- Write action versions by major version as in the existing `ci.yml`, and check the latest stable versions at P14-02 (examples in GitHub's documentation as of 2026-12 are `configure-pages@v5`, `upload-pages-artifact@v4`, and `deploy-pages@v4`).
- Enabling publishing (P14-28): set the source under Settings → Pages in the repository to GitHub Actions (it is a repository setting, so ask the user to do it), and make a commit that removes `&& false` above.

### 3.6 Versioning and URLs

- v0.1.0 is a single version (no version switching). The site reflects `main`. The header notice (`announce` block) shows "The API may change until v1.0. Changes in each release are in the Release Notes" (P14-04 writes the wording).
- Consider `mike` (a site per version) at v1.0 or at the first release that breaks compatibility (note that with Zensical a compatible fork is needed; §3.8).
- The public URL is the GitHub Pages default (`https://<owner>.github.io/fastapi-go/`; D-075). `site_url` and `repo_url` match the values determined by the module path `github.com/<owner>/fastapi-go` in go.mod, and C17 checks them.

### 3.7 Footer, license notice, and analytics

- `copyright` (footer): "Copyright © 2026 FastAPI Go contributors · Licensed under Apache-2.0 · FastAPI Go is an independent project and is not affiliated with FastAPI." (the final wording is an item to confirm in §10.1).
- License of the text: Apache-2.0, the same as the code (`LICENSE`). `about/license.md` gives the key points of LICENSE and NOTICE (referenced OSS and ported assets) with links.
- Keep the default "Made with Material for MkDocs" in the mkdocs-material footer.
- Do not add access analytics or external widgets (no cookie consent is needed, and no privacy explanation is needed).

### 3.8 mkdocs-material EOL and constraints for Zensical compatibility

mkdocs-material entered maintenance mode in 9.7.0 (2025-11) and has announced **EOL on 2027-05-05** (no fixes after that). The successor, Zensical, reads `mkdocs.yml` and carries over the theme and nearly all settings, but it does not run arbitrary MkDocs plugins. FastAPI has already moved to Zensical and runs with a build per language (option B).

As in D-072, build with mkdocs-material, and keep the following constraints to make migration cheap (part of them is checked by C17).

1. Plugins are limited to the built-in `search` (do not use i18n, macros, redirects, or mkdocstrings).
2. Inclusion and multiple languages are handled by Go preprocessing (`docsmacro`), and the output is Markdown that does not depend on a generator.
3. Theme overrides are limited to blocks in `main.html` (`extrahead`, `announce`, `site_meta`).
4. Markdown extensions are limited to standard Python-Markdown and pymdownx ones (§3.3).
5. How `INHERIT` is handled is an item to confirm with Zensical (if it cannot be used, `docsmacro` writes complete settings. FastAPI writes complete settings with `yaml.dump`).

The migration evaluation is a new task (P14-33 in §8), and it is done before EOL.

---

## 4. Including code and output

### 4.1 Directive syntax

The form follows FastAPI's `{* ../../docs_src/body/tutorial001.py hl[2] *}` (markdown-include-variants), and for Go it is defined as follows.

```
directive  = indent "{*" SP target { SP option } SP "*}" EOL      ; one per line. Leading whitespace (indentation inside a list) is allowed
target     = file-path | "@" builtin
file-path  = path relative to the repository root (".." and absolute paths are not allowed). Allowed roots are
             "examples/" (including examples/_compat/testdata/golden/), "compat/testdata/golden/",
             "snippets/" (resolved to site/snippets/<lang>/; §4.5), "docs/benchmarks.md", "CHANGELOG.md"
builtin    = "fastapi" | "matrix"                                   ; §4.5
option     = name "[" value "]"
name       = "region" | "hl" | "title" | "lang" | "full"            ; code
           | "case" | "show" | "headers" | "path"                   ; golden (§4.4)
value      = item { "," item }                                       ; for title only: "\"…\"" (must not contain "]")
```

- Unlike FastAPI, paths are **relative to the repository root**, not to the page (the same line appears in the English and Japanese versions, which keeps the C15 structure check simple).
- FastAPI's `ln[...]` (selects a range by file line numbers) is **not adopted**. Line numbers shift when an example is edited, so ranges are selected by named sections (`region`).

| Option | Meaning | Default |
|---|---|---|
| `region[a,b]` | The section from `//docs:start a` to `//docs:end a` (§4.2). If several are given, they are concatenated in order, with an elision line (`// ...` in Go) between them | Whole file (marker lines excluded) |
| `hl[2,5:7]` | Lines to highlight. **One-based line numbers within the displayed fragment** (elision lines are not counted). `docsmacro` converts them to output line numbers and writes `hl_lines`. In FastAPI (markdown-include-variants), `hl` uses line numbers of the original file, but with this method, which selects by section, numbers within the fragment are less likely to shift | None |
| `title["routers/items.go"]` | Title of the code block (`title` in pymdownx.highlight) | None (add it when showing several files) |
| `lang[go]` | Language of the code block | From the extension (`.go`→go, `.json`→json, `.yaml`→yaml, `.toml`→toml, `.proto`→proto, `.graphql`→graphql, `.html`→html, `.sh`→sh, `Dockerfile`→dockerfile, `.txt`→text) |
| `full[true]` | Adds the whole file (marker lines excluded) below the fragment, collapsed (`/// details \| Full file`) (equivalent to FastAPI's Full file preview) | None |

Indentation of a fragment is aligned by removing the leading whitespace common to the section (even for a section inside a function, it is displayed from the left edge). Blank lines at the start and end of the section are removed. Tabs are output as they are (Go code uses gofmt tabs).

### 4.2 Marker comments

```go
// Item is the request body.
//
//docs:start item
type Item struct {
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tax   *float64 `json:"tax"`
}

//docs:end item
```

- Format: `//docs:start <name>` and `//docs:end <name>`. Do not put a space after `//` (the form of a Go **directive**, `//[a-z0-9]+:[a-z0-9]`). The name is `[a-z0-9][a-z0-9-]*`. Put the markers on their own line (leading indentation is allowed).
- Reason for the directive form (confirmed by a spike; §4.7): go/doc removes directives from doc comments, so they do not appear in godoc. gofmt moves a directive attached to a doc comment to the end of the doc comment (just before the type). So doc comments (which often include explanations about Python) naturally fall outside the section. When you also want to show the doc comment, put a blank line after `//docs:start` and then write the doc comment.
- golangci-lint (this repository's configuration: govet, staticcheck, revive, and gocritic diagnostic and style checks) does not report them.
- Non-Go files: YAML, shell, Dockerfile, and TOML use `#docs:start name`, HTML templates use `<!--docs:start name-->`, proto and the GraphQL SDL use `//docs:start name` (GraphQL uses `#docs:start name`). `docs/benchmarks.md` and `CHANGELOG.md` use `<!--docs:start name-->`.
- Rules:
  - The same name appears only once in the same file. Sections may be nested (overlapping is not allowed).
  - They may also be placed in test files (`_test.go`) (for example, `tutorial/testing.md` shows tests).
  - The docs owner may add, move, or delete markers. **Other changes to examples are requested from impl** (in review, confirm that the diff contains only marker lines: `git diff -- examples | grep '^[+-][^+-]' | grep -v 'docs:'` prints nothing).

### 4.3 Example: several files and highlighting

```markdown
{* examples/body/main.go region[item] *}

{* examples/body/main.go region[tutorial001] hl[3:5] *}

{* examples/bigger-applications/routers/items/items.go region[router] title["routers/items/items.go"] *}
```

Result of expansion (Markdown that `docsmacro` outputs):

````markdown
```go hl_lines="3 4 5"
func tutorial001() *fastapi.App {
	...
}
```
````

Authors use `go run ./tools/docsmacro show examples/body/main.go region[tutorial001]` to see the fragment with line numbers and decide `hl[...]`.

### 4.4 Including output (golden)

Do not write the output (HTTP responses and OpenAPI excerpts) by hand. Include it from `compat/testdata/golden/`, which has been compared with FastAPI, the reference implementation.

```markdown
{* compat/testdata/golden/body/001/responses.json case[only-required] *}

{* compat/testdata/golden/body/001/responses.json case[only-name] show[response] *}

{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Item] *}
```

- For `case[name]` in `responses.json`: the response comes from the entry of the same name in `responses.json`, and the request comes from the entry of the same name in the matching `scenario.json`. The match is `<prefix>/testdata/golden/<page>/<variant>/responses.json` → `<prefix>/cases/<page>/<variant>/scenario.json` (`<prefix>` is `compat`, or `examples/_compat`, where the golden files are placed before they are merged into compat. The latter is produced by `examples/_compat/gen.py` in the same format as compat).
  - `show[request,response]` (the default is both). The request is an `http` code block with the method, the path (with the query), the specified headers, and the body (`json` is one line of JSON, `text` is as is, a urlencoded form is `a=b&c=d`, and multipart is a list of the name and file name of each part). The title is `Request`.
  - The response is an `http` code block with `HTTP/1.1 <status> <reason>`, the headers, an empty line, and the body. By default only `content-type` is included in the headers. Select headers with `headers[content-type,allow]` (`headers[*]` selects all). JSON bodies are formatted with 4 spaces while **keeping the key order and the literal form of numbers (such as `50.0`)**. The walk uses `Decoder.Token` and `UseNumber` of `encoding/json`. Non-ASCII characters are not escaped. The title is `Response`.
  - **A request with `skip` cannot be included** (its golden differs from the actual FastAPI Go response). C02 of `docscheck` reports it as an error with the reason.
- For `path[$.a.b]` in `openapi.json`: select a subtree with the subset of JSONPath used by `known_openapi_diffs` (`$`, `.key`, `[n]`), and output it in a `json` code block, keeping the key order. If the selected subtree overlaps (by prefix) any of the `known_openapi_diffs` of the same variant, it is an error.
- For output that has no Python golden, such as the Go-specific chapters (GraphQL, gRPC, CLI), include the golden that the example test writes with `-update` (`examples/<x>/testdata/`) with the same directive. (`responses.json` uses the same format as compat. For text, use `lang[text]` to include it as is.)
- `docscheck` warns about a block whose output is more than 60 lines (narrow it with `path`).

### 4.5 Built-in directives and snippets

- `{* @fastapi *}`: the first line of the "Differences from FastAPI" section (§6.7). It looks up the line from the page path (by P-1, the same as the path in compat.md §3) and outputs the following.
  - en: `Corresponding FastAPI page: [tutorial/body](https://fastapi.tiangolo.com/tutorial/body/) · Status: **Compatible**` (the status is the value of the "Status" column of compat.md, rendered in English with the table below. It links to `compatibility/index.md#status`).
  - ja: the same content, with the wording from `strings.tsv`.
  - Status mapping (the table that `docsmacro` and `docscheck` hold. An unknown value is a C06 error):

    | Status in compat.md | Display |
    |---|---|
    | Compatible, Done | Compatible |
    | Approximate | Compatible with approximations |
    | Partial | Partially supported |
    | Alternative | Alternative |
    | Unsupported (with a reason) | Not supported |
    | Not started | Not verified yet |

  - Reason: if each page has its status written by hand, it drifts from compat.md. It is generated from the source of truth (compat.md) every time.
- `{* @matrix *}`: generates the table in `compatibility/matrix.md` (FastAPI page → FastAPI Go page → status) from the 99 rows of compat.md §3. The "notes" column of compat.md (Japanese, for internal use) is not output.
- `{* snippets/<name>.md *}`: inserts a shared fragment as Markdown as is (for example, `constant-time-compare.md`, a note on comparing credentials, and `run-the-example.md`, how to run an example). It searches `site/snippets/<lang>/` and then `site/snippets/en/` for each language. Directives inside a fragment are also expanded (one level only).
- `{* docs/benchmarks.md region[results] *}` and `{* CHANGELOG.md region[…] *}`: insert the Markdown of the span as is (the numbers in `about/benchmarks.md` and `release-notes.md` are copied from the source of truth. Inside the span, use tables that do not depend on language, or English. A note for P13-01 and P14-25 in §8).

### 4.6 Expansion implementation policy (`tools/docsmacro`)

It expands with **Go preprocessing (standard library only)**, not with mkdocs-macros (Jinja, Python).

- Reasons: (1) Building per language (§2.1) needs staging. If expansion happens in that step, it does not depend on the generator (Zensical calls only some of the macros). (2) Interpreting `examples/` and the golden files (Go markers, `skip` in `scenario.json`, `known_openapi_diffs`, JSON key order and the literal form of numbers) can be done with the same code as the checks (`docscheck`) (`tools/internal/docsfmt`). (3) No Python dependency is added.
- Trade-off: staging must run before `mkdocs serve` (keeping `-watch` running, §3.4).

Commands:

| Command | Description |
|---|---|
| `docsmacro stage [-lang all\|en\|ja] [-out site/build/stage] [-watch] [-interval 500ms]` | Steps 1 to 5 of §2.2. `-watch` polls `site/`, `examples/`, `compat/testdata/golden/`, `compat/cases/`, and `docs/compat.md` with the standard library, and runs staging again when something changes (the same policy as the file watching in `cmd/fastapi-go`) |
| `docsmacro langs` | Prints the codes of the enabled languages, one per line (for loops in the Makefile) |
| `docsmacro show <path> [region[...]]` | Prints a fragment with line numbers (to choose `hl`) |
| `docsmacro stamp <site/docs/ja/...md>` | Writes the current `source_hash` of the English version into the front matter (§2.6) |
| `docsmacro readme [-check]` | Replaces the span between `<!-- docsmacro:begin {* … *} -->` and `<!-- docsmacro:end -->` in `README.md` with the result of expanding the directive. It does not change a single byte outside the span. `-check` does not write, and exits with code 1 if there is a difference (C18). It uses the same expansion code as `stage` (`tools/internal/docsfmt`) (`contributing-docs.md` §9.2 and §10, D-119) |

- If expansion fails (for example, the file or the span is missing), staging fails and prints the same message as `docscheck`.
- Output is deterministic (the same input gives the same bytes).
- README approach (option A in `contributing-docs.md` §9.2): the README is written by hand for readers on GitHub and pkg.go.dev. Only the Go code is embedded from `examples/quickstart` into the marker span of `docsmacro readme`. It is not generated from `site/docs/en/index.md`. (The option of converting `index.md` is not taken, because it adds conversion rules for admonitions, `{ #id }`, and relative links.)

### 4.7 What the spike confirmed

The following was checked in a scratch module (Go 1.26.2, golangci-lint 2.11.4).

- If you write `//docs:start item` before a doc comment, gofmt moves it to the end of the doc comment (just before `type Item`), and inserts a `//` line between them. A `//docs:start` that is separated from the doc comment by an empty line does not move.
- `go doc -all` does not show the markers (they are removed as directives).
- `//docs:start body` inside a function, and `//docs:` at the end of a line, also produce 0 findings from govet, staticcheck, revive, and gocritic (diagnostic and style checks).

---

## 5. `tools/docscheck`

### 5.1 Input, output, and exit codes

- Input (all inside the repository. Does not use `.ref/` or Python): `site/mkdocs.yml` (`site_url`, `repo_url`, `plugins`, `nav`), `site/docs/**`, `site/i18n/**`, `site/snippets/**`, `site/docscheck/*`, `docs/compat.md` §3, Appendix A of this document, `examples/**`, `compat/cases/**` and `compat/testdata/golden/**`, `tools/facadegen/api.txt`, the Go source of the public subpackages (`go/parser`), `go.mod`, `Makefile`, and the root `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, and `CHANGELOG.md` (C18 to C20).
- Usage: `go run ./tools/docscheck [-root .] [-release] [-strict] [-lang en,ja] [-json] [page ...]`.
  - If you pass `page` (a path relative to `site/docs/en/`), only the findings for that page are printed. The check still runs on the whole repository, and only the output is narrowed. It is used for the DoD of writing (§6.9).
  - `-release`: the check before publication (P14-28). A stub page, or a matrix row whose status is "Not started", is an error.
  - `-strict`: makes warnings errors too (used for the target page in the DoD of writing. `make verify` and CI keep the default, so that warnings about old translations do not block unrelated changes).
- Output: one finding per line, `path:line: severity: [Cxx] message` (`severity` is `error`, `warning`, or `info`). A summary of the counts at the end. `-json` prints the same content as a JSON array (for the harness).
- Exit codes: 0 = no errors, 1 = errors found, 2 = usage error or internal error.

### 5.2 List of checks

| ID | Name | Content | Severity | Failure message (example) |
|---|---|---|---|---|
| C01 | include | Directive syntax; the path is under an allowed root and the file exists; `region` is defined; `hl` fits within the line count of the fragment; option names are correct | error | `include: region "tutorial9" not defined in examples/body/main.go (defined: imports, item, tutorial001)` / `include: hl[12] is outside the snippet (8 lines)` / `include: path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md` |
| C02 | golden | The `case` exists in both `responses.json` and `scenario.json`; it is not `skip`ped; the `path` exists and does not overlap `known_openapi_diffs`; the output is within 60 lines | error (60 lines: warning) | `golden: case "only-requird" not found in compat/testdata/golden/body/001/responses.json (did you mean "only-required"?)` / `golden: case "repeat-bad" is skipped in compat/cases/extra-data-types/001/scenario.json (…); its golden is not what FastAPI Go returns` / `golden: $.components.schemas.Item overlaps a known OpenAPI difference ($.components.schemas.Item.properties.tags.uniqueItems)` |
| C03 | links | Markdown and HTML links: relative links to `.md` resolve in the tree of the same language (English if there is none); anchors exist as explicit ids; site absolute paths (`/tutorial/body/`) and `.html` are not used; the targets of `<repo_url>/blob/main/` and `/tree/main/` links exist in the repository; link text is not `here`, `click here`, or `this` | error | `link: target not found: ../tutorial/bodyy.md` / `link: anchor #requst-body not found in tutorial/body.md` / `link: use a relative link to a .md file, not the site path /tutorial/body/` / `link: docs/compat.mdx does not exist in the repository` |
| C04 | nav | nav is written as a subset of §1.3; each entry's file exists; there are no duplicates; every `.md` in `site/docs/en/` is in nav (`snippets/` is outside docs, so it is not checked) | error | `nav: site/docs/en/tutorial/foo.md is not in nav` / `nav: entry tutorial/foo.md does not exist` / `nav: unsupported YAML at site/mkdocs.yml:120 (use "- path.md" or "- Section Title:" with a nested list)` |
| C05 | pages | Reads the tables in Appendix A (format in §A.0). The IDs are unique, the ID format is correct, the set of Path values matches the set of pages in nav, and `Task` is a `P14-` ID | error | `pages: tutorial/foo.md is in nav but has no row in docs/design/public-docs.md appendix A` / `pages: row T07 (tutorial/bod.md) is not in nav` / `pages: duplicate ID T07` |
| C06 | compat | For every row of compat.md §3 (T01 to T51, A01 to A36, H01 to H12): a page exists at the same path, it is in nav, and its ID matches Appendix A. The status is a known value. On every matrix page other than the matrix's `index.md`, there is a `## Differences from FastAPI { #differences-from-fastapi }` section whose first line is `{* @fastapi *}` (on the matrix's `index.md`, only the `{* @fastapi *}` is required). For a page outside the matrix, the section is required only for rows whose `Differences` column in Appendix A is not `—` (`{* @fastapi *}` is not required). Stub pages are not checked. With `-release`, "Not started" is an error | error | `compat: T07 tutorial/body.md has no page at site/docs/en/tutorial/body.md` / `compat: tutorial/body.md lacks the "Differences from FastAPI" section` / `compat: unknown state "…" for T07 in docs/compat.md; add it to the status table (public-docs.md §4.5)` |
| C07 | examples | (a) Each directory in `examples/` (except those that start with `_`, such as `examples/_compat`) is included by some page (except those listed with a reason in the allow list `site/docscheck/unreferenced-examples.txt`). (b) The page includes each example listed in `Examples` in Appendix A (stub pages are excluded). (c) Each defined span is used somewhere. | (a)(b) error, (c) warning | `examples: examples/foo is not included by any page (list it in site/docscheck/unreferenced-examples.txt with a reason if intended)` / `pages: row T07 lists examples/body but tutorial/body.md does not include it` / `examples: region "old" in examples/body/main.go is never included` |
| C08 | headings | Exactly one `# ` heading at the top of the file (after the front matter); heading levels are not skipped; h2 to h4 have explicit ids that are unique and match `[a-z0-9-]+`; h5 and lower are not used | error | `heading: expected exactly one "# " heading at the top, found 2` / `heading: "## Run it" has no explicit id; add "{ #run-it }"` / `heading: level jumps from h2 to h4` |
| C09 | code | Each fence has a language; the language is in the allow list (`go`, `sh`, `text`, `json`, `http`, `yaml`, `toml`, `proto`, `graphql`, `dockerfile`, `html`, `diff`, `mermaid`, `python`); there are no hand-written `go` blocks (except those in the allow list `site/docscheck/allow-go-blocks.txt`); `python` blocks are limited to the "Differences from FastAPI" section, inside `/// fastapi`, `migration/`, and `learn/python-to-go.md`; fences are balanced | error (a `python` block over 15 lines is a warning) | `code: fenced block has no language` / `code: language "golang" is not allowed (use go)` / `code: hand-written Go block; include it from examples/ ({* examples/... *})` / `code: Python block outside a FastAPI comparison` |
| C10 | glossary | Terms in the Avoid column of the glossary (the table in `about/glossary.md`) are not used outside code and inline code. (Python terms are allowed in the "Differences from FastAPI" section, `/// fastapi`, `migration/`, `learn/python-to-go.md`, and the glossary.) | error | `glossary: avoid "golang"; use "Go"` / `glossary: avoid "decorator" outside FastAPI comparisons; use "registration function"` |
| C11 | style | Forbidden phrases in English listed in `site/docscheck/style.tsv`. Emoji, and the old admonition syntax (`!!! note`) | warning (emoji and `!!!` are errors) | `style: avoid "simply" (just state the step)` / `style: use "/// note" blocks, not "!!! note"` |
| C12 | images | Images have alt text; paths are relative; the file exists; the format is png, svg, or webp; the size is 300 KB or less (over 200 KB is a warning) | error | `image: missing alt text` / `image: site/docs/en/img/tutorial/body/image01.png is 512 KB (limit 300 KB)` |
| C13 | front matter | Exactly one front matter block at the top of the file; no duplicate keys; the keys are in the allow list (`stub`, `source_hash`, `description`, `search`, `hide`); `source_hash` is only in the Japanese version | error | `front matter: duplicate key "stub"` / `front matter: unknown key "foo"` |
| C14 | reference | Every name in `tools/facadegen/api.txt` appears on a `reference/` page as inline code `fastapi.<Name>`. Top-level exported identifiers of the public subpackages (`schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, and after implementation `graphql`, `grpcx`, `telemetry`) appear in `reference/<pkg>.md` as `<pkg>.<Name>` | error (warning while the matching `reference/` page is a stub) | `reference: fastapi.WaitBackground (tools/facadegen/api.txt) is not documented under reference/` / `reference: schema.Union3 is not documented in reference/schema.md` |
| C15 | i18n | The table in §2.6 | §2.6 | `i18n: ja/tutorial/body.md has no English source` / `i18n: ja/tutorial/body.md: includes differ from the English page at line 12 (expected {* examples/body/main.go region[item] *})` / `i18n: ja/tutorial/body.md is outdated (source_hash 1a2b3c4d5e6f != 0f1e2d3c4b5a); update it and run "go run ./tools/docsmacro stamp"` |
| C16 | stub | Pages with `stub: true` | info (error with `-release`) | `stub: tutorial/body.md is still a stub` |
| C17 | config | `site_url` and `repo_url` match the module path in go.mod; `plugins` is only `search`; the base settings have no path settings (`docs_dir`, `site_dir`, `custom_dir`) and no `INHERIT` | error | `config: site_url must be https://<owner>.github.io/fastapi-go/ (go.mod: github.com/<owner>/fastapi-go)` / `config: plugin "macros" is not allowed (only search; public-docs.md §3.8)` |
| C18 | readme | The block between `<!-- docsmacro:begin {* … *} -->` and `<!-- docsmacro:end -->` in `README.md` matches the result of expanding the directive. The directive syntax and the include roots are the same as in §4.1 (the C01 check applies as is). begin and end are paired, and nesting is not allowed (`contributing-docs.md` §10) | error | `readme: README.md:42: the block differs from {* examples/quickstart/main.go region[app] *}; run "go run ./tools/docsmacro readme"` |
| C19 | internal-ids | Public pages and public root files do not contain internal IDs (`D-xxx`, `Pnn-nn`, `PH-nn`, `Q-nn`, `R-nn`), design-document decision symbols (such as `L-5`, `G-4`, `U-1`), or operational terms (the words `T1` to `T3` and `R0` to `R2`). The targets are `site/docs/**` (except the generated area of `reference/` and HTML comments), `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, and the `releases` span of `CHANGELOG.md`. It detects them outside code blocks and inline code (`contributing-docs.md` §2.3 and §10) | error (the `T` and `R` words are warnings) | `internal-ids: contributing/release.md:31: internal ID "Q-17" in a public page; describe the decision instead (contributing-docs.md section 2.3)` |
| C20 | make-targets | The targets are `site/docs/**`, `README.md`, and `CONTRIBUTING.md`. The `<target>` in `make <target>` at the start of a line in a `sh` block, and in `make <target>` in inline code, must exist as a rule in `Makefile` (`^[a-z][a-z-]*:`) (`contributing-docs.md` §10) | error | `make: contributing/setup.md:58: "make docs-build" is not a Makefile target (did you mean "docs"?)` |

- Parsing policy: it does not do a full Markdown parse. It uses a line-by-line scan that tells fences apart (``` and ~~~, 4 backticks) inside and outside, and regular expressions for the start and end of links, images, headings, directives, and admonitions (`///`). It is limited to what these are enough for (the same granularity as FastAPI's `doc_parsing_utils.py`).
- How to read the tables in Appendix A: read every table enclosed by `<!-- docscheck:pages:begin -->` and `<!-- docscheck:pages:end -->` (§A.0). For compat.md §3, read the `No` and path columns of the tables under "### 3.1 tutorial", "### 3.2 advanced", and "### 3.3 how-to". Make the ID from `T`, `A`, or `H` and a two-digit number.

### 5.3 Configuration files (`site/docscheck/`)

| File | Format | Content |
|---|---|---|
| `unreferenced-examples.txt` | `examples/<dir><TAB># reason` | Examples that no page includes (for example, benchmark only) |
| `allow-go-blocks.txt` | `<page path>:<heading id near the line><TAB># reason` | Places where hand-written `go` blocks are allowed (basically empty. When adding an entry, check the reason in review) |
| `style.tsv` | `phrase<TAB>suggestion<TAB>severity` | Forbidden English phrases (initial values in §6.1) |

The forbidden terms of the glossary come from the table in `site/docs/en/about/glossary.md`, and are not copied here (§6.5).

### 5.4 Tests

- For each check, put minimal repository fragments in `tools/docscheck/testdata/<check>/{ok,ng}/`. A table-driven test compares the output with `want.txt` (updated with `-update`). It corresponds to the DoD of P14-02 (P14-30), "tests for normal and error cases for each check".
- Fuzz tests go on the parsers in `tools/internal/docsfmt` (directives, nav, the Appendix A tables, compat.md §3, and front matter) (the parser rule in `CLAUDE.md` §12).
- Regression on real data: run `go run ./tools/docscheck` on the whole repository through `make verify`.

---

## 6. Writing conventions

This section is the source that P14-03 writes up as `site/docs/en/contributing/writing-docs.md` (in English). Rules that a machine can check are marked with the check IDs from §5.

### 6.1 Style (English)

- Follow the tone of FastAPI. Write briefly and in a friendly way: second person (you), present tense, active voice, and imperative steps (`Create a file main.go:`). One sentence, one idea. Paragraphs have 3 to 4 sentences at most.
- Before saying what to do, state in one sentence why it is needed (the same structure as FastAPI).
- US spelling (`behavior`, `initialize`), and the Oxford comma.
- Do not use emoji (FastAPI uses them, but they add noise to translation and search. C11).
- Do not copy FastAPI's documentation text word for word (the structure and flow may be followed). Write short Python code examples yourself (up to 15 lines), and do not copy them from `docs_src` (the license rule in `CLAUDE.md` §12).
- Initial forbidden phrases (`style.tsv`, warning): `simply`, `just` (meaning "only do ..."), `obviously`, `of course`, `easy` / `easily`, `please note`, `in order to` (→ `to`), `utilize` (→ `use`), `e.g.` (→ `for example`), `i.e.` (→ `that is`), `etc.`.

### 6.2 Headings

- One H1 per page (C08). Matrix pages use Title Case, the same as FastAPI (P-2). h2 to h4 use sentence case.
- h2 to h4 have explicit ids (`## Run it { #run-it }`). An id is made of lowercase letters, digits, and hyphens, taken from the English heading. The Japanese version uses the same id (§2.4, C08 and C15).
- Do not use h5 or lower.

### 6.3 Admonitions

Use the pymdownx.blocks syntax (the same as FastAPI, `/// type | Title` ... `///`). Do not use `!!! note` (C11).

| Type | When to use |
|---|---|
| `note` | Supplementary information. The text still makes sense if it is skipped |
| `tip` | A useful way of writing, or a shortcut |
| `info` | Background explanation (FastAPI's "Technical Details" is `/// info \| Technical details`) |
| `warning` | A common mistake, or a compatibility note |
| `danger` | A note on security or data loss (comparing credentials, logging secrets, default limits) |
| `details` | Collapsed block (long output, whole files) |
| `fastapi` (custom) | A short comparison of "how to write this in FastAPI", placed where it is needed. The title defaults to `FastAPI`. Python code is allowed (C09) |

The color and icon of the `fastapi` type are set in `site/docs/en/css/custom.css` (the way to define a custom admonition in mkdocs-material).

### 6.4 Code blocks

- Take Go code from `examples/` (§4, C09). Write hand-written commands in a `sh` block without a prompt (`$ `), so that they are easy to copy. When you show command output, use a separate `text` block.
- Include HTTP responses and OpenAPI from the golden files (§4.4).
- A language is required for every fence (C09).

### 6.5 Terms

- Write API names in monospace with the package name: `fastapi.Get`, `fastapi.NewHTTPException`, `schema.Union2`, `uvicorn.Main`. A method is `(*fastapi.App).Build` or `app.Build()`. A tag is `` `query:"q"` ``. If only the tag key is meant, write the `query` tag.
- The glossary (`site/docs/en/about/glossary.md`, P14-03) has a table in the following format, enclosed by `<!-- docscheck:glossary:begin -->` to `end`. docscheck (C10) reads the "Avoid" column.

  | Term | Meaning | FastAPI / Python | Avoid | Japanese |
  |---|---|---|---|---|
  | handler | Function registered on a route `func(ctx context.Context, in In) (Out, error)` | path operation function | path operation function, view function | ハンドラ |
  | path operation | A pair of a path and an HTTP method (an OpenAPI operation) | path operation | endpoint (except when it means the whole API) | パスオペレーション |
  | registration function | Function that registers a route, such as `fastapi.Get` | decorator | decorator | 登録関数 |
  | input struct | The `In` type of a handler | function parameters | | 入力 struct |
  | response model | The `Out` type of a handler | `response_model` | | レスポンスモデル |
  | struct tag | A field tag | `Query()`, `Path()`, `Field()` | | struct タグ |
  | provider | Function that builds a dependency (`fastapi.Provide`) | dependable | dependable | プロバイダ |
  | Go | Language name | | golang, GoLang | Go |
  | FastAPI Go | Name of this project (in running text) | | FastAPI-Go, Fastapi Go, fastapi-go (except the CLI and module names) | FastAPI Go |
  | struct | A data type | Pydantic model, dataclass | Pydantic model (outside comparisons) | struct |
  | goroutine | | coroutine, `async def` | coroutine | goroutine |

  The initial rows are as above. P14-03 writes the whole glossary (the Japanese column is used for unifying the Japanese translations in P14-29).

### 6.6 Links

- Within the site: point to `.md` with a path relative to the page (`../tutorial/body.md#run-it`). Do not use site absolute paths or `.html` (C03).
- API: pkg.go.dev (`https://pkg.go.dev/github.com/<owner>/fastapi-go#Get`; for subpackages, `…/fastapi-go/schema#Union2`). Add the link only to the main APIs when they first appear on a page.
- FastAPI: `https://fastapi.tiangolo.com/<path>/` (`{* @fastapi *}` outputs it automatically, so do not repeat it in the body).
- Internal documents: `https://github.com/<owner>/fastapi-go/blob/main/<path>` (§7). Add `(Japanese)` after the link text. C03 checks that the target exists in the repository.
- Make the link text name the destination (`here` is not allowed. C03).

### 6.7 Standard format of the "Differences from FastAPI" section

Place it at the **end** of matrix pages (except `index.md`), and of pages outside the matrix whose `Differences` column in Appendix A is not `—` (for example `learn/go-types.md`, `learn/concurrency.md`, `install.md`, `cli/index.md`, and `editor-support.md`) (C06). If a matrix page differs only in how it is written, write one item after `{* @fastapi *}` that states there is no difference in behavior. Do not put `{* @fastapi *}` on pages outside the matrix (because they have no row in compat.md).

```markdown
## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Declaring the body.** FastAPI reads a parameter typed as a Pydantic model. FastAPI Go reads the struct field tagged `body:""`.
* **Optional fields.** A field that accepts `None` in Python is a pointer (`*string`) in Go.
* **Large integers.** Go's `int` is 64-bit, so a path value such as `12345678901234567890` is a validation error (422), not a valid number.

See also: [Intentional differences – Parameters and body](../compatibility/differences.md#parameters-and-body).
```

- Each item is a short bold heading followed by 1 or 2 sentences. Write the differences in how code is written with Python (tags, types, returning `error`, goroutines) separately from the observable behavior differences (a summary of the relevant section of compat.md).
- If the status is "Compatible" and the difference is only in how code is written, the items may cover only the difference in writing. For "Not supported" and "Alternative", write the reason and the alternative in the first item.
- The last line links to the relevant section of `compatibility/differences.md` (P14-18 gives each section an id). Do not link directly to the internal `docs/compat.md` (for English readers. Link from `compatibility/` to the original).
- Write local comparisons in the body with a `/// fastapi` admonition. You may also repeat the key points in the final section.

### 6.8 Screenshots

- Target: the Swagger UI (`/docs`) and ReDoc (`/redoc`) screens. Do not use FastAPI's images. Generate them from your own example, so that the title, paths, and schemas shown match this project's example.
- Generation: following FastAPI's `scripts/playwright/`, `site/screenshots/<page>/imageNN.py` (Playwright, the `screenshots` group of uv; for development only) starts `go run ./examples/<x>` on a free port, takes the screenshot at a viewport of 960x1080 with the light theme, and saves it to `site/docs/en/img/<chapter>/<page>/imageNN.png`. Retake with `make docs-screenshots PAGE=<page>`. CI does not take screenshots (getting the browser is heavy, and the appearance changes with the version of Swagger UI from the CDN. Differences are checked in review).
- Size: width 960 px. Aim for 200 KB or less per image, with 300 KB as the limit (C12). The Japanese version uses the English images.
- Keep the number of images small (about these pages: `index.md`, `tutorial/first-steps.md`, `tutorial/body.md`, `tutorial/metadata.md`, `tutorial/security/first-steps.md`, and `how-to/configure-swagger-ui.md`). If an OpenAPI excerpt from the golden files is enough instead of an image, do not use an image.

### 6.9 DoD for each page

1. The page has a row in Appendix A, is in nav, and exists at `site/docs/en/<path>` (C04 and C05). `stub` is removed (C16).
2. One or two sentences right after the H1 state the purpose of the page.
3. All Go code is included from `examples/`, and the tests of the included examples pass (`make test`). All the examples listed in `Examples` in Appendix A are included (C07).
4. Output (HTTP and OpenAPI) is included from the golden files (§4.4).
5. Every fact (signatures, default values, behavior) is backed by the sources listed in `Facts` in Appendix A (`api.md`, godoc, `compat.md`, `examples/`). Facts that are missing are not guessed. They are reported in `followups`.
6. The "Differences from FastAPI" section follows the format in §6.7 (C06).
7. `docscheck -strict` reports 0 findings for the page, and `make docs` passes with `--strict`.
8. Review checks the example, godoc, and compat against the page, the naturalness of the English, and the consistency of terms. Security descriptions (P14-08 and others) are checked in particular.

---

## 7. Relationship between contributor documents and internal documents (entry point for P14-19)

- Principle (D-071, item 3 in §2 of `doc-structure.md`): **Do not copy internal documents to the public site.** A public page is an English summary, with a link to the GitHub blob URL of the original (Japanese). Only content that is generated mechanically from the source of truth is copied to the site (`@matrix` and `@fastapi` in §4.5, and the spans of benchmarks and CHANGELOG).
- Do not render internal documents on the site (no copies, symlinks, or includes into `site/docs/`). The documents in the repository are already public on GitHub, so links are enough.
- Premise: **the repository is public** (a condition for using GitHub Pages for free, and private vulnerability reporting is also a feature of public repositories. Check it in §10.1).

| Internal document | Handling on the public site | Main link sources (Appendix A) |
|---|---|---|
| `CLAUDE.md` | Linked as the source of the rules. The coding style and dependency policy are summarized in English | `contributing/coding-style.md`, `contributing/dependency-policy.md`, `contributing/ai-development.md` |
| `docs/design/architecture.md`, `layout.md` | Summarized in English, with diagrams (mermaid) redrawn and linked | `contributing/architecture/*`, `contributing/repository-layout.md` |
| `docs/design/api.md` | The source of truth for the public API. Facts for users are written on each page and in `reference/`, and are not linked as evidence (users read godoc). Linked for contributors | `contributing/adding/public-api.md` |
| `docs/design/graphql.md`, `grpc.md`, `union.md` | For users, explained in each chapter (the source of the facts). The original design text is linked for contributors | `contributing/architecture/*` |
| `docs/design/doc-structure.md`, this document | The writing procedure is summarized in English and linked to the original | `contributing/writing-docs.md` |
| `docs/compat.md` | `compatibility/differences.md` summarizes it in English (with an id for each section), and `compatibility/matrix.md` is generated. Linked to the original | `compatibility/*`, `contributing/testing/compat.md` |
| `docs/reference/*.md` | Linked only, as research notes on the reference implementation (Japanese) | `contributing/testing/compat.md` |
| `docs/benchmarks.md` | The spans with the numbers are included (§4.5), and the steps to reproduce are linked to the original | `about/benchmarks.md`, `contributing/testing/benchmarks.md` |
| `docs/harness/*.md` | The development workflow (sub-agents, hooks, the reporting contract) is summarized in English on one page and linked to the original | `contributing/ai-development.md` |
| `PLAN.md`, `docs/plan/*` | Not summarized. Linked only, as the roadmap and the decision log (ADR) | `contributing/index.md`, `contributing/adding/decisions.md`, `about/history-design-future.md` |
| The root `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, and `CHANGELOG.md` | Written by P14-25. `CONTRIBUTING.md` leads readers to `contributing/` on the site. `release-notes.md` includes the span of `CHANGELOG.md` | — |

- For the link format, see §6.6 (`https://github.com/<owner>/fastapi-go/blob/main/<path>` + `(Japanese)`). Link to the `main` branch. (A link to a release tag would not show later fixes to the documents.)
- Decided in P14-19 (not decided in this document): the heading structure of each page under `contributing/`; the content of the public files at the root (whether to generate the README from `index.md`; `docsmacro readme` in §4.6 is to be prepared); the Issue and PR templates; the choice of the code of conduct (such as the Contributor Covenant); and content equivalent to `management.md`.

---

## 8. Proposed changes to tasks

The orchestrator applies these to `docs/plan/tasks-P14.md` and others (this document does not edit them). New IDs are the next numbers at the end of P14 (P14-30 and up).

### 8.1 Changes to existing tasks

| Task | Change |
|---|---|
| P14-02 | Align the content with this document: the structure of `site/` (§3.1); `site/pyproject.toml` and `uv.lock` (§3.2); `site/mkdocs.yml` (§3.3. The nav lists all pages in the order of Appendix A); stubs for all pages (only the front matter `stub: true` and an H1); the templates of `site/i18n/`, `site/overrides/main.html`, and `css/custom.css`; `tools/docsmacro` (stage, langs, show, and stamp in §4.6) and `tools/internal/docsfmt`; Make targets (§3.4); `docs.yml` (§3.5. Deploy is disabled); and `site/build/` in `.gitignore`. **`tools/docscheck` is split into the new P14-30** (because P14-02 would exceed L). DoD: the template site builds in English (`make docs`), and the expansion of the `docsmacro` directives (§4.1 to §4.5) has tests (normal and error cases, golden files) |
| P14-03 | Add P14-30 to deps (because C10 reads the glossary table). State in the content: "write up §6 as `contributing/writing-docs.md`" and "the glossary table format is §6.5" |
| P14-04 | Add P14-03 and P14-31 to deps. `install.md` replaces FastAPI's `virtual-environments.md`. `quickstart.md` includes `examples/quickstart` (P14-31). Whether the README is generated from `index.md` follows the decision in P14-19 |
| P14-05 | Add P14-03 and P14-31 to deps (include `examples/learn-*`) |
| P14-06 | Add `tutorial/index.md` (T26) to the content. For `schema-extra-example` (T41), add P14-32 to deps (there is no example yet). The deps of each page are as in the `Depends` column of Appendix A |
| P14-08 | Add `tutorial/security/index.md` (T44) to the content |
| P14-09 | Include the debug mode (P12-04) in `debugging`, and add P12-04 to deps (moved from P14-16). The examples for `testing` and `debugging` come from the change in P12-05 (below) |
| P14-10 | Add `advanced/index.md` (A10) to the content. For `additional-responses`, `openapi-callbacks`, `openapi-webhooks`, `path-operation-advanced-configuration`, and `advanced-python-types`, add P14-32 to deps |
| P14-11 | **Remove `opentelemetry`** (move it to P14-16, because only P14-16 has P12-01 in deps). Add `advanced/security/index.md` (A24) to the content. `settings` depends on `examples/settings` (P7-12 or P14-32) |
| P14-12 | Add `how-to/index.md` (H09) to the content. For `testing-database` (H12), deps is P14-32. For `separate-openapi-schemas` (H11), deps is P4-06 |
| P14-13 | Align the content with Appendix A.5 (12 pages, including the Go-specific `server-settings`, `logging`, `limits-and-timeouts`, and `graceful-shutdown`) |
| P14-16 | **Add `advanced/opentelemetry.md` (A16)**, and remove "debug mode" (move it to P14-09). State `editor-support.md` explicitly |
| P14-17 | Change the DoD from "mechanical check from `tools/facadegen/surface.txt`" to "mechanical check from `tools/facadegen/api.txt` and the exported identifiers of the public subpackages (C14)". (`surface.txt` is the exported surface of the implementation packages under `core/...`, and the names for users are in the root `api.txt`) |
| P14-18 | Change the path of the public compatibility chapter from `compat/` to `compatibility/`. `matrix.md` is generated with `{* @matrix *}`. The numbers in `about/benchmarks.md` are included from the span in `docs/benchmarks.md` (§4.5) |
| P14-19 | Start from §7 of this document and Appendix A.10. Decide whether to generate the README, and the copyright notice in the footer (§3.7) |
| P14-25 | If the README is generated from `index.md`, use `docsmacro readme` and C18 (so that example code is not written by hand). Put span markers for `release-notes.md` in `CHANGELOG.md` |
| P14-27 | In addition to `docs-smoke`, confirm that `docscheck -release` passes |
| P14-28 | Add "the repository is public" to the premises. Steps: set the Pages source to GitHub Actions (ask the user), a commit that removes `&& false` from `docs.yml`, and `docscheck -release` |
| P14-29 | The steps in §2.7 (`languages.tsv`, `nav.tsv`, `strings.tsv`, and notices, overriding hreflang and noindex, and `contributing/translations.md`) |
| P12-05 | Change agent from `impl` to `docs`, and make the deliverables `examples/testing`, `examples/debugging`, and `examples/async-tests` (with tests and markers). P14-09 and P14-11 write the text (change the DoD "the documentation is published" to "the example and its tests exist") |
| P5-09 | State `additional-status-codes` and `response-directly` (within the scope of P5-08) as pages to port (they already exist in the work so far). For the golden files placed in `examples/_compat`, when they are merged into compat, also fix the paths in `{* … *}` (C01 of docscheck detects them) |
| P4-06 | Add `examples/separate-openapi-schemas` to the DoD |
| P6-06 | State `security-oauth2-scopes` and `authentication-error-status-code` as examples to port |
| P7-12 | State the example directory names (`static-files`, `templates`, `using-request-directly`, `wsgi`, and `custom-request-and-route`. For the proxy headers part of `behind-a-proxy`, use `examples/proxy-headers`, which already exists. `general` is text only). Also add the examples for `frontend` (P7-08) and `settings` (P7-11) |
| P9-06 | Add `examples/websockets` and `examples/testing-websockets` |
| P12-01 | Add `examples/opentelemetry` |
| P11-09 and others | For the gRPC chapter, prepare a standard-mode example (protoc) and a code-first example (`examples/grpc-*`) somewhere in P11 (assign them in the design of P11-01) |
| P13-01 | Make the results table in `docs/benchmarks.md` a span marked `<!--docs:start results-->`, and make it a table that does not depend on language (§4.5) |

### 8.2 Proposed new tasks

| Proposed ID | Content | deps | agent | Size |
|---|---|---|---|---|
| P14-30 | `tools/docscheck` (C01 to C17 in §5. C18 is P14-25). Shares `tools/internal/docsfmt` with P14-02. Adds `docs-check` to `make verify` and `ci.yml`. DoD: normal and error tests for each check, and fuzz for the parsers | P14-02 | impl | M |
| P14-31 | Examples for the top page, Quick Start, and the Go basics: `examples/quickstart` (the `/` and `/items/{item_id}` that correspond to the example on FastAPI's index), `examples/learn-go-types` (struct tags, pointers and `Opt[T]`, and handlers with generics), and `examples/learn-concurrency` (ctx cancellation, BackgroundTasks, and opt-in `ParallelDependencies`). With tests and markers | P14-01 | impl | S |
| P14-32 | Examples and golden files for matrix pages that have no owner: `schema-extra-example` (T41), `additional-responses` (A01), `openapi-callbacks` (A14), `openapi-webhooks` (A15), `path-operation-advanced-configuration` (A17), `advanced-types` (A04. `Opt[T]`, `schema.UnionN`, `schema.Enum`, and custom types), and `testing-database` (H12). Compare with the compat golden files where possible | P4-07, P3-10 | test | M |
| P14-33 | Evaluate the move to Zensical (§3.8): compatibility of `INHERIT`, `extra.alternate`, and pymdownx, builds per language, and Japanese search. If it moves, confirm with the user and then write the steps. Do this before the EOL of mkdocs-material (2027-05-05) | P14-28 | design | S |

Optional (low priority):

- Rename `examples/events` to `examples/lifespan`, and `examples/testing-events` to `examples/testing-lifespan`. (FastAPI redirects `advanced/events.md` to `advanced/lifespan.md`. Appendix A uses the current names.)
- Let the `main()` of an example choose a variant. (Currently `tutorials["004"]` is fixed. The "Run it" section of a page cannot guide readers to a variant other than `go run ./examples/body`.) The approach is decided by impl (it must not conflict with the flags of `uvicorn.Main`).

### 8.3 Documents the orchestrator applies

- `CLAUDE.md` §4.2 (`site/`, `tools/docsmacro`, `tools/docscheck`, `tools/internal/docsfmt`), the commands in §11 (`make docs`, `docs-serve`, `docs-check`), and the dependency policy table in §12 (`tools/docsmacro` and `tools/docscheck` use only the standard library. Python in `site/` is for development only).
- Add this document to §1.2 and §3 of `docs/README.md` and to `docs/design/README.md`.

---

## 9. Proposed additions to the decision log

| Proposed ID | Decision | Rationale / notes |
|---|---|---|
| D-076 | The structure of the public site is as in §1 and Appendix A of `docs/design/public-docs.md`. The 99 pages of the compatibility matrix are placed at the same relative paths as in FastAPI (for a Python-specific topic, either use an "Alternative" at the same path or write the reason it is "Not supported"). No Go-specific pages are added to the FastAPI chapters. The Go-specific chapters (graphql, grpc, cli) come after the advanced guide, and migration and compatibility (`migration/`, `compatibility/`) are tabs after the reference. For FastAPI pages outside the matrix, see the table in §1.4. When pages are added or moved, first fix Appendix A, and `docscheck` checks that nav, Appendix A, and compat.md §3 match | A page can be reached from its FastAPI URL, and the coverage of the matrix can be checked mechanically by the existence of paths. No redirect plugin is needed |
| D-077 | Multiple languages are built per language (the same method as FastAPI's `scripts/docs.py`), and mkdocs-static-i18n is not used. `tools/docsmacro` does the staging. It copies the English, overwrites it with the translations, adds a notice and `noindex` to untranslated pages (they stay in English), and adds a notice to outdated translations (a mismatch of `source_hash`). Switching languages uses `extra.alternate` and Stay on page in mkdocs-material. The English h2 to h4 headings have explicit ids, and the Japanese version uses the same ids. Search uses an index per language (for Japanese, `lang: [ja, en]`). The sync of translations is checked by matching structure and hashes. Japanese is enabled in P14-29 | mkdocs-material recommends a project per language, and FastAPI runs with the same method. static-i18n cannot tell fallback pages apart and cannot show a banner, and Zensical does not run this plugin |
| D-078 | Build tools: `site/` (§3.1); a Python environment for development only, `site/pyproject.toml` + `uv.lock` (mkdocs==1.6.1, mkdocs-material==9.8.2, Python 3.11 or later, and `exclude-newer` to exclude versions newer than 14 days before the date of the lock); plugins are only the built-in search; two layers of settings, base settings and per-language settings (MkDocs `INHERIT`); `tools/docsmacro` and `tools/docscheck` (standard library only); and `make docs`, `docs-serve`, `docs-check`, `docs-lock`, `docs-screenshots`. `docs-check` is added to `make verify` and `ci.yml`, and builds that use Python are separated into `docs.yml`. Deployment to GitHub Pages happens on a push to main, and is disabled until P14-28 (`&& false` in the workflow). Until v1.0 there is only one version of the site (`mike` is not used) | Python is not brought into Go verification (`make verify`). Pinning versions is enforced mechanically by uv, using the rule "stable versions at least 2 weeks old" |
| D-079 | Code is included with `{* <repo-relative path> region[...] hl[...] title["..."] *}` (§4.1). The span is selected by the markers `//docs:start <name>` and `//docs:end <name>` (the form of Go directives). Line-number `ln[...]` is not used. `hl` uses line numbers inside the fragment. Output is included from `responses.json` in `compat/testdata/golden/` (`case`; the request comes from `scenario.json`; `skip` is not allowed) and from `openapi.json` (`path`; anything that overlaps `known_openapi_diffs` is not allowed). The status lines of the "Differences from FastAPI" section (`@fastapi`) and the compatibility matrix table (`@matrix`) are generated from compat.md §3. Expansion is done by Go preprocessing (`tools/docsmacro`), and mkdocs-macros is not used. Hand-written `go` blocks are allowed only in the places on the allow list | The markers do not appear in godoc. gofmt moves them out of the doc comment, and lint does not flag them (confirmed in the spike). Generating the status from the source of truth prevents mismatches |
| D-080 | The writing conventions are as in §6 (English style, Title Case for H1 and sentence case for h2 to h4, explicit ids, pymdownx.blocks admonitions and the custom `fastapi` type, the standard format of the "Differences from FastAPI" section and `{* @fastapi *}`, the glossary table format and forbidden terms, no emoji, no copying of FastAPI text or code, screenshots generated from your own example with Playwright at 300 KB or less, and the DoD for each page) | The source data for the write-up in P14-03 and for C08 to C13 of `docscheck` |
| D-081 | Internal documents are not copied or rendered on the public site. They are linked with an English summary and a GitHub blob URL (`main`) (the table in §7). Only content that is generated mechanically from the source of truth is copied to the site. The repository is assumed to be public | "One place for the source of truth" (D-071, `doc-structure.md`). C03 checks that link targets exist |
| D-082 | Given the EOL of mkdocs-material (2027-05-05), the site is built within what is compatible with Zensical (only the search plugin, inclusion and multiple languages are done by Go preprocessing, and theme overrides are kept to a minimum). The move is evaluated in P14-33 before the EOL (if the generator changes, confirm with the user) | mkdocs-material entered maintenance mode in 9.7.0, and the CLI in 9.8.0 points to the EOL and Zensical. FastAPI has already moved to Zensical |

---

## 10. Open items and risks

### 10.1 Items that need the user's confirmation (decisions_needed)

1. **EOL of mkdocs-material**: As in D-072, build with mkdocs-material 9.8, and evaluate the move to Zensical in P14-33, before the EOL (2027-05-05) (recommended). The alternative is to build with Zensical from the start, as FastAPI does. However, the 0.0.x line changes its config keys quickly.
2. **Making the repository public**: the site links to internal documents with GitHub blob URLs (D-081). GitHub Pages (free) and private vulnerability reporting assume a public repository. Is it acceptable to assume the repository will be public by P14-28?
3. **Copyright notice in the footer**: Is this acceptable: "Copyright © 2026 FastAPI Go contributors · Licensed under Apache-2.0 · FastAPI Go is an independent project and is not affiliated with FastAPI." (the copyright holder notice, and a clear statement that it is not related to FastAPI)?

### 10.2 Risks (proposed additions to risks.md)

| Proposed ID | Risk | Impact | Mitigation |
|---|---|---|---|
| R-xx | After the EOL of mkdocs-material (2027-05-05), no security fixes are released. | Because the site is static, the impact at run time is small, but vulnerabilities in build dependencies (such as Jinja2 and Pygments) remain. | Keep Zensical compatibility under the constraints of §3.8, and evaluate the move in P14-33. |
| R-xx | The writer (Haiku) fills in facts by guessing, or the text does not match the example. | An incorrect API description is published. | Fix the sources of facts in Appendix A, and only include code and output. Check with docscheck and review (P14-26). |
| R-xx | Pages whose features were implemented late (status "Not started") remain at v0.1.0. | The coverage of the compatibility matrix (DoD) cannot be met. | Detect them with `docscheck -release`, and have P13-04 decide "Alternative" or "Not supported (with a reason)". Publish pages with the reason written. |
| R-xx | The variants of an example are packed into one `main.go`, so the "Run it" section of a page can run only the default variant. | Readers cannot try it locally. | Use the optional task in §8.2 (choosing a variant), or guide readers to check with `go test` on the page. |

---

## Appendix A. Page design (read by `docscheck`)

### A.0 Format

- Enclose the table in each section with `<!-- docscheck:pages:begin -->` and `<!-- docscheck:pages:end -->`. `docscheck` (C05 to C07) reads all the enclosed tables. Do not use `|` inside a table (separate with `;` and `,`).
- Columns (do not change the heading text):

| Column | Content | Mechanical check |
|---|---|---|
| ID | For matrix pages, the number in compat.md §3 (`T01` to `T51` = tutorial, `A01` to `A36` = advanced, `H01` to `H12` = how-to). For other pages, `<2 letters>-<2 digits>` (`ST` Introduction, `LN` Go basics, `GQ` GraphQL, `GR` gRPC, `CL` CLI and tools, `DP` Deployment, `RF` Reference, `MG` Migration, `CP` Compatibility, `AB` About, `CT` Contributors) | Unique. An ID of a matrix page has the same path as the row in compat.md §3 |
| Path | Path relative to `site/docs/en/`. Sorted in nav order | Matches the set of pages in nav (C05) |
| FastAPI | For matrix pages, the same value as the ID. For a FastAPI page outside the matrix that is replaced, its path (§1.4). For Go-specific pages, `—` | Matches the matrix ID (C05) |
| Examples | Directories of the examples to include (separated by `, `). For an example that does not exist yet, write the task in `Depends` that creates it. If none, `—` | A page that is not a stub includes every example listed (C07) |
| Facts | Sources of facts (a section of `api.md`, a godoc identifier; for `compat`, a section of `docs/compat.md`; for `D-xxx`, the decision log) | — |
| Differences | The key points for the "Differences from FastAPI" section. On a page outside the matrix with `—`, no section is placed | Outside the matrix, the section is required unless the value is `—` (C06) |
| Depends | Implementation and test tasks that are prerequisites (write up after they are done) | — |
| Task | The P14 task that writes the page | Starts with `P14-` |

### A.1 Introduction and Go basics

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| ST-01 | index.md | index.md | examples/quickstart | architecture.md §1 (purpose and definition of success); api.md §3, §2.5 (`uvicorn.Main`), §8.4 (`/docs` and `/redoc`); the role of the README (P14-25) | Registration functions instead of decorators; `go get` alone brings in all dependencies (the core uses only the standard library); a single binary; performance claims use only the numbers in `docs/benchmarks.md` | P14-31 | P14-04 |
| ST-02 | features.md | features.md | — | architecture.md §1, §7; api.md §1 (spike verification), §5, §8.3; graphql.md and grpc.md (initial design. Write only what is implemented) | "Just Modern Python" → types, generics, and struct tags; the counterparts of Starlette and Pydantic features (`internal/routing`, `schema`); goroutine parallelism is opt-in | P14-31 | P14-04 |
| ST-03 | install.md | virtual-environments.md | — | `go.mod` (`go 1.25`, module path); CLAUDE.md §12 (Go version, dependency policy); api.md §2 | Go modules (`go mod init`, `go get`) instead of venv and pip; no extra dependencies (only the extension packages `graphql`, `grpcx`, and `telemetry` have external dependencies) | — | P14-04 |
| ST-04 | quickstart.md | — | examples/quickstart | api.md §3, §2.5, §2.4 (`fastapitest.New`), §10 | — | P14-31 | P14-04 |
| ST-05 | learn/index.md | learn/index.md | — | The nav in §1.3 of this document | — | — | P14-04 |
| LN-01 | learn/go-types.md | python-types.md | examples/learn-go-types | api.md §1.1 to §1.4, §2.2 (`Opt[T]`), §4.1 to §4.2; architecture.md §6 | Type hints and `Annotated` → struct tags and generics; `X or None` → a pointer or `Opt[T]`; `BaseModel` → struct | P14-31 | P14-05 |
| LN-02 | learn/concurrency.md | async.md | examples/learn-concurrency | architecture.md §7; api.md §5.2.6 (`ParallelDependencies`), §6 (Background), §9; D-043, D-066 | There is no distinction between `async def` and `def` (a goroutine per request); no threadpool is needed; dependencies run one after another in declaration order by default, and parallel execution is opt-in; cancellation uses `context.Context` | P14-31 | P14-05 |
| LN-03 | learn/python-to-go.md | — | — | architecture.md §6 (mapping table); api.md Appendix A | — (the whole page is a mapping table) | — | P14-05 |
<!-- docscheck:pages:end -->

### A.2 Tutorial (51 pages, in the order of FastAPI's nav)

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| T26 | tutorial/index.md | T26 | — | api.md §2.5 (`uvicorn.Main`); how to run the examples (`go run ./examples/<page>`) | `pip install "fastapi[standard]"` → `go get`; `fastapi dev` → `go run` (for the CLI, see `cli/`) | P2-15 | P14-06 |
| T21 | tutorial/first-steps.md | T21 | examples/first-steps | api.md §3, §2.5, §8.4; godoc `fastapi.New`, `fastapi.Get`, `uvicorn.Main`; compat §4.46 | Decorator → `fastapi.Get(app, path, h)`; a handler is `func(ctx, In) (Out, error)`; `/docs`, `/redoc`, and `/openapi.json` are the same | P2-15 | P14-06 |
| T31 | tutorial/path-params.md | T31 | examples/path-params | api.md §4.1 (`path`), §4.5, §2.2 (`schema.Enum`); compat §4.9, §4.22, §3.1 No.31 notes | Types are tags and Go types; `int` is 64-bit, so a huge integer gives 422; `Enum` → `schema.Enum`; `{file_path:path}` is the same | P2-15 | P14-06 |
| T34 | tutorial/query-params.md | T34 | examples/query-params | api.md §4.1 (`query`), §4.2 (`default`, `required`), §4.5; compat §4.22 | An optional value is a pointer or `Opt[T]`; the default value is the `default` tag; the bool conversion rules are the same | P2-15 | P14-06 |
| T07 | tutorial/body.md | T07 | examples/body | api.md §4.1 (`body`), §4.5; compat §4.5, §4.22 | A Pydantic model argument → a struct field with `body:""`; a field that accepts `None` is a pointer | P2-15 | P14-06 |
| T33 | tutorial/query-params-str-validations.md | T33 | examples/query-params-str-validations | api.md §4.2; compat §4.8, §4.20 | `Query(max_length=...)` → constraint tags; `pattern` is RE2; a list query is `[]string`; the random selection in tutorial015 is not reproduced | P2-15 | P14-06 |
| T30 | tutorial/path-params-numeric-validations.md | T30 | examples/path-params-numeric-validations | api.md §4.2 (`ge`, `gt`, `le`, `lt`); compat §4.20 | The argument ordering trick (`*`) is not needed | P2-15 | P14-06 |
| T32 | tutorial/query-param-models.md | T32 | examples/query-param-models | api.md §4.1, §4.3 (forbidding extra); compat §4.22, §3.1 No.32 notes | The model receives a struct with `query:""`; `date` is implemented as a string (P1-22. `Set`, `Date`, `TimeOfDay`, `Email`, `HTTPURL`) | P2-15, P1-22 | P14-06 |
| T04 | tutorial/body-multiple-params.md | T04 | examples/body-multiple-params | api.md §4.1 (`body:"name,embed"`), §4.5 | `Body(embed=True)` → `embed`; a body with a single value | P2-15 | P14-06 |
| T03 | tutorial/body-fields.md | T03 | examples/body-fields | api.md §4.2 | `Field()` → tags (such as `description` and `gt`) | P2-15 | P14-06 |
| T05 | tutorial/body-nested-models.md | T05 | examples/body-nested-models | api.md §2.2, §4.2; compat §3.1 No.5 notes | `set[str]` → `[]string` (no `uniqueItems`); `HttpUrl` → `url.URL` is implemented (P1-22. `Set`, `Date`, `TimeOfDay`, `Email`, `HTTPURL`) | P2-15, P1-22 | P14-06 |
| T41 | tutorial/schema-extra-example.md | T41 | examples/schema-extra-example | api.md §4.2 (`example`, `examples`), §8.3 (`ParameterExamples`, `BodyExamples`); D-074 | `json_schema_extra` and `Field(examples=...)` → tags; `openapi_examples` → an option (there is no tag) | P14-32 | P14-06 |
| T19 | tutorial/extra-data-types.md | T19 | examples/extra-data-types | api.md §2.2; compat §3.1 No.19 notes | A mapping table for `UUID`, `datetime`, `timedelta`, and so on; a time-only `time` is approximate (P1-22); a known difference in the position of `format` (P2-27) | P2-15, P1-22, P2-27 | P14-06 |
| T09 | tutorial/cookie-params.md | T09 | examples/cookie-params | api.md §4.1 (`cookie`) | `Cookie()` → `cookie:"name"` | P2-15 | P14-06 |
| T25 | tutorial/header-params.md | T25 | examples/header-params | api.md §4.1 (`header`); compat §4.8, §4.10 | `_` → `-` only for names derived from field names; duplicate headers are `[]string`; the order of `Headers` | P2-15 | P14-06 |
| T08 | tutorial/cookie-param-models.md | T08 | examples/cookie-param-models | api.md §4.1, §4.3 | Receives a struct with `cookie:""` | P2-15 | P14-06 |
| T24 | tutorial/header-param-models.md | T24 | examples/header-param-models | api.md §4.1, §4.3; compat §4.8, §3.1 No.24 notes | The order of `extra_forbidden` errors differs (net/http does not keep the order in which headers arrive) | P2-15, P2-27 | P14-06 |
| T39 | tutorial/response-model.md | T39 | examples/response-model | api.md §3, §6, §8.2 (`ResponseModel[T]`, `ResponseModelExclude…`); compat §3.1 No.39 notes | `response_model` and the return annotation → the `Out` type; validation of `EmailStr` is implemented (P1-22. `Set`, `Date`, `TimeOfDay`, `Email`, `HTTPURL`) | P2-15, P1-22 | P14-06 |
| T20 | tutorial/extra-models.md | T20 | examples/extra-models | api.md §2.2 (`schema.Union2`...), §6; compat §4.19; D-073 | `Union` → `schema.UnionN`; model inheritance → struct embedding; tutorial003 (a union response model) is P1-19 | P2-15, P1-19 | P14-06 |
| T40 | tutorial/response-status-code.md | T40 | examples/response-status-code | api.md §6 (priority of status), §8.2 (`Status`) | `status_code=` → `fastapi.Status(...)`; `fastapi.status` → `http.StatusXxx` in `net/http` | P2-15 | P14-06 |
| T38 | tutorial/request-forms.md | T38 | examples/request-forms | api.md §4.1 (`form`), §4.5; compat §4.6, §4.29 | `Form()` → `form:"name"`; python-multipart is not needed (our own implementation, matched to python-multipart 0.0.37) | P5-09 | P14-06 |
| T36 | tutorial/request-form-models.md | T36 | examples/request-form-models | api.md §4.1, §4.3; compat §4.29 | Receives a struct with `form:""` | P5-09 | P14-06 |
| T35 | tutorial/request-files.md | T35 | examples/request-files | api.md §2.1 (`UploadFile`), §4.1 (`file`), §8.2 (`SafeLimits`); compat §4.6, §4.10, §4.29; D-069, D-073 | `UploadFile` → `*fastapi.UploadFile` (a temporary file once it exceeds 1 MiB); `Size` is the actual size; the default limit is unlimited, as in FastAPI, and `fastapi.SafeLimits()` is recommended | P5-09, P5-11 | P14-06 |
| T37 | tutorial/request-forms-and-files.md | T37 | examples/request-forms-and-files | api.md §4.1; compat §4.29 | — | P5-09 | P14-06 |
| T23 | tutorial/handling-errors.md | T23 | examples/handling-errors | api.md §7; compat §4.30 | `raise HTTPException` → `return ..., fastapi.NewHTTPException(...)`; `@app.exception_handler` → `fastapi.ExceptionHandler[E]` | P2-15 | P14-06 |
| T29 | tutorial/path-operation-configuration.md | T29 | examples/path-operation-configuration | api.md §8.2 (`Tags`, `Summary`, `Description`, `Deprecated`, `ResponseDescription`); compat §3.1 No.29 notes | Decorator arguments → options; there is no docstring, so use `Description(...)`; `set` is approximate | P2-15, P1-22 | P14-06 |
| T18 | tutorial/encoder.md | T18 | examples/encoder | api.md §2.2 (`schema.JSONable`); godoc `fastapi.JSONableEncoder`; compat §4.5 | The return value is a map, which has no key order | P2-15 | P14-06 |
| T06 | tutorial/body-updates.md | T06 | examples/body-updates | api.md §2.2, §4.2 (`Opt[T]`); godoc `fastapi.ApplyPatch`, `fastapi.FieldsSet`; compat §4.39; D-068, D-074 | `model_dump(exclude_unset=True)` → `Opt[T]` and `fastapi.ApplyPatch`; a missing id returns 500, the same as a Python `KeyError` | P2-15 | P14-06 |
| T16 | tutorial/dependencies/index.md | T16 | examples/dependencies-index | api.md §5.1, §5.2; compat §4.24, §4.28 | `Depends(f)` → `fastapi.Provide` and `depends:""`; dependencies are identified by type | P3-10 | P14-07 |
| T12 | tutorial/dependencies/classes-as-dependencies.md | T12 | examples/dependencies-classes-as-dependencies | api.md §5.1 (struct dependencies) | Class → struct dependency | P3-10 | P14-07 |
| T17 | tutorial/dependencies/sub-dependencies.md | T17 | examples/dependencies-sub-dependencies | api.md §5.2 (cache, `nocache`); compat §4.28 | The counterpart of `use_cache=False` | P3-10 | P14-07 |
| T13 | tutorial/dependencies/dependencies-in-path-operation-decorators.md | T13 | examples/dependencies-in-path-operation-decorators | api.md §5.3, §8.2 (`Dependencies`) | `dependencies=[Depends(...)]` → `fastapi.Dependencies(fastapi.Dep[T]())` | P3-10 | P14-07 |
| T15 | tutorial/dependencies/global-dependencies.md | T15 | examples/dependencies-global-dependencies | api.md §5.3, §8.2 | `Dependencies` for the whole app | P3-10 | P14-07 |
| T14 | tutorial/dependencies/dependencies-with-yield.md | T14 | examples/dependencies-with-yield | api.md §5.2.3 to §5.2.5; compat §4.35, §4.47; D-066, D-070 | `yield` → `Cleanup` (receives success or failure as an `error`); scopes (function, request, lifespan); `max_concurrency` → `ProvideMaxConcurrency` and `DepMaxConcurrency` | P3-10 | P14-07 |
| T44 | tutorial/security/index.md | T44 | — | api.md §2.3, §5.4; compat §4.34 | — | P6-06 | P14-08 |
| T42 | tutorial/security/first-steps.md | T42 | examples/security-first-steps | api.md §2.3 (`security.OAuth2PasswordBearer`), §5.4; compat §4.44 | The scheme is a value from the `security` package; `Validate` checks the configuration | P6-06 | P14-08 |
| T43 | tutorial/security/get-current-user.md | T43 | examples/security-get-current-user | api.md §5.4 | — | P6-06 | P14-08 |
| T46 | tutorial/security/simple-oauth2.md | T46 | examples/security-simple-oauth2 | api.md §2.3 (`OAuth2PasswordRequestForm`, masking of secrets); compat §4.44, §4.45 | Compare credentials with `crypto/subtle.ConstantTimeCompare` (watch out for the empty-string pitfall); do not log secrets | P6-06, P6-07 | P14-08 |
| T45 | tutorial/security/oauth2-jwt.md | T45 | examples/security-oauth2-jwt | api.md §2.3; compat §3.1 No.45 notes | JWT and password hashing are implemented in the example (`jwt.go`, `hash.go`); use a library in production | P6-06 | P14-08 |
| T28 | tutorial/middleware.md | T28 | examples/middleware | api.md §9 (`Middleware`, `HTTPMiddleware`); compat §4.41; D-069 | `@app.middleware("http")` → `fastapi.HTTPMiddleware`; any `func(http.Handler) http.Handler`; middleware added later is outer | P7-12 | P14-09 |
| T10 | tutorial/cors.md | T10 | examples/cors | api.md §9; compat §4.48; godoc `middleware.CORS` | — | P7-12 | P14-09 |
| T48 | tutorial/sql-databases.md | T48 | examples/sql-databases | api.md §5.2.3, §5.2.4; compat §4.47 | SQLModel → `database/sql`; the connection pool is a dependency with lifespan scope; the example has its own `go.mod` | P12-06 | P14-09 |
| T02 | tutorial/bigger-applications.md | T02 | examples/bigger-applications | api.md §3, Appendix A.6 (`APIRouter`, `IncludeRouter`); compat §4.16 | Module → Go package; `include_router` → `IncludeRouter` | P2-15 | P14-09 |
| T50 | tutorial/stream-json-lines.md | T50 | examples/stream-json-lines | api.md §6 (`iter.Seq[T]`, `iter.Seq2[T, error]`) | Generator → `iter.Seq`; backpressure is the producer goroutine | P5-05, P5-09 | P14-09 |
| T47 | tutorial/server-sent-events.md | T47 | examples/server-sent-events | api.md §6 (`EventSourceResponse`) | Implementation of keepalive and backpressure | P5-06, P5-09 | P14-09 |
| T01 | tutorial/background-tasks.md | T01 | examples/background-tasks | api.md §6 (Background), §9; D-043 | Runs one after another in a tracked goroutine after the response; ctx is detached from the request; waits at shutdown | P5-07, P5-09 | P14-09 |
| T27 | tutorial/metadata.md | T27 | examples/metadata | api.md §8.2 (`Title`, `Version`, `DocsURL`, and others), §8.4 | — | P2-15 | P14-09 |
| T22 | tutorial/frontend.md | T22 | examples/frontend | The output of P7-08 (`Frontend`) | `app.frontend()` → `Frontend` | P7-08, P7-12 | P14-09 |
| T49 | tutorial/static-files.md | T49 | examples/static-files | compat §4.15; godoc `staticfiles` | Can serve an `embed.FS` | P7-12 | P14-09 |
| T51 | tutorial/testing.md | T51 | examples/testing | api.md §2.4, §10; compat §4.36; D-064 | `TestClient` → `fastapitest.New(t, app)`; `pytest` → `go test`; lifespan runs by default | P12-05 | P14-09 |
| T11 | tutorial/debugging.md | T11 | examples/debugging | api.md §7 (debug tracebacks); the output of P12-04 and P12-05 | Editor debugger → Delve; debug mode tracebacks and route list | P12-04, P12-05 | P14-09 |
<!-- docscheck:pages:end -->

### A.3 Advanced guide (36 pages, in the order of FastAPI's nav)

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| A10 | advanced/index.md | A10 | — | §1.3 of this document | — | — | P14-10 |
| A27 | advanced/stream-data.md | A27 | examples/stream-data | api.md §6 (`StreamingResponse`) | — | P5-03, P5-09 | P14-10 |
| A17 | advanced/path-operation-advanced-configuration.md | A17 | examples/path-operation-advanced-configuration | api.md §8.2 (`OperationID`, `IncludeInSchema`, `OpenAPIExtra`, `GenerateUniqueID`), §8.3 | `openapi_extra` → `OpenAPIExtra` (deep merge); derivation of operationId | P14-32 | P14-10 |
| A02 | advanced/additional-status-codes.md | A02 | examples/additional-status-codes | api.md §6 | Returning `JSONResponse(status_code=...)` → returning a `Responder` | P5-08, P5-09 | P14-10 |
| A21 | advanced/response-directly.md | A21 | examples/response-directly | api.md §6 (`Responder`) | — | P5-08, P5-09 | P14-10 |
| A07 | advanced/custom-response.md | A07 | examples/custom-response | api.md §6, §8.2 (`ResponseClass[R]`) | `response_class=` → `ResponseClass[R]()`; `ORJSONResponse` is not supported (deprecated. CLAUDE.md §1) | P5-08, P5-09 | P14-10 |
| A01 | advanced/additional-responses.md | A01 | examples/additional-responses | api.md §8.2 (`Responses`, `ResponseSpec`), §8.3; compat §4.33 | The `responses=` dict → `map[string]ResponseSpec` (keys are in sorted order. The order between levels is the same as FastAPI) | P14-32 | P14-10 |
| A20 | advanced/response-cookies.md | A20 | examples/response-cookies | api.md §6 (the injected `*Response`); compat §4.11 | `Partitioned` can be used on any runtime | P5-08, P5-09 | P14-10 |
| A22 | advanced/response-headers.md | A22 | examples/response-headers | api.md §6 | — | P5-08, P5-09 | P14-10 |
| A19 | advanced/response-change-status-code.md | A19 | examples/response-change-status-code | api.md §6 (priority of status) | — | P5-08, P5-09 | P14-10 |
| A03 | advanced/advanced-dependencies.md | A03 | examples/advanced-dependencies | api.md §5 | A callable instance → a provider that holds a value | P3-10 | P14-11 |
| A24 | advanced/security/index.md | A24 | — | api.md §2.3 | — | P6-06 | P14-11 |
| A25 | advanced/security/oauth2-scopes.md | A25 | examples/security-oauth2-scopes | api.md §2.3 (`SecurityScopes`; scopes are declared, not enforced), §5.4; compat §4.44 | `Security(f, scopes=[...])` → the `security:"scope"` tag and `fastapi.Security[T]` | P6-06 | P14-11 |
| A23 | advanced/security/http-basic-auth.md | A23 | examples/security-http-basic-auth | api.md §2.3 (`HTTPBasic`); compat §4.44, §4.45 | `secrets.compare_digest` → `crypto/subtle.ConstantTimeCompare` | P6-06 | P14-11 |
| A34 | advanced/using-request-directly.md | A34 | examples/using-request-directly | api.md §2.1, §4.1 (injected type `*fastapi.Request`); compat §4.10 | The order of headers; `QueryParams().Get` returns the last value | P7-12 | P14-11 |
| A08 | advanced/dataclasses.md | A08 | examples/body, examples/response-model | api.md §2.2, §4.1 | Alternative: a Go struct is the model as it is (there is neither `BaseModel` nor dataclass) | P2-15 | P14-10 |
| A13 | advanced/middleware.md | A13 | examples/advanced-middleware | api.md §9; compat §4.48; godoc `middleware` | ASGI middleware → `func(http.Handler) http.Handler` | P7-12 | P14-11 |
| A29 | advanced/sub-applications.md | A29 | examples/sub-applications | api.md §3, Appendix A.6 (`Mount`); compat §4.23 | A mounted `*fastapi.App` has its own independent OpenAPI | P2-15 | P14-11 |
| A06 | advanced/behind-a-proxy.md | A06 | examples/proxy-headers | api.md §2.5 (`RootPath`, `ForwardedAllowIPs`, proxy headers); compat §4.21, §4.23 | Proxy headers are accepted only from trusted proxies (`--forwarded-allow-ips`); when P7-12 adds the example for the root_path part, add it to the Examples of this row | P7-12, P8-09 | P14-11 |
| A30 | advanced/templates.md | A30 | examples/templates | godoc `templating` (`html/template`, `TemplateResponse`, `url_for`) | Jinja2 → `html/template` | P7-09, P7-12 | P14-11 |
| A35 | advanced/websockets.md | A35 | examples/websockets | api.md §3 (`WebSocketRoute`), §9.1; compat §4.7 | Origin checks are needed (cross-site WebSocket hijacking) | P9-05 | P14-11 |
| A12 | advanced/lifespan.md | A12 | examples/events | api.md §9 (`Lifespan`), §5.2.4; compat §4.41, §4.47; D-069, D-070 | async context manager → `fastapi.Lifespan(func(...) (State, ShutdownFunc, error))`; `on_event` is not supported (deprecated) | P7-10 | P14-11 |
| A16 | advanced/opentelemetry.md | A16 | examples/opentelemetry | api.md §2.6 (`telemetry`); telemetry.md (D-092, D-096, D-103. The newer gRPC semconv, GraphQL spans); compat §4.65 | The core has a dependency-free interface, and OTel is in the `telemetry` package; the range of masking sensitive query values (case-sensitive, `access_token` and `api_key` are not masked); automatic setup does not change existing meter and logger providers; `Close` | P12-01 | P14-16 |
| A33 | advanced/testing-websockets.md | A33 | examples/testing-websockets | api.md §10, §9.1 | — | P9-06 | P14-11 |
| A32 | advanced/testing-lifespan.md | A32 | examples/testing-events | api.md §2.4, §10; D-064 | `with TestClient(app)` → `fastapitest.New` starts the lifespan by default | P7-10 | P14-11 |
| A31 | advanced/testing-dependencies.md | A31 | examples/testing-dependencies | api.md §5.1 (`Override`), §10; compat §4.47 | `app.dependency_overrides[f] = g` → `fastapi.Override[T]` | P3-10 | P14-11 |
| A05 | advanced/async-tests.md | A05 | examples/async-tests | api.md §10; CLAUDE.md §12 (`testing/synctest`, `-race`) | Alternative: async tests are not needed. For concurrent tests, use `t.Parallel` and `testing/synctest` | P12-05 | P14-11 |
| A26 | advanced/settings.md | A26 | examples/settings | godoc `settings.Load`; compat §4.18 | pydantic-settings → `settings.Load[T]()` (`.env` is a Starlette dialect) | P7-11, P7-12 | P14-11 |
| A14 | advanced/openapi-callbacks.md | A14 | examples/openapi-callbacks | api.md §3 (callback expressions), §8.2 (`Callbacks`), §8.3 | — | P14-32 | P14-10 |
| A15 | advanced/openapi-webhooks.md | A15 | examples/openapi-webhooks | api.md §2.1 (`(*App).Webhooks`), §8.3 | — | P14-32 | P14-10 |
| A36 | advanced/wsgi.md | A36 | examples/wsgi | api.md §3, Appendix A.6 (`Mount`); compat §4.2 | Alternative: mount any `http.Handler` (chi, gin, and so on) instead of WSGI | P7-12 | P14-11 |
| A09 | advanced/generate-clients.md | A09 | examples/generate-clients | api.md §8.2 (`GenerateUniqueID`); the output of P4-08 | — | P4-08 | P14-10 |
| A04 | advanced/advanced-python-types.md | A04 | examples/advanced-types | api.md §2.2 (`Opt[T]`, `schema.Union2` to `Union8`, `schema.Enum`), §4.4 (custom types); compat §4.19, §4.39; D-073 | Alternative: replace the Python type topics with Go types (pointers and `Opt[T]`, unions, enums, and `UnmarshalText`) | P14-32 | P14-10 |
| A11 | advanced/json-base64-bytes.md | A11 | examples/json-base64-bytes | api.md §2.2; the output of P5-10 | `bytes` → `[]byte` | P5-10, P5-09 | P14-10 |
| A28 | advanced/strict-content-type.md | A28 | examples/strict-content-type | api.md §8.2 (`StrictContentType`); compat §4.22 | — | P2-07, P5-09 | P14-10 |
| A18 | advanced/request-body-limits.md | A18 | examples/request-body-limits | api.md §8.2 (`MaxBodySize`, `MaxForm*`, `SafeLimits`), §9; compat §4.41; D-069, D-073 | The default is unlimited, as in FastAPI; the opt-in `fastapi.SafeLimits()` for Go | P5-02, P5-11 | P14-11 |
<!-- docscheck:pages:end -->

### A.4 GraphQL, gRPC, CLI and tools

The sources of facts for GraphQL and gRPC are `graphql.md` and `grpc.md`, which are finalized in P10-01 and P11-01 (they are currently in the initial design. Do not write features that are not implemented). The gRPC example is provisionally `examples/unified` (P11-09). Once the standard-mode (protoc) and code-first examples are assigned in the design of P11-01, fix the `Examples` column of this table (§8.1).

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| GQ-01 | graphql/index.md | — | examples/graphql | graphql.md §8; api.md §1.5, §2.6; D-007 | — | P10-10 | P14-14 |
| GQ-02 | graphql/schema.md | — | examples/graphql | graphql.md §8 (type mapping, how field names are chosen, nullable) | — | P10-10 | P14-14 |
| GQ-03 | graphql/resolvers.md | — | examples/graphql | graphql.md §8 (`graphql.Query`, `Mutation`, field resolvers) | — | P10-10 | P14-14 |
| GQ-04 | graphql/dependencies-and-validation.md | — | examples/graphql | graphql.md §8 (the same DI as REST; a violation of a constraint tag gives `BAD_USER_INPUT`); api.md §5 | — | P10-10 | P14-14 |
| GQ-05 | graphql/dataloader.md | — | examples/graphql | graphql.md §8 (`graphql.NewLoader[K, V]`); architecture.md §7 | — | P10-10 | P14-14 |
| GQ-06 | graphql/subscriptions.md | — | examples/graphql | graphql.md §8 (`iter.Seq2`, graphql-transport-ws, SSE) | — | P10-10 | P14-14 |
| GQ-07 | graphql/graphiql-and-sdl.md | — | examples/graphql | graphql.md §8 (GraphiQL, SDL export); P12-02 (`fastapi-go sdl`) | — | P10-10, P12-02 | P14-14 |
| GQ-08 | graphql/limits.md | — | examples/graphql | graphql.md §8 (depth and complexity limits) | — | P10-10 | P14-14 |
| GQ-09 | graphql/with-rest.md | — | examples/graphql, examples/unified | graphql.md §8 (`graphql.Mount`); api.md §1.5 | — | P10-10, P11-09 | P14-14 |
| GR-01 | grpc/index.md | — | examples/unified | grpc.md §9; api.md §1.5; D-008 | — | P11-09 | P14-15 |
| GR-02 | grpc/code-first.md | — | examples/unified | grpc.md §9 (`pb:"N"` must be explicit) | — | P11-09 | P14-15 |
| GR-03 | grpc/serving.md | — | examples/unified | grpc.md §9 (the same port, `Content-Type: application/grpc*`, a dedicated port); api.md §2.5; D-063 (`uvicorn.HTTP2Requirer`) | — | P11-09 | P14-15 |
| GR-04 | grpc/streaming.md | — | examples/unified | grpc.md §9 (unary, server-stream, client-stream, bidi) | — | P11-09 | P14-15 |
| GR-05 | grpc/dependencies-metadata-errors.md | — | examples/unified | grpc.md §9 (`metadata` tag; mapping of HTTPException and validation errors) | — | P11-09 | P14-15 |
| GR-06 | grpc/reflection-and-health.md | — | examples/unified | grpc.md §9 (reflection, health, export of `.proto`); P12-02 (`fastapi-go proto`) | — | P11-09, P12-02 | P14-15 |
| GR-07 | grpc/unified-handlers.md | — | examples/unified | api.md §1.5; grpc.md §9 (unified handlers) | — | P11-09 | P14-15 |
| CL-01 | cli/index.md | fastapi-cli.md | examples/quickstart | cli.md §1, §2.2, §2.4 (the fastapi-cli mapping table. Rows not yet confirmed were checked in P14-16 against the public documentation and source of fastapi-cli); compat §4.66; architecture.md §6 | The `fastapi` command → `fastapi-go` (installed with `go install`); a package path instead of an entrypoint in `pyproject.toml` | P12-02 | P14-16 |
| CL-02 | cli/dev-and-run.md | — | — | cli.md §2, §5 (`FASTAPI_GO_DEBUG`); the output of P8-11 (reload for `dev`); api.md §2.5; compat §4.66 | `dev` enables debug; `run` removes `FASTAPI_GO_DEBUG`; reload rebuilds | P12-02, P8-11 | P14-16 |
| CL-03 | cli/export.md | — | examples/unified | cli.md §4 (hidden flags, markers, threat model §4.5); compat §4.66; D-104 | FastAPI has no command to export schemas (the equivalent is a script) | P12-02 | P14-16 |
| CL-04 | cli/new.md | project-generation.md | — | cli.md §3 (`new`) | A template repository → `fastapi-go new` | P12-02 | P14-16 |
| CL-05 | cli/vet.md | — | — | vet.md (errors it detects, the policy for avoiding false positives, the `pb` rules are provisional); cli.md §6; D-093 | There is no counterpart (in FastAPI, Python checks argument names) | P12-03 | P14-16 |
| CL-06 | editor-support.md | editor-support.md | — | vet.md; CLAUDE.md §12 (gopls, `go vet`); measured gopls behavior (signature, references, `structtag` diagnostics) | The VS Code FastAPI extension → gopls and `fastapi-go vet` | P12-03 | P14-16 |
<!-- docscheck:pages:end -->

### A.5 Deployment

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| DP-01 | deployment/index.md | deployment/index.md | — | architecture.md §1 | — | — | P14-13 |
| DP-02 | deployment/versions.md | deployment/versions.md | — | CLAUDE.md §12 (Go versions); this document §3.6; P14-23 (release policy) | Pinning with pip → `require` in `go.mod` and semver (during v0, a minor release may break things) | P13-07 | P14-13 |
| DP-03 | deployment/https.md | deployment/https.md | — | api.md §2.5 (TLS settings); compat §4.32; D-063 | HTTP/2 is off by default even with TLS (the same as uvicorn) | P8-07 | P14-13 |
| DP-04 | deployment/manually.md | deployment/manually.md | examples/first-steps | api.md §2.5 (`uvicorn.Main`, `uvicorn.Run`); P12-02 (`fastapi-go run`) | `uvicorn main:app` → your own binary (`uvicorn.Main(app)`) or `fastapi-go run` | P8-13, P12-02 | P14-13 |
| DP-05 | deployment/concepts.md | deployment/concepts.md | — | architecture.md §7 (one process uses all cores); compat §4.43 | workers are for process isolation, not for multiple cores | — | P14-13 |
| DP-06 | deployment/cloud.md | deployment/cloud.md | — | Do not recommend a specific service (state only the fact that it runs as a single binary or in a container) | — | — | P14-13 |
| DP-07 | deployment/server-workers.md | deployment/server-workers.md | — | reference/uvicorn.md §7; api.md §2.5 (`Workers`); architecture.md §7 | gunicorn is not needed | P8-13 | P14-13 |
| DP-08 | deployment/docker.md | deployment/docker.md | — | api.md §2.5 (`--timeout-graceful-shutdown`); compat §4.43 | single binary, distroless, multi-stage build | P8-13 | P14-13 |
| DP-09 | deployment/server-settings.md | — | — | api.md §2.5; reference/uvicorn.md §1; compat §4.21, §4.26, §4.2 (unneeded CLI options) | Mapping table of uvicorn settings and CLI options (`--loop`, `--http`, and `--interface` are not needed) | P8-13 | P14-13 |
| DP-10 | deployment/logging.md | — | — | api.md §2.5; reference/uvicorn.md §8; compat §4.49 | The same log format as uvicorn, `--log-config` | P8-08 | P14-13 |
| DP-11 | deployment/limits-and-timeouts.md | — | — | api.md §2.5 (`Limit*`, `ReadHeaderTimeout`); compat §4.1, §4.21, §4.49 | `ReadHeaderTimeout` is set to 10 seconds by default (against slowloris. An intentional incompatibility) | P8-06 | P14-13 |
| DP-12 | deployment/graceful-shutdown.md | — | — | api.md §2.5, §6 (waits for Background); compat §4.43; D-066 | Signals, lame duck, and waiting for BackgroundTasks to finish | P8-04 | P14-13 |
<!-- docscheck:pages:end -->

### A.6 How-to (12 pages, in the order of FastAPI's nav)

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| H09 | how-to/index.md | H09 | — | §1.3 of this document | — | — | P14-12 |
| H07 | how-to/general.md | H07 | — | Appendix A of this document (links to each page) | — | P7-12 | P14-12 |
| H10 | how-to/migrate-from-pydantic-v1-to-pydantic-v2.md | H10 | — | CLAUDE.md §1 (non-goal: Pydantic v1 compatibility); compat §4.3 | Not supported: there is no migration because Pydantic is not used. For migration from FastAPI, see `migration/` | — | P14-12 |
| H08 | how-to/graphql.md | H08 | — | graphql.md §8 | Alternative: use the bundled `graphql` package instead of external libraries such as Strawberry (see the `graphql/` chapter) | P10-10 | P14-12 |
| H05 | how-to/custom-request-and-route.md | H05 | examples/custom-request-and-route | The output of P7-12 (alternatives to extending with route classes); compat §4.2 | Alternative: a means decided in P7-12, instead of a subclass of `APIRoute` | P7-12 | P14-12 |
| H02 | how-to/conditional-openapi.md | H02 | examples/conditional-openapi | api.md §8.2 (setting `OpenAPIURL` to empty disables it); godoc `settings.Load` | — | P4-05 | P14-12 |
| H06 | how-to/extending-openapi.md | H06 | examples/extending-openapi | api.md §8.4 (`SetOpenAPIFunc`, `GenerateOpenAPI`); compat §4.38 | `app.openapi = custom_openapi` → `app.SetOpenAPIFunc` | P4-05 | P14-12 |
| H11 | how-to/separate-openapi-schemas.md | H11 | examples/separate-openapi-schemas | api.md §8.2 (`SeparateInputOutputSchemas`); compat §4.4 (Q-07), §4.25; D-026 | — | P4-06 | P14-12 |
| H04 | how-to/custom-docs-ui-assets.md | H04 | examples/custom-docs-ui-assets | api.md §8.4; compat §4.38 | — | P4-04 | P14-12 |
| H03 | how-to/configure-swagger-ui.md | H03 | examples/configure-swagger-ui | api.md §8.2 (`SwaggerUIParameters`), §8.4 | — | P4-04 | P14-12 |
| H12 | how-to/testing-database.md | H12 | examples/testing-database | api.md §5.1 (`Override`), §10 | Test database for SQLModel → `database/sql` and `Override` | P14-32, P12-06 | P14-12 |
| H01 | how-to/authentication-error-status-code.md | H01 | examples/authentication-error-status-code | api.md §2.3 (`NotAuthenticatedError`); D-065 | A scheme field `NotAuthenticatedError func() *HTTPException` instead of a subclass | P6-06 | P14-12 |
<!-- docscheck:pages:end -->

### A.7 Reference

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| RF-01 | reference/index.md | reference/index.md | — | A link to pkg.go.dev (the source of truth for the API reference is pkg.go.dev); D-060 (`core/...` are implementation packages) | — | P13-07 | P14-17 |
| RF-02 | reference/fastapi.md | reference/fastapi.md | — | api.md §2.1; `tools/facadegen/api.txt` (C14) | — | P13-07 | P14-17 |
| RF-03 | reference/struct-tags.md | reference/parameters.md | — | api.md §4.1 to §4.4 | `Query()`, `Path()`, `Body()`, `Field()` → tags | P13-07 | P14-17 |
| RF-04 | reference/options.md | — | — | api.md §8.1, §8.2 | — | P13-07 | P14-17 |
| RF-05 | reference/errors.md | reference/exceptions.md | — | api.md §7; the message table of `schema` (godoc); CLAUDE.md §10 (formats of 422, 404, 405, and 413) | — | P13-07 | P14-17 |
| RF-06 | reference/fastapi-names.md | — | — | architecture.md §6; api.md §2 (the FastAPI column of each table) | — (the whole page is a mapping table from FastAPI names to FastAPI Go names) | P13-07 | P14-17 |
| RF-07 | reference/schema.md | — | — | api.md §2.2; godoc `schema` | — | P13-07 | P14-17 |
| RF-08 | reference/openapi.md | reference/openapi/index.md | — | api.md §8.3, §8.4; godoc `openapi` | — | P13-07 | P14-17 |
| RF-09 | reference/security.md | reference/security/index.md | — | api.md §2.3; godoc `security` | — | P13-07 | P14-17 |
| RF-10 | reference/middleware.md | reference/middleware.md | — | godoc `middleware`; compat §4.48 | — | P13-07 | P14-17 |
| RF-11 | reference/staticfiles.md | reference/staticfiles.md | — | godoc `staticfiles`; compat §4.15 | — | P13-07 | P14-17 |
| RF-12 | reference/templating.md | reference/templating.md | — | godoc `templating` | — | P13-07 | P14-17 |
| RF-13 | reference/fastapitest.md | reference/testclient.md | — | api.md §2.4; godoc `fastapitest` | — | P13-07 | P14-17 |
| RF-14 | reference/settings.md | — | — | godoc `settings`; compat §4.18 | — | P13-07 | P14-17 |
| RF-15 | reference/uvicorn.md | — | — | api.md §2.5; reference/uvicorn.md (research notes); godoc `uvicorn` | — | P13-07 | P14-17 |
| RF-16 | reference/graphql.md | — | — | graphql.md; godoc `graphql` | — | P13-07, P10-10 | P14-17 |
| RF-17 | reference/grpcx.md | — | — | grpc.md; godoc `grpcx` | — | P13-07, P11-09 | P14-17 |
| RF-18 | reference/telemetry.md | — | — | godoc `telemetry`; the output of P12-01 | — | P13-07, P12-01 | P14-17 |
<!-- docscheck:pages:end -->

The other pages of FastAPI's `reference/` (`status.md`, `uploadfile.md`, `dependencies.md`, `apirouter.md`, `background.md`, `request.md`, `websockets.md`, `httpconnection.md`, `response.md`, `responses.md`, `sse.md`, and `encoders.md`) are covered by the sections of `reference/fastapi.md` and the rows of `reference/fastapi-names.md`, and do not get their own pages (because in Go they are in one root package).

### A.8 Migration and compatibility

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| MG-01 | migration/index.md | — | — | architecture.md §1 (non-goals), §6; compat §4.3 | — | P13-04 | P14-18 |
| MG-02 | migration/concepts.md | — | — | architecture.md §6, §7; api.md §3 to §7 | — (the whole page is about differences in ways of thinking: types and tags, DI, `error`, async) | P13-04 | P14-18 |
| MG-03 | migration/porting-an-app.md | — | examples/bigger-applications | api.md §3, Appendix A.6; compat §4.16 | — | P13-04 | P14-18 |
| MG-04 | migration/pitfalls.md | — | — | compat §4 (choosing differences that users can see), the notes in §3.1 | — | P13-04 | P14-18 |
| CP-01 | compatibility/index.md | — | — | CLAUDE.md §10; compat §1, §2; this document §4.5 (status table) | — | P13-04 | P14-18 |
| CP-02 | compatibility/matrix.md | — | — | compat §3 (generated with `{* @matrix *}`) | — | P13-04 | P14-18 |
| CP-03 | compatibility/differences.md | — | — | compat §4 (summarized in English by area, with an id for each section) | — | P13-04 | P14-18 |
<!-- docscheck:pages:end -->

### A.9 About

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| AB-01 | about/index.md | about/index.md | — | — | — | — | P14-18 |
| AB-02 | about/alternatives.md | alternatives.md | — | architecture.md §1; CLAUDE.md §2 (reference implementations) | — | — | P14-18 |
| AB-03 | about/history-design-future.md | history-design-future.md | — | architecture.md §1; CLAUDE.md §3; PLAN.md (link only) | — | — | P14-18 |
| AB-04 | about/benchmarks.md | benchmarks.md | — | `docs/benchmarks.md` (span included. §4.5. The comparison uses the same scenarios as FastAPI + uvicorn) | — | P13-01 | P14-18 |
| AB-05 | about/faq.md | — | — | compat §4.3; this document §1.4 | — | — | P14-18 |
| AB-06 | about/help.md | help-fastapi.md | — | P14-25 (Issues, Discussions, private vulnerability reporting); D-075 | — | P14-25 | P14-18 |
| AB-07 | about/glossary.md | — | — | this document §6.5 | — | — | P14-03 |
| AB-08 | about/license.md | — | — | `LICENSE`, `NOTICE`; this document §3.7 | — | — | P14-18 |
| AB-09 | release-notes.md | release-notes.md | — | `CHANGELOG.md` (span included. §4.5) | — | P14-25 | P14-18 |
<!-- docscheck:pages:end -->

### A.10 Contributors (detailed in P14-19. For `Facts` and `Depends`, see `contributing-docs.md` §3.5)

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| CT-01 | contributing/index.md | contributing.md | — | contributing-docs.md §4.1; CLAUDE.md §13 to §15 (summary); `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md` (P14-25); PLAN.md and docs/plan/decisions.md (link only); `LICENSE` | — | P14-19, P14-25 | P14-20 |
| CT-02 | contributing/setup.md | — | — | contributing-docs.md §4.2; CLAUDE.md §2, §11, §12; `Makefile`; `go.mod`; `.github/workflows/ci.yml` and `docs.yml`; `.golangci.yml`; `site/.python-version` and `compat/python/.python-version`; docs/release.md §3 | — | P14-19, P0-04 | P14-20 |
| CT-03 | contributing/repository-layout.md | — | — | contributing-docs.md §4.3; layout.md §0, §2.4, §3.2 to §3.6; architecture.md §4.2; `.golangci.yml` (depguard) | — | P14-19 | P14-20 |
| CT-04 | contributing/workflow.md | — | — | contributing-docs.md §4.4, §9.9, §9.10; CLAUDE.md §11, §12; `.github/workflows/*.yml`; `.github/PULL_REQUEST_TEMPLATE.md` (P14-25) | — | P14-19, P14-25, P0-04 | P14-20 |
| CT-05 | contributing/dependency-policy.md | — | — | contributing-docs.md §4.5; CLAUDE.md §12 (dependency policy); `.golangci.yml` (depguard); `go.mod`; `cmd/fastapi-go-vet/go.mod`; `examples/*/go.mod`; D-079, D-092, D-093, D-095, D-102 | — | P14-19 | P14-20 |
| CT-06 | contributing/coding-style.md | — | — | contributing-docs.md §4.6; CLAUDE.md §3, §12; api.md §14; layout.md §4.3 | — | P14-19 | P14-20 |
| CT-07 | contributing/architecture/index.md | — | — | contributing-docs.md §5.1; CLAUDE.md §3; architecture.md §1, §4.1, §6 | — | P14-19 | P14-21 |
| CT-08 | contributing/architecture/request-flow.md | — | — | contributing-docs.md §5.2; architecture.md §4.3; api.md §6, §7, §9.4 | — | P14-19 | P14-21 |
| CT-09 | contributing/architecture/build.md | — | — | contributing-docs.md §5.3; CLAUDE.md §3 items 3 and 7; api.md §3, §5.2.1, §8.3; architecture.md §7 item 9 | — | P14-19 | P14-21 |
| CT-10 | contributing/architecture/dependency-injection.md | — | — | contributing-docs.md §5.4; api.md §5 to §5.4; architecture.md §7 items 2 to 4; D-076 | — | P14-19 | P14-21 |
| CT-11 | contributing/architecture/schema-and-validation.md | — | — | contributing-docs.md §5.5; api.md §2.2, §4, §15.2; reference/pydantic.md (link); schema-naming.md; union.md; D-112 | — | P14-19 | P14-21 |
| CT-12 | contributing/architecture/openapi.md | — | — | contributing-docs.md §5.6; api.md §8.3, §8.4; CLAUDE.md §10; compat §4.13; D-067 | — | P14-19, P4-07 | P14-21 |
| CT-13 | contributing/architecture/concurrency.md | — | — | contributing-docs.md §5.7; architecture.md §7; CLAUDE.md §7; api.md §5.2.6; D-107, D-108, D-112 | — | P14-19 | P14-21 |
| CT-14 | contributing/testing/index.md | — | — | contributing-docs.md §6.1; CLAUDE.md §10, §11, §12 (tests); orchestration.md §15.5 (do not name the tiers); `Makefile`; `.github/workflows/ci.yml`; docs/conformance.md | — | P14-19 | P14-22 |
| CT-15 | contributing/testing/compat.md | — | — | contributing-docs.md §6.2; CLAUDE.md §10; compat §1, §2, §4.46; `compat/doc.go`, `compat/golden/doc.go`, `entry.go`, `case.go` (the format and marks of `scenario.json`), `compat/python/gen.py`, `check_ref_tests.py`; Makefile (`compat` and `compat-ref`); `ci.yml` (compat job) | — | P14-19, P13-01 | P14-22 |
| CT-16 | contributing/testing/fuzz-race-synctest.md | — | — | contributing-docs.md §6.3; CLAUDE.md §12; `scripts/fuzz-short`; `ci.yml` (fuzz job); `internal/racecheck`; D-113 | — | P14-19, P13-03 | P14-22 |
| CT-17 | contributing/testing/benchmarks.md | — | — | contributing-docs.md §6.4; docs/benchmarks.md §2, §5, §6, §10; Makefile (`bench`, `bench-quick`, `bench-median`, `bench-compare`); `tools/bench/README.md`; D-110 | — | P14-19, P13-01 | P14-22 |
| CT-18 | contributing/adding/index.md | — | — | contributing-docs.md §7.1 | — | P14-19 | P14-23 |
| CT-19 | contributing/adding/public-api.md | — | — | contributing-docs.md §7.2; layout.md §2.4, §3.5, §3.6; api.md §14, §15; CLAUDE.md §14; Makefile (`generate`, `facade-check`, `docs-ref`); D-061, D-114 | — | P14-19, P13-07 | P14-23 |
| CT-20 | contributing/adding/middleware.md | — | — | contributing-docs.md §7.3; api.md §9; godoc `middleware`; architecture.md §4.3 | — | P14-19 | P14-23 |
| CT-21 | contributing/adding/security-scheme.md | — | — | contributing-docs.md §7.4; api.md §2.3, §5.4; CLAUDE.md §10; D-065 | — | P14-19 | P14-23 |
| CT-22 | contributing/adding/schema-type.md | — | — | contributing-docs.md §7.5; api.md §2.2; reference/pydantic.md §0.3 (link); schema-naming.md | — | P14-19 | P14-23 |
| CT-23 | contributing/adding/struct-tag.md | — | — | contributing-docs.md §7.6; api.md §4; compat §4.8; vet.md; D-093 | — | P14-19 | P14-23 |
| CT-24 | contributing/adding/decisions.md | — | — | contributing-docs.md §7.7, §2.5; CLAUDE.md §10, §13, §14; docs/plan/decisions.md (link) | — | P14-19 | P14-23 |
| CT-25 | contributing/writing-docs.md | — | — | this document §4 to §6; contributing-docs.md §7.8; D-114 | — | P14-01 (additions by P14-23, P14-34) | P14-03 |
| CT-26 | contributing/translations.md | translations.md | — | this document §2 | — | P14-28 | P14-29 |
| CT-27 | contributing/release.md | — | — | contributing-docs.md §7.9; docs/release.md; api.md §15; `CHANGELOG.md`; this document §3.6 | — | P14-19, P14-25 | P14-23 |
| CT-28 | contributing/ai-development.md | ai-development.md | — | contributing-docs.md §8; CLAUDE.md §11, §13, §15, §16; orchestration.md §15.2, §15.3, §15.5; harness/design.md §16.1, §16.3, §16.7, §16.9; `.claude/agents/*.md`, `.claude/settings.json` | — | P14-19 | P14-24 |
<!-- docscheck:pages:end -->

### A.11 Coverage check

- Matrix: tutorial 51 (A.2), advanced 36 (A.3), how-to 12 (A.6), 99 rows in total. The IDs and paths match every row of compat.md §3 (mechanically checked when this document was written. From then on, C05 and C06 check it).
- Go-specific chapters: Introduction and Go basics 8 (A.1), GraphQL 9, gRPC 7, CLI and tools 6 (A.4), Deployment 12 (A.5), Reference 18 (A.7), Migration and compatibility 7 (A.8), About 9 (A.9), Contributors 28 (A.10).
- Total 203 pages.
- Appendix A lists 95 example directories. The following did not exist as of 2026-12-23 (the tasks in `Depends` create them): `quickstart`, `learn-go-types`, `learn-concurrency` (P14-31); `schema-extra-example`, `additional-responses`, `openapi-callbacks`, `openapi-webhooks`, `path-operation-advanced-configuration`, `advanced-types`, `testing-database` (P14-32); `server-sent-events`, `stream-data`, `strict-content-type` (P5-09); `security-oauth2-scopes`, `authentication-error-status-code` (P6-06); `static-files`, `templates`, `using-request-directly`, `wsgi`, `custom-request-and-route`, `frontend`, `settings` (P7-12); `websockets`, `testing-websockets` (P9-05 and P9-06); `opentelemetry` (P12-01); `testing`, `debugging`, `async-tests` (P12-05); `sql-databases` (P12-06); `generate-clients` (P4-08); `separate-openapi-schemas` (P4-06); `graphql` (P10-10); `unified` (P11-09). Examples that already exist because in-progress tasks (P3-10 and P5-09) created them (such as `dependencies-*`, `advanced-dependencies`, and `additional-status-codes`) are not counted.
- Every existing example appears somewhere in Appendix A. (`examples/_compat` is where golden files are kept, not an example. It is outside C07.)
