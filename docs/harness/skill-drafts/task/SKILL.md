---
name: task
description: PLAN.md の 1 タスクを標準パイプライン（着手、brief、担当サブエージェント、R2 だけ独立レビュー、T2 検証、記録、完了、コミット）で最後まで回す。push はしない。ユーザーが /task で明示的に起動したときだけ使う。
argument-hint: "<task-id> [rehearsal]"
disable-model-invocation: true
allowed-tools:
  - Bash(git add *)
  - Bash(git commit *)
disallowed-tools:
  - Bash(git push *)
  - Bash(git add -A*)
  - Bash(git add --all*)
  - Bash(git add -u*)
  - Bash(git add -f*)
  - Bash(git add --force*)
  - Bash(git add .)
  - Bash(git commit -a*)
  - Bash(git commit --all*)
  - Bash(git commit --amend*)
  - Bash(git commit --no-verify*)
---

# /task: 1 タスクのパイプライン

- タスク ID: `$0`（引数全体: `$ARGUMENTS`）。引数に `rehearsal` があればリハーサル（末尾の節）で進める。
- タスク ID が `P1-03` や `PH-07` の形でない（引数が無いなど）ときは、何もせずに `/next` を案内して止まる。
- あなたはオーケストレータ（メインセッション）として、このタスクを CLAUDE.md §11、`docs/harness/orchestration.md` §11・§15.3・§15.5、`docs/harness/design.md` §16.4 の流れで最後まで進める。
- ユーザーが `/task` を起動したことは、このタスクのパイプライン全体（コミットまで）の依頼とみなす（design.md §16.8）。push の依頼ではない。

## 常に守ること（途中で文脈が縮約されても守る）

1. **push しない。** ユーザーが push を望むときも、このスキルの外で、T3（バッチ回帰）の後に別に行う。
2. **計画を編集するのはオーケストレータだけ。** 状態の変更は `./scripts/harness plan set` で行い、マーカーを手で書き換えない。`docs/plan/decisions.md` は追記だけ（既存の行を書き換えない）。
3. **サブエージェントは Agent ツールの `subagent_type` に `fa-*` を指定して起動し、`model` パラメータを渡さない**（frontmatter のピン留めを守る。permissions でも拒否される）。`fa-*` が見つからない（`Agent type not found`）ときは、汎用エージェントで代用せずに止め、ユーザーに `/agents` での再読み込みか再起動を頼む。
4. **コミットするのはこのタスクのファイルだけ。** `git add -- <パス>...` で明示的にステージする。`-A`・`.`・`-u`・`-f` は使わない。ユーザーの個人ファイル（`.vscode/`、`IDEATION.md`）、`.harness/`、`.claude/settings.local.json`、秘密情報は決してステージしない。着手前からあった他の変更も含めない。
5. **履歴を書き換えない。** `--amend`・rebase・reset をしない。フックを飛ばさない（`--no-verify` を使わない）。
6. **レビュアーに作成者の結論を渡さない。** 渡すのは review 用の brief（差分の取り方・DoD・参照箇所）と重点観点だけ。報告の summary、意図、自己評価は渡さない。
7. **大きな判断はユーザーに確認する。** 公開 API と互換性方針に関わる判断は自分で決めない。確認を待つ間、タスクは `[~]` のままにする。
8. **報告を鵜呑みにしない。** 完了は T2 を自分で実行した結果で判定する。
9. **小さな作業は自分で行う。** 数回のツール呼び出しで済む修正や確認のために、サブエージェントを起動しない。

## 0. 事前確認

1. `./scripts/harness plan show $0` で状態・agent・deps・ファイルを確かめる。

   | 状態 | 対応 |
   |---|---|
   | todo | deps がすべて done なら続ける。未完了の deps があれば止めて報告する（ユーザーの明示がない限り `--force` は使わない） |
   | doing | 再開する。`./scripts/harness report show $0 --all`、`.harness/runs/$0/` の brief と報告、`git status` から進んだ工程を判断し、そこから続ける。別のセッションが進めている可能性があればユーザーに確かめる |
   | done / dropped | 止めて状態を伝える。`rehearsal` の指定があればリハーサルで進める |
   | blocked | 理由を示し、どう進めるかユーザーに確かめる |

2. `git status --porcelain` の結果を「着手前の状態」として控える。ここに出たファイルは、このタスクのコミットに含めない。例外は 2 つ。計画のファイル（`PLAN.md`、`docs/plan/`）はオーケストレータの記録なので工程 8 で含める。再開（doing）のときは、このタスクの過去の報告の `files_changed` にあるファイルをこのタスクのものとして扱う。
3. 担当を決める。

   | タスクの `agent:` | 起動する `subagent_type` | `brief --role` |
   |---|---|---|
   | `design` | `fa-designer` | `design` |
   | `impl` | `fa-implementer` | `impl` |
   | `test` | `fa-tester` | `test` |
   | `docs`（`docs/**`・README・CHANGELOG・NOTICE・`examples/**/README.md`） | `fa-docwriter` | `docs` |
   | `docs`（`site/docs/**` の本文。D-088） | `fa-implementer` | `impl`（補足に「文書の執筆。テスト先行の指示は当てはまらない」と事実の出どころを書く） |
   | `main` | 起動しない。オーケストレータが自分で作業し（工程 2〜4 は省く）、終わったら工程 5 から続ける。ユーザーの操作や承認が要るもの（公開、リリース、権限の変更）は先に確かめる | — |

