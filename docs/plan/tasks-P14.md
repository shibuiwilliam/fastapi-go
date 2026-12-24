# P14 公開ドキュメント（M8）

索引は [`PLAN.md`](../../PLAN.md)。書式と運用ルールは `CLAUDE.md` §13。このファイルはオーケストレータだけが編集する。

## 目的と全体設計

FastAPI の公式ドキュメント（`.ref/fastapi/docs/en/` と `mkdocs.yml` の nav）を手本に、**公開用のドキュメントサイト**を作る。読者は 2 種類で、どちらも同じサイトの別の章にする。

| 読者 | 章（`site/docs/en/` の下。日本語版は `site/docs/ja/`） | 手本（FastAPI） |
|---|---|---|
| **利用者**（FastAPI Go で Web API を開発する Go エンジニア） | `index`・`features`・`learn/`・`tutorial/`・`advanced/`・`how-to/`・`deployment/`・`graphql/`・`grpc/`・`cli/`・`reference/`・`migration/`・`about/` | `index.md`、`features.md`、`learn/`（python-types・async）、`tutorial/`、`advanced/`、`how-to/`、`deployment/`、`reference/`、`about/`、`alternatives.md`、`history-design-future.md`、`benchmarks.md`、`release-notes.md` |
| **コントリビューター**（FastAPI Go の開発に参加する人） | `contributing/`（開発環境、アーキテクチャ、テストと互換性、機能の追加、ドキュメントの書き方、リリース、AI 支援開発） | `contributing.md`、`help-fastapi.md`、`management.md`、`ai-development.md`、`translations.md` |

FastAPI の公式ページ 99（tutorial 51、advanced 36、how-to 12）は `docs/compat.md` §3 の互換マトリクスが正で、**マトリクスの各行に対応する公開ページがある（または「対応しない」と理由を書いたページがある）**ことを完了条件にする。

### 品質の仕組み（全タスクに共通）

1. **コードは `examples/` が正。** ドキュメントのコードブロックは、テスト済みの `examples/<page>/main.go` を取り込む（手書きのコードを載せない）。取り込みの書式とツールは P14-01 で決め、P14-02 で作る。出力例（JSON、`openapi.json` の抜粋）は `compat/testdata/golden/` から取り込む。
2. **事実の出どころを固定する。** 公開ドキュメントは新しい仕様を決めない。シグネチャ・既定値・挙動は `docs/design/api.md`、`docs/compat.md`、godoc、`examples/` に書かれたものだけを使う（依頼文に事実を書く）。足りない事実は推測せず、`followups` に報告する。
3. **担当と検証の流れ。** 設計（`design`、Opus）がページ設計書（ページごとの目的・取り込む example・事実の出どころ・FastAPI との差）を作る → 執筆（`docs`、Haiku）が書く → レビュー（`review`、Sonnet。作成者とは別）が example・godoc・compat と照合して事実確認する → オーケストレータが `docscheck` と `make docs` で検査してコミットする。
4. **機械検査（`tools/docscheck`、stdlib のみ。P14-02）。** リンク切れ、取り込み先の不在、nav に無いページ、`examples/` で参照されていないもの、用語集の禁止語、コードブロックの言語指定、見出し規則、互換マトリクスの各行に対応ページがあること。`make docs-check` と CI で実行する。
5. **「FastAPI との違い」欄。** FastAPI を知る読者のために、各ページに Python との違い（タグ・型・`error`・goroutine など）と `docs/compat.md` の該当節へのリンクを置く。

### 前提・決定待ち

- **言語（Q-14。ユーザーが決定、D-072）: 英語を主とし、日本語を追加する。** 本文は `site/docs/en/` に英語で書き、日本語版（`site/docs/ja/`）は P14-29 で追加する。公開サイトの英語は「ドキュメントの言語」であり、`docs/`（内部文書）を日本語で書く規則（`CLAUDE.md` §12）の例外にあたる（内部文書は引き続き日本語）。執筆する `docs` 担当（Haiku）は英語で書き、レビューは英語の自然さ・用語の統一も見る。
- **サイト生成器・公開先（ユーザーが決定、D-072）: mkdocs-material、GitHub Pages。** 多言語は mkdocs の i18n プラグイン（例: `mkdocs-static-i18n`）で行い、プラグインの選定と配置は P14-01 で決める。ビルドは開発専用で、`uv` で実行する（Go の依存に入れない）。
- 配置（`site/`）、全体 nav、取り込み方式は P14-01 で決め、D-071 に記録した。
- API の最終化（P13-07）の後に参照ページの清書をする。それ以外のページは、対応する機能と互換テストが終わった時点で並行して書き始められる。

