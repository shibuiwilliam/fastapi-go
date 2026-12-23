# Glossary

This page lists the terms that the documentation uses. Use the word in the **Term** column, and avoid the words in the **Avoid** column outside of a FastAPI comparison.

The **Japanese** column is the translation that the Japanese pages use.

<!-- docscheck:glossary:begin -->
| Term | Meaning | FastAPI / Python | Avoid | Japanese |
|---|---|---|---|---|
| handler | A function `func(ctx context.Context, in In) (Out, error)` that answers a route. | path operation function | path operation function, view function | ハンドラ |
| route | A path and an HTTP method, registered with a registration function. In OpenAPI, it is an operation. | path operation | endpoint | ルート |
| registration function | A function such as `fastapi.Get` that registers a route. | decorator | decorator | 登録関数 |
| input struct | The `In` type of a handler. Its fields and tags say where each value comes from. | function parameters | | 入力 struct |
| response model | The `Out` type of a handler. It decides the JSON and the OpenAPI schema. | `response_model` | | レスポンスモデル |
| struct tag | A tag on a struct field, such as `query:"q"` or `ge:"1"`. | `Query()`, `Path()`, `Field()` | | struct タグ |
| provider | A function that builds a dependency. It is registered with `fastapi.Provide`. | dependable | dependable | プロバイダ |
| dependency | A value that a handler or another provider asks for by its type. | `Depends` | | 依存 |
| cleanup | A function that runs when the scope of a dependency ends. | `yield` dependency | | クリーンアップ |
| override | A replacement for a provider, usually used in tests. | `dependency_overrides` | | オーバーライド |
| Opt[T] | A value that is unset, null, or set. It is used for partial updates. | `model_fields_set` | | Opt[T] |
| struct | A Go type with named fields. A request body or a response model is usually a struct. | Pydantic model, dataclass | Pydantic model | struct |
| background task | A function that runs after the response has been sent. It is added with `BackgroundTasks.AddTask`. | `BackgroundTasks` | | バックグラウンドタスク |
| goroutine | A lightweight thread that the Go runtime schedules. The server runs each request in its own goroutine. | coroutine, `async def` | coroutine | goroutine |
| context | `context.Context`. It carries cancellation, deadlines, and values for one request. | ContextVar | | context.Context |
| Go | The programming language. | | golang, GoLang | Go |
| FastAPI Go | The name of this project in running text. Use `fastapi-go` only for the module and command names. | | FastAPI-Go, Fastapi Go, fastapi-go | FastAPI Go |
<!-- docscheck:glossary:end -->
