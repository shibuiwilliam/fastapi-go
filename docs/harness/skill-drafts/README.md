# スキルのドラフト（PH-07）

`.claude/skills/**` はサブエージェントが編集できない（CLAUDE.md §16、D-039）。そこで design 担当がこのディレクトリにドラフトを書き、オーケストレータが `.claude/skills/` に配置する。各ドラフトは、そのままコピーすれば有効なスキルになる完成形である（Claude Code 2.1.332 のスキルの仕様に合わせた）。

- 設計の元: `docs/harness/design.md` §16.4・§16.8・§16.10、`docs/harness/orchestration.md` §11・§15.2〜§15.5
- 本文の言語は `.claude/agents/*.md` に合わせて日本語にした。

## 1. 一覧と副作用

| スキル | ファイル | 起動 | `disable-model-invocation` | 副作用 |
|---|---|---|---|---|
| `/task <ID> [rehearsal]` | `task/SKILL.md` | ユーザーのみ | `true` | `plan set`（`PLAN.md`・`docs/plan/`）、決定ログ・backlog・compat への追記、サブエージェントの起動（コスト）、`.harness/` への記録、`git add`・`git commit` |
| `/batch [--worktree] [--t3] <ID...>` | `batch/SKILL.md`、`batch/t3-brief.md` | ユーザーのみ | `true` | `/task` と同じものに加えて、並列の起動、worktree の作成・取り込み・削除、T3（`fa-tester`）の起動 |
| `/review-task <ID> [rev-range] [観点]` | `review-task/SKILL.md` | ユーザーのみ | `true` | `fa-reviewer` の起動（コスト）と、SubagentStop による `.harness/` への記録。リポジトリは変えない |
| `/handoff [メモ]` | `handoff/SKILL.md` | ユーザーのみ | `true` | `.harness/handoff.md` の上書き（ローカル専用） |
| `/next` | `next/SKILL.md` | ユーザー / モデル | `false` | なし（読み取り専用） |
| `/plan-status [ID]` | `plan-status/SKILL.md` | ユーザー / モデル | `false` | なし（読み取り専用） |

**`disable-model-invocation: true` の理由**

- `/task`・`/batch`: 計画とコミットを変え、コストの大きいサブエージェントを起動する。design.md §16.8 で「ユーザーが起動したらコミットまで依頼されたとみなす」と定めたので、モデルの判断で起動させない。
- `/review-task`: リポジトリは変えないが、Sonnet のサブエージェントを起動し、記録を残す。§16.8 の起動者は「ユーザー」。
- `/handoff`: 前の引き継ぎを上書きする。セッションの区切りはユーザーが決める。
- `/next`・`/plan-status` は読み取り専用で、モデルが文脈を得るために起動してよい（§16.8 の「ユーザー / モデル」）。

`disable-model-invocation: true` のスキルは、説明文もモデルの文脈に載らない（スキル一覧の文字数を食わない）。Skill ツールからも起動できないので、`/task` は `/review-task` を呼ばず、レビュアーを Agent ツールで直接起動する。

**権限の指定**

- `/task`・`/batch` は `allowed-tools` で `git add` と `git commit` を許可する（スキルを起動したターンだけ有効。次にユーザーが発言すると解除される）。同じく `disallowed-tools` で `git push`、全体のステージ（`-A`・`--all`・`-u`・`-f`・`.`）、`commit -a`・`--amend`・`--no-verify` を拒否する。本文の規則（push しない、個人ファイルをステージしない）をそのターンの間だけ機械的に裏づけるもので、網羅はしていない（`git -C <dir> add -A` などは通る）。
- 読み取り専用の `/next`・`/plan-status` には `disallowed-tools` を付けない。付けると、`/task` の途中でモデルがこれらを起動したとき、同じターンの残りで `plan set` などが拒否されてしまうため。読み取り専用であることは本文で指示する。
- どのスキルにも `model` を書かない（§16.8。`/review-task` のモデルは `fa-reviewer` の定義のピン留めで決まる）。

**動的な文脈の注入（`!` + バッククォート）**