---

## 基盤（設計・ツール・規約）

- [x] **P14-01** 公開ドキュメントの設計 — deps: P2-15 — agent: `design`（2026-12-23 完了。docs/design/public-docs.md（付録 A: 203 ページ、マトリクス 99 行を機械照合済み）。D-077〜D-082）
  - 内容: `docs/design/public-docs.md` を作る（内部文書なので日本語）。次を決めて決定ログに記録する。
    - 読者とページの方針（利用者向け・コントリビューター向け）、サイトの全体 nav（FastAPI の `mkdocs.yml` を手本に、Go 固有の章 GraphQL・gRPC・CLI・移行を足す）。
    - 言語方針（D-072: 英語が主、日本語を追加）の具体化: ディレクトリ（`site/docs/en/`・`site/docs/ja/`）、nav の翻訳、言語切り替え、日本語版が未翻訳のページの扱い（英語版へのフォールバックと表示）、翻訳の同期検査。mkdocs-material と i18n プラグインの選定、GitHub Pages へのデプロイ（Actions）、検索（英語・日本語）、バージョニング（`mike` など）、カスタムドメインの有無。
    - ページごとの設計書（`docs/design/public-docs.md` の付録）: ページ ID、対応する FastAPI のページ（`docs/compat.md` §3 の行）、取り込む `examples/`、事実の出どころ（`api.md` の節・godoc・compat の節）、FastAPI との差の要点。
    - コードの取り込み方式（`{* examples/<page>/main.go *}` のようなディレクティブ、行範囲・ハイライトの書式）、出力の取り込み（golden から）、`tools/docscheck` の検査項目。
    - 執筆規約（文体、見出し、admonition、コードブロック、用語集、「FastAPI との違い」欄、リンクの書式）と、ページごとの DoD。
    - `docs/` の内部文書（`design/*`・`reference/*`・`harness/*`・`plan/*`）と公開サイトの関係。**内部文書を複製せず、公開ページは要約とリンクにする。正は 1 か所**（`docs/design/doc-structure.md` の方針と同じ）。
  - DoD: `docs/design/public-docs.md` と決定ログがある。ページ設計書が互換マトリクスの全 99 行と、Go 固有の章の全ページを覆っている。
- [x] **P14-02** ドキュメントのツールチェーン（サイトの雛形・docsmacro） — deps: P14-01 — agent: `impl`（2026-12-24 完了。サイトの雛形（203 の stub）・docsmacro・docscheck C01〜C17。make docs は en/ja で --strict が通る。C18 と readme は P14-25）
  - 内容: `docs/design/public-docs.md` §3・§4・§2 に従う（D-077〜D-080）。
    - `site/`（`pyproject.toml` + `uv.lock`: mkdocs==1.6.1・mkdocs-material==9.8.2 を固定、`exclude-newer`、プラグインは組み込みの search だけ。`mkdocs.yml` の INHERIT の 2 層）、全ページの stub（付録 A のページ設計書に従う）、`.gitignore` に `site/build/`。
    - `tools/docsmacro`（stdlib のみ）: 言語ごとのビルドの staging（`stage`・`langs`・`show`・`stamp`）、取り込みディレクティブ `{* path region[...] hl[...] title["..."] *}` と golden の取り込み（`case[...]`・`path[...]`）、`{* @fastapi *}`・`{* @matrix *}` の `docs/compat.md` からの生成、未翻訳ページの英語表示 + 告知 + `noindex`、`source_hash`、`tools/internal/docsfmt`（共有）。
    - Make: `make docs`・`docs-serve`・`docs-lock`・`docs-screenshots`・`docs-check`（docscheck は P14-30）。`.github/workflows/docs.yml`（PR でビルド、main への push で Pages にデプロイ。**デプロイは P14-28 まで `&& false` で無効**）。
    - `CLAUDE.md` §4.2・§11・§12 のディレクトリ構成・コマンド・依存ポリシーに `site/`・`tools/docsmacro`・`tools/docscheck` を足す（オーケストレータが反映）。
  - DoD: 雛形のサイトがビルドできる（英語。日本語は stub のフォールバック）。docsmacro の各機能にテスト（正常・異常）がある。取り込みマーカー（`//docs:start`・`//docs:end`）が godoc・gofmt・golangci-lint を通る。

