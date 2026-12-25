# P14 Public documentation (M8)

The index is [`PLAN.md`](../../PLAN.md). The format and operating rules are in `CLAUDE.md` §13. Only the orchestrator edits this file.

## Purpose and overall design

Using FastAPI's official documentation (`.ref/fastapi/docs/en/` and the nav in `mkdocs.yml`) as the model, we build a **public documentation site**. There are two kinds of readers, and each has its own section of the same site.

| Reader | Section (under `site/docs/en/`. The Japanese version is under `site/docs/ja/`) | Model (FastAPI) |
|---|---|---|
| **User** (a Go engineer who develops Web APIs with FastAPI Go) | `index`, `features`, `learn/`, `tutorial/`, `advanced/`, `how-to/`, `deployment/`, `graphql/`, `grpc/`, `cli/`, `reference/`, `migration/`, `about/` | `index.md`, `features.md`, `learn/` (python-types, async), `tutorial/`, `advanced/`, `how-to/`, `deployment/`, `reference/`, `about/`, `alternatives.md`, `history-design-future.md`, `benchmarks.md`, `release-notes.md` |
| **Contributor** (a person who takes part in developing FastAPI Go) | `contributing/` (development setup, architecture, testing and compatibility, adding features, writing docs, release, AI-assisted development) | `contributing.md`, `help-fastapi.md`, `management.md`, `ai-development.md`, `translations.md` |

The 99 official FastAPI pages (tutorial 51, advanced 36, how-to 12) are defined by the compatibility matrix in `docs/compat.md` §3. The completion condition is that **each row of the matrix has a public page, or a page that states it is "unsupported" and gives the reason**.

### Quality mechanisms (common to all tasks)

1. **`examples/` is the source of truth for code.** Code blocks in the docs include the tested `examples/<page>/main.go` (no hand-written code). The format and tool for inclusion are decided in P14-01 and built in P14-02. Output examples (JSON, excerpts of `openapi.json`) are included from `compat/testdata/golden/`.
2. **Fix the source of facts.** Public docs do not decide new specifications. Signatures, default values, and behavior use only what is written in `docs/design/api.md`, `docs/compat.md`, godoc, and `examples/` (facts are written in the request). Missing facts are not guessed; they are reported in `followups`.
3. **Owners and the verification flow.** The design owner (`design`, Opus) writes the page design (purpose of each page, the examples to include, the source of facts, and differences from FastAPI). The writing owner (`docs`, Haiku) writes the pages. The review owner (`review`, Sonnet; a different instance from the author) checks facts against the examples, godoc, and compat. The orchestrator runs `docscheck` and `make docs` to check, then commits.
4. **Machine checks (`tools/docscheck`, standard library only. P14-02).** Broken links, missing include targets, pages not in the nav, `examples/` items that are not referenced, forbidden terms from the glossary, language tags on code blocks, heading rules, and a page for each row of the compatibility matrix. Run with `make docs-check` and in CI.
5. **"Differences from FastAPI" section.** For readers who know FastAPI, each page has the differences from Python (tags, types, `error`, goroutines, and so on) and links to the relevant section of `docs/compat.md`.

### Premises and pending decisions

- **Language (Q-14. Decided by the user, D-072): English first, with Japanese added.** The main text is written in English under `site/docs/en/`, and the Japanese version (`site/docs/ja/`) is added in P14-29. Since D-123 the whole repository is written in English, `docs/` (internal documents) included (`CLAUDE.md` §12); the Japanese site is a localization. The `docs` owner (Haiku) writes in English, and the review also checks the naturalness of the English and the consistency of terms.
- **Site generator and hosting (decided by the user, D-072): mkdocs-material and GitHub Pages.** Multiple languages use a mkdocs i18n plugin (for example, `mkdocs-static-i18n`). The choice and placement of the plugin are decided in P14-01. The build is for development only and runs with `uv` (it is not added to the Go dependencies).
- The layout (`site/`), the overall nav, and the inclusion method were decided in P14-01 and recorded in D-071.
- The reference pages are finalized after the API is finalized (P13-07). Other pages can be started in parallel once the corresponding feature and compatibility tests are finished.

---

## Foundations (design, tools, and conventions)

