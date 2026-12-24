# リリース手順

最初のタグ（v0.1.0。P13-08）とそれ以降のリリースの手順。互換性の約束は [`design/api.md`](design/api.md) §14・§15、決定は D-092・D-093・D-109(f)。**タグを打つ・push するのは、ユーザーが明示した場合だけ**（オーケストレータは自分では打たない）。

## 1. モジュールの構成とタグの対応

| モジュール | パス | タグ | 備考 |
|---|---|---|---|
| ルート | `github.com/shibuiwilliam/fastapi-go` | `vX.Y.Z` | `cmd/fastapi-go`（CLI）、`graphql`、`grpcx`、`telemetry` を含む単一モジュール（D-092） |
| vet | `github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet` | `cmd/fastapi-go-vet/vX.Y.Z` | 別モジュール（D-093。`golang.org/x/tools` が要る） |
| 例（sqlite） | `examples/sql-databases-sqlite` | タグを打たない | 開発用。`replace` を残す |

`cmd/fastapi-go-vet/go.mod` には開発中だけ `replace github.com/shibuiwilliam/fastapi-go => ../..` がある。`go install …/cmd/fastapi-go-vet@vX.Y.Z` は `replace` を持つモジュールを拒否するので、**タグを打つ版では外す**。

## 2. リリース前の確認（ルートのタグの前）

1. `docs/plan/` の P13 のタスクが `[x]`、または理由つきで見送りになっている（`./scripts/harness plan next`）。
2. `docs/plan/risks.md` の Open Questions のうち、公開 API に関わるもの（Q-15・Q-16・Q-17）にユーザーの回答がある。暫定のままなら、`api.md` §14・§15 の「暫定」を外す前にユーザーに確認する。
3. `make verify` が通る（gofmt、vet、build、`go test -race`、lint、`make vet-module`、`make examples-modules`、docs-check、plan lint）。`make fuzz-short` も通す。
4. `main` の最新のコミットで CI（`ci.yml`）が緑。
5. `CHANGELOG.md` の `Unreleased` を `X.Y.Z - YYYY-MM-DD` にして、Breaking changes（v0.x では minor で壊しうる）を確認する。`docs/compat.md` の記録と食い違っていない。
6. `docs/benchmarks.md` の数値は、測定した環境と日付つきのまま。**10 倍などの倍率を README・サイトに書かない**（D-110。静かな Linux での再測定が済むまで）。
7. `NOTICE`・`LICENSE` が最新（移植した資産の出典）。

## 3. タグを打つ順序

1. ルートにタグを打つ: `git tag -a vX.Y.Z -m "vX.Y.Z"`、`git push origin vX.Y.Z`。
2. proxy に載るのを待つ（`GOPROXY=direct` なら待たなくてよい）。
3. `cmd/fastapi-go-vet` を直す（別のコミット）:
   ```sh
   cd cmd/fastapi-go-vet
   GOFLAGS=-mod=mod GOPROXY=direct go get github.com/shibuiwilliam/fastapi-go@vX.Y.Z
   go mod edit -dropreplace github.com/shibuiwilliam/fastapi-go
   GOPROXY=direct go mod tidy
   go build ./... && go vet ./... && go test ./...
   ```
4. そのコミットに `git tag -a cmd/fastapi-go-vet/vX.Y.Z -m "fastapi-go-vet vX.Y.Z"`、`git push origin main cmd/fastapi-go-vet/vX.Y.Z`。
5. 開発に戻る: ルートの隣で開発するため、`go work init . ./cmd/fastapi-go-vet`（`go.work` は gitignore 済み）を使う。`make vet-module` は `go.work` が無いと、`replace` を外した `go.mod` ではルートの最新を取れない。**`replace` を戻すコミットを別に作るか、`go.work` で開発する**かを、リリースの都度ユーザーと決める（既定は `go.work`）。

## 4. 公開後の確認

```sh
d=$(mktemp -d)
GOBIN=$d GOPROXY=direct go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go@vX.Y.Z
GOBIN=$d GOPROXY=direct go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z
$d/fastapi-go --help && $d/fastapi-go-vet -h
```

新しい空のモジュールで、`go get github.com/shibuiwilliam/fastapi-go@vX.Y.Z` と `docs/` の「はじめに」のコードがそのまま動くことも確かめる。pkg.go.dev に出るまで数分かかる。

## 5. パッチ版・minor 版

- patch: 互換性を壊さない修正だけ。`CHANGELOG.md` に Fixed を足す。
- minor（v0.x）: 公開 API の改名や削除がありうる。安定トラックの改名は `Deprecated:` を付けて 1 minor 残す（`api.md` §15.3）。`CHANGELOG.md` の Breaking changes に移行の手順を書く。
- どの版でも、ルートを先に、vet を後にタグ付けする。

## 6. 失敗したとき

- タグを打って push したあとの取り消しは、proxy にキャッシュされるため**できない**（同じ版を作り直さない）。誤りは次の patch 版で直す。
- vet のタグを打つ前に `go install` の確認で失敗したら、タグは打たず、`go.mod` を直して別のコミットにする。
