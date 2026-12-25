# Document structure design (PH-09)

- Status: decided (PH-09, 2026-12-23). **PH-13 done (2026-12-23)**. §5 (splitting PLAN.md) has been carried out. The current `PLAN.md` is an index, and the tasks are in `docs/plan/` (the structure in §5.1).
- Scope: the structure of `CLAUDE.md`, `PLAN.md`, and `docs/`, and the routes that let readers read the materials they need, only when they need them.
- Related: "How to read the documents" at the top of `CLAUDE.md`, [`../README.md`](../README.md) (index), and the proposed additions to the decision log D-033 to D-036 (§7).

---

## 1. Background and goals

- `CLAUDE.md` is loaded in full, automatically, by every sub-agent each time it starts. Before the split it had 1,018 lines, well above the official guideline (about 200 lines). The cost grew, and important rules were buried (R-12).
- `PLAN.md` is also about 1,050 lines, and the orchestrator and the harness CLI read all of it each time. Ordinary work needs only the index (progress and focus) and a few dozen lines for the assigned task.
- Goals:
  1. `CLAUDE.md` holds **only the rules that everyone needs every time**. The limit is 300 lines (296 lines after the split).
  2. Everything else is read **only when needed, and only the relevant section of the relevant file**. The route has two steps: "references in the brief → index in `docs/README.md`".
  3. Do not break existing references of the form "CLAUDE.md §N" (keep section numbers stable).
  4. Do not lose information in the move (verbatim moves, and mechanical comparison).

## 2. Policy

1. **Keep section numbers stable with stubs.**
   - `CLAUDE.md` keeps all numbered headings (`## N.` and `### N.M`). A moved section becomes its key points (the required rules only) and a link to where it moved.
   - The destination document also uses the original section number, and starts with "Originally CLAUDE.md §N".
   - As a result, "CLAUDE.md §16.7" resolves to `docs/harness/design.md` §16.7 through the stub. Existing references inside and outside the repository (PLAN.md, code comments, hook messages, templates, briefs) do not need to be rewritten.
2. **Moves are verbatim.** Rewriting and summarizing are written only in the stubs in `CLAUDE.md`. Revising the body at the destination is treated as an ordinary change, separate from the move.
3. **Each piece of content has one authoritative place.** The authority for moved text is at its destination, and a stub is a copy of the key points. If they differ, the destination is authoritative, and the stub is corrected. The authority for the public API is the body of `api.md` (the body takes precedence over appendix A).
4. **Do not use `@` imports.** Importing with `@path` loads the full text every time, and the split would lose its purpose. Only Markdown links (paths) are placed, and agents read them when needed.
5. **Fix the reading order.**
   1. `CLAUDE.md` (automatic)
   2. The sections listed under "References" in the brief
   3. If that is not enough, the table in `docs/README.md` §1
   4. The relevant section of the relevant file (do not read whole files)
   - The more specifically the brief (`harness brief`) names the places to read, the less step 3 is needed.

## 3. Document roles and when to read them

