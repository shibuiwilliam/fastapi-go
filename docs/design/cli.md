# CLI の設計（`cmd/fastapi-go`、P12-02）

- 状態: 実装済み（P12-02、2026-12-24）。独立レビューの指摘は P12-07 で修正した（隠しフラグのマーカー §4.5、`run` の `FASTAPI_GO_DEBUG`、`new` の検証、`proto -o` のパス逃げほか）。決定ログへの追記案は §9。
- 対象: `fastapi-go` コマンド（`dev`・`run`・`openapi`・`proto`・`sdl`・`vet`・`new`）、アプリ側のエクスポート機構（`(*App).Export`・隠しフラグ）、fastapi-cli との対応表。
- 公開ドキュメント（P14-16 の `site/docs/*/cli/`）は本書を事実の出所にする。

## 1. 全体像

```text
fastapi-go dev [PKG]      go build → 開発モードで起動（debug・127.0.0.1・変更で再ビルドと再起動）
fastapi-go run [PKG]      go build → 本番モードで起動（0.0.0.0・リロードなし）
fastapi-go openapi [PKG]  アプリを --fastapi-go-export=openapi で起動 → stdout を整形してファイルか stdout へ
fastapi-go sdl     [PKG]  同 sdl
fastapi-go proto   [PKG]  同 proto（JSON の {path, source} を受けてファイルに展開）
fastapi-go vet [ARGS]     fastapi-go-vet を呼ぶ（D-093）
fastapi-go new NAME       text/template + embed で雛形を作る
```

- 対象は Go のモジュール内の **main パッケージ**。`PKG` は `go build` のパッケージ指定（既定 `.`）、カレントディレクトリが基準。`main` は `uvicorn.Main(app)` を呼ぶこと（`uvicorn.Run` に自前の `Config` を渡す main では、`dev`/`run` のフラグが効かず、エクスポートも使えない）。
- 依存は標準ライブラリだけ（CLAUDE.md §12）。リロードは `uvicorn.Reload`（stdlib のポーリング）、ビルドは `uvicorn.GoBuild`。
- 終了コード: 0 成功、2 使い方の誤り（click と同じ）、1 その他の失敗。`run`/`dev` はプログラムの終了コード（シグナルで死んだら 128+n。`uvicorn.Main` の起動失敗は 3）。

## 2. `dev` と `run`

### 2.1 処理

1. `go build -o <一時ディレクトリ>/app PKG`。失敗したらコンパイラの出力を `Error:` で出して終了コード 1（`dev` も最初のビルドが通らなければ起動しない。起動後の失敗は §2.3）。
2. バナー（stderr）: パッケージ、`Server started at http://host:port`、`Documentation at …/docs`、`dev` は「本番は `fastapi-go run`」の案内。
3. `run`、および `dev --no-reload`: ビルドしたプログラムを子プロセスとして起動し、stdout/stderr をつなぎ、終了を待つ。SIGINT/SIGTERM/SIGHUP は受けたら**1 回だけ**子に転送する。子は**自分のプロセスグループ**（Unix）に入れる。端末の Ctrl+C が親子の両方に届くと、uvicorn は 2 回目の SIGINT を強制終了と解釈するため。
4. `dev`（リロードあり）: `uvicorn.Reload(cfg, ReloadTarget{Build: GoBuild(PKG), Path: <最初のビルド>, Args: uvicorn のフラグ})`。親（この CLI）がソケットを bind して保持し、子は `uvicorn.Main` が worker として受け取る（P8-11）。再起動の間も接続は拒否されない。Unix のみ（Windows の `Reload` は `*ConfigError`）。`--no-reload` なら Windows でも動く。

子に渡す引数は uvicorn のフラグ（`--host`、`--port`、`--root-path`、`--proxy-headers`、`--forwarded-allow-ips`、`--workers`、`--` 以降）。`dev` の `--reload-dir` は reloader（親）だけが使い、子には渡さない。

### 2.2 環境変数

