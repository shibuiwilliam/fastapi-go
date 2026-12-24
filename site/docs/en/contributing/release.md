# Releasing

This page describes how FastAPI Go is versioned and released. It is for contributors who want to know what a release promises and what a change must include so that a release can be made. **Only the maintainers create tags and push them.** If you are not a maintainer, you do not need the steps under [Tagging](#tagging); read the rest to know how your change reaches a release.

## Versioning { #versioning }

FastAPI Go follows [Semantic Versioning](https://semver.org/), with the rules of the 0.x versions:

- A minor version (0.2.0) can break the API. A patch version (0.1.1) does not.
- A new feature, such as a new option, a function, or a field, does not break anything, so it can go into any version.
- A change that makes FastAPI Go match FastAPI more closely changes what a client observes (a status, a body, a header, or OpenAPI). It goes into a minor version, and the changelog lists it as a behavior change. A security fix can go into a patch version.
- Moving to a newer version of FastAPI, Starlette, uvicorn, or Pydantic, or to a newer minimum Go version, is a minor change.

There are two tracks. The stable track is the root package, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, the stable part of `schema`, the struct tags, and the command line interface. The experimental track is `graphql`, `grpcx`, `telemetry`, and the identifiers of `schema` that say `Unstable:`. It can change in any minor version, and the changelog says so.

To rename or remove a name of the stable track, keep the old name for one minor version and mark it in its doc comment with a paragraph that starts with `Deprecated:`, which tools such as staticcheck and gopls show. Do not use `Deprecated:` on the experimental track. The packages `core/...` and `internal/...` and the names marked as internal have no promise.

## Modules and tags { #modules-and-tags }

There are two modules to release.

| Module | Tag | Notes |
|---|---|---|
| The root module, `github.com/shibuiwilliam/fastapi-go` | `vX.Y.Z` | Includes the command line interface, `graphql`, `grpcx`, and `telemetry`. |
| The vet tool, `github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet` | `cmd/fastapi-go-vet/vX.Y.Z` | A separate module, because it needs `golang.org/x/tools`. |

The two modules move to the same version. The modules in `examples/` are for development and are not tagged.

During development the vet module has a `replace` line that points to the root module in the same checkout. `go install` rejects a module with a `replace` line, so a tagged version must not have it. This is why the order of tags matters; see [Tagging](#tagging).

## Changelog { #changelog }

`CHANGELOG.md` follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). You write the entry for your change in the pull request, under the heading "Unreleased", when a user can see the change.

- Put a breaking change under "Breaking changes", with the old code and the new code, so that a user can migrate.
- Put a change of what a client observes under "Behavior differences" or "Behavior changes".
- A fix goes under "Fixed", and a feature under "Added".

At a release, the maintainer renames "Unreleased" to `X.Y.Z - YYYY-MM-DD`. The page [Release Notes](../release-notes.md) of this site includes the released part of the file, so the changelog is the only place that you write.

## Before a release { #before-a-release }

The maintainer checks these before the first tag:

1. The work planned for the release is done, or it is postponed with a reason.
2. No question about the public API is still open. If one is, the maintainer asks the project owner before the provisional wording of the compatibility policy is removed.
3. `make verify` passes. It runs formatting, vet, the build, the tests with the race detector, the linter, the checks of the vet module and of the examples that have their own module, and the documentation checks. `make fuzz-short` passes too.
4. The CI workflow is green on the latest commit of `main`.
5. `CHANGELOG.md` has the version and the date, and its list of breaking changes is right. It does not contradict the [compatibility record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese).
6. The benchmark numbers in the documentation still have the machine and the date that they were measured on. The README and the site do not state a speed-up ratio. A ratio is claimed only after a new measurement on a quiet Linux machine.
7. `NOTICE` and `LICENSE` are current, including the source of every asset that was ported.

## Tagging { #tagging }

Maintainers only. Tag the root module first and the vet module second.

1. Tag the root module and push the tag:

    ```sh
    git tag -a vX.Y.Z -m "vX.Y.Z"
    git push origin vX.Y.Z
    ```

2. Wait until the Go module proxy serves the new version. When you ask the origin directly with `GOPROXY=direct` you do not need to wait.
3. In a separate commit, point the vet module at the tagged root module and remove the `replace` line:

    ```sh
    cd cmd/fastapi-go-vet
    GOFLAGS=-mod=mod GOPROXY=direct go get github.com/shibuiwilliam/fastapi-go@vX.Y.Z
    go mod edit -dropreplace github.com/shibuiwilliam/fastapi-go
    GOPROXY=direct go mod tidy
    go build ./... && go vet ./... && go test ./...
    ```

4. Tag that commit and push it with the branch:

    ```sh
    git tag -a cmd/fastapi-go-vet/vX.Y.Z -m "fastapi-go-vet vX.Y.Z"
    git push origin main cmd/fastapi-go-vet/vX.Y.Z
    ```

5. Go back to development. Use a Go workspace next to the root module (`go work init . ./cmd/fastapi-go-vet`; the `go.work` file is ignored by git), or add the `replace` line again in a separate commit. The maintainers choose for each release; the default is the workspace.

## After a release { #after-a-release }

1. Install both commands from the new tags and run them:

    ```sh
    d=$(mktemp -d)
    GOBIN=$d GOPROXY=direct go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go@vX.Y.Z
    GOBIN=$d GOPROXY=direct go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z
    $d/fastapi-go --help && $d/fastapi-go-vet -h
    ```

2. In a new empty module, run `go get github.com/shibuiwilliam/fastapi-go@vX.Y.Z` and check that the code of the [quick start](../quickstart.md) runs as written.
3. Check that pkg.go.dev shows the version. It can take a few minutes.

## Mistakes { #mistakes }

A tag cannot be taken back. The module proxy caches it, so a version that was published once keeps its contents, and you must not create the same version again. Fix a mistake in the next patch version.

If the check of `go install` fails before the vet tag is created, do not create the tag. Fix `go.mod` in a new commit and try again.

## Who releases { #who-releases }

The maintainers create tags and push them. A pull request never creates a tag. When your change is ready for a release, make sure that it has a changelog entry, the documentation, and the tests, and a maintainer takes it from there.

## Where the rules live { #where-the-rules-live }

- [Release procedure](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/release.md) (Japanese)
- [API design: the compatibility policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Changelog](https://github.com/shibuiwilliam/fastapi-go/blob/main/CHANGELOG.md)
