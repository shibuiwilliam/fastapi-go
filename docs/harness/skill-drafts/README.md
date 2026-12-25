# Skill drafts (PH-07)

Sub-agents cannot edit `.claude/skills/**` (CLAUDE.md §16, D-039). So the design owner writes drafts in this directory, and the orchestrator places them in `.claude/skills/`. Each draft is complete, so copying it as is gives a valid skill (matched to the skill specification of Claude Code 2.1.332).

- Design sources: `docs/harness/design.md` §16.4, §16.8, and §16.10, and `docs/harness/orchestration.md` §11 and §15.2 to §15.5
- The body is written in English, like `.claude/agents/*.md`.

## 1. List and side effects

| Skill | File | Invoked by | `disable-model-invocation` | Side effects |
|---|---|---|---|---|
| `/task <ID> [rehearsal]` | `task/SKILL.md` | User only | `true` | `plan set` (`PLAN.md`, `docs/plan/`), appends to the decision log, backlog, and compat, starting sub-agents (cost), records in `.harness/`, `git add`, `git commit` |
| `/batch [--worktree] [--t3] <ID...>` | `batch/SKILL.md`, `batch/t3-brief.md` | User only | `true` | The same as `/task`, plus starting work in parallel, creating, importing, and deleting worktrees, and starting T3 (`fa-tester`) |
| `/review-task <ID> [rev-range] [focus]` | `review-task/SKILL.md` | User only | `true` | Starting `fa-reviewer` (cost), and recording in `.harness/` by SubagentStop. Does not change the repository |
| `/handoff [note]` | `handoff/SKILL.md` | User only | `true` | Overwrites `.harness/handoff.md` (local only) |
| `/next` | `next/SKILL.md` | User / model | `false` | None (read-only) |
| `/plan-status [ID]` | `plan-status/SKILL.md` | User / model | `false` | None (read-only) |

**Reasons for `disable-model-invocation: true`**

- `/task` and `/batch`: change the plan and commits, and start costly sub-agents. design.md §16.8 defines that "when the user starts it, a request to commit is treated as given", so the model is not allowed to start them on its own judgment.
- `/review-task`: does not change the repository, but starts a Sonnet sub-agent and leaves a record. The invoker in §16.8 is "user".
- `/handoff`: overwrites the previous handoff. The user decides where sessions end.
- `/next` and `/plan-status` are read-only, and the model may start them to get context ("user / model" in §16.8).

Skills with `disable-model-invocation: true` do not put their description into the model's context (so they do not use up the character count of the skill list). They cannot be started by the Skill tool either, so `/task` does not call `/review-task`. It starts the reviewer directly with the Agent tool.

**Permission settings**

- `/task` and `/batch` allow `git add` and `git commit` with `allowed-tools` (effective only in the turn that started the skill; it is cancelled when the user next speaks). Likewise, `disallowed-tools` rejects `git push`, staging everything (`-A`, `--all`, `-u`, `-f`, `.`), and `commit -a`, `--amend`, and `--no-verify`. This only mechanically backs the rules in the body (do not push, do not stage personal files) during that turn. It is not exhaustive (for example, `git -C <dir> add -A` gets through).
- Read-only `/next` and `/plan-status` do not get `disallowed-tools`. If they did, then when the model starts these in the middle of `/task`, `plan set` and similar would be rejected for the rest of the same turn. Their read-only nature is stated in the body.
- No skill writes `model` (§16.8. The model of `/review-task` is decided by the pinning in the definition of `fa-reviewer`).

**Injecting dynamic context (`!` + backticks)**

- `/next`, `/plan-status`, and `/handoff` embed the output of `./scripts/harness plan ...`, `git log`, and `git status` into the body when started. All of these are in the allow list of `.claude/settings.json`, and only commands that exit with code 0 are used (if one fails, starting the skill itself stops. `plan lint` and `report show` can fail, so they are run within the steps).
- The injected commands do not use `$ARGUMENTS` (the order of argument expansion and injection is not written officially).
- Injection runs in the session's working directory. It assumes Claude Code is started at the root of the repository.

**Name collisions**

- Claude Code bundles a `/batch` that creates PRs. A project skill takes precedence over a bundled skill with the same name, so once placed, `/batch` is replaced by this project's version (it does not create PRs and does not push). This is intended.
- The built-in `/tasks` (a list of background work) has a different name from `/task`, so there is no collision.

## 2. Placement steps (orchestrator)

```sh
mkdir -p .claude/skills
for s in task next batch review-task plan-status handoff; do
  rm -rf ".claude/skills/$s"
  cp -R "docs/harness/skill-drafts/$s" ".claude/skills/$s"
done
```