- `/next`・`/plan-status`・`/handoff` は、起動時に `./scripts/harness plan ...`・`git log`・`git status` の出力を本文に埋め込む。どれも `.claude/settings.json` の allow に入っていて、終了コード 0 で終わるものに限った（失敗するとスキルの起動自体が止まる。`plan lint` と `report show` は失敗しうるので、手順の中で実行させる）。
- 注入するコマンドに `$ARGUMENTS` は使っていない（引数の展開と注入の順序は公式に書かれていない）。
- 注入はセッションの作業ディレクトリで動く。Claude Code はリポジトリのルートで起動する前提とする。

**名前の衝突**

- Claude Code には、PR を作る `/batch` が同梱されている。プロジェクトのスキルは同名の同梱スキルより優先されるので、配置すると `/batch` はこのプロジェクトのもの（PR を作らず push しない）に置き換わる。意図したとおり。
- 組み込みの `/tasks`（バックグラウンドの作業の一覧）は `/task` とは別の名前で、衝突しない。

## 2. 配置の手順（オーケストレータ）

```sh
mkdir -p .claude/skills
for s in task next batch review-task plan-status handoff; do
  rm -rf ".claude/skills/$s"
  cp -R "docs/harness/skill-drafts/$s" ".claude/skills/$s"
done
```

1. 上の手順でコピーする（`batch/t3-brief.md` も一緒にコピーされる。この README はコピーしない）。
2. `/reload-skills`（または Claude Code の再起動）の後、`/skills` に 6 つが出ることを確かめる。
3. 3 章の検証をする。
4. `.claude/skills/`、design.md §16.8 の更新（5 章）、決定ログを 1 つのコミットにする。
5. 二重管理を避けるため、配置した後はドラフト（このディレクトリ）を削除することを勧める。以後スキルを直すときは、design 担当が再びここにドラフトを書き、オーケストレータが配置する。

## 3. 検証（`/task P0-03` の前に確かめること）

1. **frontmatter が厳密に解析できること。** frontmatter の YAML が解析できないと、スキルは**フィールドなしで読み込まれ**、`disable-model-invocation` が黙って外れる。`claude plugin validate` では検出できない場合がある（`argument-hint: [--worktree] ...` のように `[` で始まる値を引用符で囲まない誤りは、このドラフトの作成中に PyYAML では失敗したが、`claude plugin validate` は通した）。PyYAML がある環境なら次で確かめる。

   ```sh
   python3 -I -c 'import sys,yaml
   for p in sys.argv[1:]:
       fm=open(p).read().split("---\n",2)[1]; d=yaml.safe_load(fm)
       assert all(isinstance(d[k],str) for k in ("name","description","argument-hint")), p
       assert isinstance(d["disable-model-invocation"],bool), p
       print("ok", p, d["disable-model-invocation"])' .claude/skills/*/SKILL.md
   ```

2. **起動の区分。** 「使えるスキルは？」と尋ね、`/next` と `/plan-status` は説明つきで挙がり、`/task`・`/batch`・`/review-task`・`/handoff` は挙がらない（ユーザー専用）ことを確かめる。`/batch` の説明が「REG-n」「PR は作らず」を含む（同梱の `/batch` ではない）ことも見る。
3. **注入。** `/plan-status` と `/next` が `Shell command failed` なしに動く。
4. **前提。** `/agents` に `fa-*` の 5 つがある。セッションの開始時に `[harness] plan status` が表示される（ワークスペースを信頼していて、フックが動いている）。
5. **`/review-task` のフォーク。** コミット済みの範囲で `/review-task P0-03 HEAD~1..HEAD` を試し、次を確かめる。
   - 結果が同じターンで返る（`background: false`）。
   - `./scripts/harness report show P0-03 --role review` に新しい記録がある。これで、フォークしたスキルでも SubagentStart / SubagentStop フックが `fa-reviewer` として動いたことが分かる。
   - 記録が無ければ、フォークではフックが動かないか、`agent_type` が違う。6 章のフォールバックに切り替える。
