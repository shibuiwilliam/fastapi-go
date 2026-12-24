# Recording Decisions

This page explains how the project records design decisions, when a change needs one, and how to propose one in a pull request. A decision that is written down can be found, questioned, and replaced. One that is not written down gets made again, in a different way.

## The decision log { #the-decision-log }

The maintainers keep the [decision log](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/plan/decisions.md) (Japanese). It is a file that only grows. Each line is one decision: its number, the date, what was decided, and why. A provisional decision is confirmed or withdrawn by a new line, not by editing the old one.

The log is internal and written in Japanese. You do not need to read it to contribute, and you do not write in it. The public pages summarize the decisions that matter to you. Maintainers record the decisions and update the design documents; you describe the decision in your issue or pull request, in English.

## When a decision is needed { #when-a-decision-is-needed }

Ask for a decision, in an issue before you write the code, when a change does any of these:

- It adds or changes a public API, including a name, a signature, an option, or a struct tag.
- It changes a compatibility choice: whether FastAPI Go reproduces a FastAPI behavior or differs from it on purpose.
- It adds a dependency, or changes the version of one.
- It sets a default or a limit, or changes one.
- It makes an exception to a design principle, such as the rule that the core packages use only the standard library.

A bug fix that restores documented behavior, a test, and a documentation fix do not need a decision.

## Proposing a decision { #proposing-a-decision }

Write the proposal in an issue, or under "Decisions" in the pull request. Include:

- **The question.** What has to be decided, in one or two sentences.
- **The options.** Two or three, including the one that does nothing.
- **Your recommendation,** and the reason for it.
- **The impact.** Who is affected, which behavior changes, and what a user has to do to migrate.

Do not edit `PLAN.md` or the decision log yourself. A maintainer makes the decision, records it, and updates the design documents. For a large decision, such as a public API or a compatibility policy, the maintainer decides and may ask you to change the proposal first.

If your change differs from FastAPI, also fill in "Compatibility notes" in the pull request. A maintainer writes it into the [compatibility record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese). If you can write Japanese, you are welcome to edit it yourself, but you do not have to.

## Reproduce or diverge { #reproduce-or-diverge }

The default is to reproduce what FastAPI actually does. The behavior of the reference implementation, shown by its source and its tests, is the authority. The documentation of FastAPI is not.

A difference is justified in three cases:

- **A Go constraint.** For example, `int` has 64 bits, and Python integers have no limit.
- **Security.** For example, the server sets `ReadHeaderTimeout` by default, to protect against slow-header attacks.
- **A defect in FastAPI.** For example, FastAPI runs the startup handlers of a child router twice, and FastAPI Go does not.

In every case, look at the tests of the reference implementation first. A behavior that looks strange often has a reason, and the tests show it. Decide after you know what the intent is. Then record the difference with its reason. For the exact items that must always match, read [Compatibility Tests](../testing/compat.md).

## Design documents { #design-documents }

The design documents are in `docs/design/`. They are written in Japanese and describe the API, the architecture, the layout of the code, and the design of each extension. Read them when you need the reasoning behind the code. The [index of the design documents](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/README.md) (Japanese) lists them.

You do not edit them in a pull request. To propose a change of design, write the proposal in English in an issue. When the maintainers adopt it, they update the documents.

## Where the rules live { #where-the-rules-live }

- [Index of the design documents](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/README.md) (Japanese)
- [Project guide: compatibility policy, workflow, and notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese)
- [Decision log](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/plan/decisions.md) (Japanese)
- [Compatibility record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese)