- [x] **P14-30** `tools/docscheck`（機械検査） — deps: P14-02 — agent: `impl`（2026-12-24 完了。サイトの雛形（203 の stub）・docsmacro・docscheck C01〜C17。make docs は en/ja で --strict が通る。C18 と readme は P14-25）
  - 内容: `docs/design/public-docs.md` §5 の検査 C01〜C18（取り込み先の存在と範囲、リンク切れ、nav・付録 A・`docs/compat.md` §3 の一致、`examples/` の被参照、用語集の禁止語、コードブロックの言語指定、見出し規則、公開 API（`api.txt` と公開サブパッケージの公開識別子）が reference に載ること、翻訳の欠落と古い版（`source_hash`）、README の同期 ほか）。`site/docscheck/` の設定、重大度（error/warn）、`-release` モード、正常・異常のテスト。`make docs-check` と `make verify`・`ci.yml` に組み込む（Go のみで動く）。
  - DoD: 各検査にテストがある。実リポジトリで `docscheck` が通る（stub の段階で warn のみ）。
- [x] **P14-31** ドキュメント用の example（quickstart・learn） — deps: P14-02 — agent: `impl`（2026-12-24 完了。サイトの雛形（203 の stub）・docsmacro・docscheck C01〜C17。make docs は en/ja で --strict が通る。C18 と readme は P14-25）
  - 内容: `examples/quickstart`・`examples/learn-go-types`・`examples/learn-concurrency`（P14-04・P14-05 が取り込む。テスト付き。`//docs:start`・`//docs:end` マーカー）。
  - DoD: テストが通る。docsmacro の取り込みで展開できる。
- [x] **P14-32** 担当のないページの example と golden — deps: P14-02, P4-07, P3-10 — agent: `test`（2026-12-24 完了。7 ページ分の example と実物 FastAPI の golden。tutorial007（YAML）は stdlib に YAML が無いため非対応）
  - 内容: schema-extra-example、additional-responses、openapi-callbacks、openapi-webhooks、path-operation-advanced-configuration、advanced-python-types（Go の型）、testing-database の example（`examples/`）と、実物の FastAPI との golden（`compat/` の方式）。`docs/design/public-docs.md` 付録 A の Depends 列で他のタスクが example を持つページは対象外。
  - DoD: golden が一致する（差は理由付きで記録）。
- [x] **P14-03** 用語集と執筆ガイドの清書 — deps: P14-01, P14-30 — agent: `docs`（2026-12-24 完了。最初の英語バッチ（用語集・執筆規約・index・features・install・quickstart・learn）。docscheck が通る。事実確認はレビュー（R0 だが初回のため））
  - 内容: `site/docs/en/contributing/writing-docs.md`（執筆規約: 英語の文体、見出し、用語、admonition、例の取り込み）と `site/docs/en/about/glossary.md`（用語集: Python/FastAPI の用語と Go/FastAPI Go の用語の対応、日本語訳の列つき。日本語版の訳語の統一に使う）。`docscheck` の禁止語リストの元データにする。
  - DoD: 用語集が P14-01 の方針に従い、レビュー（review）を通っている。

## 利用者向け: はじめに・基礎

- [x] **P14-04** トップページ・特徴・インストール・Quick Start — deps: P14-03, P14-31, P2-15 — agent: `docs`（2026-12-24 完了。最初の英語バッチ（用語集・執筆規約・index・features・install・quickstart・learn）。docscheck が通る。事実確認はレビュー（R0 だが初回のため））
  - 内容: `index.md`（概要、最小の例、`/docs` の画面、依存、インストール）、`features.md`、`install.md`、`quickstart.md`（`go mod init` から、最初の API、`uvicorn.Run`、`/docs`、テスト）、`learn/index.md`。
  - DoD: Quick Start の手順が P14-27 の検証で動く。各ページに「FastAPI との違い」欄がある。レビュー済み。
- [x] **P14-05** Go の基礎（learn） — deps: P14-03, P14-31 — agent: `docs`（2026-12-24 完了。最初の英語バッチ（用語集・執筆規約・index・features・install・quickstart・learn）。docscheck が通る。事実確認はレビュー（R0 だが初回のため））
  - 内容: FastAPI の `python-types.md`・`async.md` に当たる章。Go の型・struct タグ・ジェネリクス・`context.Context`・`error`・`goroutine` と並行処理の考え方（既定は逐次、並列はオプトイン）、FastAPI からの Python → Go の対応表（`architecture.md` §6）。
  - DoD: 例は `examples/` から取り込む。レビュー済み。

## 利用者向け: チュートリアル（`tutorial/`。FastAPI の nav の順）

