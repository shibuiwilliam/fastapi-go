---
name: task
description: Runs one task in PLAN.md through the standard pipeline to the end (start, brief, owner sub-agent, independent review for R2 only, T2 verification, record, done, commit). Does not push. Use only when the user explicitly starts it with /task.
argument-hint: "<task-id> [rehearsal]"
disable-model-invocation: true
allowed-tools:
  - Bash(git add *)
  - Bash(git commit *)
disallowed-tools:
  - Bash(git push *)
  - Bash(git add -A*)
  - Bash(git add --all*)
  - Bash(git add -u*)
  - Bash(git add -f*)
  - Bash(git add --force*)
  - Bash(git add .)
  - Bash(git commit -a*)
  - Bash(git commit --all*)
  - Bash(git commit --amend*)
  - Bash(git commit --no-verify*)
---

# /task: Pipeline for one task

- Task ID: `$0` (whole argument: `$ARGUMENTS`). If the argument contains `rehearsal`, run in rehearsal mode (see the rehearsal section at the end).
- If the task ID is not in the form `P1-03` or `PH-07` (for example, no argument is given), do nothing except point to `/next` and stop.
- As the orchestrator (main session), you carry this task through to the end, following CLAUDE.md §11, `docs/harness/orchestration.md` §11, §15.3, and §15.5, and `docs/harness/design.md` §16.4.
- When the user starts `/task`, treat it as a request for the whole pipeline of this task, up to the commit (design.md §16.8). It is not a request to push.

## Always follow these (keep following them even if the context is condensed partway through)

1. **Do not push.** Even when the user wants a push, do it separately outside this skill, after T3 (batch regression).
2. **Only the orchestrator edits the plan.** Change the state with `./scripts/harness plan set`, and do not rewrite markers by hand. `docs/plan/decisions.md` is append-only (do not rewrite existing rows).
3. **Start sub-agents with `subagent_type` set to `fa-*` in the Agent tool, and do not pass the `model` parameter** (this keeps the model pinned in the frontmatter; permissions also reject it). If `fa-*` is not found (`Agent type not found`), stop without substituting a general-purpose agent, and ask the user to reload with `/agents` or restart.
4. **Commit only this task's files.** Stage them explicitly with `git add -- <path>...`. Do not use `-A`, `.`, `-u`, or `-f`. Never stage the user's personal files (`.vscode/`, `IDEATION.md`), `.harness/`, `.claude/settings.local.json`, or secrets. Do not include other changes that were already there before the start.
5. **Do not rewrite history.** Do not use `--amend`, rebase, or reset. Do not skip hooks (do not use `--no-verify`).
6. **Do not pass the author's conclusions to the reviewer.** Pass only the review brief (how to get the diff, DoD, reference points) and the focus points. Do not pass the report's summary, intent, or self-assessment.
7. **Check large decisions with the user.** Do not decide on your own anything that concerns the public API and the compatibility policy. While waiting for confirmation, keep the task as `[~]`.
8. **Do not take reports at face value.** Judge completion by the result of running T2 yourself.
9. **Do small work yourself.** Do not start a sub-agent for a fix or check that takes only a few tool calls.

## 0. Pre-checks

1. Check the state, agent, deps, and files with `./scripts/harness plan show $0`.

   | State | Action |
   |---|---|
   | todo | If all deps are done, continue. If any dep is not done, stop and report it (do not use `--force` unless the user explicitly asks) |
   | doing | Resume. Work out how far it got from `./scripts/harness report show $0 --all`, the brief and reports in `.harness/runs/$0/`, and `git status`, then continue from there. If another session may be running it, check with the user |
   | done / dropped | Stop and report the state. If `rehearsal` is given, proceed in rehearsal mode |
   | blocked | Give the reason and ask the user how to proceed |

2. Record the result of `git status --porcelain` as the "pre-start state". Files listed there are not included in this task's commit. There are two exceptions. Plan files (`PLAN.md`, `docs/plan/`) are the orchestrator's records, so include them in step 8. When resuming (doing), treat the files in `files_changed` of this task's earlier reports as belonging to this task.
3. Choose the owner.

   | `agent:` of the task | `subagent_type` to start | `brief --role` |
   |---|---|---|
   | `design` | `fa-designer` | `design` |
   | `impl` | `fa-implementer` | `impl` |
   | `test` | `fa-tester` | `test` |
   | `docs` (`docs/**`, README, CHANGELOG, NOTICE, `examples/**/README.md`) | `fa-docwriter` | `docs` |
   | `docs` (body text of `site/docs/**`. D-088) | `fa-implementer` | `impl` (in the supplement, write the source of the facts and the note "Writing documentation. The test-first instruction does not apply.") |
   | `main` | Do not start a sub-agent. The orchestrator does the work itself (skip steps 2 to 4), and when it is done, continue from step 5. Check first anything that needs the user's action or approval (publishing, releases, permission changes) | — |

