# コントリビューター向け文書の設計（P14-19）

- 状態: 設計（P14-19、2026-12-25）。決定ログへの追記案は §12、ユーザーの確認が要る事項は §13（Open Questions）。
- 対象: 公開サイトの `contributing/` の章（28 ページ）、ルート直下の公開ファイル（`README.md`・`CONTRIBUTING.md`・`CODE_OF_CONDUCT.md`・`SECURITY.md`・`CHANGELOG.md`・`NOTICE`）、`.github/` の Issue と PR のテンプレート、内部文書を公開ページでどこまで扱うか。
- 前提（確定済み。本書では変えない）: D-071（内部文書は複製せず要約とリンク、事実は `api.md`・`compat.md`・godoc・`examples/` に限る）、D-072（公開サイトは英語が主、日本語を追加、mkdocs-material、GitHub Pages）、D-075（カスタムドメインなし。`SECURITY.md` と `CODE_OF_CONDUCT.md` に連絡先（メール等）を書かず、脆弱性は GitHub の private vulnerability reporting で受ける）、D-077〜D-082（`public-docs.md` の構成・取り込み・執筆規約・公開範囲・フッター・リポジトリが public であること）、D-084（検証の階層）、D-109（v0.x の互換性方針）、D-110（性能の倍率を書かない）、D-114（リファレンスの索引は godoc から生成）。
- 本書は [`public-docs.md`](public-docs.md) §7 と付録 A.10 を詳細化する。`public-docs.md` の規則（§1.2 のページ方針、§4 の取り込み、§5 の検査、§6 の執筆規約）はそのまま適用し、ここでは繰り返さない。
- いつ読むか: P14-20〜P14-25 の執筆、P14-34（§11.2 の新しいタスク）の実装、P14-26 の横断レビュー、P14-28 の公開前の確認、P14-29 で `contributing/` を訳すとき。
- 根拠に使った一次資料（2026-12-25 に確認）:
  - リポジトリ: `Makefile`（全ターゲットと `##` の説明）、`.github/workflows/ci.yml`・`docs.yml`・`autobahn.yml`、`.golangci.yml`（depguard の規則）、`go.mod`、`docs/release.md`、`CHANGELOG.md`、`README.md`、`NOTICE`、`LICENSE`、`scripts/verify-quick`・`scripts/fuzz-short`、`compat/doc.go`、`tools/bench/README.md`、`site/mkdocs.yml`（nav、mermaid の custom fence）、`site/docs/en/contributing/**`（現状）、`site/docs/en/index.md`、`.claude/agents/*.md`・`.claude/settings.json`。
  - FastAPI: `.ref/fastapi/docs/en/docs/contributing.md`（現行版は外部ページへのリンクだけ）、`management.md`・`help-fastapi.md`・`ai-development.md`・`translations.md`、`.ref/fastapi/.github/ISSUE_TEMPLATE/`・`DISCUSSION_TEMPLATE/`。外部の手引き（tiangolo.com の Contributing。AI と自動化された貢献の扱い、機能は Discussion から始める、非メンバーは依存のファイルを変えない）。
  - Contributor Covenant: 3.0 の本文（節の構成、`[NOTE: describe your means of reporting here.]`、CC BY-SA 4.0）、2.1 の本文（`[INSERT CONTACT METHOD]`）。公式サイトの「Latest Version」は 3.0 を指す。
  - GitHub Docs: private vulnerability reporting の設定（public のリポジトリの所有者が Settings → Advanced Security で有効化。`.github/VULNERABILITY_REPORT.yml` で報告フォームを変えられる）、reported content（メンテナへの報告）の設定（**組織が所有する public のリポジトリだけ**で使える）。

---

## 0. 結論

1. **ページは付録 A.10 の 28 ページのまま**（パス・H1・nav の順を変えない）。stub の 25 ページは本文を書き、執筆済みの `writing-docs.md`（P14-03）は再利用して足りない節だけ追記し、`translations.md` は P14-29 が書く（§3.1）。
2. **公開範囲**: `CLAUDE.md` と `docs/design/*` は英語で要約してリンク、`docs/harness/*` は `ai-development.md` の 1 ページに要約してリンク、`PLAN.md` と `docs/plan/decisions.md` は**リンクだけ**（ロードマップと決定ログ）、`docs/plan/` のそれ以外（タスク・リスク・backlog）はリンクしない（§2.2）。
3. **公開ページに内部の ID と運用の用語を書かない**（`D-xxx`・`P13-10`・`PH-12`・`Q-17`・`R-12`、オーケストレータ・ウェーブ・T1〜T3・R0〜R2）。新しい検査 C19 で機械的に止める（§2.3、§10）。
4. **外部のコントリビューターは `PLAN.md`・`docs/plan/**` を編集しない。** 日本語の内部文書（`docs/compat.md`・`docs/design/*`）への記録が要る変更は、PR に英語で説明を書けばメンテナが記録する（§2.5）。
5. **ルートの公開ファイルは英語。** README は手書きにし、Go のコードは `examples/quickstart` から `docsmacro readme` で埋め込む（`public-docs.md` §4.6 の「index.md から生成」案を置き換え、C18 を再定義する。§9.2、§10）。`CONTRIBUTING.md` はサイトへの短い入口にする。
6. **脆弱性は private vulnerability reporting だけで受ける**（D-075）。行動規範は **Contributor Covenant 3.0** を推奨する（要確認）。報告の窓口は GitHub の手段に限るが、個人アカウントのリポジトリでは「メンテナへの非公開の報告」機能が使えないことを明記し、確認を求める（§9.4、§13 の OQ-1・OQ-2）。
7. **Issue は YAML のフォーム 4 種**（不具合、FastAPI との違い、機能の提案、ドキュメント）と `config.yml`（空の Issue を禁止し、脆弱性は private reporting へ誘導）。**PR テンプレート**はテスト・互換性・公開 API・ドキュメント・CHANGELOG・依存・ライセンス・AI 利用の確認項目を持つ（§9.8、§9.9）。
8. **新しいタスク P14-34（impl）**: `docsmacro readme`（マーカー方式）と C18、内部 ID の検査 C19、`make` のターゲットの存在の検査 C20（§10、§11.2）。

---

## 1. 読者・目標・範囲

### 1.1 読者

| 読者 | 典型的な作業 | 主に読むページ |
|---|---|---|
| はじめてのコントリビューター | 誤字の修正、小さな不具合の修正、FastAPI との違いの報告 | `contributing/index.md`、`setup.md`、`workflow.md`、ルートの `CONTRIBUTING.md` |
| 機能を足すコントリビューター | 新しいタグ・ミドルウェア・セキュリティスキーム・公開 API の追加、互換性の修正 | `repository-layout.md`、`architecture/*`、`testing/*`、`adding/*` |
| AI を使うコントリビューター | Claude Code などで変更を作る | `ai-development.md`（と上の各ページ） |
| メンテナ・本プロジェクトのサブエージェント | 内部文書（`CLAUDE.md`・`docs/design/*`）が正。公開ページは読まない前提 | — |

### 1.2 目標と非目標

- 目標:
  1. clone から `make verify` が通る状態まで、公開ページだけで迷わずに進める（P14-27 が実行して確かめる）。
  2. 規則の**理由**（FastAPI と観測可能な挙動を揃える、標準ライブラリだけ、起動時にすべてを解決）が伝わり、レビューで差し戻される理由が事前に分かる。
  3. 内部文書（日本語）の正を 1 か所に保ったまま、英語の読者に要点を渡す（D-081）。
- 非目標:
  - 内部の設計書の翻訳。英語のページは要約で、細部は原文（日本語）にリンクする。
  - ハーネスの内部仕様（フックの入出力、レポートの JSON の検証）の解説。外部のコントリビューターに要るのは「何が守られているか」と「何を期待されるか」だけである。
  - 大規模なコミュニティ運営（チーム、Experts、翻訳コーディネータ）。v0.1.0 時点の規模に合わせる（`public-docs.md` §1.4 の `fastapi-people.md` を作らない判断と同じ）。

### 1.3 FastAPI の対応ページとの関係

| FastAPI | 本プロジェクト | 扱い |
|---|---|---|
| `contributing.md`（現行版は外部の手引きへのリンクだけ） | `contributing/index.md` と章全体 | 置換。手引きの中身（議論を先に、依存のファイルの扱い、AI の扱い、テストは docs の例を実行する）は本書の各ページに取り込む |
| `management.md`（Owner、Team） | `contributing/index.md` の「How the project is run」節 | メンテナ、決定の記録、ロードマップ、AI 支援の開発の要点とリンク |
| `help-fastapi.md` | `about/help.md`（P14-18） | 利用者向けの「質問・報告の窓口」の正は `about/help.md`。`contributing/index.md` はそこへリンクし、窓口を重ねて書かない |
| `translations.md` | `contributing/translations.md`（P14-29） | 本書の対象外（§3.1） |
| `ai-development.md`（AI エージェントに FastAPI アプリを書かせる話） | `contributing/ai-development.md` | 目的が違う（`public-docs.md` §1.4）。本プロジェクトの開発体制と、AI を使うコントリビューターへの期待を書く（§8） |

---

## 2. 公開範囲と内部文書との関係

### 2.1 原則

- D-081 のとおり、内部文書は公開サイトに複製・レンダリングせず、**英語の要約と GitHub の blob URL（`main`）へのリンク**にする。リンク文字列の後に `(Japanese)` を付ける（`public-docs.md` §6.6）。
- リポジトリは public になる（D-082）。追跡しているファイルはすべて GitHub で読める。本節が決めるのは「サイトがどこまで要約し、どこへ導くか」であり、ファイルを隠すことではない。
- 要約の粒度: コントリビューターが**行動を決めるのに要る規則**（何を、どの順で、なぜ）までを英語にする。根拠の詳細・却下した案・経緯・実測値の表は原文に任せる。

### 2.2 文書ごとの扱い

「要約」= 公開ページに英語の要約を書いて原文にリンク、「リンク」= 要約せずにリンクだけ、「なし」= 公開ページからリンクしない。

| 内部文書 | 扱い | 公開ページ | 備考 |
|---|---|---|---|
| `CLAUDE.md` §2（参照実装） | 要約 | `setup.md`（`make ref`）、`testing/compat.md` | 版と commit の表は `Makefile` の固定値と同じ |
| `CLAUDE.md` §3・§7 | 要約 | `architecture/index.md`、`architecture/concurrency.md` | |
| `CLAUDE.md` §10 | 要約 | `testing/index.md`、`testing/compat.md`、`adding/decisions.md` | 厳密に一致させる項目の一覧は英語で全部書く |
| `CLAUDE.md` §11・§12 | 要約 | `setup.md`、`workflow.md`、`dependency-policy.md`、`coding-style.md` | |
| `CLAUDE.md` §13・§14 | 要約 | `adding/decisions.md`、`adding/public-api.md` | 「`PLAN.md` はメンテナだけが編集する」を外部向けに言い換える（§2.5） |
| `CLAUDE.md` §15・§16 | 要約 | `ai-development.md` | モデルの版を公開ページに固定で書かない（§8.4） |
| `docs/README.md` | なし | — | エージェント向けの索引 |
| `docs/design/architecture.md`・`layout.md` | 要約（図を描き直す） | `repository-layout.md`、`architecture/*` | |
| `docs/design/api.md` | 要約（§4・§5・§8.3・§8.4・§9・§14・§15） | `architecture/*`、`adding/*`、`release.md` | 利用者向けページの根拠にはしない（`public-docs.md` §7） |
| `docs/design/graphql.md`・`grpc.md`・`union.md`・`schema-naming.md`・`telemetry.md`・`cli.md`・`vet.md` | リンク | `architecture/*`、`adding/*` の該当箇所 | |
| `docs/design/api-review.md` | なし | — | 命名規則の正は `api.md` §14。経緯の文書なのでリンクしない |
| `docs/design/doc-structure.md` | なし | — | 内部文書の構造（エージェント向け） |
| `docs/design/public-docs.md` | リンク | `writing-docs.md`（既存） | 付録 A にページの行を足す手順のため |
| `docs/design/contributing-docs.md`（本書） | なし | — | 公開ページの設計で、読者には要らない |
| `docs/compat.md` | 要約 | `compatibility/*`（P14-18）、`testing/compat.md`（記録の方法） | |
| `docs/reference/*.md` | リンク | `testing/compat.md`、`architecture/schema-and-validation.md`、`adding/schema-type.md` | 調査ノート（日本語） |
| `docs/benchmarks.md` | 要約（手順）と取り込み（結果の区間） | `testing/benchmarks.md`、`about/benchmarks.md` | 倍率を本文に書かない（D-110） |
| `docs/conformance.md`・`conformance-websocket.md` | リンク | `testing/index.md` | |
| `docs/release.md` | 要約 | `release.md` | タグを打つのはメンテナだけ |
| `docs/harness/orchestration.md`・`design.md` | 要約（1 ページ） | `ai-development.md` | §8.1 の範囲だけ |
| `PLAN.md` | リンク | `contributing/index.md`、`about/history-design-future.md`（P14-18） | 進捗の数字・フェーズ名を写さない |
| `docs/plan/decisions.md` | リンク | `adding/decisions.md`、`contributing/index.md` | 個々の決定の ID を書かない |
| `docs/plan/tasks-*.md`・`risks.md`・`backlog.md` | なし | — | `PLAN.md` から辿れる。公開ページで個別に案内しない |
| `.claude/agents/*.md`・`.claude/settings.json` | 要約（存在・役割・安全上の注意だけ） | `ai-development.md` | 内容を写さない |
| `tools/harness`・`scripts/harness` | 要約（役割だけ） | `ai-development.md`、`setup.md`（`make verify` が `plan lint` を呼ぶため） | |
| `.harness/`・`.ref/` | `.ref/` は `setup.md` で説明、`.harness/` はなし | | どちらも gitignore 済み |
| `NOTICE`・`LICENSE` | `about/license.md`（P14-18） | | §9.7 |

### 2.3 内部の ID と運用の用語を書かない

公開ページ（`site/docs/**`）と、ルートの公開ファイルのうち利用者が読むもの（`README.md`・`CONTRIBUTING.md`・`SECURITY.md`・`CODE_OF_CONDUCT.md`・`CHANGELOG.md` の公開区間）に、次を書かない。

| 対象 | 例 | 理由 | 検査 |
|---|---|---|---|
| 決定・タスク・質問・リスクの ID | `D-109`、`P13-10`、`PH-12`、`Q-17`、`R-12` | 英語の読者には意味が無く、原文（日本語）を読まないと辿れない。ID は内部で付け替えないが、公開ページに固定すると決定の撤回や置き換え（D-xxx の追記）に追従できない | C19（§10） |
| 設計書の中の判断の記号 | `L-5`、`G-4`、`RPC-3`、`AR-1`、`U-1`、`R-1`〜`R-12`（命名規則）、`C-1` | 同上 | C19 は数字付きの 2〜3 文字の記号を対象にする（§10） |
| 運用の用語 | orchestrator、wave、T1/T2/T3、R0/R1/R2、brief、harness-report | ハーネスの内部の概念。外部の手順と混同する | レビュー（C19 は `T[123]`・`R[012]` を語として検出する） |
| 内部の節番号だけによる参照 | 「see CLAUDE.md §12」 | 節番号は日本語の原文の中の位置。リンクにすれば足りる | レビュー。書くときは「[section 12 of CLAUDE.md](…/CLAUDE.md) (Japanese)」の形にする |

- 例外: 付録 A の `Facts` 列・`docs/compat.md` の備考・本書などの内部文書。公開ページの HTML コメント（`<!-- … -->`）の中も対象外にする（執筆者の覚え書きに ID を書いてよい）。
- 書き方: 決定の内容を英語で書き、根拠として決定ログ全体にリンクする（「Decisions are recorded in the [decision log](…/docs/plan/decisions.md) (Japanese).」）。個々の決定へのアンカーは張らない。

### 2.4 言語