- [x] **P14-06** チュートリアル 1: リクエストとレスポンスの基本 — deps: P14-03, P2-15, P5-09 — agent: `docs`（2026-12-24 完了。tutorial 27 ページ中 26 ページ（T41 schema-extra-example は P14-32 の example 待ち）。docscheck・mkdocs --strict が通る）
  - 内容: first-steps、path-params、query-params、body、query-params-str-validations、path-params-numeric-validations、query-param-models、body-multiple-params、body-fields、body-nested-models、schema-extra-example、extra-data-types、cookie-params、header-params、cookie-param-models、header-param-models、response-model、extra-models、response-status-code、request-forms、request-form-models、request-files、request-forms-and-files、handling-errors、path-operation-configuration、encoder、body-updates（互換マトリクスの対応行）。
  - DoD: 全ページが `examples/` を取り込み、`docscheck` が通る。互換マトリクスの「状態」と近似・非対応（`set`・`date`・`EmailStr`・`HttpUrl` など。P1-22）を、該当ページの「FastAPI との違い」に書いている。レビュー済み。
- [x] **P14-07** チュートリアル 2: 依存性注入 — deps: P14-03, P3-10 — agent: `docs`（2026-12-24 完了。DI 6 ページ。事実確認を通過（cleanup の順序は golden と一致））
  - 内容: dependencies/index、classes-as-dependencies、sub-dependencies、dependencies-in-path-operation-decorators、global-dependencies、dependencies-with-yield（`Provide`・struct 依存・`Cleanup`・スコープ・`Override`・`MaxConcurrency`・lifespan スコープ）。
  - DoD: P14-06 と同じ。
- [x] **P14-08** チュートリアル 3: セキュリティ — deps: P14-03, P6-06 — agent: `docs`（2026-12-24 完了。security 5 ページ。事実確認で見つかった警告の不足（HTTPS・ログイン制限・失効・ログ）を反映済み）
  - 内容: security/index、first-steps、get-current-user、simple-oauth2、oauth2-jwt。**資格情報の比較（`subtle.ConstantTimeCompare` と空文字の落とし穴）、ログへの秘密の混入、`Validate`** の注意を明記する。
  - DoD: P14-06 と同じ。セキュリティ上の記述はレビューで特に確認する。
- [x] **P14-09** チュートリアル 4: アプリの構成・運用 — deps: P14-03, P7-12, P5-09, P12-04, P12-05, P12-06 — agent: `docs`（2026-12-25 完了。12 ページ（middleware・cors・metadata・static-files・bigger-applications・background-tasks・frontend・sql-databases・stream-json-lines・server-sent-events・testing・debugging）。事実確認レビュー 2 本で major 1・minor 4・nit 8 を修正。Delve のコマンドは実行して確かめていない（ローカルの Delve が古い）が、レビューで公式の知識に照らして確認）（2026-12-25 完了）
  - 内容: middleware、cors、bigger-applications、background-tasks、metadata、frontend、static-files、stream-json-lines、server-sent-events、sql-databases、testing、debugging（debug モード（P12-04）を含む）。各ページの deps は付録 A の Depends 列に従う。
  - DoD: P14-06 と同じ。

## 利用者向け: 高度なガイド・How-to・デプロイ

- [x] **P14-10** 高度なガイド 1: レスポンスと OpenAPI — deps: P14-03, P5-09, P4-07 — agent: `docs`（2026-12-24 完了。高度なガイド 1（17 ページ）。事実確認レビューの major（strict-content-type の差異）ほかを修正）
  - 内容: additional-responses、additional-status-codes、custom-response、response-directly、response-headers、response-cookies、response-change-status-code、json-base64-bytes、stream-data、strict-content-type、path-operation-advanced-configuration、openapi-callbacks、openapi-webhooks、generate-clients、dataclasses（struct）、advanced-python-types（Go の型）。
  - DoD: P14-06 と同じ。
- [x] **P14-11** 高度なガイド 2: アプリケーションの高度な機能 — deps: P14-03, P7-12, P9-06, P6-06, P3-10 — agent: `docs`（2026-12-24 完了。高度なガイド 2（17 ページ + async-tests は stub）。事実確認レビューの major 6 件ほかを修正。async-tests は examples/async-tests（P12-05）待ち）
  - 内容: advanced-dependencies、security/（http-basic-auth、oauth2-scopes）、middleware（高度）、lifespan、settings、sub-applications、behind-a-proxy、templates、websockets、using-request-directly、request-body-limits、wsgi（`http.Handler` のマウント）、testing-dependencies、testing-lifespan、testing-websockets、async-tests。（opentelemetry は P14-16。）
  - DoD: P14-06 と同じ。
