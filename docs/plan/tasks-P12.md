# P12 オブザーバビリティ・CLI・DX（M7）

索引は [`PLAN.md`](../../PLAN.md)。書式と運用ルールは `CLAUDE.md` §13。このファイルはオーケストレータだけが編集する。

- [x] **P12-01** telemetry — deps: P5-07, P9-05 — agent: `impl`（2026-12-24 完了。telemetry（core の Instrumentation と telemetry パッケージ、otel v1.46.0）。レビュー済み（major は compat.md への記録のみ。解消））
  - 内容:
    - コアには `Instrumentation` インタフェースだけを置く（依存ゼロ）。
    - `telemetry` パッケージで OTel を実装する。
      - server span: 名前は `"{METHOD} {http.route}"`、属性、URL クエリの機密値を伏せる。
      - operation span: dependencies、endpoint、serialization、background_task。
      - メトリクス: duration のヒストグラム、active requests。
      - ログ: validation.failed、exception。
    - 環境変数 `FASTAPI_OTEL_AUTO_CONFIGURE` による自動設定、exclude、`GetTelemetryData`。
  - DoD: advanced/opentelemetry 相当が通る（in-memory exporter で検証する）。
- [ ] **P12-02** `cmd/fastapi-go` — deps: P8-11, P4-05 — agent: `impl`
  - 内容:
    - サブコマンド: `dev`（リロード、debug、127.0.0.1）、`run`、`openapi`（エクスポート）、`proto`、`sdl`、`new`（雛形生成）。
    - アプリ側には、隠しフラグでエクスポートする仕組みを用意する。
  - DoD: 各サブコマンドの e2e テストが通る。fastapi-cli の対応表を docs に書いている。
- [x] **P12-03** `fastapi-go vet` アナライザ — deps: P2-05 — agent: `impl`（2026-12-24 完了。cmd/fastapi-go-vet（別モジュール。D-093）。pb の規則は暫定（P11 で見直す）。Makefile の vet-module と CI に組み込み）
  - 内容: go/analysis を使う。タグの typo、path パラメータの不一致、制約タグの型不整合、`pb` タグの欠落を検出する。
  - DoD: analysistest が通る。
- [x] **P12-04** debug モードの開発体験 — deps: P2-09 — agent: `impl`（2026-12-24 完了。debug ルート一覧・ビルド失敗ページ（トレースバックは P2-09 で実装済み））
  - 内容: トレースバックページ、起動時のルート一覧表示、定義エラーの読みやすい整形。
  - DoD: 目視確認と golden で確認する。
- [ ] **P12-05** debugging と testing のドキュメント — deps: P2-13 — agent: `docs`
  - 内容: tutorial/debugging と testing、advanced/async-tests の Go 版ガイドを書く（Delve の使い方など）。
  - DoD: ドキュメントを公開している。
- [ ] **P12-06** SQL データベースのガイド — deps: P3-05 — agent: `impl→docs`
  - 内容: tutorial/sql-databases 相当。database/sql と lifespan / yield 依存を組み合わせる。examples 側に独立した go.mod を置く。
  - DoD: サンプルとテストがある。