| 対象 | 言語 | 根拠 |
|---|---|---|
| 公開サイト `contributing/` | 英語（P14-29 で日本語版。`contributing/` も翻訳しない節には入れない） | D-072 |
| ルートの公開ファイル（README、CONTRIBUTING、CODE_OF_CONDUCT、SECURITY、CHANGELOG、NOTICE）と `.github/` のテンプレート | **英語**（日本語の README は置かない。日本語の読者は P14-29 の日本語サイトへ） | D-072 の延長。GitHub と pkg.go.dev が README を表示する。確認事項 OQ-6 |
| Issue・PR・Discussions | 英語を推奨し、日本語も受け付ける | 現在の利用者に日本語話者がいる。テンプレートの文言は英語 |
| コミットメッセージ・コード・godoc | 英語 | `CLAUDE.md` §12 |
| 内部文書（`CLAUDE.md`・`PLAN.md`・`docs/`） | 日本語のまま | `CLAUDE.md` §12 |

### 2.5 外部のコントリビューターと内部の運用の境界

内部の運用（`CLAUDE.md` §13・§15、`docs/harness/*`）は「`PLAN.md`・`docs/plan/**`・決定ログ・コミット・push はオーケストレータ（メインセッション）だけが扱う」と定めている。外部の PR に対しては次のように言い換え、公開ページ（`workflow.md`・`adding/decisions.md`・`ai-development.md`）と PR テンプレートに書く。

| ファイル | 外部の PR で | 代わりに |
|---|---|---|
| `PLAN.md`・`docs/plan/**` | 編集しない | タスクと決定はメンテナが記録する。設計上の選択は PR の「Decisions」欄に書く |
| `docs/compat.md`（日本語） | 編集しなくてよい（日本語で書けるなら歓迎） | FastAPI との違いを PR の「Compatibility notes」欄に英語で書けば、メンテナが §4 に記録する |
| `docs/design/*`（日本語） | 同上 | 設計の提案は Issue に英語で書く。採用したらメンテナが設計書に反映する |
| `site/docs/en/**`・`examples/**`・`CHANGELOG.md` | 編集する（PR の一部） | — |
| `tools/facadegen/api.txt`・生成ファイル・`surface.txt`・`site/docs/en/reference/*`（生成領域） | 公開 API を変えるなら一緒に更新する | §7.2 |
| `.claude/**`・`tools/harness/**` | 原則として変えない（ハーネスの変更は事前に Issue で相談） | メンテナの開発環境で、フックとして実行されるため（§8.3） |
| `go.mod`・`go.sum`・`site/uv.lock`・`compat/python/uv.lock` | 依存の追加は事前に Issue で相談する | 依存ポリシー（§4.5）。供給網のリスクを避ける（FastAPI の手引きと同じ考え方） |

---

## 3. ページの構成

### 3.1 ページ一覧と既存ページの扱い

`site/docs/en/contributing/` には P14-02 が作った 28 ページがある（2026-12-25 時点）。`writing-docs.md` だけが本文を持ち（P14-03。120 行）、残り 27 ページは front matter `stub: true` と H1 だけの stub である。

| ID | Path | H1（現状のまま使う） | 担当 | 現状 | 扱い |
|---|---|---|---|---|---|
| CT-01 | contributing/index.md | Contributing | P14-20 | stub | 本文を書く（§4.1） |
| CT-02 | contributing/setup.md | Development Setup | P14-20 | stub | 本文を書く（§4.2） |
| CT-03 | contributing/repository-layout.md | Repository Layout | P14-20 | stub | 本文を書く（§4.3） |
| CT-04 | contributing/workflow.md | Development Workflow | P14-20 | stub | 本文を書く（§4.4） |
| CT-05 | contributing/dependency-policy.md | Dependency Policy | P14-20 | stub | 本文を書く（§4.5） |
| CT-06 | contributing/coding-style.md | Coding Style | P14-20 | stub | 本文を書く（§4.6） |
| CT-07 | contributing/architecture/index.md | Architecture | P14-21 | stub | 本文を書く（§5.1） |
| CT-08 | contributing/architecture/request-flow.md | Request Flow | P14-21 | stub | 本文を書く（§5.2） |
| CT-09 | contributing/architecture/build.md | Build and Startup | P14-21 | stub | 本文を書く（§5.3） |
| CT-10 | contributing/architecture/dependency-injection.md | Dependency Injection Internals | P14-21 | stub | 本文を書く（§5.4） |
| CT-11 | contributing/architecture/schema-and-validation.md | Schema and Validation | P14-21 | stub | 本文を書く（§5.5） |
| CT-12 | contributing/architecture/openapi.md | OpenAPI Generation | P14-21 | stub | 本文を書く（§5.6） |
| CT-13 | contributing/architecture/concurrency.md | Concurrency | P14-21 | stub | 本文を書く（§5.7） |
| CT-14 | contributing/testing/index.md | Testing | P14-22 | stub | 本文を書く（§6.1） |
| CT-15 | contributing/testing/compat.md | Compatibility Tests | P14-22 | stub | 本文を書く（§6.2） |
| CT-16 | contributing/testing/fuzz-race-synctest.md | Fuzzing, Race Detection, and synctest | P14-22 | stub | 本文を書く（§6.3） |
| CT-17 | contributing/testing/benchmarks.md | Benchmarks | P14-22 | stub | 本文を書く（§6.4） |
| CT-18 | contributing/adding/index.md | Adding Features | P14-23 | stub | 本文を書く（§7.1） |
| CT-19 | contributing/adding/public-api.md | Adding Public API | P14-23 | stub | 本文を書く（§7.2） |
| CT-20 | contributing/adding/middleware.md | Adding Middleware | P14-23 | stub | 本文を書く（§7.3） |
| CT-21 | contributing/adding/security-scheme.md | Adding a Security Scheme | P14-23 | stub | 本文を書く（§7.4） |
| CT-22 | contributing/adding/schema-type.md | Adding a Schema Type | P14-23 | stub | 本文を書く（§7.5） |
| CT-23 | contributing/adding/struct-tag.md | Adding a Struct Tag | P14-23 | stub | 本文を書く（§7.6） |
| CT-24 | contributing/adding/decisions.md | Recording Decisions | P14-23 | stub | 本文を書く（§7.7） |
| CT-25 | contributing/writing-docs.md | Writing Documentation | P14-03（追記は P14-23） | **執筆済み** | **再利用**。§7.8 の節だけを追記する。既存の節と id は変えない（日本語版のアンカーと他ページのリンクのため） |
| CT-26 | contributing/translations.md | Translations | P14-29 | stub | 本書の対象外（`public-docs.md` §2.7） |
| CT-27 | contributing/release.md | Releasing | P14-23 | stub | 本文を書く（§7.9） |
| CT-28 | contributing/ai-development.md | AI-Assisted Development | P14-24 | stub | 本文を書く（§8） |

- ページの追加・削除はしない（§1.2 の P-6 に従い、必要になったら先に付録 A を直す）。検討した追加の候補と結論:
  - 「互換性の判断」の独立ページ → `adding/decisions.md` の節にする（決定の記録と一体で読むため）。
  - 「Issue と PR の規約」の独立ページ → `workflow.md` の節にする。
  - `SUPPORT.md`（GitHub が認識する支援窓口のファイル）→ 作らない。窓口の正は `about/help.md`。
- H1 は stub のまま使う（`writing-docs.md` が他ページの H1 を参照していないので、変えても壊れないが、変える理由が無い）。

### 3.2 共通の骨格

```text
# <H1>                                         ← stub の front matter（stub: true）は消す。ほかの front matter も書かない

<1〜2 文: このページで何ができるようになるか>

## Before you start { #before-you-start }      ← 前提がある場合だけ（必要なツール、読むべきページ）
## <本文の節> { #... }                         ← §4〜§8 の目次のとおり
## Where the rules live { #where-the-rules-live }  ← 原文へのリンクの一覧（(Japanese) 付き）。要約したページにだけ置く
```

- 「Differences from FastAPI」節は置かない（付録 A.10 の `Differences` 列はすべて `—`。C06 の対象外）。FastAPI との比較が要るときは本文の `/// fastapi` admonition で書く。
- 手順は番号付きのリストとコマンドの `sh` ブロック（プロンプトの `$` なし）。出力は別の `text` ブロック（`public-docs.md` §6.4）。
- Go のコードブロックは原則として置かない（§3.3）。

### 3.3 全ページ共通の「書いてはいけないこと」

1. 内部の ID と運用の用語（§2.3。C19）。
2. 付録 A の `Facts` の出典で裏付けられない事実（`public-docs.md` §6.9 の 5）。特に、コマンド・ターゲット名・版・既定値を記憶で書かない。足りない事実は推測で補わず `followups` に報告する。
3. 性能の倍率（「N 倍速い」）。数値は `about/benchmarks.md` と `docs/benchmarks.md` にリンクするだけ（D-110、`docs/release.md` §2 の 6）。
4. 個人の連絡先（メール、SNS）。メンテナは GitHub のアカウント名（`<owner>`。go.mod の module パスと同じ）でだけ示す（D-075）。
5. 決まっていない約束（脆弱性の対応日数、レビューの日数、サポート期間）。`SECURITY.md` に確定した文言（§9.5、OQ-3）だけを引用する。
6. 手書きの複数行の Go のコード。`contributing/` のページが見せたいのは多くが `core/`・`tools/` の内部コードで、取り込みのルート（`examples/`・golden・`snippets/` ほか。`public-docs.md` §4.1）の外にある。次のどれかにする。
   - 1 行ならインラインコード（`` `type App = core.App` ``）。
   - ファイルの書式（`api.txt` の行、`scenario.json` の抜粋、マーカー）は `text` か `json` のブロック（言語は実際の内容に合わせる）。
   - どうしても Go の断片が要るときは `site/docscheck/allow-go-blocks.txt` に理由付きで足し、レビューで確認する（C09）。
7. 内部文書の文章の直訳の貼り付け。要約し、原文にリンクする（D-081）。
8. ハーネスを迂回する方法（フックの無効化、`--no-verify` など）の案内。

### 3.4 図（mermaid）

- `site/mkdocs.yml` の `pymdownx.superfences` に mermaid の custom fence がある。言語 `mermaid` は C09 の許可リストにある。図は**画像にせず mermaid で描く**（C12 の画像の上限と翻訳の手間を避ける。差分がレビューできる）。
- 使う図の種類は `flowchart` と `sequenceDiagram` だけ（mkdocs-material が同梱する mermaid の版に依存する新しい図の種類を避ける）。1 図 15 ノード以内。ラベルは英語（日本語版はラベルを訳してよい。C15 はコードブロックの数と言語だけを比べる）。
- 図は設計書の図を描き直すもので、**設計書と食い違ってはならない**（P14-21 の DoD。レビューで照合する）。図の下に「出典」を 1 行書かない（原文へのリンクは「Where the rules live」に集める）。
- 図の一覧（担当とページ）:

| 図 | ページ | 種類 | 出典 | 内容 |
|---|---|---|---|---|
| F1 | `repository-layout.md` | flowchart TB | `layout.md` §3.3 | 層 L0〜L6（利用者のコード → ルート `fastapi` → `core` → `internal/depgraph`・`internal/params`・`internal/conninfo` → `core/datastructures`・`responses`・`exceptions`・`di` → `schema`・`openapi`・`internal/*`）。`internal/dispatch` は未実施なので描かない |
| F2 | `workflow.md` | flowchart LR | §4.4 | Issue → fork・branch → tests first → `make verify` → PR → CI → review → squash merge |
| F3 | `architecture/index.md` | flowchart LR | `architecture.md` §4.1 | Python の層（uvicorn、ASGI、Starlette、Pydantic、FastAPI）→ Go のパッケージ（`uvicorn/`、`net/http`、`core`・`internal/routing`・`middleware/`ほか、`schema/`、`core`・`openapi/`・`security/`・`fastapitest/`） |
| F4 | `architecture/request-flow.md` | flowchart TB | `architecture.md` §4.3 | `uvicorn.Server` → ServerError → ExceptionTelemetry → AppBodyLimit → user middleware → Exception → ExitStack → Router → Route の入れ子 |
| F5 | `architecture/request-flow.md` | sequenceDiagram | `architecture.md` §4.3 | Route の中: body の読み取り → 依存の解決 → ハンドラ → シリアライズ → function スコープの cleanup → 送信 → BackgroundTasks → request スコープの cleanup（`api.md` §5.2.3。タスクが無いときは送信の後） |
| F6 | `architecture/build.md` | flowchart LR | `CLAUDE.md` §3 の 3、`api.md` §5.2.1・§8.3 | 登録（ルート・プロバイダ・オプション）→ `Build()` のきっかけ（初回のリクエスト、`uvicorn.Run`、TestClient、OpenAPI の出力）→ 生成物（ルートテーブル、依存グラフ、コーデック、OpenAPI）→ 配信。エラーは集めて 1 つの `error` |
| F7 | `architecture/dependency-injection.md` | flowchart TB | `api.md` §5.2〜§5.2.3 | 例の DAG（ハンドラ ← A ← B、A ← C）と、解決の順・cleanup の逆順を注記 |
| F8 | `architecture/schema-and-validation.md` | flowchart LR | D-112 (b)、`api.md` §2.2 | JSON の body → 単一パスのデコード（成功で完了）→ 受理できなければツリーの経路 → 422 の `detail`（どちらの経路でも 422 は同じ） |
| F9 | `architecture/openapi.md` | flowchart LR | `api.md` §8.3、`CLAUDE.md` §10 | ルートの記述 → operation（operationId・summary の導出）→ スキーマ（components、ソート）→ null の除去 → キー順を保った JSON |
| F10 | `architecture/concurrency.md` | flowchart TB | `architecture.md` §7 | 接続ごとの goroutine → ハンドラ、App のタスクレジストリ → BackgroundTasks、ストリームの producer、それぞれの所有者と終了経路（ctx の cancel、graceful shutdown） |
| F11 | `testing/compat.md` | flowchart LR | `compat/doc.go`、`compat/python/gen.py` | `compat/cases/<page>/<variant>/`（Python のアプリと `scenario.json`）→ `make compat`（uv、実物の FastAPI）→ `compat/testdata/golden/` → `go test ./compat/...` が Go の App と比べる |

### 3.5 付録 A.10 の差し替え案（`Facts`・`Depends` 列）

パス・ID・`Task` は変えない（C05 と nav に影響しない）。`Facts` と `Depends` だけを本書に合わせる。**本表には `docscheck:pages` のマーカーを付けていない**（`docscheck` は `public-docs.md` の付録 A だけを読む）。オーケストレータが `public-docs.md` の付録 A.10 の該当セルを置き換える。