4. リスク区分を決める（orchestration.md §15.5）。

   | 区分 | 対象 | レビュー |
   |---|---|---|
   | R0 | test タスク（実物の FastAPI の golden と比べるもの）、example の移植、docs、plan・設計書の更新、minor/nit の掃除、機械的なリファクタ | なし |
   | R1 | 既存の設計に沿った通常の impl（機能追加・バグ修正） | オーケストレータが差分と報告を確認する |
   | R2 | セキュリティ（認証・認可・署名・暗号・信頼できない入力のパーサ・インジェクション）、並行性の基盤（goroutine・ロック・キャッシュ・ライフサイクル）、公開 API の追加・変更、互換性に重要な挙動の新規実装、ハーネスの変更を含む test | 独立した `fa-reviewer` を 1 つ |

## 1. 着手

`./scripts/harness plan set $0 doing`（すでに doing なら省く）。

## 2. 範囲と brief

1. タスクの内容から、編集してよい範囲を glob で決める（リポジトリ相対。`dir/` はその下すべて）。テストと `testdata/` を含める。公開 API を変えるタスクでは `core/...` の該当パッケージに加えて、`tools/facadegen/api.txt`・`tools/facadegen/surface.txt`・ルートの生成ファイル（`app.go`・`di.go`・`requests.go`・`responses.go`）・`examples/`・`docs/design/api.md`・`site/docs/en/reference/` を含める（CLAUDE.md §14、D-114）。
2. `./scripts/harness scope snapshot $0`
3. `./scripts/harness brief $0 --role <role> --scope <glob> [--scope <glob>...]`
4. 出力された brief を読み、足りない事実があれば末尾に `## オーケストレータからの補足` として足す（brief の本文は書き換えない）。
   - docs 担当には、API のシグネチャ・既定値・挙動などの事実を必ず渡す（fa-docwriter は Bash を使えず、推測で書かせない）。
   - 参照実装の場所や、決定ログの関係する `D-xxx` が分かっていれば書く。

## 3. 担当に依頼する

1. Agent ツールで起動する。`subagent_type` は工程 0 の表のとおり、`description` は `$0 <role>`、`prompt` は brief と補足。`model` は渡さない。単独のタスクなので `isolation` も付けない。
2. 完了を待つ。バックグラウンドで動いた場合は完了の通知を待ち、その間に後の工程を先取りしない。
3. SubagentStop ゲートが、報告の検証、（impl / test なら）verify-quick とスコープ検査を行い、合格した報告を `.harness/runs/$0/` と `.harness/metrics.jsonl` に記録する。ゲートが差し戻しの上限で通した場合（`let through with unresolved problems`）は、残った問題を自分で確かめる。
4. `./scripts/harness report show $0 --role <role>` で、今回の報告が記録されたか（時刻）を確かめる。記録が無いときだけ、最終報告の全文を scratchpad のファイルに保存して `./scripts/harness report record --file <そのファイル> --task $0` で記録する（二重に記録しない）。
5. 報告の `status` で分ける。

   | status | 対応 |
   |---|---|
   | done | 工程 4 へ |
   | needs_design / blocked | 小さな判断は自分で決める。決めきれないものは `./scripts/harness brief $0 --role design` に論点を補足して `fa-designer` に検討させる。公開 API・互換性方針はユーザーに確認する。決めたら決定ログに追記し、同じ担当に SendMessage で続けさせる（または新しい担当に brief と決定を渡す） |
   | failed | 原因を確かめ、1 回だけ担当を替えてやり直す。それでも失敗したらユーザーに報告して止める |

## 4. レビュー（区分ごと）

- **R0**: レビューしない。
- **R1**: `git diff -- <files_changed>` と新規ファイルを自分で読み、DoD を満たすか、範囲外の変更や明らかな誤りが無いかを確かめる。直すべき点は担当に SendMessage で返すか、小さければ自分で直す。
- **R2**:
  1. `./scripts/harness brief $0 --role review` の出力に、重点観点（2〜4 項目。全項目を網羅させない）を `## 重点観点` として足す。作業ツリーに他のタスクの変更もあるときは「このタスクの差分は次のファイルに限る」として `files_changed` のパスを列挙する。
  2. `subagent_type: "fa-reviewer"` で起動する（`model` は渡さない）。
  3. `verdict` が `request_changes` のとき、担当に返すのは **blocker と major だけ**（元の担当に SendMessage、または新しい担当に brief と指摘を渡す）。minor と nit は `docs/plan/backlog.md` に積む。ただしセキュリティ上の minor はすぐ直させる。
  4. 再レビューは、major を直したときだけ同じレビュアーに SendMessage で指摘箇所だけを確かめさせる。往復は最大 3 回。超えたらユーザーに判断を仰ぐ。

