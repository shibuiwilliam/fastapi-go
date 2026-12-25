# PH development harness (M0)

The index is [`PLAN.md`](../../PLAN.md). The format and operating rules are in `CLAUDE.md` §13. Only the orchestrator edits this file.

Build the harness for developing with sub-agents. The design is in CLAUDE.md §16.
PH-01 and PH-02 are done before the harness exists, so the orchestrator (the main session, Opus 5.5) does them directly.
From PH-03 on, use the agents made in PH-01 and follow the steps in CLAUDE.md §15. Until the skills exist, start the agents by hand.

- [x] **PH-01** Five sub-agent definitions — deps: none — agent: `main` (2026-12-23 done. The smoke tests of all 5 agents confirmed that the model ID in each system prompt matches its pin, and that each agent returns a valid `harness-report`. The pins are designer=`claude-opus-5-5`, implementer / tester / reviewer=`claude-sonnet-5-5`, docwriter=`claude-haiku-5-5`.)
  - Content:
    - Create fa-designer / fa-implementer / fa-tester / fa-reviewer / fa-docwriter in `.claude/agents/` (follow the table in CLAUDE.md §16.3).
    - frontmatter:
      - `name`
      - `description` (write it so that the orchestrator can choose the agent easily)
      - `model` (pinned with the full ID)
      - `tools`
      - `disallowedTools: Agent` (no nesting)
    - Body:
      - Role and required reading (the relevant CLAUDE.md sections and the research notes)
      - Prohibited actions
      - Procedure: impl / test write tests first. review uses the review points (correctness, compatibility, concurrency safety, conventions, DoD).
      - Report contract (the `harness-report` block in §16.6)
  - DoD:
    - In the smoke test of each agent, check the following two points.
      1. The agent runs on the specified model (have it report the model name in its system prompt).
      2. It returns a valid `harness-report`.
    - If a model ID is invalid, switch to an alternative pinning method and record it in the decision log.
- [x] **PH-02** Project settings (settings.json and gitignore) — deps: PH-01 — agent: `main` (2026-12-23 done. Confirmed that the call `Agent(model:haiku)` and writes to `.ref/` are denied.)
  - Content:
    - Write permissions (CLAUDE.md §16.9) and `worktree.baseRef: "head"` in `.claude/settings.json`. Hook wiring is added in PH-05.
    - Add `.harness/`, `.claude/worktrees/`, and `.claude/settings.local.json` to `.gitignore`.
  - DoD: Confirm that the deny for `Agent(model:…)` works and that edits to `.ref/` are denied.
- [x] **PH-03** Harness CLI foundation and the `plan` subcommand — deps: P0-01 — agent: `impl` (2026-12-23 done)
  - Content:
    - Create `tools/harness` (package main, standard library only) and `scripts/harness` (a wrapper that caches the build).
    - PLAN.md parser: reads task lines (ID, state, deps, agent), content and DoD, the decision log, and the progress summary table.
    - Subcommands `plan list / show / next / set / lint / summary` (§16.5).
      - `set` updates the state marker, the done date, the progress summary and the last-updated line together.
      - `next` resolves deps and shows the candidates that can run in parallel.
  - DoD: `plan lint` passes on the current PLAN.md. There are golden tests for the parser and for `set`.
- [x] **PH-04** `brief`, `report`, `scope`, and `metrics` subcommands — deps: PH-03 — agent: `impl` (2026-12-23 done)
  - Content:
    - `brief`: inserts the following information into the per-role templates (`tools/harness/templates/*.md`, embedded). The generated brief is saved to `.harness/runs/<ID>/`.
      - Task content and DoD
      - References
      - Scope
      - Absolute path of the main working tree
    - `report`: extracts the `harness-report` block from the agent's output, validates it against the schema, and records it.
    - `scope`: takes a snapshot and checks the diff. Detects changes outside the allowed globs and changes to PLAN.md and `.ref/`.
    - `metrics`: aggregates `.harness/metrics.jsonl`.
  - DoD: The tests for each subcommand pass. A test confirms that the brief for review does not include the implementer's conclusion.
- [x] **PH-05** Hooks — deps: PH-02, PH-04 — agent: `impl` (2026-12-23 done. Confirmed in a live session: rejection of edits to PLAN.md, git commit, and edits to .claude/settings.json; sending back when the report is missing; automatic gofmt. Sending back when verify-quick fails is confirmed by tests. D-038/D-039)
  - Content:
    - Implement as `harness hook <event>` in Go (§16.7). The target events are:
      - session-start
      - subagent-start
      - pre-tool (guard)
      - post-edit (gofmt / plan lint)
      - subagent-stop (report validation, quality gate, scope check)
    - Wire it up in `.claude/settings.json`.
    - Do not stop work even if the harness itself is broken (fail-open). However, the guard's decision logic is guaranteed by tests.
  - DoD:
    - Table tests with sample JSON input pass.
    - Confirm the following three points in a real session.
      1. Edits to PLAN.md and `git commit` by a sub-agent are rejected.
      2. If the report is missing or broken, or verify-quick fails, SubagentStop sends the agent back.
      3. gofmt is applied automatically.