| コマンド | 設定するもの | 理由 |
|---|---|---|
| `dev` | `FASTAPI_ENV=development`（**既にあれば尊重**） | fastapi-cli が `dev` で設定する。`Frontend` の `check_dir="auto"` が使う |
| `dev` | `FASTAPI_GO_DEBUG=1`（**既にあれば尊重**。`--debug`/`--no-debug` は上書き） | `core.New` が debug の既定値として読む（§5）。トレースバックページ・ルート一覧・ビルド失敗ページが開発時に自動で有効になる |
| `run` | **`FASTAPI_GO_DEBUG` を子の環境から取り除く** | 開発者のシェルに残った `FASTAPI_GO_DEBUG=1` が、本番の `run` でトレースバックのページを有効にしないため。fastapi-cli の `run` も `FASTAPI_ENV` を変えない。プログラムのコードの `Debug(true)` は利用者の明示的な選択なので影響しない |
| `dev` / `run` | **`FASTAPI_GO_EXPORT` を子の環境から取り除く** | 隠しフラグのマーカー（§4.5）。`-- --fastapi-go-export=…` でスキーマが出ないように |

`dev` は、`--host` が loopback（`127.0.0.0/8`・`::1`・`localhost`）以外で debug が有効なとき、起動前に stderr へ `Warning: debug pages are exposed on a non-loopback address (HOST): …` を出す（`--no-debug` か環境の `FASTAPI_GO_DEBUG=0` なら出さない）。

### 2.3 リロード中のビルド失敗

`uvicorn.Reload` の仕様どおり、ビルドに失敗したら**動いているプログラムを残し**、コンパイラの出力をログに出す（`go build failed: …`）。次の変更で再ビルドする。

### 2.4 fastapi-cli の対応表

`fastapi-cli` の原典は `.ref/` に無い（`fastapi/cli.py` は `fastapi_cli.cli.main` に委譲するだけ）。表は FastAPI の公開ドキュメント（`fastapi-cli.md`、deployment/）と fastapi-cli の `--help` の記憶に基づく。**「（未確認）」を付けた行は、fastapi-cli の実物（`--help`・ソース）で確認していない**（P12-07 の時点で web を使えず確認できなかった）。公開ドキュメント（P14-16）が再利用する前に、fastapi-cli の公開ドキュメントかソースで確認して直す。

| fastapi-cli | fastapi-go | 差異 |
|---|---|---|
| `fastapi dev [PATH]` | `fastapi-go dev [PKG]` | PATH（.py）ではなく Go のパッケージ。既定 `.` |
| `fastapi run [PATH]` | `fastapi-go run [PKG]` | 同上 |
| `--entrypoint module:app`、`--app`、`pyproject.toml` の `[tool.fastapi] entrypoint` | なし | 入口は main パッケージの `main()`。`App` を探す必要がない（`PKG` で main を選ぶ） |
| `--host`（dev 127.0.0.1、run 0.0.0.0） | `--host`（同じ既定） | |
| `--port`（8000） | `--port`（8000） | |
| `--reload / --no-reload`（dev は既定 on、run は off） | dev: `--reload / --no-reload`（既定 on）。run: なし | run にリロードは無い（`No such option`） |
| （dev）監視ディレクトリは cwd、`--reload-dir` の有無**（未確認）** | `--reload-dir`（繰り返し可） | Go 版の追加。ファイルは `*.go` `go.mod` `go.sum` `go.work`（`*_test.go` を除く）を stat のポーリングで監視 |
| `--workers N`（run）**（未確認）** | run: `--workers N` | `uvicorn.Main` の supervisor（Unix）。dev にはない（リロードと排他） |
| `--root-path` | `--root-path` | `uvicorn.Main` の `--root-path` に渡す |
| `--proxy-headers / --no-proxy-headers`（既定 on）**（未確認）** | 同じ | 指定したときだけ子に渡す（未指定は uvicorn の既定 = on） |
| `--forwarded-allow-ips` | 同じ | |
| uvicorn の他のオプション（fastapi-cli は一部を持たない） | `--` の後に書く | `fastapi-go run -- --log-level debug --ssl-certfile c.pem …`。`uvicorn.Main` のフラグ全部（`fastapi-go run -- --help` ではなく、プログラムの `--help`） |
| `FASTAPI_ENV=development`（dev が設定する）**（未確認）** | 同じ | 既にあれば尊重 |
| （dev は debug にしない） | dev は `FASTAPI_GO_DEBUG=1` | Go 版の追加（P12-04 の debug ルート一覧・トレースバック）。`--no-debug` で止める |
| `fastapi cloud`、`fastapi login` など | なし | 対象外 |
| 起動メッセージ（rich 装飾の絵文字つき） | 装飾なしの `FastAPI Go  Starting development server` | 同じ情報（パッケージ、URL、docs、tip） |
| uvicorn のログ（`Will watch for changes in these directories`、`Started reloader process [pid] using StatReload`） | 同じ（`uvicorn.Reload` が出す。`WatchFiles` は `StatReload`） | |