4. Decide the risk class (orchestration.md §15.5).

   | Class | Scope | Review |
   |---|---|---|
   | R0 | test tasks (those compared with golden output from the real FastAPI), porting of examples, docs, updates to the plan and design docs, cleanup of minor/nit items, mechanical refactors | None |
   | R1 | Ordinary impl that follows the existing design (feature additions, bug fixes) | The orchestrator checks the diff and the report |
   | R2 | Security (authentication, authorization, signing, cryptography, parsers for untrusted input, injection), concurrency foundations (goroutines, locks, caches, lifecycle), additions or changes to the public API, new implementation of behavior that matters for compatibility, tests that include harness changes | One independent `fa-reviewer` |

## 1. Start

`./scripts/harness plan set $0 doing` (skip if already doing).

## 2. Scope and brief

1. From the task content, decide the range you may edit as globs (relative to the repository; `dir/` means everything under it). Include tests and `testdata/`. For a task that changes the public API, include, in addition to the relevant packages under `core/...`, `tools/facadegen/api.txt`, `tools/facadegen/surface.txt`, the generated root files (`app.go`, `di.go`, `requests.go`, `responses.go`), `examples/`, `docs/design/api.md`, and `site/docs/en/reference/` (CLAUDE.md §14, D-114).
2. `./scripts/harness scope snapshot $0`
3. `./scripts/harness brief $0 --role <role> --scope <glob> [--scope <glob>...]`
4. Read the output brief. If facts are missing, add them at the end as `## Notes from the orchestrator` (do not rewrite the body of the brief).
   - Always give the docs owner the facts such as API signatures, default values, and behavior (fa-docwriter has no Bash and must not write guesses).
   - If you know the location of the reference implementation or the related `D-xxx` in the decision log, write them.

## 3. Ask the owner

1. Start with the Agent tool. Set `subagent_type` as in the table in step 0, `description` to `$0 <role>`, and `prompt` to the brief and supplement. Do not pass `model`. Since this is a single task, do not add `isolation` either.
2. Wait for completion. If it runs in the background, wait for the completion notice, and do not get ahead to later steps in the meantime.
3. The SubagentStop gate verifies the report and, for impl and test, runs verify-quick and the scope check. It records passing reports in `.harness/runs/$0/` and `.harness/metrics.jsonl`. If the gate let the report through at the retry limit (`let through with unresolved problems`), check the remaining problems yourself.
4. Check with `./scripts/harness report show $0 --role <role>` whether this report was recorded (check the time). Only when there is no record, save the full text of the final report to a file in the scratchpad and record it with `./scripts/harness report record --file <that file> --task $0` (do not record it twice).
5. Branch on the report's `status`.

   | status | Action |
   |---|---|
   | done | Go to step 4 |
   | needs_design / blocked | Decide small matters yourself. For anything you cannot decide, add the open points to `./scripts/harness brief $0 --role design` and have `fa-designer` study them. Check the public API and compatibility policy with the user. Once decided, add it to the decision log and have the same owner continue via SendMessage (or pass the brief and the decision to a new owner) |
   | failed | Find the cause, change the owner once, and retry. If it still fails, report to the user and stop |

## 4. Review (by class)

- **R0**: No review.
- **R1**: Read `git diff -- <files_changed>` and the new files yourself, and check that they meet the DoD and that there are no out-of-scope changes or obvious errors. Send the points to fix back to the owner via SendMessage, or fix them yourself if they are small.
- **R2**:
  1. Add focus points (2 to 4 items; do not make the reviewer cover every item) as `## Focus points` to the output of `./scripts/harness brief $0 --role review`. If the working tree also has changes from other tasks, list the paths in `files_changed` and state that "the diff for this task is limited to the following files".
  2. Start it with `subagent_type: "fa-reviewer"` (do not pass `model`).
  3. When `verdict` is `request_changes`, send back **only blocker and major findings** (via SendMessage to the original owner, or pass the brief and findings to a new owner). Add minor and nit findings to `docs/plan/backlog.md`. However, have security-related minor findings fixed immediately.
  4. Ask for re-review only when a major finding was fixed, and have the same reviewer check only the fixed places via SendMessage. At most 3 round trips. If it goes beyond that, ask the user to decide.