- [x] **PH-06** Verification targets in the Makefile — deps: P0-02, PH-03 — agent: `impl` (2026-12-23 done)
  - Content:
    - `verify`: gofmt check, vet, build, `test -race`, lint, `plan lint`.
    - `verify-quick`: runs gofmt / vet / build / test only for the packages that changed.
    - `harness`: builds the CLI.
  - DoD: Each target works. For a small change, `verify-quick` finishes in a few seconds.
- [x] **PH-07** Skills — deps: PH-05, PH-06 — agent: `design` (2026-12-25 done. Six skills placed in `.claude/skills/`. D-116. Because `/task P0-03` is already done, the DoD is met by `rehearsal`. Whether hooks run in a forked skill is checked by the first run of `/review-task`.) (2026-12-25 done)
  - Content:
    - Create `/task`, `/next`, `/batch`, `/review-task`, `/plan-status`, and `/handoff` in `.claude/skills/` (§16.8).
    - Set `disable-model-invocation: true` on skills that have side effects.
  - DoD: The pipeline runs end to end with `/task P0-03` (the first case of PH-11).
- [-] **PH-08** Verify and create saved workflows — deps: PH-07 — agent: `design` (dropped: the Workflow tool cannot be called without an explicit request from the user, so it cannot be verified. The /task and /batch skills replace it, see D-122.)
  - Content:
    - Verify whether the Workflow `agent()` can use the custom sub-agents (fa-*) and the pinned models.
    - If it works: create `.claude/workflows/task-pipeline.js` (a loop of impl → review → fix, with a schema) and `batch.js` (parallel execution of independent tasks).
    - If it does not work: mark this task `[-]` and record in the decision log why the /task and /batch skills replace it.
  - DoD: The decision is recorded. If the workflows are created, one task has been run through them in a pilot.
- [x] **PH-09** Split CLAUDE.md (slim it down) — deps: P0-05 — agent: `design` (2026-12-23 done. Approved by the user's instruction of 2026-12-23. Split CLAUDE.md and PLAN.md. CLAUDE.md went from 1,018 lines to 296. The PLAN.md split is PH-13.)
  - Content:
    - A sub-agent reads all of CLAUDE.md each time it starts (the official guidance recommends about 200 lines). So keep CLAUDE.md to the purpose, principles, conventions, and key operating points (guideline: within 250 lines), and move the details to other files.
    - Proposed destinations:
      - §5 → `docs/design/api.md`
      - §6 to §9 → `docs/design/architecture.md`, `graphql.md`, `grpc.md`
      - Details of §15 to §16 → `docs/harness/orchestration.md`, `docs/harness/design.md` (D-035. The operations guide `README.md` is PH-12)
    - The approval before the work (Q-08) was obtained from the user's instruction on 2026-12-23.
  - DoD: The split is done after approval. There are no broken links.
- [x] **PH-10** Harness self-tests and CI — deps: PH-05, P0-04 — agent: `test` (2026-12-25 done. The harness job of ci.yml runs go test of tools/harness and plan lint (it passed on Go 1.25 runs); make verify runs the same locally. Per D-124 CI is manual-only.)
  - Content: Add `go test ./tools/harness/...`, `plan lint`, and the hook table tests to CI.
  - DoD: CI is green.
- [ ] **PH-11** Pilot operation and improvement — deps: PH-07 — agent: `main`
  - Content:
    - Run three tasks of different kinds through `/task`: P0-03 (impl), P0-07 (docs), and P0-08 (design).
    - Measure the following items.
      - Number of review round trips
      - Number of findings by severity
      - Number of sent-back cases caused by the gates
      - verify failures
      - Places where the orchestrator corrected the work by hand
    - Based on the results, adjust the templates, agent definitions, hooks, `maxTurns` / `effort`.
  - DoD: The measurement results and the improvements are recorded in the decision log.
- [ ] **PH-12** Harness operations guide — deps: PH-11 — agent: `docs`
  - Content: Write `docs/harness/README.md` with usage, a description of each skill, and troubleshooting (disabling hooks, checking fail-open cases, how to handle worktrees).
  - DoD: A new session can run the pipeline by reading only the guide.

- [x] **PH-13** Harness support for the split PLAN (multi-file) — deps: PH-05, PH-09 — agent: `impl` (2026-12-23 done. PLAN.md was split into an index and docs/plan/. The counts of 152 tasks, 42 decisions, 10 questions, and 12 risks match. The docs updates (CLAUDE.md §13, docs/harness/*) belong to the docs owner.)
  - Content:
    - Make the harness CLI support the design that splits PLAN.md into an index ("progress summary, current focus, milestones, phase list") and files under `docs/plan/` (`docs/design/doc-structure.md`, created in PH-09).
    - The `plan` subcommands read across PLAN.md and `docs/plan/*.md` (tasks by phase, the decision log, and risks). `set` updates the file that holds the task. The progress summary and the last-updated line are updated in PLAN.md.
    - Add `docs/plan/**` to the sub-agent protection of the hooks (PH-05) and to the scope check. Remove `docs/plan/**` from fa-docwriter's write permissions.
    - The orchestrator performs the split of PLAN.md (the physical split) with a script after this support is in place. Confirm that nothing is missing by running `plan lint` and matching all task IDs.
  - DoD: `plan lint` passes on the PLAN.md files after the split. The numbers of tasks, decision log entries, and risks match the numbers before the split. `make verify` passes.