## 5. T2 検証（オーケストレータが自分で実行する）

```sh
go build ./...
go vet ./...
make facade-check                       # go run ./tools/facadegen -check
./scripts/harness plan lint
./scripts/verify-quick <このタスクで変えた Go 関係のファイル...>   # 変えたパッケージの gofmt・vet・build・test -race
```

- `scripts/verify-quick` に渡すのは `.go`、`testdata/` の下、`go.mod`・`go.sum`、`tools/facadegen/api.txt`・`surface.txt` だけ。Go の変更が無ければ省く。
- `site/` を変えたとき、または公開 API や doc コメントを変えたときは `make docs-check` も実行する（docsref の索引が古いと失敗する。再生成は `make docs-ref`）。
- 単独で実行したタスクなので、`./scripts/harness scope check $0 --role <role>` で、スナップショット以降の変更に報告漏れや範囲外のファイルが無いかを確かめる（着手前の状態にあったファイルは除いて読む）。SubagentStop ゲートは報告された `files_changed` だけを見る（D-038）ので、この全体の検査で補う。
- 全件テスト・全体の lint・fuzz・反復・ベンチマークはここでは行わない（T3 で行う）。
- 失敗したら、範囲内の原因は担当に SendMessage で返し、小さなものは自分で直してから T2 をやり直す。

## 6. 記録

- `compat_notes` → `docs/compat.md`。短ければ自分で書き、長ければ `fa-docwriter` に事実を渡して書かせる。
- 決めたこと → `docs/plan/decisions.md` に新しい `D-xxx` を追記する（番号は最後の ID の次）。
- `followups` → 該当するフェーズの末尾に新しいタスクとして追加する（連番を続け、`agent:` を付ける）。レビューの minor と nit → `docs/plan/backlog.md`。
- 公開 API を変えた場合は、`docs/design/api.md` と `examples/` が更新されているかを確かめる（CLAUDE.md §14）。

## 7. 完了

`./scripts/harness plan set $0 done`（備考を足すなら `--note "..."`）の後に `./scripts/harness plan lint`。

## 8. コミット

1. `git status --porcelain` を着手前の状態と比べ、このタスクで増えた変更だけを選ぶ。担当の `files_changed`、修正で変えたファイル、計画のファイル（`PLAN.md`、`docs/plan/` の変更したもの）、自分で更新した文書が対象になる。
2. `git add -- <パス>...` でステージし、`git diff --cached --stat` で、意図しないファイル（個人ファイル、`.harness/`、他のタスクの変更）が入っていないことを確かめる。
3. Conventional Commits の英語のメッセージでコミットする。件名は `<type>(<scope>): <summary> (<ID>)`。type は impl なら `feat` / `fix` / `refactor` / `perf`、test なら `test`、docs と design なら `docs`、ハーネスなら `feat(harness)` など。本文に要点と関係する `D-xxx` を書く。末尾の帰属表示（Co-Authored-By など）は、セッションのシステム指示に従う。複数行のメッセージは `git commit -F - <<'EOF'` で渡す。
4. `git status --short` で、残っているのが着手前の状態のファイルだけであることを確かめる。

## 9. ユーザーへの報告

次を短く報告する。

- 結果（コミットのハッシュと件名）と、T2 の各コマンドの結果
- 記録したもの（`D-xxx`、追加したタスク、backlog、`docs/compat.md`）
- 未解決の点、ユーザーの判断が要る点
- push していないこと。T3 の時期（2〜3 ウェーブごと、フェーズの区切り、push の前）に達していれば `/batch --t3` を勧める
- パイロットの計測（PH-11）: レビューの往復回数、重大度別の指摘数、ゲートの差し戻し回数（`./scripts/harness metrics --task $0`）、T2 の失敗、オーケストレータが手で補正した箇所

## リハーサル（`rehearsal`）

完了済みのタスクでパイプラインの動作を確かめるためのモード。状態とコミットを変えない。

- 対象は done のタスクに限る。それ以外の状態なら止めて、通常の `/task $0` を案内する。
- 工程 1 と 7 は `./scripts/harness plan set $0 doing --dry-run` と `./scripts/harness plan set $0 done --dry-run` にし、変わる行の表示だけにする（書き込まない）。
- 工程 2 の brief は通常どおり生成・保存する（`.harness/` はローカルの記録）。補足に「リハーサル（再検証）。DoD が現在のコードで満たされていることを確かめる。ファイルは変更しない。直すべき点を見つけたら変更せずに `followups` に書く」と書く。
- 工程 4 は区分どおりに行う。差分が無ければ、R1 の確認は「差分なし」で終わる。
- 工程 5 は通常どおり実行する。
- 工程 6 は、記録すべき発見があればユーザーに確かめてから記録する。
- 工程 8 はコミットしない。作るはずだったコミットの件名と、ステージするはずだったファイルの一覧を示すだけにする。リポジトリのファイルが変わっていたら、扱いをユーザーに確かめる。
- 報告には、各工程の結果（通過 / 省略 / 失敗）と工程 9 の計測を含める。
