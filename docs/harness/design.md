# Design of the development harness (originally CLAUDE.md §16)

This document moves, verbatim in PH-09 (2026-12-23), the parts of the original `CLAUDE.md` §16 (development harness) other than §16.6 (report contract). §16.6 is the contract that every sub-agent follows on every run, so it stays in `CLAUDE.md`.

- **Section numbers are the same as in the original `CLAUDE.md`.** A reference such as "CLAUDE.md §16.7" points to §16.7 of this document.
- **When to read**: when building or changing the harness (`tools/harness`, hooks, skills, `.claude/`) (PH tasks), and when checking the specification of the pipeline, the CLI, the hooks, or the permissions. Daily operating procedures are in [`orchestration.md`](orchestration.md). The usage guide is `README.md` (planned, to be written in PH-12).
- "§N" in the text refers to the section numbers of the original `CLAUDE.md`. §15 is in [`orchestration.md`](orchestration.md). §11 to §13 and §16.6 are in `CLAUDE.md`.
- Requirements for changes to the `plan` command, hooks, and scope that come with splitting PLAN.md (PH-13) are in [`../design/doc-structure.md`](../design/doc-structure.md) §5. In PH-13 (complete, 2026-12-23), §16.2, §16.3, §16.5, §16.7, and §16.9 of this document were updated to match the current structure.

---

## 16. Development harness

This is a mechanism for running sub-agent development so that it is reproducible, verifiable, and low-cost. Plans and tasks are managed in the PH phases of `PLAN.md`.

### 16.1 Principles
1. **Deterministic work is done by code, and judgment is left to the agents.**
   - The following work is done by `tools/harness` (Go).
     - Parsing and updating PLAN.md
     - Generating briefs
     - Validating reports
     - Scope checks on diffs
     - Quality gates
   - Agents handle only judgment and implementation.
2. **Rules that must not be broken are enforced mechanically by hooks and permissions.** The text in CLAUDE.md is only guidance. The following rules are enforced by hooks and permissions.
   - Protection of PLAN.md
   - Keeping `.ref/` read-only
   - Pinning models
   - Restrictions on git operations
3. **Completion is judged objectively.** It is judged by `make verify`, compatibility golden files, and structured reports, not by the sub-agent's self-report.
4. **State is managed in one place.** Plans and progress are in PLAN.md, and execution records are in `.harness/`. Only the orchestrator updates PLAN.md.
5. **Permissions are kept to the minimum.**
   - Reviewers cannot rewrite files.
   - The docs role can write only under docs.
   - Sub-agents cannot start sub-agents.
6. **Development does not stop when the harness breaks.** So that work does not stop because of a fault in the harness itself (such as a build failure), hooks fail open and only print a warning. The decision logic, however, is covered by tests.
7. **Keep cost in mind.**
   - Small tasks are done directly by the orchestrator.
   - Limit review round trips to 3 at most.
   - Make briefs sufficient but not excessive.

### 16.2 Structure

```
PLAN.md              index (operating essentials, owner roles, progress summary, current focus, milestones, phase list)
docs/plan/           tasks-<Phase>.md (tasks per phase), decisions.md (decision log; append only), risks.md (Open Questions / Risks)
.claude/
├── agents/          fa-designer / fa-implementer / fa-tester / fa-reviewer / fa-docwriter
├── skills/          task / next / batch / review-task / plan-status / handoff
├── workflows/       task-pipeline.js / batch.js (created after feasibility is verified in PH-08)
└── settings.json    permissions / hooks / worktree settings (shared. Personal settings go in settings.local.json)
tools/harness/       harness CLI (package main, standard library only)
                     plan / brief / report / scope / hook / metrics, templates/ (embedded)
scripts/harness      wrapper for the CLI (builds into .harness/bin and caches it. If the build fails, it warns and exits 0)
.harness/            gitignored. runs/<task>/ (logs of brief, report, review, scope, verify),
                     metrics.jsonl, handoff.md, bin/
Makefile             verify / verify-quick / harness
```

