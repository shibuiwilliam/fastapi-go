package fastapi

import "github.com/shibuiwilliam/fastapi-go/schema"

// JSONableEncoder converts v into a JSON-compatible value built from
// map[string]any, []any, string, int64 / *big.Int, float64, bool and nil
// (FastAPI: fastapi.encoders.jsonable_encoder). Structs are dumped through the
// schema serializer, so json tags and Opt[T] are honoured; the options are
// pydantic's include, exclude, exclude_unset, exclude_defaults, exclude_none and
// by_alias (schema.Include, schema.Exclude, schema.ExcludeUnset ...).
//
// The conversion follows jsonable_encoder: a time.Time outside a struct is its
// isoformat ("2020-01-02T03:04:05+00:00") and a time.Duration its seconds as a
// float, while inside a struct the same values are pydantic's ("...Z",
// "PT1M30S"); an Enum is its value, a []byte its UTF-8 text, UUID, netip.Addr
// and url.URL strings. See schema.AppendJSONable for the complete rules and the
// differences from Go's encoding/json.
//
// Unlike Python, NaN and Inf are errors, because a JSONResponse cannot render
// them; the key order of objects is not preserved (use schema.AppendJSONable to
// get the bytes in the order they are written).
func JSONableEncoder(v any, opts ...schema.DumpOption) (any, error) {
	return schema.JSONable(v, opts...)
}

// Opt is a field that distinguishes "not set", null and a value (see schema.Opt).
// It enables exclude_unset and partial updates with PATCH.
type Opt[T any] = schema.Opt[T]
