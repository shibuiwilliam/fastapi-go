# 決定ログ（Decision Log）

索引は [`PLAN.md`](../../PLAN.md)。追記専用（既存の行の「決定」は書き換えない）。

| ID | 日付 | 決定 | 理由 / 備考 |
|---|---|---|---|
| D-001 | 2026-12-23 | モジュールパスを `github.com/shibuiwilliam/fastapi-go`、ルートパッケージ名を `fastapi` にする | origin のリモートに合わせた。利用者は `fastapi.Get(...)` と書ける |
| D-002 | 2026-12-23 | 入力は「struct + タグ」で宣言し、ハンドラは `func(ctx, In) (Out, error)` のジェネリクスにする | Go の反射では関数の引数名が取れない。struct のフィールド名とタグは取れて、型安全と OpenAPI 生成を両立できる。P0-05 で検証する |
| D-003 | 2026-12-23 | DI は型をキーに解決する（プロバイダ関数と struct 依存の 2 種類） | Go では関数値をフィールドに結び付けられない。型キーにすると overrides とキャッシュのキーが自然に決まる。同じ型で意味が異なる依存は名前付き型で区別する |
| D-004 | 2026-12-23 | ASGI の代わりに `net/http` の `http.Handler` を境界にする | エコシステムと互換になる。HTTP/1.1・HTTP/2・h2c（Go 1.24 以降の `http.Protocols`）を stdlib で扱える |
| D-005 | 2026-12-23 | WebSocket は自前で実装する（`internal/wsproto`） | コアの依存をゼロにでき、uvicorn の意味論（denial response、ping の RTT、1012、close 待ち）を細かく制御できる。Autobahn で品質を担保する |
| D-006 | 2026-12-23 | コアは標準ライブラリのみにし、拡張パッケージだけ限定的に依存を許す | CLAUDE.md §12 の依存ポリシーを参照。depguard で強制する |
| D-007 | 2026-12-23 | GraphQL のパースとバリデーションは gqlparser に任せ、実行器は自前で実装する（暫定） | 仕様準拠のパーサとバリデータは実績のあるものを使い、並列実行と DI 統合は自前で作る。P10-01 で確定する |
| D-008 | 2026-12-23 | gRPC は grpc-go と protobuf-go を使い、コードファーストの記述子を動的に生成する（暫定） | プロトコルを再実装する価値は低い。FastAPI 流の「型からスキーマ」を protobuf に適用する。P11-01 で確定する |
| D-009 | 2026-12-23 | `encoding/json/v2` は使わない | Go 1.26 でも GOEXPERIMENT のまま。`internal/jsonx` で抽象化しておき、将来差し替えられるようにする |
| D-010 | 2026-12-23 | ミドルウェアの順序は FastAPI に合わせる（`AddMiddleware` で後から追加したものほど外側） | FastAPI のパリティを優先する。混乱を避けるため `Use` は提供しない |
| D-011 | 2026-12-23 | API ルートでは HEAD を自動追加しない（405 を返す）。`AddRoute`（Starlette 相当）では追加する | FastAPI の実挙動に合わせた（検証済み） |
| D-012 | 2026-12-23 | Go の最小バージョンを 1.25 にする | Go がサポートする最新 2 リリースに合わせた。iter、`omitzero`、`http.Protocols`、`WaitGroup.Go`、`synctest` を使える |
| D-013 | 2026-12-23 | ルートマッチは登録順を優先する（trie は候補の絞り込みにだけ使う） | Starlette の意味論（先に登録したものが勝つ）を保ちつつ高速化する |
| D-014 | 2026-12-23 | 参照実装を固定 commit で `.ref/` に置き、調査ノートを `docs/reference/` に置く | 再現性を確保し、将来のセッションでも知識を引き継げるようにする |
| D-015 | 2026-12-23 | `uvicorn --reload` は `fastapi-go dev`（再ビルドと再起動、listener の fd を引き継ぐ）で提供する | Go はコンパイル言語なので import string によるリロードが成立しない |
| D-016 | 2026-12-23 | 開発はサブエージェントで進め、モデルを次のように割り当てる。<br>・設計: Opus 5.5<br>・開発・実装・レビュー・テスト: Sonnet 5.5<br>・ドキュメント執筆: Haiku 5.5<br>メインセッションがオーケストレータを務め、`PLAN.md` を更新する | ユーザーの指示による。運用手順は CLAUDE.md §15 を参照。各タスクの担当は `agent:` で示す |
| D-017 | 2026-12-23 | サブエージェント開発のための開発ハーネスを、次の 4 層で作る。<br>・エージェント定義<br>・スキル<br>・フック<br>・ハーネス CLI（`tools/harness`、Go・stdlib のみ） | ユーザーの指示による。決定的な処理（PLAN.md の更新、依頼文の生成、レポートの検証、スコープ検査、品質ゲート）をコードに寄せ、規則はフックと権限で強制する。設計は CLAUDE.md §16 |
| D-018 | 2026-12-23 | モデルはエージェント定義の frontmatter でフル ID にピン留めし、呼び出し時の `model` は permissions（`Agent(model:…)` の deny）で禁止する | 公式ドキュメントを確認した結果（2026-12-23）による。<br>・エイリアス `opus` / `sonnet` は 5.6 系に解決されうる<br>・呼び出し時の `model` は frontmatter を上書きする<br>これで「Opus 5.5 / Sonnet 5.5 / Haiku 5.5」を確実に守る。ID の有効性は PH-01 で確認する |
| D-019 | 2026-12-23 | PLAN.md の保護は permissions ではなく PreToolUse フック（`agent_id` / `agent_type` で判定）で行う | permissions はオーケストレータにも効いてしまうため。サブエージェントの呼び出しにはフック入力で役割の情報が付く |
| D-020 | 2026-12-23 | フックは Go（`harness hook <event>`）で実装し、fail-open にする | jq などの外部コマンドに依存しないため。ハーネス自体の不具合で開発が止まるのを避けるため |
| D-021 | 2026-12-23 | 実行記録は `.harness/`（gitignore）に置き、永続的な判断は決定ログに書く | 記録でリポジトリが肥大化するのを避けつつ、セッションをまたいだ引き継ぎ（handoff）を可能にする |
| D-022 | 2026-12-23 | フル ID（`claude-opus-5-5` / `claude-sonnet-5-5` / `claude-haiku-5-5`）でのピン留めは有効。代替方法は不要 | PH-01 のスモークテストで、5 種すべてがシステムプロンプト上で意図どおりのモデルとして動くことを確認した（R-11 の確認項目を消化） |
| D-023 | 2026-12-23 | harness の `plan` の解釈規則を次のとおり定める。<br>・`deps:` の `Mn` は、最後のマイルストーンが Mn 以下のフェーズの全タスクが完了したら満たされたとみなす<br>・`[-]`（取りやめ）のタスクは進捗サマリの総数から除き、依存元からは満たされたものとして扱う<br>・完了日は行末の備考の先頭（`（YYYY-MM-DD 完了。…）`）に置く | PH-03 の実装とレビューで確認した。CLAUDE.md §13 に規定がなかったため明文化する |
| D-024 | 2026-12-23 | pydantic の参照版を v2.14.4（`1642a81`、pydantic-core 2.50.5）に固定する。pydantic-core は pydantic リポジトリ内のサブツリーで、`.ref/pydantic-core` はそこへの symlink とする | FastAPI 0.168.4 の `uv.lock` が固定している版に合わせた（P0-08） |
| D-025 | 2026-12-23 | `schema/` は pydantic の Python モード（`validate_python(value, from_attributes=True)`、lax）の意味論と文言を再現する。モデルの型エラーは常に `model_attributes_type` とする | FastAPI が実際にそう呼んでいるため。JSON 用の文言を使うと 422 が一致しない |
| D-026 | 2026-12-23 | 全モデルについて validation 用と serialization 用の 2 つのスキーマを生成し、pydantic と同じ名前割り当て（候補を順に試し、スキーマ等価で `-Input` / `-Output` を決める）に従う（Q-07 への回答案） | 差が出る条件を個別に判定する仕組みを作るより、pydantic の挙動をそのまま再現するほうが確実 |
| D-027 | 2026-12-23 | **【暫定・ユーザー確認待ち】** 互換方針の 4 点を、P0-08 の推奨案で暫定採用する。<br>・D1: Go の固定長整数と float32 の範囲外は、型の上限・下限を ctx にした `less_than_equal` / `greater_than_equal` で報告し、JSON Schema に暗黙の上限・下限は出さない<br>・D2: `enum:"a,b"` タグは Literal 相当（`literal_error`、インライン `enum`）、列挙インタフェースを実装した名前付き型は Enum 相当（`enum` エラー、`$defs` + `$ref`）<br>・D3: JSON body の `NaN` / `Infinity` / `-Infinity` は再現せず `json_invalid` にする（`1e400` は ±Inf として受理）。`docs/compat.md` に記録する<br>・D4: `pattern` の `\d` `\w` `\s` はコンパイル時に Unicode クラスへ置き換える（ctx と OpenAPI には元の文字列を出す） | 詳細は `docs/reference/pydantic.md` と P0-08 の報告。P1-03 / P1-05 / P1-07 の着手前にユーザーへ確認する |
| D-028 | 2026-12-23 | P0-05 で公開 API を `docs/design/api.md` のとおり確定する（ハンドラ `func(ctx, In) (Out, error)`、タグ仕様、DI 規則、レスポンス、例外、オプション型）。CLAUDE.md §5 の変更点 C-1〜C-14 は api.md §11 を正とする | スタブ実装と examples 6 本のコンパイルで検証済み。C-1・C-2・C-3・C-13 はユーザーが推奨案を承認（2026-12-23）。残りは api.md の案どおり |
| D-029 | 2026-12-23 | 複数レベルのオプションは封印インタフェースと合成インタフェース（`Option` / `GroupOption` / `DocOption`）で表す | 誤ったレベルへの指定がコンパイルエラーになることを確認した（C-4〜C-6） |
| D-030 | 2026-12-23 | プロバイダ登録は `Provide`（T, error）/ `ProvideWithCleanup`（T, Cleanup, error）/ `ProvideValue` / `ProvideSecurity`、override は `Override` / `OverrideWithCleanup` / `OverrideValue` / `ClearOverride` とする。セキュリティスキームは `SecurityScheme[T]` を実装して `ProvideSecurity` で登録する | Go では戻り値が 2 値の関数と 3 値の関数を 1 つの登録関数で型推論できないため。ユーザー承認済み（C-1、C-2） |
| D-031 | 2026-12-23 | `Cleanup` は nil で現在のエラーを保ち、非 nil で置き換える。握りつぶしは提供しない。`docs/compat.md` に「yield 依存で例外を握りつぶした場合のログの違い」を記録する | FastAPI でも握りつぶすと 500 になる。ユーザー承認済み（C-3） |
| D-032 | 2026-12-23 | 統一ハンドラは成立する。共通の `name` タグは設けず、`Out` の最上位ポインタは REST では `T` として文書化する。`Responder` は `WriteResponse(w, r) error`、`Request` は `*http.Request` を埋め込む | Q-04 を閉じる（C-12〜C-14）。ユーザー承認済み（C-13） |
| D-033 | 2026-12-23 | `CLAUDE.md` をスタブ方式で分割する。番号付きの見出しをすべて残し、移動した節は要点と移動先へのリンクにする。移動先も元の節番号を使い、本文は逐語で移す。`CLAUDE.md` の上限は 300 行とする | サブエージェントが毎回全文を読むコストを下げつつ、既存の「CLAUDE.md §N」参照を壊さないため。PH-09 で 1,018 行 → 296 行。欠落がないことは行単位・ブロック単位で機械的に確認した（本書 §4.4）。Q-08 を閉じ、R-12 に対応する |
| D-034 | 2026-12-23 | 文書の入口を `docs/README.md` とし、`@` インポートは使わない。読む順序は「CLAUDE.md（自動）→ 依頼文の参照 → `docs/README.md` §1 → 該当ファイルの該当節」とする | `@` は全文を毎回読み込むので分割の意味がなくなる。作業の種類ごとの必読の表は `docs/README.md` §1 だけに置き、食い違いを防ぐ |
| D-035 | 2026-12-23 | 移動先を次のとおりとする。§1 の全文・§4・§6・§7 → `docs/design/architecture.md`、§5 → `docs/design/api.md` 付録 A、§8 → `docs/design/graphql.md`、§9 → `docs/design/grpc.md`、§2 の後半 → `docs/README.md` §2、冒頭の体制の要約・§11 の後半・§15.2〜§15.4 → `docs/harness/orchestration.md`、§16（§16.6 以外）→ `docs/harness/design.md` | 読む人と時期で分けた（設計・実装は design/、オーケストレータとハーネスは harness/）。§16.6・§15.1・§3・§10・§12〜§14 は全員が毎回必要なので残した。PLAN.md の PH-09 にあった案（§15〜§16 → `docs/harness/README.md`）からは、運用ガイド（PH-12）と分けるために変えた |
| D-036 | 2026-12-23 | PLAN.md を索引と `docs/plan/`（`tasks-<Phase>.md`、`decisions.md`、`risks.md`）に分ける構造と、harness・フック・scope の要件を本書 §5 のとおりとする。`docs/plan/**` は `PLAN.md` と同じくオーケストレータだけが編集し、fa-docwriter の許可からも除く。決定ログは追記専用とし、暫定の決定の確定・撤回は新しい ID で記録する。物理的な分割は PH-13 で harness が対応してから行う | 普段の作業に要るのは索引と担当タスクだけで、ID からファイルが決まるフェーズ単位の分割がもっとも単純。harness の単一ファイル形式との両対応で、移行を 1 コミットで安全に行える |
| D-037 | 2026-12-23 | `internal/multipart` と compat の対象とする python-multipart の版を 0.0.37（`compat/python/uv.lock` の固定版）とする | 挙動は版によって変わる（0.0.20 / 0.0.27 / 0.0.36 とはコーパスの 100 件超で差が出る）。golden は実物の Starlette + python-multipart から生成している（P1-12） |
| D-038 | 2026-12-23 | SubagentStop ゲートの検査対象は、そのエージェントがレポートの `files_changed` に書いたファイルに限る（ツリー全体の差分は見ない）。手動の `scope check` は従来どおり全体を検査する | 共有ツリーで並列に動く他のエージェントの変更を誤検出して差し戻す問題が実運用で発生したため（PH-05）。自己申告に依存するので、全体検査とレビュー工程で補う |
| D-039 | 2026-12-23 | サブエージェントは `.claude/settings.json`・`.claude/settings.local.json`・`.claude/agents/**`・`.claude/skills/**`・`.claude/workflows/**`・`.git/**` を編集できない（PreToolUse ガードと SubagentStop のスコープ検査で拒否）。`.claude/worktrees/**` は対象外。これらの編集が必要なタスクはオーケストレータ（`main`）が行う | フックの配線とエージェント定義の改変は、ガード自身の無効化につながるため（PH-05 のレビューで指摘）。ガードは「協調的なエージェントの事故」を防ぐ層であり、敵対的回避は permissions.deny・スコープ検査・レビューとの三層で補う |
| D-040 | 2026-12-23 | permessage-deflate の window bits は、`server_max_window_bits=N`（N<15）を「文脈なしで 2^N バイト以下のメッセージだけ圧縮し、それ以外は非圧縮」で守り、`client_max_window_bits` は受け入れて応答に含めない。不正・未知のパラメータはそのオファーを拒否して次を試す | stdlib の `compress/flate` は窓サイズを指定できない。RFC 7692 §7.1.2 の範囲内で安全（P9-02） |
| D-041 | 2026-12-23 | `openapi.Schema` の任意文字列（title、description、pattern、format ほか）は `*string`（nil=省略、空文字=`""` を出力）。それ以外のモデルは `string`（空=省略）。生成器（P4-02）は raw の `*Map[any]` で組み立てて `DocumentFromMap` を使うことを基本とする | FastAPI は `Field(description="")` で `components.schemas` に空文字を出す一方、ルート単位の空 summary/description は落とす（P4-01 で実測） |
| D-042 | 2026-12-23 | compat の Python 側 Starlette は、参照 commit（`a82d635`）に合わせる。現状の `compat/python/uv.lock` は 1.10.0 の wheel で、重複 `Content-Disposition` の検査が無い | `internal/multipart` の golden は参照 commit のソースから生成しているため。揃える作業は P2-15（チュートリアル互換テスト）の準備で行う |
| D-043 | 2026-12-23 | BackgroundTasks はリクエスト ctx に載せる「after-response sink」（`internal/afterresp`）で App 層が実行する。`Responder` の契約は変えない。sink があれば `runBackground` はタスクを渡して即戻り、無ければ同期実行する。App 層は追跡付き goroutine で Background を逐次実行し、その後 request スコープのクリーンアップを行う（ctx は `WithoutCancel` と App の shutdown ctx の合成、失敗は `srverr.Reporter`/ログへ、fastapitest は 1 リクエストごとにレジストリの drain を待つ） | net/http は chunked/HTTP2 でハンドラが戻るまで終端を送らないので、同期実行だとストリームの終了が Background の完了まで遅れる。CLAUDE.md §7.5 と整合（P5-03 のレビュー）。実装は P2-08 |
| D-044 | 2026-12-23 | クライアント切断後も Background を実行する（producer のエラー・panic・Content-Length 違反のときは実行しない） | uvicorn は HTTP で ASGI spec_version 2.3 を渡し、Starlette の 2.3 分岐は stream をキャンセルしたあと `await self.background()` を実行するため。ダウンロード後の一時ファイル削除などが漏れるのを防ぐ（P5-03） |
| D-045 | 2026-12-23 | タイムゾーンなしの datetime は、専用の番兵 `*time.Location`（`schema.NaiveLocation`）を持つ `time.Time` で表し、出力ではオフセットを付けない | naive と `Z`（UTC）を区別できないとレスポンス JSON が FastAPI と変わるため（互換性の優先順位 2）（P1-03 のレビュー） |
| D-046 | 2026-12-23 | float32 の NaN/Inf は float64 と同じく受理し、有限で範囲外の値だけ `less_than_equal`/`greater_than_equal` にする（D-027 D1 の確定: 固定長整数の範囲外も同じ報告形式） | float32 は NaN/Inf を表現できるため（P1-03 のレビュー F7） |
| D-047 | 2026-12-23 | 非 string の `enum` タグ（Literal）を文字列由来の入力（path/query/header/cookie/form）に付けると、pydantic の `Literal[1]` と同様に常に `literal_error` になる。この組み合わせは P2-06 の Build で診断する | 互換としては正しいが利用者が気付けないため（P1-03 のレビュー F2） |
