# PLAN.md — FastAPI Go 開発計画・タスク管理

本ファイルで計画・タスク・進捗・設計判断を管理する。運用ルールは `CLAUDE.md` §13 を参照。

- 状態マーカー: `[ ]` 未着手 / `[~]` 着手中 / `[x]` 完了 / `[!]` ブロック中 / `[-]` 取りやめ
- 各タスクの書式: **ID** タイトル — `deps:` 依存タスク — `agent:` 担当区分。続く行に内容と DoD（完了条件）、ref（参照箇所）を書く。
- 最終更新: 2026-12-24（P3-09・P7-06・P7-05・P1-15・P5-10・P1-22・P5-06・P1-19・P1-20・P5-09・P1-21・P6-06・P4-03・P4-06・P2-27・P2-28・P2-17・P8-09・P8-10・P9-03・P14-02・P14-30・P14-31・P14-03・P14-04・P14-05・P4-07・P14-06・P9-05・P7-08・P7-12・P14-07・P14-08・P7-13・P12-04・P9-06・P4-08・P14-32・P12-03・P8-11・P11-12・P8-12・P1-23・P12-01・P11-03・P9-07・P10-02・P14-12・P14-10・P10-03・P13-03・P10-12・P14-11・P10-11・P13-09・P11-11・P10-04・P10-05・P11-02・P11-07・P10-08・P10-06・P10-07・P11-04・P11-05・P10-09・P11-06・P11-09・P12-06・P9-08・P11-08・P11-13・P12-02・P10-10・P12-07・P14-14・P14-15・P8-13・P14-13・P8-14・P14-16・P13-11・P13-10・P13-13・P13-12・P13-02 完了）

### 担当区分（`agent:`）とモデル

開発は Claude Code のサブエージェントで進める。手順は `CLAUDE.md` §15、開発ハーネスの設計は §16 を参照。

- サブエージェントは定義済みの `subagent_type`（下表）で起動する。
- Agent ツールの `model` パラメータは**渡さない**。モデルは定義ファイルでフル ID にピン留めしてあり、呼び出し時の指定はそれを上書きしてしまうため。

| agent | 役割 | モデル（ピン留め） | `subagent_type` | 標準パイプライン |
|---|---|---|---|---|
| `design` | 設計: API / アーキテクチャ、設計ドキュメント、ADR、参照実装の仕様化、互換性の判断 | Opus 5.5（`claude-opus-5-5`） | `fa-designer` | design → オーケストレータが確認して決定ログに記録 |
| `impl` | 開発・実装: テストを先に書いて実装し、godoc も書く | Sonnet 5.5（`claude-sonnet-5-5`） | `fa-implementer` | impl → review → 修正 → オーケストレータが検証 |
| `test` | テスト: 互換テスト、golden、ベンチマーク、fuzz、適合性テスト | Sonnet 5.5（`claude-sonnet-5-5`） | `fa-tester` | test → review → オーケストレータが検証 |
| `review` | レビュー: すべての `impl` / `test` 成果物と、技術的な内容を含む `docs` 成果物 | Sonnet 5.5（`claude-sonnet-5-5`） | `fa-reviewer` | 各パイプラインの中で、作成者とは別のインスタンスで実行する |
| `docs` | ドキュメント執筆: README、ユーザーガイド、`docs/compat.md`、CHANGELOG | Haiku 5.5（`claude-haiku-5-5`） | `fa-docwriter` | docs →（技術的な記述があれば）review → オーケストレータが確認 |
| `main` | オーケストレータ（メインセッション）が直接行う作業 | メインセッションのモデル（`/model` で変わる。2026-12-23 時点は Sonnet 5.5） | — | — |

- `review` は各タスクの標準パイプラインに必ず含まれる工程なので、タスクごとの `agent:` には書かない。
- `impl→docs` は、実装（Sonnet）の後にドキュメント（Haiku）を書くことを表す。
- `PLAN.md` の更新はオーケストレータだけが行う。サブエージェントは編集しない。

---

## 0. 進捗サマリ

