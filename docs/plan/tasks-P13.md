# P13 品質・性能・リリース（M8）

索引は [`PLAN.md`](../../PLAN.md)。書式と運用ルールは `CLAUDE.md` §13。このファイルはオーケストレータだけが編集する。

- [ ] **P13-01** 比較ベンチマーク — deps: M3 — agent: `test`
  - 内容: FastAPI + uvicorn と比べる。シナリオは hello、パス / クエリの検証、ネストした body、DI 3 段、JSONL、静的ファイル。計測には oha / wrk を使う。
  - DoD: 結果と再現手順を `docs/benchmarks.md` に公開している。
- [ ] **P13-02** プロファイリングと最適化 — deps: P13-01 — agent: `impl`
  - 内容: allocation の削減、デコーダの単一パス化、バッファのプール化、ルートマッチの高速化。
  - DoD: 目標（Q-05）を達成するか、達成できない理由を記録している。
- [ ] **P13-03** fuzz テストの拡充 — deps: P9-01, P5-04 — agent: `test`
  - 内容: ルーティング、multipart、JSON、WebSocket フレーム、Range、Cookie、GraphQL、protobuf。
  - DoD: CI で短時間の fuzz を回している。
- [ ] **P13-04** 互換マトリクスの完成 — deps: P12-* — agent: `docs`
  - 内容: `docs/compat.md` で全ページの状態を確定させる。
  - DoD: 全ページが「互換」「代替」「非対応（理由付き）」のいずれかになっている。
- [-] **P13-05** ユーザードキュメント — deps: P13-04 — agent: `docs`（取りやめ: P14（公開ドキュメント）に統合）
  - 内容: README、`docs/` のユーザーガイド、godoc の Example 関数。
  - DoD: 公開 API のすべてに godoc がある。
- [ ] **P13-06** examples の完成 — deps: P13-04 — agent: `impl`
  - 内容: チュートリアル各ページのサンプルと、総合サンプル（todo + DB、チャット（WebSocket）、GraphQL + gRPC）。
  - DoD: 全サンプルのテストが通る。
- [ ] **P13-07** API レビューと安定化 — deps: P13-05 — agent: `design`
  - 内容: 公開 API を見直し（命名、オプション、エラー型）、破壊的変更をまとめて行う。
  - DoD: 決定ログに記録している。
- [ ] **P13-08** v0.1.0 リリース — deps: P13-07, P14-28 — agent: `main`
  - 内容: CHANGELOG を書き、タグを打ち、pkg.go.dev での表示を確認する。
  - DoD: リリースを公開している。