1. Copy as in the steps above (`batch/t3-brief.md` is copied along with them. This README is not copied).
2. After `/reload-skills` (or restarting Claude Code), confirm that six skills appear in `/skills`.
3. Run the checks in section 3.
4. Make `.claude/skills/`, the update to design.md §16.8 (section 5), and the decision log one commit.
5. To avoid maintaining two copies, it is recommended to delete the drafts (this directory) after placing them. When a skill is fixed later, the design owner writes a draft here again, and the orchestrator places it.

## 3. Checks (to confirm before `/task P0-03`)

1. **The frontmatter must parse strictly.** If the YAML in the frontmatter cannot be parsed, the skill is loaded **with no fields**, and `disable-model-invocation` is silently lost. `claude plugin validate` may not detect this (the mistake of not quoting a value that starts with `[`, such as `argument-hint: [--worktree] ...`, failed with PyYAML while this draft was being written, but passed `claude plugin validate`). In an environment with PyYAML, check with the following.

   ```sh
   python3 -I -c 'import sys,yaml
   for p in sys.argv[1:]:
       fm=open(p).read().split("---\n",2)[1]; d=yaml.safe_load(fm)
       assert all(isinstance(d[k],str) for k in ("name","description","argument-hint")), p
       assert isinstance(d["disable-model-invocation"],bool), p
       print("ok", p, d["disable-model-invocation"])' .claude/skills/*/SKILL.md
   ```

2. **Invocation class.** Ask "which skills can I use?" and confirm that `/next` and `/plan-status` are listed with descriptions, and that `/task`, `/batch`, `/review-task`, and `/handoff` are not listed (user only). Also check that the description of `/batch` includes "REG-n" and "does not create PRs" (it is not the bundled `/batch`).
3. **Injection.** `/plan-status` and `/next` run without `Shell command failed`.
4. **Prerequisites.** Five `fa-*` agents are in `/agents`. At session start, `[harness] plan status` is shown (the workspace is trusted and the hooks are running).
5. **Fork of `/review-task`.** Try `/review-task P0-03 HEAD~1..HEAD` on a committed range, and confirm the following.
   - The result comes back in the same turn (`background: false`).
   - `./scripts/harness report show P0-03 --role review` has a new record. This shows that the SubagentStart / SubagentStop hooks ran as `fa-reviewer` even in the forked skill.
   - If there is no record, either the hooks do not run in a fork, or `agent_type` differs. Switch to the fallback in section 6.
6. **Working tree.** In `git status`, the only untracked files are `.vscode/` and `IDEATION.md` (commit the placement first).
7. **`/task P0-03 rehearsal`.** P0-03 is already complete (2026-12-23), so `/task P0-03` alone stops and reports that it is complete. In the rehearsal, confirm the following.
   - The diff of `plan set ... --dry-run` is shown, and the plan files do not change.
   - New `NNN-impl-brief.md`, `.json`, and `NNN-impl-report.json` files are created in `.harness/runs/P0-03/` (recorded by the gate).
   - `fa-implementer` is started without `model`.
   - T2 runs and nothing is committed. Finally, the PH-11 measurement items are reported.
8. **Pilot on a real task.** After the rehearsal, run `/task <ID>` on a task that has not started (all three PH-11 cases are already complete, so they must be replaced with not-started impl, docs, or design tasks. See the "unresolved points" in the report).

## 4. Design decisions and alternatives