| Phase | 名称 | Milestone | 完了 / 総数 | 状態 |
|---|---|---|---|---|
| P0 | プロジェクト基盤 | M0 | 7 / 8 | 着手中 |
| PH | 開発ハーネス（サブエージェント開発の基盤） | M0 | 8 / 13 | 着手中 |
| P1 | 基盤ライブラリ（schema / routing / internal） | M1 | 23 / 23 | 完了 |
| P2 | コア: App・Router・パラメータ・レスポンス | M1–M2 | 27 / 28 | 着手中 |
| P3 | 依存性注入 | M2 | 10 / 10 | 完了 |
| P4 | OpenAPI・ドキュメント UI | M1–M2 | 8 / 8 | 完了 |
| P5 | リクエスト / レスポンス拡張（form・file・stream・SSE） | M3 | 11 / 11 | 完了 |
| P6 | セキュリティ | M3 | 7 / 7 | 完了 |
| P7 | ミドルウェア・静的ファイル・テンプレート・lifespan | M3 | 13 / 13 | 完了 |
| P8 | uvicorn サーバ | M4 | 14 / 14 | 完了 |
| P9 | WebSocket | M3 | 8 / 8 | 完了 |
| P10 | GraphQL | M5 | 12 / 12 | 完了 |
| P11 | gRPC | M6 | 12 / 13 | 着手中 |
| P12 | オブザーバビリティ・CLI・DX | M7 | 6 / 7 | 着手中 |
| P13 | 品質・性能・リリース | M8 | 9 / 13 | 着手中 |
| P14 | 公開ドキュメント | M8 | 18 / 33 | 着手中 |
| **合計** | | | **193 / 221** | |

### 現在のフォーカス
M1（REST の最小動作）と M2 の大半は到達済みで、チュートリアル 24 ページを実物の FastAPI と比較できる状態。次の順に進める。

1. **（直近）** P7-02〜P7-04 のレビュー指摘の反映、全体検証、コミットと push。
2. **REST の残り**: P3-09（依存の並列解決）、P5-05/07/08/10（JSONL・BackgroundTasks・レスポンス操作・`[]byte`）、P6-05/06（security と OpenAPI・JWT）、P7-05/06/08（Sessions・ProxyHeaders・Frontend）、P4-06/07/08。
3. **型の穴埋め**: P1-18〜P1-21（union）、P1-22（set・date・time・EmailStr・HttpUrl）、P2-27（順序付きオブジェクトの jsonable ほか）、P1-14/15。
4. **サーバ**: P8-09（reload・proxy headers）、P8-10（supervisor）、P8-12。
5. **WebSocket**（P9-03 以降）、**GraphQL**（P10）、**gRPC**（P11）、**CLI・otel・vet**（P12）、**性能・fuzz・リリース**（P13）。
6. **確認待ちの設計判断はない**（SECURITY の連絡先とカスタムドメインは不要と確定。D-075）。リポジトリの設定変更（GitHub Pages・private vulnerability reporting の有効化）は P14-28 の前にユーザーへ依頼する。Q-11〜Q-14 と、`Opt`・OpenAPI の公開 API・`DepMaxConcurrency`・TrustedHost・HTTP/2 の既定は D-072〜D-074 で確定済み（実装は P6-07・P5-11）。

---

## 1. マイルストーン

| ID | 名称 | 完了条件（Exit Criteria） |
|---|---|---|
| M0 | 基盤整備 | 次の 4 つが揃っている。<br>・`go test ./...` と lint が CI で通る<br>・API 設計（`docs/design/api.md`）が確定している<br>・compat ハーネスの雛形が動く<br>・開発ハーネス（PH-01〜PH-07、PH-10）が稼働していて、パイロット（PH-11）を終えている |
| M1 | Hello FastAPI Go | 次の 4 点を満たす。<br>・`fastapi.Get` と path / query パラメータの検証、JSON レスポンス、422 エラーが FastAPI と一致する<br>・`/openapi.json` と `/docs` が出る<br>・`uvicorn.Run` で起動できる<br>・TestClient でテストできる |
| M2 | コア REST パリティ | 次の 2 点を満たす。<br>・body、全種類のパラメータ、DI（yield / scope / override）、例外、include_router、OpenAPI golden が一致する<br>・P2・P3・P4 のチュートリアル互換テストがすべて通る |
| M3 | REST フルパリティ | 次の機能がチュートリアル互換で動く。<br>・form / file、streaming / JSONL / SSE、background tasks<br>・security、middleware、静的ファイル、テンプレート、lifespan<br>・WebSocket |
| M4 | uvicorn パリティ | 次の項目が `docs/reference/uvicorn.md` と同等に動く。<br>・全 CLI オプション、graceful shutdown、limits、TLS / HTTP/2、ログ形式<br>・workers、reload |
| M5 | GraphQL 標準搭載 | 次の機能が REST と同じ DI と検証で動く。<br>・コードファーストのスキーマ、並列実行、DataLoader<br>・subscriptions、GraphiQL |
| M6 | gRPC 標準搭載 | 次の 5 点を満たす。<br>・標準サービスを同一ポートで配信できる<br>・コードファーストのサービスを定義できる<br>・reflection と health サービスがある<br>・status へのマッピングが動く<br>・統一ハンドラのサンプルがある |
| M7 | オブザーバビリティと DX | 次の 3 つが揃っている。<br>・OpenTelemetry 統合<br>・`fastapi-go` CLI（dev / run / openapi / proto / sdl / new）<br>・vet アナライザ |
| M8 | v0.1.0 リリース | 次の 4 点を満たす。<br>・ベンチマークを公開している<br>・fuzz テストがある<br>・互換マトリクスと examples が揃っている<br>・公開ドキュメント（P14: 利用者向けとコントリビューター向け）が公開されている<br>・タグを打っている |