| Document | Role | Who reads it, and when | Who edits it |
|---|---|---|---|
| `CLAUDE.md` | Summary of the purpose, the table of reference implementations, design principles, the compatibility policy, the workflow, conventions, how PLAN.md is operated, the structure of the team, and the report contract. The headings and key points of all sections | Everyone, every time (automatic) | Orchestrator (design changes come from a proposal by design) |
| `docs/README.md` | Index (type of work → what to read), the list of reference implementations and research notes, the list of documents and where the original sections moved | When the references in the brief are not enough | Orchestrator, docs |
| `docs/design/doc-structure.md` (this document) | Document structure design, maintenance rules, the PLAN.md split specification | When adding or moving documents, and PH-13 | design |
| `docs/design/README.md` | Table of contents and status of design documents | When looking for a design document | design, docs |
| `docs/design/api.md` | Authority for the public API (P0-05). Appendix A is the body of the original §5 | When working on the public API, tags, DI, responses, or exceptions | design (changes are recorded in the decision log together with the change) |
| `docs/design/architecture.md` | Original §1, §4, §6, §7 | When working on layers, structure, or goroutines | design |
| `docs/design/graphql.md`, `grpc.md` | Original §8 and §9 (initial design) | P10, P11 | design |
| `docs/design/schema-naming.md`, `union.md`, and others | Individual designs | The relevant task | design |
| `docs/reference/*.md` | Research notes on the reference implementations | Before designing or implementing the relevant feature (only the relevant section) | design |
| `docs/compat.md` | Compatibility matrix, and the record of intentional incompatibilities | Compatibility decisions, test, docs | docs (the facts are given by the orchestrator) |
| `docs/harness/orchestration.md` | Original opening (summary of the structure), the second half of §11, §15.2 to §15.4 | When the orchestrator runs tasks, or when a sub-agent wants to check a step | Orchestrator, design |
| `docs/harness/design.md` | Original §16 (except §16.6) | PH tasks, and checking the harness specification | design, impl (PH) |
| `docs/harness/README.md` (PH-12) | How to use the harness | New sessions | docs |
| `PLAN.md` | Index of the plan (key points of operation, owner roles, progress summary, current focus, milestones, phase list. Split in PH-13) | Orchestrator, harness | Orchestrator only |
| `docs/plan/*` (created in PH-13) | Tasks by phase (`tasks-<Phase>.md`), the decision log (`decisions.md`), and risks (`risks.md`) | Orchestrator, harness. Sub-agents go through the brief | Orchestrator only |

The table of "must read / read as needed" for each type of work has **`docs/README.md` §1 as its only home** (the minimum set for each role is §1.1, and the materials for each target feature are §1.2). This document keeps no copy, because two copies would drift apart. The idea of the minimum set for each role is as follows.

- **design**: The authority for the public API (`api.md`) and the reference implementations that are the basis for decisions (research notes and `.ref/`) must be read. `architecture.md` and `compat.md` are read when a decision is unclear.
- **impl / test**: The places referenced in the brief must be read. Read the relevant row in §1.2 only when the brief is not enough (do not read whole documents). For test, add `CLAUDE.md` §10 and `compat.md` as the authority on compatibility.
- **review**: The DoD, the referenced places, and the criteria for checking (`CLAUDE.md` §3, §10, §12). All the criteria are in `CLAUDE.md`, so the only extra material to read is what is used to check against the reference implementations.
- **docs**: Use only the facts written in the brief. Use design documents only to check facts, and do not fill gaps by guessing.

## 4. Structure of CLAUDE.md

### 4.1 Criteria for what stays and what moves

- **Keep**:
  - Things almost every task needs: §3 design principles, §10 compatibility policy, §11 commands, §12 conventions and dependency policy, §14 notes, §15.1 structure, §16.6 report contract.
  - Rules where a violation is costly and nothing else enforces them: the "implementation authority is the source and tests of the reference implementation" in §2 with the table of reference implementations, and the non-goals in §1.
  - Short rules the orchestrator uses every time: §13.
- **Move**: details needed only for specific work. API details, architecture diagrams, the Python correspondence table, goroutine details, GraphQL and gRPC, orchestration procedures, and harness design.
- **Keep only a summary**: §1 (the purpose and definition of success are summarized, the non-goals are verbatim), §2 (the list in the second half), §11 (the 10 stages), §15.2 (only the rules that affect sub-agents).

### 4.2 Stub format

- Moved section (`## N.`): the heading, 3 to 15 lines of key points (required rules only), and "full text: <path> §N".
- Moved subsection (`### N.M`): make it one line, `### N.M heading → <destination> §N.M`. Do not delete the heading. Put the key points in the parent section.
- At the start of the destination, write: the original section number, the task and date of the move, when to read it, and that "§N" in the body is the number in the original `CLAUDE.md`.
- If a heading must change at the destination (A.1 to A.7 in the `api.md` appendix), add "(original §5.N)" to the heading.

### 4.3 Destinations of the original sections (mapping table)

Line numbers are from `CLAUDE.md` before the split (last changed in commit `07bf9ff`. You can view it with `git show 07bf9ff:CLAUDE.md`).

