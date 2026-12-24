# 開発ハーネスの設計（元 CLAUDE.md §16）

元 `CLAUDE.md` §16（開発ハーネス）のうち §16.6（報告契約）以外を、PH-09（2026-12-23）で逐語のまま移した文書である。§16.6 は全サブエージェントが毎回従う契約なので `CLAUDE.md` に残した。

- **節番号は元 `CLAUDE.md` の番号をそのまま使う。** 「CLAUDE.md §16.7」という参照は本書の §16.7 を指す。
- **いつ読むか**: ハーネス（`tools/harness`、フック、スキル、`.claude/`）を作る・直すとき（PH タスク）、パイプラインや CLI・フック・権限の仕様を確かめるとき。日々の運用手順は [`orchestration.md`](orchestration.md)、使い方のガイドは PH-12 で作る `README.md`（予定）にある。
- 本文中の「§N」は元 `CLAUDE.md` の節番号である。§15 は [`orchestration.md`](orchestration.md)、§11〜§13・§16.6 は `CLAUDE.md` にある。
- PLAN.md の分割（PH-13）に伴う `plan` コマンド・フック・scope の変更要件は [`../design/doc-structure.md`](../design/doc-structure.md) §5 にある。PH-13（2026-12-23 完了）で、本書の §16.2・§16.3・§16.5・§16.7・§16.9 を現在の構造に合わせて更新した。

---

## 16. 開発ハーネス

サブエージェントによる開発を、再現でき、検証でき、低コストに回すための仕組みである。計画とタスクは `PLAN.md` の PH フェーズで管理する。

### 16.1 原則
1. **決定的な処理はコードで行い、判断はエージェントに任せる。**
   - 次の処理は `tools/harness`（Go）で行う。
     - PLAN.md の解析と更新
     - 依頼文の生成
     - レポートの検証
     - 差分のスコープ検査
     - 品質ゲート
   - エージェントには判断と実装だけを任せる。
2. **破ってはいけない規則は、フックと権限で機械的に強制する。** CLAUDE.md の記述は指針でしかない。次の規則はフックと権限で強制する。
   - PLAN.md の保護
   - `.ref/` を読み取り専用にすること
   - モデルのピン留め
   - git 操作の制限
3. **完了は客観的に判定する。** サブエージェントの自己申告ではなく、`make verify`、互換 golden、構造化レポートで判定する。
4. **状態は 1 か所で管理する。** 計画と進捗は PLAN.md、実行記録は `.harness/` に置く。PLAN.md を更新するのはオーケストレータだけ。
5. **権限は最小にする。**
   - レビュアーはファイルを書き換えられない。
   - ドキュメント担当は docs 配下だけを書ける。
   - サブエージェントはサブエージェントを起動できない。
6. **ハーネスが壊れても開発を止めない。** ハーネス自体の不具合（ビルド失敗など）で作業が止まらないよう、フックは fail-open にして警告だけを出す。ただし判定ロジックはテストで担保する。
7. **コストを意識する。**
   - 小さな作業はオーケストレータが直接行う。
   - レビューの往復は最大 3 回までにする。
   - 依頼文は必要十分にする。

### 16.2 構成

```
PLAN.md              索引（運用の要点、担当区分、進捗サマリ、現在のフォーカス、マイルストーン、フェーズ一覧）
docs/plan/           tasks-<Phase>.md（フェーズ別のタスク）、decisions.md（決定ログ。追記専用）、risks.md（Open Questions / Risks）
.claude/
├── agents/          fa-designer / fa-implementer / fa-tester / fa-reviewer / fa-docwriter
├── skills/          task / next / batch / review-task / plan-status / handoff
├── workflows/       task-pipeline.js / batch.js（PH-08 で実現性を検証してから作る）
└── settings.json    permissions / hooks / worktree 設定（共有。個人設定は settings.local.json）
tools/harness/       ハーネス CLI（package main、stdlib のみ）
                     plan / brief / report / scope / hook / metrics、templates/（embed）
scripts/harness      CLI のラッパー（.harness/bin にビルドしてキャッシュする。ビルドに失敗したら警告して exit 0）
.harness/            gitignore。runs/<task>/（brief、report、review、scope、verify のログ）、
                     metrics.jsonl、handoff.md、bin/
Makefile             verify / verify-quick / harness
```

### 16.3 サブエージェント定義（`.claude/agents/*.md`）