6. **作業ツリー。** `git status` で、未追跡が `.vscode/` と `IDEATION.md` だけであること（配置を先にコミットしておく）。
7. **`/task P0-03 rehearsal`。** P0-03 は完了済み（2026-12-23）なので、`/task P0-03` だけでは「完了済み」と伝えて止まる。リハーサルで次を確かめる。
   - `plan set ... --dry-run` の差分が表示され、計画のファイルは変わらない。
   - `.harness/runs/P0-03/` に新しい `NNN-impl-brief.md`・`.json` と `NNN-impl-report.json` ができる（ゲートが記録する）。
   - `fa-implementer` が `model` なしで起動される。
   - T2 が実行され、コミットされない。最後に PH-11 の計測項目が報告される。
8. **実タスクでのパイロット。** リハーサルの後、未着手のタスクで `/task <ID>` を通す（PH-11 の 3 ケースはどれも完了済みなので、impl・docs・design の未着手タスクに差し替える必要がある。報告の「未解決の点」を参照）。

## 4. 設計判断と代替案

| 論点 | 採った案 | 代替案と、採らなかった理由 |
|---|---|---|
| `/batch` の並列の方式 | 既定は**共有の作業ツリーで編集範囲を分ける**（brief の `--scope` を必須にし、ゲートは `files_changed` で検査する）。`--worktree` で worktree に隔離するのはオプトイン | 既定を `isolation: "worktree"` にする（§16.8 の現在の記述）。サブエージェントはコミットできないので、worktree ごとにオーケストレータがコミットと cherry-pick をすることになり、手順と権限の確認が増える。worktree には `.ref/` と未コミットの変更が無い。実運用は共有ツリーで回っていて、D-038 と R-14 はそれを前提にしている。範囲が分けられない組や import の向きが絡む組だけ worktree を使う |
| `/review-task` の実行形態 | `context: fork` + `agent: fa-reviewer` + `background: false`（§16.8 のとおり）。レビュアー自身が `./scripts/harness plan show` で DoD を読む | メインセッションで `brief --role review` を作り、Agent ツールで `fa-reviewer` を起動する形。フックの動作は確実だが、オーケストレータの会話を経由するので、作成者の結論が混ざる余地がある。フォークは会話の履歴を持たないので独立性が高い。`harness brief` はレビュアーの allowlist の外で、注入での引数の展開順も未確認なので、DoD は `plan show` で取らせた。フックが動かなければこの代替案に切り替える（6 章） |
| `/task`・`/batch` の `allowed-tools` | `git add`・`git commit` を許可する | 許可しない（毎回確認が出る）。§16.8 で `/task` の起動はコミットまでの依頼と定めたので許可した。権限の扱いなので、不要なら 2 行を消すだけで動作は変わらない（確認が出るだけ） |
| 完了済みタスクでの動作確認 | `rehearsal`（`plan set --dry-run`、コミットなし） | 完了済みのタスクを `todo` に戻して流し直す。計画の履歴を汚すので採らない |
| T3 のラベル | `REG-<連番>`（既存の `.harness/runs/REG-1`・`REG-2` に合わせる。報告の `task` の形式チェックも通る） | 最後のタスクの ID を使う。T3 の記録がタスクの記録に混ざるので採らない |
| T3 の依頼文 | `batch/t3-brief.md`（スキルの補助ファイル）を埋めて渡す | `harness brief` に T3 用の役割を足す（CLI の変更が要る。PH-10 以降の改善候補） |

## 5. `docs/harness/design.md` §16.8 への反映案