| Original section | Heading | What stays in `CLAUDE.md` | Destination (verbatim) | Original lines |
|---|---|---|---|---|
| Opening | - | Three lines of description (verbatim), a one-line summary of the structure, "How to read the documents" (new) | Summary of the structure → `harness/orchestration.md` §0 | 1-12 |
| §1 | Purpose (definition of success, non-goals) | The opening sentence (verbatim), a summary of the purpose and definition of success, the non-goals (verbatim) | Full text → `design/architecture.md` §1 | 16-52 |
| §2 | Reference implementations | The rules and table (verbatim), two lines of key points | Second half (fetch steps, list of research notes) → `README.md` §2 | 56-102 |
| §3 | Design principles | Full text (verbatim) | - | 106-143 |
| §4 | Architecture (§4.1 to §4.3) | Headings and key points | Full text → `design/architecture.md` §4 | 147-218 |
| §5 | Core API design (§5.1 to §5.7) | Headings, key points, and the destination of each subsection | Full text → `design/api.md` appendix A (A.0 to A.7) | 222-485 |
| §6 | Python → Go mapping table | One line of key points | Full text → `design/architecture.md` §6 | 489-513 |
| §7 | Goroutine usage policy | Required rules | Full text → `design/architecture.md` §7 | 517-547 |
| §8 | GraphQL design | Key points | Full text → `design/graphql.md` | 551-579 |
| §9 | gRPC design | Key points | Full text → `design/grpc.md` | 581-600 |
| §10 | Compatibility policy | Full text (verbatim) | - | 604-624 |
| §11 | Development workflow | Commands (verbatim), a summary of "How to run one task" | "How to run one task" → `harness/orchestration.md` §11 | 628-662 |
| §12 | Coding conventions (dependency policy) | Full text (verbatim) | - | 666-706 |
| §13 | PLAN.md operating rules | Full text (verbatim), and the target structure after the split (added) | - | 710-720 |
| §14 | Notes | Full text (verbatim) | - | 722-727 |
| §15.1 | Team structure and model assignment | Full text (verbatim) | - | 731-742 |
| §15.2 to §15.4 | Rules, standard pipeline, brief template | Headings, key points of §15.2 | Full text → `harness/orchestration.md` same numbers | 744-823 |
| §16.1 to §16.5 | Principles, structure, agent definitions, pipeline, CLI | Headings, common restrictions | Full text → `harness/design.md` same numbers | 827-931 |
| §16.6 | Report contract | Full text (verbatim) | - | 933-962 |
| §16.7 to §16.11 | Hooks, skills, permissions, records, quality | Headings | Full text → `harness/design.md` same numbers | 964-1018 |

Paths are relative to `docs/`. Separator lines (`---`) are omitted to match the structure of the destinations.

### 4.4 Confirming that nothing is missing

In PH-09, the following three points were checked mechanically.

1. **Lines present**: of the original 1,018 lines, each of the 850 lines other than blank lines and separator lines exists as an exact match somewhere in the documents after the split (`CLAUDE.md`, `docs/README.md`, `docs/design/{architecture,api,graphql,grpc}.md`, `docs/harness/{orchestration,design}.md`). Heading lines were also counted as matches when a stub adds "→ destination" after them, and when appendix A has a new title (`### A.N …（元 §5.N）`). Result: 0 lines missing.
2. **Block continuity**: each range in the table in §4.3 (31 blocks) exists in the destination as a contiguous block (in the same order). Result: all match.
3. **Headings and code blocks**: all 42 numbered headings remain in `CLAUDE.md` in the same order. The number of code block fences was 36 originally, and the total in the destinations and `CLAUDE.md` is also 36 (no duplicates).

Steps to reproduce check 1 (no output means nothing is missing):