### 16.3 Sub-agent definitions (`.claude/agents/*.md`)

| name | model (pinned by full ID) | tools | Write restrictions (enforced by hooks) | Gate at exit (SubagentStop) |
|---|---|---|---|---|
| `fa-designer` | `claude-opus-5-5` | Read, Grep, Glob, Edit, Write, Bash, WebFetch | Common restrictions only | Report validation |
| `fa-implementer` | `claude-sonnet-5-5` | Read, Grep, Glob, Edit, Write, Bash | Common restrictions only | Report validation + verify-quick + scope check |
| `fa-tester` | `claude-sonnet-5-5` | Read, Grep, Glob, Edit, Write, Bash | Common restrictions only | Report validation + verify-quick + scope check |
| `fa-reviewer` | `claude-sonnet-5-5` | Read, Grep, Glob, Bash | File edits are prohibited. Bash is limited to an allowlist of read-only commands | Review report validation |
| `fa-docwriter` | `claude-haiku-5-5` | Read, Grep, Glob, Edit, Write | Only `docs/**` (except `docs/plan/**`), `README.md`, `CHANGELOG.md`, `NOTICE`, and `examples/**/README.md` | Report validation |

- **Common restrictions**
  - `PLAN.md` and `.ref/**` must not be edited.
  - Sub-agents cannot edit `docs/plan/**`, `.claude/settings.json`, `.claude/settings.local.json`, `.claude/agents/**`, `.claude/skills/**`, `.claude/workflows/**`, or `.git/**` (the orchestrator does this).
  - Git operations that change history or the working tree are prohibited (`commit`, `push`, `reset`, `rebase`, `checkout --`, `clean`, and so on).
  - `Agent` is removed through `disallowedTools`, which prohibits nesting sub-agents.
- **Model pinning**
  - Specify `model` by full ID.
  - Do not use aliases (`opus` / `sonnet`), because they may resolve to a newer version (such as the 5.6 series).
  - Do not pass the `model` parameter at call time, because it overrides the frontmatter (denied in §16.9).
  - Do not set the environment variables `CLAUDE_CODE_SUBAGENT_MODEL` / `CLAUDE_CODE_SUBAGENT_MODEL_FORCE`.
- **Body (system prompt)**
  - What to write: role, required reading, prohibitions, procedure (such as test first), report contract (§16.6).
  - CLAUDE.md is also loaded automatically by sub-agents, so the body does not repeat its contents. It is limited to role-specific content.
- **Tuning**: `maxTurns` and `effort` are adjusted based on the results of the pilot (PH-11).

### 16.4 Task pipeline (state transitions)

```
          plan set doing        brief generation + scope snapshot
 [ ] ready ────────────→ [~] ─────────────────────────────→ run the owner agent
                                                              │ SubagentStop: report validation / verify-quick / scope check
                                                              │   (if it fails, send back and make it continue the work)
                     ┌──────── status = blocked / needs_design ┤
                     ↓                                         │ status = done
     the orchestrator decides, or fa-designer examines it      ↓
     (major decisions are confirmed with the user) → decision log → resume   fa-reviewer (a separate instance)
                                                              │ request_changes (blocker / major) → fix → re-review
                                                              │   (at most 3 round trips. Escalate beyond that)
                                                              ↓ approve
                                    orchestrator runs make verify (make compat if needed)
                                                              ↓
                                    [docs] fa-docwriter → (if there are technical statements) fa-reviewer
                                                              ↓
                                    plan set done → decision log → commit → [x]
```

### 16.5 harness CLI (`./scripts/harness <command>`)