- [x] **P14-01** Design of public documentation — deps: P2-15 — agent: `design` (2026-12-23 done. docs/design/public-docs.md (appendix A: 203 pages, 99 matrix rows checked by machine). D-077 to D-082)
  - Content: Write `docs/design/public-docs.md` (an internal document). Decide the following and record them in the decision log.
    - Readers and page policy (user-facing and contributor-facing), and the overall nav of the site (follow FastAPI's `mkdocs.yml`, and add the Go-specific sections GraphQL, gRPC, CLI, and migration).
    - Make the language policy concrete (D-072: English first, Japanese added): directories (`site/docs/en/`, `site/docs/ja/`), translation of the nav, language switching, handling of pages that are not yet translated into Japanese (fallback to English and how it is shown), and sync checks for translations. Selection of mkdocs-material and an i18n plugin, deployment to GitHub Pages (Actions), search (English and Japanese), versioning (`mike` or similar), and whether there is a custom domain.
    - Per-page design (appendix of `docs/design/public-docs.md`): page ID, the corresponding FastAPI page (the row in `docs/compat.md` §3), the `examples/` to include, the source of facts (sections of `api.md`, godoc, compat sections), and the main differences from FastAPI.
    - The inclusion method for code (a directive like `{* examples/<page>/main.go *}`, and the format for line ranges and highlights), inclusion of output (from golden), and the checks of `tools/docscheck`.
    - Writing conventions (style, headings, admonitions, code blocks, glossary, the "Differences from FastAPI" section, link format), and the DoD for each page.
    - The relationship between the internal documents in `docs/` (`design/*`, `reference/*`, `harness/*`, `plan/*`) and the public site. **Do not duplicate internal documents. Public pages are summaries and links. There is one source of truth** (the same policy as `docs/design/doc-structure.md`).
  - DoD: `docs/design/public-docs.md` and the decision log exist. The page design covers all 99 rows of the compatibility matrix and all pages of the Go-specific sections.
- [x] **P14-02** Documentation toolchain (site skeleton and docsmacro) — deps: P14-01 — agent: `impl` (2026-12-24 done. Site skeleton (203 stubs), docsmacro, docscheck C01 to C17. `make docs` passes --strict in en/ja. C18 and readme are P14-25.)
  - Content: Follow `docs/design/public-docs.md` §3, §4, and §2 (D-077 to D-080).
    - `site/` (`pyproject.toml` and `uv.lock`: pin mkdocs==1.6.1 and mkdocs-material==9.8.2, `exclude-newer`, and only the built-in search plugin; two layers of INHERIT in `mkdocs.yml`), stubs for all pages (following the page design in appendix A), and `site/build/` in `.gitignore`.
    - `tools/docsmacro` (standard library only): staging of each language build (`stage`, `langs`, `show`, `stamp`); include directives `{* path region[...] hl[...] title["..."] *}` and inclusion of golden (`case[...]`, `path[...]`); generation of `{* @fastapi *}` and `{* @matrix *}` from `docs/compat.md`; English display of untranslated pages with a notice and `noindex`; `source_hash`; `tools/internal/docsfmt` (shared).
    - Make: `make docs`, `docs-serve`, `docs-lock`, `docs-screenshots`, and `docs-check` (docscheck is P14-30). `.github/workflows/docs.yml` (build on PR, deploy to Pages on push to main. **Deployment is disabled with `&& false` until P14-28**).
    - Add `site/`, `tools/docsmacro`, and `tools/docscheck` to the directory structure, commands, and dependency policy in `CLAUDE.md` §4.2, §11, and §12 (the orchestrator reflects them).
  - DoD: The skeleton site builds (English. Japanese falls back to the stubs). Each function of docsmacro has tests (normal and error cases). The inclusion markers (`//docs:start`, `//docs:end`) pass godoc, gofmt, and golangci-lint.

- [x] **P14-30** `tools/docscheck` (machine checks) — deps: P14-02 — agent: `impl` (2026-12-24 done. Site skeleton (203 stubs), docsmacro, docscheck C01 to C17. `make docs` passes --strict in en/ja. C18 and readme are P14-25.)
  - Content: Checks C01 to C18 in `docs/design/public-docs.md` §5: existence and range of include targets; broken links; agreement of the nav, appendix A, and `docs/compat.md` §3; `examples/` items that are referenced; forbidden terms from the glossary; language tags on code blocks; heading rules; public API (`api.txt` and the public identifiers of the public sub-packages) appears in the reference; missing translations and old versions (`source_hash`); README sync; and others. Settings in `site/docscheck/`, severity (error or warn), a `-release` mode, and positive and negative tests. Include in `make docs-check`, `make verify`, and `ci.yml` (works with Go only).
  - DoD: Each check has tests. `docscheck` passes on the real repository (warnings only at the stub stage).
- [x] **P14-31** Examples for the docs (quickstart and learn) — deps: P14-02 — agent: `impl` (2026-12-24 done. Site skeleton (203 stubs), docsmacro, docscheck C01 to C17. `make docs` passes --strict in en/ja. C18 and readme are P14-25.)
  - Content: `examples/quickstart`, `examples/learn-go-types`, and `examples/learn-concurrency` (P14-04 and P14-05 include them. With tests. `//docs:start` and `//docs:end` markers.)
  - DoD: The tests pass. The examples can be expanded by docsmacro inclusion.
- [x] **P14-32** Examples and golden for pages with no owner — deps: P14-02, P4-07, P3-10 — agent: `test` (2026-12-24 done. Examples for 7 pages and golden from the real FastAPI. tutorial007 (YAML) is not supported, because the standard library has no YAML.)
  - Content: schema-extra-example, additional-responses, openapi-callbacks, openapi-webhooks, path-operation-advanced-configuration, advanced-python-types (Go types), and the testing-database example (`examples/`), plus golden against the real FastAPI (the method in `compat/`). Pages whose Depends column in appendix A of `docs/design/public-docs.md` has examples made by other tasks are excluded.
  - DoD: The golden matches (differences are recorded with reasons).
- [x] **P14-03** Finalize the glossary and the writing guide — deps: P14-01, P14-30 — agent: `docs` (2026-12-24 done. First English batch (glossary, writing conventions, index, features, install, quickstart, learn). docscheck passes. Fact-checking is by review (R0, but first time).)
  - Content: `site/docs/en/contributing/writing-docs.md` (writing conventions: English style, headings, terms, admonitions, inclusion of examples) and `site/docs/en/about/glossary.md` (glossary: a mapping of Python/FastAPI terms to Go/FastAPI Go terms, with a column of Japanese translations, used to unify the Japanese translations). Use them as the source data for the forbidden-term list of `docscheck`.
  - DoD: The glossary follows the policy of P14-01, and it has passed review (review).

## For users: introduction and basics

- [x] **P14-04** Top page, features, installation, and Quick Start — deps: P14-03, P14-31, P2-15 — agent: `docs` (2026-12-24 done. First English batch (glossary, writing conventions, index, features, install, quickstart, learn). docscheck passes. Fact-checking is by review (R0, but first time).)
  - Content: `index.md` (overview, minimal example, the `/docs` screen, dependencies, installation), `features.md`, `install.md`, `quickstart.md` (from `go mod init`, first API, `uvicorn.Run`, `/docs`, tests), and `learn/index.md`.
  - DoD: The Quick Start steps run in the verification of P14-27. Each page has a "Differences from FastAPI" section. Reviewed.
- [x] **P14-05** Go basics (learn) — deps: P14-03, P14-31 — agent: `docs` (2026-12-24 done. First English batch (glossary, writing conventions, index, features, install, quickstart, learn). docscheck passes. Fact-checking is by review (R0, but first time).)
  - Content: The chapter equivalent to FastAPI's `python-types.md` and `async.md`. Go types, struct tags, generics, `context.Context`, `error`, and `goroutine`, and the way of thinking about concurrency (sequential by default, parallel is opt-in). The table of Python to Go correspondence from FastAPI (`architecture.md` §6).
  - DoD: The examples are included from `examples/`. Reviewed.

## For users: tutorial (`tutorial/`, in the nav order of FastAPI)

- [x] **P14-06** Tutorial 1: basics of requests and responses — deps: P14-03, P2-15, P5-09 — agent: `docs` (2026-12-24 done. 26 of the 27 tutorial pages (T41 schema-extra-example waits for the P14-32 example). docscheck and `mkdocs --strict` pass.)
  - Content: first-steps, path-params, query-params, body, query-params-str-validations, path-params-numeric-validations, query-param-models, body-multiple-params, body-fields, body-nested-models, schema-extra-example, extra-data-types, cookie-params, header-params, cookie-param-models, header-param-models, response-model, extra-models, response-status-code, request-forms, request-form-models, request-files, request-forms-and-files, handling-errors, path-operation-configuration, encoder, body-updates (rows of the compatibility matrix).
  - DoD: All pages include `examples/`, and `docscheck` passes. The "status" of the compatibility matrix and the approximate and unsupported items (`set`, `date`, `EmailStr`, `HttpUrl`, and so on. P1-22) are written in the "Differences from FastAPI" section of the relevant page. Reviewed.
- [x] **P14-07** Tutorial 2: dependency injection — deps: P14-03, P3-10 — agent: `docs` (2026-12-24 done. Six DI pages. Passed fact check (the cleanup order matches golden).)
  - Content: dependencies/index, classes-as-dependencies, sub-dependencies, dependencies-in-path-operation-decorators, global-dependencies, and dependencies-with-yield (`Provide`, struct dependencies, `Cleanup`, scopes, `Override`, `MaxConcurrency`, lifespan scope).
  - DoD: Same as P14-06.
- [x] **P14-08** Tutorial 3: security — deps: P14-03, P6-06 — agent: `docs` (2026-12-24 done. Five security pages. Missing warnings found in the fact check (HTTPS, login limits, revocation, logging) are reflected.)
  - Content: security/index, first-steps, get-current-user, simple-oauth2, and oauth2-jwt. **Describe clearly: comparing credentials (`subtle.ConstantTimeCompare` and the pitfall of empty strings), secrets leaking into logs, and the notes on `Validate`.**
  - DoD: Same as P14-06. Security-related text is checked closely in review.
- [x] **P14-09** Tutorial 4: app structure and operations — deps: P14-03, P7-12, P5-09, P12-04, P12-05, P12-06 — agent: `docs` (2026-12-25 done. 12 pages (middleware, cors, metadata, static-files, bigger-applications, background-tasks, frontend, sql-databases, stream-json-lines, server-sent-events, testing, debugging). Two fact-check reviews: major 1, minor 4, and nit 8 fixed. The Delve commands were not run to confirm (the local Delve is old), but they were checked against official knowledge in review.) (2026-12-25 done)
  - Content: middleware, cors, bigger-applications, background-tasks, metadata, frontend, static-files, stream-json-lines, server-sent-events, sql-databases, testing, and debugging (including the debug mode of P12-04). Each page's deps follow the Depends column in appendix A.
  - DoD: Same as P14-06.

## For users: advanced guide, how-to, and deployment

- [x] **P14-10** Advanced guide 1: responses and OpenAPI — deps: P14-03, P5-09, P4-07 — agent: `docs` (2026-12-24 done. Advanced guide 1 (17 pages). Major finding from the fact-check review (differences in strict-content-type) and others fixed.)
  - Content: additional-responses, additional-status-codes, custom-response, response-directly, response-headers, response-cookies, response-change-status-code, json-base64-bytes, stream-data, strict-content-type, path-operation-advanced-configuration, openapi-callbacks, openapi-webhooks, generate-clients, dataclasses (struct), and advanced-python-types (Go types).
  - DoD: Same as P14-06.
- [x] **P14-11** Advanced guide 2: advanced application features — deps: P14-03, P7-12, P9-06, P6-06, P3-10 — agent: `docs` (2026-12-24 done. Advanced guide 2 (17 pages. async-tests is a stub). Six major findings from the fact-check review, and others, fixed. async-tests waits for examples/async-tests (P12-05).)
  - Content: advanced-dependencies, security/ (http-basic-auth, oauth2-scopes), middleware (advanced), lifespan, settings, sub-applications, behind-a-proxy, templates, websockets, using-request-directly, request-body-limits, wsgi (mounting an `http.Handler`), testing-dependencies, testing-lifespan, testing-websockets, and async-tests. (opentelemetry is in P14-16.)
  - DoD: Same as P14-06.
- [x] **P14-12** How-to — deps: P14-03, P4-07, P3-10 — agent: `docs` (2026-12-24 done. 12 How-to pages. Three major findings from the fact-check review fixed (graphql implementation status, OPEN_APIURL, escape notation).)
  - Content: authentication-error-status-code, conditional-openapi, configure-swagger-ui, custom-docs-ui-assets, custom-request-and-route, extending-openapi, general, graphql (points to `graphql/`), migrate (migration from FastAPI goes to `migration/`), separate-openapi-schemas, and testing-database.
  - DoD: Same as P14-06.
- [x] **P14-13** Deployment — deps: P14-03, P8-13, P8-11 — agent: `docs` (2026-12-24 done. Written together with P8-13 (12 deployment pages). The fact-check review is not done yet (the names of systemd, the Docker build stages, and Kubernetes are not confirmed).)
  - Content: deployment/index, concepts, manually (the `uvicorn` package and `fastapi-go run`), the list of settings and CLI options (`docs/reference/uvicorn.md` and the godoc of `uvicorn/` are the source of truth), server-workers, https (TLS and HTTP/2), docker (single binary, distroless, `--timeout-graceful-shutdown`, lame duck), cloud, versions, logs (uvicorn format, `--log-config`), limits (limit-*), and signals and graceful shutdown.
  - DoD: Same as P14-06. The table of settings matches the implementation of `uvicorn` (checked in review).

## For users: Go-specific sections

- [x] **P14-14** GraphQL guide — deps: P14-03, P10-10 — agent: `docs` (2026-12-24 done. GraphQL guide, 9 pages (included from examples/graphql and unified). The fact-check review is done together with gRPC. GraphQL guide 9 pages, plus 12 review findings fixed. Added docs/compat.md §4.67 (GraphQL).)
  - Content: Code-first schema, resolvers, DI and validation, DataLoader, Subscriptions, GraphiQL, SDL output, and use together with REST.
  - DoD: Same as P14-06.
- [x] **P14-15** gRPC guide — deps: P14-03, P11-09 — agent: `docs` (2026-12-24 done. gRPC guide, 7 pages. Fact-check review in progress. gRPC guide 7 pages, plus 11 review findings fixed.)
  - Content: Code-first services (`pb:"N"`), serving on the same port, method kinds, mapping of DI, metadata, and errors, reflection and health, and the unified handler (REST, GraphQL, gRPC).
  - DoD: Same as P14-06.
- [x] **P14-16** CLI, telemetry, vet, and editor support — deps: P14-03, P12-01, P12-02, P12-03, P12-04 — agent: `docs` (2026-12-24 done. CLI, telemetry, vet, and editor support, 7 pages. The unverified lines of fastapi-cli were checked against fastapi-cli's cli.py and the official docs. The fact-check review is in the cross-cutting review of P14-26.)
  - Content: The `fastapi-go` CLI (dev, run, openapi, proto, sdl, new), OpenTelemetry (the advanced/opentelemetry page), `fastapi-go vet`, and notes on editors and gopls completion.
  - DoD: Same as P14-06.

## For users: reference, compatibility, migration, and About

- [x] **P14-17** Reference — deps: P14-03, P13-07 — agent: `docs` (2026-12-25 done)
  - Content: `reference/` (the equivalent of FastAPI's `reference/`). Links to pkg.go.dev and godoc Examples; an overview of each package (`fastapi`, `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, `graphql`, `grpcx`, `telemetry`); **a table of struct tags** (`query`, `path`, `header`, `cookie`, `form`, `body`, and others; constraint tags, `depends`, `default`, `alias`, `example`, and so on); a list of options; a table mapping FastAPI names to FastAPI Go names; and a list of error types and error JSON.
  - DoD: Every public API name appears in the mapping table and in godoc (checked mechanically from `tools/facadegen/api.txt` and the public identifiers of the public sub-packages; docscheck C14). Reviewed.
- [x] **P14-18** Compatibility, migration, and About — deps: P14-03, P13-04, P13-01 — agent: `docs` (2026-12-25 done. compatibility 4, migration 4, about 7, release-notes. Fact-check is P14-26.)
  - Content: `compatibility/` (the public version of the compatibility matrix, generated from `docs/compat.md` §3 with `{* @matrix *}`, and the intentional incompatibilities. Reorganized for users based on `docs/compat.md`. **The source of truth is `docs/compat.md`**); `migration/` (migration guide from FastAPI to FastAPI Go: correspondence of code, differences in the way of thinking about types, tags, DI, errors, and async, and pitfalls); `about/` (alternatives, history-design-future, benchmarks (the public version of `docs/benchmarks.md`), FAQ, help, and the format of release-notes).
  - DoD: All 99 rows of the compatibility matrix have a corresponding page (or a reason for "unsupported") (docscheck). The benchmark numbers match `docs/benchmarks.md`. Reviewed.

## For contributors

- [x] **P14-19** Design of contributor documentation — deps: P14-01 — agent: `design` (2026-12-25 done. `docs/design/contributing-docs.md`. D-117 to D-121. OQ-1 to OQ-8 are in progress provisionally under Q-18. P14-34 is added.)
  - Content: Elaborate the "contributing" section of `docs/design/public-docs.md`.
    - Structure: development setup, repository layout, architecture, testing and compatibility, adding features, writing docs, release, and AI-assisted development.
    - Relationship with the internal documents: `docs/design/*` is the source of truth for design, and public pages are summaries and links. Decide what can be public (`docs/harness/*` and `docs/plan/*`: publish, do not publish, or summary only).
    - The contents of public files directly under the root (README, CONTRIBUTING, CODE_OF_CONDUCT, SECURITY, CHANGELOG, and the templates in `.github/`), the contact point for vulnerability reports, the rules for Issues and PRs, and the choice of code of conduct.
  - DoD: The design document exists. Recorded in the decision log.
- [x] **P14-20** Development setup, workflow, and PR — deps: P14-19, P0-04, P14-25 — agent: `docs` (2026-12-25 done. P0-04 has no confirmed green CI run (a push is needed), so the task was started by forcing the dependency. The description of the CI jobs follows `ci.yml`. Confirm green after the push.) (2026-12-25 done. Six contributing pages. Fact-check is P14-26.)
  - Content: `contributing/index`, `setup` (Go version, the list of `make` targets, `golangci-lint`, `uv`, `make ref`), `repository-layout` (root facade, `core/`, `internal/`, and public sub-packages; a summary of `layout.md`), `workflow` (branches, Conventional Commits, PR, review criteria, CI), `dependency-policy`, and `coding-style` (the public version of CLAUDE.md §12).
  - DoD: The steps work in a new environment (P14-27). Reviewed.
- [x] **P14-21** Architecture explanation — deps: P14-19, P4-07 — agent: `docs` (2026-12-25 done. Seven pages, mermaid F3 to F10. Errors in the design docs about the order of cleanup and BackgroundTasks were corrected to match the implementation. Fact-check is P14-26.) (2026-12-25 done)
  - Content: `contributing/architecture/`: design principles; layer mapping (uvicorn, Starlette, Pydantic, FastAPI → each package); the request flow; what is resolved at Build; DI resolution, scopes, and cleanup; `schema/` validation and error text; OpenAPI generation; the goroutine policy. Summarize `docs/design/architecture.md` and `layout.md`, and link to them.
  - DoD: Includes diagrams (mermaid). The summaries do not conflict with the design docs (review).
- [x] **P14-22** Guide to tests, compatibility, and benchmarks — deps: P14-19, P13-01, P13-03 — agent: `docs` (2026-12-25 done. contributing/testing, 4 pages. Fact-check is the cross-cutting review in P14-26.) (2026-12-25 done)
  - Content: `contributing/testing/`: the policy of writing tests first; tests of `examples/`; `compat/` (how to make and update `scenario.json`, `gen.py`, and golden; rules for using the marks `skip`, `unordered_paths`, and `known_openapi_diffs`); comparison with the real FastAPI (`make compat` and `make compat-ref`); fuzz; `testing/synctest`; `-race`; how to take benchmarks (`make bench`) and `docs/benchmarks.md`; the compatibility policy (CLAUDE.md §10) and how to record incompatibilities.
  - DoD: The steps match the actual commands (review).
- [x] **P14-23** Adding features, writing docs, and release — deps: P14-19, P13-07, P14-25, P14-34 — agent: `docs` (2026-12-25 done. Seven pages on adding, plus additions to release and writing-docs. The procedure is `make generate`. Fact-check is P14-26.) (2026-12-25 done)
  - Content: `contributing/adding/`: adding a public API (write in `core/` → `api.txt` → `go generate` → `facadegen -check`), adding a standard middleware, adding a security scheme, adding a type to `schema`, adding a struct tag, how to write decision log entries (ADR), and the decision on compatibility (reproduce or make incompatible). `contributing/writing-docs` (refer to the conventions of P14-03; the steps to add a page, to include examples, and `docscheck`). `contributing/release` (CHANGELOG, tags, pkg.go.dev, and the version policy).
  - DoD: The steps match the actual commands (review).
- [x] **P14-24** AI-assisted development and the harness — deps: P14-19 — agent: `docs` (2026-12-25 done. ai-development.md. Fact-check is the cross-cutting review in P14-26. OQ-7 is Q-18.) (2026-12-25 done)
  - Content: `contributing/ai-development.md` (the equivalent of FastAPI's `ai-development.md`). That this project is developed with sub-agents (design, implementation, test, review, documentation); the roles of `CLAUDE.md`, `PLAN.md`, and `docs/plan/`; what we expect from external contributors who use AI (tests first, check the reference implementation, review is required, responsibility for generated output); and an overview of the harness (a summary of `CLAUDE.md` §15 and §16 and `docs/harness/`).
  - DoD: Does not conflict with the internal operating rules (review).
- [x] **P14-25** Public files at the root and GitHub templates — deps: P14-19, P14-04, P14-34 — agent: `docs` (2026-12-25 done. README (quickstart embedded with docsmacro), CONTRIBUTING, SECURITY, CODE_OF_CONDUCT (Contributor Covenant 3.0), CHANGELOG, NOTICE (translated to English), Issue forms, PR template. Q-18 is provisional.) (2026-12-25 done)
  - Content: `README.md` (overview, features, Quick Start, links to the docs, status and compatibility, license); `CONTRIBUTING.md` (guides readers to the relevant section of the site); `CODE_OF_CONDUCT.md`; `SECURITY.md` (do not write a contact address. Reports are received through GitHub's private vulnerability reporting (Security Advisories). Write the response policy and the supported versions); `CHANGELOG.md` (Keep a Changelog format); `.github/ISSUE_TEMPLATE/` and `PULL_REQUEST_TEMPLATE.md` (checkboxes for tests, compatibility, and documentation). Check `NOTICE` and `LICENSE`.
  - DoD: The README example runs (P14-27). Reviewed. Do not write contact information such as an email address (D-075). The private vulnerability reporting must be enabled in the repository settings (confirm in P14-28, and ask the user to enable it).

## Quality and publication

- [x] **P14-26** Cross-cutting review of all pages — deps: P14-04~P14-25 — agent: `main` (2026-12-25 done. Three independent reviews (contributing: approve; about, compat, migration, root public files, and deployment, cli, reference, graphql, grpc, and how-to: request_changes). All major 2 findings (413 format, description of gRPC-Web), minor, and nit findings fixed. The only remaining `stub: true` is translations.md (P14-29).)
  - Content: The orchestrator runs several independent `fa-reviewer` (Sonnet) instances and divides the work. Check all pages against the final public API, godoc, `docs/compat.md`, and `examples/`. Check whether API names, signatures, default values, and output match; unify terms with the glossary; find duplication and contradictions between pages; check links; check that every row of the compatibility matrix is covered; find missing "Differences from FastAPI" sections; and check security-related descriptions (handling of secrets, comparisons, default limits). Read through the whole thing from the Quick Start as a beginner, and list the places where a reader gets stuck.
  - DoD: Fix until there are no blocker or major findings (`docs`). Then a re-review is running.
- [x] **P14-27** Verification of samples and steps — deps: P14-04, P14-20, P14-25 — agent: `test` (2026-12-25 done. `scripts/docs-smoke` (13 steps. Verifies the Quick Start, First Steps, the setup steps, and examples, using a local replace), `make docs-smoke`, and the `docs-smoke` and `docs-smoke-published` jobs in `docs.yml` (manual only). Zero failures. Run `docs-smoke-published` after publication.)
  - Content: In a new empty directory, run the steps of the Quick Start, the README, and `contributing/setup`, and check that they work (`go mod init`, `go get`, `go run`, `curl`, and `make` targets). Automate them as the `docs-smoke` CI job. Separate the parts that need network access. Confirm that the tests of the `examples/` that all pages include pass.
  - DoD: Runs in CI. If it fails, report it as a defect in the docs or in the implementation.
- [x] **P14-28** Publishing the site — deps: P14-26, P14-27 — agent: `main` (2026-12-25 done)
  - Content: Enable GitHub Pages deployment, and check the public URL, search, links, and consistency with pkg.go.dev. Add mutual links between the README and the site. The public URL is the GitHub Pages default (`https://<owner>.github.io/<repo>/`); no custom domain is used (D-075). Publishing operations (enabling Pages and enabling private vulnerability reporting) change repository settings, so **ask the user before doing them**. **Prerequisite: the repository is public** (the conditions for GitHub Pages, private vulnerability reporting, and blob URL links to internal documents to work. Ask the user). Steps: change the Pages source to GitHub Actions (ask the user), remove `&& false` from `docs.yml`, and run `docscheck -release`. Do this before P13-08 (v0.1.0).
  - DoD: The site is published.
- [ ] **P14-29** Japanese version — deps: P14-28 — agent: `docs`
  - Content: Translate all pages into Japanese under `site/docs/ja/` (D-072: English first, Japanese added). Follow the Japanese translations in the glossary (P14-03). The code is the same (the inclusion sources are the same too). Enable the nav and language switching, and make `docscheck` detect missing translations and outdated versions (pages where the English version was updated but the Japanese version is out of date). Write the translation procedure for contributors (FastAPI's `translations.md` is the model).
  - DoD: Every page has a Japanese version, or the missing ones are listed (missing pages fall back to English and are shown that way). Reviewed. Publishing v0.1.0 (P13-08) needs only the English version (the Japanese version can follow after publication).
- [ ] **P14-33** Evaluate migration from mkdocs-material to Zensical — deps: P14-28 — agent: `design`
  - Content: mkdocs-material's maintenance ends on 2027-05-05 (official announcement). Evaluate the cost and timing of moving to Zensical. **Before 2027-05-05**, record in the decision log either the migration plan or the reason not to migrate. The "Zensical compatibility constraints" in `docs/design/public-docs.md` §3.8 (plugins are search only; inclusion and multiple languages are preprocessing in Go) were written with this in mind, so the change is expected to be mainly settings and theme.
  - DoD: The evaluation and the decision are in the decision log.

## Requests for other phases (from `docs/design/public-docs.md` §8.1. The orchestrator puts them into the request when each task starts)
- [x] **P14-34** README embedding and checks of public documents (C18, C19, C20) — deps: P14-19 — agent: `impl` (2026-12-25 done. `docsmacro readme`, C18 to C20, tests, and fuzz. Zero violations on the public pages. The 3 items in NOTICE were resolved in P14-25.) (2026-12-25 done)
  - Content: Following `docs/design/contributing-docs.md` §9.2 and §10, implement `docsmacro readme [-check]` (embeds the `examples/quickstart` region between the begin and end markers in the README); docscheck C18 (the README region matches the expanded output of the example); C19 (public pages and public files at the root have no internal IDs, design-document symbols, or operating terms); and C20 (each `make <target>` written in a page exists in the `Makefile`). Each has positive and negative tests. Include them in `make docs-check`. Add the C19 rules to `writing-docs.md`.
  - DoD: The three checks and `docsmacro readme` have tests. Zero errors in the current `site/docs/en/`.

The examples that the public docs include are written by the feature tasks (the Depends column in appendix A is the source of truth).
- P4-06: `separate-openapi-schemas`. P6-06: `security-oauth2-scopes`, `authentication-error-status-code`. P7-12: `static-files`, `templates`, `using-request-directly`, `wsgi`, `custom-request-and-route`, `frontend`, `settings`. P9-06: `websockets`, `testing-websockets`. P12-01: `opentelemetry`. P11-01: assignment of the examples for the gRPC standard mode and code-first. P5-09: `additional-status-codes`, `response-directly`. P12-05 changes to `impl→docs` and creates `examples/testing`, `debugging`, and `async-tests` (the text is in P14-09 and P14-11).
- P13-01: Make the results table in `docs/benchmarks.md` a region that does not depend on language (`<!--docs:start results-->`), so that the public site can include it.
- Rename `examples/events` to `lifespan`, and `testing-events` to `testing-lifespan` (optional).