```sh
git show 07bf9ff:CLAUDE.md > /tmp/orig.md
cat CLAUDE.md docs/README.md docs/design/{architecture,api,graphql,grpc}.md \
    docs/harness/{orchestration,design}.md > /tmp/new.md
grep -vxE '[[:space:]]*|---' /tmp/orig.md | sort -u | while IFS= read -r l; do
  case $l in
    '### 5.'[1-7]' '*) n=${l#'### 5.'}; grep -qxF -- "### A.${n%% *} ${n#* }（元 §5.${n%% *}）" /tmp/new.md ;;
    '#'*) grep -qF -- "$l" /tmp/new.md ;;
    *) grep -qxF -- "$l" /tmp/new.md ;;
  esac || printf 'MISSING: %s\n' "$l"
done
```

### 4.5 Maintenance rules

1. Before adding anything to `CLAUDE.md`, ask "does everyone need this every time?". If not, write it in `docs/`, and put only a one-line route in `CLAUDE.md` if one is needed.
2. The limit for `CLAUDE.md` is 300 lines. If it is about to exceed that, move content using the criteria in §4.1.
3. Do not renumber sections. Add new sections at the end (§17 onward). When removing a section, keep the heading and write "(removed. reason)".
4. After revising the body at the destination, check that it does not contradict the key points in the `CLAUDE.md` stub. Update the stub only when a required rule changes.
5. When you create a new document, list it in `docs/README.md` (the table in §1 and the list in §3). If it is a design document, list it in `docs/design/README.md` too.
6. New references point directly to the destination (for example, `docs/design/architecture.md §4.3`). Existing "CLAUDE.md §N" references are resolved by the stubs, so they do not need to be rewritten in a hurry.
7. The "References" in a brief (`harness brief`) name the documents and sections to read, specifically. Do not have the reader read whole documents.

## 5. Design of the PLAN.md split (carried out in PH-13)

> This section is the PH-13 specification, and it was carried out in PH-13 (done 2026-12-23). The structure below is the current one (`CLAUDE.md` §13).

### 5.1 Target structure

```
PLAN.md                          Index (150 lines or fewer): key points of operation, owner roles, progress summary, current focus,
                                 milestones, phase list (a link to each phase's file),
                                 links to the decision log and risks
docs/plan/
├── tasks-P0.md … tasks-P13.md   Tasks by phase (move the body of the current "### P<n> …" section as is)
├── tasks-PH.md                  Development harness tasks
├── decisions.md                 Decision log (table of D-xxx; append-only)
└── risks.md                     Open Questions (Q-xx) and Risks (R-xx)
```

- Estimated lines of the index: header and owner roles about 30 lines, progress summary and current focus about 30 lines, milestones and the dependency diagram about 25 lines, phase list about 20 lines, links to the decision log and risks, and separators about 15 lines. Total about 120 lines.
- Counts before the split (2026-12-23): 152 tasks, 32 decisions (D-001 to D-032), 10 Open Questions, 12 Risks.

### 5.2 Content and format of each file

**PLAN.md (index)**

```markdown
# PLAN.md — FastAPI Go development plan and task management

This file is the index of the plan. Tasks are in docs/plan/tasks-*.md, the decision log is in docs/plan/decisions.md,
Open Questions / Risks are in docs/plan/risks.md. For operating rules, see `CLAUDE.md` §13.

- Status markers: … (keep the current line)
- Format of each task: … (keep the current line)
- Last updated: YYYY-MM-DD (…)        ← the harness updates it. Put only one line before the first "## "

### Owner roles (`agent:`) and models   ← keep the current table and notes

## 0. Progress summary                    ← keep the current table format (the harness updates it)
### Current focus

## 1. Milestones                ← keep the table and the dependency diagram

## 2. Task list
| Phase | Name | File |
|---|---|---|
| P0 | Project foundation (M0) | [`docs/plan/tasks-P0.md`](docs/plan/tasks-P0.md) |
| PH | Development harness (foundation for sub-agent development) (M0) | [`docs/plan/tasks-PH.md`](docs/plan/tasks-PH.md) |
| … (same order as the progress summary) | | |

## 3. Decision log
[`docs/plan/decisions.md`](docs/plan/decisions.md) (from D-001. Append-only)

## 4. Open Questions / Risks
[`docs/plan/risks.md`](docs/plan/risks.md)
```