## 3. `new`

`fastapi-go new NAME [--module PATH] [--version V] [--replace PATH] [--no-tidy]`。

- `NAME` はディレクトリ（作る。空ならそのまま使う。空でなければエラー）。名前は最後の要素で `[A-Za-z0-9][A-Za-z0-9._-]*`。タイトルは `my-app` → `My App`。**`new .` はカレントディレクトリに作り**、名前はそのディレクトリ名（空でなければ「not empty」のエラー、終了コード 1）。
- **`--module` と `--version` は検証する**（値は `go.mod` に書かれるので、改行・空白・引用符が通ると directive を注入できる）。module path は `golang.org/x/mod/module.CheckPath` の規則から「最初の要素に `.` が要る」を除いたもの（`go mod init myapp` が通るため）: 空でない、先頭が `-` でない、`/` で区切った要素が空でない・`.` で始まらず終わらない、文字は ASCII の英数字と `-._~` だけ。version は `latest`（`require` を書かず `go mod tidy` に任せる）か `vX.Y.Z`（`-pre`・`+meta` つき）か pseudo-version（`v0.0.0-20060102150405-abcdefabcdef` はプレリリースの形に収まる）。不正なら終了コード 2 で、ディレクトリを作らない。
- 生成物: `go.mod`、`main.go`（`/` と `/items/{item_id}`、`newApp()` と `uvicorn.Main`）、`main_test.go`（`fastapitest`）、`README.md`、`.gitignore`。テンプレートは `cmd/fastapi-go/templates/*.tmpl`（`embed`）。
- `go.mod` の `require` の版は `--version`、なければ CLI 自身のモジュール版（`go install …@vX` で入れた場合）、`--replace` があれば `v0.0.0`、それ以外は書かずに `go mod tidy` に任せる。`--replace` は絶対パスにして `replace` ディレクティブを足す（開発・テスト用）。
- 最後に `go mod tidy` を実行する（`--no-tidy` で省略。失敗は警告で、終了コードは 0）。

## 4. エクスポート（`openapi`・`proto`・`sdl`）

### 4.1 決定: App のエクスポータと隠しフラグ

アプリの中のスキーマ・サービスを CLI から取り出す方法として、(a) プロセス内で `graphql_sdl` ルートにリクエストを送る案（graphql.md §8.6.9 の推奨案）と、(b) **App にエクスポータを登録させ、`uvicorn.Main` の隠しフラグで呼ぶ案**を比べ、**(b) を採る**。

| 論点 | (a) ルートへの内部リクエスト | (b) エクスポータ（採用） |
|---|---|---|
| `Introspection(false)` | 404。隠しフラグ下で判定を外す仕組みが GraphQL 側に要る | 影響しない（エクスポータは `Schema.SDL()` を直接呼ぶ） |
| `SDLEndpoint(false)`（既定） | ルートが無く、取り出せない | 影響しない |
| gRPC の `.proto` | `ProtoURL` を有効にしたアプリしか取れない（既定は無効） | `ProtoFiles()` を直接呼ぶ |
| 認可（`Dependencies`） | ルートの認可に当たる | 開発者のローカル実行なので無関係 |
| 複数のマウント | ルート名が `graphql_sdl` で衝突 | ラベル（マウントのパス）で選べる |
| 公開 API | 不要 | `(*App).Export`、`(*App).ExportKinds`、`uvicorn.Exporter` |

### 4.2 プロトコル