- [x] **P14-12** How-to — deps: P14-03, P4-07, P3-10 — agent: `docs`（2026-12-24 完了。How-to 12 ページ。事実確認レビューで major 3 件を修正（graphql の実装状況・OPEN_APIURL・エスケープ表記））
  - 内容: authentication-error-status-code、conditional-openapi、configure-swagger-ui、custom-docs-ui-assets、custom-request-and-route、extending-openapi、general、graphql（`graphql/` へ誘導）、migrate（FastAPI からの移行は `migration/` へ）、separate-openapi-schemas、testing-database。
  - DoD: P14-06 と同じ。
- [x] **P14-13** デプロイ — deps: P14-03, P8-13, P8-11 — agent: `docs`（2026-12-24 完了。P8-13 と一緒に執筆（デプロイ 12 ページ）。事実確認レビューは未実施（systemd・Docker のビルド段・Kubernetes の名前は未確認））
  - 内容: deployment/index、concepts、manually（`uvicorn` パッケージと `fastapi-go run`）、設定と CLI オプションの一覧（`docs/reference/uvicorn.md` と `uvicorn/` の godoc が正）、server-workers、https（TLS・HTTP/2）、docker（単一バイナリ、distroless、`--timeout-graceful-shutdown`、lame duck）、cloud、versions、ログ（uvicorn 形式、`--log-config`）、制限（limit-*）、シグナルと graceful shutdown。
  - DoD: P14-06 と同じ。設定項目の表が `uvicorn` の実装と一致する（レビューで照合）。

## 利用者向け: Go 固有の章

- [x] **P14-14** GraphQL ガイド — deps: P14-03, P10-10 — agent: `docs`（2026-12-24 完了。GraphQL ガイド 9 ページ（examples/graphql・unified から取り込み）。事実確認レビューは gRPC と合わせて。GraphQL ガイド 9 ページ + レビュー指摘 12 件を修正。docs/compat.md §4.67（GraphQL）を追加）
  - 内容: コードファーストのスキーマ、リゾルバ、DI・検証、DataLoader、Subscriptions、GraphiQL、SDL の出力、REST との併用。
  - DoD: P14-06 と同じ。
- [x] **P14-15** gRPC ガイド — deps: P14-03, P11-09 — agent: `docs`（2026-12-24 完了。gRPC ガイド 7 ページ。事実確認レビュー中。gRPC ガイド 7 ページ + レビュー指摘 11 件を修正）
  - 内容: コードファーストのサービス（`pb:"N"`）、同一ポートでの配信、メソッドの種類、DI・metadata・エラーの写像、reflection・health、統一ハンドラ（REST・GraphQL・gRPC）。
  - DoD: P14-06 と同じ。
- [x] **P14-16** CLI・telemetry・vet・エディタ支援 — deps: P14-03, P12-01, P12-02, P12-03, P12-04 — agent: `docs`（2026-12-24 完了。CLI・telemetry・vet・エディタ支援 7 ページ。fastapi-cli の未確認の行を fastapi-cli の cli.py と公式ドキュメントで確認。事実確認レビューは P14-26 の横断レビューで）
  - 内容: `fastapi-go` CLI（dev・run・openapi・proto・sdl・new）、OpenTelemetry（advanced/opentelemetry のページ）、`fastapi-go vet`、エディタ・gopls の補完のための注意。
  - DoD: P14-06 と同じ。

## 利用者向け: リファレンス・互換性・移行・About

- [x] **P14-17** リファレンス — deps: P14-03, P13-07 — agent: `docs`（2026-12-25 完了）
  - 内容: `reference/`（FastAPI の `reference/` に当たる）。pkg.go.dev と godoc の Example への導線、パッケージ別の概要（`fastapi`・`schema`・`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`・`graphql`・`grpcx`・`telemetry`）、**struct タグの一覧表**（`query`・`path`・`header`・`cookie`・`form`・`body` ほか、制約タグ、`depends`、`default`、`alias`、`example` など）、オプション一覧、FastAPI の名前 → FastAPI Go の名前の対応表、エラー型・エラー JSON の一覧。
  - DoD: 公開 API のすべての名前が対応表と godoc に載る（`tools/facadegen/api.txt` と公開サブパッケージの公開識別子から機械検査する。docscheck C14）。レビュー済み。
- [x] **P14-18** 互換性・移行・About — deps: P14-03, P13-04, P13-01 — agent: `docs`（2026-12-25 完了。compatibility 4・migration 4・about 7・release-notes。事実確認は P14-26）
  - 内容: `compatibility/`（公開版の互換マトリクス（`{* @matrix *}` で `docs/compat.md` §3 から生成）と意図的な非互換。`docs/compat.md` を元に、利用者向けに再編。**正は `docs/compat.md`**）、`migration/`（FastAPI から FastAPI Go への移行ガイド: コードの対応、型・タグ・DI・エラー・非同期の考え方の違い、落とし穴）、`about/`（alternatives、history-design-future、benchmarks（`docs/benchmarks.md` の公開版）、FAQ、help、release-notes の書式）。
  - DoD: 互換マトリクスの全 99 行に対応ページ（または「対応しない」と理由）がある（docscheck）。ベンチマークの数値は `docs/benchmarks.md` と一致する。レビュー済み。