- The heading names ("Progress summary", "Milestones", "Task list", "Decision log", "Open Questions / Risks") and their numbers do not change. The harness parser (`sectionRange`) and existing references (such as "the decision log in PLAN.md") depend on them.
- The "Name" column is the text of the current `### P<n> <name> (<M>)` heading, with `### ` and the ID removed.

**docs/plan/tasks-\<Phase\>.md**

```markdown
# P1 Foundation libraries (M1)

The index is [`PLAN.md`](../../PLAN.md). For the format and operating rules, see `CLAUDE.md` §13. Only the orchestrator edits this file.

(If the phase has an introduction, put it as in the current section)

- [ ] **P1-01** … — deps: … — agent: `impl`
  - Content: …
  - DoD: …
```

- The H1 uses the text of the current `### ` heading as it is. `<Phase>` in the file name is the prefix of the task ID (`P0` to `P13`, `PH`).
- The format of task lines and body, and the interpretation rules of D-023, are the same as now.

**docs/plan/decisions.md**

```markdown
# Decision log

The index is [`PLAN.md`](../../PLAN.md). Append-only (do not rewrite the "Decision" cell of an existing row).

| ID | Date | Decision | Rationale / notes |
|---|---|---|---|
| D-001 | 2026-12-23 | … | … |
```

- Append-only practice: when a provisional decision (such as D-027) is decided or withdrawn, append a new D-xxx. In the original row, you may only add a note such as "→ decided in D-yyy" at the end of "Rationale / notes".

**docs/plan/risks.md**

```markdown
# Open Questions / Risks

The index is [`PLAN.md`](../../PLAN.md).

## Open Questions
| ID | Question | When to decide | Current policy |
|---|---|---|---|

## Risks
| ID | Risk | Impact | Mitigation |
|---|---|---|---|
```

### 5.3 Invariants (checked by `plan lint`)

1. Task IDs are unique across all task files. A task whose ID is `X-n` is in `tasks-X.md`.
2. The phase list in the index (the table in §2) and the rows in the progress summary have the same phases in the same order. The linked files exist. No file in `docs/plan/tasks-*.md` is unreachable from the index.
3. The index does not contain task lines, decision rows, or Q / R rows. Decisions go only in `decisions.md`, and Q / R go only in `risks.md`.
4. The values in the progress summary match the totals of all task files (the current check is extended to all files).
5. Decision, Q, and R IDs are unique, and each row has 4 cells. Decision dates are in YYYY-MM-DD.

### 5.4 Requirements for the harness CLI

MUST items are included in the DoD of PH-13. SHOULD items are recommended. If one is not included, write the reason in the decision log.