| Command | Purpose |
|---|---|
| `plan list [--phase P1] [--status todo\|doing\|done] [--agent impl]` | List of tasks |
| `plan show <ID>` | Shows in full, with file and line, the task (ID), decision (`D-xxx`), question (`Q-xx`), risk (`R-xx`), and milestone (`Mn`) |
| `plan next [--limit N]` | Tasks that can be started (not started, with deps complete), and combinations that can run in parallel |
| `plan set <ID> <todo\|doing\|done\|blocked\|dropped> [--note "..."]` | Updates the state. Fixes the state marker and the completion date in the file that holds the task, and the progress summary and last-updated line of `PLAN.md` |
| `plan lint` | Format checks: uniqueness of IDs, existence of deps, cycles, validity of `agent`, consistency with the progress summary. As a check that the decision log is append-only, it warns (warning only) when existing decisions have been deleted or a "decision" has been rewritten, compared with HEAD. Skipped in environments where git is not available |
| `plan summary [--json] [--write]` | Computes progress per phase from all tasks. `--write` recomputes and writes the progress summary table in `PLAN.md` |
| `plan split [--dry-run]` | Splits a single-file `PLAN.md` into an index and `docs/plan/` (`design/doc-structure.md` §5.2). `--dry-run` shows the output destinations without writing |
| `brief <ID> --role <design\|impl\|test\|review\|docs> [--scope <glob>...]` | Generates a brief (the template of §15.4). For review, the implementer's conclusion is not included |
| `scope snapshot <ID>` / `scope check <ID> [--allow <glob>...]` | Scope check of the diff |
| `report record\|show\|validate` | Records, shows, and validates structured reports |
| `hook <event>` | The body of the hooks (§16.7) |
| `metrics [--task <ID>]` | Totals of execution records |

`plan` reads across the index (`PLAN.md`) and the linked `docs/plan/`. It can also read a single-file `PLAN.md`.

### 16.6 Report contract

It is in `CLAUDE.md` §16.6 (not moved, because it is a contract that all sub-agents always follow).

### 16.7 Hooks

All of them are implemented in Go as `scripts/harness hook <event>` (no dependency on external commands such as jq).
Tool calls inside a sub-agent carry `agent_id` / `agent_type` in the hook input. This is used to determine the role.

| Event | matcher / condition | Action | On failure |
|---|---|---|---|
| SessionStart | — | Prints briefly, from `PLAN.md` and `docs/plan/`, the tasks in progress, the tasks that can be started, and `.harness/handoff.md` (enters the context) | Continue silently with no output |
| SubagentStart | `fa-.*` | Injects, as `additionalContext`, the absolute path of `.ref/` in the main working tree and role-specific notes (worktree countermeasure) | Continue |
| PreToolUse | `Edit\|Write\|Bash` | Guard. Checks the following and rejects violations with exit 2.<br>- Common restrictions<br>- Write prohibition and Bash allowlist for fa-reviewer<br>- Write scope of fa-docwriter (except `docs/plan/**`)<br>- Running `harness plan set` / `plan split` / `plan summary --write` by sub-agents | If the check itself fails, warn and let it through (fail-open) |
| PostToolUse | `Edit\|Write\|MultiEdit` (checked inside the hook) | For Go files, applies `gofmt -w`. After editing `PLAN.md` or `docs/plan/`, runs `plan lint` on the whole plan, and returns any problems to Claude | Warning only |
| SubagentStop | `fa-.*` | Does the following in order, and sends back on failure.<br>(1) Extract, validate, and record the `harness-report`<br>(2) For impl / test with Go changes, verify-quick<br>(3) Scope check (only the reported `files_changed` are checked. Decision D-038)<br>When `status` is blocked / needs_design, the gates are skipped | If the check itself fails, warn and let it through |

- **Send-back method**: uses the JSON form documented officially (`decision: "block"` + `reason`). When the limit of consecutive send-backs is reached, it stops and leaves the matter to the orchestrator.
- **Prerequisite**: hook settings do not run until the workspace is trusted.

### 16.8 Skills and workflows

