// Package openapi provides the OpenAPI 3.1 document model (field order preserving),
// the document generator, and the Swagger UI / ReDoc pages (fastapi.openapi).
//
// This part of the package is the model: Go types for every object of
// fastapi/openapi/models.py and the code that serializes them exactly the way
// FastAPI does, jsonable_encoder(OpenAPI(**output), by_alias=True,
// exclude_none=True) followed by json.dumps. The goldens in testdata/ were produced
// by the reference implementation (testdata/gen_golden.py), and the
// differential test (testdata/gen_random.py) feeds it random documents.
//
// # Serialization rules
//
//   - Members are written in the declaration order of the pydantic models,
//     inherited fields first: Info is title, summary, description,
//     termsOfService, contact, license, version; a security scheme starts with
//     type and description; a Parameter writes its [ParameterBase] fields, then
//     name and in. The Document is openapi, info, jsonSchemaDialect, servers,
//     paths, webhooks, components, security, tags, externalDocs: paths come
//     before components.
//   - Every model has an Extra [Map] for the members it does not declare (the
//     pydantic models use extra="allow"): "x-" specification extensions and
//     anything else. They follow the declared members in insertion order. An
//     Extra key that repeats a member already written from a declared field is
//     ignored, so the output never has duplicate keys.
//   - None is not written: nil pointers, nil slices, nil [Map], nil [any], nil
//     Extra and, for the optional string members of the models other than
//     Schema, the empty string. The string keywords of [Schema] are *string:
//     nil is omitted and a pointer to "" is written as "" (pydantic keeps
//     Field(title="", description="")). An empty non-nil
//     slice or Map is written as [] or {}, false and 0 are written (use
//     [Ptr]). Required members (Info.Title, Response.Description,
//     Server.URL, ...) are always written, except that a nil Document.Info is
//     silently omitted (pydantic would fail validation).
//   - A document is a tree. Encoding a cyclic structure (s.Items = s) stops at a
//     nesting depth of 1000 and returns [ErrTooDeep].
//   - Nulls inside [any]-typed values are removed from objects at any depth and
//     kept in arrays, as exclude_none does. Floats are written in Python's repr
//     form (1.0, 1e+20); the numeric keywords FastAPI declares as float
//     (minimum, maximum, exclusiveMinimum, exclusiveMaximum, multipleOf) are
//     therefore 1.0 for an integer 1. A Schema is an object or, with
//     [BoolSchema], a boolean.
//   - pydantic's AnyUrl members (Contact.URL, License.URL,
//     ExternalDocumentation.URL, Example.ExternalValue) are normalized like the
//     Rust url crate does for the common cases: http(s), ws(s) and ftp URLs get a
//     lower-case scheme and host, lose a default port and get "/" for an empty
//     path. Server.URL is written as given.
//
// # References
//
// pydantic models are unions with Reference. Here a model has a Ref field:
// for [Parameter], [RequestBody], [Response] and [Callback] a non-empty Ref makes
// the object a bare {"$ref": ...}; for [Header], [Example] and [Link] (all members
// optional) it is written like an unknown key after the declared members; a
// [Schema] and a [PathItem] have a real "$ref" member; a security scheme is a
// [Reference]. An empty "$ref" cannot be represented.
//
// # Typed or verbatim
//
// Three maps are declared "Model | Any" in FastAPI: Document.Paths,
// Operation.Responses and Components.Callbacks. pydantic's smart union validates
// the value with the model and with Any and takes the model only when no type
// coercion was needed; otherwise the dict goes through untouched, in its original
// key order and without normalization. The values of these maps are any: a
// *PathItem or *Response is written typed (model order, ints turned into floats
// for minimum and friends, AnyUrl normalized), a *Map[any] (or any JSON value) is
// written verbatim.
//
// Rule for a generator that wants FastAPI's bytes: pass a path item (or
// response, callback) as a raw *Map[any] in FastAPI's insertion order whenever
// it has a parameters list (the "in" string becomes an enum), an
// externalDocs.url or an example externalValue (str becomes AnyUrl), a
// dependentRequired list (list becomes set), or anything else that needs a type
// coercion or does not validate. Passing it typed there gives name/in after the
// other parameter members and "minimum": 1.0 where FastAPI keeps 1 and its own
// key order. Pass it typed only when nothing is coerced.
//
// The simplest way to get this right is [DocumentFromMap]: build the whole
// document as raw ordered dicts exactly like FastAPI's get_openapi does and let
// it apply the same choice per value. [Document.UnmarshalJSON] does the same for
// bytes, so a document that FastAPI produced round-trips byte for byte.
//
// # Decoding
//
// [Document.UnmarshalJSON] and [DocumentFromMap] validate like OpenAPI(**data)
// for what the Go types can express: required members, member types, the enum
// values, the ge/gt constraints of the schema keywords, the "Model | Reference"
// fallbacks and the typed-or-verbatim choice above. Errors are [*DecodeError].
//
// Not implemented are pydantic's lax coercions of scalars (a numeric string for
// an int or float, 0/1/"true" for a bool, a bool for an int), the
// de-duplication of a set, big integers for int members, and the validation of
// AnyUrl and EmailStr values (FastAPI rejects an invalid URL or e-mail address,
// with email-validator installed also normalizes the domain of an e-mail; here
// they are accepted as given). Scalars of the wrong type are decode errors; URLs
// and e-mail addresses are accepted unchanged.
package openapi
