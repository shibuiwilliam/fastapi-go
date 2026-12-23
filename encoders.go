package fastapi

import "github.com/shibuiwilliam/fastapi-go/schema"

// JSONableEncoder converts v into a JSON-compatible value built from
// map[string]any, []any, string, float64/int64/json.Number, bool and nil
// (FastAPI: fastapi.encoders.jsonable_encoder). Structs are dumped through the
// schema codec, so json tags and Opt[T] are honoured.
func JSONableEncoder(v any, opts ...schema.DumpOption) (any, error) {
	panic(notImplemented)
}

// Opt is a field that distinguishes "not set", null and a value (see schema.Opt).
// It enables exclude_unset and partial updates with PATCH.
type Opt[T any] = schema.Opt[T]
