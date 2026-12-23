# GraphQL の設計（`graphql/`）

元 `CLAUDE.md` §8 を、PH-09（2026-12-23）で逐語のまま移した初期設計である。`CLAUDE.md` §8 には要点だけを残している。

- **状態**: 初期設計（暫定。決定ログ D-007）。P10-01 で、API、型の対応表、実行モデル、トランスポート、gqlparser 採用の ADR を本書に追記して確定する。
- **いつ読むか**: P10（GraphQL）のタスク。統一ハンドラ（REST / GraphQL / gRPC に同じ関数を登録する）に関わる設計では [`api.md`](api.md) §1.5 も読む。
- 節番号は元 `CLAUDE.md` の §8 をそのまま使う。本文中の「§N」は元 `CLAUDE.md` の節番号である。

---

## 8. GraphQL の設計（`graphql/`）

- **コードファースト**（Strawberry 流）。Go の型からスキーマを生成し、REST と同じモデル struct を共有する。
  ```go
  s := graphql.NewSchema()
  graphql.Query(s, "item", func(ctx context.Context, in struct {
  	ID   int         `arg:"id" ge:"1"`
  	User CurrentUser `depends:""` // REST と同じ DI
  }) (*Item, error) { /* ... */ })
  graphql.Mutation(s, "createItem", createItem)
  graphql.Subscription(s, "itemAdded", func(ctx context.Context, in Args) (iter.Seq2[*Item, error], error) { /* ... */ })
  graphql.Mount(app, "/graphql", s) // POST/GET、GraphiQL、WebSocket（graphql-transport-ws）、SSE
  ```
- **型の対応**
  - フィールド名は `graphql` タグ → `json` タグ → lowerCamel の順に決める。
  - ポインタとスライスは nullable、値型は Non-Null にする。
  - `enum` は enum 型、interface / union は Go の interface + 実装の登録で表す。
  - 組み込みスカラー: `graphql.ID`、DateTime、JSON、Upload。
- **フィールドリゾルバ**: メソッド（`func (i *Item) Owner(ctx context.Context) (*User, error)`）、または `graphql.Field[Item](s, "owner", fn)` で定義する。
- **エンジン**
  - パースとバリデーションは `github.com/vektah/gqlparser/v2` に任せる。Go 型から SDL を生成してロードする。
  - **実行器は自前で実装する**。並列フィールド解決、null 伝播、`errors[].path/locations/extensions` を扱う。
  - 制約タグの違反は `extensions.code=BAD_USER_INPUT` とし、loc を付ける。
- **そのほかの機能**
  - introspection
  - DataLoader（`graphql.NewLoader[K, V]`）
  - 深さ・複雑度の制限
  - GraphQL over HTTP 仕様への準拠
  - SDL のエクスポート（エンドポイントと CLI）
