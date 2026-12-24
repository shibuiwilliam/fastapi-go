# Release Notes

This page lists what changed in each version of FastAPI Go. It is the changelog of the repository, so a change that a user can see is recorded here when it is made. Read the entry of a version before you update to it, in particular when you move to a new minor version.

## What a version number promises { #versioning }

FastAPI Go follows [Semantic Versioning](https://semver.org/), with the rules of the 0.x versions:

- **A minor version can break the API.** Moving from 0.1 to 0.2 can need changes in your code. The release notes list them under "Breaking changes", with the old code and the new code.
- **A patch version does not break the API.** Moving from 0.1.0 to 0.1.1 is safe. A security fix can go into a patch version.
- **A change that makes the behavior closer to FastAPI goes into a minor version.** It changes what a client observes: a status, a body, a header, or the OpenAPI document. The notes list it under "Behavior changes".
- **New features do not break anything.** A new option, function, or field can appear in any version.
- **Following a newer FastAPI, Starlette, uvicorn, or Pydantic is a minor change.** So is a newer minimum Go version.

There are two tracks, and they have different promises:

- The **stable track** is the root package `fastapi`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, the stable part of `schema`, the struct tags, and the `fastapi-go` command. When a name of this track is renamed or removed, the old name stays for one minor version with a `Deprecated:` comment.
- The **experimental track** is `graphql`, `grpcx`, `telemetry`, and the names of `schema` that say `Unstable:` in their documentation. It can change in any minor version without a warning period. The release notes still list the change.

The packages under `core/` and `internal/` have no promise. Use the root package `fastapi`, which re-exports what you need. The text of an error message is not a promise either, except for the messages that copy FastAPI, Pydantic, and uvicorn. Those follow the version that FastAPI Go follows, and they can change when it moves to a newer version.

This promise is about the Go API, the tags, and the command line. How closely the behavior matches FastAPI is a separate subject. It is described in [Compatibility](compatibility/index.md) and in the list of [intentional differences](compatibility/differences.md).

## Releases { #releases }

{* CHANGELOG.md region[releases] *}
