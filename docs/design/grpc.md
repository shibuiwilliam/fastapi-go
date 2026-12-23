# gRPC の設計（`grpcx/`）

元 `CLAUDE.md` §9 を、PH-09（2026-12-23）で逐語のまま移した初期設計である。`CLAUDE.md` §9 には要点だけを残している。

- **状態**: 初期設計（暫定。決定ログ D-008）。P11-01 で、標準モード、コードファースト、同一ポートと専用ポートの選択、status への写像表を本書に追記して確定する。
- **いつ読むか**: P11（gRPC）のタスク。統一ハンドラに関わる設計では [`api.md`](api.md) §1.5 も読む。
- 節番号は元 `CLAUDE.md` の §9 をそのまま使う。本文中の「§N」は元 `CLAUDE.md` の節番号である。

---

## 9. gRPC の設計（`grpcx/`）

- **標準モード**: protoc で生成したサービスを `grpcx.Register(app, pb.RegisterGreeterServer, impl)` で登録する。
  - REST と**同じポート**で配信する（HTTP/2。`Content-Type: application/grpc*` で振り分ける）。
  - 性能が必要な場合は専用ポートでの配信も選べる。
  - uvicorn は gRPC を含むアプリを検知すると h2c を自動で有効にする。
- **コードファースト**（FastAPI 流）: Go の struct から protobuf 記述子を動的に生成する。
  - フィールド番号は `pb:"1"` タグで**明示必須**にする（互換性を保つため、自動採番はしない）。
  - unary / server-stream（`iter.Seq2`）/ client-stream / bidi に対応する。
  ```go
  svc := grpcx.NewService("items.v1.ItemService")
  grpcx.Unary(svc, "GetItem", getItem) // func(ctx, GetItemIn) (*Item, error)
  grpcx.Mount(app, svc)
  ```
- **共通基盤**
  - `metadata:"x-token"` タグを使える（header に相当）。
  - DI・制約タグ・telemetry は REST と共有する。
  - エラーを gRPC status に写像する: HTTPException → 標準の HTTP↔gRPC コード対応、検証エラー → `InvalidArgument` + `google.rpc.BadRequest`。
  - server reflection（grpcurl 対応）、health service、`.proto` のエクスポートを提供する。
- **統一ハンドラ**: 同じ `func(ctx, In) (Out, error)` を REST（`fastapi.Get`）・gRPC（`grpcx.Unary`）・GraphQL（`graphql.Query`）に登録できるようにする。タグは 1 つの struct に共存させる（例: `` `path:"item_id" pb:"1" arg:"id"` ``）。
