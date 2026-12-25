# Release procedure

The procedure for the first tag (v0.1.0, P13-08) and later releases. For the compatibility promise, see [`design/api.md`](design/api.md) §14 and §15. For decisions, see D-092, D-093, and D-109(f). **Tagging and pushing are done only when the user explicitly asks** (the orchestrator does not tag on its own).

## 1. Module layout and tags

| Module | Path | Tag | Notes |
|---|---|---|---|
| Root | `github.com/shibuiwilliam/fastapi-go` | `vX.Y.Z` | A single module that includes `cmd/fastapi-go` (CLI), `graphql`, `grpcx`, and `telemetry` (D-092) |
| vet | `github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet` | `cmd/fastapi-go-vet/vX.Y.Z` | A separate module (D-093. Requires `golang.org/x/tools`) |
| Example (sqlite) | `examples/sql-databases-sqlite` | No tag is created | For development. Keeps `replace` |

`cmd/fastapi-go-vet/go.mod` has `replace github.com/shibuiwilliam/fastapi-go => ../..` only during development. `go install …/cmd/fastapi-go-vet@vX.Y.Z` rejects a module that has `replace`, so **remove it in the version that gets a tag**.

## 2. Checks before release (before the root tag)

1. The P13 tasks in `docs/plan/` are `[x]`, or are deferred with a reason (`./scripts/harness plan next`).
2. The Open Questions in `docs/plan/risks.md` that affect the public API have answers from the user. Q-15 to Q-18 were confirmed on 2026-12-25 (D-127). If a later question about the public API is open, ask the user before changing the compatibility policy in `api.md` §15.
3. `make verify` passes (gofmt, vet, build, `go test -race`, lint, `make vet-module`, `make examples-modules`, docs-check, plan lint). `make fuzz-short` also passes.
4. `make verify` and `make fuzz-short` pass locally on the latest commit of `main`. The CI workflows run on push and pull request again (D-127); check that `ci.yml` is green on the commit to be tagged, and fix or explain a red job before tagging.
5. Change `Unreleased` in `CHANGELOG.md` to `X.Y.Z - YYYY-MM-DD`, and check the Breaking changes (in v0.x, a minor version may break compatibility). Confirm that they do not contradict the records in `docs/compat.md`.
6. The numbers in `docs/benchmarks.md` stay with the environment and date they were measured in. **Do not write multipliers such as 10x in the README or the site** (D-110, until re-measurement on a quiet Linux machine is complete).
7. `NOTICE` and `LICENSE` are up to date (sources of ported assets).

## 3. Tagging order

1. Tag the root: `git tag -a vX.Y.Z -m "vX.Y.Z"`, then `git push origin vX.Y.Z`.
2. Wait until the proxy has the module (you do not need to wait if `GOPROXY=direct`).
3. Update `cmd/fastapi-go-vet` (in a separate commit):
   ```sh
   cd cmd/fastapi-go-vet
   GOFLAGS=-mod=mod GOPROXY=direct go get github.com/shibuiwilliam/fastapi-go@vX.Y.Z
   go mod edit -dropreplace github.com/shibuiwilliam/fastapi-go
   GOPROXY=direct go mod tidy
   go build ./... && go vet ./... && go test ./...
   ```
4. Tag that commit with `git tag -a cmd/fastapi-go-vet/vX.Y.Z -m "fastapi-go-vet vX.Y.Z"`, then run `git push origin main cmd/fastapi-go-vet/vX.Y.Z`.
5. Return to development: to develop next to the root, use `go work init . ./cmd/fastapi-go-vet` (`go.work` is in .gitignore). Without `go.work`, `make vet-module` cannot get the latest root with a `go.mod` that has `replace` removed. **Decide with the user for each release whether to make a separate commit that restores `replace`, or to develop with `go.work`** (the default is `go.work`).

## 4. Checks after publishing

```sh
d=$(mktemp -d)
GOBIN=$d GOPROXY=direct go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go@vX.Y.Z
GOBIN=$d GOPROXY=direct go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z
$d/fastapi-go --help && $d/fastapi-go-vet -h
```

In a new empty module, also confirm that `go get github.com/shibuiwilliam/fastapi-go@vX.Y.Z` works, and that the code in the "Getting started" page of `docs/` runs as it is. It takes a few minutes to appear on pkg.go.dev.

## 5. Patch and minor versions

- patch: only fixes that do not break compatibility. Add to Fixed in `CHANGELOG.md`.
- minor (v0.x): renaming or removing public APIs is possible. Keep a rename on the stable track for one minor release, with a `Deprecated:` note (`api.md` §15.3). Write the migration steps in Breaking changes in `CHANGELOG.md`.
- In every version, tag the root first, then vet.

## 6. When something fails

- After a tag is pushed, it cannot be undone, because the proxy caches it. **Do not recreate the same version.** Fix mistakes in the next patch version.
- If the `go install` check fails before the vet tag is created, do not create the tag. Fix `go.mod` in a separate commit.