## コントリビューター向け

- [x] **P14-19** コントリビューター向け文書の設計 — deps: P14-01 — agent: `design`（2026-12-25 完了。`docs/design/contributing-docs.md`。D-117〜D-121。OQ-1〜OQ-8 は Q-18 で暫定進行。P14-34 を追加）
  - 内容: `docs/design/public-docs.md` の「contributing」の章を詳細化する。
    - 構成: 開発環境、リポジトリ構成、アーキテクチャ、テストと互換性、機能の追加、ドキュメントの書き方、リリース、AI 支援開発。
    - 内部文書との関係: `docs/design/*` は設計の正で、公開ページは要約とリンクにする。公開してよい範囲（`docs/harness/*`・`docs/plan/*` は公開する・しない・要約のみ）を決める。
    - ルート直下の公開ファイル（README、CONTRIBUTING、CODE_OF_CONDUCT、SECURITY、CHANGELOG、`.github/` のテンプレート）の内容、脆弱性の報告窓口、Issue/PR の規約、行動規範の選定。
  - DoD: 設計書がある。決定ログに記録している。
- [x] **P14-20** 開発環境・ワークフロー・PR — deps: P14-19, P0-04, P14-25 — agent: `docs`（2026-12-25 完了。P0-04 は CI の緑を確認できていない（push が要る）ため、依存を強制して着手。CI のジョブの記述は `ci.yml` に従い、緑の確認は push 後）（2026-12-25 完了。contributing の 6 ページ。事実確認は P14-26）
  - 内容: `contributing/index`、`setup`（Go のバージョン、`make` のターゲット一覧、`golangci-lint`、`uv`、`make ref`）、`repository-layout`（root ファサード・`core/`・`internal/`・公開サブパッケージ。`layout.md` の要約）、`workflow`（ブランチ、Conventional Commits、PR、レビュー基準、CI）、`dependency-policy`、`coding-style`（CLAUDE.md §12 の公開版）。
  - DoD: 手順が新しい環境で動く（P14-27）。レビュー済み。
- [x] **P14-21** アーキテクチャ解説 — deps: P14-19, P4-07 — agent: `docs`（2026-12-25 完了。7 ページ・mermaid F3〜F10。cleanup と BackgroundTasks の順序の設計書の誤りを実装に合わせて直した。事実確認は P14-26）（2026-12-25 完了）
  - 内容: `contributing/architecture/`: 設計原則、レイヤ対応（uvicorn・Starlette・Pydantic・FastAPI → 各パッケージ）、リクエストの流れ、Build で何を解決するか、DI の解決とスコープ・cleanup、`schema/` の検証とエラー文言、OpenAPI の生成、goroutine の方針。`docs/design/architecture.md`・`layout.md` を要約してリンクする。
  - DoD: 図（mermaid）を含む。要約が設計書と食い違わない（レビュー）。
- [x] **P14-22** テスト・互換性・ベンチマークのガイド — deps: P14-19, P13-01, P13-03 — agent: `docs`（2026-12-25 完了。contributing/testing 4 ページ。事実確認は P14-26 の横断レビュー）（2026-12-25 完了）
  - 内容: `contributing/testing/`: テスト先行の方針、`examples/` のテスト、`compat/`（`scenario.json`・`gen.py`・golden の作り方と更新、印 `skip`・`unordered_paths`・`known_openapi_diffs` を使う規則）、実物の FastAPI との比較（`make compat`・`make compat-ref`）、fuzz、`testing/synctest`、`-race`、ベンチマークの取り方（`make bench`）と `docs/benchmarks.md`、互換性ポリシー（CLAUDE.md §10）と非互換の記録方法。
  - DoD: 手順が実際のコマンドと一致する（レビュー）。
- [x] **P14-23** 機能の追加・ドキュメントの書き方・リリース — deps: P14-19, P13-07, P14-25, P14-34 — agent: `docs`（2026-12-25 完了。adding 7 ページ・release・writing-docs の追記。手順は `make generate`。事実確認は P14-26）（2026-12-25 完了）
  - 内容: `contributing/adding/`: 公開 API の追加（`core/` に書く → `api.txt` → `go generate` → `facadegen -check`）、標準ミドルウェアの追加、セキュリティスキームの追加、`schema` の型の追加、struct タグの追加、決定ログ（ADR）の書き方、互換性の判断（再現するか・非互換にするか）。`contributing/writing-docs`（P14-03 の規約を参照。ページの追加手順、example の取り込み、`docscheck`）、`contributing/release`（CHANGELOG、タグ、pkg.go.dev、バージョンの方針）。
  - DoD: 手順が実際のコマンドと一致する（レビュー）。