| name | model（フル ID でピン留め） | tools | 書き込みの制限（フックで強制） | 終了時（SubagentStop）のゲート |
|---|---|---|---|---|
| `fa-designer` | `claude-opus-5-5` | Read, Grep, Glob, Edit, Write, Bash, WebFetch | 共通制限のみ | レポートの検証 |
| `fa-implementer` | `claude-sonnet-5-5` | Read, Grep, Glob, Edit, Write, Bash | 共通制限のみ | レポートの検証 + verify-quick + スコープ検査 |
| `fa-tester` | `claude-sonnet-5-5` | Read, Grep, Glob, Edit, Write, Bash | 共通制限のみ | レポートの検証 + verify-quick + スコープ検査 |
| `fa-reviewer` | `claude-sonnet-5-5` | Read, Grep, Glob, Bash | ファイル編集は禁止。Bash は読み取り系コマンドの allowlist のみ | レビューレポートの検証 |
| `fa-docwriter` | `claude-haiku-5-5` | Read, Grep, Glob, Edit, Write | `docs/**`（`docs/plan/**` を除く）、`README.md`、`CHANGELOG.md`、`NOTICE`、`examples/**/README.md` のみ | レポートの検証 |

- **共通制限**
  - `PLAN.md` と `.ref/**` は編集禁止。
  - `docs/plan/**`・`.claude/settings.json`・`.claude/settings.local.json`・`.claude/agents/**`・`.claude/skills/**`・`.claude/workflows/**`・`.git/**` はサブエージェントが編集できない（オーケストレータが行う）。
  - 履歴や作業ツリーを変える git 操作は禁止（`commit`、`push`、`reset`、`rebase`、`checkout --`、`clean` など）。
  - `Agent` は `disallowedTools` で外し、サブエージェントの入れ子を禁止する。
- **モデルのピン留め**
  - `model` はフル ID で指定する。
  - エイリアス（`opus` / `sonnet`）は新しい版（5.6 系など）に解決されることがあるので使わない。
  - 呼び出し時の `model` パラメータは frontmatter を上書きするので渡さない（§16.9 で deny する）。
  - 環境変数 `CLAUDE_CODE_SUBAGENT_MODEL` / `CLAUDE_CODE_SUBAGENT_MODEL_FORCE` は設定しない。
- **本文（システムプロンプト）**
  - 書く内容: 役割、必読箇所、禁止事項、手順（テスト先行など）、報告契約（§16.6）。
  - CLAUDE.md はサブエージェントにも自動で読み込まれるので、本文で CLAUDE.md の内容を繰り返さず、役割固有の内容に絞る。
- **調整**: `maxTurns` と `effort` はパイロット（PH-11）の結果を見て調整する。

### 16.4 タスクパイプライン（状態遷移）

```
          plan set doing        brief 生成 + scope snapshot
 [ ] ready ────────────→ [~] ─────────────────────────────→ 担当エージェントを実行
                                                              │ SubagentStop: レポート検証 / verify-quick / スコープ検査
                                                              │   （不合格なら差し戻して作業を続けさせる）
                     ┌──────── status = blocked / needs_design ┤
                     ↓                                         │ status = done
     オーケストレータが判断する、または fa-designer で検討する    ↓
     （大きな判断はユーザーに確認）→ 決定ログ → 再開         fa-reviewer（別インスタンス）
                                                              │ request_changes（blocker / major）→ 修正 → 再レビュー
                                                              │   （最大 3 往復。超えたらエスカレーション）
                                                              ↓ approve
                                    オーケストレータが make verify（必要なら make compat）
                                                              ↓
                                    [docs] fa-docwriter →（技術的な記述があれば）fa-reviewer
                                                              ↓
                                    plan set done → 決定ログ → コミット → [x]
```

### 16.5 harness CLI（`./scripts/harness <command>`）

