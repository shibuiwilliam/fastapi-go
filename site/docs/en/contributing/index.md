# Contributing

This chapter explains how to work on FastAPI Go: how to set up the repository, how a change goes from an idea to a merged pull request, and where the rules are. Start here to find the page you need.

## Ways to contribute { #ways-to-contribute }

All of these help the project. Each one starts in a different place.

- **Report a bug.** Use the bug report form on the [issue chooser](https://github.com/shibuiwilliam/fastapi-go/issues/new/choose). Give the versions, a minimal program that shows the problem, the request, and the expected and the actual result.
- **Report a difference from FastAPI.** This is the most valuable report. FastAPI Go aims to return the same status, JSON body, and main headers as FastAPI for the same request. Use the "Difference from FastAPI" form. It asks for the FastAPI app, the FastAPI Go app, the request, and the two responses. Some differences are on purpose, and the [compatibility pages](../compatibility/index.md) list them.
- **Fix the documentation.** Use the documentation form for a mistake or a gap, or send a pull request. [Writing Documentation](writing-docs.md) explains the style and the checks.
- **Write code.** [Development Setup](setup.md) gets you to a passing build, and [Development Workflow](workflow.md) explains the rest. For a new feature or a new public API, read [Adding Features](adding/index.md).
- **Translate.** Japanese pages are added after the English pages. See [Translations](translations.md).

## Before you open a pull request { #before-you-open-a-pull-request }

A change that the maintainer cannot accept costs you time, so agree on the direction first.

Open an issue and wait for a reply before you start on:

- a new feature,
- a new public name, or a change to an existing one,
- a new dependency,
- a change that makes FastAPI Go behave differently from FastAPI.

You can open a pull request directly for:

- a fix for a clear bug,
- a typo or a small fix in the documentation,
- a test for behavior that is not tested yet.

## Where to ask { #where-to-ask }

Use an issue only for a bug, a difference from FastAPI, a documentation problem, or a proposal. For a question about how to use FastAPI Go, see [Help FastAPI Go](../about/help.md), which lists where to ask.

## Security issues { #security-issues }

Do not report a security problem in a public issue or pull request. Follow the [security policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/SECURITY.md), which uses GitHub's private vulnerability reporting.

## Code of conduct { #code-of-conduct }

Everyone who takes part in the project follows the [code of conduct](https://github.com/shibuiwilliam/fastapi-go/blob/main/CODE_OF_CONDUCT.md). In short, be kind and honest, and accept feedback on your work gracefully. The file also explains how to report a problem.

## How the project is run { #how-the-project-is-run }

The project is maintained by [shibuiwilliam](https://github.com/shibuiwilliam). The maintainer decides what goes into the project, reviews pull requests, and records design decisions in a decision log. The roadmap is in `PLAN.md`. Both are written in Japanese:

- [The decision log](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/plan/decisions.md) (Japanese)
- [The roadmap](https://github.com/shibuiwilliam/fastapi-go/blob/main/PLAN.md) (Japanese)

You do not edit these two files. If your change involves a design choice, describe it in your pull request, and the maintainer records it.

The internal documents of the project are in Japanese. The pages of this site are English summaries of them, and each page links to the original. A large part of the development is done by AI sub-agents that work under the maintainer's direction. The maintainer reviews and decides. [AI-Assisted Development](ai-development.md) explains how this works and what it means for your pull request.

## License of contributions { #license-of-contributions }

FastAPI Go is licensed under the Apache License 2.0. When you submit a contribution, Section 5 of the license applies: it is provided under the same terms, with no additional terms. The project does not ask for a contributor license agreement or a sign-off.

Do not copy code from FastAPI, Starlette, uvicorn, Pydantic, or any other project. Port the behavior, and write the code yourself. [Coding Style](coding-style.md) explains the rule.

## Guide map { #guide-map }

| Page | Read it when |
|---|---|
| [Development Setup](setup.md) | You are setting up your machine for the first time. |
| [Repository Layout](repository-layout.md) | You need to know where something is, or where new code goes. |
| [Development Workflow](workflow.md) | You are about to start a change, or to open a pull request. |
| [Dependency Policy](dependency-policy.md) | You want to use a package that is not in the standard library. |
| [Coding Style](coding-style.md) | You are writing or reviewing Go code. |
| [Architecture](architecture/index.md) | You want to understand how a request is handled, or how the app is built. |
| [Testing](testing/index.md) | You are writing tests, or you found a difference from FastAPI. |
| [Adding Features](adding/index.md) | You are adding a public name, a middleware, a security scheme, a type, or a struct tag. |
| [Writing Documentation](writing-docs.md) | You are writing or checking a page of this site. |
| [Releasing](release.md) | You want to know how a release is made. |
| [AI-Assisted Development](ai-development.md) | You use an AI tool, or you want to know how the project uses one. |
| [Translations](translations.md) | You want to translate the documentation. |