- 隠しフラグ `--fastapi-go-export=SPEC`（`--fastapi-go-export SPEC` も可）。**環境変数 `FASTAPI_GO_EXPORT=1`（マーカー。CLI が子に設定する）があるときだけ**処理する（§4.5）。マーカーが無いのにフラグが渡されたら、フラグを無視して通常起動する（＝サーバが立つ）ことはせず、`Error: the option '--fastapi-go-export' is only valid when the program is started by the fastapi-go CLI …` を stderr に出して**終了コード 2**、stdout には何も出さない。マーカーがあるとき、`uvicorn.Main` がオプション表より前に見つけ、`h` が `uvicorn.Exporter`（`Export(spec string, w io.Writer) error`。`*fastapi.App` が満たす）なら `Export` を stdout に対して呼び、サーバは起動せずに終了する（`--help` に出ない、`ParseFlags` は受け付けない）。他のフラグは見ない。
- 終了コード: 0、`Export` の失敗は 1（`Error: …` を stderr に）、`h` が `Exporter` でなければ 1、値なしは 2、マーカー無しは 2（値なしより先に判定する）。
- `SPEC` は `kind` または `kind:label`。
  - `openapi`: 組み込み。`App.OpenAPIJSON()` のバイト列（`GET /openapi.json` の本文と同じ。`OpenAPIURL("")` でも出る）。ラベルは取らない（`openapi:x` は「the kind "openapi" takes no label」のエラー）。
  - `sdl`: `graphql.Mount` が、そのマウントの `ExtInputs` に登録する（`(*ExtInputs).AddExport`）。App は Build してからルートを歩き、`ExtInputs` を持つ最初のルートの**パス（include のプレフィックス込み）**をラベルにする。出力は `Schema.SDL()`。
  - `proto`: `grpcx.Of(app)` が `core.AddExporter(app, "proto", "", …)` で登録する。出力は JSON の `[{"path": "...", "source": "..."}]`（`ProtoFiles()`）。
  - 同じ kind が複数あってラベルを付けないとエラー（`choose one of sdl:/a, sdl:/b`）。`sdl --schema /graphql` が `sdl:/graphql` になる。
- `Export` は `Build` するが **`Startup` は走らせない**（lifespan・DB 接続なし）。

### 4.3 CLI 側

- `go build` → `FASTAPI_GO_EXPORT=1` を環境に足して `exe --fastapi-go-export=SPEC` を実行（`--timeout`、既定 1 分。超えたら kill して `timed out` のエラー）。SIGINT・SIGTERM（Ctrl+C）で止めたときは `Interrupted: the … export was stopped.` を出して終了コード 130（`context canceled` は出さない）。stdout は取り込み、**stderr はそのまま通す**。stdout にプログラムが他の出力を書くと壊れる（README に書く）。
- `openapi`: 末尾に改行を足して書く。`--indent N` は `json.Indent`（キー順を保つ）。`-o` はディレクトリも作る。
- `sdl`: `-o`、`--schema`。
- `proto`: `-o DIR` でパス通りに展開して `wrote …` を stderr に出す。外に出るパス（絶対パス・`..`）は `filepath.IsLocal` で拒否し、**シンボリックリンク経由の逃げ**（`DIR/link -> 外` の下への書き込み、既存のファイルへのリンクの上書き）は `os.Root`（Go 1.25 の `MkdirAll`・`WriteFile`）で拒否する。`-o` 自体がリンクなのは利用者の指定なので許す。**検査してから書くのではなく、各段を `os.Root` が解決する**（検査と書き込みの間の差し替えにも強い）。`-o` なしは stdout に連結（複数なら各ファイルの前に `// file: PATH`）。

### 4.4 拡張パッケージの規約

`graphql/`・`grpcx/` は `core` を import できるのは `bridge*.go` だけ（depguard）。`grpcx/bridge_export.go` が `core.AddExporter` を呼ぶ。`graphql/export.go` は `core` を import せず、ブリッジ（`bridge.x`）の `AddExport` メソッドだけを使う。`core.AddExporter`・`(*ExtInputs).AddExport` は `//fastapi:internal`（`core/export_cli.go`）。

### 4.5 脅威モデル: 隠しフラグとマーカー（P12-07）