| コマンド | 用途 |
|---|---|
| `plan list [--phase P1] [--status todo\|doing\|done] [--agent impl]` | タスクの一覧 |
| `plan show <ID>` | タスク（ID）、決定（`D-xxx`）、質問（`Q-xx`）、リスク（`R-xx`）、マイルストーン（`Mn`）の全文を、ファイルと行とともに表示する |
| `plan next [--limit N]` | 着手できるタスク（deps が完了していて未着手のもの）と、並列化できる組み合わせ |
| `plan set <ID> <todo\|doing\|done\|blocked\|dropped> [--note "..."]` | 状態を更新する。該当タスクのあるファイルの状態マーカーと完了日、および `PLAN.md` の進捗サマリと最終更新を直す |
| `plan lint` | 形式の検査: ID の一意性、deps の存在、循環、agent の妥当性、進捗サマリとの整合。決定ログの追記専用の検査として、HEAD と比べて既存の決定の削除や「決定」の書き換えを警告する（警告のみ。git が使えない環境では省く） |
| `plan summary [--json] [--write]` | 進捗をフェーズ別に全タスクから計算する。`--write` は `PLAN.md` の進捗サマリ表を計算し直して書く |
| `plan split [--dry-run]` | 単一ファイル形式の `PLAN.md` を索引と `docs/plan/` に分割する（`design/doc-structure.md` §5.2）。`--dry-run` は書き込まずに出力先を表示する |
| `brief <ID> --role <design\|impl\|test\|review\|docs> [--scope <glob>...]` | 依頼文を生成する（§15.4 のテンプレート）。review 用には実装者の結論を含めない |
| `scope snapshot <ID>` / `scope check <ID> [--allow <glob>...]` | 差分のスコープ検査 |
| `report record\|show\|validate` | 構造化レポートの記録・表示・検証 |
| `hook <event>` | フックの実体（§16.7） |
| `metrics [--task <ID>]` | 実行記録の集計 |

`plan` は索引（`PLAN.md`）とリンク先の `docs/plan/` を横断して読む。単一ファイル形式の `PLAN.md` も読める。

### 16.6 報告契約

`CLAUDE.md` §16.6 にある（全サブエージェントが常に従う契約なので移していない）。

### 16.7 フック

すべて `scripts/harness hook <event>` として Go で実装する（jq などの外部コマンドに依存しない）。
サブエージェント内のツール呼び出しには、フック入力に `agent_id` / `agent_type` が付く。これで役割を判定する。

| イベント | matcher / 条件 | 処理 | 失敗時 |
|---|---|---|---|
| SessionStart | — | `PLAN.md` と `docs/plan/` から、着手中のタスク、着手できるタスク、`.harness/handoff.md` を短く出力する（文脈に入る） | 何も出さずに続行 |
| SubagentStart | `fa-.*` | メイン作業ツリーの `.ref/` の絶対パスと、役割固有の注意を `additionalContext` で注入する（worktree 対策） | 続行 |
| PreToolUse | `Edit\|Write\|Bash` | ガード。次を検査し、違反は exit 2 で拒否する。<br>・共通制限<br>・fa-reviewer の書き込み禁止と Bash allowlist<br>・fa-docwriter の書き込み範囲（`docs/plan/**` を除く）<br>・サブエージェントによる `harness plan set` / `plan split` / `plan summary --write` の実行 | 判定自体に失敗したら警告して通す（fail-open） |
| PostToolUse | `Edit\|Write\|MultiEdit`（フック内で判定する） | Go ファイルは `gofmt -w` を適用する。`PLAN.md` または `docs/plan/` を編集したあとは、計画全体を `plan lint` し、問題があれば Claude に返す | 警告のみ |
| SubagentStop | `fa-.*` | 次を順に行い、不合格なら差し戻す。<br>(1) `harness-report` の抽出・検証・記録<br>(2) impl / test で Go の変更があれば verify-quick<br>(3) スコープ検査（報告された `files_changed` だけを対象にする。決定 D-038）<br>`status` が blocked / needs_design のときはゲートを省く | 判定自体に失敗したら警告して通す |

- **差し戻しの方式**: 公式に記述のある JSON 方式（`decision: "block"` + `reason`）を使う。連続差し戻しの上限に達したら打ち切り、オーケストレータに委ねる。
- **前提**: フック設定は、ワークスペースを信頼（trust）した後でなければ動かない。

### 16.8 スキルとワークフロー