依存関係の大枠は次のとおり。

```
PH-01/02 → P0-01/02 → PH-03〜07 → PH-11（パイロット）→ 以降の全タスクはハーネス経由
P0 → P1 → P2 ─┬→ P3 ─┬→ P5 → P6
               ├→ P4 ─┘    ├→ P7
               └→ P8(最小は P2-14 で先行)   P9(P1-*, P2, P3)
P3/P4/P9 → P10, P11 → P12 → P13
P14: 基盤（P14-01〜03）の後、各機能と互換テストの完了に合わせて章ごとに並行して書く → 横断レビュー（P14-26）→ 公開（P14-28）→ P13-08
```

---

## 2. タスク一覧

| Phase | 名称 | ファイル |
|---|---|---|
| P0 | プロジェクト基盤（M0） | [`docs/plan/tasks-P0.md`](docs/plan/tasks-P0.md) |
| PH | 開発ハーネス（M0） | [`docs/plan/tasks-PH.md`](docs/plan/tasks-PH.md) |
| P1 | 基盤ライブラリ（M1） | [`docs/plan/tasks-P1.md`](docs/plan/tasks-P1.md) |
| P2 | コア: App・Router・パラメータ・レスポンス（M1–M2） | [`docs/plan/tasks-P2.md`](docs/plan/tasks-P2.md) |
| P3 | 依存性注入（M2） | [`docs/plan/tasks-P3.md`](docs/plan/tasks-P3.md) |
| P4 | OpenAPI・ドキュメント UI（M1–M2） | [`docs/plan/tasks-P4.md`](docs/plan/tasks-P4.md) |
| P5 | リクエスト / レスポンス拡張（M3） | [`docs/plan/tasks-P5.md`](docs/plan/tasks-P5.md) |
| P6 | セキュリティ（M3） | [`docs/plan/tasks-P6.md`](docs/plan/tasks-P6.md) |
| P7 | ミドルウェア・静的ファイル・テンプレート・lifespan（M3） | [`docs/plan/tasks-P7.md`](docs/plan/tasks-P7.md) |
| P8 | uvicorn サーバ（M4） | [`docs/plan/tasks-P8.md`](docs/plan/tasks-P8.md) |
| P9 | WebSocket（M3） | [`docs/plan/tasks-P9.md`](docs/plan/tasks-P9.md) |
| P10 | GraphQL（M5） | [`docs/plan/tasks-P10.md`](docs/plan/tasks-P10.md) |
| P11 | gRPC（M6） | [`docs/plan/tasks-P11.md`](docs/plan/tasks-P11.md) |
| P12 | オブザーバビリティ・CLI・DX（M7） | [`docs/plan/tasks-P12.md`](docs/plan/tasks-P12.md) |
| P13 | 品質・性能・リリース（M8） | [`docs/plan/tasks-P13.md`](docs/plan/tasks-P13.md) |
| P14 | 公開ドキュメント: 利用者向け・コントリビューター向け（M8） | [`docs/plan/tasks-P14.md`](docs/plan/tasks-P14.md) |

---

## 3. 決定ログ（Decision Log）

[`docs/plan/decisions.md`](docs/plan/decisions.md)（D-001 から。追記専用）

---

## 4. Open Questions / Risks

[`docs/plan/risks.md`](docs/plan/risks.md)