| # | Target | Requirement | Category |
|---|---|---|---|
| H1 | Reading | How the location of `PLAN.md` is found stays as it is (`--plan` / `HARNESS_PLAN` / `HARNESS_ROOT` / search upward). Other files are found by their paths relative to the directory of `PLAN.md`, and are determined from the links in the index. Do not rely on glob order (because `tasks-P10.md` sorts before `tasks-P2.md`). The order of tasks is the order of the table in the index, and within a file it is the order of appearance | MUST |
| H2 | Reading | The single-file format (the current `PLAN.md`) can also be read. If the "Task list" in the index has no link table, it is treated as the single-file format. A mixed state, with tasks in both the index and `docs/plan/`, is a lint error | MUST (for migration) |
| H3 | Model | `Task`, `Decision`, the new `Question` and `Risk`, `Problem`, and the lint `Issue` have a file (repository-relative path) and a line. Messages take the form `docs/plan/tasks-P1.md:12: …` | MUST |
| H4 | `plan list` / `next` / `summary` | Covers all task files. The output format does not change | MUST |
| H5 | `plan show <ID>` | For a task ID, shows the file, line range, and body. For `D-xxx`, shows the decision. For `Q-xx` / `R-xx`, shows the row in `risks.md`. `M<n>` (a milestone row) can also be looked up | MUST (`M<n>` is SHOULD) |
| H6 | `plan set` | Task lines (marker, completion date, note) update the file of that task. The progress summary and "Last updated" update `PLAN.md`. Only write files whose content changes. Build the new content of all files in memory, and confirm by re-parsing and linting that no errors increase. Then write each file through a temporary file and rename. If a failure happens partway, restore the files already written to their original content, and report | MUST |
| H7 | `plan lint` | Extends the current checks to all files, and adds the invariants in §5.3. The append-only check of the decision log compares against `git show HEAD:docs/plan/decisions.md`, and warns if a row with an existing ID disappears or if a "Decision" cell changes (omitted in an environment without git) | MUST (the append-only check is SHOULD) |
| H8 | `plan summary --write` (new) | Recalculates the progress summary from all tasks and writes it to `PLAN.md` (for repair after manual edits) | SHOULD |
| H9 | `plan split` (new) | Splits a single-file `PLAN.md` into the form in §5.2. `--dry-run` shows the output destinations and line counts. Before and after the split, it checks by itself that the set of task IDs, the body of each task, and the decision, Q, and R rows match, and it does not write if they do not | SHOULD (not needed if the orchestrator splits by hand) |
| H10 | `brief` | The task body is taken from the task file. Adds `docs/harness/`, `docs/plan/`, and `docs/README.md` to the extraction of references (`refRe`) | MUST (extending `refRe` is SHOULD) |
| H11 | Existing behavior | The interpretation rules of D-023 (expansion of `Mn`, handling of `[-]`, position of the completion date) do not change | MUST |
| H12 | Tests | Has golden tests with split fixtures (for example, `testdata/split/`). The targets are parse, set (two files are updated), lint (duplicate IDs across files, orphan files, prefix mismatch, mixed state), and show (D / Q / R). Existing tests for the single-file format also pass as they are | MUST |

### 5.5 Requirements for hooks, permissions, and scope

| # | Target | Requirement |
|---|---|---|
| G1 | PreToolUse (Edit / Write) | Rejects edits to `PLAN.md` and `docs/plan/**` by sub-agents. The decision is the same as for the current `PLAN.md`, and it also covers paths inside the worktree, paths containing `..`, and the resolved targets of symlinks |
| G2 | PreToolUse (Bash) | Rejects, as for `PLAN.md`, commands that rewrite files under `docs/plan/` with redirects, `tee`, `sed -i`, `mv` / `cp` / `rm`, and similar. Also rejects sub-agents running `harness plan set` / `plan split` / `plan summary --write` |
| G3 | Permissions for fa-docwriter | Removes `docs/plan/**` from the allow list (`docs/**` and others). Denial takes precedence over allowance |
| G4 | PostToolUse | Runs `plan lint` also on Edit / Write of `docs/plan/**`, in addition to `Edit(/PLAN.md)` (added to the `if` condition in `settings.json`) |
| G5 | SessionStart / SubagentStart | The status summary is built from the plan across multiple files. The SubagentStart note ("do not edit PLAN.md") is changed to "do not edit PLAN.md or docs/plan/" |
| G6 | scope check | Treats changes to `docs/plan/**` as violations, in addition to `PLAN.md` ("only the orchestrator may edit it") |
| G7 | Tests | Adds Edit, Bash, and fa-docwriter cases for `docs/plan/**` to the table test of the guards. Keeps the existing case that `docs/PLAN.md` is outside the protection |

### 5.6 Document updates (PH-13 checklist)

- `CLAUDE.md` §13: change "Target structure" and "Current state (transition)" to the current description. Add `docs/plan/**` to the common restrictions in the §16 stub.
- `docs/harness/design.md`: update §16.2 (structure), §16.3 (common restrictions, the write scope of fa-docwriter), §16.5 (CLI), §16.7 (hooks), and §16.9 (protection of PLAN.md).
- Add `docs/plan/` to the prohibited items in `.claude/agents/*.md`, and to "Do not touch" in `tools/harness/templates/_parts.md`.
- Mark the `plan/` row in §3 of `docs/README.md` as created. Also update the status at the top of this document.