| スキル | 起動するのは | 内容 |
|---|---|---|
| `/task <ID> [rehearsal]` | ユーザー（`disable-model-invocation: true`） | §16.4 のパイプライン（`orchestration.md` §15.5 のリスク区分と T2 を含む）をメインセッションで実行する。最後に PLAN.md を更新してコミットする（push はしない）。`rehearsal` は完了済みのタスクで、状態とコミットを変えずに流す |
| `/next` | ユーザー / モデル | 着手できるタスク、担当、リスク区分、編集範囲と、範囲が重ならない並列の組を示す（読み取り専用） |
| `/batch [--worktree] [--t3] <ID...>` | ユーザー（`disable-model-invocation: true`） | 独立したタスクを 1 ウェーブとして並列に実行し、T2 の後にタスクごとにコミットする。既定は共有の作業ツリーで編集範囲を分け（brief の `--scope` は必須）、`--worktree` で `isolation: "worktree"` に隔離してオーケストレータが取り込む。`--t3` で T3（`fa-tester`、ラベル `REG-<n>`）も行う。Claude Code 同梱の `/batch` を置き換える（PR を作らない） |
| `/review-task <ID> [rev-range] [観点]` | ユーザー（`disable-model-invocation: true`） | `context: fork` + `agent: fa-reviewer` + `background: false` で、作業ツリーの差分（またはリビジョン範囲）を独立にレビューする。DoD はレビュアーが `plan show` で読む（スキルに `model` は書かない） |
| `/plan-status [ID]` | ユーザー / モデル | 進捗サマリ、着手中・ブロック中のタスク、`plan lint` の結果、`.harness` の最近の実行記録（読み取り専用） |
| `/handoff [メモ]` | ユーザー（`disable-model-invocation: true`） | 次のセッション向けの引き継ぎを `.harness/handoff.md` に書く（SessionStart が先頭 4,000 バイトを表示するので 3,500 バイト以内） |

- ユーザーが `/task` を起動した場合、そのタスクについてパイプライン全体（コミットまで）の実行を依頼されたものとして扱う。
- `/task`・`/batch` は `allowed-tools` で `git add`・`git commit` を許可し、`disallowed-tools` で `git push`・全体のステージ・`--amend`・`--no-verify` を拒否する（起動したターンの間だけ）。読み取り専用のスキルには `disallowed-tools` を付けない（同じターンの後続の作業まで拒否してしまうため）。
- frontmatter の YAML が解析できないとスキルはフィールドなしで読み込まれ、`disable-model-invocation` が外れる。`[` で始まる `argument-hint` は引用符で囲む（D-116。配置の手順と検査は `docs/harness/skill-drafts/README.md`）。
- 保存済みワークフロー（`.claude/workflows/*.js`。`/<name> [json]` で起動）は、`agent()` で fa-* エージェントとピン留めしたモデルを使えることを PH-08 で確認してから採用する。

### 16.9 権限（`.claude/settings.json`）

- **allow**: `go`、`gofmt`、`make`、`golangci-lint`、`./scripts/harness`、読み取り系の git（status / diff / log / show）。
- **ask**: `git push`。
- **deny**:
  - `Edit(/.ref/**)` — 参照実装は読み取り専用。
  - `Agent(model:opus)`、`Agent(model:sonnet)`、`Agent(model:haiku)`、`Agent(model:fable)` — 呼び出し時のモデル指定を禁止し、定義のピン留めを守らせる。
- **保護対象（PLAN.md・`docs/plan/**`・`.claude/`・`.git/`）**: オーケストレータだけが編集する。これらは `permissions.deny` には入れておらず（現在の `.claude/settings.json` のとおり）、PreToolUse ガードでサブエージェントの編集を拒否する。SubagentStop のゲートでもスコープ検査で拒否する（決定 D-039）。対象は `docs/plan/**`、`.claude/settings.json`、`.claude/settings.local.json`、`.claude/agents/**`、`.claude/skills/**`、`.claude/workflows/**`、`.git/**` で、`.claude/worktrees/**` は対象外。
- **worktree**: `worktree.baseRef: "head"`。

### 16.10 記録と引き継ぎ

| 場所 | 内容 |
|---|---|
| `.harness/runs/<ID>/` | `NNN-<role>-brief.md`、`NNN-<role>-report.json`、`scope-*.json`、`verify-*.log` |
| `.harness/metrics.jsonl` | 1 実行 1 行（task、role、status / verdict、重大度別の指摘数、ゲートによる差し戻し回数、日時） |
| `.harness/handoff.md` | `/handoff` で書き、次のセッションの SessionStart で表示される |

`.harness/` はローカル専用でコミットしない。永続的に残すべき判断は PLAN.md の決定ログに書く。

### 16.11 ハーネス自体の品質
- `tools/harness` には単体テスト（PLAN.md パーサの golden、フックのテーブルテスト）を用意し、CI で回す。
- ハーネスの変更も通常のタスクと同じく PLAN.md の PH タスクとして扱う。
- パイロット（PH-11）の計測結果に基づいて改善する。
