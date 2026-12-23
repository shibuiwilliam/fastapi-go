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
- [ ] **P6-05** security と OpenAPI の統合 — deps: P6-04, P4-02 — agent: `impl`
  - 内容: DFS で scheme を収集し、scopes をマージ・重複除去して、operation ごとに security を出す。
  - DoD: OpenAPI の golden が一致する。
- [ ] **P6-06** チュートリアル互換テスト（security） — deps: P6-05 — agent: `test`
  - 内容: security/first-steps、get-current-user、simple-oauth2、oauth2-jwt（JWT ライブラリは examples 側の go.mod に置く）、advanced/security/*、how-to/authentication-error-status-code。
  - DoD: golden が一致する。