| Skill | Invoked by | Content |
|---|---|---|
| `/task <ID> [rehearsal]` | User (`disable-model-invocation: true`) | Runs the pipeline of §16.4 (including the risk classes and T2 of `orchestration.md` §15.5) in the main session. At the end, updates PLAN.md and commits (does not push). `rehearsal` is for completed tasks, and runs the flow without changing state or commits |
| `/next` | User / model | Shows the tasks that can be started, their owner, risk class, edit scope, and the parallel combinations whose scopes do not overlap (read-only) |
| `/batch [--worktree] [--t3] <ID...>` | User (`disable-model-invocation: true`) | Runs independent tasks in parallel as one wave, and after T2 commits each task separately. By default, the edit scopes are split in the shared working tree (`--scope` in the brief is required). `--worktree` isolates each task in `isolation: "worktree"`, and the orchestrator imports the results. `--t3` also runs T3 (`fa-tester`, label `REG-<n>`). Replaces the `/batch` bundled with Claude Code (does not create PRs) |
| `/review-task <ID> [rev-range] [focus]` | User (`disable-model-invocation: true`) | With `context: fork` + `agent: fa-reviewer` + `background: false`, independently reviews the working tree diff (or a revision range). The reviewer reads the DoD with `plan show` (no `model` is written in the skill) |
| `/plan-status [ID]` | User / model | Progress summary, tasks in progress and blocked, the result of `plan lint`, recent execution records in `.harness` (read-only) |
| `/handoff [note]` | User (`disable-model-invocation: true`) | Writes the handoff for the next session to `.harness/handoff.md` (SessionStart shows the first 4,000 bytes, so keep it within 3,500 bytes) |

- When the user starts `/task`, it is treated as a request to run the whole pipeline for that task (up to the commit).
- `/task` and `/batch` permit `git add` and `git commit` with `allowed-tools`, and reject `git push`, staging everything, `--amend`, and `--no-verify` with `disallowed-tools` (only during the turn in which they are started). Read-only skills do not get `disallowed-tools`, because it would also reject later work in the same turn.
- If the YAML in the frontmatter cannot be parsed, the skill loads without its fields, and `disable-model-invocation` is silently lost. Quote an `argument-hint` that starts with `[` (D-116; placement steps and checks are in `docs/harness/skill-drafts/README.md`).
- Saved workflows (`.claude/workflows/*.js`, started with `/<name> [json]`) are adopted only after PH-08 confirms that `agent()` can use the fa-* agents with pinned models.

### 16.9 Permissions (`.claude/settings.json`)

- **allow**: `go`, `gofmt`, `make`, `golangci-lint`, `./scripts/harness`, and read-only git (status / diff / log / show).
- **ask**: `git push`.
- **deny**:
  - `Edit(/.ref/**)`: the reference implementations are read-only.
  - `Agent(model:opus)`, `Agent(model:sonnet)`, `Agent(model:haiku)`, `Agent(model:fable)`: prohibits specifying a model at call time, so that the pinning in the definitions is kept.
- **Protected targets (PLAN.md, `docs/plan/**`, `.claude/`, `.git/`)**: only the orchestrator edits them. They are not in `permissions.deny` (as in the current `.claude/settings.json`), and sub-agent edits are rejected by the PreToolUse guard. They are also rejected by the scope check at the SubagentStop gate (decision D-039). The targets are `docs/plan/**`, `.claude/settings.json`, `.claude/settings.local.json`, `.claude/agents/**`, `.claude/skills/**`, `.claude/workflows/**`, and `.git/**`. `.claude/worktrees/**` is not a target.
- **worktree**: `worktree.baseRef: "head"`.

### 16.10 Records and handoff

| Location | Content |
|---|---|
| `.harness/runs/<ID>/` | `NNN-<role>-brief.md`, `NNN-<role>-report.json`, `scope-*.json`, `verify-*.log` |
| `.harness/metrics.jsonl` | One run per line (task, role, status / verdict, number of findings by severity, number of send-backs by gates, date and time) |
| `.harness/handoff.md` | Written by `/handoff`, shown by SessionStart of the next session |

`.harness/` is local only and is not committed. Decisions that should be kept permanently are written in the decision log in PLAN.md.

### 16.11 Quality of the harness itself
- `tools/harness` has unit tests (golden tests of the PLAN.md parser, table tests of the hooks), run in CI.
- Harness changes are handled, like ordinary tasks, as PH tasks in PLAN.md.
- Improvements are based on the measurements of the pilot (PH-11).
