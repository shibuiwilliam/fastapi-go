## タスク
T3 バッチ回帰 <REG-ID>（コミット <COMMIT> のスナップショット）。`docs/harness/orchestration.md` §15.5 の T3 にあたる。

担当: `fa-tester`（test）。目的は**回帰の検出**で、新しい機能の検証ではない。本体のコードやテストは直さず、再現の手順と原因の候補を報告する。

## 手順
1. スナップショットを書き出す。メインの作業ツリー（<MAIN>）では検証しない（次のウェーブの変更に影響されないようにするため。ガードは `git worktree` を拒否する）。
   ```sh
   mkdir -p <SCRATCH>/reg-<REG-ID>
   git -C <MAIN> archive <COMMIT> | tar -x -C <SCRATCH>/reg-<REG-ID>
   ```
   以後のコマンドは `<SCRATCH>/reg-<REG-ID>` で実行する。参照実装が要るコマンドには `FASTAPI_REF=<MAIN>/.ref/fastapi` を付ける。
2. 検証する。1 つの失敗で残りが止まらないよう、`make verify` ではなく次を個別に実行し、各コマンドの結果を `tests` に書く。スナップショットは git リポジトリではないので、`make fmt-check` と `scripts/verify-quick` は使えない（fmt-check は `git ls-files` が空になり、何も検査せずに通ってしまう）。
   - `gofmt -l .`（出力が空であること）
   - `go build ./... && go vet ./... && go run ./tools/facadegen -check && make docs-check && ./scripts/harness plan lint`
   - `go test -race -count=1 -timeout 25m ./...`
   - `golangci-lint run ./...`
   - `make vet-module` と `make examples-modules`
   - `FASTAPI_REF=<MAIN>/.ref/fastapi make compat` と `FASTAPI_REF=<MAIN>/.ref/fastapi make compat-ref`（uv が無ければ省き、その旨を書く）
   - `make fuzz-short FUZZTIME=20s`
   - 並行系の反復: `go test -race -count=20 ./core/... ./middleware/... ./internal/...` と、並行系のテストに絞った `go test -race -count=8 -cpu 1,2,4,8 -run '<パターン>' ./core/`
   - `make bench-median` の結果を `docs/benchmarks.md` のベースライン（§4）と比べる。allocs/op が増えたものと、しきい値を超えたものを挙げる
   - 失敗したテストは単独で `-count=20` まで繰り返し、常に失敗するものと flaky なものを分ける
3. 後片付け: `rm -rf <SCRATCH>/reg-<REG-ID>`

## 範囲
- 書き込んでよいのは `<SCRATCH>/reg-<REG-ID>` の中だけ。メイン作業ツリー（<MAIN>）のファイルは編集しない。
- 触らないもの: PLAN.md と `docs/plan/`、`.ref/`、コミットなどの git 履歴操作

## 制約
- 期待値を変えてテストを通さない。失敗はそのまま報告する。
- 長時間かかるもの（`make bench-compare` など）は行わない。

## 報告してほしいこと
- 失敗の一覧: テスト名、再現コマンド、頻度（常に / flaky）、原因の候補と疑わしいコミット（`git -C <MAIN> log`・`git -C <MAIN> blame` で調べる）
- ベンチマークの差分（ベースラインから外れたものだけ）
- 最後に `harness-report` ブロック（CLAUDE.md §16.6）。`task` は `"<REG-ID>"`、`role` は `"test"`、`files_changed` は空の配列。失敗があっても手順を終えたなら `status` は `done` にし、失敗は `tests` と `followups` に書く