## 5. T2 verification (the orchestrator runs it itself)

```sh
go build ./...
go vet ./...
make facade-check                       # go run ./tools/facadegen -check
./scripts/harness plan lint
./scripts/verify-quick <Go files changed by this task...>   # gofmt, vet, build, and test -race for the changed packages
```

- Pass only `.go` files, files under `testdata/`, `go.mod` and `go.sum`, and `tools/facadegen/api.txt` and `surface.txt` to `scripts/verify-quick`. Skip it if there are no Go changes.
- When you change `site/`, or change the public API or doc comments, also run `make docs-check` (it fails if the docsref index is stale. Regenerate with `make docs-ref`).
- Because this task was run on its own, check with `./scripts/harness scope check $0 --role <role>` that there are no unreported changes or out-of-scope files since the snapshot (read past the files that were in the pre-start state). The SubagentStop gate looks only at the reported `files_changed` (D-038), so this whole-tree check covers the gap.
- Do not run the full test suite, whole-tree lint, fuzz, repeated runs, or benchmarks here (they are run in T3).
- If it fails, send causes within scope back to the owner via SendMessage, fix small ones yourself, and then rerun T2.

## 6. Record

- `compat_notes` go to `docs/compat.md`. Write them yourself if they are short. If they are long, pass the facts to `fa-docwriter` and have it write them.
- Decisions made go to `docs/plan/decisions.md` as a new `D-xxx` entry (the number follows the last ID).
- `followups` → add them as new tasks at the end of the relevant phase (continue the sequence numbers and add `agent:`). Minor and nit review findings → `docs/plan/backlog.md`.
- If the public API changed, check that `docs/design/api.md` and `examples/` were updated (CLAUDE.md §14).

## 7. Done

After `./scripts/harness plan set $0 done` (add `--note "..."` to add a note), run `./scripts/harness plan lint`.

## 8. Commit

1. Compare `git status --porcelain` with the pre-start state, and select only the changes this task added. The targets are the owner's `files_changed`, files changed in fixes, plan files (changed items in `PLAN.md` and `docs/plan/`), and documents you updated yourself.
2. Stage with `git add -- <path>...`, and check with `git diff --cached --stat` that no unintended files (personal files, `.harness/`, changes from other tasks) are included.
3. Commit with an English Conventional Commits message. The subject is `<type>(<scope>): <summary> (<ID>)`. The type is `feat`, `fix`, `refactor`, or `perf` for impl; `test` for test; `docs` for docs and design; and `feat(harness)` for the harness, and so on. In the body, write the key points and the related `D-xxx`. For trailing attribution (such as Co-Authored-By), follow the session's system instructions. Pass a multi-line message with `git commit -F - <<'EOF'`.
4. Check with `git status --short` that only pre-start files remain.

## 9. Report to the user

Report the following briefly.

- The result (commit hash and subject) and the result of each T2 command
- What was recorded (`D-xxx`, added tasks, backlog, `docs/compat.md`)
- Open points, and points that need the user's decision
- That nothing was pushed. If the time for T3 has come (every 2 to 3 waves, at phase boundaries, before a push), recommend `/batch --t3`
- Pilot measurements (PH-11): number of review round trips, number of findings by severity, number of gate send-backs (`./scripts/harness metrics --task $0`), T2 failures, and places where the orchestrator corrected things by hand

## Rehearsal (`rehearsal`)

A mode for checking that the pipeline works on a completed task. It does not change the state or commits.

- Only done tasks are targets. For any other state, stop and point to the normal `/task $0`.
- Steps 1 and 7 use `./scripts/harness plan set $0 doing --dry-run` and `./scripts/harness plan set $0 done --dry-run`, and only show the lines that would change (no writes).
- Generate and save the step 2 brief as usual (`.harness/` is the local record). In the supplement, write: "Rehearsal (re-verification). Confirm that the DoD is met by the current code. Do not change files. If you find something to fix, do not change it; write it in `followups`."
- Do step 4 according to the class. If there is no diff, the R1 check ends with "no diff".
- Run step 5 as usual.
- For step 6, if there are findings to record, check with the user before recording them.
- Do not commit in step 8. Only show the subject of the commit that would have been made and the list of files that would have been staged. If repository files have changed, check with the user how to handle them.
- The report includes the result of each step (pass / skipped / fail) and the step 9 measurements.
