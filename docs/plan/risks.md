# Open Questions / Risks

索引は [`PLAN.md`](../../PLAN.md)。

## Open Questions
| ID | 質問 | 決める時期 | 現時点の方針 |
|---|---|---|---|
| Q-01 | `server` ヘッダの既定値（`uvicorn` にするか、`fastapi-go` にするか） | P8-05 | パリティより正確さを重視して `fastapi-go` に傾いている。`--no-server-header` で消せるようにする |
| Q-02 | FastAPI の「キャッシュ済みの依存のパラメータエラーを重複して報告する」挙動を再現するか | P3-03 | 422 の detail 配列が観測可能なので、再現する方向で検討する |
| Q-03 | （解決済み: D-076。既定は逐次、並列はオプトイン）依存の並列解決をデフォルトで有効にするか | P3-09 | まずオプトインで実装し、ベンチマークで決める |
| Q-04 | 統一ハンドラでタグが 3 種類（`path` / `pb` / `arg`）並ぶ記述性の問題 | P0-05 | 共通タグ（`name`）で名前を共有する案を検討する（D-032 で解決: 共通タグは設けない） |
| Q-05 | 性能目標の具体値（スループットの倍率、allocs/op） | P13-01 | 代表シナリオで FastAPI + uvicorn の 10 倍以上、hello world で 10 allocs/op 以下。**P13-01 の結果（D-110）: allocs/op は達成（8）、10 倍は未達（1 プロセス比 1.3〜5.8 倍。フレームワークだけなら 23〜36 倍）。P13-02 で最適化し、静かな Linux で再測定してから主張する** |
| Q-06 | `include_router` の live inclusion をどこまで再現するか（Build 後のルート追加） | P2-11 | atomic 差し替えで対応する。コストが大きければ「Build 前のみ」に縮める |
| Q-07 | （解決済み: D-086）Pydantic の `-Input` / `-Output` 分離の判定を Go でどう再現するか（computed fields がない） | P1-07 | `omitempty` やシリアライザのカスタマイズが validation モードと serialization モードで差を生む場合だけ分離する（D-026 で回答案を記録。P1-07 で確定） |
| Q-08 | （解決済み: D-033。2026-12-23 にユーザーが指示）CLAUDE.md を分割してスリムにするか（サブエージェントが毎回全文を読み込むコスト） | PH-09（P0-05 の後） | 分割する方向。**ユーザーの承認を得てから**実施する |
| Q-09 | 保存済みワークフローで fa-* エージェントとピン留めモデルを使えるか | PH-08 | 使えなければスキル（`/task`、`/batch`）だけで運用する |
| Q-10 | SubagentStop で差し戻したとき、連続差し戻しの上限やタイムアウトをどう扱うか | PH-05 / PH-11 | JSON の `decision: "block"` を使う。上限に達したらオーケストレータに委ね、パイロットで調整する |
| Q-11 | （解決済み: D-073。2026-12-23 にユーザーが「推奨を用いる」と決定）ユニオン型の公開 API（U-1: `schema.Union2..Union8` ジェネリクス値型 + 候補数上限 8、U-2: アクセサ `Value()`/`GetN()`/`SetN()`/`IsZero`、U-3: 判別子を使用箇所タグ + メンバー側の印の両方） | P1-17 着手前 | `docs/design/union.md` §2・§3・§12 の推奨案で暫定進行。D-027 D1〜D4 と併せてユーザーに確認する。変更が必要なら P1-17 以降で吸収する |
| Q-12 | （解決済み: D-073。2026-12-23 にユーザーが決定。**案 A を採用**。実装は P6-07）`security.HTTPBearer` と `HTTPDigest` が同じ `*HTTPAuthorizationCredentials` を供給して 1 つの registry で衝突する（同じ scope に `HTTPBearer{SchemeName:"A"}` と `HTTPBearer{SchemeName:"B"}` を併用できない）。案 A: `HTTPBearer[T ~struct{Scheme, Credentials string}]` で資格情報の型を型パラメータにする（`*T` を供給。約 1.5〜2 時間）、案 B: `HTTPDigest` に専用の名前付き型を持たせる（約 30 分。同じ scope の 2 つの bearer は不可） | P6-03 着手前 | 案 A を推奨（P6-01 のレビュー）。公開 API の変更なのでユーザーに確認する |
| Q-13 | （解決済み: D-073。2026-12-23 にユーザーが決定。既定は FastAPI と同じ無制限のまま、opt-in の `SafeLimits()` を P5-11 で追加）Go 向けの安全な既定（`fastapi.SafeLimits()` のような opt-in: 例 `MaxBodySize` 100 MiB、フォームのファイル数・フィールド数を減らす）を提供するか。`MaxFormFiles`/`MaxFormFields` の既定を下げると Starlette から逸脱する | P5 完了後 | 既定は FastAPI と同じ無制限のまま、opt-in の拡張を検討し、アップロードの例に記載する（P5-01、P5-02 のレビュー）。ユーザーに確認する |
| Q-14 | （解決済み: D-072。2026-12-23 にユーザーが決定: 英語を主とし日本語を追加、GitHub Pages、mkdocs-material。**SECURITY の連絡先とカスタムドメインは D-075 で不要と確定**）公開ドキュメントの言語。日本語を先に書き（`site/docs/ja/`）、英語版は任意の P14-29 にするか、最初から英語（または両方）にするか。あわせて、サイト生成器（mkdocs-material を想定）、公開先（GitHub Pages）、ライセンス・連絡先（SECURITY の窓口）をユーザーに確認する | P14-01 着手前 | 日本語を先に書く案で暫定進行する（`CLAUDE.md` §12 の言語規則と、現在の利用者が日本語であることに合わせる）。構造は言語に依存しないので、変更は翻訳の追加で吸収できる。ユーザーに確認する |
| Q-15 | GraphQL の公開 API の判断 G-1〜G-5（`docs/design/graphql.md` §8.11.1）。G-1: 入力で使える注入型を `HTTPConnection` と `SecurityScopes` に限る。G-2: フィールドリゾルバのメソッドは `graphql.Method` で明示登録（自動検出しない）。G-3: 名前は camelCase、`[]T` は `[T!]!`。G-4: facadegen の検査 3 を緩め `core/export*.go` に限り `//fastapi:internal` を許す。G-5: GraphQL over HTTP は 2024 年版のステータス | P10-02 着手前 | すべて推奨案で暫定進行（D-094）。ユーザーに確認する。変更が必要なら P10-02〜P10-05 で吸収する |
| Q-16 | gRPC の公開 API と依存の判断 RPC-1〜RPC-5（`docs/design/grpc.md` §9.19）。RPC-1: GraphQL と core の橋を共有し (A)〜(E) を足す（G-4 が前提）。RPC-2: `grpcx.Of(app)`・`pb.RegisterXServer(grpcx.Of(app), impl)`・コードファーストの 4 種類・`NativeServer`（CLAUDE.md §9 の `grpcx.Register` は型推論できないので採らない）。RPC-3: grpc-go v1.84.1 に固定（v1.85+ は go 1.26 必須）、`google.golang.org/genproto/googleapis/rpc` を許可、grpcx はルートと同じモジュール。RPC-4: 注入型は `HTTPConnection` と `SecurityScopes` だけ。RPC-5: 未処理のエラーは `Unknown` + `err.Error()`。**追加 RPC-6（P11-10。D-115）**: gRPC-Web を同じポートで既定で有効にする（`GRPCWeb(on bool)`、既定 true）。推奨は既定 true のまま | P11-02 着手前 | すべて推奨案で暫定進行（D-095）。ユーザーに確認する。G-4 が却下されたら GraphQL と一緒に決め直す |
| Q-17 | 公開 API の総点検（`docs/design/api-review.md`）の判断 AR-1〜AR-3。AR-1: 互換性方針（v0.x は minor で壊しうる・patch では壊さない、安定トラックと実験トラック、`schema` のエンジン API は Unstable 表示、単一モジュール）を `api.md` に入れる。AR-2: 破壊的変更 A1〜A3・B1〜B9 を v0.1.0 の前に一括で行う（A は必須、B1〜B6・B9 は推奨、B7・B8 は任意）。AR-3: `graphql`・`grpcx` の API（Q-15・Q-16）を v0.1.0 では実験トラックと表示し確定を v0.2 に送る | P13-10 着手前 | すべて推奨案で暫定進行（D-109）。ユーザーに確認する。変更が必要なら P13-10〜P13-13 で吸収する |
| Q-18 | コントリビューター・公開ファイルの判断 OQ-1〜OQ-8（`docs/design/contributing-docs.md` §13）。OQ-1: 行動規範は Contributor Covenant 3.0（代替 2.1）。OQ-2: GitHub には行動規範違反を非公開でメンテナに伝える手段が個人リポジトリに無い（reported content は組織のみ）。推奨は D-075 のまま GitHub の手段と公開 Issue だけにして制約を本文に書く（代替: 組織へ移す＝module パスが変わる、連絡先を足す＝D-075 の変更）。OQ-3: SECURITY に「7 日以内の受領を目指す（best effort）」。OQ-4: GitHub Discussions を有効にして Q&A を窓口にする。OQ-5: CLA・DCO は求めない。OQ-6: ルートの公開ファイルは英語だけ。OQ-7: AI 利用の開示は任意。OQ-8: squash merge のみ、ブランチ保護は当面かけない。さらに P14-28 では、private vulnerability reporting と Discussions の有効化、`unified` の履歴の扱い（D-121）をユーザーに頼む | P14-25 の着手前（P14-28 までに） | すべて推奨案で暫定進行（D-120）。ユーザーに確認する |