| ID | Facts（新） | Depends（新） |
|---|---|---|
| CT-01 | contributing-docs.md §4.1; CLAUDE.md §13〜§15（要約）; `CONTRIBUTING.md`・`CODE_OF_CONDUCT.md`・`SECURITY.md`（P14-25）; PLAN.md・docs/plan/decisions.md（リンクだけ）; `LICENSE` | P14-19、P14-25 |
| CT-02 | contributing-docs.md §4.2; CLAUDE.md §2、§11、§12; `Makefile`; `go.mod`; `.github/workflows/ci.yml`・`docs.yml`; `.golangci.yml`; `site/.python-version`・`compat/python/.python-version`; docs/release.md §3 | P14-19、P0-04 |
| CT-03 | contributing-docs.md §4.3; layout.md §0、§2.4、§3.2〜§3.6; architecture.md §4.2; `.golangci.yml`（depguard） | P14-19 |
| CT-04 | contributing-docs.md §4.4、§9.9、§9.10; CLAUDE.md §11、§12; `.github/workflows/*.yml`; `.github/PULL_REQUEST_TEMPLATE.md`（P14-25） | P14-19、P14-25、P0-04 |
| CT-05 | contributing-docs.md §4.5; CLAUDE.md §12（依存ポリシー）; `.golangci.yml`（depguard）; `go.mod`; `cmd/fastapi-go-vet/go.mod`; `examples/*/go.mod`; D-079、D-092、D-093、D-095、D-102 | P14-19 |
| CT-06 | contributing-docs.md §4.6; CLAUDE.md §3、§12; api.md §14; layout.md §4.3 | P14-19 |
| CT-07 | contributing-docs.md §5.1; CLAUDE.md §3; architecture.md §1、§4.1、§6 | P14-19 |
| CT-08 | contributing-docs.md §5.2; architecture.md §4.3; api.md §6、§7、§9.4 | P14-19 |
| CT-09 | contributing-docs.md §5.3; CLAUDE.md §3 の 3・7; api.md §3、§5.2.1、§8.3; architecture.md §7 の 9 | P14-19 |
| CT-10 | contributing-docs.md §5.4; api.md §5〜§5.4; architecture.md §7 の 2〜4; D-076 | P14-19 |
| CT-11 | contributing-docs.md §5.5; api.md §2.2、§4、§15.2; reference/pydantic.md（リンク）; schema-naming.md; union.md; D-112 | P14-19 |
| CT-12 | contributing-docs.md §5.6; api.md §8.3、§8.4; CLAUDE.md §10; compat §4.13; D-067 | P14-19、P4-07 |
| CT-13 | contributing-docs.md §5.7; architecture.md §7; CLAUDE.md §7; api.md §5.2.6; D-107、D-108、D-112 | P14-19 |
| CT-14 | contributing-docs.md §6.1; CLAUDE.md §10、§11、§12（テスト）; orchestration.md §15.5（階層の名前は出さない）; `Makefile`; `.github/workflows/ci.yml`; docs/conformance.md | P14-19 |
| CT-15 | contributing-docs.md §6.2; CLAUDE.md §10; compat §1、§2、§4.46; `compat/doc.go`・`compat/golden/doc.go`・`entry.go`・`case.go`（`scenario.json` の書式と印）・`compat/python/gen.py`・`check_ref_tests.py`; Makefile（`compat`・`compat-ref`）; `ci.yml`（compat ジョブ） | P14-19、P13-01 |
| CT-16 | contributing-docs.md §6.3; CLAUDE.md §12; `scripts/fuzz-short`; `ci.yml`（fuzz ジョブ）; `internal/racecheck`; D-113 | P14-19、P13-03 |
| CT-17 | contributing-docs.md §6.4; docs/benchmarks.md §2、§5、§6、§10; Makefile（`bench`・`bench-quick`・`bench-median`・`bench-compare`）; `tools/bench/README.md`; D-110 | P14-19、P13-01 |
| CT-18 | contributing-docs.md §7.1 | P14-19 |
| CT-19 | contributing-docs.md §7.2; layout.md §2.4、§3.5、§3.6; api.md §14、§15; CLAUDE.md §14; Makefile（`generate`・`facade-check`・`docs-ref`）; D-061、D-114 | P14-19、P13-07 |
| CT-20 | contributing-docs.md §7.3; api.md §9; godoc `middleware`; architecture.md §4.3 | P14-19 |
| CT-21 | contributing-docs.md §7.4; api.md §2.3、§5.4; CLAUDE.md §10; D-065 | P14-19 |
| CT-22 | contributing-docs.md §7.5; api.md §2.2; reference/pydantic.md §0.3（リンク）; schema-naming.md | P14-19 |
| CT-23 | contributing-docs.md §7.6; api.md §4; compat §4.8; vet.md; D-093 | P14-19 |
| CT-24 | contributing-docs.md §7.7、§2.5; CLAUDE.md §10、§13、§14; docs/plan/decisions.md（リンク） | P14-19 |
| CT-25 | 本書 §4〜§6; contributing-docs.md §7.8; D-114 | P14-01（追記は P14-23、P14-34） |
| CT-26 | （変更なし） | （変更なし） |
| CT-27 | contributing-docs.md §7.9; docs/release.md; api.md §15; `CHANGELOG.md`; 本書 §3.6 | P14-19、P14-25 |
| CT-28 | contributing-docs.md §8; CLAUDE.md §11、§13、§15、§16; orchestration.md §15.2、§15.3、§15.5; harness/design.md §16.1、§16.3、§16.7、§16.9; `.claude/agents/*.md`、`.claude/settings.json` | P14-19 |

（「本書」は `public-docs.md` を指す。付録 A の既存の書き方に合わせた。）

### 3.6 機械検査との対応（全体）

| 検査 | `contributing/` での意味 |
|---|---|
| C01 include | `contributing/` は取り込みをほとんど使わない。使うのは `{* snippets/... *}` 程度 |
| C02 golden | 使わない |
| C03 links | 内部文書への blob URL（`https://github.com/<owner>/fastapi-go/blob/main/<path>`）とディレクトリの tree URL がリポジトリに存在すること。**ルートの公開ファイル（`CODE_OF_CONDUCT.md` など）へのリンクは、そのファイルを作った後でなければ C03 が落ちる**（§11.1 の deps の追加はこのため） |
| C04 nav・C05 pages | ページを増やさないので変わらない |
| C06 compat | 対象外（`Differences` 列が `—`） |
| C07 examples | 対象外（取り込まない） |
| C08 headings | h2〜h4 に明示の id。§4〜§8 の目次の id を使う |
| C09 code | `sh`・`text`・`json`・`yaml`・`mermaid`・`diff` を使う。手書きの `go` は不可（§3.3 の 6） |
| C10 glossary・C11 style | そのまま適用 |
| C12 images | 画像を使わない（mermaid） |
| C13 front matter・C16 stub | `stub: true` を消す。`-release` で残っていればエラー |
| C14 reference | `adding/public-api.md` が手順として説明する（公開 API を足したら reference に載る） |
| C15 i18n | P14-29 以降 |
| C18 readme（再定義） | README のコードの区間が `examples/` と一致（§10） |
| C19 internal-ids（新） | §2.3 の ID と用語を公開ページとルートの公開ファイルで検出（§10） |
| C20 make-targets（新） | ページの `sh` ブロックとインラインコードの `make <target>` が `Makefile` に存在（§10） |

---

## 4. P14-20 開発環境・ワークフロー・PR

依存する事実の出典: `Makefile`（ターゲット名と `##` の説明が正。`make help` が一覧を出す）、`CLAUDE.md` §2・§11・§12、`docs/release.md` §3（`go.work`）、`.github/workflows/ci.yml`・`docs.yml`・`autobahn.yml`、`.golangci.yml`、`go.mod`。

### 4.1 contributing/index.md（CT-01）

- 目的: 章の入口。貢献の種類ごとに次に読むページへ導き、セキュリティ・行動規範・ライセンス・運営の要点を示す。FastAPI の `contributing.md` と `management.md` を合わせた位置づけ。
- 目次:
  - `## Ways to contribute { #ways-to-contribute }` — 不具合の報告、FastAPI との違いの報告（このプロジェクトで最も価値が高い報告であることを書く）、ドキュメントの修正、コード、翻訳（P14-29 の後）。それぞれ Issue のフォーム（§9.8）か該当ページへリンク。
  - `## Before you open a pull request { #before-you-open-a-pull-request }` — 先に Issue で相談するもの（新機能、公開 API の追加・変更、依存の追加、FastAPI と違う挙動にする変更）と、直接 PR にしてよいもの（明らかな不具合の修正、誤字、テストの追加）。
  - `## Where to ask { #where-to-ask }` — `about/help.md` へリンク（窓口の正。Discussions を使うかは OQ-4）。
  - `## Security issues { #security-issues }` — 公開の Issue に書かない。`SECURITY.md` へリンク。
  - `## Code of conduct { #code-of-conduct }` — `CODE_OF_CONDUCT.md` へリンク、1 文で要点。
  - `## How the project is run { #how-the-project-is-run }` — メンテナ（`<owner>`）が判断し、決定は決定ログ（日本語）に記録する。ロードマップは `PLAN.md`（日本語）。開発の多くを AI のサブエージェントが担い、メンテナが監督する（`ai-development.md` へ）。内部文書は日本語で、公開ページは英語の要約であること。
  - `## License of contributions { #license-of-contributions }` — Apache-2.0。PR で提出したものは Apache-2.0 の第 5 条により同じライセンスで提供される（CLA・DCO を求めるかは OQ-5。決まった方を書く）。参照実装のコードを写さない（`coding-style.md` へ）。
  - `## Guide map { #guide-map }` — 本章のページの表（ページ、読むとき）。
- 書いてはいけないこと: 窓口の重複記述（`about/help.md` と食い違う）、応答日数の約束、メンテナの個人情報、「AI が判断する」と読める表現（判断はメンテナ）、`PLAN.md` の進捗の数字。
- 検査: C03（`CONTRIBUTING.md` 以外のルートのファイルへの blob URL。P14-25 の後に書く）、C19。

### 4.2 contributing/setup.md（CT-02）

- 目的: 新しい環境で clone から `make verify` が通るまで。P14-27 がこの手順を空の環境で実行する。
- 目次:
  - `## Requirements { #requirements }` — 表（必須 / 任意、用途、版の出典）。
    - 必須: Go 1.25 以上（`go.mod` の `go 1.25.0`。CI は 1.25 と 1.26。CI は `GOTOOLCHAIN=local` で自動のツールチェーン切り替えを止めている）、git、bash（`Makefile` の `SHELL := /bin/bash` とスクリプト）、golangci-lint v2 系（CI は v2.11.4 を固定。`.golangci.yml` は v2 の書式）。
    - 任意: uv（`make compat`・`compat-ref`・`docs`・`docs-serve`・`bench-compare`。`docs.yml` が固定する版を書く）、Python（uv が用意する。`site/.python-version`・`compat/python/.python-version` の版）、jq（`bench-compare`）、docker（`make autobahn`）、goimports（`make fmt` が在れば使う）、benchstat（任意。無ければ `make bench-median`）。
  - `## Get the code { #get-the-code }` — fork と clone。module パスは `github.com/<owner>/fastapi-go`。
  - `## Reference implementations { #reference-implementations }` — `make ref` が FastAPI・Starlette・uvicorn・Pydantic を固定の commit で `.ref/` に取る（gitignore 済み、読み取り専用として扱う）。挙動の正は文書ではなく参照実装のソースとテストであること（`CLAUDE.md` §2）。版の表は `CLAUDE.md` §2 と `Makefile` の固定値から。
  - `## Build and test { #build-and-test }` — `go build ./...`、`make test`、`make lint`、`make verify`（中身: gofmt の検査、ファサードの検査、docs-check、vet、build、`go test -race`、lint、`vet-module`、`examples-modules`、`plan lint`）。`examples-modules` は初回にモジュールの取得（ネットワーク）が要る。
  - `## Make targets { #make-targets }` — 用途別の表（日常: `test`・`lint`・`fmt`・`fmt-check`・`verify`・`verify-quick`、生成: `generate`・`facade-check`・`docs-ref`、互換性: `ref`・`compat`・`compat-ref`、性能: `bench`・`bench-quick`・`bench-median`・`bench-compare`、fuzz: `fuzz-short`、ドキュメント: `docs-check`・`docs`・`docs-serve`・`docs-lock`・`docs-screenshots`、入れ子のモジュール: `vet-module`・`examples-modules`、適合性: `autobahn`、ハーネス: `harness`）。冒頭に「`make help` が現在の一覧を出す」と書く。表の説明は `Makefile` の `##` を英語のまま要約する。
  - `## The vet module and go.work { #the-vet-module-and-go-work }` — `cmd/fastapi-go-vet` は別モジュールで、開発中は `replace` でルートを指す。リリース後に `replace` を外した版では `go work init . ./cmd/fastapi-go-vet` で開発する（`docs/release.md` §3 の 5）。
  - `## Editor { #editor }` — gopls。`../editor-support.md` へリンク（`fastapi-go vet`）。
  - `## Troubleshooting { #troubleshooting }` — `make verify` の `plan lint` が `scripts/harness`（`tools/harness` をビルドして `.harness/bin` に置く）を使うこと、golangci-lint が v1 だと設定を読めないこと、`GOTOOLCHAIN` の扱い。
- 書いてはいけないこと: Windows のネイティブ対応（CI は Ubuntu だけ。bash が要る事実だけを書く）、Go 1.24 以前で動く、ターゲットの説明の創作（`Makefile` に無い挙動）、uv の版の記憶での記述。
- 検査: C20（全ターゲット名）、C09（`sh` にプロンプトなし）、C19。

### 4.3 contributing/repository-layout.md（CT-03）

- 目的: どこに何があり、新しいコードをどこに置くか。`layout.md` の要約。
- 目次:
  - `## Top-level directories { #top-level-directories }` — 表（`architecture.md` §4.2 から。`.harness/`・`.ref/` は「ローカル専用、gitignore」と 1 行）。
  - `## The root package is a facade { #the-root-package-is-a-facade }` — ルートは `doc.go` と生成ファイル 4 個だけ。型エイリアスと関数のラッパ。手で Go ファイルやテストを足さない（`tools/facadegen` の検査が落ちる）。
  - `## Implementation packages { #implementation-packages }` — `core` と `core/datastructures`・`core/responses`・`core/exceptions`・`core/di`。公開だが互換性を保証しない。利用者とリポジトリ内の利用者側のパッケージはルートだけを import する。
  - `## Engine packages { #engine-packages }` — `internal/conninfo`・`internal/params`・`internal/depgraph` と部品（`routing`・`wsproto`・`multipart`・`jsonx`・`exitstack` ほか）。
  - `## Public subpackages { #public-subpackages }` — `schema`・`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`（安定トラック）と `graphql`・`grpcx`・`telemetry`（実験トラック。`api.md` §15.2 と `CHANGELOG.md` と同じ分け方）、`cmd/fastapi-go`。
  - `## Layers { #layers }` — 図 F1 と、「下の層は上を import しない。循環はコンパイラが拒否する」。
  - `## Import rules { #import-rules }` — depguard の規則の要点（コアは標準ライブラリだけ、`security/` ほかは `core/...` を import しない、`graphql/`・`grpcx/` は `bridge.go`・`bridge_*.go` だけが `core` の橋を使う）。規則名は `.golangci.yml` の名前を書いてよい。
  - `## Where new code goes { #where-new-code-goes }` — `layout.md` §3.6 の表を英語で。
  - `## Development-only directories { #development-only-directories }` — `examples/`（1 ページ 1 ディレクトリ、テスト付き）、`compat/`、`bench/`、`tools/*`（facadegen、docsmacro、docscheck、docsref、harness、bench）、`scripts/`、`site/`、`docs/`、`.claude/`。
- 書いてはいけないこと: `internal/dispatch` を存在するように書く（未実施）、`core/...` を利用者向けに案内する、移行の段階（S0〜S6）の経緯、識別子の数の実測値。
- 図: F1。
- 検査: C03（`tree/main/<dir>` のリンク）、C09（ディレクトリの木は `text`）、C19（`L-5` などの記号）。

### 4.4 contributing/workflow.md（CT-04）

- 目的: Issue から merge までの流れと、各段階で求めること。
- 目次:
  - `## Overview { #overview }` — 図 F2。
  - `## Start with an issue { #start-with-an-issue }` — §4.1 の「先に相談するもの」。Issue のフォームの選び方。
  - `## Branches and forks { #branches-and-forks }` — fork で作業、ブランチ名は自由、1 つの PR は 1 つの話題。
  - `## Write tests first { #write-tests-first }` — 期待値は参照実装（`.ref/`）のソースとテストから導く。FastAPI の現行版は古い知識と違う（lazy な include_router、`Depends(scope=…)`、body limit、JSONL・SSE など）ので記憶に頼らない。詳細は `testing/index.md`。
  - `## Commit messages { #commit-messages }` — Conventional Commits（`feat(schema): …`、`fix(uvicorn): …`、`docs(site): …`）。scope はパッケージかディレクトリ。破壊的変更は `!`（`feat!: …`）。英語。AI を使ったときの trailer は任意（OQ-7）。
  - `## Check before you push { #check-before-you-push }` — 作業中は変更したパッケージに `make verify-quick`（gofmt・vet・build・`go test -race`。`core/` などに触れたらファサードの検査も）、PR の前に `make verify`。公開 API を変えたら `make generate` と `make docs-ref` の生成物を同じ PR に入れる。
  - `## Pull requests { #pull-requests }` — PR テンプレート（§9.9）の各項目の意味。生成物を一緒にコミットする。CHANGELOG の `Unreleased` に利用者に見える変更を書く。
  - `## Review { #review }` — 観点: 正しさ、FastAPI との互換性（`CLAUDE.md` §10 の厳密な項目）、並行安全性、規約、テストの質。セキュリティ・並行性の基盤・公開 API に触れる変更は特に慎重に見る（内部の R0〜R2 の名前は出さない）。
  - `## Continuous integration { #continuous-integration }` — 表: `ci.yml` の各ジョブ（test: Go 1.25・1.26 で `make cover`＝`-race` とカバレッジを 1 回で、lint: golangci-lint と `vet-module`、harness: ハーネスのテストと `plan lint`、docs-check、週次と手動の fuzz、手動の compat）、`docs.yml`（関係するパスの PR でサイトをビルド）、`autobahn.yml`（週次と手動）。
  - `## Merging { #merging }` — メンテナが CI の緑を確認して squash merge する。PR のタイトルがコミットメッセージになるので Conventional Commits の形にする（OQ-8）。