```diff
 | スキル | 起動するのは | 内容 |
 |---|---|---|
-| `/task <ID>` | ユーザー（`disable-model-invocation: true`） | §16.4 のパイプラインをメインセッションで実行する。最後に PLAN.md を更新してコミットする（push はしない） |
-| `/next` | ユーザー / モデル | 着手できるタスク、担当、並列化の候補を示す |
-| `/batch <ID...>` | ユーザー | 独立したタスクを `isolation: "worktree"` で並列に実行し、オーケストレータがマージする |
-| `/review-task <ID>` | ユーザー | `context: fork` + `agent: fa-reviewer` で、現在の差分を独立にレビューする（スキルに `model` は書かない） |
-| `/plan-status` | ユーザー / モデル | 進捗サマリと `plan lint` の結果 |
-| `/handoff` | ユーザー | 次のセッション向けの引き継ぎを `.harness/handoff.md` に書く（SessionStart で表示される） |
+| `/task <ID> [rehearsal]` | ユーザー（`disable-model-invocation: true`） | §16.4 のパイプライン（`orchestration.md` §15.5 のリスク区分と T2 を含む）をメインセッションで実行する。最後に PLAN.md を更新してコミットする（push はしない）。`rehearsal` は完了済みのタスクで、状態とコミットを変えずに流す |
+| `/next` | ユーザー / モデル | 着手できるタスク、担当、リスク区分、編集範囲と、範囲が重ならない並列の組を示す（読み取り専用） |
+| `/batch [--worktree] [--t3] <ID...>` | ユーザー（`disable-model-invocation: true`） | 独立したタスクを 1 ウェーブとして並列に実行し、T2 の後にタスクごとにコミットする。既定は共有の作業ツリーで編集範囲を分け（brief の `--scope` は必須）、`--worktree` で `isolation: "worktree"` に隔離してオーケストレータが取り込む。`--t3` で T3（`fa-tester`、ラベル `REG-<n>`）も行う。Claude Code 同梱の `/batch` を置き換える（PR を作らない） |
+| `/review-task <ID> [rev-range] [観点]` | ユーザー（`disable-model-invocation: true`） | `context: fork` + `agent: fa-reviewer` + `background: false` で、作業ツリーの差分（またはリビジョン範囲）を独立にレビューする。DoD はレビュアーが `plan show` で読む（スキルに `model` は書かない） |
+| `/plan-status [ID]` | ユーザー / モデル | 進捗サマリ、着手中・ブロック中のタスク、`plan lint` の結果、`.harness` の最近の実行記録（読み取り専用） |
+| `/handoff [メモ]` | ユーザー（`disable-model-invocation: true`） | 次のセッション向けの引き継ぎを `.harness/handoff.md` に書く（SessionStart が先頭 4,000 バイトを表示するので 3,500 バイト以内） |

 - ユーザーが `/task` を起動した場合、そのタスクについてパイプライン全体（コミットまで）の実行を依頼されたものとして扱う。
+- `/task`・`/batch` は `allowed-tools` で `git add`・`git commit` を許可し、`disallowed-tools` で `git push`・全体のステージ・`--amend`・`--no-verify` を拒否する（起動したターンの間だけ）。読み取り専用のスキルには `disallowed-tools` を付けない（同じターンの後続の作業まで拒否してしまうため）。
+- frontmatter の YAML が解析できないとスキルはフィールドなしで読み込まれ、`disable-model-invocation` が外れる。`[` で始まる `argument-hint` は引用符で囲む。
 - 保存済みワークフロー（`.claude/workflows/*.js`。`/<name> [json]` で起動）は、`agent()` で fa-* エージェントとピン留めしたモデルを使えることを PH-08 で確認してから採用する。
```

§16.2 の構成図の `skills/` の行は、`task / next / batch（t3-brief.md）/ review-task / plan-status / handoff` とする。

## 6. フォールバック

- **フォークでフックが動かない場合（`/review-task`）**: frontmatter から `context`・`agent`・`background` を外し、本文を「`./scripts/harness brief <ID> --role review` を実行し、出力に重点観点（とリビジョン範囲）を足して、Agent ツールで `subagent_type: "fa-reviewer"`（`model` なし）として起動する。完了後に `./scripts/harness report show <ID> --role review` で記録を確かめ、指摘を重大度別に示す。作成者の結論は渡さない」に置き換える。
- **`git add`・`git commit` の事前許可が不要な場合**: `/task`・`/batch` の `allowed-tools` の 2 行を消す（確認が出るようになるだけ）。
- **注入が失敗する場合**（リポジトリのルート以外で起動したなど）: Claude Code をリポジトリのルートで起動し直す。