- **問題（P12-02 の独立レビューの指摘）**: 隠しフラグは、`Introspection(false)`（GraphQL のスキーマを取り出させない）・`OpenAPIURL("")`（OpenAPI を公開しない）・`ProtoURL` の既定の無効（`.proto` を公開しない）を**迂回**してスキーマ全体を stdout に出す。マーカー無しで常に有効にすると、本番のバイナリを**起動できる者**（コンテナの `command`/`args` の差し替え、`docker run IMAGE --fastapi-go-export=sdl`、`kubectl exec`、systemd のユニットや supervisor のテンプレートを書ける者、`--` の後の引数を通す起動スクリプト）が、HTTP では取り出せないスキーマを得られる。`Introspection(false)` の意味（スキーマを開示しない）が、argv を制御できるだけで崩れる。
- **対策**: `uvicorn.Main` は、環境変数 `FASTAPI_GO_EXPORT=1` があるときだけフラグを処理する。マーカーは CLI（`openapi`・`sdl`・`proto`）だけが子に設定し、`dev`・`run` は子の環境から**取り除く**（開発者のシェルに残っていても、`-- --fastapi-go-export=…` で出ない）。マーカーが無いのにフラグがあれば、終了コード 2 で、スキーマを出さず、サーバも立てない（フラグを黙って無視して通常起動すると、エクスポートを期待した自動化が気づかずに本番を起動してしまう）。値は固定の非自明な文字列でなく `1` でよい。**秘密ではない**。
- **残る範囲（受け入れる）**: 環境変数も argv も制御できる者（同じユーザーでプロセスを起動できる者）は、マーカーを足してスキーマを得られる。その者は、実行ファイルそのものを持つので、`strings` やデバッガでもスキーマ（型の定義）を得られる。対策の目的は「引数だけを渡せる経路」と「HTTP からの到達」をふさぐことで、同じ権限を持つローカルの攻撃者を防ぐことではない。
- **同じ理由で**: 公開 API にフラグを足さない（`Exporter` は `Export(spec, w)` だけ）。`uvicorn.Run` は処理しない（§8）。graphql.md §8.6.9 にも同じ記述を置く。

## 5. debug の既定値（`FASTAPI_GO_DEBUG`）

`core.New` は `debug` の既定を `FASTAPI_GO_DEBUG` が真（`1 true t yes y on`）かどうかで決める。`Debug(true|false)` オプションは常に勝つ。FastAPI にはない（FastAPI の `fastapi dev` は debug を有効にしない）。本番で誤って有効にしないよう、`dev` だけが設定する。**`run` は `FASTAPI_GO_DEBUG` を子の環境から取り除く**（開発者のシェルに `export FASTAPI_GO_DEBUG=1` が残っていても、`fastapi-go run` の本番でトレースバックのページが出ない。P12-07）。バイナリを直接起動する場合（`./app`、コンテナ）は環境変数がそのまま効くので、本番の環境で `FASTAPI_GO_DEBUG` を設定しない。`dev` が loopback 以外のアドレスで debug を有効にすると警告する（§2.2）。

## 6. `vet`

`fastapi-go-vet`（別モジュール。D-093）を、CLI の実行ファイルと同じディレクトリ、次に `PATH` から探して引数（既定 `./...`）つきで実行し、終了コードを返す。見つからなければ `go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@latest  # pin a version (@vX.Y.Z) in CI` を案内して終了コード 1（`fastapi-go-vet` は別モジュールで、版が CLI と一致しないので、CLI の版は流用せず、コメントで固定を促す）。`--help` は `@VERSION`。

**インストールの手順と `replace`（D-093、D-109 の f）**: `fastapi-go-vet` は `golang.org/x/tools` に依存する別モジュール（`cmd/fastapi-go-vet/go.mod`）で、コアの標準ライブラリだけの規則（CLAUDE.md §12）を守るために分けてある。タグも別で、`cmd/fastapi-go-vet/vX.Y.Z`。
- 利用者: `go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z`（CI では版を固定する。`@latest` は新しい検査で昨日通ったビルドが落ちうる）。
- 開発中の作業ツリー: `go.mod` はルートを `replace`（`../..`）で参照している。`go install …@vX` は `replace` のあるモジュールを拒否するので、**この形のままではタグを打てない**。作業ツリーでは `(cd cmd/fastapi-go-vet && go install .)` で入れる（ルートからの `go install ./cmd/fastapi-go-vet` は、別モジュールなので通らない）。
- リリース: `replace` を外してルートの版を `require` し、ルート、`cmd/fastapi-go-vet` の順にタグを打つ。その後で一時ディレクトリから `go install …@vX.Y.Z` が通ることを確認する（手順書は P13-14）。

## 7. テスト

