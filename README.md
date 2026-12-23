# fastapi-go

FastAPI（Python）と ASGI サーバの uvicorn を Go で再実装する REST API フレームワークです。
型を宣言するだけで、リクエストのパースと検証、依存性注入（DI）、OpenAPI 3.1 の自動生成、Swagger UI / ReDoc が手に入ることを目指しています。

> **現状: 開発中です。** 公開 API はまだ確定していません。型を宣言して HTTP で呼べる最小の経路（ルーティング、パラメータと body の検証、response model、OpenAPI 用の JSON Schema 生成、StaticFiles、Mount、uvicorn 相当のサーバ）が動きます。DI の実行、例外ハンドラ、OpenAPI 文書の生成、セキュリティ、WebSocket などは未実装です。進捗は [`PLAN.md`](PLAN.md) にあります。

## 目指していること

- **FastAPI と同等の機能・拡張性・開発体験。** 同じリクエストに対して、ステータス、JSON（422 のエラー形式を含む）、主要なヘッダ、OpenAPI ドキュメントを FastAPI と揃えることを目指します。
- **Go の利点を活かす。** goroutine による並列処理、静的型とジェネリクス、起動時のコンパイル、単一バイナリでの配布。
- **uvicorn 相当のサーバ。** `uvicorn` パッケージとして同梱し、graceful shutdown、proxy headers、ワーカー、リロード、アクセスログを再現します。
- **GraphQL と gRPC を標準搭載。** REST と同じモデル定義、同じ DI、同じ検証エンジンで動かします。

Go 1.25 以降で動作させる前提です。標準ライブラリだけで完結する部分（コア）と、拡張ごとの依存の方針は [`CLAUDE.md`](CLAUDE.md) §12 にあります。

## 設計案（未実装）

以下は設計案であり、まだ実装されていません。コンパイルも確認していない擬似コードです。

```go
// 擬似コード: 設計案であり、未実装です。
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

type Item struct {
	Name  string   `json:"name" min_length:"1" description:"商品名"`
	Price float64  `json:"price" gt:"0"`
	Tax   *float64 `json:"tax,omitempty"`
}

type ReadItemIn struct {
	ItemID int     `path:"item_id" ge:"1"`
	Q      *string `query:"q" max_length:"50"`
}

func readItem(ctx context.Context, in ReadItemIn) (Item, error) {
	if in.ItemID > 100 {
		return Item{}, fastapi.NewHTTPException(404, "Item not found")
	}
	return Item{Name: "Foo", Price: 1.5}, nil
}

func main() {
	app := fastapi.New(fastapi.Title("Items API"), fastapi.Version("1.0.0"))
	fastapi.Get(app, "/items/{item_id}", readItem, fastapi.Tags("items"))
	uvicorn.Main(app) // uvicorn 互換の CLI フラグと UVICORN_* 環境変数
}
```

ハンドラの正準シグネチャは `func(ctx context.Context, in In) (Out, error)` です。入力は struct のフィールドとタグで宣言します。`Out` がそのままレスポンスモデルになります。

利用者が import するのは `github.com/shibuiwilliam/fastapi-go`（パッケージ `fastapi`）と、`uvicorn`・`security` などの機能別のサブパッケージです。ルートの `fastapi` は型と関数を `core/` の実装から再公開しています。`core/…` は実装パッケージで、互換性を保証しません。型とメソッドの説明は `core/…` の godoc にありますが、利用するときは `fastapi.` の名前を使います。

## ドキュメント

| ファイル | 内容 |
|---|---|
| [`docs/compat.md`](docs/compat.md) | FastAPI 公式ドキュメント（tutorial、advanced、how-to）の互換マトリクスと、意図的な非互換の一覧 |
| [`docs/design/README.md`](docs/design/README.md) | 設計ドキュメントの目次 |
| [`docs/reference/`](docs/reference/) | 参照実装を精読した調査ノート |
| [`CLAUDE.md`](CLAUDE.md) | 目的、設計原則、規約、開発の進め方 |
| [`PLAN.md`](PLAN.md) | 計画、タスク、進捗、決定ログ |
| [`NOTICE`](NOTICE) | 参照元プロジェクトの出典とライセンス |

## 参照実装

設計の参照元と版は次のとおりです。参照実装のコードは逐語的にコピーせず、挙動を移植します。

| プロジェクト | 版 | commit |
|---|---|---|
| fastapi/fastapi | 0.168.4 | `7cc661e` |
| Kludex/starlette | 1.10.x | `a82d635` |
| Kludex/uvicorn | 0.54 以降 | `2a9369d` |

`make ref` で参照実装を `.ref/` に clone します（gitignore 済み）。

## 開発

```sh
make test   # go test -race ./...
make lint   # golangci-lint run
make bench  # ベンチマーク
make cover  # カバレッジ
make fmt    # gofmt（goimports があれば併用）
make ref    # 参照実装を .ref/ に取得・更新
```

`make compat` は Python FastAPI との差分テスト（`uv` が必要。開発専用）です。

開発はサブエージェントを使い、役割ごとにモデルを割り当てて進めます。手順は [`CLAUDE.md`](CLAUDE.md) §11・§15・§16 にあります。

## ライセンス

Apache License 2.0（[`LICENSE`](LICENSE)）。参照元プロジェクトのライセンス表記は [`NOTICE`](NOTICE) にあります。
