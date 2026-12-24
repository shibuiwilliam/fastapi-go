package core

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

// Some returns an Opt that is set to the value v (schema.Some).
func Some[T any](v T) Opt[T] { return schema.Some(v) }

// Null returns an Opt that is set to null (schema.Null). T cannot be inferred
// from the arguments: write Null[string]().
func Null[T any]() Opt[T] { return schema.Null[T]() }

// FieldsSet returns the external names of the Opt members of the struct v that
// are set, in declaration order (pydantic: BaseModel.model_fields_set; see
// schema.FieldsSet).
func FieldsSet(v any) []string { return schema.FieldsSet(v) }

// ApplyPatch copies the set Opt members of src over dst and keeps the rest of dst
// (pydantic: stored.model_copy(update=item.model_dump(exclude_unset=True)), the
// PATCH of the FastAPI "Body - Updates" tutorial; see schema.ApplyPatch). It is not
// named Patch, which registers a PATCH route.
//
// The copy is shallow: dst shares the slices, maps and pointers of src, so a
// value that is patched in must not be changed afterwards by its other owner.
// ApplyPatch writes dst without a lock; when dst is shared between requests (a
// stored item), the caller holds a lock around the read, the patch and the write
// back, as examples/body-updates does.
func ApplyPatch[T any](dst *T, src T) { schema.ApplyPatch(dst, src) }

// ApplyPatchFrom is ApplyPatch for a destination of another type: members are
// matched by name, null clears a pointer or a value (see schema.ApplyPatchFrom). The
// same sharing and locking rules apply.
func ApplyPatchFrom(dst, src any) error { return schema.ApplyPatchFrom(dst, src) }