| Issue | Option adopted | Alternatives, and why they were not adopted |
|---|---|---|
| Parallel method of `/batch` | By default, **split the edit scopes in the shared working tree** (`--scope` in the brief is required, and the gate checks `files_changed`). Isolation in a worktree with `--worktree` is opt-in | Make `isolation: "worktree"` the default (the current text of §16.8). Sub-agents cannot commit, so for each worktree the orchestrator would have to commit and cherry-pick, which adds steps and permission checks. A worktree has neither `.ref/` nor uncommitted changes. In actual operation, work runs in the shared tree, and D-038 and R-14 assume that. Use a worktree only for groups whose scopes cannot be split or whose import direction is involved |
| Execution form of `/review-task` | `context: fork` + `agent: fa-reviewer` + `background: false` (as in §16.8). The reviewer itself reads the DoD with `./scripts/harness plan show` | Form in which the main session makes `brief --role review` and starts `fa-reviewer` with the Agent tool. The hook behavior is reliable, but it passes through the orchestrator's conversation, so the author's conclusions may mix in. A fork has no conversation history, so it is more independent. `harness brief` is outside the reviewer's allowlist, and the order of argument expansion in injection is unconfirmed, so the DoD is read via `plan show`. If the hooks do not run, switch to this alternative (section 6) |
| `allowed-tools` of `/task` and `/batch` | Allow `git add` and `git commit` | Not allowing them (a confirmation would appear every time). §16.8 defines that starting `/task` is a request to commit, so they are allowed. This is a permission matter: if they are not needed, deleting the two lines changes nothing except that confirmations appear |
| Checking operation on a completed task | `rehearsal` (`plan set --dry-run`, no commit) | Setting a completed task back to `todo` and running it again. Not adopted, because it pollutes the plan's history |
| Label for T3 | `REG-<number>` (matches the existing `.harness/runs/REG-1` and `REG-2`. It also passes the format check of the report's `task`) | Using the ID of the last task. Not adopted, because T3 records would mix into the task's records |
| Brief for T3 | Fill in `batch/t3-brief.md` (a supporting file of the skill) and pass it on | Adding a T3 role to `harness brief` (requires a CLI change. A candidate for improvement after PH-10) |

## 5. Proposed update to §16.8 of `docs/harness/design.md`

```diff
 | Skill | Invoked by | Content |
 |---|---|---|
-| `/task <ID>` | User (`disable-model-invocation: true`) | Runs the pipeline of §16.4 in the main session. Updates PLAN.md at the end and commits (does not push) |
-| `/next` | User / model | Shows the tasks that can be started, owner, and parallel candidates |
-| `/batch <ID...>` | User | Runs independent tasks in parallel with `isolation: "worktree"`, and the orchestrator merges them |
-| `/review-task <ID>` | User | With `context: fork` + `agent: fa-reviewer`, independently reviews the current diff (no `model` in the skill) |
-| `/plan-status` | User / model | Progress summary and the result of `plan lint` |
-| `/handoff` | User | Writes the handoff for the next session to `.harness/handoff.md` (shown by SessionStart) |
+| `/task <ID> [rehearsal]` | User (`disable-model-invocation: true`) | Runs the pipeline of §16.4 (including the risk classes and T2 of `orchestration.md` §15.5) in the main session. At the end, updates PLAN.md and commits (does not push). `rehearsal` is for completed tasks, and runs the flow without changing state or commits |
+| `/next` | User / model | Shows the tasks that can be started, owner, risk class, edit scope, and the parallel combinations whose scopes do not overlap (read-only) |
+| `/batch [--worktree] [--t3] <ID...>` | User (`disable-model-invocation: true`) | Runs independent tasks in parallel as one wave; after T2, commits each task. By default, edit scopes are split in the shared working tree (`--scope` in the brief is required). `--worktree` isolates them with `isolation: "worktree"`, and the orchestrator imports them. `--t3` also runs T3 (`fa-tester`, label `REG-<n>`). Replaces the bundled `/batch` of Claude Code (does not create PRs) |
+| `/review-task <ID> [rev-range] [focus]` | User (`disable-model-invocation: true`) | With `context: fork` + `agent: fa-reviewer` + `background: false`, independently reviews the working tree diff (or a revision range). The reviewer reads the DoD with `plan show` (no `model` in the skill) |
+| `/plan-status [ID]` | User / model | Progress summary, tasks in progress and blocked, the result of `plan lint`, recent execution records in `.harness` (read-only) |
+| `/handoff [note]` | User (`disable-model-invocation: true`) | Writes the handoff for the next session to `.harness/handoff.md` (SessionStart shows the first 4,000 bytes, so keep it within 3,500 bytes) |
 
  - When the user starts `/task`, it is treated as a request to run the whole pipeline (up to the commit) for that task.
+- `/task` and `/batch` allow `git add` and `git commit` with `allowed-tools`, and reject `git push`, staging everything, `--amend`, and `--no-verify` with `disallowed-tools` (only during the turn in which they are started). Read-only skills do not get `disallowed-tools`, because it would also reject later work in the same turn.
+- If the YAML in the frontmatter cannot be parsed, the skill loads without its fields, and `disable-model-invocation` is silently lost. Quote an `argument-hint` that starts with `[`.
  - Saved workflows (`.claude/workflows/*.js`, started with `/<name> [json]`) are adopted only after PH-08 confirms that `agent()` can use the fa-* agents with pinned models.
```

The `skills/` line in the structure diagram of §16.2 is to read `task / next / batch (t3-brief.md) / review-task / plan-status / handoff`.

## 6. Fallbacks

- **If hooks do not run in a fork (`/review-task`)**: remove `context`, `agent`, and `background` from the frontmatter, and replace the body with: "Run `./scripts/harness brief <ID> --role review`, add the focus points (and the revision range) to the output, and start it with the Agent tool as `subagent_type: "fa-reviewer"` (without `model`). After it finishes, check the record with `./scripts/harness report show <ID> --role review`, and show the findings by severity. Do not pass the author's conclusions."
- **If the pre-approval of `git add` and `git commit` is not needed**: delete the two lines of `allowed-tools` in `/task` and `/batch` (confirmations will simply appear).
- **If injection fails** (for example, it was started outside the root of the repository): restart Claude Code from the root of the repository.