### 5.7 Migration steps

1. PH-13 (impl): add H1 to H12 and G1 to G7 without breaking the single-file format (tests first).
2. Orchestrator: check with `plan split --dry-run` and then run it. If H9 is not added, split by hand following the format in §5.2.
3. Verification:
   - `plan lint` passes.
   - The number of tasks, the number of decisions, Q, and R, and the body of each task match those before the split.
   - Each line of the original `PLAN.md` other than blank lines and separator lines exists in the new set of files (the same method as §4.4). List as exceptions only the headings and introductions of the sections that were replaced.
   - `make verify` passes.
4. Update the documents in §5.6, and combine them into one commit.

### 5.8 Options not adopted

- **Move only completed tasks to separate files**: the location of a task changes each time its state changes, and `plan set` would have to move tasks between files. With phase-based files, the location is determined by the ID.
- **A YAML or JSON task database**: easy for the harness to handle, but the diffs that people and agents read and write become harder to read. Keeping the current Markdown format and the rules of D-023 costs less to migrate.
- **One file per task**: the number of files would exceed 150, and the overall picture of the phases would be lost.

## 6. Future work

- Check, with the harness lint, the line limit of `CLAUDE.md` and that the references "CLAUDE.md §N" exist as headings (a candidate for a new task).
- When "CLAUDE.md §N" appears in the references of a brief (`brief`), add the destination from the table in §4.3 next to it (an extension of H10. Optional).

## 7. Proposed additions to the decision log

(The orchestrator copies these into PLAN.md. The numbers are set to the free slots at the time of copying.)

| Proposed ID | Decision | Rationale / notes |
|---|---|---|
| D-033 | Split `CLAUDE.md` with the stub method. Keep all numbered headings, and make each moved section its key points and a link to its destination. The destination also uses the original section number, and the body moves verbatim. The limit for `CLAUDE.md` is 300 lines | Lowers the cost of sub-agents reading the full text every time, while not breaking existing "CLAUDE.md §N" references. In PH-09, 1,018 lines became 296 lines. The absence of missing content was checked mechanically, line by line and block by block (this document §4.4). Closes Q-08 and addresses R-12 |
| D-034 | The entry point for documents is `docs/README.md`, and `@` imports are not used. The reading order is "CLAUDE.md (automatic) → references in the brief → `docs/README.md` §1 → the relevant section of the relevant file" | `@` loads the full text every time, so the split would lose its purpose. The table of must-read items for each type of work is kept only in `docs/README.md` §1, to prevent them from drifting apart |
| D-035 | The destinations are as follows. Full text of §1, §4, §6, §7 → `docs/design/architecture.md`; §5 → `docs/design/api.md` appendix A; §8 → `docs/design/graphql.md`; §9 → `docs/design/grpc.md`; the second half of §2 → `docs/README.md` §2; the opening summary of the structure, the second half of §11, and §15.2 to §15.4 → `docs/harness/orchestration.md`; §16 (except §16.6) → `docs/harness/design.md` | Split by reader and timing (design and implementation are under design/, the orchestrator and harness are under harness/). §16.6, §15.1, §3, §10, and §12 to §14 stay in `CLAUDE.md`, because everyone needs them every time. The plan in PH-09 of PLAN.md (§15 to §16 → `docs/harness/README.md`) was changed, to separate it from the operating guide (PH-12) |
| D-036 | Split PLAN.md into an index and `docs/plan/` (`tasks-<Phase>.md`, `decisions.md`, `risks.md`). The harness, hook, and scope requirements are as in §5 of this document. `docs/plan/**` is edited only by the orchestrator, as with `PLAN.md`, and is removed from the permissions of fa-docwriter. The decision log is append-only, and confirming or withdrawing a provisional decision is recorded with a new ID. The physical split is carried out after the harness supports it in PH-13 | Only the index and the tasks for the assigned work are needed in ordinary work, and a split by phase, where the ID determines the file, is the simplest. Dual support for the harness's single-file format lets the migration be done safely in one commit |