- [x] **P14-24** AI 支援開発とハーネス — deps: P14-19 — agent: `docs`（2026-12-25 完了。ai-development.md。事実確認は P14-26 の横断レビュー。OQ-7 は Q-18）（2026-12-25 完了）
  - 内容: `contributing/ai-development.md`（FastAPI の `ai-development.md` に当たる）。このプロジェクトがサブエージェント（設計・実装・テスト・レビュー・ドキュメント）で開発されていること、`CLAUDE.md`・`PLAN.md`・`docs/plan/` の役割、外部のコントリビューターが AI を使うときの期待（テスト先行、参照実装の確認、レビューの必須、生成物の責任）、ハーネスの概要（`CLAUDE.md` §15・§16 と `docs/harness/` の要約）。
  - DoD: 内部の運用規則と矛盾しない（レビュー）。
- [x] **P14-25** ルート直下の公開ファイルと GitHub のテンプレート — deps: P14-19, P14-04, P14-34 — agent: `docs`（2026-12-25 完了。README（quickstart を docsmacro で埋め込み）・CONTRIBUTING・SECURITY・CODE_OF_CONDUCT（Contributor Covenant 3.0）・CHANGELOG・NOTICE（英語化）・Issue フォーム・PR テンプレート。Q-18 は暫定）（2026-12-25 完了）
  - 内容: `README.md`（概要、特徴、Quick Start、ドキュメントへのリンク、ステータスと互換性、ライセンス）、`CONTRIBUTING.md`（サイトの該当章へ誘導）、`CODE_OF_CONDUCT.md`、`SECURITY.md`（連絡先は書かない。報告は GitHub の private vulnerability reporting（Security Advisories）で受ける。対応方針とサポート対象のバージョンを書く）、`CHANGELOG.md`（Keep a Changelog 形式）、`.github/ISSUE_TEMPLATE/`・`PULL_REQUEST_TEMPLATE.md`（テスト・互換性・ドキュメントのチェックボックス）。`NOTICE` と `LICENSE` を確認する。
  - DoD: README の例が動く（P14-27）。レビュー済み。連絡先（メールなど）は書かない（D-075）。リポジトリの設定で private vulnerability reporting を有効にする必要がある（P14-28 で確認し、ユーザーに有効化を依頼する）。

## 品質・公開

- [x] **P14-26** 全ページの横断レビュー — deps: P14-04〜P14-25 — agent: `main`（2026-12-25 完了。独立レビュー 3 本（contributing: approve、about/compat/migration/ルートの公開ファイル・deployment/cli/reference/graphql/grpc/how-to: request_changes）の major 2（413 の形式、gRPC-Web の記述）・minor・nit を全件修正。`stub: true` の残りは translations.md（P14-29）のみ）
  - 内容: オーケストレータが独立した `fa-reviewer`（Sonnet）を複数立てて分担させる（`agent: main`）。全ページを、最終の公開 API・godoc・`docs/compat.md`・`examples/` と照合する。API 名・シグネチャ・既定値・出力が一致するか、用語集の統一、ページ間の重複と矛盾、リンク、互換マトリクスの全行の網羅、「FastAPI との違い」欄の抜け、セキュリティ上の記述（秘密の扱い、比較、既定の制限）。初学者として Quick Start から通読して詰まる箇所を挙げる。
  - DoD: blocker・major が 0 になるまで修正（`docs`）→ 再レビューを回している。
- [x] **P14-27** サンプルと手順の実行検証 — deps: P14-04, P14-20, P14-25 — agent: `test`（2026-12-25 完了。`scripts/docs-smoke`（13 手順。ローカルの replace で Quick Start・First Steps・setup の手順・examples を検証）、`make docs-smoke`、`docs.yml` の `docs-smoke`・`docs-smoke-published`（手動のみ）。不具合 0。公開後に `docs-smoke-published` を実行する）
  - 内容: 新しい空のディレクトリで Quick Start・README・`contributing/setup` の手順を実行して動作を確認する（`go mod init`・`go get`・`go run`・`curl`・`make` のターゲット）。`docs-smoke` の CI ジョブとして自動化する（ネットワークが要る部分は分ける）。全ページが取り込む `examples/` のテストが通ることを確認する。
  - DoD: CI で動く。失敗したら docs か実装の不具合として報告する。
