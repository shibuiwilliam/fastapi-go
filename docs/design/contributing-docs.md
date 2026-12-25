# Design of the contributor documentation (P14-19)

- Status: design (P14-19, 2026-12-25). The proposed additions to the decision log are in §12. Items that need confirmation from the user are in §13 (Open Questions).
- Scope: the `contributing/` chapter of the public site (28 pages), the public files at the root (`README.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `CHANGELOG.md`, `NOTICE`), the Issue and PR templates in `.github/`, and how far the internal documents are covered on the public pages.
- Premises (decided. This document does not change them): D-071 (internal documents are not copied. They are summarized and linked, and facts are limited to `api.md`, `compat.md`, godoc, and `examples/`), D-072 (the public site is mainly in English, with Japanese added, using mkdocs-material and GitHub Pages), D-075 (no custom domain. `SECURITY.md` and `CODE_OF_CONDUCT.md` do not contain contact information such as email, and vulnerabilities are received through GitHub's private vulnerability reporting), D-077 to D-082 (the structure, inclusion, writing rules, public scope, and footer of `public-docs.md`, and that the repository is public), D-084 (the verification levels), D-109 (the compatibility policy for v0.x), D-110 (no performance multiples are written), D-114 (the index of the reference is generated from godoc).
- This document elaborates [`public-docs.md`](public-docs.md) §7 and appendix A.10. The rules of `public-docs.md` (the page policy in §1.2, inclusion in §4, checks in §5, and writing rules in §6) apply as they are, and are not repeated here.
- When to read: when writing P14-20 to P14-25, when implementing P14-34 (the new task in §11.2), for the cross-cutting review in P14-26, for the pre-publication check in P14-28, and when translating `contributing/` in P14-29.
- Primary sources used as the basis (checked on 2026-12-25):
  - Repository: `Makefile` (all targets and their `##` descriptions), `.github/workflows/ci.yml`, `docs.yml`, `autobahn.yml`, `.golangci.yml` (depguard rules), `go.mod`, `docs/release.md`, `CHANGELOG.md`, `README.md`, `NOTICE`, `LICENSE`, `scripts/verify-quick` and `scripts/fuzz-short`, `compat/doc.go`, `tools/bench/README.md`, `site/mkdocs.yml` (nav, the mermaid custom fence), `site/docs/en/contributing/**` (current state), `site/docs/en/index.md`, `.claude/agents/*.md` and `.claude/settings.json`.
  - FastAPI: `.ref/fastapi/docs/en/docs/contributing.md` (the current version only links to an external page), `management.md`, `help-fastapi.md`, `ai-development.md`, `translations.md`, and `.ref/fastapi/.github/ISSUE_TEMPLATE/` and `DISCUSSION_TEMPLATE/`. The external guide (Contributing on tiangolo.com: handling of AI and automated contributions, features start from a Discussion, and non-members do not change dependency files).
  - Contributor Covenant: the text of 3.0 (section structure, `[NOTE: describe your means of reporting here.]`, CC BY-SA 4.0), and the text of 2.1 (`[INSERT CONTACT METHOD]`). The official site's "Latest Version" points to 3.0.
  - GitHub Docs: settings for private vulnerability reporting (the owner of a public repository enables it under Settings → Advanced Security. The report form can be changed with `.github/VULNERABILITY_REPORT.yml`), and the settings for reported content (reports to maintainers), which can be used **only in public repositories owned by an organization**.

---

## 0. Conclusions

1. **The pages stay the 28 pages of appendix A.10** (the paths, H1s, and nav order do not change). The 25 stub pages get their text written. The already written `writing-docs.md` (P14-03) is reused, and only the missing sections are added. `translations.md` is written by P14-29 (§3.1).
2. **Public scope**: `CLAUDE.md` and `docs/design/*` are summarized in English and linked. `docs/harness/*` is summarized on one page, `ai-development.md`, and linked there. `PLAN.md` and `docs/plan/decisions.md` are **linked only** (the roadmap and the decision log). The rest of `docs/plan/` (tasks, risks, backlog) is not linked (§2.2).
3. **Public pages do not use internal IDs or operational terms** (`D-xxx`, `P13-10`, `PH-12`, `Q-17`, `R-12`, orchestrator, wave, T1 to T3, R0 to R2). The new check C19 stops them mechanically (§2.3, §10).
4. **External contributors do not edit `PLAN.md` or `docs/plan/**`.** A change that needs a record in the Japanese internal documents (`docs/compat.md`, `docs/design/*`) is recorded by the maintainers if the PR explains it in English (§2.5).
5. **The public files at the root are in English.** The README is written by hand, and the Go code is embedded from `examples/quickstart` with `docsmacro readme` (this replaces the "generate from index.md" option in `public-docs.md` §4.6, and redefines C18. §9.2, §10). `CONTRIBUTING.md` is a short entry point to the site.
6. **Vulnerabilities are received only through private vulnerability reporting** (D-075). **Contributor Covenant 3.0** is recommended as the code of conduct (to be confirmed). The reporting channel is limited to GitHub's means. For repositories under a personal account, the document states that the "private report to maintainers" feature cannot be used, and asks for confirmation (§9.4, OQ-1 and OQ-2 in §13).
7. **Issues use four YAML forms** (bug, difference from FastAPI, feature proposal, documentation) and `config.yml` (blank issues are disabled, and vulnerabilities are directed to private reporting). The **PR template** has checklist items for tests, compatibility, public API, documentation, CHANGELOG, dependencies, license, and AI use (§9.8, §9.9).
8. **New task P14-34 (impl)**: `docsmacro readme` (marker method) and C18, the check C19 for internal IDs, and the check C20 for the existence of `make` targets (§10, §11.2).

---

## 1. Readers, goals, and scope

### 1.1 Readers

| Reader | Typical work | Pages to read mainly |
|---|---|---|
| First-time contributor | Fixing typos, fixing small bugs, reporting differences from FastAPI | `contributing/index.md`, `setup.md`, `workflow.md`, and the root `CONTRIBUTING.md` |
| Contributor adding a feature | Adding a new tag, middleware, security scheme, or public API, and fixing compatibility | `repository-layout.md`, `architecture/*`, `testing/*`, `adding/*` |
| Contributor using AI | Making changes with Claude Code and similar tools | `ai-development.md` (and each page above) |
| Maintainers and the sub-agents of this project | The internal documents (`CLAUDE.md`, `docs/design/*`) are the authority. The public pages are assumed not to be read | — |

### 1.2 Goals and non-goals

- Goals:
  1. A reader can get from clone to a state where `make verify` passes, using only the public pages without getting lost (P14-27 runs this to confirm).
  2. The **reasons** for the rules come across (matching observable behavior with FastAPI, standard library only, resolving everything at startup), and the reasons for review sending changes back are known in advance.
  3. The Japanese internal documents remain the single source of truth, and the key points are passed on to English readers (D-081).
- Non-goals:
  - Translating the internal design documents. The English pages are summaries, and details link to the original (Japanese).
  - Explaining the internal specification of the harness (hook input and output, validation of the report JSON). External contributors need only to know "what is protected" and "what is expected".
  - Large-scale community management (teams, Experts, translation coordinators). It is sized to the scale at v0.1.0 (the same decision as not creating `fastapi-people.md` in `public-docs.md` §1.4).

### 1.3 Relation to FastAPI's corresponding pages

| FastAPI | This project | Treatment |
|---|---|---|
| `contributing.md` (the current version only links to an external guide) | `contributing/index.md` and the whole chapter | Replaced. The contents of the guide (discuss first, handling of dependency files, handling of AI, tests run the examples in the docs) are incorporated into each page of this document |
| `management.md` (Owner, Team) | The "How the project is run" section of `contributing/index.md` | Maintainers, decision records, roadmap, and the key points and links for AI-assisted development |
| `help-fastapi.md` | `about/help.md` (P14-18) | The authority for the user-facing "where to ask questions and report" is `about/help.md`. `contributing/index.md` links there and does not duplicate the channels |
| `translations.md` | `contributing/translations.md` (P14-29) | Out of scope for this document (§3.1) |
| `ai-development.md` (about having an AI agent write a FastAPI app) | `contributing/ai-development.md` | The purpose differs (`public-docs.md` §1.4). It describes this project's development setup and what is expected of contributors who use AI (§8) |

---

## 2. Public scope and its relation to the internal documents

### 2.1 Principles

- As in D-081, internal documents are not copied or rendered on the public site. Instead, they get **an English summary and a link to the GitHub blob URL (`main`)**. Add `(Japanese)` after the link text (`public-docs.md` §6.6).
- The repository becomes public (D-082). All tracked files can be read on GitHub. This section decides how far the site summarizes and where it leads readers. It does not hide files.
- Level of summary: write in English down to the **rules a contributor needs to decide what to do** (what, in what order, and why). Leave the details of the basis, rejected options, history, and tables of measured values to the original.

### 2.2 Treatment of each document

"Summary" means an English summary is written on the public page and linked to the original. "Link" means only a link, without a summary. "None" means not linked from the public pages.

| Internal document | Treatment | Public page | Notes |
|---|---|---|---|
| `CLAUDE.md` §2 (reference implementations) | Summary | `setup.md` (`make ref`), `testing/compat.md` | The version and commit table is the same as the fixed values in `Makefile` |
| `CLAUDE.md` §3 and §7 | Summary | `architecture/index.md`, `architecture/concurrency.md` | |
| `CLAUDE.md` §10 | Summary | `testing/index.md`, `testing/compat.md`, `adding/decisions.md` | The full list of items that must match exactly is written in English |
| `CLAUDE.md` §11 and §12 | Summary | `setup.md`, `workflow.md`, `dependency-policy.md`, `coding-style.md` | |
| `CLAUDE.md` §13 and §14 | Summary | `adding/decisions.md`, `adding/public-api.md` | "`PLAN.md` is edited only by the maintainers" is rephrased for external readers (§2.5) |
| `CLAUDE.md` §15 and §16 | Summary | `ai-development.md` | Model versions are not written as fixed values on the public page (§8.4) |
| `docs/README.md` | None | — | An index for agents |
| `docs/design/architecture.md`, `layout.md` | Summary (diagrams are redrawn) | `repository-layout.md`, `architecture/*` | |
| `docs/design/api.md` | Summary (§4, §5, §8.3, §8.4, §9, §14, §15) | `architecture/*`, `adding/*`, `release.md` | Not used as the basis for user-facing pages (`public-docs.md` §7) |
| `docs/design/graphql.md`, `grpc.md`, `union.md`, `schema-naming.md`, `telemetry.md`, `cli.md`, `vet.md` | Link | The relevant parts of `architecture/*` and `adding/*` | |
| `docs/design/api-review.md` | None | — | The authority for naming rules is `api.md` §14. This is a document about history, so it is not linked |
| `docs/design/doc-structure.md` | None | — | The structure of the internal documents (for agents) |
| `docs/design/public-docs.md` | Link | `writing-docs.md` (existing) | For the procedure of adding a page row to appendix A |
| `docs/design/contributing-docs.md` (this document) | None | — | It is the design of the public pages, and readers do not need it |
| `docs/compat.md` | Summary | `compatibility/*` (P14-18), `testing/compat.md` (how to record) | |
| `docs/reference/*.md` | Link | `testing/compat.md`, `architecture/schema-and-validation.md`, `adding/schema-type.md` | Research notes (Japanese) |
| `docs/benchmarks.md` | Summary (procedure) and inclusion (the result section) | `testing/benchmarks.md`, `about/benchmarks.md` | Do not write multiples in the body text (D-110) |
| `docs/conformance.md`, `conformance-websocket.md` | Link | `testing/index.md` | |
| `docs/release.md` | Summary | `release.md` | Only maintainers create tags |
| `docs/harness/orchestration.md`, `design.md` | Summary (one page) | `ai-development.md` | Only the scope of §8.1 |
| `PLAN.md` | Link | `contributing/index.md`, `about/history-design-future.md` (P14-18) | Do not copy progress numbers or phase names |
| `docs/plan/decisions.md` | Link | `adding/decisions.md`, `contributing/index.md` | Do not write the ID of individual decisions |
| `docs/plan/tasks-*.md`, `risks.md`, `backlog.md` | None | — | They can be reached from `PLAN.md`. They are not individually pointed to on the public pages |
| `.claude/agents/*.md`, `.claude/settings.json` | Summary (only their existence, roles, and safety notes) | `ai-development.md` | Do not copy the contents |
| `tools/harness`, `scripts/harness` | Summary (role only) | `ai-development.md`, `setup.md` (because `make verify` calls `plan lint`) | |
| `.harness/`, `.ref/` | `.ref/` is explained in `setup.md`. `.harness/` is not covered | | Both are already in gitignore |
| `NOTICE`, `LICENSE` | `about/license.md` (P14-18) | | §9.7 |

### 2.3 Do not write internal IDs or operational terms

Do not write the following in the public pages (`site/docs/**`) or in the public files at the root that users read (`README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, and the public section of `CHANGELOG.md`).

| Target | Example | Reason | Check |
|---|---|---|---|
| IDs of decisions, tasks, questions, and risks | `D-109`, `P13-10`, `PH-12`, `Q-17`, `R-12` | They mean nothing to English readers, and they cannot be traced without reading the original (Japanese). IDs are not reassigned internally, but if they are fixed on public pages, the pages cannot keep up with a decision being withdrawn or replaced (a new D-xxx entry) | C19 (§10) |
| Decision symbols in the design documents | `L-5`, `G-4`, `RPC-3`, `AR-1`, `U-1`, `R-1` to `R-12` (naming rules), `C-1` | Same as above | C19 targets symbols of 2 to 3 characters followed by a number (§10) |
| Operational terms | orchestrator, wave, T1/T2/T3, R0/R1/R2, brief, harness-report | Internal concepts of the harness. They are confused with external procedures | Review (C19 detects `T[123]` and `R[012]` as words) |
| References by internal section number only | "see CLAUDE.md §12" | A section number is a position inside the Japanese original. A link is enough | Review. When writing, use the form "[section 12 of CLAUDE.md](…/CLAUDE.md) (Japanese)" |

- Exceptions: the `Facts` column in appendix A, the notes in `docs/compat.md`, and internal documents such as this one. HTML comments (`<!-- … -->`) on public pages are also excluded (writers may write IDs in their notes).
- How to write: state the content of the decision in English, and link to the whole decision log as the basis ("Decisions are recorded in the [decision log](…/docs/plan/decisions.md) (Japanese)."). Do not add anchors to individual decisions.

### 2.4 Language

| Target | Language | Basis |
|---|---|---|
| Public site `contributing/` | English (a Japanese version is added in P14-29. `contributing/` is not put in the group of sections that are not translated) | D-072 |
| Public files at the root (README, CONTRIBUTING, CODE_OF_CONDUCT, SECURITY, CHANGELOG, NOTICE) and the templates in `.github/` | **English** (no Japanese README is provided. Japanese readers go to the Japanese site from P14-29) | An extension of D-072. GitHub and pkg.go.dev display the README. Open question OQ-6 |
| Issues, PRs, Discussions | English is recommended, and Japanese is also accepted | Some current users are Japanese speakers. The template text is in English |
| Commit messages, code, godoc | English | `CLAUDE.md` §12 |
| Internal documents (`CLAUDE.md`, `PLAN.md`, `docs/`) | Remain in Japanese | `CLAUDE.md` §12 |

### 2.5 Boundary between external contributors and internal operations

Internal operations (`CLAUDE.md` §13 and §15, `docs/harness/*`) state that "only the orchestrator (the main session) handles `PLAN.md`, `docs/plan/**`, the decision log, commits, and pushes." For external PRs, this is rephrased as follows, and written on the public pages (`workflow.md`, `adding/decisions.md`, `ai-development.md`) and in the PR template.

| File | In an external PR | Instead |
|---|---|---|
| `PLAN.md`, `docs/plan/**` | Do not edit | Maintainers record tasks and decisions. Write design choices in the "Decisions" field of the PR |
| `docs/compat.md` (Japanese) | No need to edit (welcome if written in Japanese) | If differences from FastAPI are written in English in the "Compatibility notes" field of the PR, the maintainers record them in §4 |
| `docs/design/*` (Japanese) | Same as above | Write design proposals in English in an Issue. If adopted, the maintainers reflect them in the design documents |
| `site/docs/en/**`, `examples/**`, `CHANGELOG.md` | Edit (part of the PR) | — |
| `tools/facadegen/api.txt`, generated files, `surface.txt`, `site/docs/en/reference/*` (generated areas) | If the public API changes, update them together | §7.2 |
| `.claude/**`, `tools/harness/**` | Do not change, as a rule (discuss harness changes in an Issue in advance) | They run as hooks in the maintainers' development environment (§8.3) |
| `go.mod`, `go.sum`, `site/uv.lock`, `compat/python/uv.lock` | Discuss adding a dependency in an Issue in advance | The dependency policy (§4.5). It avoids supply chain risk (the same view as the FastAPI guide) |

---

## 3. Page structure

### 3.1 Page list and treatment of existing pages

`site/docs/en/contributing/` has the 28 pages created by P14-02 (as of 2026-12-25). Only `writing-docs.md` has body text (P14-03, 120 lines). The remaining 27 pages are stubs with only the front matter `stub: true` and an H1.

| ID | Path | H1 (use as it is) | Owner | Current state | Treatment |
|---|---|---|---|---|---|
| CT-01 | contributing/index.md | Contributing | P14-20 | stub | Write the body (§4.1) |
| CT-02 | contributing/setup.md | Development Setup | P14-20 | stub | Write the body (§4.2) |
| CT-03 | contributing/repository-layout.md | Repository Layout | P14-20 | stub | Write the body (§4.3) |
| CT-04 | contributing/workflow.md | Development Workflow | P14-20 | stub | Write the body (§4.4) |
| CT-05 | contributing/dependency-policy.md | Dependency Policy | P14-20 | stub | Write the body (§4.5) |
| CT-06 | contributing/coding-style.md | Coding Style | P14-20 | stub | Write the body (§4.6) |
| CT-07 | contributing/architecture/index.md | Architecture | P14-21 | stub | Write the body (§5.1) |
| CT-08 | contributing/architecture/request-flow.md | Request Flow | P14-21 | stub | Write the body (§5.2) |
| CT-09 | contributing/architecture/build.md | Build and Startup | P14-21 | stub | Write the body (§5.3) |
| CT-10 | contributing/architecture/dependency-injection.md | Dependency Injection Internals | P14-21 | stub | Write the body (§5.4) |
| CT-11 | contributing/architecture/schema-and-validation.md | Schema and Validation | P14-21 | stub | Write the body (§5.5) |
| CT-12 | contributing/architecture/openapi.md | OpenAPI Generation | P14-21 | stub | Write the body (§5.6) |
| CT-13 | contributing/architecture/concurrency.md | Concurrency | P14-21 | stub | Write the body (§5.7) |
| CT-14 | contributing/testing/index.md | Testing | P14-22 | stub | Write the body (§6.1) |
| CT-15 | contributing/testing/compat.md | Compatibility Tests | P14-22 | stub | Write the body (§6.2) |
| CT-16 | contributing/testing/fuzz-race-synctest.md | Fuzzing, Race Detection, and synctest | P14-22 | stub | Write the body (§6.3) |
| CT-17 | contributing/testing/benchmarks.md | Benchmarks | P14-22 | stub | Write the body (§6.4) |
| CT-18 | contributing/adding/index.md | Adding Features | P14-23 | stub | Write the body (§7.1) |
| CT-19 | contributing/adding/public-api.md | Adding Public API | P14-23 | stub | Write the body (§7.2) |
| CT-20 | contributing/adding/middleware.md | Adding Middleware | P14-23 | stub | Write the body (§7.3) |
| CT-21 | contributing/adding/security-scheme.md | Adding a Security Scheme | P14-23 | stub | Write the body (§7.4) |
| CT-22 | contributing/adding/schema-type.md | Adding a Schema Type | P14-23 | stub | Write the body (§7.5) |
| CT-23 | contributing/adding/struct-tag.md | Adding a Struct Tag | P14-23 | stub | Write the body (§7.6) |
| CT-24 | contributing/adding/decisions.md | Recording Decisions | P14-23 | stub | Write the body (§7.7) |
| CT-25 | contributing/writing-docs.md | Writing Documentation | P14-03 (additions in P14-23) | **Written** | **Reuse**. Add only the section in §7.8. Do not change existing sections or ids (they are needed for the Japanese anchors and for links from other pages) |
| CT-26 | contributing/translations.md | Translations | P14-29 | stub | Out of scope for this document (`public-docs.md` §2.7) |
| CT-27 | contributing/release.md | Releasing | P14-23 | stub | Write the body (§7.9) |
| CT-28 | contributing/ai-development.md | AI-Assisted Development | P14-24 | stub | Write the body (§8) |

- Do not add or remove pages (follow P-6 in §1.2. When needed, fix appendix A first). Candidate additions considered and the conclusions:
  - An independent page on "compatibility decisions" → make it a section of `adding/decisions.md` (because it is read together with the decision records).
  - An independent page on "Issue and PR conventions" → make it a section of `workflow.md`.
  - `SUPPORT.md` (the support file that GitHub recognizes) → do not create it. The authority for the support channel is `about/help.md`.
- Use the H1s of the stubs as they are (`writing-docs.md` does not refer to the H1s of other pages, so changing them would not break anything, but there is no reason to change them).

### 3.2 Common skeleton

```text
# <H1>                                         ← Remove the stub front matter (stub: true). Do not write other front matter either

<1 to 2 sentences: what the reader can do after this page>

## Before you start { #before-you-start }      ← only if there are prerequisites (required tools, pages to read)
## <body section> { #... }                     ← as in the tables of contents in §4 to §8
## Where the rules live { #where-the-rules-live }  ← a list of links to the original (with (Japanese)). Place it only on pages that summarize
```

- Do not add a "Differences from FastAPI" section (every entry in the `Differences` column of appendix A.10 is `—`, and C06 does not apply). When a comparison with FastAPI is needed, write it in the body with a `/// fastapi` admonition.
- Procedures use a numbered list, and commands go in a `sh` block (no `$` prompt). Output goes in a separate `text` block (`public-docs.md` §6.4).
- As a rule, do not place Go code blocks (§3.3).

### 3.3 What no page may write

1. Internal IDs and operational terms (§2.3, C19).
2. Facts that the sources in the `Facts` column of appendix A do not support (`public-docs.md` §6.9, item 5). In particular, do not write commands, target names, versions, or default values from memory. Do not fill in missing facts by guessing. Report them in `followups`.
3. Performance multiples (such as "N times faster"). Numbers only link to `about/benchmarks.md` and `docs/benchmarks.md` (D-110, item 6 of `docs/release.md` §2).
4. Personal contact details (email, social media). Maintainers are shown only by their GitHub account name (`<owner>`, the same as the module path in go.mod) (D-075).
5. Commitments that are not decided (response days for vulnerabilities, review days, support periods). Quote only the wording decided in `SECURITY.md` (§9.5, OQ-3).
6. Hand-written multi-line Go code. Many of the things the `contributing/` pages want to show are internal code in `core/` and `tools/`, which is outside the inclusion roots (`examples/`, golden, `snippets/`, and others. `public-docs.md` §4.1). Use one of the following.
   - For one line, use inline code (`` `type App = core.App` ``).
   - File formats (lines of `api.txt`, excerpts of `scenario.json`, markers) use a `text` or `json` block (the language matches the actual content).
   - If a Go fragment is really needed, add it with a reason to `site/docscheck/allow-go-blocks.txt` and confirm it in review (C09).
7. Pasting a literal translation of text from the internal documents. Summarize and link to the original (D-081).
8. Instructions for bypassing the harness (disabling hooks, `--no-verify`, and so on).

### 3.4 Diagrams (mermaid)

- `site/mkdocs.yml` has a mermaid custom fence in `pymdownx.superfences`. The language `mermaid` is on the C09 allow list. Diagrams are **drawn in mermaid, not as images** (this avoids the C12 image limit and the translation effort, and the diffs can be reviewed).
- Only `flowchart` and `sequenceDiagram` are used as diagram types (new diagram types that depend on the mermaid version bundled with mkdocs-material are avoided). Up to 15 nodes per diagram. Labels are in English (the Japanese version may translate the labels. C15 compares only the number and language of code blocks).
- Diagrams redraw the diagrams of the design documents, and they **must not contradict the design documents** (DoD of P14-21. Checked in review). Do not write a "source" line under a diagram (links to the original are collected under "Where the rules live").
- List of diagrams (owner and page):

| Diagram | Page | Type | Source | Content |
|---|---|---|---|---|
| F1 | `repository-layout.md` | flowchart TB | `layout.md` §3.3 | Layers L0 to L6 (user code → root `fastapi` → `core` → `internal/depgraph`, `internal/params`, `internal/conninfo` → `core/datastructures`, `responses`, `exceptions`, `di` → `schema`, `openapi`, `internal/*`). `internal/dispatch` (the request-time router and the reverse-URL lookup) sits next to `internal/depgraph` in the same layer |
| F2 | `workflow.md` | flowchart LR | §4.4 | Issue → fork, branch → tests first → `make verify` → PR → CI → review → squash merge |
| F3 | `architecture/index.md` | flowchart LR | `architecture.md` §4.1 | Python layers (uvicorn, ASGI, Starlette, Pydantic, FastAPI) → Go packages (`uvicorn/`, `net/http`, `core`, `internal/routing`, `middleware/`, and others, `schema/`, `core`, `openapi/`, `security/`, `fastapitest/`) |
| F4 | `architecture/request-flow.md` | flowchart TB | `architecture.md` §4.3 | Nesting of `uvicorn.Server` → ServerError → ExceptionTelemetry → AppBodyLimit → user middleware → Exception → ExitStack → Router → Route |
| F5 | `architecture/request-flow.md` | sequenceDiagram | `architecture.md` §4.3 | Inside a route: read the body → resolve dependencies → handler → serialize → cleanup at function scope → send → BackgroundTasks → cleanup at request scope (`api.md` §5.2.3. When there are no tasks, after sending) |
| F6 | `architecture/build.md` | flowchart LR | item 3 of `CLAUDE.md` §3, `api.md` §5.2.1 and §8.3 | Registration (routes, providers, options) → triggers of `Build()` (the first request, `uvicorn.Run`, TestClient, output of OpenAPI) → outputs (route table, dependency graph, codecs, OpenAPI) → serving. Errors are collected into one `error` |
| F7 | `architecture/dependency-injection.md` | flowchart TB | `api.md` §5.2 to §5.2.3 | Example DAG (handler ← A ← B, A ← C), with notes on the resolution order and the reverse cleanup order |
| F8 | `architecture/schema-and-validation.md` | flowchart LR | D-112 (b), `api.md` §2.2 | JSON body → single-pass decoding (complete on success) → if not accepted, the tree path → `detail` with 422 (422 is the same on either path) |
| F9 | `architecture/openapi.md` | flowchart LR | `api.md` §8.3, `CLAUDE.md` §10 | Route description → operation (derivation of operationId and summary) → schema (components, sorted) → removal of null → JSON that keeps the key order |
| F10 | `architecture/concurrency.md` | flowchart TB | `architecture.md` §7 | A goroutine per connection → handler, the task registry of App → BackgroundTasks, stream producers, and the owner and exit path of each (ctx cancel, graceful shutdown) |
| F11 | `testing/compat.md` | flowchart LR | `compat/doc.go`, `compat/python/gen.py` | `compat/cases/<page>/<variant>/` (a Python app and `scenario.json`) → `make compat` (uv, the real FastAPI) → `compat/testdata/golden/` → `go test ./compat/...` compares with the Go App |

### 3.5 Proposed replacement for appendix A.10 (`Facts` and `Depends` columns)

Paths, IDs, and `Task` do not change (they do not affect C05 or nav). Only `Facts` and `Depends` are aligned with this document. **This table does not carry the `docscheck:pages` marker** (`docscheck` reads only appendix A of `public-docs.md`). The orchestrator replaces the corresponding cells of appendix A.10 in `public-docs.md`.

| ID | Facts (new) | Depends (new) |
|---|---|---|
| CT-01 | contributing-docs.md §4.1; CLAUDE.md §13 to §15 (summary); `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md` (P14-25); PLAN.md, docs/plan/decisions.md (links only); `LICENSE` | P14-19, P14-25 |
| CT-02 | contributing-docs.md §4.2; CLAUDE.md §2, §11, §12; `Makefile`; `go.mod`; `.github/workflows/ci.yml`, `docs.yml`; `.golangci.yml`; `site/.python-version`, `compat/python/.python-version`; docs/release.md §3 | P14-19, P0-04 |
| CT-03 | contributing-docs.md §4.3; layout.md §0, §2.4, §3.2 to §3.6; architecture.md §4.2; `.golangci.yml` (depguard) | P14-19 |
| CT-04 | contributing-docs.md §4.4, §9.9, §9.10; CLAUDE.md §11, §12; `.github/workflows/*.yml`; `.github/PULL_REQUEST_TEMPLATE.md` (P14-25) | P14-19, P14-25, P0-04 |
| CT-05 | contributing-docs.md §4.5; CLAUDE.md §12 (dependency policy); `.golangci.yml` (depguard); `go.mod`; `cmd/fastapi-go-vet/go.mod`; `examples/*/go.mod`; D-079, D-092, D-093, D-095, D-102 | P14-19 |
| CT-06 | contributing-docs.md §4.6; CLAUDE.md §3, §12; api.md §14; layout.md §4.3 | P14-19 |
| CT-07 | contributing-docs.md §5.1; CLAUDE.md §3; architecture.md §1, §4.1, §6 | P14-19 |
| CT-08 | contributing-docs.md §5.2; architecture.md §4.3; api.md §6, §7, §9.4 | P14-19 |
| CT-09 | contributing-docs.md §5.3; CLAUDE.md §3, items 3 and 7; api.md §3, §5.2.1, §8.3; architecture.md §7, item 9 | P14-19 |
| CT-10 | contributing-docs.md §5.4; api.md §5 to §5.4; architecture.md §7, items 2 to 4; D-076 | P14-19 |
| CT-11 | contributing-docs.md §5.5; api.md §2.2, §4, §15.2; reference/pydantic.md (link); schema-naming.md; union.md; D-112 | P14-19 |
| CT-12 | contributing-docs.md §5.6; api.md §8.3, §8.4; CLAUDE.md §10; compat §4.13; D-067 | P14-19, P4-07 |
| CT-13 | contributing-docs.md §5.7; architecture.md §7; CLAUDE.md §7; api.md §5.2.6; D-107, D-108, D-112 | P14-19 |
| CT-14 | contributing-docs.md §6.1; CLAUDE.md §10, §11, §12 (tests); orchestration.md §15.5 (do not write the names of the levels); `Makefile`; `.github/workflows/ci.yml`; docs/conformance.md | P14-19 |
| CT-15 | contributing-docs.md §6.2; CLAUDE.md §10; compat §1, §2, §4.46; `compat/doc.go`, `compat/golden/doc.go`, `entry.go`, `case.go` (the format and markers of `scenario.json`), `compat/python/gen.py`, `check_ref_tests.py`; Makefile (`compat`, `compat-ref`); `ci.yml` (compat job) | P14-19, P13-01 |
| CT-16 | contributing-docs.md §6.3; CLAUDE.md §12; `scripts/fuzz-short`; `ci.yml` (fuzz job); `internal/racecheck`; D-113 | P14-19, P13-03 |
| CT-17 | contributing-docs.md §6.4; docs/benchmarks.md §2, §5, §6, §10; Makefile (`bench`, `bench-quick`, `bench-median`, `bench-compare`); `tools/bench/README.md`; D-110 | P14-19, P13-01 |
| CT-18 | contributing-docs.md §7.1 | P14-19 |
| CT-19 | contributing-docs.md §7.2; layout.md §2.4, §3.5, §3.6; api.md §14, §15; CLAUDE.md §14; Makefile (`generate`, `facade-check`, `docs-ref`); D-061, D-114 | P14-19, P13-07 |
| CT-20 | contributing-docs.md §7.3; api.md §9; godoc `middleware`; architecture.md §4.3 | P14-19 |
| CT-21 | contributing-docs.md §7.4; api.md §2.3, §5.4; CLAUDE.md §10; D-065 | P14-19 |
| CT-22 | contributing-docs.md §7.5; api.md §2.2; reference/pydantic.md §0.3 (link); schema-naming.md | P14-19 |
| CT-23 | contributing-docs.md §7.6; api.md §4; compat §4.8; vet.md; D-093 | P14-19 |
| CT-24 | contributing-docs.md §7.7, §2.5; CLAUDE.md §10, §13, §14; docs/plan/decisions.md (link) | P14-19 |
| CT-25 | public-docs.md §4 to §6; contributing-docs.md §7.8; D-114 | P14-01 (additions in P14-23 and P14-34) |
| CT-26 | (no change) | (no change) |
| CT-27 | contributing-docs.md §7.9; docs/release.md; api.md §15; `CHANGELOG.md`; public-docs.md §3.6 | P14-19, P14-25 |
| CT-28 | contributing-docs.md §8; CLAUDE.md §11, §13, §15, §16; orchestration.md §15.2, §15.3, §15.5; harness/design.md §16.1, §16.3, §16.7, §16.9; `.claude/agents/*.md`, `.claude/settings.json` | P14-19 |

(In this table, "this document" refers to `public-docs.md`. It follows the existing style of appendix A.)

### 3.6 Mapping to the automated checks (overview)

| Check | Meaning in `contributing/` |
|---|---|
| C01 include | `contributing/` uses almost no inclusion. Only `{* snippets/... *}` is used |
| C02 golden | Not used |
| C03 links | Blob URLs to internal documents (`https://github.com/<owner>/fastapi-go/blob/main/<path>`) and tree URLs of directories must exist in the repository. **A link to a public file at the root (such as `CODE_OF_CONDUCT.md`) fails C03 unless that file has been created first** (this is why the deps are added in §11.1) |
| C04 nav, C05 pages | Unchanged, because no pages are added |
| C06 compat | Out of scope (the `Differences` column is `—`) |
| C07 examples | Out of scope (not included) |
| C08 headings | Explicit ids on h2 to h4. Use the ids of the tables of contents in §4 to §8 |
| C09 code | Use `sh`, `text`, `json`, `yaml`, `mermaid`, `diff`. Hand-written `go` is not allowed (item 6 of §3.3) |
| C10 glossary, C11 style | Applied as they are |
| C12 images | No images are used (mermaid) |
| C13 front matter, C16 stub | Remove `stub: true`. An error if it remains with `-release` |
| C14 reference | `adding/public-api.md` explains it as a procedure (a public API that is added appears in the reference) |
| C15 i18n | From P14-29 onward |
| C18 readme (redefined) | The code section of the README matches `examples/` (§10) |
| C19 internal-ids (new) | Detects the IDs and terms of §2.3 in the public pages and the public files at the root (§10) |
| C20 make-targets (new) | `make <target>` in the `sh` blocks and inline code of the pages exists in `Makefile` (§10) |

---

## 4. P14-20 Development environment, workflow, and PRs

Sources of the facts this section depends on: `Makefile` (the target names and `##` descriptions are authoritative. `make help` lists them), `CLAUDE.md` §2, §11, §12, `docs/release.md` §3 (`go.work`), `.github/workflows/ci.yml`, `docs.yml`, `autobahn.yml`, `.golangci.yml`, `go.mod`.

### 4.1 contributing/index.md (CT-01)

- Purpose: the entry point of the chapter. It leads readers, by type of contribution, to the next page to read, and gives the key points on security, code of conduct, license, and operation. It is positioned as the combination of FastAPI's `contributing.md` and `management.md`.
- Table of contents:
  - `## Ways to contribute { #ways-to-contribute }`: bug reports, reports of differences from FastAPI (state that this is the most valuable report for this project), documentation fixes, code, and translations (after P14-29). Each links to the Issue form (§9.8) or to the relevant page.
  - `## Before you open a pull request { #before-you-open-a-pull-request }`: what to discuss in an Issue first (new features, adding or changing a public API, adding a dependency, changes that make the behavior differ from FastAPI), and what can go directly to a PR (fixes for obvious bugs, typos, added tests).
  - `## Where to ask { #where-to-ask }`: links to `about/help.md` (the authority for the channel. Whether to use Discussions is OQ-4).
  - `## Security issues { #security-issues }`: do not write them in public Issues. Links to `SECURITY.md`.
  - `## Code of conduct { #code-of-conduct }`: links to `CODE_OF_CONDUCT.md`, with the key point in one sentence.
  - `## How the project is run { #how-the-project-is-run }`: maintainers (`<owner>`) make the decisions, and decisions are recorded in the decision log (Japanese). The roadmap is `PLAN.md` (Japanese). Most development is done by AI sub-agents, and the maintainers supervise (see `ai-development.md`). The internal documents are in Japanese, and the public pages are English summaries.
  - `## License of contributions { #license-of-contributions }`: Apache-2.0. Contributions submitted in a PR are provided under the same license under section 5 of Apache-2.0 (whether to require a CLA or DCO is OQ-5. Write the option that is decided). Do not copy code from the reference implementations (see `coding-style.md`).
  - `## Guide map { #guide-map }`: a table of the pages in this chapter (page, when to read it).
- Do not write: duplicate descriptions of the channel (that differ from `about/help.md`), promises of response days, personal details of maintainers, wording that reads as "AI decides" (the maintainers decide), or progress numbers from `PLAN.md`.
- Checks: C03 (blob URLs to root files other than `CONTRIBUTING.md`; write these after P14-25), C19.

### 4.2 contributing/setup.md (CT-02)

- Purpose: from clone to a passing `make verify` in a new environment. P14-27 runs this procedure in an empty environment.
- Table of contents:
  - `## Requirements { #requirements }`: a table (required or optional, purpose, source of the version).
    - Required: Go 1.25 or later (`go 1.25.0` in `go.mod`. CI runs 1.25 and 1.26. CI sets `GOTOOLCHAIN=local` to stop automatic toolchain switching), git, bash (`SHELL := /bin/bash` in `Makefile` and the scripts), golangci-lint v2 series (CI pins v2.11.4. `.golangci.yml` uses the v2 format).
    - Optional: uv (used by `make compat`, `compat-ref`, `docs`, `docs-serve`, `bench-compare`. Write the version that `docs.yml` pins), Python (provided by uv. The versions are in `site/.python-version` and `compat/python/.python-version`), jq (`bench-compare`), docker (`make autobahn`), goimports (used by `make fmt` if present), benchstat (optional. Without it, use `make bench-median`).
  - `## Get the code { #get-the-code }`: fork and clone. The module path is `github.com/<owner>/fastapi-go`.
  - `## Reference implementations { #reference-implementations }`: `make ref` fetches FastAPI, Starlette, uvicorn, and Pydantic into `.ref/` at pinned commits (gitignored, treated as read-only). The authority for behavior is the source and tests of the reference implementations, not the documents (`CLAUDE.md` §2). The version table comes from `CLAUDE.md` §2 and the fixed values in `Makefile`.
  - `## Build and test { #build-and-test }`: `go build ./...`, `make test`, `make lint`, `make verify` (contents: gofmt check, facade check, docs-check, vet, build, `go test -race`, lint, `vet-module`, `examples-modules`, `plan lint`). `examples-modules` needs the modules to be fetched (network) the first time.
  - `## Make targets { #make-targets }`: a table by purpose (daily: `test`, `lint`, `fmt`, `fmt-check`, `verify`, `verify-quick`; generation: `generate`, `facade-check`, `docs-ref`; compatibility: `ref`, `compat`, `compat-ref`; performance: `bench`, `bench-quick`, `bench-median`, `bench-compare`; fuzz: `fuzz-short`; documentation: `docs-check`, `docs`, `docs-serve`, `docs-lock`, `docs-screenshots`; nested modules: `vet-module`, `examples-modules`; conformance: `autobahn`; harness: `harness`). At the top, write that "`make help` prints the current list". Summarize the table descriptions from the `##` lines in `Makefile`, keeping them in English.
  - `## The vet module and go.work { #the-vet-module-and-go-work }`: `cmd/fastapi-go-vet` is a separate module, and during development it points to the root with `replace`. For versions after release with `replace` removed, develop with `go work init . ./cmd/fastapi-go-vet` (item 5 of §3 in `docs/release.md`).
  - `## Editor { #editor }`: gopls. Links to `../editor-support.md` (`fastapi-go vet`).
  - `## Troubleshooting { #troubleshooting }`: `plan lint` in `make verify` uses `scripts/harness` (it builds `tools/harness` and places it in `.harness/bin`), golangci-lint cannot read the configuration if it is v1, and how `GOTOOLCHAIN` is handled.
- Do not write: native Windows support (CI runs only on Ubuntu. Write only the fact that bash is required), that it works with Go 1.24 or earlier, invented target descriptions (behavior that is not in `Makefile`), or uv versions written from memory.
- Checks: C20 (all target names), C09 (no prompt in `sh`), C19.

### 4.3 contributing/repository-layout.md (CT-03)

- Purpose: where things are, and where new code goes. A summary of `layout.md`.
- Table of contents:
  - `## Top-level directories { #top-level-directories }`: a table (from `architecture.md` §4.2. One line for `.harness/` and `.ref/` says "local only, gitignored").
  - `## The root package is a facade { #the-root-package-is-a-facade }`: the root has only `doc.go` and four generated files, with type aliases and function wrappers. Do not add Go files or tests by hand (the `tools/facadegen` check fails).
  - `## Implementation packages { #implementation-packages }`: `core`, and `core/datastructures`, `core/responses`, `core/exceptions`, `core/di`. They are public but do not guarantee compatibility. Users, and the user-side packages in the repository, import only the root.
  - `## Engine packages { #engine-packages }`: `internal/conninfo`, `internal/params`, `internal/depgraph`, and components (`routing`, `wsproto`, `multipart`, `jsonx`, `exitstack`, and others).
  - `## Public subpackages { #public-subpackages }`: `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn` (stable track), and `graphql`, `grpcx`, `telemetry` (experimental track. The same split as `api.md` §15.2 and `CHANGELOG.md`), and `cmd/fastapi-go`.
  - `## Layers { #layers }`: diagram F1, and "lower layers do not import upper layers. The compiler rejects cycles."
  - `## Import rules { #import-rules }`: the key points of the depguard rules (the core uses only the standard library, `security/` and others do not import `core/...`, and in `graphql/` and `grpcx/` only `bridge.go` and `bridge_*.go` use the bridge to `core`). Rule names may use the names in `.golangci.yml`.
  - `## Where new code goes { #where-new-code-goes }`: the table in `layout.md` §3.6, in English.
  - `## Development-only directories { #development-only-directories }`: `examples/` (one directory per page, with tests), `compat/`, `bench/`, `tools/*` (facadegen, docsmacro, docscheck, docsref, harness, bench), `scripts/`, `site/`, `docs/`, `.claude/`.
- Do not write: guidance that `core/...` is for users, the history of the migration stages (S0 to S6), or measured counts of identifiers.
- Diagram: F1.
- Checks: C03 (links of `tree/main/<dir>`), C09 (directory trees are `text`), C19 (symbols such as `L-5`).

### 4.4 contributing/workflow.md (CT-04)

- Purpose: the flow from an Issue to merge, and what is required at each stage.
- Table of contents:
  - `## Overview { #overview }`: diagram F2.
  - `## Start with an issue { #start-with-an-issue }`: the "things to discuss first" in §4.1. How to choose an Issue form.
  - `## Branches and forks { #branches-and-forks }`: work in a fork. Branch names are free. One PR covers one topic.
  - `## Write tests first { #write-tests-first }`: derive expected values from the source and tests of the reference implementations (`.ref/`). The current FastAPI version differs from older knowledge (lazy `include_router`, `Depends(scope=…)`, body limit, JSONL and SSE, and others), so do not rely on memory. For details, see `testing/index.md`.
  - `## Commit messages { #commit-messages }`: Conventional Commits (`feat(schema): …`, `fix(uvicorn): …`, `docs(site): …`). The scope is a package or a directory. Breaking changes use `!` (`feat!: …`). In English. A trailer for AI use is optional (OQ-7).
  - `## Check before you push { #check-before-you-push }`: while working, run `make verify-quick` on the changed packages (gofmt, vet, build, `go test -race`. If you touch `core/` and similar, also run the facade check). Before the PR, run `make verify`. If you change the public API, include the output of `make generate` and `make docs-ref` in the same PR.
  - `## Pull requests { #pull-requests }`: the meaning of each item in the PR template (§9.9). Commit the generated files together. Write user-visible changes under `Unreleased` in CHANGELOG.
  - `## Review { #review }`: points of view: correctness, compatibility with FastAPI (the strict items in `CLAUDE.md` §10), concurrency safety, conventions, and test quality. Changes that touch security, the concurrency foundation, or the public API are reviewed with extra care (do not write the internal names R0 to R2).
  - `## Continuous integration { #continuous-integration }`: a table of the jobs in `ci.yml` (test: `make cover`, which is `-race` and coverage in one run, on Go 1.25 and 1.26; lint: golangci-lint and `vet-module`; harness: the harness tests and `plan lint`; docs-check; fuzz weekly and manual; compat manual), `docs.yml` (builds the site on PRs that touch related paths), and `autobahn.yml` (weekly and manual).
  - `## Merging { #merging }`: a maintainer checks that CI is green and squash merges. The PR title becomes the commit message, so use the Conventional Commits form (OQ-8).
- Do not write: the names of the internal verification levels (T1 to T3) and waves, review days, details of branch protection settings (until the repository settings are decided. OQ-8), or steps for pushing directly to `main`.
- Diagram: F2.
- Checks: C20, C19, C03 (blob URLs to `.github/workflows/*.yml`).

### 4.5 contributing/dependency-policy.md (CT-05)

- Purpose: what may be depended on, why, how it is checked, and the procedure for adding a dependency.
- Table of contents:
  - `## The rule { #the-rule }`: the core (the root, `core`, `core/*`, `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, `internal/*`) uses only the standard library (as a rule, `golang.org/x/*` is not used either). Reasons: the risk in the dependency supply chain, a single binary, and managing compatibility.
  - `## Allowed dependencies { #allowed-dependencies }`: the table in `CLAUDE.md` §12 in English (`graphql/` uses gqlparser, `grpcx/` uses grpc-go v1.84.1, protobuf, and the rpc package of genproto, `telemetry/` uses OpenTelemetry, `cmd/fastapi-go` keeps to a minimum, `cmd/fastapi-go-vet` is a separate module with `golang.org/x/tools`, `tools/*` use only the standard library, the Python in `site/` is for development only, and `examples/` may have its own go.mod).
  - `## How it is enforced { #how-it-is-enforced }`: depguard (`.golangci.yml`). That the core does not depend on OpenTelemetry is checked with depguard and `go list -deps`.
  - `## Pinned versions { #pinned-versions }`: grpc-go v1.85 and later require Go 1.26, so it is pinned to v1.84.1 (as long as CI runs 1.25). A new dependency version must be at least 14 days old since publication (a rule applied to OpenTelemetry and to the Python in the site).
  - `## Adding a dependency { #adding-a-dependency }`: first explain the reasons in an Issue (why the alternative cannot be written with the standard library, maintenance status, and license). A maintainer adds it after recording the reasons in the decision log. PRs that change only `go.mod`, `go.sum`, or a lock file are not accepted.
  - `## Modules inside the repository { #modules-inside-the-repository }`: `cmd/fastapi-go-vet` (a separate module, `make vet-module`) and `examples/*/go.mod` (`make examples-modules`. For example, the SQLite example is pinned to the last driver version that runs on Go 1.25).
- Do not write: decision IDs (such as D-092), a list of all dependency versions (`go.mod` is authoritative, and such a list becomes outdated), or "`x/*` is never allowed" (the original says "as a rule").
- Checks: C19, C20, C03.

### 4.6 contributing/coding-style.md (CT-06)

- Purpose: the public version of `CLAUDE.md` §12. It states in advance the rules that reviews point out.
- Table of contents:
  - `## Go version and features { #go-version-and-features }`: the latest two releases are supported. Usable features: `iter`, range-over-func, generic type aliases, `omitzero`, `http.Protocols`, `sync.WaitGroup.Go`, `testing/synctest`, `b.Loop()`. `encoding/json/v2` is not used (because it is behind GOEXPERIMENT). JSON goes through `internal/jsonx`.
  - `## Formatting and lint { #formatting-and-lint }`: gofmt, goimports, `go vet`, golangci-lint (its configuration is in the repository).
  - `## Naming { #naming }`: initialisms (`HTTP`, `JSON`, `URL`, `ID`), FastAPI names are used where they do not conflict with Go conventions, `http.StatusXxx`. The key points of the naming and shape rules of the public API (`api.md` §14), in English (symbols such as `R-1` are not written. §2.3).
  - `## Errors and panics { #errors-and-panics }`: handlers and providers return `error`. panic is used only for mistakes that are found locally at registration (the same idea as `regexp.MustCompile`). Cross-cutting definition errors are returned together by `Build()`. A panic during a request becomes 500.
  - `## Context { #context }`: functions that do I/O take `context.Context` as the first argument and respect cancellation.
  - `## Global state { #global-state }`: no mutable global state (the exception is a protected registry).
  - `## Reflection and hot paths { #reflection-and-hot-paths }`: reflection is used only in the analysis and compilation stages. Hot paths use compiled plans. Put a benchmark on hot paths and check allocs/op.
  - `## Concurrency { #concurrency }`: every goroutine has an owner and an exit path, and receives a ctx. Check for leaks. Tests with timers use `testing/synctest`. `-race` is required.
  - `## Tests { #tests }`: table-driven, `t.Parallel()` when safe, golden files in `testdata/` with `-update`, fuzzing for parsers. For details, see `testing/`.
  - `## Documentation comments { #documentation-comments }`: write godoc for the public API, and write the corresponding FastAPI API name. The first sentence of godoc appears in the reference index (`make docs-ref`). The key points of the godoc rules for `core/...` (`layout.md` §4.3).
  - `## Language { #language }`: code, comments, godoc, and commits are in English.
  - `## Licensing of code { #licensing-of-code }`: do not copy code from the reference implementations (MIT and BSD-3) verbatim. Port the behavior instead. Assets that are ported as exceptions have their source and license written in `NOTICE`.
- Do not write: rule symbols, rules that are not in `CLAUDE.md` §12 (invented), or "Go 1.26 or later is required" (1.25 is supported).
- Checks: C19, C10 (banned words such as `golang`).

### 4.7 Summary of P14-20

| Item | Content |
|---|---|
| Facts depended on | `Makefile`, `CLAUDE.md` §2, §11, §12, §13 to §15, `docs/release.md` §3, `.github/workflows/*.yml`, `.golangci.yml`, `go.mod`, `layout.md` §0, §2.4, §3, `architecture.md` §4.2, `api.md` §14, §15.2, the root files and templates of P14-25 |
| Must be done first | P0-04 (CI, because the job names are written), P14-25 (so that C03 passes. `contributing/index.md` and `workflow.md` link to it) |
| Checks | C03, C08, C09, C10, C11, C13, C16, C19, C20 |
| Supplement to DoD | P14-27 runs the procedure in `setup.md` in an empty environment. The CI table in `workflow.md` matches the job names in `ci.yml` (review) |

---

## 5. P14-21 Architecture explanations

Each page is a **summary** of a design document, and links to the original. The DoD item "the summary does not contradict the design document" is checked in review (fa-reviewer), by comparing the diagrams and text with the sections of the original. Facts are taken from the body text of the design documents. Implementation file names (such as `core/pipeline_solve.go`) are used only if the design document writes them.

### 5.1 architecture/index.md (CT-07)

- Summarizes: `CLAUDE.md` §3 (seven design principles), `architecture.md` §1 (purpose, definition of success, non-goals), and §4.1 (layer mapping).
- Table of contents:
  - `## Goals and non-goals { #goals-and-non-goals }`: the key points that observable behavior is FastAPI-compatible and the API is Go-like, and the non-goals (source compatibility with Python, reproducing ASGI, Pydantic v1, deprecated APIs, imitating Python-specific tricks). Do not write the "10x" in the definition of success (D-110).
  - `## Design principles { #design-principles }`: the seven principles, at most two sentences each. The priority of compatibility (status → JSON → headers → OpenAPI → logs).
  - `## Layer mapping { #layer-mapping }`: diagram F3 and a short table.
  - `## Python to Go { #python-to-go }`: the table in `architecture.md` §6 overlaps with the user-facing `learn/python-to-go.md`, so only a link.
  - `## Read next { #read-next }`: a list of pages in the chapter.
- Diagram: F3.

### 5.2 architecture/request-flow.md (CT-08)

- Summarizes: `architecture.md` §4.3, `api.md` §6 (responses), §7 (errors and exception handlers), and §9.4 (from mounted handlers to exception handlers).
- Table of contents:
  - `## Middleware stack { #middleware-stack }`: diagram F4. The role of each layer, one line each (ServerError is the outermost layer, recovers a panic and returns 500, and shows the traceback page in debug mode. ExceptionTelemetry is used only when telemetry is enabled. AppBodyLimit is the app's `max_body_size`. User middleware added later is further outside (the same as FastAPI). Exception covers `HTTPException`, validation errors, and registered exception handlers. ExitStack covers closing UploadFile and similar).
  - `## Routing { #routing }`: the order is FULL match → PARTIAL (405) → redirect_slashes (307) → frontend → 404. The `Allow` of 405 and 307 are items that must match FastAPI exactly.
  - `## Inside a route { #inside-a-route }`: diagram F5. Cleanup at function scope is before sending. BackgroundTasks run after sending. Cleanup at request scope comes after that (after the last task. `api.md` §5.2.3).
  - `## Errors { #errors }`: where a handler's `error` becomes a response, how panics are handled, and where the `detail` of 422 is built.
  - `## Mounted handlers { #mounted-handlers }`: mounting an `http.Handler`, and its connection to exception handlers (the key points of `api.md` §9.4).
- Diagrams: F4, F5.
- Do not write: your own interpretation of the layer order (the order in §4.3 is authoritative), or performance numbers.

### 5.3 architecture/build.md (CT-09)

- Summarizes: `CLAUDE.md` §3, items 3 (resolve everything at startup) and 7 (errors are values), `api.md` §3 (handler and route registration), §5.2.1 (compiled graph), §8.3 (OpenAPI is generated once at Build time, and a schema that cannot be generated is a Build error), and `architecture.md` §7, item 9 (the App is immutable after Build).
- Table of contents:
  - `## What Build compiles { #what-build-compiles }`: the route table, the dependency graph, codecs (plans for input extraction, validation, and serialization), and OpenAPI.
  - `## When Build runs { #when-build-runs }`: the first request, `uvicorn.Run`, TestClient, and the output of OpenAPI. An explicit `app.Build()`.
  - `## Errors are collected { #errors-are-collected }`: definition errors (missing providers, cycles, scope violations) are returned together as one `error` by `Build()`. Mistakes that are found locally at registration (invalid tags) cause a panic. Some FastAPI failures happen only at runtime (such as OpenAPI). You may compare this with FastAPI using `/// fastapi`.
  - `## After Build { #after-build }`: the App is immutable, and request state is not shared.
  - `## Why it matters { #why-it-matters }`: keep reflection to a minimum on hot paths. Fail fast.
- Diagram: F6.

### 5.4 architecture/dependency-injection.md (CT-10)

- Summarizes: `api.md` §5.1 (registration), §5.2 (resolution rules), §5.2.1 to §5.2.6, §5.3 (dependencies that only have side effects), §5.4 (security), and `architecture.md` §7, items 2 to 4.
- Table of contents:
  - `## Providers are keyed by type { #providers-are-keyed-by-type }`: `fastapi.Provide`, struct dependencies, override.
  - `## The compiled graph { #the-compiled-graph }`: `internal/depgraph` compiles the graph at Build time and detects missing providers and cycles.
  - `## Solving a request { #solving-a-request }`: resolution in declaration order, and a cache per request.
  - `## Cleanup and scopes { #cleanup-and-scopes }`: two levels, function and request, reverse order (LIFO), and how errors propagate. Diagram F7.
  - `## Lifespan dependencies { #lifespan-dependencies }`: at startup, independent ones are resolved in parallel. At shutdown, cleanup runs in reverse order.
  - `## Concurrency limits { #concurrency-limits }`: `max_concurrency` is a semaphore per App, and acquisition respects ctx.
  - `## Parallel resolution { #parallel-resolution }`: the default is sequential (the same as FastAPI). Opt in with `ParallelDependencies(true)` or `Concurrent(true)`. Even in parallel, the response, the order of 422, errors, and the order of cleanup are the same as sequential. Only the start order of provider side effects is undefined. Items that stay at the sequential position: `*Response`, `*BackgroundTasks`, `nocache`, `max_concurrency`, and cleanup.
  - `## Security dependencies { #security-dependencies }`: the key points of `api.md` §5.4 and a link to `adding/security-scheme.md`.
- Diagram: F7.
- Do not write: benchmark multiples (such as "3.6x faster". The D-076 numbers are an internal basis), or FastAPI internals (a verbatim explanation of the implementation of `solve_dependencies`).

### 5.5 architecture/schema-and-validation.md (CT-11)

- Summarizes: `api.md` §2.2 (`schema`), §4 (tags), §15.2 (the stable part of `schema` and the Unstable engine API), `schema-naming.md`, `union.md`, `docs/reference/pydantic.md` (link only), and D-112 (b).
- Table of contents:
  - `## Role of schema { #role-of-schema }`: equivalent to Pydantic (validation, type conversion, serialization, JSON Schema). A public package that can also be used on its own.
  - `## Tags and plans { #tags-and-plans }`: tags are parsed at Build time and turned into field plans (`internal/reflectx`).
  - `## Error types and messages { #error-types-and-messages }`: the `type` and `msg` of 422 reproduce the wording of pydantic-core, and the message table is managed in one place in `schema/`. When changing the wording, check the original pydantic-core source.
  - `## Decoding JSON bodies { #decoding-json-bodies }`: diagram F8. Optimistic single-pass decoding, and the tree path when the input cannot be accepted. 422 is the same in both cases.
  - `## JSON Schema and names { #json-schema-and-names }`: the mapping of definition names (`schema-naming.md`) and links to union (`union.md`).
  - `## Stability { #stability }`: engine APIs marked `Unstable:` may change in a minor version of v0.x.
- Diagram: F8.

### 5.6 architecture/openapi.md (CT-12)

- Summarizes: `api.md` §8.3 (generation. `core/openapi*.go`, once at Build time, a schema that cannot be generated is a Build error, the key order follows pydantic with `default` last, and map keys are sorted), §8.4 (documentation UI, cache, and extensions), `CLAUDE.md` §10 (key order, recursive removal of null, sorting of components, derivation of operationId and summary), and `docs/compat.md` §4.13.
- Table of contents:
  - `## How the document is built { #how-the-document-is-built }`: diagram F9.
  - `## Matching FastAPI's output { #matching-fastapis-output }`: a list of the rules that are reproduced. Comparison is done with the golden files in `compat/` (see `testing/compat.md`). Do not write counts, because they change.
  - `## Documentation pages { #documentation-pages }`: Swagger UI and ReDoc. The oauth2-redirect page is ported from Swagger UI's assets (`NOTICE`).
  - `## Known differences { #known-differences }`: links to the relevant section of `compatibility/differences.md` (not directly to `docs/compat.md`).
- Diagram: F9.

### 5.7 architecture/concurrency.md (CT-13)

- Summarizes: `architecture.md` §7 (all nine items), `CLAUDE.md` §7, `api.md` §5.2.6, D-107 and D-108 (graceful shutdown and background tasks), and D-112 (a) (batching of Flush in streaming).
- Table of contents:
  - `## Deterministic by default { #deterministic-by-default }`: the execution order, error order, and cleanup order are the same as FastAPI. Parallelism is opt-in.
  - `## Request-level parallelism { #request-level-parallelism }`: a goroutine per connection (per stream in HTTP/2). The difference in meaning of `--workers`.
  - `## Dependencies, lifespan, and limits { #dependencies-lifespan-and-limits }`: a link to §5.4 and its key points.
  - `## Background tasks and shutdown { #background-tasks-and-shutdown }`: run in a goroutine after the response. Within one request, they run sequentially. They are tracked in the App's registry, and graceful shutdown waits for them. On graceful timeout, the ctx of the tasks is cancelled. Links to `../deployment/graceful-shutdown.md`.
  - `## Streaming { #streaming }`: a producer goroutine and backpressure, ctx is cancelled on disconnect, and batching of Flush (the bytes are the same, only the chunk boundaries differ. See `compatibility/differences.md`).
  - `## GraphQL and gRPC { #graphql-and-grpc }`: parallel resolution of sibling fields (mutations are serial), and a goroutine per gRPC stream.
  - `## Rules for contributors { #rules-for-contributors }`: owners and exit paths, ctx, immutability, no sharing, and checks with `-race`, `synctest`, and leak detection (see `testing/fuzz-race-synctest.md`).
- Diagram: F10.

### 5.8 Summary of P14-21

| Item | Content |
|---|---|
| Facts depended on | `CLAUDE.md` §3, §7, §10, `architecture.md` §1, §4, §6, §7, `api.md` §2.2, §3 to §9, §15.2, `schema-naming.md`, `union.md`, D-067, D-076, D-107, D-108, D-112 (content only. Do not write the IDs) |
| Must be done first | P4-07 (the OpenAPI comparison is complete) |
| Diagrams | F3 to F10 (§3.4) |
| Checks | C03, C08, C09 (`mermaid`), C10, C11, C19 |
| Review | Required (DoD). Check each diagram against the section of the original |

---

## 6. P14-22 Tests, compatibility, and benchmarks

Sources of the facts this section depends on: `CLAUDE.md` §10 to §12, `docs/compat.md` §1, §2, §4.46, `compat/` (`doc.go`, `golden/doc.go`, `entry.go`, `case.go`, `python/gen.py`, `check_ref_tests.py`, `cases/`, `testdata/golden/`), `docs/benchmarks.md` §2, §5, §6, §10, `Makefile`, `scripts/fuzz-short`, `scripts/verify-quick`, `.github/workflows/ci.yml`, and the internal verification levels (`docs/harness/orchestration.md` §15.5. Do not write the names).

### 6.1 testing/index.md (CT-14)

- Table of contents:
  - `## Testing policy { #testing-policy }`: write tests first for changes where compatibility matters. Derive expected values from the source and tests of the reference implementations, not from documents or memory. Verification has two stages (Go tests, and differential tests in `compat/`).
  - `## Kinds of tests { #kinds-of-tests }`: a table of unit and integration tests (table-driven, golden files in `testdata/` with `-update`), tests in `examples/` (each example has tests, and code that the site includes is guaranteed to run), differential tests (`compat/`), fuzz, `-race`, `testing/synctest`, benchmarks, and conformance (Autobahn: `make autobahn`, h2spec: `scripts/h2spec.sh`. Results are in `docs/conformance.md` and `conformance-websocket.md`).
  - `## Running tests { #running-tests }`: `go test -race ./schema/...`, `make test`, `make verify-quick`, `make verify`, and the nested modules (`make vet-module`, `make examples-modules`).
  - `## Levels of checks { #levels-of-checks }`: explains three levels without names: (1) while working: gofmt, vet, `go test -race -count=1`, and lint for the changed packages (`make verify-quick` is close to this), (2) before a PR: `make verify`, (3) regularly and before a release: `make compat`, `compat-ref`, fuzz (`make fuzz-short`, weekly in CI), repeated concurrency tests (`-count=20`, `-cpu 1,2,4,8`), and benchmark comparison. Contributors are asked for (1) and (2). The maintainers do (3).
  - `## Timing-sensitive tests { #timing-sensitive-tests }`: time-dependent tests that become slow under `-race` either raise their limit with `internal/racecheck`, or are judged by the time ratio when the input is doubled.
- Do not write: T1 to T3, R0 to R2, waves, or agent names such as `fa-tester`.

### 6.2 testing/compat.md (CT-15)

- Table of contents:
  - `## Why differential tests { #why-differential-tests }`: the authority for observable behavior is FastAPI's actual behavior. Items that must match exactly: `type`, `loc`, `msg`, `input`, and `ctx` of `detail` in 422, the JSON of 404, 405, and 413, `Allow`, 307 of redirect_slashes, and the status and `WWW-Authenticate` of the Security classes. Also OpenAPI, which is made comparable.
  - `## Layout { #layout }`: diagram F11 and a table (`compat/cases/<page>/<variant>/`, `compat/testdata/golden/<page>/<variant>/{responses.json,openapi.json}`, `compat/golden` (comparison parts), `compat/python/gen.py` (generator), `compat/python/check_ref_tests.py`). The format of `scenario.json` is shown as an excerpt in `json`, taking `compat/golden/doc.go`, `entry.go` (`skip`, `unordered_paths`), and `case.go` (`known_openapi_diffs`) as authoritative.
  - `## Run against the committed goldens { #run-against-the-committed-goldens }`: `go test ./compat/...` (Python not required).
  - `## Regenerate goldens { #regenerate-goldens }`: `make compat` (uv, network needed the first time). Commit the golden diffs. The manual compat job in CI confirms that the goldens are up to date with `git diff --exit-code -- compat/testdata`.
  - `## Run FastAPI's own tests { #run-fastapis-own-tests }`: `make compat-ref` (requires `make ref`. For the pages in `compat/cases`, runs FastAPI's `tests/test_tutorial` against the FastAPI that creates the goldens).
  - `## Markers { #markers }`: the meaning and rules of `skip`, `unordered_paths`, and `known_openapi_diffs`. Always write a reason. Use them only for differences that are recorded in the relevant section of `docs/compat.md`. A `skip` requirement cannot be included in the site (C02). Parts of OpenAPI that overlap with `known_openapi_diffs` cannot be included.
  - `## Add a case { #add-a-case }`: the procedure (write a Python app with the same specification as an example in FastAPI's `docs_src` → `scenario.json` → `make compat` → a test on the Go side). Not copying FastAPI's `docs_src` verbatim is the same rule as in `coding-style.md` (the Python apps for compat are for development only, and license notices are within the scope of `NOTICE`. Write the details after confirming the facts. If unknown, use followups).
  - `## Record an intentional difference { #record-an-intentional-difference }`: a difference that is decided not to be reproduced is recorded with its reason in §4 of `docs/compat.md` (Japanese. In external PRs, if the explanation is written, the maintainers record it. §2.5). It is also reflected in the user-facing `compatibility/differences.md`.
- Do not write: the number of golden cases (it changes), a FastAPI version fixed in the body text (if written, it must match `CLAUDE.md` §2, such as 0.168.4), or a literal translation of the notes in `docs/compat.md`.

### 6.3 testing/fuzz-race-synctest.md (CT-16)

- Table of contents:
  - `## Race detector { #race-detector }`: always use `-race`. The test job in CI uses `make cover` (`-race` and coverage in one run).
  - `## Fuzzing { #fuzzing }`: parsers that require fuzzing (routing, multipart, JSON, WebSocket frames, Range, Cookie, GraphQL). `make fuzz-short` (`FUZZTIME`, `PKGS`, `FUZZ_FILTER`), and `scripts/fuzz-short -list`. Failing inputs are kept in `<pkg>/testdata/fuzz/<Name>/`, so commit them with the fix as regression seeds. Weekly and manual jobs in CI.
  - `## testing/synctest { #testing-synctest }`: write tests that include timers with `synctest` (available from Go 1.25).
  - `## Goroutine leaks { #goroutine-leaks }`: the tests of each package have a leak-check helper (for example, the stream and WebSocket tests in `core`). When you add a new goroutine, add a check. Confirm the concrete helper names in the code before writing them.
  - `## Repeating concurrency tests { #repeating-concurrency-tests }`: changes that touch concurrency are repeated with `-count=20` and `-cpu 1,2,4,8`.
- Do not write: names of shared helpers that do not exist (currently, helpers are per package).

### 6.4 testing/benchmarks.md (CT-17)

- Table of contents:
  - `## Micro-benchmarks { #micro-benchmarks }`: `make bench`, `make bench-quick` (a smoke check), `make bench-median` (the median of `-count=6`, `tools/bench/benchmedian`). `b.Loop()`. Hot paths check allocs/op.
  - `## Comparing a change { #comparing-a-change }`: comparison before and after a change (use benchstat if available). Links to the procedures in `docs/benchmarks.md` §2 and §6.
  - `## Comparison with FastAPI { #comparison-with-fastapi }`: `make bench-compare` (requires uv and jq, takes about 80 minutes. The scenarios are in `bench/` and `tools/bench/`).
  - `## Reporting numbers { #reporting-numbers }`: attach benchmark results to any performance claim. Write the environment and the date. Do not add multiples to the README or the site.
  - `## Results { #results }`: links to `../../about/benchmarks.md` and `docs/benchmarks.md` (Japanese).
- Do not write: multiples and individual numbers (including the result section is the role of `about/benchmarks.md`).

### 6.5 Summary of P14-22

| Item | Content |
|---|---|
| Facts depended on | As listed at the start of §6 |
| Must be done first | P13-01 (benchmark procedure), P13-03 (fuzz) |
| Diagrams | F11 |
| Checks | C03, C08, C09 (`json` excerpts), C19, C20 (all targets, such as `make compat`) |
| Supplement to DoD | The commands match the actual `Makefile` and scripts (review. C20 checks part of this mechanically) |

---

## 7. P14-23 Adding features, writing documentation, and releases

### 7.1 adding/index.md (CT-18)

- Table of contents:
  - `## Before you add a feature { #before-you-add-a-feature }`: check the status in the compatibility matrix (`compatibility/matrix.md`), read the source and tests of the reference implementations, and discuss in an Issue (especially for the public API).
  - `## Checklist { #checklist }`: tests first, `examples/` (for a tutorial-like feature, one directory per page, with tests), godoc (with the FastAPI name), the procedure for the public API (§7.2), documentation pages (adding a page requires first fixing appendix A of the design, under the rules, so consult the maintainers), compatibility records, and CHANGELOG.
  - `## Guides { #guides }`: a list of the pages in this section.

### 7.2 adding/public-api.md (CT-19)

- Table of contents:
  - `## Naming and shape { #naming-and-shape }`: the key points of `api.md` §14 (without symbols).
  - `## Where the code goes { #where-the-code-goes }`: write it in `core` or `core/...` with godoc (`layout.md` §3.6). Do not write it by hand in the root.
  - `## Steps { #steps }`: numbered:
    1. Write it with docs in the implementation package (put the corresponding FastAPI API name in the godoc).
    2. Add the name to the matching `[file.go]` section of `tools/facadegen/api.txt` (the format is excerpted in a `text` block).
    3. `make generate` (it generates `schema`, then the root facade and `tools/facadegen/surface.txt`, in that order. Some places say `go generate ./...`, but only `make generate` guarantees the order).
    4. `make facade-check`.
    5. `make docs-ref` (the generated area of `site/docs/en/reference/<package>.md`. `make docs-check` fails if it is out of date).
    6. Update `examples/` and the documentation pages.
    7. Put the generated files at the root, `surface.txt`, and the generated areas of the reference in the same commit.
  - `## Identifiers between layers { #identifiers-between-layers }`: a public identifier used only between layers is a function in `export.go` of the defining package, marked `//fastapi:internal`. Do not add internal methods or fields to types that the root re-exports (because users can see them).
  - `## Stability { #stability }`: the stable track and the experimental track. In v0.x, a minor version may break, but a patch does not. A rename on the stable track keeps the old name for one minor version with `Deprecated:`. `core/...`, `internal/...`, and `//fastapi:internal` are not guaranteed (`api.md` §15).
  - `## Review of API changes { #review-of-api-changes }`: adding or changing the public API requires a maintainer's decision, and it is recorded in the decision log. Write the reason in the "Decisions" field of the PR.
- Do not write: a procedure for fixing `api.md` in an external PR (the maintainers reflect it), rule symbols, or a procedure for editing `surface.txt` by hand.
- Checks: describe the relation to C14 (docscheck checks that public APIs appear in `reference/`), C20 (`make generate`, `facade-check`, `docs-ref`), C19.

### 7.3 adding/middleware.md (CT-20)

- Table of contents: `## Two kinds of middleware { #two-kinds-of-middleware }` (arbitrary `func(http.Handler) http.Handler` and the standard middleware in `middleware/`. The key points of `api.md` §9), `## Ordering { #ordering }` (the one added later is further outside. The diagram links to F4 in §5.2), `## Adding a standard middleware { #adding-a-standard-middleware }` (place it in `middleware/` and import only the root `fastapi`. Derive expected values from the source and tests of the corresponding Starlette middleware. Compat cases such as CORS), `## Tests and documentation { #tests-and-documentation }` (compat cases, `examples/`, pages such as `advanced/middleware.md`).
- Do not write: APIs that are not in the godoc of the `middleware` package.

### 7.4 adding/security-scheme.md (CT-21)

- Table of contents: `## What must match FastAPI { #what-must-match-fastapi }` (status and `WWW-Authenticate` must match exactly), `## Shape of a scheme { #shape-of-a-scheme }` (the key points of `api.md` §2.3 and §5.4. Overriding an unauthenticated error is expressed with a field of the scheme), `## OpenAPI { #openapi }` (the OpenAPI security is built from a graph without overrides), `## Security review { #security-review }` (compare credentials in constant time (`{* snippets/constant-time-compare.md *}` can be used), do not log secrets, and take the tests from FastAPI's security tests).
- Do not write: weak defaults (examples of comparisons that are not constant time), or APIs that are not yet decided.

### 7.5 adding/schema-type.md (CT-22)

- Table of contents: `## Before you start { #before-you-start }` (confirm the `type`, `msg`, `ctx`, and `input` of errors and the output of JSON Schema in the original pydantic and pydantic-core sources. Links to the research notes `docs/reference/pydantic.md` §0.3 (Japanese)), `## Decoding and validation { #decoding-and-validation }`, `## Error messages { #error-messages }` (the message table is managed in one place in `schema/`), `## JSON Schema { #json-schema }` (the mapping of definition names is in `schema-naming.md`), `## Tests { #tests }` (compare with measured results from pydantic. For union, see `union.md`).

### 7.6 adding/struct-tag.md (CT-23)

- Table of contents: `## Tag rules { #tag-rules }` (the key points of `api.md` §4: one source tag per field, tags for constraints and metadata, settings per model), `## Where tags are parsed { #where-tags-are-parsed }` (`internal/reflectx`), `## Keep fastapi-go vet in sync { #keep-fastapi-go-vet-in-sync }` (`cmd/fastapi-go-vet` keeps its own tag rules and stays in sync through golden tests. When you add a tag, also fix the parser. Links to `vet.md` (Japanese)), `## Compatibility { #compatibility }` (the key points of the differences in `docs/compat.md` §4.8 go to `compatibility/differences.md`), `## Documentation { #documentation }` (update the page that lists the tags).
- Do not write: a procedure that can be read as meaning that tags may be added without fixing the parser.

### 7.7 adding/decisions.md (CT-24)

- Table of contents:
  - `## The decision log { #the-decision-log }`: `docs/plan/decisions.md` (Japanese, append-only, one decision per line: ID, date, decision, reason). Confirming or withdrawing a provisional decision is recorded on a new line.
  - `## When a decision is needed { #when-a-decision-is-needed }`: the public API, compatibility policy (whether to reproduce or intentionally differ), adding dependencies, defaults and limits, and exceptions to design principles.
  - `## Proposing a decision { #proposing-a-decision }`: external contributors write the options, recommendation, reason, and impact in an Issue or in the "Decisions" field of a PR. The maintainers record it. Do not edit `PLAN.md` or `docs/plan/` (§2.5). For major decisions (the public API and compatibility policy), the maintainers make the final decision.
  - `## Reproduce or diverge { #reproduce-or-diverge }`: by default, reproduce FastAPI's actual behavior. It is acceptable to diverge for Go constraints (for example, `int` is 64 bits), for security (for example, setting `ReadHeaderTimeout` by default against slowloris), or for buggy behavior on the FastAPI side (for example, the startup of a child router runs twice). In either case, first confirm the intent of behavior that looks strange with the tests of the reference implementation. If you diverge, record it with the reason in §4 of `docs/compat.md`.
  - `## Design documents { #design-documents }`: `docs/design/*.md` (Japanese). Design proposals in English go to an Issue.
- Do not write: a list of the IDs and contents of individual decisions (the decision log is authoritative).

### 7.8 writing-docs.md (CT-25. Reuse and additions)

The existing sections (`before-you-start`, `add-a-page`, `page-structure`, `style`, `code-and-output`, `comparison-sections`, `glossary`, `admonitions`, `commands`, `links`, `japanese-translations`) remain as they are, and their ids do not change. P14-23 adds only the following (the facts are in `public-docs.md` §4 to §6, D-114, and this document §2.3 and §10).

| Addition | Position | Content |
|---|---|---|
| `## Golden output { #golden-output }` | After `code-and-output` | How to use `case[...]`, `show[...]`, `headers[...]`, and `path[...]` (`public-docs.md` §4.4). A `skip` requirement, and parts that overlap with `known_openapi_diffs`, cannot be included |
| `## API reference index { #api-reference-index }` | Before `commands` | `make docs-ref` rewrites the `<!-- docsref:start -->` to `<!-- docsref:end -->` area of `reference/<package>.md` from the godoc. Do not edit inside the area by hand. Run it when you change the godoc or the public API |
| `## Internal references { #internal-references }` | After `links` | The rules of §2.3 (do not write IDs, symbols, or operational terms. Internal documents are linked with `(Japanese)`) |
| `## Check IDs { #check-ids }` | End | One line per check, C01 to C20 (so that the `[Cxx]` in `docscheck` output can be looked up) |
| Two rows in the table of `commands` | Existing table | `make docs-ref`, `go run ./tools/docsmacro readme` (after P14-34) |

### 7.9 release.md (CT-27)

- Summarizes: `docs/release.md` (all sections), `api.md` §15, `CHANGELOG.md`, `public-docs.md` §3.6.
- Table of contents:
  - `## Versioning { #versioning }`: Semantic Versioning. In v0.x, a minor version may break, but a patch does not. The stable track and the experimental track. How `Deprecated:` is used.
  - `## Modules and tags { #modules-and-tags }`: the root `vX.Y.Z`, `cmd/fastapi-go-vet/vX.Y.Z`. Modules in `examples/` are not tagged.
  - `## Changelog { #changelog }`: Keep a Changelog. User-visible changes are written under `Unreleased` in the PR. Breaking changes include migration steps. At release, change the heading to `X.Y.Z - YYYY-MM-DD`. `release-notes.md` includes the section of CHANGELOG.
  - `## Before a release { #before-a-release }`: a checklist (`make verify`, `make fuzz-short`, CI is green, CHANGELOG and the compatibility records do not contradict each other, benchmark numbers include the environment and date, `NOTICE` and `LICENSE`).
  - `## Tagging { #tagging }`: the root first, then vet. Tag vet after removing `replace` (because `go install …@vX` rejects `replace`).
  - `## After a release { #after-a-release }`: checking `go install`, checking that pkg.go.dev reflects the release, checking the Quick Start in a new module, and development with `go.work`.
  - `## Mistakes { #mistakes }`: a tag that has been pushed cannot be taken back (it is cached by the proxy). Fix it in the next patch.
  - `## Who releases { #who-releases }`: only maintainers create and push tags.
- Do not write: the IDs of internal questions in the pre-release checks (item 2 of `docs/release.md` §2 is rephrased as "open items related to the public API", or omitted), the orchestrator, or `GOPROXY=direct` as a recommendation for users (write it only as a verification step).

### 7.10 Summary of P14-23

| Item | Content |
|---|---|
| Facts depended on | `layout.md` §2.4, §3.5, §3.6, `api.md` §2.2, §2.3, §4, §5.4, §9, §14, §15, `CLAUDE.md` §10, §13, §14, `docs/release.md`, `CHANGELOG.md`, `Makefile`, `public-docs.md` §4 to §6, D-061, D-065, D-093, D-114 (content only) |
| Must be done first | P13-07 (naming rules), P14-25 (the form of CHANGELOG), P14-34 (to write C19, C20, and readme in `writing-docs.md`) |
| Checks | C03, C08, C09, C14 (explanation), C19, C20 |

---

## 8. P14-24 AI-assisted development and the harness

### 8.1 Scope to publish

| Content | Treatment | Source |
|---|---|---|
| That development is done by Claude Code sub-agents, the roles (design, implementation, testing, review, documentation), and the role of the main session | Summary | `CLAUDE.md` §15.1, `orchestration.md` §0, §15.2 |
| Model assignment | Write **only the tiers by role (a large model for design, a medium one for implementation, testing, and review, and a small one for documentation)**. Link to `CLAUDE.md` §15.1 for the current assignment | Writing versions as fixed values becomes outdated |
| Roles of the documents (`CLAUDE.md`, `PLAN.md` and `docs/plan/`, `docs/design/`, `docs/harness/`) | Summary | The opening and §13 of `CLAUDE.md`, `doc-structure.md` §3 (not linked) |
| What is enforced mechanically (protection of the plan files, reference implementations are read-only, limits on agents' git operations, model pinning, structured reports, checks of the scope of work) | Summary (only what is protected) | `harness/design.md` §16.1, §16.3, §16.7, §16.9 |
| The approach to verification and review (completion is judged objectively, and high-risk changes are reviewed independently) | Summary (do not write the names of the levels and categories) | `orchestration.md` §15.3, §15.5 |
| What humans are responsible for (releases and tags, pushes, repository settings, major decisions on the public API and compatibility policy) | Summary | `CLAUDE.md` §15.2, `docs/release.md` |
| Hook and CLI input and output, the JSON format of reports, and the contents of `.harness/` | Do not write | Internal specification |

### 8.2 Page outline

- `## How this project is developed { #how-this-project-is-developed }`: lines 1-2 of §8.1.
- `## The files behind it { #the-files-behind-it }`: a table (file, role, who edits it).
- `## Guardrails { #guardrails }`: lines 4-5 of §8.1. "Rules are enforced by hooks and permissions, not only by documents, and completion is judged by tests and checks."
- `## What stays with people { #what-stays-with-people }`: line 6 of §8.1.
- `## Using AI tools in your contribution { #using-ai-tools-in-your-contribution }`: §8.3.
- `## Working on this repository with Claude Code { #working-on-this-repository-with-claude-code }`: `CLAUDE.md` is loaded automatically. When you trust the workspace, the hooks in `.claude/settings.json` are enabled, and the hooks build `tools/harness` and run it through `scripts/harness` (**read them before you trust the workspace**). `.ref/` is required (`make ref`). The `fa-*` agents and the harness are for the maintainers' own operation, and external PRs should not change `PLAN.md` or `docs/plan/`.
- `## Learn more { #learn-more }`: `CLAUDE.md` §15 and §16, `docs/harness/orchestration.md` and `design.md` (all in Japanese).

### 8.3 What we expect from contributors (source for the English text)

The following applies this project's rules to the ideas in FastAPI's contributing guide (tools are allowed, but people must make the judgments, and do not send more than reviewers can handle). Do not copy the wording.

1. AI tools may be used. The person who submits a change is responsible for it. Understand every line and be able to explain it in review.
2. Write tests first, and check expected values against the source and tests of the reference implementations (`.ref/`). A model's memory often assumes older versions of FastAPI.
3. Run `make verify` before you open a PR.
4. Do not paste generated text as is into issue or PR bodies and replies. Write in your own words: short, and factual.
5. Do not send large numbers of PRs that take less effort to write than they take to review. Large volumes of automated PRs or comments may be blocked.
6. Do not bring in verbatim copies of code from the reference implementations or other projects. Models can reproduce code they learned, so check.
7. Do not let tools edit `PLAN.md`, `docs/plan/`, or `.claude/`.
8. Check the AI-related items in the PR template (whether disclosure is required is OQ-7).

### 8.4 What not to write

- Fixed model version IDs (such as `claude-opus-5-5`). Use a link instead.
- Claims about productivity or speed (such as "developed N times faster with AI"). There is no measurement to back them up.
- Internal IDs (`D-084`, `PH-11`) and operating terms (wave, T1 to T3, R0 to R2, brief, harness-report).
- Local paths, the contents of `.harness/`, and secrets such as tokens.
- How to disable hooks or permissions.
- Wording that can be read as "no person reviews it" (maintainers supervise and make the decisions).

### 8.5 Summary of P14-24

| Item | Content |
|---|---|
| Facts it depends on | Sources in §8.1 |
| Checks | C03 (blob URLs to `CLAUDE.md`, `docs/harness/*`, and `.claude/settings.json`), C08, C10, C11, C19 |
| Review | Required (DoD: "does not contradict internal operating rules"). Check against `CLAUDE.md` §15 and §16 |

---

## 9. P14-25 Public files at the root and GitHub templates

### 9.1 List and policy

Whether each file exists as of 2026-12-25 (checked with `ls`):

| File | Current state | Plan |
|---|---|---|
| `README.md` | Exists (in Japanese. Old statements such as "DI execution, exception handlers, OpenAPI document generation, security, and WebSocket are not implemented yet", pseudocode for design proposals, a table of internal documents) | **Rewrite completely** (in English. §9.2) |
| `CONTRIBUTING.md` | None | New (§9.3) |
| `CODE_OF_CONDUCT.md` | None | New (§9.4) |
| `SECURITY.md` | None | New (§9.5) |
| `CHANGELOG.md` | Exists (in English, Keep a Changelog, `Unreleased`) | Revise (§9.6) |
| `NOTICE` | Exists (in Japanese) | Translate to English (§9.7, OQ-6) |
| `LICENSE` | Exists (full text of Apache-2.0) | No change |
| `.github/ISSUE_TEMPLATE/` | None (`.github/` contains only `workflows/`) | New (§9.8) |
| `.github/PULL_REQUEST_TEMPLATE.md` | None | New (§9.9) |
| `.github/VULNERABILITY_REPORT.yml` | None | Do not create (GitHub's default form is enough. Add it when needed. The feature is described in the GitHub Docs) |
| `SUPPORT.md`, `CITATION.cff`, `.github/FUNDING.yml`, `CODEOWNERS` | None | Do not create (the contact point is `about/help.md`. CODEOWNERS is not needed while there is only one maintainer) |

Common rules: write in English; do not write contact details (D-075); do not write internal IDs (C19); do not write performance multiples (D-110); the site URL is `https://<owner>.github.io/fastapi-go/` (D-075, the same value as C17). These files may be merged before the site is published (P14-28). Confirm the URL in P14-28.

### 9.2 README.md

**Approach (recommended): write the README by hand in English, and embed only the Go code from `examples/quickstart`.**

| Option | Content | Evaluation |
|---|---|---|
| **A (recommended)**: handwritten, plus generated code regions | The README is written by hand for readers on GitHub and pkg.go.dev. The Go code between `<!-- docsmacro:begin {* examples/quickstart/main.go region[...] *} -->` and `<!-- docsmacro:end -->` is rewritten by `go run ./tools/docsmacro readme`, and `-check` (C18) fails on any difference | The example code is guaranteed to run through the example's tests ("the README examples run" in P14-27). The README structure (status, package table, license) can be kept independent of `index.md`. The implementation is small (directive expansion uses existing code) |
| B: generated from `site/docs/en/index.md` (FastAPI's `generate-readme` approach; the initial plan in `public-docs.md` §4.6) | Needs removal of `<!-- only-site -->`, removal of `{ #id }`, conversion of `///` admonitions, and rewriting of relative `.md` links to absolute site URLs | `index.md` is for site readers, and lacks the sections a README needs (package table, status, license, entry point for contributors). More conversion rules, and more maintenance during the move to Zensical (`public-docs.md` §3.8) |
| C: no Go code in the README | Only a link to Quick Start | Simplest, but usage is not visible at the GitHub entry point |

Structure of the README (headings are shown on GitHub, so do not add `{ #id }`):

1. `# FastAPI Go` and one sentence (same intent as the opening of `index.md`. Write the wording for the README).
2. Badges (optional): Go Reference (pkg.go.dev), CI (`ci.yml`), License.
3. Status note: "The API may change before v1.0. Changes are recorded in CHANGELOG." One sentence on the stable track and the experimental track.
4. `## Features`: 5 to 7 items (based on "What the framework does" in `index.md` and the facts in `features.md`).
5. `## Requirements`: Go 1.25 or later.
6. `## Quick start`: `go get github.com/<owner>/fastapi-go`, the embedded code (the region from `examples/quickstart`), `go run .`, `curl` and its response (take the response from the example's golden if it can be imported; if not, do not write it), and a pointer to `/docs`.
7. `## Documentation`: the site URL, links to the main chapters, and the API reference (pkg.go.dev).
8. `## Compatibility with FastAPI`: the target version (FastAPI 0.168.4, and so on; matches `CLAUDE.md` §2), a short list of items that must match exactly, and a link to the pages in `compatibility/`.
9. `## Packages`: a table (import path, FastAPI equivalent, track). `core/...` is an implementation package and must not be imported.
10. `## Performance`: only one sentence, "The benchmark method and results are at (link)." Do not write multiples.
11. `## Contributing`: link to `CONTRIBUTING.md`. One sentence that the project is developed with AI assistance, and a link to `ai-development`.
12. `## Security`: link to `SECURITY.md` (do not write it in a public issue).
13. `## License`: Apache-2.0, `NOTICE`, and "FastAPI Go is an independent project and is not affiliated with FastAPI." (the same wording as the footer in D-082).

Do not write: Japanese internal documents as main links (it is enough that they can be reached from "Contributing"), `PLAN.md` progress, a list of unimplemented features (it goes stale; leave status to CHANGELOG and the site), or handwritten Go code (C18).

### 9.3 CONTRIBUTING.md (draft)

Within 60 lines. It is the entry point to `contributing/` on the site, and it does not repeat the content.

```markdown
# Contributing to FastAPI Go

Thank you for helping. The full contributor guide is on the documentation site:
https://<owner>.github.io/fastapi-go/contributing/ (source: site/docs/en/contributing/).

## Quick summary

- Discuss first. Open an issue before you start a new feature, a public API change,
  a new dependency, or a change that makes FastAPI Go behave differently from FastAPI.
  Small bug fixes, tests, and documentation fixes can go straight to a pull request.
- Write tests first. Take expected values from the behavior of FastAPI, Starlette,
  uvicorn, and Pydantic (their source and tests), not from memory. `make ref` fetches
  the pinned versions into .ref/.
- Run `make verify` before you open a pull request.
- Use Conventional Commits, for example `fix(uvicorn): ...`.
- Fill in the pull request template.
- Do not edit PLAN.md or docs/plan/. Maintainers record tasks and decisions.
- AI tools are welcome, but you are responsible for every change you submit.

## Reporting security issues

Do not open a public issue. See SECURITY.md.

## Code of conduct

This project follows the Code of Conduct in CODE_OF_CONDUCT.md.

## License

Contributions are licensed under the Apache License 2.0 (see LICENSE). <one sentence matching the conclusion of OQ-5>
```

### 9.4 CODE_OF_CONDUCT.md

**Choice (recommended): adopt Contributor Covenant 3.0.**

| Option | Pros | Cons |
|---|---|---|
| **Contributor Covenant 3.0 (recommended)** | It is the latest version on the official site, and it is maintained. The official text expects each community to rewrite the reporting and response section (Addressing and Repairing Harm) (the place for `[NOTE: …]`). The stages (warning, temporary restriction, temporary suspension, permanent ban) are written as guidance that a small project can run | Newer than 2.1, so there are fewer adoptions and translations. The text is under CC BY-SA 4.0, so the rewritten `CODE_OF_CONDUCT.md` is also CC BY-SA 4.0. (It is a different document from the Apache-2.0 code, so the issue is small, but keep the Attribution at the end of the file.) |
| Contributor Covenant 2.1 | The most widely adopted. The reporting contact is in one place, `[INSERT CONTACT METHOD]`, which is simple | Not the latest version ("Latest Version" on the official site is 3.0). The license of the text could not be confirmed on the official page (check the original Attribution section in P14-25) |
| Go Community Code of Conduct | Familiar to Go users | The wording assumes the Go project's governance (committee, contact point), so much of it would need replacing |
| Write our own | - | No reason to design the normative wording ourselves |

**Reporting contact (follows D-075)**: do not write a contact address (email, and so on). Use GitHub's means instead. However, our research found that GitHub's "reported content" to maintainers works **only for public repositories owned by an organization**. It does not work for this repository, which is owned by a personal account (module path `github.com/<owner>/fastapi-go`). So there is no way on GitHub to tell the maintainers about a violation of the code of conduct **privately**. Write the following intent in `[NOTE: describe your means of reporting here.]` (draft. Revise it according to the conclusion of OQ-2).

```markdown
## Reporting an Issue

Report behavior in this project's spaces with the tools GitHub provides:

- Use **Report content** on the issue, pull request, discussion, or comment. GitHub reviews
  the report under the GitHub Community Guidelines.
- If you are comfortable raising the matter in public, open an issue that starts with
  "Conduct:". A maintainer will respond and can hide, lock, or delete content and block accounts.

This repository is owned by a personal account, so GitHub does not offer a private way to
report content to its maintainers. Do not use the security advisory form for conduct reports.
```

- Keep "Addressing and Repairing Harm" as in the 3.0 guidance, and remove only the `[NOTE …]` (do not add our own procedure).
- Options (OQ-2): (a) only the GitHub means, as above (per D-075; recommended), (b) move to an organization and enable reported content (the module path changes, and all code and documents need rewriting, even before v0.1.0), (c) place a contact address only for the code of conduct (a change to D-075).

### 9.5 SECURITY.md (draft)

```markdown
# Security Policy

## Supported versions

FastAPI Go is in the v0.x series. Security fixes are made on `main` and released in a patch
release of the latest minor version.

| Version | Supported |
|---|---|
| Latest minor release (v0.Y.x) | Yes |
| Older minor releases | No |

## Reporting a vulnerability

Do not report security vulnerabilities in public issues, pull requests, or discussions.

Report them privately with GitHub's private vulnerability reporting: open the **Security** tab
of this repository and select **Report a vulnerability**
(https://github.com/<owner>/fastapi-go/security/advisories/new).

Please include:

- the affected package and version or commit,
- a minimal way to reproduce the problem,
- the impact you expect, and
- a suggested fix, if you have one.

## What happens next

- We aim to acknowledge the report within <N> days. <OQ-3>
- We discuss the report in the private advisory, and may invite you to a temporary private fork
  to work on the fix.
- We publish the fix in a patch release together with the advisory. GitHub can assign a CVE.
- We credit you in the advisory unless you ask us not to.

## Scope

In scope: the Go module github.com/<owner>/fastapi-go (the root package, its subpackages,
the uvicorn server, and the fastapi-go CLI) and the module github.com/<owner>/fastapi-go/cmd/fastapi-go-vet.

Out of scope:

- vulnerabilities in FastAPI, Starlette, uvicorn, or Pydantic: report them to those projects;
- vulnerabilities in third-party Go modules: report them upstream, and tell us if FastAPI Go is affected;
- code under examples/ and compat/, which is not meant for production (open a normal issue
  if an example teaches an unsafe practice).
```

- Confirm the URL form (`/security/advisories/new`) for "Report a vulnerability" in P14-25, using the GitHub Docs or the actual screen. (In the documents checked this time, it was described as a button on the Advisories page.)
- Enable private vulnerability reporting in the repository settings (Settings → Advanced Security → Private vulnerability reporting. A user action, P14-28). Until it is enabled, the steps in `SECURITY.md` cannot be used. So the merge may happen before it is enabled, but it must be enabled before publication (P14-28).
- Do not write: an email address, a PGP key, a response time that is not decided, or "we fix all versions".

### 9.6 CHANGELOG.md

Keep the current structure (Keep a Changelog, `## Unreleased`, the Breaking changes section) and fix the following.

1. Replace the links in the opening paragraph to the Japanese internal documents (`docs/design/api.md` §15, `docs/release.md`) with an absolute URL to the site's `contributing/release.md` (the versioning policy). (Or add `(Japanese)`.)
2. Place the section that `release-notes.md` imports: `<!--docs:start releases-->` after the opening paragraph, and `<!--docs:end releases-->` at the end of the file (the Markdown markers in `public-docs.md` §4.2). `release-notes.md` uses `{* CHANGELOG.md region[releases] *}`.
3. Rules inside the section:
   - Version headings use `## X.Y.Z - YYYY-MM-DD` (`docs/release.md` §2, item 5). Do not use reference-style links (`## [0.1.0]` and a definition at the end), because definitions outside the section are not resolved on the site.
   - Links must be **absolute URLs** (a site URL or a GitHub blob URL). CHANGELOG is shown in two places, the repository root and the site's `release-notes.md`, and a relative link breaks in one of them.
   - Subheadings are Added, Changed, Deprecated, Removed, Fixed, and Security from Keep a Changelog, plus this project's Breaking changes and Behaviour differences.
   - Do not write internal IDs or section numbers of `docs/compat.md` (such as `§4.68`). Describe the difference in the text, and link to `compatibility/differences.md` (fix the current "(§4.68)").
4. Spelling: the site uses US spelling (`public-docs.md` §6.1). The "Behaviour" in CHANGELOG is aligned to "Behavior", because the section appears on the site.

### 9.7 NOTICE and LICENSE

- `LICENSE`: keep the full text of Apache-2.0 as it is (do not change it, including the appendix template).
- `NOTICE`: keep the content (the versions, licenses, copyright notices, and scope of the referenced FastAPI, Starlette, and uvicorn; the Swagger UI oauth2-redirect page ported verbatim; the dependencies such as grpc-go and protobuf-go), and **translate it to English** (because it is read together with the distributed files; OQ-6). The top lines are "FastAPI Go" and "Copyright 2026 FastAPI Go contributors" (the same copyright notice as the footer in D-082). Remove references to section numbers in `CLAUDE.md`.
- `about/license.md` (P14-18) gives the main points of `LICENSE` and `NOTICE`, with links.

### 9.8 .github/ISSUE_TEMPLATE/

Use YAML issue forms (they can make fields required, and use the same approach as FastAPI).

`config.yml`:

| Key | Value |
|---|---|
| `blank_issues_enabled` | `false` |
| `contact_links[0]` | name: `Report a security vulnerability`, url: `https://github.com/<owner>/fastapi-go/security/advisories/new`, about: `Report privately. Do not open a public issue.` |
| `contact_links[1]` | name: `Ask a question`, url: the Discussions Q&A (if enabled by OQ-4. If disabled, do not add it, and questions follow the guidance in `about/help.md`, not the bug form) |
| `contact_links[2]` | name: `Documentation`, url: the site URL |

Forms (`name`, `labels`, and the main fields. `required` means the field is mandatory):

| File | name / labels | Fields |
|---|---|---|
| `bug_report.yml` | Bug report / `bug`, `needs-triage` | Confirmation (searched existing issues; not a security problem; `required`), FastAPI Go version (output of `go list -m github.com/<owner>/fastapi-go`; `required`), Go version (`go version`; `required`), OS, minimal reproduction code (`render: go`; `required`), request (such as `curl`), expected and actual results (status, headers, body; `required`), additional notes |
| `compatibility.yml` | Difference from FastAPI / `compatibility`, `needs-triage` | Confirmation (read the list of intentional differences in `compatibility/differences.md`; `required`), the FastAPI documentation page or feature, the FastAPI version used (state in the description that this project's baseline is the version in `CLAUDE.md` §2), the Python app (`render: python`), the Go app (`render: go`; `required`), the request (`required`), the FastAPI response and the FastAPI Go response (status, headers, body; `required`) |
| `feature_request.yml` | Feature request / `enhancement`, `needs-triage` | The problem to solve (`required`), the corresponding FastAPI feature (link), the proposed Go API (`render: go`), alternatives, and whether the author will implement it. Description: changes to the public API need a maintainer's decision |
| `documentation.yml` | Documentation / `documentation` | Page URL (`required`), problem (`required`), suggestion |

- Create the labels (`bug`, `compatibility`, `enhancement`, `documentation`, `needs-triage`, `good first issue`) in the repository. A form's `labels` can only apply labels that exist. Ask the user in P14-28, or have a maintainer with permission create them.
- Write the text in English, and do not use emoji (to match `public-docs.md` §6.1).

### 9.9 .github/PULL_REQUEST_TEMPLATE.md (draft)

```markdown
## Summary

<!-- What does this change and why? Link the issue, for example "Fixes #123". -->

## Checklist

- [ ] Tests were written first. Expected values come from the behavior of FastAPI, Starlette,
      uvicorn, or Pydantic (their source and tests).
- [ ] `make verify` passes.
- [ ] The behavior matches FastAPI, or the difference is described under "Compatibility notes".
- [ ] Public API changes (or N/A): the name is in `tools/facadegen/api.txt`, `make generate` and
      `make docs-ref` were run, and the godoc names the FastAPI equivalent.
- [ ] Documentation and examples are updated (or N/A).
- [ ] `CHANGELOG.md` has an entry under "Unreleased" for user-visible changes (or N/A).
- [ ] No new dependency in the core packages (or it was agreed in an issue).
- [ ] No code was copied from the reference implementations or from other projects.
- [ ] If AI tools helped, I reviewed every change and can explain it.
- [ ] PLAN.md and docs/plan/ are not changed.

## Compatibility notes

<!-- Differences from FastAPI, if any. A maintainer records them in docs/compat.md. -->

## Decisions

<!-- Design choices a maintainer should record: public API, compatibility, dependencies, defaults. -->
```

### 9.10 Rules for issues and PRs

| Item | Rule |
|---|---|
| Language | English recommended, Japanese also accepted (§2.4) |
| Issue types | The 4 types in §9.8. Empty issues are not allowed. Vulnerabilities go through private reporting |
| PRs that need an issue first | New features, public API, new dependencies, behavior that differs from FastAPI (§4.1) |
| PR scope | One topic. Generated files (the facade, `surface.txt`, and the generated regions of the reference) go in the same PR |
| Commits | Conventional Commits, in English |
| Merge | A maintainer checks that CI is green and squash merges (OQ-8). Make the PR title in the Conventional Commits form |
| Things external PRs do not change | `PLAN.md`, `docs/plan/`, `.claude/` and `tools/harness/` (without discussion), dependency files (without discussion) |
| Large numbers of automated PRs or comments | Not accepted (§8.3, item 5) |

### 9.11 Repository settings (user actions; requested in P14-28)

1. Enable private vulnerability reporting (Settings → Advanced Security).
2. Enable Discussions and create a Q&A category (if OQ-4 adopts it).
3. Create the labels in §9.8.
4. The merge method (whether to allow only squash) and branch protection (OQ-8).

### 9.12 Summary of P14-25

| Item | Content |
|---|---|
| Facts it depends on | The drafts in this section, `CLAUDE.md` §2 (version), `site/docs/en/index.md` and `features.md` (the scope of facts for the README), `examples/quickstart`, `docs/release.md`, `api.md` §15.2 (tracks), `NOTICE` and `LICENSE`, D-075, D-082, D-110 |
| Must be done first | P14-04 (`index.md` and `quickstart`), P14-34 (`docsmacro readme` and C18), answers to OQ-1 to OQ-7 in §13 |
| Checks | C18 (code regions in the README), C19 (also covers the public files at the root; §10), C03 (links that site pages make to `CODE_OF_CONDUCT.md` and others pass after this task) |
| Review | Required (the code of conduct and security policy are hard to change after publication) |

---

## 10. Adding and changing the automatic checks (implemented in P14-34)

`tools/docscheck`, `tools/docsmacro`, and `tools/internal/docsfmt` use only the standard library (D-079). The following is reflected in the table in `public-docs.md` §5.2 (orchestrator).

| ID | Name | Content | Severity | Failure message (example) |
|---|---|---|---|---|
| C18 (redefined) | readme | The part between `<!-- docsmacro:begin {* … *} -->` and `<!-- docsmacro:end -->` in `README.md` matches the result of expanding the directive. The directive syntax and the include route are the same as in `public-docs.md` §4.1 (the C01 check applies as is). Begin and end must pair up, and nesting is not allowed | error | `readme: README.md:42: the block differs from {* examples/quickstart/main.go region[app] *}; run "go run ./tools/docsmacro readme"` |
| C19 (new) | internal-ids | Target: `site/docs/**` (except the generated docsref regions and HTML comments in `reference/`), `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, and the `releases` section of `CHANGELOG.md`. Outside code blocks and inline code, it detects the regex `\b(D-\d{3}\|P\d{1,2}-\d{2}\|PH-\d{2}\|[QR]-\d{1,2})\b` (symbols named like `R-1` to `R-12` are also caught here), the design-decision symbols `\b(L\|G\|U\|AR\|RPC\|C)-\d{1,2}\b`, and the words `\b(T[123]\|R[012])\b` as whole words. | error (the `T` and `R` words are warnings. Judged by word boundaries to avoid false positives such as `ATR-1`) | `internal-ids: contributing/release.md:31: internal ID "Q-17" in a public page; describe the decision instead (contributing-docs.md section 2.3)` |
| C20 (new) | make-targets | Target: `site/docs/**`, `README.md`, `CONTRIBUTING.md`. The `<target>` in `make <target>` at the start of a line in a `sh` block (arguments such as `make -C` are ignored, and `VAR=value` is allowed), and in the inline code `` `make <target>` ``, must exist as a rule in `Makefile` (`^[a-z][a-z-]*:`) | error | `make: contributing/setup.md:58: "make docs-build" is not a Makefile target (did you mean "docs"?)` |

- `docsmacro readme [-check]`: replaces the part between begin and end in `README.md` with the expanded result (`-check` writes nothing and exits with code 1 if there is a difference). Expansion uses the same code as `stage` (`tools/internal/docsfmt`), and the output is deterministic. Outside the section, not a single byte changes.
- Either add `go run ./tools/docsmacro readme -check` to `make docs-check`, or include it in C18 of docscheck (one or the other. The implementer chooses whichever fits the existing structure. Do not check twice).
- Tests: each check has valid and invalid cases in `tools/docscheck/testdata/<check>/{ok,ng}/` (`public-docs.md` §5.4). For C19, put examples of false positives (words such as `UTF-8`, `HTTP/2`, `RFC-7230`, and `T-shirt`) in `ok`.

---

## 11. Proposed changes to tasks

The orchestrator reflects these in `docs/plan/tasks-P14.md` and others (this document does not edit them).

### 11.1 Changes to existing tasks

| Task | Change |
|---|---|
| P14-20 | Add P14-25 to deps (because `index.md` and `workflow.md` link to the root files and templates, and C03 checks that they exist). In the content, state "the table of contents in §4 of this document and the sources of facts", "the `Make targets` table comes from the `##` comments in `Makefile`", and "pass C19 and C20" |
| P14-21 | State "§5 of this document and figures F3 to F10" in the content. In the DoD review, check each figure against the original section |
| P14-22 | State "§6 of this document" and "explain the verification stages in three stages without naming them" in the content |
| P14-23 | Add P14-25 and P14-34 to deps (because `release.md` explains the CHANGELOG form, and `writing-docs.md` explains C19, C20, and readme). In the content, state "`writing-docs.md` keeps the existing sections and only adds the section in §7.8 of this document" and "the procedure for the public API is `make generate`" |
| P14-24 | State "§8 of this document. Do not write model versions; link to `CLAUDE.md` §15.1" in the content. Do the DoD review independently |
| P14-25 | Add P14-34 to deps. Match the content to §9 of this document (the README is handwritten plus `docsmacro readme`, NOTICE translated to English, the CHANGELOG section and absolute URLs, four issue forms and config, the PR template). The answers to OQ-1 to OQ-7 in §13 are a prerequisite |
| P14-18 | Match the contact point in `about/help.md` (AB-06) to §9.8, §9.11, and the conclusion of OQ-4. `about/license.md` summarizes the English NOTICE in §9.7 |
| P14-26 | Add to the cross-cutting review points: "public pages and the public files at the root have no internal IDs or operating terms (C19)", and "the steps in `contributing/` match `Makefile` and CI (C20 and review)" |
| P14-27 | Run the steps in `contributing/setup.md`, and confirm that `docsmacro readme -check` passes |
| P14-28 | Add the following to the checks before publication: (1) ask the user to set up private vulnerability reporting, Discussions (OQ-4), and labels, (2) confirm that no tracked file has secrets, personal contact details, or local absolute paths (R-c in §14. **The 2026-12-25 review confirmed that the tracked, built binary `unified` (Mach-O, about 25 MB) contains a developer's local absolute path.** Remove it before publication, and ask the user whether to remove it from the history) |
| P14-29 | `contributing/` is also a translation target (do not put it in the untranslated sections). Priority comes after the user-facing chapters |

### 11.2 Proposed new tasks

| Proposed ID | Content | deps | agent | Size |
|---|---|---|---|---|
| P14-34 | `docsmacro readme [-check]` (§10. The begin/end marker method), C18 (redefined), C19, and C20 in docscheck, with valid and invalid tests for each. Add them to `make docs-check`. If existing pages violate C19 or C20, fix them at the same time (as of 2026-12-25, no internal IDs were found in `site/docs/en/`) | P14-19 | impl | S |

### 11.3 Documents the orchestrator reflects

- `docs/design/public-docs.md`: replace `Facts` and `Depends` in appendix A.10 (§3.5), and replace the `docsmacro readme` row in §4.6 and the C18 row in §5.2 with the definitions in §10. Add the C19 and C20 rows. At the end of §7, note "decided in this document (`contributing-docs.md`)" next to "what to decide in P14-19".
- `docs/design/README.md`: add this document's row to "documents already written" (the author of this document edited only `docs/README.md`).
- `docs/plan/decisions.md`: the decisions in §12. `docs/plan/risks.md`: the risks in §14, and the Open Questions in §13 (as Q-xx).
- Consider aligning "`go generate ./...`" in `CLAUDE.md` §14 with `make generate` (the order is `schema`, then the root) (optional).

---

## 12. Proposed additions to the decision log

The orchestrator sets the numbers to the free slots when copying them (the last one as of 2026-12-25 is D-114). "Awaiting confirmation" is decided by the answers in §13.

| Proposed ID | Decision | Rationale | Impact |
|---|---|---|---|
| D-115 | The contributor chapter keeps the 28 pages in appendix A.10 of `public-docs.md` (do not change paths, H1, or nav). The table of contents, the sources of facts, the things not to write, and the figures (mermaid F1 to F11) of each page follow §3 to §8 of `docs/design/contributing-docs.md`. Reuse the existing `writing-docs.md` and only add the section in §7.8. Replace `Facts` and `Depends` in appendix A.10 with the ones in §3.5 of this document | The page structure is fully covered in P14-01, and there is no reason to add or remove pages. Fix the sources for each page so that the writer (Haiku) does not fill in facts by guessing | The briefs for P14-20 to P14-24 refer to the sections of this document. Update appendix A.10 |
| D-116 | Public scope: `CLAUDE.md` and `docs/design/*` are summarized in English and linked by blob URL. `docs/harness/*` is summarized on one page, `contributing/ai-development.md`. `PLAN.md` and `docs/plan/decisions.md` are link-only, and the rest of `docs/plan/` is not linked (same §2.2). Public pages and the public files at the root do not contain internal IDs (`D-xxx`, `Pnn-nn`, `PH-nn`, `Q-nn`, `R-nn`), design-decision symbols, or operating terms (orchestrator, wave, the names of the verification and review tiers). This is checked by C19 in docscheck. External PRs do not edit `PLAN.md` or `docs/plan/**`. Design choices and differences from FastAPI are written in English in the PR fields, and maintainers record them in the internal Japanese documents | Extends the "one authoritative place" rule of D-081 to cover how IDs are handled. English readers cannot trace the source text from an ID, and cannot follow decision replacements (appended records). Rephrases "only the orchestrator edits the plan" in `CLAUDE.md` §13 for external readers | New check C19 (P14-34). Add the rules to `writing-docs.md` |
| D-117 | The public files at the root (`README.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `CHANGELOG.md`, and `NOTICE`) and the `.github/` templates are written in English (awaiting confirmation: OQ-6). The README is handwritten. The Go code is embedded from `examples/quickstart` with the `docsmacro readme` marker method, and C18 checks that they stay in sync (this replaces the "generated from `index.md`" option in `public-docs.md` §4.6). `CONTRIBUTING.md` is a short entry point to `contributing/` on the site. CHANGELOG imports the `releases` section into `release-notes.md`, and inside the section uses absolute URLs and `X.Y.Z - YYYY-MM-DD` headings. Issues use four YAML forms (bug, difference from FastAPI, feature request, documentation) and `config.yml` (blank issues are disabled, and vulnerabilities go to private reporting). The PR template is §9.9 of this document | Aligns the English-first policy of D-072 with the entry points on GitHub and pkg.go.dev. Mechanically guarantees that the README examples run in the example's tests, and avoids rules for converting from `index.md` (admonitions, ids, relative links) | The content of P14-25, the implementation in P14-34, translation of `NOTICE` into English |
| D-118 | Vulnerabilities are received only through GitHub's private vulnerability reporting. Supported versions are the latest minor of v0.x. The response target: (awaiting confirmation: OQ-3). Adopt Contributor Covenant 3.0 for the code of conduct (awaiting confirmation: OQ-1). Reports of conduct violations are limited to GitHub's means (Report content and public issues), and the text states that the "report to maintainers" feature of GitHub cannot be used for a repository in a personal account (awaiting confirmation: OQ-2) | Follows D-075 (no contact address written). 3.0 is the latest official version, and it expects each community to rewrite the reporting and response section. Reported content is a feature only for public repositories owned by an organization (confirmed in GitHub Docs) | The content of `SECURITY.md` and `CODE_OF_CONDUCT.md`. In P14-28, ask the user to enable private vulnerability reporting |
| D-119 | Contribution practice: new features, public API, new dependencies, and behavior that differs from FastAPI are discussed first in an issue. Commits use Conventional Commits (in English). A maintainer checks that CI is green and squash merges the PR (awaiting confirmation: OQ-8). English is recommended for issues and PRs, and Japanese is also accepted. The contribution license follows Section 5 of the Apache License 2.0, and no CLA or DCO is required (awaiting confirmation: OQ-5). The use of AI tools is allowed. The PR template asks the submitter to confirm that they understand and can explain every change (disclosure is optional; awaiting confirmation: OQ-7) | Keeps procedures to a minimum for a small project, while protecting "human judgment" and "review load" as in FastAPI's contributor guide | `workflow.md`, `ai-development.md`, the PR template, `CONTRIBUTING.md` |

---

## 13. Open Questions (items that need the user's confirmation)

| ID | Question | Recommended | Alternatives | Affected items |
|---|---|---|---|---|
| OQ-1 | Which code of conduct to adopt | **Contributor Covenant 3.0** (the latest version, designed on the premise that the reporting and response section is rewritten. The text is under CC BY-SA 4.0) | 2.1 (the most widely used, but not the latest), Go Community Code of Conduct | `CODE_OF_CONDUCT.md` |
| OQ-2 | There is no way on GitHub to report a code of conduct violation to maintainers privately (reported content is only for organization repositories). What to do? | **(a) As in D-075, use only GitHub's means (Report content and public issues), and state the limitation in the text** | (b) Move the repository to an organization and enable reported content (the module path changes, and all code and documents need rewriting, even before v0.1.0), (c) place a contact address only for the code of conduct (a change to D-075) | `CODE_OF_CONDUCT.md`, `about/help.md` |
| OQ-3 | Whether to write a response target in `SECURITY.md`, and if so, how many days | **Write "We aim to acknowledge reports within 7 days (best effort)."** | Write no number and only "as soon as possible", or 14 days | `SECURITY.md` |
| OQ-4 | Whether to enable GitHub Discussions as the place for questions | **Enable it, and use the Q&A category as the place for questions** (limit issues to bugs and proposals, as FastAPI does) | Do not enable it (questions are issues too; add "Question" to the forms) | `config.yml`, `about/help.md`, `contributing/index.md`, the settings in P14-28 |
| OQ-5 | How to handle the contribution license (CLA and DCO) | **Require neither** (under Section 5 of the Apache License 2.0, what is submitted in a PR is provided under the same license) | DCO (`git commit -s` and a CI check), CLA | `CONTRIBUTING.md`, `contributing/index.md`, PR template |
| OQ-6 | May the public files at the root (README, NOTICE, and others) be in English? Should a Japanese README be kept alongside? | **English only.** Japanese readers go to the Japanese site (P14-29). NOTICE is also in English | Keep `README.ja.md` alongside (doubles the maintenance and they drift apart) | `README.md`, `NOTICE`, whether to add one line to the language rule in `CLAUDE.md` §12 |
| OQ-7 | Whether to require disclosure of AI-assisted contributions | **Disclosure is optional.** The PR template asks contributors to confirm that, if they used AI, they reviewed every change and can explain it | Make disclosure required (write the tools used in the PR, or a trailer such as `Assisted-by:`) | PR template, `ai-development.md`, `workflow.md` |
| OQ-8 | Merge method and branch protection | **Allow only squash merge, and do not protect the branch for now** (so that the current practice, where maintainer sessions push directly to `main`, does not change. Adding required status checks would also stop direct pushes) | Protect the branch, and make only administrators exceptions | `workflow.md`, repository settings |

---

## 14. Risks (proposed additions to `risks.md`)

| Proposed ID | Risk | Impact | Mitigation |
|---|---|---|---|
| R-a | There is no way to report a code of conduct violation privately (if OQ-2 option (a) is adopted) | Victims hesitate to report. The code of conduct becomes a formality | State the limitation in the text, and point to GitHub's Report content. Reconsider moving to an organization (OQ-2 option (b)) if the community grows |
| R-b | The steps in `contributing/` (`make` targets, CI jobs, versions) do not keep up with changes to `Makefile` and the workflows | New contributors get stuck on the steps | C20 mechanically checks that the targets exist. Versions are stated in the text with the name of the source file. Run the steps with `docs-smoke` in P14-27 |
| R-c | When the repository is made public, every tracked file becomes public. The 2026-12-25 review found that the tracked, built binary `unified` (added in commit `3901dae`) contains a developer's local absolute path | Information about a personal environment is published. It stays in the history, so removing it from HEAD alone still leaves it visible | Before P14-28, create a commit that removes it, and ask the user whether to remove it from the history (rewriting with `git filter-repo` or similar; the user decides). Add `/unified` to `.gitignore`. Add a check for similar binaries (executables at the root) to the P14-28 steps |
| R-d | The internal documents are in Japanese, so English contributors cannot read the design rationale | More PRs that do not follow the design, and more review round trips | Put the rules needed for action into an English summary (§2.1), and run it so that maintainers record what is written in English in the PR fields (§2.5) |
