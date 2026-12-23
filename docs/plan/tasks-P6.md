# P6 セキュリティ（M3）

索引は [`PLAN.md`](../../PLAN.md)。書式と運用ルールは `CLAUDE.md` §13。このファイルはオーケストレータだけが編集する。

- [x] **P6-01** セキュリティ基盤 — deps: P3-03 — agent: `impl`（2026-12-23 完了。レビュー待ち。レビュー指摘を修正済み）
  - 内容: OpenAPI の scheme メタデータを持つプロバイダ（scheme_name、description、auto_error）と、`get_authorization_scheme_param` 相当の関数。
  - DoD: OpenAPI の securitySchemes と operation の security に反映される。
- [x] **P6-02** APIKey — deps: P6-01 — agent: `impl`（2026-12-23 完了。レビュー待ち。レビュー済み（承認）。指摘を修正済み（Validate・秘密の伏せ字・ConstantTimeCompare の注意））
  - 内容: APIKeyQuery / Header / Cookie。空文字は欠損として扱う。失敗時は 401 と `WWW-Authenticate: APIKey`。
  - DoD: 挙動のテストが通る。
- [x] **P6-03** HTTP スキーム — deps: P6-01 — agent: `impl`（2026-12-23 完了。レビュー待ち。レビュー済み（承認）。指摘を修正済み）
  - 内容:
    - HTTPBasic: realm を付けられる。base64 は寛容にデコードする。デコードに失敗したら auto_error=False でも 401。
    - HTTPBearer、HTTPDigest。
    - 認証情報の型。
  - DoD: http-basic-auth の互換テストが通る。
- [x] **P6-04** OAuth2 / OpenID Connect — deps: P6-01 — agent: `impl`（2026-12-23 完了。レビュー待ち。レビュー済み（承認）。指摘を修正済み）
  - 内容:
    - OAuth2、OAuth2PasswordBearer（scheme が bearer でなければ 401、`Bearer` だけなら空文字を返す）、OAuth2AuthorizationCodeBearer、OpenIdConnect。
    - SecurityScopes の蓄積。
    - OAuth2PasswordRequestForm と Strict 版（form model として実装する）。
  - DoD: security/* と oauth2-scopes の互換テストが通る。
- [x] **P6-05** security と OpenAPI の統合 — deps: P6-04, P4-02 — agent: `impl`（2026-12-23 完了。レビュー済み（承認）。指摘を修正済み。D-073）
  - 内容: DFS で scheme を収集し、scopes をマージ・重複除去して、operation ごとに security を出す。
  - DoD: OpenAPI の golden が一致する。
- [x] **P6-06** チュートリアル互換テスト（security） — deps: P6-05 — agent: `test`（2026-12-24 完了。security の 7 ページ・15 ケースが実物の FastAPI と一致。JWT は PyJWT と byte 一致、Argon2 は SHA-256 で代替）
  - 内容: security/first-steps、get-current-user、simple-oauth2、oauth2-jwt（JWT ライブラリは examples 側の go.mod に置く）、advanced/security/*、how-to/authentication-error-status-code。
  - DoD: golden が一致する。
- [x] **P6-07** HTTPBearer / HTTPDigest の資格情報を型パラメータにする（Q-12 案 A） — deps: P6-03 — agent: `impl`（2026-12-23 完了。レビュー済み（承認）。指摘を修正済み。D-073）
  - 内容: `HTTPBearer[T ~struct{Scheme, Credentials string}]` と `HTTPDigest[T …]` にして `*T` を供給する（D-073）。これで同じ scope に別名の `HTTPBearer` を複数置け、`HTTPBearer` と `HTTPDigest` も registry で衝突しない。P6-03 の `HTTPDigestCredentials`（案 B）は取り除き、`HTTPAuthorizationCredentials` を既定の `T` として残す（型引数の既定がない言語なので、例と godoc に `security.HTTPBearer[security.HTTPAuthorizationCredentials]{}` の書き方を載せる）。秘密の伏せ字（`LogValue` ほか）・`Validate` は `T` に対応させる（`T` が埋め込む型を想定）。
  - DoD: golden（実物の FastAPI との 1706 リクエスト）が不変で通る。同じ App に別名の `HTTPBearer` を 2 つ登録するテストが通る。`docs/design/api.md` §2.3・§12、`docs/compat.md` §4.44 の `HTTPDigestCredentials` の記述を更新している。レビュー済み。
