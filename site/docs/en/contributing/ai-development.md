# AI-Assisted Development

Most of FastAPI Go is written with Claude Code subagents, and the maintainer supervises the work. This page explains how that works, which rules are enforced by tools, and what the project expects when you use an AI tool in your own contribution.

## How this project is developed { #how-this-project-is-developed }

The project is developed with [Claude Code](https://claude.com/claude-code). A main session reads the plan, splits the work, and starts subagents. Each subagent has one role:

| Role | What it does | Model tier |
|---|---|---|
| Design | Designs the API and the architecture, reads the reference implementations, and decides what to reproduce. | The largest model |
| Implementation | Writes the tests first, then the code, the godoc, and the code in `examples/`. | The middle model |
| Testing | Writes compatibility tests, golden files, benchmarks, and fuzz tests. | The middle model |
| Review | Reviews a change that someone else wrote. It cannot edit files. | The middle model |
| Documentation | Writes the guides, the compatibility notes, and the changelog. | The smallest model |

The main session does the rest: it picks the next task, checks the result, updates the plan, and commits in small steps. The maintainer reads the results and makes the decisions. The tiers are chosen by role. The current model for each role is listed in [section 15.1 of CLAUDE.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese), so this page does not repeat it.

Two habits shape the work:

- **Tests come first.** When a feature must match FastAPI, the expected values come from the reference implementation's source and tests, not from memory. The agent writes a failing test, and then writes the code.
- **A subagent stops when a design choice is needed.** If the specification is unclear, or a choice affects the public API or compatibility, the agent reports it instead of guessing. The maintainer decides, and records the decision.

## The files behind it { #the-files-behind-it }

The process lives in files in the repository. You can read all of them.

| File or directory | What it holds | Who edits it |
|---|---|---|
| [`CLAUDE.md`](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese) | The goals, design principles, compatibility policy, coding rules, and the way agents work. Claude Code reads it automatically. | The maintainer |
| [`PLAN.md`](https://github.com/shibuiwilliam/fastapi-go/blob/main/PLAN.md) (Japanese) and `docs/plan/` | The roadmap and the decision log. Read the decision log to see why a design choice was made. | The maintainer's main session only |
| `docs/design/` | Design documents for the API, the layout, and the architecture. | The maintainer, and design agents |
| `docs/harness/` | How the agents are organized and how the checks work. | The maintainer |
| `.claude/` | Agent definitions, slash-command skills, and `settings.json` with permissions and hooks. | The maintainer |
| `tools/harness` and `scripts/harness` | The command-line tool that the hooks call. It is Go code that uses only the standard library. | The maintainer |
| `.ref/` | The reference implementations. You create it with `make ref`. It is not committed, and it is read-only. | Nobody |
| `.harness/` | Local run records. It is not committed. | The tooling |

The internal documents are in Japanese. The pages in this chapter are English summaries of the rules that affect you.

## Guardrails { #guardrails }

The rules that must not be broken are enforced by hooks and permissions, not only by text. Completion is decided by tests and checks, not by what an agent says about its own work.

- **The plan is protected.** Subagents cannot edit `PLAN.md` or `docs/plan/`. The maintainer's main session records tasks and decisions.
- **The agent setup is protected.** Subagents cannot edit `.claude/settings.json`, the agent definitions, or the skills.
- **The reference implementations are read-only.** Nobody can edit `.ref/`.
- **Git history is protected.** A subagent cannot commit, push, reset, rebase, or clean the working tree. Pushing asks for permission.
- **Subagents cannot start other subagents.**
- **Each role has its own limits.** A reviewer cannot edit files and can run only read-only commands. A documentation agent can write only documentation files.
- **Models are pinned.** Each agent definition names its model in full. A request cannot override it with an alias that might resolve to a newer model.
- **Every run ends with a structured report.** The report lists the changed files, the commands that were run, and any open question. A hook rejects a missing or invalid report.
- **Work stays in scope.** When an implementation or test agent stops, a hook runs the fast verification on the changed packages, and checks that the changed files match the task.
- **Completion is checked by tools.** The full check is `make verify`. Compatibility is checked against golden files that were generated by real FastAPI. See [Testing](testing/index.md).

Review depends on the risk of the change. A change to security, to the foundations of concurrency, to the public API, or a new behavior that must match FastAPI gets an independent reviewer. The reviewer is a separate instance that sees the diff, the goal of the task, and the reference code, but not the author's conclusions. Only blocking and major findings send the work back. Smaller findings are collected and fixed in batches.

## What stays with people { #what-stays-with-people }

Some work is not delegated:

- **Releases and tags.** Only the maintainer tags a release. See [Releasing](release.md).
- **Pushing to the remote repository.**
- **Repository settings.**
- **Large decisions.** A new public API or a change to the compatibility policy needs the maintainer's confirmation. See [Recording Decisions](adding/decisions.md).

The maintainer supervises the work and decides. The agents do not.

## Using AI tools in your contribution { #using-ai-tools-in-your-contribution }

You can use any tool you like, including AI tools. The same rules apply to every pull request, whoever or whatever wrote it. These are the expectations.

1. **You are responsible for what you submit.** Understand every line, and be ready to explain it in review.
2. **Write the tests first, and check them against the reference.** Derive the expected values from the source and tests in `.ref/`. A model's memory often reflects an older version of FastAPI. See [Development Setup](setup.md) for `make ref`, and [Testing](testing/index.md).
3. **Run `make verify` before you open the pull request.** See [Development Workflow](workflow.md).
4. **Write issues, descriptions, and replies in your own words.** Do not paste generated text. Keep it short and factual.
5. **Do not send more than a reviewer can read.** A large number of pull requests or comments made with little effort costs the reviewers more than it costs you. Automated, unreviewed bulk pull requests may be closed.
6. **Do not bring in copied code.** Do not copy code from the reference implementations or from other projects. A model can reproduce code that it learned, so check the result. The project ports behavior, not code. See [Coding Style](coding-style.md).
7. **Do not let a tool edit the plan or the agent setup.** Leave `PLAN.md`, `docs/plan/`, and `.claude/` alone in your pull request. Describe design choices and compatibility differences in the pull request instead. See [Recording Decisions](adding/decisions.md).
8. **Answer the AI item in the [pull request template](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/PULL_REQUEST_TEMPLATE.md).** You confirm that you reviewed every change and can explain it. Telling the reviewers which tool you used is optional.

## Working on this repository with Claude Code { #working-on-this-repository-with-claude-code }

If you open this repository in Claude Code, these things happen:

- Claude Code reads `CLAUDE.md` automatically. It gives the agent the rules of the project.
- When you trust the workspace, the hooks in `.claude/settings.json` become active. They call `scripts/harness`, which builds `tools/harness` into `.harness/bin` and runs it. The hooks guard edits to protected files, format Go files after an edit, and check the plan files and the reports of subagents.
- Because the hooks run code from the repository on your machine, read `.claude/settings.json`, `scripts/harness`, and `tools/harness` before you trust the workspace.
- The agents need the reference implementations. Run `make ref` once. See [Development Setup](setup.md).
- The agent definitions, the skills, and the harness are the maintainer's own tooling. In a pull request, do not change `PLAN.md`, `docs/plan/`, or `.claude/`. To change the tooling, open an issue first.

To see the layout that the agents work in, read [Repository Layout](repository-layout.md).

## Learn more { #learn-more }

These documents are in Japanese:

- [Section 15 and section 16 of CLAUDE.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese): the team of agents, and the harness in brief.
- [How the agents work together](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/harness/orchestration.md) (Japanese): the steps of one task, the rules for starting subagents, and the levels of verification and review.
- [The design of the harness](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/harness/design.md) (Japanese): the agent definitions, the hooks, the permissions, and the command-line tool.
- [The decision log](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/plan/decisions.md) (Japanese) and [the plan](https://github.com/shibuiwilliam/fastapi-go/blob/main/PLAN.md) (Japanese).

For the rest of this chapter, start at [Contributing](index.md).