`cmd/fastapi-go/cli_test.go`: `TestMain` で CLI をビルドし、実プロセスで検証する（`-short` では go を使うテストを飛ばす）。
- `new` → `dev`（初回 200、debug と `FASTAPI_ENV`、ソース変更で再ビルドされ新しい応答、壊れた変更は旧版を残しログに `go build failed`、SIGINT で終了コード 0）。
- `run`（`openapi` の出力が `GET /openapi.json` と一致）、起動失敗の終了コード 3、`dev` の初回ビルド失敗。
- `openapi`・`sdl`・`proto` は `cmd/fastapi-go/testdata/exportapp`（REST + `Introspection(false)` の GraphQL + コードファーストの gRPC）から。`testdata/hang` でタイムアウト。
- `vet` は PATH 上のスタブで。
- P12-07: マーカー無しの隠しフラグは終了コード 2・stdout 空（`uvicorn/export_test.go` とビルドした `exportapp` の実プロセス）、`dev`/`run` が `FASTAPI_GO_EXPORT` を渡さない、`run` が `FASTAPI_GO_DEBUG=1` の環境でも debug を有効にしない（`testdata/modeapp` が `GET /mode` で報告）・`dev` は有効・`--no-debug`、`serveEnv`・`serveWarnings` の単体、`new` の `--module`/`--version` の検証（改行で directive を注入できない）と `new .`、`proto -o` のパス逃げ（`..`・絶対パス・ディレクトリのリンク・ファイルのリンク）、`runProgram` の終了コード（`128+n`）とシグナルの転送（`proc_unix_test.go`、Unix のみ）、Ctrl+C 中の export（`unit_test.go`）。

## 8. 互換性・制限

- fastapi-cli の `--entrypoint`・`--app`・`pyproject.toml` の `[tool.fastapi]`・`fastapi cloud` は対象外（docs/compat.md §4.66）。
- **子の孤児化**: CLI が SIGKILL（OOM killer を含む）で死ぬと、`run`・`dev --no-reload` の子（自分のプロセスグループにいる）は残る。Linux は `Pdeathsig=SIGKILL`（`runProgram` が起動する goroutine を OS スレッドに固定して、スレッドの終了＝CLI の終了にする）で子を道連れにする。macOS など Linux 以外には同等の仕組みがなく、**既知の制限**（子は親の死を検知しない）。`dev`（リロードあり）の子は `uvicorn.Reload` が起動するので `Pdeathsig` の対象外で、Linux でも残りうる（`uvicorn.Reload` 側の課題）。SIGINT・SIGTERM・SIGHUP は転送されるので通常の停止では残らない。
- Windows: `dev`（リロードあり）は非対応。`run`・`dev --no-reload`・エクスポート・`new` は動くが、CI では未検証。
- `uvicorn.Run` に自前の `Config` を渡す main は、隠しフラグを処理しない（`Main` の入口でだけ処理する）。`http.Handler` を包んで `Main` に渡す場合は `Export` を実装しないので `openapi` などは失敗する（`*fastapi.App` を渡す）。

## 9. 決定ログへの追記案

| ID | 内容 |
|---|---|
| D-104 | P12-02（P12-07 で補強: 隠しフラグは環境変数 `FASTAPI_GO_EXPORT=1` があるときだけ処理し、無ければ終了コード 2。§4.5）: `fastapi-go` のエクスポートは、App のエクスポータ（`(*App).Export(spec, w)`。組み込みは `openapi`、拡張が `sdl`・`proto` を `//fastapi:internal` の `AddExporter` / `(*ExtInputs).AddExport` で足す）を、`uvicorn.Main` の隠しフラグ `--fastapi-go-export=SPEC` で呼ぶ方式にする。graphql.md §8.6.9 の推奨案（`graphql_sdl` ルートへの内部リクエスト）は、`Introspection(false)` と `SDLEndpoint(false)`（既定）では取り出せず、gRPC は `ProtoURL` が既定で無効のため採らない。公開 API の追加は `(*App).Export`・`(*App).ExportKinds`・`uvicorn.Exporter`。 |
| D-105 | P12-02（P12-07 で補強: `fastapi-go run` は `FASTAPI_GO_DEBUG` を子の環境から取り除き、`dev` は loopback 以外で警告する。§2.2・§5）: `FASTAPI_GO_DEBUG`（真なら `core.New` の debug の既定が true。`Debug()` オプションが優先）を足し、`fastapi-go dev` が設定する。FastAPI の `fastapi dev` は debug を有効にしないが、Go 版は P12-04 の開発体験（トレースバック・ルート一覧）を dev で自動にする。 |