- 書いてはいけないこと: 内部の検証の階層の名前（T1〜T3）とウェーブ、レビューの日数、ブランチ保護の設定の詳細（リポジトリの設定が決まるまで。OQ-8）、`main` に直接 push する手順。
- 図: F2。
- 検査: C20、C19、C03（`.github/workflows/*.yml` への blob URL）。

### 4.5 contributing/dependency-policy.md（CT-05）

- 目的: 何に依存してよいか、なぜか、どう検査されるか、追加したいときの手順。
- 目次:
  - `## The rule { #the-rule }` — コア（ルート、`core`・`core/*`、`schema`・`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`・`internal/*`）は標準ライブラリだけ（`golang.org/x/*` も原則使わない）。理由: 依存の供給網のリスク、単一バイナリ、互換性の管理。
  - `## Allowed dependencies { #allowed-dependencies }` — `CLAUDE.md` §12 の表を英語で（`graphql/` は gqlparser、`grpcx/` は grpc-go v1.84.1・protobuf・genproto の rpc、`telemetry/` は OpenTelemetry、`cmd/fastapi-go` は最小限、`cmd/fastapi-go-vet` は別モジュールで `golang.org/x/tools`、`tools/*` は標準ライブラリだけ、`site/` の Python は開発専用、`examples/` は個別の go.mod を持ってよい）。
  - `## How it is enforced { #how-it-is-enforced }` — depguard（`.golangci.yml`）。コアが OpenTelemetry に依存しないことは depguard と `go list -deps` で確認している。
  - `## Pinned versions { #pinned-versions }` — grpc-go は v1.85 以降が Go 1.26 を要求するので v1.84.1 に固定（CI が 1.25 を回す限り）。新しい依存の版は公開から 14 日以上経ったものにする（OpenTelemetry とサイトの Python に適用している規則）。
  - `## Adding a dependency { #adding-a-dependency }` — 先に Issue で理由（代替を標準ライブラリで書けない理由、保守状況、ライセンス）を説明する。メンテナが決定ログに理由を記録してから追加する。`go.mod`・`go.sum`・lock ファイルの変更だけの PR は受け付けない。
  - `## Modules inside the repository { #modules-inside-the-repository }` — `cmd/fastapi-go-vet`（別モジュール、`make vet-module`）と `examples/*/go.mod`（`make examples-modules`。例: SQLite の例は Go 1.25 で動く最後のドライバの版に固定）。
