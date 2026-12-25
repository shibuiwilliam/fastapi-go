## Task
T3 batch regression <REG-ID> (snapshot of commit <COMMIT>). This corresponds to T3 in §15.5 of `docs/harness/orchestration.md`.

Owner: `fa-tester` (test). The purpose is to **detect regressions**, not to verify new features. Do not fix the code or tests in the main body. Report the reproduction steps and candidate causes.

## Steps
1. Export the snapshot. Do not verify in the main working tree (<MAIN>), so that it is not affected by changes of the next wave (the guard rejects `git worktree`).
   ```sh
   mkdir -p <SCRATCH>/reg-<REG-ID>
   git -C <MAIN> archive <COMMIT> | tar -x -C <SCRATCH>/reg-<REG-ID>
   ```
   Run all following commands in `<SCRATCH>/reg-<REG-ID>`. For commands that need the reference implementation, add `FASTAPI_REF=<MAIN>/.ref/fastapi`.
2. Verify. So that one failure does not stop the rest, run the following individually rather than `make verify`, and write the result of each command in `tests`. The snapshot is not a git repository, so `make fmt-check` and `scripts/verify-quick` cannot be used (fmt-check gets an empty `git ls-files` and passes without checking anything).
   - `gofmt -l .` (the output must be empty)
   - `go build ./... && go vet ./... && go run ./tools/facadegen -check && make docs-check && ./scripts/harness plan lint`
   - `go test -race -count=1 -timeout 25m ./...`
   - `golangci-lint run ./...`
   - `make vet-module` and `make examples-modules`
   - `FASTAPI_REF=<MAIN>/.ref/fastapi make compat` and `FASTAPI_REF=<MAIN>/.ref/fastapi make compat-ref` (if uv is not installed, omit them and say so)
   - `make fuzz-short FUZZTIME=20s`
   - Repetitions of concurrent tests: `go test -race -count=20 ./core/... ./middleware/... ./internal/...`, and `go test -race -count=8 -cpu 1,2,4,8 -run '<pattern>' ./core/` limited to the concurrent tests
   - Compare the result of `make bench-median` with the baseline (§4) in `docs/benchmarks.md`. List those whose allocs/op increased, and those that exceeded the threshold
   - For each failed test, repeat it alone up to `-count=20`, and separate those that always fail from those that are flaky
3. Clean up: `rm -rf <SCRATCH>/reg-<REG-ID>`

## Scope
- You may write only inside `<SCRATCH>/reg-<REG-ID>`. Do not edit files in the main working tree (<MAIN>).
- Do not touch: PLAN.md and `docs/plan/`, `.ref/`, and git history operations such as commits.

## Constraints
- Do not change expected values to make tests pass. Report failures as they are.
- Do not run long jobs (such as `make bench-compare`).

## What to report
- A list of failures: test name, reproduction command, frequency (always / flaky), candidate causes, and suspicious commits (investigate with `git -C <MAIN> log` and `git -C <MAIN> blame`)
- Benchmark differences (only those that deviated from the baseline)
- Finally, the `harness-report` block (CLAUDE.md §16.6). `task` is `"<REG-ID>"`, `role` is `"test"`, and `files_changed` is an empty array. Even if there are failures, if you finished the steps, set `status` to `done`, and write the failures in `tests` and `followups`