- [ ] **P14-28** サイトの公開 — deps: P14-26, P14-27 — agent: `main`
  - 内容: GitHub Pages のデプロイを有効にし、公開 URL・検索・リンク・pkg.go.dev との整合を確認する。README とサイトの相互リンク。公開 URL は GitHub Pages の既定（`https://<owner>.github.io/<repo>/`）で、カスタムドメインは使わない（D-075）。公開操作（Pages の有効化、private vulnerability reporting の有効化）はリポジトリの設定の変更なので、**ユーザーに確認してから**行う。**前提: リポジトリが public であること**（GitHub Pages と private vulnerability reporting と内部文書への blob URL のリンクが成立する条件。ユーザーに確認する）。手順: Pages の source を GitHub Actions に変更（ユーザーに依頼）、`docs.yml` の `&& false` を外す、`docscheck -release`。P13-08（v0.1.0）より前に済ませる。
  - DoD: サイトが公開されている。
- [ ] **P14-29** 日本語版 — deps: P14-28 — agent: `docs`
  - 内容: `site/docs/ja/` に全ページを日本語で翻訳する（D-072: 英語が主、日本語を追加）。用語集（P14-03）の日本語訳に従い、コードは同一（取り込み元も同じ）。nav・言語切り替えを有効にし、`docscheck` が翻訳の欠落と古い版（英語版が更新されたのに日本語版が古いページ）を検出する。翻訳の手順をコントリビューター向けに書く（FastAPI の `translations.md` が手本）。
  - DoD: 全ページに日本語版があるか、欠落が一覧になっている（欠落は英語版にフォールバックして表示する）。レビュー済み。v0.1.0（P13-08）の公開は英語版だけで足りる（日本語版は公開後に続けてよい）。
- [ ] **P14-33** mkdocs-material から Zensical への移行の評価 — deps: P14-28 — agent: `design`
  - 内容: mkdocs-material は 2027-05-05 に保守が終わる（公式のアナウンス）。Zensical へ移行する費用と時期を評価し、**2027-05-05 より前**に移行の計画（または移行しない理由）を決定ログに記録する。`docs/design/public-docs.md` §3.8 の「Zensical 互換の制約」（プラグインは search のみ、取り込みと多言語は Go の前処理）に沿って作ってあるので、変更は設定とテーマが中心の見込み。
  - DoD: 評価と決定が決定ログにある。

## 他のフェーズへの依頼（`docs/design/public-docs.md` §8.1 から。各タスクの着手時にオーケストレータが依頼文へ入れる）
- [x] **P14-34** README の埋め込みと公開文書の検査（C18・C19・C20） — deps: P14-19 — agent: `impl`（2026-12-25 完了。`docsmacro readme`・C18〜C20・テスト・fuzz。公開ページに違反 0。NOTICE の 3 件は P14-25 で解消）（2026-12-25 完了）
  - 内容: `docs/design/contributing-docs.md` §9.2・§10 に従い、`docsmacro readme [-check]`（README の begin/end マーカーの間に `examples/quickstart` の区間を埋め込む）、docscheck C18（README の区間が example の展開結果と一致）、C19（公開ページとルートの公開ファイルに内部 ID・設計書の記号・運用の用語がない）、C20（ページに書かれた `make <target>` が `Makefile` にある）を実装する。それぞれ正常・異常のテスト。`make docs-check` に含める。`writing-docs.md` に C19 の規則を足す。
  - DoD: 3 つの検査と `docsmacro readme` にテストがある。現状の `site/docs/en/` で 0 エラー。

公開ドキュメントが取り込む example を、機能のタスクが作る（付録 A の Depends 列が正）。
- P4-06: `separate-openapi-schemas`。P6-06: `security-oauth2-scopes`・`authentication-error-status-code`。P7-12: `static-files`・`templates`・`using-request-directly`・`wsgi`・`custom-request-and-route`・`frontend`・`settings`。P9-06: `websockets`・`testing-websockets`。P12-01: `opentelemetry`。P11-01: gRPC の標準モードとコードファーストの example の割り当て。P5-09: `additional-status-codes`・`response-directly`。P12-05 は `impl→docs` にして `examples/testing`・`debugging`・`async-tests` を作る（文章は P14-09・P14-11）。
- P13-01: `docs/benchmarks.md` の結果の表を言語に依存しない区間（`<!--docs:start results-->`）にして公開サイトが取り込めるようにする。
- `examples/events`→`lifespan`、`testing-events`→`testing-lifespan` に改名する（任意）。