- 書いてはいけないこと: 決定の ID（D-092 など）、全依存の版の一覧（`go.mod` が正。古くなる）、「x/* は絶対に不可」（原文は「原則」）。
- 検査: C19、C20、C03。

### 4.6 contributing/coding-style.md（CT-06）

- 目的: `CLAUDE.md` §12 の公開版。レビューで指摘される規則を事前に示す。
- 目次:
  - `## Go version and features { #go-version-and-features }` — 最新 2 リリースをサポート。使える機能（`iter`、range-over-func、ジェネリックな型エイリアス、`omitzero`、`http.Protocols`、`sync.WaitGroup.Go`、`testing/synctest`、`b.Loop()`）。`encoding/json/v2` は使わない（GOEXPERIMENT のため）。JSON は `internal/jsonx` を通す。
  - `## Formatting and lint { #formatting-and-lint }` — gofmt・goimports、`go vet`、golangci-lint（設定はリポジトリにある）。
  - `## Naming { #naming }` — 頭字語（`HTTP`・`JSON`・`URL`・`ID`）、FastAPI の名前を Go の慣習に反しない範囲で使う、`http.StatusXxx`。公開 API の命名と形の規則（`api.md` §14）の要点を英語で（記号 `R-1` などは出さない。§2.3）。
  - `## Errors and panics { #errors-and-panics }` — ハンドラとプロバイダは `error` を返す。panic は登録時に局所的に判明する誤りだけ（`regexp.MustCompile` と同じ考え方）。横断的な定義エラーは `Build()` がまとめて返す。リクエスト中の panic は 500 になる。
  - `## Context { #context }` — I/O を伴う関数は第 1 引数に `context.Context` を取り、キャンセルを尊重する。
  - `## Global state { #global-state }` — 可変なグローバル状態を持たない（例外は保護したレジストリ）。
  - `## Reflection and hot paths { #reflection-and-hot-paths }` — 反射は解析・コンパイルの段階だけ。ホットパスはコンパイル済みのプラン。ホットパスにはベンチマークを置いて allocs/op を見る。
  - `## Concurrency { #concurrency }` — すべての goroutine に所有者と終了経路、ctx を渡す、リークの検査、タイマーのテストは `testing/synctest`、`-race` は必須。
  - `## Tests { #tests }` — テーブル駆動、安全なら `t.Parallel()`、golden は `testdata/` で `-update`、パーサには fuzz。詳細は `testing/` へ。
  - `## Documentation comments { #documentation-comments }` — 公開 API には godoc を書き、対応する FastAPI の API 名を書く。godoc の最初の文がリファレンスの索引に出る（`make docs-ref`）。`core/...` の godoc の規則（`layout.md` §4.3）の要点。
  - `## Language { #language }` — コード・コメント・godoc・コミットは英語。
  - `## Licensing of code { #licensing-of-code }` — 参照実装（MIT・BSD-3）のコードを逐語で写さず、挙動を移植する。例外的に移植する資産は出典とライセンスを `NOTICE` に書く。
- 書いてはいけないこと: 規則の記号、`CLAUDE.md` §12 に無い規則の創作、「Go 1.26 以上が必要」（1.25 をサポート）。
- 検査: C19、C10（`golang` などの禁止語）。

### 4.7 P14-20 のまとめ

| 項目 | 内容 |
|---|---|
| 依存する事実 | `Makefile`、`CLAUDE.md` §2・§11・§12・§13〜§15、`docs/release.md` §3、`.github/workflows/*.yml`、`.golangci.yml`、`go.mod`、`layout.md` §0・§2.4・§3、`architecture.md` §4.2、`api.md` §14・§15.2、P14-25 のルートのファイルとテンプレート |
| 先に済んでいる必要があるもの | P0-04（CI。ジョブ名を書くため）、P14-25（C03 が通るため。`contributing/index.md`・`workflow.md` がリンクする） |
| 検査 | C03、C08、C09、C10、C11、C13、C16、C19、C20 |
| DoD の補足 | `setup.md` の手順を P14-27 が空の環境で実行する。`workflow.md` の CI の表は `ci.yml` のジョブ名と一致する（レビュー） |

---

## 5. P14-21 アーキテクチャ解説

各ページは設計書の**要約**で、原文にリンクする。DoD の「要約が設計書と食い違わない」はレビュー（fa-reviewer）で、図と本文を原文の節と突き合わせて確かめる。事実は設計書の本文から取り、実装のファイル名（`core/pipeline_solve.go` など）は設計書に書かれているものだけを使う。

### 5.1 architecture/index.md（CT-07）

- 要約する元: `CLAUDE.md` §3（7 つの設計原則）、`architecture.md` §1（目的・成功の定義・非目標）、§4.1（レイヤ対応）。
- 目次:
  - `## Goals and non-goals { #goals-and-non-goals }` — 観測可能な挙動は FastAPI 互換・API は Go らしく、の要点と非目標（Python とのソース互換、ASGI の再現、Pydantic v1、deprecated API、Python 固有の工夫の模倣）。成功の定義の「10 倍」は書かない（D-110）。
  - `## Design principles { #design-principles }` — 7 原則を 1 項目 2 文以内で。互換性の優先順位（ステータス → JSON → ヘッダ → OpenAPI → ログ）。
  - `## Layer mapping { #layer-mapping }` — 図 F3 と短い表。
  - `## Python to Go { #python-to-go }` — `architecture.md` §6 の表は利用者向けの `learn/python-to-go.md` と重なるのでリンクだけ。
  - `## Read next { #read-next }` — 章内のページの一覧。
- 図: F3。

### 5.2 architecture/request-flow.md（CT-08）

- 要約する元: `architecture.md` §4.3、`api.md` §6（レスポンス）、§7（エラーと例外ハンドラ）、§9.4（マウントしたハンドラから例外ハンドラへ）。
- 目次:
  - `## Middleware stack { #middleware-stack }` — 図 F4。各層の役割を 1 行ずつ（ServerError は最外層で panic を回収して 500、debug 時はトレースバックのページ。ExceptionTelemetry は telemetry 有効時だけ。AppBodyLimit は app の `max_body_size`。user middleware は後から足したものほど外側（FastAPI と同じ）。Exception は `HTTPException`・検証エラー・登録した例外ハンドラ。ExitStack は UploadFile の close など）。
  - `## Routing { #routing }` — FULL 一致 → PARTIAL（405）→ redirect_slashes（307）→ frontend → 404 の順。405 の `Allow`、307 は FastAPI と厳密に一致させる項目であること。
  - `## Inside a route { #inside-a-route }` — 図 F5。function スコープの cleanup は送信前、BackgroundTasks は送信後、request スコープの cleanup はその後（最後のタスクの後。`api.md` §5.2.3）。
  - `## Errors { #errors }` — ハンドラの `error` がどこで応答になるか、panic の扱い、422 の `detail` を作る位置。
  - `## Mounted handlers { #mounted-handlers }` — `http.Handler` のマウントと、例外ハンドラへの接続（`api.md` §9.4 の要点）。
- 図: F4、F5。
- 書いてはいけないこと: 層の順序の独自の解釈（§4.3 の順序が正）、性能の数値。

### 5.3 architecture/build.md（CT-09）

- 要約する元: `CLAUDE.md` §3 の 3（起動時にすべてを解決）と 7（エラーは値）、`api.md` §3（ハンドラとルート登録）、§5.2.1（コンパイル済みグラフ）、§8.3（OpenAPI は Build 時に 1 回生成し、生成できないスキーマは Build エラー）、`architecture.md` §7 の 9（Build 後の App は不変）。
- 目次:
  - `## What Build compiles { #what-build-compiles }` — ルートテーブル、依存グラフ、コーデック（入力の抽出・検証・シリアライズのプラン）、OpenAPI。
  - `## When Build runs { #when-build-runs }` — 初回のリクエスト、`uvicorn.Run`、TestClient、OpenAPI の出力。明示の `app.Build()`。
  - `## Errors are collected { #errors-are-collected }` — 定義の誤り（プロバイダ不足、循環、スコープ違反）を `Build()` がまとめて `error` で返す。登録時に局所的に分かる誤り（不正なタグ）は panic。FastAPI は実行時に初めて失敗するものがある（OpenAPI など）ことを `/// fastapi` で比べてよい。
  - `## After Build { #after-build }` — App は不変、リクエスト状態を共有しない。
  - `## Why it matters { #why-it-matters }` — ホットパスで反射を最小にする。fail fast。
- 図: F6。

### 5.4 architecture/dependency-injection.md（CT-10）

- 要約する元: `api.md` §5.1（登録）、§5.2（解決の規則）、§5.2.1〜§5.2.6、§5.3（副作用だけの依存）、§5.4（セキュリティ）、`architecture.md` §7 の 2〜4。
- 目次:
  - `## Providers are keyed by type { #providers-are-keyed-by-type }` — `fastapi.Provide`、struct 依存、override。
  - `## The compiled graph { #the-compiled-graph }` — Build 時に `internal/depgraph` がコンパイルし、プロバイダ不足・循環を検出する。
  - `## Solving a request { #solving-a-request }` — 宣言順の解決、リクエスト単位のキャッシュ。
  - `## Cleanup and scopes { #cleanup-and-scopes }` — function と request の 2 段、逆順（LIFO）、エラーの伝わり方。図 F7。
  - `## Lifespan dependencies { #lifespan-dependencies }` — 起動時に独立なものを並列に解決し、停止時に逆順で cleanup。
  - `## Concurrency limits { #concurrency-limits }` — `max_concurrency` は App 単位のセマフォ、獲得は ctx 対応。
  - `## Parallel resolution { #parallel-resolution }` — 既定は逐次（FastAPI と同じ）、`ParallelDependencies(true)`・`Concurrent(true)` でオプトイン。並列でも応答・422 の並び・エラー・cleanup の順は逐次と同じで、プロバイダの副作用の開始順だけが不定。逐次の位置に残るもの（`*Response`・`*BackgroundTasks`・`nocache`・`max_concurrency` と cleanup）。
  - `## Security dependencies { #security-dependencies }` — `api.md` §5.4 の要点と `adding/security-scheme.md` へのリンク。
- 図: F7。
- 書いてはいけないこと: ベンチの倍率（「3.6 倍速」など。D-076 の数値は内部の根拠）、FastAPI の内部（`solve_dependencies` の実装の逐語の説明）。

### 5.5 architecture/schema-and-validation.md（CT-11）

- 要約する元: `api.md` §2.2（`schema`）、§4（タグ）、§15.2（`schema` の安定部分と Unstable のエンジン API）、`schema-naming.md`、`union.md`、`docs/reference/pydantic.md`（リンクだけ）、D-112 (b)。
- 目次:
  - `## Role of schema { #role-of-schema }` — Pydantic 相当（検証・型変換・シリアライズ・JSON Schema）。単体でも使える公開パッケージ。
  - `## Tags and plans { #tags-and-plans }` — タグを Build 時に解析してフィールドのプランにする（`internal/reflectx`）。
  - `## Error types and messages { #error-types-and-messages }` — 422 の `type`・`msg` は pydantic-core の文言を再現し、メッセージ表は `schema/` で一元管理する。文言を変えるときは pydantic-core の原典を確認する。
  - `## Decoding JSON bodies { #decoding-json-bodies }` — 図 F8。楽観的な単一パスのデコードと、受理できないときのツリーの経路。422 はどちらでも同じ。
  - `## JSON Schema and names { #json-schema-and-names }` — 定義名の写像（`schema-naming.md`）と union（`union.md`）へのリンク。
  - `## Stability { #stability }` — `Unstable:` と書かれたエンジン API は v0.x の minor で変わりうる。
- 図: F8。

### 5.6 architecture/openapi.md（CT-12）

- 要約する元: `api.md` §8.3（生成。`core/openapi*.go`、Build 時に 1 回、生成できないスキーマは Build エラー、キー順は pydantic に合わせ `default` を最後、map のキーはソート）、§8.4（ドキュメント UI とキャッシュ・拡張）、`CLAUDE.md` §10（キー順、null の再帰的な除去、components のソート、operationId と summary の導出）、`docs/compat.md` §4.13。
- 目次:
  - `## How the document is built { #how-the-document-is-built }` — 図 F9。
  - `## Matching FastAPI's output { #matching-fastapis-output }` — 再現している規則の一覧。比較は `compat/` の golden で行う（`testing/compat.md` へ）。件数は書かない（変わるため）。
  - `## Documentation pages { #documentation-pages }` — Swagger UI・ReDoc、oauth2-redirect は Swagger UI の資産を移植している（`NOTICE`）。
  - `## Known differences { #known-differences }` — `compatibility/differences.md` の該当節へリンク（`docs/compat.md` へ直接ではなく）。
- 図: F9。

### 5.7 architecture/concurrency.md（CT-13）

- 要約する元: `architecture.md` §7（全 9 項目）、`CLAUDE.md` §7、`api.md` §5.2.6、D-107・D-108（graceful shutdown とバックグラウンドタスク）、D-112 (a)（ストリーミングの Flush の束ね）。
- 目次:
  - `## Deterministic by default { #deterministic-by-default }` — 実行順序・エラー順序・cleanup の順序は FastAPI と同じ。並列化はオプトイン。
  - `## Request-level parallelism { #request-level-parallelism }` — 接続（HTTP/2 ではストリーム）ごとの goroutine。`--workers` の意味の違い。
  - `## Dependencies, lifespan, and limits { #dependencies-lifespan-and-limits }` — §5.4 へのリンクと要点。
  - `## Background tasks and shutdown { #background-tasks-and-shutdown }` — 応答後に goroutine で実行、1 リクエスト内は逐次、App のレジストリで追跡し graceful shutdown で待つ。graceful timeout でタスクの ctx を取り消す。`../deployment/graceful-shutdown.md` へリンク。
  - `## Streaming { #streaming }` — producer goroutine と背圧、切断で ctx を cancel、Flush の束ね（バイト列は同じでチャンクの境界だけが違う。`compatibility/differences.md` へ）。
  - `## GraphQL and gRPC { #graphql-and-grpc }` — 兄弟フィールドの並列解決（mutation は直列）、gRPC のストリームごとの goroutine。
  - `## Rules for contributors { #rules-for-contributors }` — 所有者と終了経路、ctx、不変性、共有しない、`-race`・`synctest`・リークの検査（`testing/fuzz-race-synctest.md` へ）。
- 図: F10。

### 5.8 P14-21 のまとめ

| 項目 | 内容 |
|---|---|
| 依存する事実 | `CLAUDE.md` §3・§7・§10、`architecture.md` §1・§4・§6・§7、`api.md` §2.2・§3〜§9・§15.2、`schema-naming.md`・`union.md`、D-067・D-076・D-107・D-108・D-112（内容だけ。ID は書かない） |
| 先に済んでいる必要があるもの | P4-07（OpenAPI の比較が済んでいる） |
| 図 | F3〜F10（§3.4） |
| 検査 | C03、C08、C09（`mermaid`）、C10、C11、C19 |
| レビュー | 必須（DoD）。図ごとに原文の節を照合する |

---

## 6. P14-22 テスト・互換性・ベンチマーク

依存する事実の出典: `CLAUDE.md` §10〜§12、`docs/compat.md` §1・§2・§4.46、`compat/`（`doc.go`、`golden/doc.go`・`entry.go`・`case.go`、`python/gen.py`、`check_ref_tests.py`、`cases/`、`testdata/golden/`）、`docs/benchmarks.md` §2・§5・§6・§10、`Makefile`、`scripts/fuzz-short`、`scripts/verify-quick`、`.github/workflows/ci.yml`、内部の検証の階層（`docs/harness/orchestration.md` §15.5。名前は出さない）。

### 6.1 testing/index.md（CT-14）

- 目次:
  - `## Testing policy { #testing-policy }` — 互換性が重要な変更はテストを先に書く。期待値は参照実装のソースとテストから導き、ドキュメントや記憶から導かない。検証は 2 段（Go のテスト、`compat/` の差分テスト）。
  - `## Kinds of tests { #kinds-of-tests }` — 表: 単体・結合（テーブル駆動、golden は `testdata/` で `-update`）、`examples/` のテスト（各 example にテストがあり、サイトが取り込むコードは動くことが保証される）、差分テスト（`compat/`）、fuzz、`-race`、`testing/synctest`、ベンチマーク、適合性（Autobahn: `make autobahn`、h2spec: `scripts/h2spec.sh`。結果は `docs/conformance.md`・`conformance-websocket.md`）。
  - `## Running tests { #running-tests }` — `go test -race ./schema/...`、`make test`、`make verify-quick`、`make verify`、入れ子のモジュール（`make vet-module`、`make examples-modules`）。
  - `## Levels of checks { #levels-of-checks }` — 3 段を名前なしで説明する: (1) 作業中: 変更したパッケージの gofmt・vet・`go test -race -count=1`・lint（`make verify-quick` が近い）、(2) PR の前: `make verify`、(3) 定期・リリース前: `make compat`・`compat-ref`、fuzz（`make fuzz-short`、CI の週次）、並行系の反復（`-count=20`、`-cpu 1,2,4,8`）、ベンチマークの比較。コントリビューターに求めるのは (1) と (2)、(3) はメンテナが行う。
  - `## Timing-sensitive tests { #timing-sensitive-tests }` — `-race` で遅くなる時間依存のテストは `internal/racecheck` で上限を広げるか、入力を 2 倍にしたときの時間比で判定する。
- 書いてはいけないこと: T1〜T3、R0〜R2、ウェーブ、`fa-tester` などのエージェント名。

### 6.2 testing/compat.md（CT-15）

- 目次:
  - `## Why differential tests { #why-differential-tests }` — 観測可能な挙動の正は FastAPI の実際の動作。厳密に一致させる項目（422 の `detail` の `type`・`loc`・`msg`・`input`・`ctx`、404・405・413 の JSON、`Allow`、redirect_slashes の 307、Security クラスのステータスと `WWW-Authenticate`）と、比較可能にする OpenAPI。
  - `## Layout { #layout }` — 図 F11 と表（`compat/cases/<page>/<variant>/`、`compat/testdata/golden/<page>/<variant>/{responses.json,openapi.json}`、`compat/golden`（比較の部品）、`compat/python/gen.py`（生成器）、`compat/python/check_ref_tests.py`）。`scenario.json` の書式は `compat/golden/doc.go`・`entry.go`（`skip`・`unordered_paths`）・`case.go`（`known_openapi_diffs`）を正として抜粋を `json` で示す。
  - `## Run against the committed goldens { #run-against-the-committed-goldens }` — `go test ./compat/...`（Python 不要）。
  - `## Regenerate goldens { #regenerate-goldens }` — `make compat`（uv、初回はネットワーク）。golden の差分をコミットする。CI の手動の compat ジョブは golden が最新であることを `git diff --exit-code -- compat/testdata` で確かめる。
  - `## Run FastAPI's own tests { #run-fastapis-own-tests }` — `make compat-ref`（`make ref` が前提。`compat/cases` のページについて FastAPI の `tests/test_tutorial` を、golden を作る FastAPI に対して実行する）。
  - `## Markers { #markers }` — `skip`・`unordered_paths`・`known_openapi_diffs` の意味と規則: 理由を必ず書く、`docs/compat.md` の該当節に記録がある差だけに使う、`skip` の要求はサイトに取り込めない（C02）、`known_openapi_diffs` と重なる OpenAPI の部分は取り込めない。
  - `## Add a case { #add-a-case }` — 手順（FastAPI の `docs_src` の例と同じ仕様の Python アプリを書く → `scenario.json` → `make compat` → Go 側のテスト）。FastAPI の `docs_src` を逐語で写さないことは `coding-style.md` の規則と同じ（compat の Python アプリは開発専用で、ライセンス表記は `NOTICE` の範囲。詳細は事実を確かめてから書く。不明なら followups）。
  - `## Record an intentional difference { #record-an-intentional-difference }` — 再現しないと決めた差は `docs/compat.md` §4 に理由付きで記録し（日本語。外部の PR では説明を書けばメンテナが記録する。§2.5）、利用者向けの `compatibility/differences.md` にも反映される。
- 書いてはいけないこと: golden のケース数（変わる）、FastAPI の版を本文に固定で書く場合は `CLAUDE.md` §2 と一致させる（0.168.4 など）、`docs/compat.md` の備考の直訳。

### 6.3 testing/fuzz-race-synctest.md（CT-16）

- 目次:
  - `## Race detector { #race-detector }` — 常に `-race`。CI の test ジョブは `make cover`（`-race` とカバレッジを 1 回で）。
  - `## Fuzzing { #fuzzing }` — fuzz が必須のパーサ（ルーティング、multipart、JSON、WebSocket のフレーム、Range、Cookie、GraphQL）。`make fuzz-short`（`FUZZTIME`・`PKGS`・`FUZZ_FILTER`）、`scripts/fuzz-short -list`。失敗した入力は `<pkg>/testdata/fuzz/<Name>/` に残るので、修正と一緒に回帰の種としてコミットする。CI の週次と手動のジョブ。
  - `## testing/synctest { #testing-synctest }` — タイマーを含むテストは `synctest` で書く（Go 1.25 から使える）。
  - `## Goroutine leaks { #goroutine-leaks }` — 各パッケージのテストにリークの検査のヘルパーがある（例: `core` のストリームと WebSocket のテスト）。新しい goroutine を足したら検査を足す。具体的なヘルパー名はコードで確かめて書く。
  - `## Repeating concurrency tests { #repeating-concurrency-tests }` — 並行性に触れた変更は `-count=20`、`-cpu 1,2,4,8` で反復する。
- 書いてはいけないこと: 存在しない共通のヘルパー名（現状はパッケージごとのヘルパー）。

### 6.4 testing/benchmarks.md（CT-17）

- 目次:
  - `## Micro-benchmarks { #micro-benchmarks }` — `make bench`、`make bench-quick`（煙の確認）、`make bench-median`（`-count=6` の中央値、`tools/bench/benchmedian`）。`b.Loop()`。ホットパスは allocs/op を見る。
  - `## Comparing a change { #comparing-a-change }` — 変更前後の比較（benchstat があれば使う）。`docs/benchmarks.md` §2・§6 の手順にリンク。
  - `## Comparison with FastAPI { #comparison-with-fastapi }` — `make bench-compare`（uv と jq が要り、約 80 分。`bench/` のシナリオ、`tools/bench/`）。
  - `## Reporting numbers { #reporting-numbers }` — 性能の主張にはベンチマークの結果を添える、環境と日付を書く、README とサイトに倍率を足さない。
  - `## Results { #results }` — `../../about/benchmarks.md` と `docs/benchmarks.md`（日本語）へリンク。
- 書いてはいけないこと: 倍率と個々の数値（区間の取り込みは `about/benchmarks.md` の役目）。

### 6.5 P14-22 のまとめ

| 項目 | 内容 |
|---|---|
| 依存する事実 | §6 冒頭のとおり |
| 先に済んでいる必要があるもの | P13-01（ベンチの手順）、P13-03（fuzz） |
| 図 | F11 |
| 検査 | C03、C08、C09（`json` の抜粋）、C19、C20（`make compat` などの全ターゲット） |
| DoD の補足 | コマンドが実際の `Makefile`・スクリプトと一致する（レビュー。C20 が機械的に一部を見る） |

---

## 7. P14-23 機能の追加・ドキュメントの書き方・リリース

### 7.1 adding/index.md（CT-18）

- 目次:
  - `## Before you add a feature { #before-you-add-a-feature }` — 互換マトリクス（`compatibility/matrix.md`）で状態を確認、参照実装のソースとテストを読む、Issue で相談（公開 API は特に）。
  - `## Checklist { #checklist }` — テスト先行、`examples/`（チュートリアル相当なら 1 ページ 1 ディレクトリ、テスト付き）、godoc（FastAPI の名前）、公開 API の手順（§7.2）、ドキュメントのページ（ページの追加は設計の付録 A を先に直す規則があるので、メンテナに相談）、互換性の記録、CHANGELOG。
  - `## Guides { #guides }` — 本節のページの一覧。

### 7.2 adding/public-api.md（CT-19）

- 目次:
  - `## Naming and shape { #naming-and-shape }` — `api.md` §14 の要点（記号なし）。
  - `## Where the code goes { #where-the-code-goes }` — `core` か `core/...` に godoc 付きで書く（`layout.md` §3.6）。ルートに手で書かない。
  - `## Steps { #steps }` — 番号付き:
    1. 実装パッケージに doc 付きで書く（FastAPI の対応する API 名を godoc に）。
    2. `tools/facadegen/api.txt` の該当する `[file.go]` の節に名前を足す（書式は `text` ブロックで抜粋）。
    3. `make generate`（`schema` の生成 → ルートのファサードと `tools/facadegen/surface.txt` の順。`go generate ./...` と書かれた箇所もあるが、順序を保証するのは `make generate`）。
    4. `make facade-check`。
    5. `make docs-ref`（`site/docs/en/reference/<package>.md` の生成領域。`make docs-check` が古いと落とす）。
    6. `examples/` とドキュメントのページを更新する。
    7. ルートの生成ファイル、`surface.txt`、リファレンスの生成領域を同じコミットに入れる。
  - `## Identifiers between layers { #identifiers-between-layers }` — 層の間だけで使う公開識別子は定義パッケージの `export.go` の関数にし `//fastapi:internal` を付ける。ルートが再公開する型に内部用のメソッド・フィールドを足さない（利用者に見えるため）。
  - `## Stability { #stability }` — 安定トラックと実験トラック、v0.x は minor で壊しうる・patch では壊さない、安定トラックの改名は `Deprecated:` を付けて 1 minor 残す、`core/...`・`internal/...`・`//fastapi:internal` は保証しない（`api.md` §15）。
  - `## Review of API changes { #review-of-api-changes }` — 公開 API の追加・変更はメンテナの判断が要り、決定ログに記録される。PR の「Decisions」欄に理由を書く。
- 書いてはいけないこと: `api.md` を外部の PR で直す手順（メンテナが反映する）、規則の記号、`surface.txt` を手で直す手順。
- 検査: C14 との関係を書く（公開 API が `reference/` に載ることを docscheck が検査する）、C20（`make generate`・`facade-check`・`docs-ref`）、C19。

### 7.3 adding/middleware.md（CT-20）

- 目次: `## Two kinds of middleware { #two-kinds-of-middleware }`（任意の `func(http.Handler) http.Handler` と、`middleware/` の標準ミドルウェア。`api.md` §9 の要点）、`## Ordering { #ordering }`（後から足したものほど外側。図は §5.2 の F4 へリンク）、`## Adding a standard middleware { #adding-a-standard-middleware }`（`middleware/` に置き、ルート `fastapi` だけを import する。Starlette の対応するミドルウェアのソースとテストから期待値を導く。CORS などの compat のケース）、`## Tests and documentation { #tests-and-documentation }`（compat のケース、`examples/`、`advanced/middleware.md` などのページ）。
- 書いてはいけないこと: `middleware` パッケージの godoc に無い API。

### 7.4 adding/security-scheme.md（CT-21）

- 目次: `## What must match FastAPI { #what-must-match-fastapi }`（ステータスと `WWW-Authenticate` は厳密に一致させる）、`## Shape of a scheme { #shape-of-a-scheme }`（`api.md` §2.3・§5.4 の要点。未認証のエラーの上書きはスキームのフィールドで表す）、`## OpenAPI { #openapi }`（OpenAPI の security は override の無いグラフから作る）、`## Security review { #security-review }`（資格情報の比較は定数時間（`{* snippets/constant-time-compare.md *}` を使える）、秘密をログに出さない、テストは FastAPI の security のテストから）。
- 書いてはいけないこと: 弱い既定（定数時間でない比較の例）、未確定の API。

### 7.5 adding/schema-type.md（CT-22）

- 目次: `## Before you start { #before-you-start }`（pydantic・pydantic-core の原典で、エラーの `type`・`msg`・`ctx`・`input` と JSON Schema の出力を確かめる。調査ノート `docs/reference/pydantic.md` §0.3（日本語）へリンク）、`## Decoding and validation { #decoding-and-validation }`、`## Error messages { #error-messages }`（メッセージ表は `schema/` で一元管理）、`## JSON Schema { #json-schema }`（定義名の写像は `schema-naming.md`）、`## Tests { #tests }`（pydantic の実測と比べる。union なら `union.md`）。

### 7.6 adding/struct-tag.md（CT-23）

- 目次: `## Tag rules { #tag-rules }`（`api.md` §4 の要点: ソースタグは 1 フィールドに 1 つ、制約とメタデータのタグ、モデル単位の設定）、`## Where tags are parsed { #where-tags-are-parsed }`（`internal/reflectx`）、`## Keep fastapi-go vet in sync { #keep-fastapi-go-vet-in-sync }`（`cmd/fastapi-go-vet` はタグの規則を自分で持ち、golden のテストで同期を保つ。タグを足したら解析器も直す。`vet.md`（日本語）へリンク）、`## Compatibility { #compatibility }`（`docs/compat.md` §4.8 の差の要点は `compatibility/differences.md` へ）、`## Documentation { #documentation }`（タグの一覧のページを更新する）。
- 書いてはいけないこと: 解析器を直さずにタグだけ足してよいと読める手順。

### 7.7 adding/decisions.md（CT-24）

- 目次:
  - `## The decision log { #the-decision-log }` — `docs/plan/decisions.md`（日本語、追記専用、1 行 1 決定: ID・日付・決定・理由）。暫定の決定の確定・撤回は新しい行で記録する。
  - `## When a decision is needed { #when-a-decision-is-needed }` — 公開 API、互換性の方針（再現するか、意図的に違えるか）、依存の追加、既定値・制限、設計原則の例外。
  - `## Proposing a decision { #proposing-a-decision }` — 外部のコントリビューターは Issue か PR の「Decisions」欄に、選択肢・推奨・理由・影響を書く。メンテナが記録する。`PLAN.md`・`docs/plan/` は編集しない（§2.5）。大きな判断（公開 API・互換性方針）はメンテナが最終判断する。
  - `## Reproduce or diverge { #reproduce-or-diverge }` — 既定は FastAPI の実際の挙動を再現する。違えてよいのは、Go の制約（例: `int` が 64 ビット）、セキュリティ（例: slowloris 対策の `ReadHeaderTimeout` を既定で設定）、FastAPI 側のバグ的な挙動（例: 子ルータの startup が 2 回実行される）のとき。どちらにしても、奇妙に見える挙動はまず参照実装のテストで意図を確かめる。違えたら `docs/compat.md` §4 に理由付きで記録する。
  - `## Design documents { #design-documents }` — `docs/design/*.md`（日本語）。英語での設計の提案は Issue に。
- 書いてはいけないこと: 個々の決定の ID と内容の一覧（決定ログが正）。

### 7.8 writing-docs.md（CT-25。再利用と追記）

既存の節（`before-you-start`、`add-a-page`、`page-structure`、`style`、`code-and-output`、`comparison-sections`、`glossary`、`admonitions`、`commands`、`links`、`japanese-translations`）はそのまま残し、id を変えない。P14-23 が次だけを足す（事実は `public-docs.md` §4〜§6、D-114、本書 §2.3・§10）。

| 追記 | 位置 | 内容 |
|---|---|---|
| `## Golden output { #golden-output }` | `code-and-output` の後 | `case[...]`・`show[...]`・`headers[...]`・`path[...]` の使い方（`public-docs.md` §4.4）。`skip` の要求と `known_openapi_diffs` に重なる部分は取り込めない |
| `## API reference index { #api-reference-index }` | `commands` の前 | `make docs-ref` が `reference/<package>.md` の `<!-- docsref:start -->`〜`<!-- docsref:end -->` を godoc から書き換える。領域の中を手で直さない。godoc か公開 API を変えたら実行する |
| `## Internal references { #internal-references }` | `links` の後 | §2.3 の規則（ID・記号・運用の用語を書かない、内部文書は `(Japanese)` 付きのリンク） |
| `## Check IDs { #check-ids }` | 末尾 | C01〜C20 の 1 行ずつの説明（`docscheck` の出力の `[Cxx]` を引けるように） |
| `commands` の表に 2 行 | 既存の表 | `make docs-ref`、`go run ./tools/docsmacro readme`（P14-34 の後） |

### 7.9 release.md（CT-27）

- 要約する元: `docs/release.md`（全節）、`api.md` §15、`CHANGELOG.md`、`public-docs.md` §3.6。
- 目次:
  - `## Versioning { #versioning }` — Semantic Versioning。v0.x は minor で壊しうる、patch では壊さない。安定トラックと実験トラック。`Deprecated:` の運用。
  - `## Modules and tags { #modules-and-tags }` — ルート `vX.Y.Z`、`cmd/fastapi-go-vet/vX.Y.Z`、`examples/` のモジュールはタグを打たない。
  - `## Changelog { #changelog }` — Keep a Changelog。利用者に見える変更は PR で `Unreleased` に書く。Breaking changes には移行の手順。リリースで `X.Y.Z - YYYY-MM-DD` にする。`release-notes.md` は CHANGELOG の区間を取り込む。
  - `## Before a release { #before-a-release }` — 確認の一覧（`make verify`、`make fuzz-short`、CI が緑、CHANGELOG と互換性の記録が食い違わない、ベンチマークの数値は環境と日付付き、`NOTICE`・`LICENSE`）。
  - `## Tagging { #tagging }` — ルートを先に、vet を後に。vet は `replace` を外してからタグ（`go install …@vX` が `replace` を拒否するため）。
  - `## After a release { #after-a-release }` — `go install` の確認、pkg.go.dev の反映、新しいモジュールでの Quick Start の確認、`go.work` での開発。
  - `## Mistakes { #mistakes }` — 打ったタグは取り消せない（proxy にキャッシュされる）。次の patch で直す。
  - `## Who releases { #who-releases }` — タグを打ち push するのはメンテナだけ。
- 書いてはいけないこと: リリース前の確認にある内部の質問の ID（`docs/release.md` §2 の 2 は「公開 API に関わる未決事項」と言い換えるか省く）、オーケストレータ、`GOPROXY=direct` を利用者向けの推奨として書く（確認の手順としてだけ書く）。

### 7.10 P14-23 のまとめ

| 項目 | 内容 |
|---|---|
| 依存する事実 | `layout.md` §2.4・§3.5・§3.6、`api.md` §2.2・§2.3・§4・§5.4・§9・§14・§15、`CLAUDE.md` §10・§13・§14、`docs/release.md`、`CHANGELOG.md`、`Makefile`、`public-docs.md` §4〜§6、D-061・D-065・D-093・D-114（内容だけ） |
| 先に済んでいる必要があるもの | P13-07（命名規則）、P14-25（CHANGELOG の形）、P14-34（`writing-docs.md` に C19・C20・readme を書くため） |
| 検査 | C03、C08、C09、C14（説明）、C19、C20 |

---

## 8. P14-24 AI 支援開発とハーネス

### 8.1 公開する範囲

| 内容 | 扱い | 出典 |
|---|---|---|
| 開発が Claude Code のサブエージェントで行われていること、役割（設計・実装・テスト・レビュー・ドキュメント）とメインセッションの役割 | 要約 | `CLAUDE.md` §15.1、`orchestration.md` §0・§15.2 |
| モデルの割り当て | **役割ごとの段（大きいモデル＝設計、中＝実装・テスト・レビュー、小＝ドキュメント）だけ**を書き、現在の割り当ては `CLAUDE.md` §15.1 へのリンク | 版を固定で書くと古くなる |
| 文書の役割（`CLAUDE.md`、`PLAN.md`・`docs/plan/`、`docs/design/`、`docs/harness/`） | 要約 | `CLAUDE.md` 冒頭・§13、`doc-structure.md` §3（リンクはしない） |
| 機械的に強制していること（計画ファイルの保護、参照実装は読み取り専用、エージェントの git 操作の制限、モデルのピン留め、構造化レポート、作業範囲の検査） | 要約（何を守るかだけ） | `harness/design.md` §16.1・§16.3・§16.7・§16.9 |
| 検証とレビューの考え方（完了は客観的に判定、リスクの高い変更は独立にレビュー） | 要約（階層と区分の名前は出さない） | `orchestration.md` §15.3・§15.5 |
| 人が担うこと（リリースとタグ、push、リポジトリの設定、公開 API と互換性方針の大きな判断） | 要約 | `CLAUDE.md` §15.2、`docs/release.md` |
| フック・CLI の入出力、レポートの JSON の書式、`.harness/` の中身 | 書かない | 内部の仕様 |

### 8.2 ページの目次

- `## How this project is developed { #how-this-project-is-developed }` — §8.1 の 1〜2 行目。
- `## The files behind it { #the-files-behind-it }` — 表（ファイル、役割、誰が編集するか）。
- `## Guardrails { #guardrails }` — §8.1 の 4〜5 行目。「規則は文書だけでなくフックと権限で強制し、完了はテストと検査で判定する」。
- `## What stays with people { #what-stays-with-people }` — §8.1 の 6 行目。
- `## Using AI tools in your contribution { #using-ai-tools-in-your-contribution }` — §8.3。
- `## Working on this repository with Claude Code { #working-on-this-repository-with-claude-code }` — `CLAUDE.md` が自動で読み込まれる、ワークスペースを信頼すると `.claude/settings.json` のフックが有効になり、フックは `scripts/harness` 経由で `tools/harness` をビルドして実行する（**信頼する前にそれらを読むこと**）、`.ref/` が要る（`make ref`）、`fa-*` のエージェントとハーネスはメンテナの運用のためのもので、外部の PR では `PLAN.md`・`docs/plan/` を変えない。
- `## Learn more { #learn-more }` — `CLAUDE.md` §15・§16、`docs/harness/orchestration.md`・`design.md`（いずれも日本語）。

### 8.3 コントリビューターに期待すること（英語で書く元）

FastAPI の手引きの考え方（道具は自由、ただし人の判断が要る、レビューの負担を超える量を送らない）を、本プロジェクトの規則に合わせて次のように書く。文章は写さない。

1. AI ツールを使ってよい。提出した変更の責任は提出した人にある。すべての行を理解し、レビューで説明できること。
2. テストを先に書き、期待値は参照実装（`.ref/`）のソースとテストで確かめる。モデルの記憶は FastAPI の古い版を前提にしていることが多い。
3. `make verify` を通してから PR を出す。
4. Issue・PR の本文と返信を、生成した文章のまま貼らない。自分の言葉で、短く、事実を書く。
5. レビューする側の労力より少ない労力で作った PR を大量に送らない。自動化された大量の PR やコメントはブロックの対象になりうる。
6. 参照実装や他のプロジェクトのコードの逐語のコピーを持ち込まない（モデルが学習したコードを再現することがあるので確かめる）。
7. ツールに `PLAN.md`・`docs/plan/`・`.claude/` を編集させない。
8. PR テンプレートの AI に関する確認項目にチェックする（開示の要否は OQ-7）。

### 8.4 書いてはいけないこと

- モデルの版の ID（`claude-opus-5-5` など）の固定の記述（リンクで示す）。
- 生産性・速度の主張（「AI で N 倍速く開発した」など）。根拠のある測定が無い。
- 内部の ID（`D-084`、`PH-11`）、運用の用語（wave、T1〜T3、R0〜R2、brief、harness-report）。
- ローカルのパス、`.harness/` の中身、トークンなどの秘密。
- フックや権限を無効にする方法。
- 「人はレビューしていない」と読める表現（メンテナが監督し判断する）。

### 8.5 P14-24 のまとめ

| 項目 | 内容 |
|---|---|
| 依存する事実 | §8.1 の出典 |
| 検査 | C03（`CLAUDE.md`・`docs/harness/*`・`.claude/settings.json` への blob URL）、C08、C10、C11、C19 |
| レビュー | 必須（DoD「内部の運用規則と矛盾しない」）。`CLAUDE.md` §15・§16 と照合する |

---

## 9. P14-25 ルート直下の公開ファイルと GitHub のテンプレート

### 9.1 一覧と方針

2026-12-25 時点の有無（`ls` で確認）:

| ファイル | 現状 | 扱い |
|---|---|---|
| `README.md` | あり（日本語。「DI の実行、例外ハンドラ、OpenAPI 文書の生成、セキュリティ、WebSocket などは未実装」など古い記述、設計案の擬似コード、内部文書の表） | **全面的に書き直す**（英語。§9.2） |
| `CONTRIBUTING.md` | なし | 新規（§9.3） |
| `CODE_OF_CONDUCT.md` | なし | 新規（§9.4） |
| `SECURITY.md` | なし | 新規（§9.5） |
| `CHANGELOG.md` | あり（英語、Keep a Changelog、`Unreleased`） | 直す（§9.6） |
| `NOTICE` | あり（日本語） | 英語にする（§9.7、OQ-6） |
| `LICENSE` | あり（Apache-2.0 の全文） | 変えない |
| `.github/ISSUE_TEMPLATE/` | なし（`.github/` には `workflows/` だけ） | 新規（§9.8） |
| `.github/PULL_REQUEST_TEMPLATE.md` | なし | 新規（§9.9） |
| `.github/VULNERABILITY_REPORT.yml` | なし | 作らない（GitHub の既定のフォームで足りる。必要になったら追加。GitHub Docs に記載がある機能） |
| `SUPPORT.md`、`CITATION.cff`、`.github/FUNDING.yml`、`CODEOWNERS` | なし | 作らない（窓口は `about/help.md`。メンテナが 1 人の間は CODEOWNERS が要らない） |

共通の規則: 英語、連絡先を書かない（D-075）、内部の ID を書かない（C19）、性能の倍率を書かない（D-110）、サイトの URL は `https://<owner>.github.io/fastapi-go/`（D-075、C17 と同じ値）。サイトの公開（P14-28）より前にマージしてよい（URL は P14-28 で確かめる）。

### 9.2 README.md

**方式（推奨）: 手書きの英語の README に、Go のコードだけを `examples/quickstart` から埋め込む。**

| 案 | 内容 | 評価 |
|---|---|---|
| **A（推奨）**: 手書き + コードの区間を生成 | README は GitHub と pkg.go.dev の読者向けに手で書く。Go のコードは `<!-- docsmacro:begin {* examples/quickstart/main.go region[...] *} -->` と `<!-- docsmacro:end -->` の間を `go run ./tools/docsmacro readme` が書き換え、`-check`（C18）が差分で落とす | 例のコードは example のテストで動くことが保証される（P14-27 の「README の例が動く」）。README の構成（ステータス、パッケージの表、ライセンス）を `index.md` と独立に保てる。実装は小さい（ディレクティブの展開は既存のコードを使う） |
| B: `site/docs/en/index.md` から生成（FastAPI の `generate-readme` の方式。`public-docs.md` §4.6 の初期案） | `<!-- only-site -->` の除去、`{ #id }` の除去、`///` の admonition の変換、`.md` への相対リンクのサイトの絶対 URL への書き換えが要る | `index.md` はサイトの読者向けで、README に要る節（パッケージの表、ステータス、ライセンス、貢献の入口）が無い。変換の規則が増え、Zensical への移行（`public-docs.md` §3.8）でも保守が要る |
| C: README に Go のコードを置かない | Quick Start へのリンクだけ | 最も簡単だが、GitHub の入口で使い方が見えない |

README の構成（見出しは GitHub で表示されるので `{ #id }` を付けない）:

1. `# FastAPI Go` と 1 文（`index.md` の冒頭と同じ趣旨。文章は README 用に書く）。
2. バッジ（任意）: Go Reference（pkg.go.dev）、CI（`ci.yml`）、License。
3. ステータスの注意: 「v1.0 までは API が変わりうる。変更は CHANGELOG」。安定トラックと実験トラックの 1 文。
4. `## Features` — 5〜7 項目（`index.md` の「What the framework does」と `features.md` の事実の範囲）。
5. `## Requirements` — Go 1.25 以上。
6. `## Quick start` — `go get github.com/<owner>/fastapi-go`、埋め込みのコード（`examples/quickstart` の区間）、`go run .`、`curl` と応答（応答は example の golden から取り込めるなら取り込む。取り込めなければ書かない）、`/docs` の案内。
7. `## Documentation` — サイトの URL、主な章へのリンク、API リファレンス（pkg.go.dev）。
8. `## Compatibility with FastAPI` — 対象の版（FastAPI 0.168.4 など。`CLAUDE.md` §2 と一致）、厳密に一致させる項目の短い一覧、`compatibility/` のページへのリンク。
9. `## Packages` — 表（import パス、相当するもの、トラック）。`core/...` は実装パッケージで import しないこと。
10. `## Performance` — 「ベンチマークの方法と結果は（リンク）」の 1 文だけ。倍率を書かない。
11. `## Contributing` — `CONTRIBUTING.md` へ。AI 支援で開発していることを 1 文と `ai-development` へのリンク。
12. `## Security` — `SECURITY.md` へ（公開 Issue に書かない）。
13. `## License` — Apache-2.0、`NOTICE`、「FastAPI Go is an independent project and is not affiliated with FastAPI.」（D-082 のフッターと同じ文言）。

書いてはいけないこと: 日本語の内部文書を主要なリンクにする（「Contributing」から辿れれば足りる）、`PLAN.md` の進捗、未実装の一覧（古くなる。ステータスは CHANGELOG とサイトに任せる）、手書きの Go のコード（C18）。

### 9.3 CONTRIBUTING.md（草案）

60 行以内。サイトの `contributing/` の入口で、内容を重ねない。

```markdown
# Contributing to FastAPI Go

Thank you for helping. The full contributor guide is on the documentation site:
https://<owner>.github.io/fastapi-go/contributing/ (source: site/docs/en/contributing/).

## Quick summary

- Discuss first. Open an issue before you start a new feature, a public API change,
  a new dependency, or a change that makes FastAPI Go behave differently from FastAPI.
  Small bug fixes, tests, and documentation fixes can go straight to a pull request.
- Write tests first. Take expected values from the behavior of FastAPI, Starlette,
  uvicorn, and Pydantic (their source and tests), not from memory. `make ref` fetches
  the pinned versions into .ref/.
- Run `make verify` before you open a pull request.
- Use Conventional Commits, for example `fix(uvicorn): ...`.
- Fill in the pull request template.
- Do not edit PLAN.md or docs/plan/. Maintainers record tasks and decisions.
- AI tools are welcome, but you are responsible for every change you submit.

## Reporting security issues

Do not open a public issue. See SECURITY.md.

## Code of conduct

This project follows the Code of Conduct in CODE_OF_CONDUCT.md.

## License

Contributions are licensed under the Apache License 2.0 (see LICENSE). <OQ-5 の結論に合わせた 1 文>
```

### 9.4 CODE_OF_CONDUCT.md

**選定（推奨）: Contributor Covenant 3.0 を採る。**

| 案 | 長所 | 短所 |
|---|---|---|
| **Contributor Covenant 3.0（推奨）** | 公式サイトの最新版で、保守されている。報告と対応（Addressing and Repairing Harm）を各コミュニティが書き換えることを公式に想定している（`[NOTE: …]` の置き場所）。段階（警告 → 一時的な制限 → 一時的な停止 → 永久の禁止）が小さなプロジェクトでも運用できる指針として書かれている | 2.1 より新しく、採用例と訳が少ない。本文は CC BY-SA 4.0 で、書き換えた `CODE_OF_CONDUCT.md` も CC BY-SA 4.0 になる（コードの Apache-2.0 とは別の文書なので問題は小さいが、ファイルの末尾に Attribution を残す） |
| Contributor Covenant 2.1 | 最も広く採用されている。報告先の置き場所は `[INSERT CONTACT METHOD]` の 1 か所で単純 | 最新版ではない（公式サイトの「Latest Version」は 3.0）。本文のライセンスは公式ページで確認できなかった（P14-25 で原文の Attribution 節を確認する） |
| Go Community Code of Conduct | Go の利用者に馴染みがある | Go プロジェクトの運営体制（委員会、窓口）を前提にした文言で、置き換える部分が多い |
| 独自に書く | — | 規範の文言を自分で設計する理由が無い |

**報告の窓口（D-075 に従う）**: 連絡先（メール等）を書かず、GitHub の手段にする。ただし調査の結果、GitHub の「メンテナへの報告（reported content）」は**組織が所有する public のリポジトリだけ**で使え、本リポジトリ（個人アカウントの所有。module パス `github.com/<owner>/fastapi-go`）では使えない。したがって、メンテナに**非公開で**行動規範の違反を伝える手段が GitHub 上に無い。`[NOTE: describe your means of reporting here.]` には次の趣旨を書く（草案。OQ-2 の結論で直す）。

```markdown
## Reporting an Issue

Report behavior in this project's spaces with the tools GitHub provides:

- Use **Report content** on the issue, pull request, discussion, or comment. GitHub reviews
  the report under the GitHub Community Guidelines.
- If you are comfortable raising the matter in public, open an issue that starts with
  "Conduct:". A maintainer will respond and can hide, lock, or delete content and block accounts.

This repository is owned by a personal account, so GitHub does not offer a private way to
report content to its maintainers. Do not use the security advisory form for conduct reports.
```

- 「Addressing and Repairing Harm」は 3.0 の指針のまま使い、`[NOTE …]` だけを消す（独自の手順は持たない）。
- 選択肢（OQ-2）: (a) 上のとおり GitHub の手段だけ（D-075 のとおり。推奨）、(b) 組織へ移して reported content を有効にする（module パスが変わり、v0.1.0 の前でも全コードと文書の書き換えが要る）、(c) 行動規範のためだけに連絡先を置く（D-075 の変更）。

### 9.5 SECURITY.md（草案）

```markdown
# Security Policy

## Supported versions

FastAPI Go is in the v0.x series. Security fixes are made on `main` and released in a patch
release of the latest minor version.

| Version | Supported |
|---|---|
| Latest minor release (v0.Y.x) | Yes |
| Older minor releases | No |

## Reporting a vulnerability

Do not report security vulnerabilities in public issues, pull requests, or discussions.

Report them privately with GitHub's private vulnerability reporting: open the **Security** tab
of this repository and select **Report a vulnerability**
(https://github.com/<owner>/fastapi-go/security/advisories/new).

Please include:

- the affected package and version or commit,
- a minimal way to reproduce the problem,
- the impact you expect, and
- a suggested fix, if you have one.

## What happens next

- We aim to acknowledge the report within <N> days. <OQ-3>
- We discuss the report in the private advisory, and may invite you to a temporary private fork
  to work on the fix.
- We publish the fix in a patch release together with the advisory. GitHub can assign a CVE.
- We credit you in the advisory unless you ask us not to.

## Scope

In scope: the Go module github.com/<owner>/fastapi-go (the root package, its subpackages,
the uvicorn server, and the fastapi-go CLI) and the module github.com/<owner>/fastapi-go/cmd/fastapi-go-vet.

Out of scope:

- vulnerabilities in FastAPI, Starlette, uvicorn, or Pydantic: report them to those projects;
- vulnerabilities in third-party Go modules: report them upstream, and tell us if FastAPI Go is affected;
- code under examples/ and compat/, which is not meant for production (open a normal issue
  if an example teaches an unsafe practice).
```

- 「Report a vulnerability」の URL の形（`/security/advisories/new`）は、P14-25 で GitHub Docs か実際の画面で確かめる（今回参照した文書の範囲では、Advisories のページのボタンとして記載されていた）。
- private vulnerability reporting はリポジトリの設定で有効にする（Settings → Advanced Security → Private vulnerability reporting。ユーザーの操作。P14-28）。有効になるまで `SECURITY.md` の手順は使えないので、マージは有効化の前でもよいが、公開（P14-28）までに必ず有効にする。
- 書いてはいけないこと: メールアドレス、PGP 鍵、決まっていない応答日数、「すべての版を修正する」。

### 9.6 CHANGELOG.md

現状の構成（Keep a Changelog、`## Unreleased`、Breaking changes の節）を保ち、次を直す。

1. 冒頭の段落の、日本語の内部文書（`docs/design/api.md` §15、`docs/release.md`）へのリンクを、サイトの `contributing/release.md`（版の方針）への絶対 URL に置き換える（または `(Japanese)` を付ける）。
2. `release-notes.md` が取り込む区間を置く: 冒頭の段落の後に `<!--docs:start releases-->`、ファイルの末尾に `<!--docs:end releases-->`（`public-docs.md` §4.2 の Markdown 用のマーカー）。`release-notes.md` は `{* CHANGELOG.md region[releases] *}`。
3. 区間の中の規則:
   - 版の見出しは `## X.Y.Z - YYYY-MM-DD`（`docs/release.md` §2 の 5）。参照形式のリンク（`## [0.1.0]` と末尾の定義）は使わない（区間の外の定義はサイトで解決されないため）。
   - リンクは**絶対 URL**（サイトの URL か GitHub の blob URL）。CHANGELOG はリポジトリのルートとサイトの `release-notes.md` の 2 か所で表示され、相対リンクはどちらかで壊れる。
   - 小見出しは Keep a Changelog の Added・Changed・Deprecated・Removed・Fixed・Security と、本プロジェクトの Breaking changes・Behaviour differences。
   - 内部の ID・`docs/compat.md` の節番号（`§4.68`）を書かない。差は内容で書き、`compatibility/differences.md` へリンクする（現状の「(§4.68)」は直す）。
4. 綴り: サイトは米国式（`public-docs.md` §6.1）。CHANGELOG の「Behaviour」は区間がサイトに出るので「Behavior」に揃える。

### 9.7 NOTICE・LICENSE

- `LICENSE`: Apache-2.0 の全文のまま（付録の雛形を含め変えない）。
- `NOTICE`: 内容（参照元の FastAPI・Starlette・uvicorn の版・ライセンス・著作権表示・参照範囲、逐語で移植した Swagger UI の oauth2-redirect ページ、grpc-go・protobuf-go ほかの依存）は保ち、**英語にする**（配布物とともに読まれる文書のため。OQ-6）。先頭は「FastAPI Go」「Copyright 2026 FastAPI Go contributors」（D-082 のフッターの著作権表記と同じ）。`CLAUDE.md` の節番号への言及は除く。
- `about/license.md`（P14-18）は `LICENSE` と `NOTICE` の要点とリンク。

### 9.8 .github/ISSUE_TEMPLATE/

YAML の Issue フォームを使う（必須項目を強制でき、FastAPI と同じ方式）。

`config.yml`:

| キー | 値 |
|---|---|
| `blank_issues_enabled` | `false` |
| `contact_links[0]` | name: `Report a security vulnerability`、url: `https://github.com/<owner>/fastapi-go/security/advisories/new`、about: `Report privately. Do not open a public issue.` |
| `contact_links[1]` | name: `Ask a question`、url: Discussions の Q&A（OQ-4 で有効にする場合。無効なら置かず、質問は不具合のフォームではなく `about/help.md` の案内に従う） |
| `contact_links[2]` | name: `Documentation`、url: サイトの URL |

フォーム（`name`・`labels`・主な項目。`required` は必須）:

| ファイル | name / labels | 項目 |
|---|---|---|
| `bug_report.yml` | Bug report / `bug`, `needs-triage` | 確認（既存の Issue を検索した、セキュリティの問題ではない、`required`）、FastAPI Go の版（`go list -m github.com/<owner>/fastapi-go` の出力、`required`）、Go の版（`go version`、`required`）、OS、最小の再現コード（`render: go`、`required`）、要求（`curl` など）、期待した結果と実際の結果（ステータス・ヘッダ・本文、`required`）、補足 |
| `compatibility.yml` | Difference from FastAPI / `compatibility`, `needs-triage` | 確認（意図的な違いの一覧 `compatibility/differences.md` を読んだ、`required`）、FastAPI のドキュメントのページか機能、使った FastAPI の版（本プロジェクトの基準は `CLAUDE.md` §2 の版であることを説明文に）、Python のアプリ（`render: python`）、Go のアプリ（`render: go`、`required`）、要求（`required`）、FastAPI の応答と FastAPI Go の応答（ステータス・ヘッダ・本文、`required`） |
| `feature_request.yml` | Feature request / `enhancement`, `needs-triage` | 解決したい問題（`required`）、FastAPI の対応する機能（リンク）、提案する Go の API（`render: go`）、代替案、自分で実装する意思。説明文: 公開 API の変更はメンテナの判断が要る |
| `documentation.yml` | Documentation / `documentation` | ページの URL（`required`）、問題（`required`）、提案 |

- ラベル（`bug`、`compatibility`、`enhancement`、`documentation`、`needs-triage`、`good first issue`）はリポジトリに作っておく（フォームの `labels` は存在するラベルだけを付ける。P14-28 でユーザーに依頼するか、権限があればメンテナが作る）。
- 文言は英語、絵文字を使わない（`public-docs.md` §6.1 と揃える）。

### 9.9 .github/PULL_REQUEST_TEMPLATE.md（草案）

```markdown
## Summary

<!-- What does this change and why? Link the issue, for example "Fixes #123". -->

## Checklist

- [ ] Tests were written first. Expected values come from the behavior of FastAPI, Starlette,
      uvicorn, or Pydantic (their source and tests).
- [ ] `make verify` passes.
- [ ] The behavior matches FastAPI, or the difference is described under "Compatibility notes".
- [ ] Public API changes (or N/A): the name is in `tools/facadegen/api.txt`, `make generate` and
      `make docs-ref` were run, and the godoc names the FastAPI equivalent.
- [ ] Documentation and examples are updated (or N/A).
- [ ] `CHANGELOG.md` has an entry under "Unreleased" for user-visible changes (or N/A).
- [ ] No new dependency in the core packages (or it was agreed in an issue).
- [ ] No code was copied from the reference implementations or from other projects.
- [ ] If AI tools helped, I reviewed every change and can explain it.
- [ ] PLAN.md and docs/plan/ are not changed.

## Compatibility notes

<!-- Differences from FastAPI, if any. A maintainer records them in docs/compat.md. -->

## Decisions

<!-- Design choices a maintainer should record: public API, compatibility, dependencies, defaults. -->
```

### 9.10 Issue と PR の規約

| 項目 | 規約 |
|---|---|
| 言語 | 英語を推奨、日本語も可（§2.4） |
| Issue の種類 | §9.8 の 4 種類。空の Issue は不可。脆弱性は private reporting |
| 先に Issue が要る PR | 新機能、公開 API、依存の追加、FastAPI と違う挙動（§4.1） |
| PR の単位 | 1 つの話題。生成物（ファサード、`surface.txt`、リファレンスの生成領域）は同じ PR |
| コミット | Conventional Commits、英語 |
| マージ | メンテナが CI の緑を確認して squash merge（OQ-8）。PR のタイトルを Conventional Commits の形にする |
| 担当の外部の PR で変えないもの | `PLAN.md`・`docs/plan/`、`.claude/`・`tools/harness/`（相談なしに）、依存のファイル（相談なしに） |
| 自動化された大量の PR・コメント | 受け付けない（§8.3 の 5） |

### 9.11 リポジトリの設定（ユーザーの操作。P14-28 で依頼する）

1. private vulnerability reporting を有効にする（Settings → Advanced Security）。
2. Discussions を有効にし、Q&A のカテゴリを作る（OQ-4 で採る場合）。
3. §9.8 のラベルを作る。
4. マージの方式（squash だけを許すか）とブランチの保護（OQ-8）。

### 9.12 P14-25 のまとめ

| 項目 | 内容 |
|---|---|
| 依存する事実 | 本節の草案、`CLAUDE.md` §2（版）、`site/docs/en/index.md`・`features.md`（README の事実の範囲）、`examples/quickstart`、`docs/release.md`、`api.md` §15.2（トラック）、`NOTICE`・`LICENSE`、D-075・D-082・D-110 |
| 先に済んでいる必要があるもの | P14-04（`index.md`・`quickstart`）、P14-34（`docsmacro readme` と C18）、§13 の OQ-1〜OQ-7 の回答 |
| 検査 | C18（README のコードの区間）、C19（ルートの公開ファイルも対象。§10）、C03（サイトのページが `CODE_OF_CONDUCT.md` などへ張るリンクがこのタスクの後に通る） |
| レビュー | 必須（行動規範・セキュリティの方針は公開後に直しにくい） |

---

## 10. 機械検査の追加・変更（P14-34 で実装）

`tools/docscheck`・`tools/docsmacro`・`tools/internal/docsfmt` は標準ライブラリだけ（D-079）。`public-docs.md` §5.2 の表に次を反映する（オーケストレータ）。

| ID | 名前 | 内容 | 重大度 | 失敗時の文言（例） |
|---|---|---|---|---|
| C18（再定義） | readme | `README.md` の `<!-- docsmacro:begin {* … *} -->` と `<!-- docsmacro:end -->` の間が、ディレクティブの展開結果と一致する。ディレクティブの文法と取り込みのルートは `public-docs.md` §4.1 と同じ（C01 の検査をそのまま適用）。begin と end の対応、入れ子の禁止 | error | `readme: README.md:42: the block differs from {* examples/quickstart/main.go region[app] *}; run "go run ./tools/docsmacro readme"` |
| C19（新） | internal-ids | 対象: `site/docs/**`（`reference/` の docsref の生成領域と HTML コメントを除く）、`README.md`、`CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、`CHANGELOG.md` の `releases` 区間。コードブロックとインラインコードの外で、正規表現 `\b(D-\d{3}\|P\d{1,2}-\d{2}\|PH-\d{2}\|[QR]-\d{1,2})\b`（`R-1`〜`R-12` の命名規則の記号もここで拾う）と、設計書の判断の記号 `\b(L\|G\|U\|AR\|RPC\|C)-\d{1,2}\b`、語としての `\b(T[123]\|R[012])\b` を検出する | error（`T`・`R` の語は warning。`ATR-1` のような誤検出を避けるため単語境界で判定） | `internal-ids: contributing/release.md:31: internal ID "Q-17" in a public page; describe the decision instead (contributing-docs.md section 2.3)` |
| C20（新） | make-targets | 対象: `site/docs/**`、`README.md`、`CONTRIBUTING.md`。`sh` ブロックの行頭の `make <target>`（`make -C` などの引数は無視、`VAR=value` は許す）とインラインコードの `` `make <target>` `` の `<target>` が、`Makefile` の規則（`^[a-z][a-z-]*:`）として存在する | error | `make: contributing/setup.md:58: "make docs-build" is not a Makefile target (did you mean "docs"?)` |

- `docsmacro readme [-check]`: `README.md` の begin/end の間を展開結果で置き換える（`-check` は書かずに差分で終了コード 1）。展開は `stage` と同じコード（`tools/internal/docsfmt`）を使い、出力は決定的にする。区間の外は 1 バイトも変えない。
- `make docs-check` に `go run ./tools/docsmacro readme -check` を足すか、docscheck の C18 に含める（どちらか一方。実装担当が既存の構造に合う方を選ぶ。二重に検査しない）。
- テスト: 各検査に `tools/docscheck/testdata/<check>/{ok,ng}/` の正常・異常（`public-docs.md` §5.4）。C19 は誤検出の例（`UTF-8`、`HTTP/2`、`RFC-7230` のような語、`T-shirt`）を `ok` に含める。

---

## 11. タスクへの反映案

オーケストレータが `docs/plan/tasks-P14.md` ほかに反映する（本書では編集しない）。

### 11.1 既存タスクの変更

| タスク | 変更 |
|---|---|
| P14-20 | deps に P14-25 を足す（`index.md`・`workflow.md` がルートのファイルとテンプレートへリンクし、C03 がその存在を検査するため）。内容に「本書 §4 の目次と事実の出典」「`Make targets` の表は `Makefile` の `##` から」「C19・C20 を通す」を明記 |
| P14-21 | 内容に「本書 §5 と図 F3〜F10」を明記。DoD のレビューで図ごとに原文の節を照合する |
| P14-22 | 内容に「本書 §6」「検証の段は名前を出さずに 3 段で説明」を明記 |
| P14-23 | deps に P14-25、P14-34 を足す（`release.md` が CHANGELOG の形を、`writing-docs.md` が C19・C20・readme を説明するため）。内容に「`writing-docs.md` は既存の節を残して本書 §7.8 の節だけ追記」「公開 API の手順は `make generate`」を明記 |
| P14-24 | 内容に「本書 §8。モデルの版は書かずに `CLAUDE.md` §15.1 へリンク」を明記。DoD のレビューを独立に行う |
| P14-25 | deps に P14-34 を足す。内容を本書 §9 に合わせる（README は手書き + `docsmacro readme`、NOTICE の英語化、CHANGELOG の区間と絶対 URL、Issue フォーム 4 種と config、PR テンプレート）。§13 の OQ-1〜OQ-7 の回答が前提 |
| P14-18 | `about/help.md`（AB-06）の窓口は §9.8・§9.11 と OQ-4 の結論に合わせる。`about/license.md` は §9.7 の英語の NOTICE を要約する |
| P14-26 | 横断レビューの観点に「公開ページとルートの公開ファイルに内部の ID・運用の用語が無い（C19）」「`contributing/` の手順が `Makefile`・CI と一致（C20 とレビュー）」を足す |
| P14-27 | `contributing/setup.md` の手順の実行に加え、`docsmacro readme -check` が通ることを確かめる |
| P14-28 | 公開前の確認に次を足す: (1) private vulnerability reporting・Discussions（OQ-4）・ラベルの設定をユーザーに依頼、(2) 追跡しているファイルに秘密・個人の連絡先・ローカルの絶対パスが無いことの確認（§14 の R-c。**2026-12-25 の調査で、追跡されているビルド済みのバイナリ `unified`（Mach-O、約 25 MB）に開発者のローカルの絶対パスが含まれていることを確認した**。公開前に削除し、履歴から消すかをユーザーに確認する） |
| P14-29 | `contributing/` も翻訳の対象（翻訳しない節に入れない）。優先度は利用者向けの章の後 |

### 11.2 新しいタスクの案

| ID 案 | 内容 | deps | agent | 粒度 |
|---|---|---|---|---|
| P14-34 | `docsmacro readme [-check]`（§10。begin/end のマーカー方式）、docscheck の C18（再定義）・C19・C20 と、それぞれの正常・異常のテスト。`make docs-check` への組み込み。既存のページで C19・C20 の違反があれば一緒に直す（2026-12-25 時点で `site/docs/en/` に内部 ID は見つからなかった） | P14-19 | impl | S |

### 11.3 オーケストレータが反映する文書

- `docs/design/public-docs.md`: 付録 A.10 の `Facts`・`Depends`（§3.5）、§4.6 の `docsmacro readme` の行と §5.2 の C18 の行を §10 の定義に置き換え、C19・C20 の行を足す。§7 の末尾の「P14-19 で決めること」に「本書で決定済み（`contributing-docs.md`）」と注記。
- `docs/design/README.md`: 本書の行を「作成済みの文書」に足す（本書の作成者は `docs/README.md` だけを編集した）。
- `docs/plan/decisions.md`: §12 の決定。`docs/plan/risks.md`: §14 のリスクと、§13 の Open Questions（Q-xx として）。
- `CLAUDE.md` §14 の「`go generate ./...`」は `make generate`（`schema` → ルートの順）と揃えるか検討する（任意）。

---

## 12. 決定ログへの追記案

番号はオーケストレータが転記時の空きに合わせる（2026-12-25 時点の最後は D-114）。「確認待ち」は §13 の回答で確定する。

| 案 | 決定 | 理由 | 影響 |
|---|---|---|---|
| D-115 | コントリビューター向けの章は `public-docs.md` 付録 A.10 の 28 ページのまま（パス・H1・nav を変えない）。各ページの目次・事実の出典・書いてはいけないこと・図（mermaid の F1〜F11）は `docs/design/contributing-docs.md` §3〜§8 のとおり。執筆済みの `writing-docs.md` は再利用して §7.8 の節だけ追記する。付録 A.10 の `Facts`・`Depends` を同 §3.5 に置き換える | ページ構成は P14-01 で網羅済みで、増減の理由が無い。執筆担当（Haiku）が事実を推測で補わないよう、出典をページごとに固定する | P14-20〜P14-24 の依頼文が本書の節を参照する。付録 A.10 の更新 |
| D-116 | 公開範囲: `CLAUDE.md` と `docs/design/*` は英語で要約して blob URL でリンク、`docs/harness/*` は `contributing/ai-development.md` の 1 ページに要約、`PLAN.md` と `docs/plan/decisions.md` はリンクだけ、`docs/plan/` のそれ以外はリンクしない（同 §2.2）。公開ページとルートの公開ファイルに内部の ID（`D-xxx`・`Pnn-nn`・`PH-nn`・`Q-nn`・`R-nn`）・設計書の判断の記号・運用の用語（オーケストレータ、ウェーブ、検証とレビューの階層名）を書かず、docscheck の C19 で検査する。外部の PR は `PLAN.md`・`docs/plan/**` を編集せず、設計の選択と FastAPI との違いは PR の欄に英語で書き、メンテナが日本語の内部文書に記録する | D-081 の「正は 1 か所」を ID の扱いまで広げる。英語の読者は ID から原文を辿れず、決定の置き換え（追記）にも追従できない。`CLAUDE.md` §13 の「計画はオーケストレータだけが編集する」を外部向けに言い換える | 新しい検査 C19（P14-34）。`writing-docs.md` に規則を追記 |
| D-117 | ルート直下の公開ファイル（`README.md`・`CONTRIBUTING.md`・`CODE_OF_CONDUCT.md`・`SECURITY.md`・`CHANGELOG.md`・`NOTICE`）と `.github/` のテンプレートは英語で書く（確認待ち: OQ-6）。README は手書きにし、Go のコードは `examples/quickstart` から `docsmacro readme` のマーカー方式で埋め込み、C18 で同期を検査する（`public-docs.md` §4.6 の「`index.md` から生成」案を置き換える）。`CONTRIBUTING.md` はサイトの `contributing/` への短い入口。CHANGELOG は `releases` 区間を `release-notes.md` に取り込み、区間の中は絶対 URL と `X.Y.Z - YYYY-MM-DD` の見出しにする。Issue は YAML のフォーム 4 種（不具合、FastAPI との違い、機能の提案、ドキュメント）と `config.yml`（空の Issue を禁止、脆弱性は private reporting へ）、PR テンプレートは同 §9.9 | D-072 の英語主の方針を GitHub と pkg.go.dev の入口に揃える。README の例が example のテストで動くことを機械的に保証し、`index.md` から変換する規則（admonition、id、相対リンク）を持たない | P14-25 の内容、P14-34 の実装、`NOTICE` の英語化 |
| D-118 | 脆弱性の報告は GitHub の private vulnerability reporting だけで受け、サポート対象は v0.x の最新の minor とする。応答の目安は（確認待ち: OQ-3）。行動規範は Contributor Covenant 3.0 を採る（確認待ち: OQ-1）。行動規範の報告は GitHub の手段（Report content と公開の Issue）に限り、個人アカウントのリポジトリでは GitHub の「メンテナへの報告」機能が使えないことを本文に明記する（確認待ち: OQ-2） | D-075（連絡先を書かない）に従う。3.0 は公式の最新版で、報告と対応の節を各コミュニティが書き換えることを想定している。reported content は組織が所有する public のリポジトリだけの機能（GitHub Docs で確認） | `SECURITY.md`・`CODE_OF_CONDUCT.md` の内容。P14-28 で private vulnerability reporting の有効化をユーザーに依頼 |
| D-119 | 貢献の運用: 新機能・公開 API・依存の追加・FastAPI と違う挙動は Issue で先に相談する。コミットは Conventional Commits（英語）、PR はメンテナが CI の緑を確認して squash merge する（確認待ち: OQ-8）。Issue・PR は英語を推奨し日本語も受け付ける。貢献のライセンスは Apache-2.0 の第 5 条に任せ CLA・DCO を求めない（確認待ち: OQ-5）。AI ツールの利用は認め、提出者がすべての変更を理解し説明できることを PR テンプレートで確認する（開示は任意。確認待ち: OQ-7） | 小さなプロジェクトで手続きを最小にしつつ、FastAPI の手引きと同じく「人の判断」と「レビューの負担」を守る | `workflow.md`・`ai-development.md`・PR テンプレート・`CONTRIBUTING.md` |

---

## 13. Open Questions（ユーザーの確認が要る事項）

| ID | 質問 | 推奨 | 代替案 | 影響するもの |
|---|---|---|---|---|
| OQ-1 | 行動規範に何を採るか | **Contributor Covenant 3.0**（最新版、報告と対応の節を書き換える前提で作られている。本文は CC BY-SA 4.0） | 2.1（最も広く使われている。ただし最新ではない）、Go Community Code of Conduct | `CODE_OF_CONDUCT.md` |
| OQ-2 | 行動規範の違反を非公開でメンテナに伝える手段が GitHub 上に無い（reported content は組織のリポジトリだけ）。どうするか | **(a) D-075 のとおり GitHub の手段（Report content と公開の Issue）だけにし、制約を本文に明記する** | (b) リポジトリを組織に移して reported content を有効にする（module パスが変わる。v0.1.0 の前でも全コードと文書の書き換えが要る）、(c) 行動規範のためだけに連絡先を置く（D-075 の変更） | `CODE_OF_CONDUCT.md`、`about/help.md` |
| OQ-3 | `SECURITY.md` に応答の目安を書くか、書くなら何日か | **「7 日以内に受領を返すことを目指す（best effort）」と書く** | 日数を書かず「できるだけ早く」とだけ書く、14 日 | `SECURITY.md` |
| OQ-4 | GitHub Discussions を有効にして質問の窓口にするか | **有効にし、Q&A のカテゴリを質問の窓口にする**（Issue を不具合と提案に絞る。FastAPI と同じ） | 有効にしない（質問も Issue。フォームに「Question」を足す） | `config.yml`、`about/help.md`、`contributing/index.md`、P14-28 の設定 |
| OQ-5 | 貢献のライセンスの扱い（CLA・DCO） | **どちらも求めない**（Apache-2.0 の第 5 条により、PR で提出したものは同じライセンスで提供される） | DCO（`git commit -s` と CI の検査）、CLA | `CONTRIBUTING.md`、`contributing/index.md`、PR テンプレート |
| OQ-6 | ルートの公開ファイル（README・NOTICE ほか）を英語にしてよいか。日本語の README を併置するか | **英語だけにする**。日本語の読者は日本語サイト（P14-29）へ。NOTICE も英語にする | `README.ja.md` を併置する（保守が 2 倍になり食い違う） | `README.md`、`NOTICE`、`CLAUDE.md` §12 の言語規則に 1 行足すか |
| OQ-7 | AI を使った貢献の開示を求めるか | **開示は任意**。PR テンプレートで「AI を使った場合はすべての変更を確認し説明できる」ことを確認させる | 開示を必須にする（PR に使ったツールを書く、`Assisted-by:` などの trailer） | PR テンプレート、`ai-development.md`、`workflow.md` |
| OQ-8 | マージの方式とブランチの保護 | **squash merge だけを許し、ブランチの保護は当面かけない**（メンテナのセッションが `main` に直接 push している運用を変えないため。必須のステータスチェックを入れると直接の push も止まる） | 保護をかけ、管理者だけを例外にする | `workflow.md`、リポジトリの設定 |

---

## 14. リスク（`risks.md` への追記案）

| 案 | リスク | 影響 | 対策 |
|---|---|---|---|
| R-a | 行動規範の違反を非公開で伝える手段が無い（OQ-2 の (a) を採った場合） | 被害者が報告をためらう。行動規範が形だけになる | 本文に制約を明記し、GitHub の Report content を案内する。コミュニティが大きくなったら組織への移行（OQ-2 の (b)）を再検討する |
| R-b | `contributing/` の手順（`make` のターゲット、CI のジョブ、版）が `Makefile`・ワークフローの変更に追従しない | 新しいコントリビューターが手順で詰まる | C20 でターゲットの存在を機械的に検査し、版は出典のファイル名を本文に書く。P14-27 の `docs-smoke` で手順を実行する |
| R-c | リポジトリを public にすると、追跡しているファイルがすべて公開される。2026-12-25 の調査で、追跡されているビルド済みのバイナリ `unified`（commit `3901dae` で追加）に開発者のローカルの絶対パスが含まれていた | 個人の環境の情報が公開される。履歴に残るので、HEAD から消すだけでは見える | P14-28 の前に削除のコミットを作り、履歴から消すか（`git filter-repo` などの書き換え。ユーザーの判断）をユーザーに確認する。`.gitignore` に `/unified` を足す。同様のバイナリ（ルートの実行ファイル）を検出する確認を P14-28 の手順に入れる |
| R-d | 内部文書が日本語で、英語のコントリビューターが設計の根拠を読めない | 設計に沿わない PR が増え、レビューの往復が増える | 行動に要る規則を英語の要約に入れ（§2.1）、PR の欄に英語で書けばメンテナが記録する運用にする（§2.5） |