## Risks
| ID | リスク | 影響 | 対策 |
|---|---|---|---|
| R-01 | Pydantic のエラー文言と JSON Schema を完全に一致させる作業量が大きい | M1・M2 の遅延 | P0-08 でメッセージ表を一元化し、compat の golden で自動検証する |
| R-02 | 反射によるオーバーヘッド | 性能目標を達成できない | コンパイル済みのプランを使い、ホットパスのベンチマークを常に監視する。必要ならコード生成をオプションで追加する |
| R-03 | grpc-go の `ServeHTTP` は性能が低い | gRPC の性能 | 専用ポートモードを用意する（P11-02） |
| R-04 | 自前の WebSocket 実装の品質 | 相互運用性の問題 | Autobahn、fuzz テスト、主要なクライアントでの結合テストで担保する |
| R-05 | スコープが巨大 | 未完成のまま終わる | マイルストーン順に進め、GraphQL と gRPC は M3 の後にする。各 M で動くものを維持する |
| R-06 | 参照実装の更新（FastAPI のリリースは頻繁） | 追従コスト | commit を固定し、更新は決定ログに記録して計画的に行う |
| R-07 | サブエージェントに渡す情報が不足する。報告を鵜呑みにしてしまう | 手戻り、品質の低下 | CLAUDE.md §15 の依頼テンプレートで情報を渡す。レビューは別インスタンスで行う。オーケストレータ自身が `make test lint` を実行して検証する |
| R-08 | Haiku が書いたドキュメントの技術的な不正確さ | 利用者の誤解 | API の挙動に触れる文書は Sonnet の review を必須にする。事実関係（シグネチャ、既定値）はオーケストレータが依頼文で与える |
| R-09 | 並列実装エージェント同士の編集の競合 | マージのコスト | 並列で実装するときは `isolation: "worktree"` を使い、依存しないパッケージ単位で分割する。マージはオーケストレータが行う |
| R-10 | ハーネス（フック）の不具合で開発が止まる、あるいは誤って通してしまう | 作業停止、または規則違反の見逃し | フックは fail-open にして警告を出す。判定ロジックはテーブルテストで担保する。PH-11 のパイロットで実地検証する |
| R-11 | モデル ID の無効化、エイリアスの解決先の変更 | 意図しないモデルで実行される | フル ID でピン留めし、呼び出し時の指定は deny する。PH-01 のスモークテストで実際のモデルを確認する。変更があれば決定ログに記録する |
| R-12 | CLAUDE.md が長大（800 行超）で、サブエージェントのたびにコンテキストを消費する | コストの増加、指示が埋もれる | PH-09 で分割した（D-033。1,018 行 → 296 行） |
| R-13 | 検証エラーの件数に上限が無く、巨大な body（全要素が不正な配列など）で 422 のメモリが body の 60〜100 倍に膨らむ（FastAPI の `max_body_size` は既定で無制限） | メモリ枯渇（DoS） | P2-07 の body 処理で、エラー件数の上限（`MaxValidationErrors` 相当）と `max_body_size` の既定値を検討する。打ち切る場合は `docs/compat.md` に記録する（P1-04 のレビュー） |
| R-14 | 同時に多数のエージェントが同じ作業ツリーを編集するため、他者の作業中ファイルでビルドや検証が一時的に失敗する | 検証の誤判定、作業の待ち | SubagentStop ゲートは `files_changed` だけを検査する（D-038）。検証は自分の範囲のパッケージ単位で行い、オーケストレータが全体の `go build`/`go test`/`make lint` で最終確認してからコミットする。必要なら `isolation: "worktree"` を使う |
| R-15 | grpc-go の `go` 指示が本プロジェクトの最低版（go 1.25）を追い越す（telemetry の otel 更新で grpc が引き上げられる場合を含む） | ビルドできなくなる | grpc-go を v1.84.1 に固定する。依存更新（`go get -u`）の前に `go.mod` の `go` 行が変わらないか確認する |
| R-16 | grpcx が使う grpc-go の API の一部が EXPERIMENTAL | 更新で壊れる | 使う API を grpc.md に列挙し、固定した版で結合テストを回す。更新は決定ログに記録する |
| R-17 | net/http の HTTP/2 は grpc-go のネイティブより遅い（R-03 を更新: 同一ポートは自前トランスポートで ServeHTTP より速い。専用ポートはネイティブ） | gRPC の性能 | 専用ポートモードを推奨し、ベンチマークで比較を公開する（P13-01） |
