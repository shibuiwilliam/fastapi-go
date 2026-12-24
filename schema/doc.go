// Package schema is the Pydantic-equivalent layer: type compilation, validation,
// lax type coercion, Pydantic-compatible error reporting, serialization and
// JSON Schema generation.
//
// Compile turns a Go type into a *Type, the shared, immutable and cached type
// model (kind, fields, constraints, Opt state, recursive references, hooks) that
// the decoder, validator, serializer and JSON Schema generator are built on.
//
// # Stable and unstable API
//
// The package has two kinds of identifiers, and only the first is covered by the
// compatibility promise of the module.
//
// The stable API is what an application or an extension uses to declare and
// use types:
//
//   - the field types Opt (with Some and Null), UUID, Date, TimeOfDay, Email,
//     AnyURL, HTTPURL, Set and Union2 ... Union8;
//   - the interfaces Validator, Enum, JSONSchemaer and JSONSchemaExtender, and
//     Object, which a JSONSchemaExtender receives;
//   - the errors ErrorDetail, ValidationError, CustomError, CompileError,
//     JSONParseError and SerializationError, with the catalog functions
//     ErrorMessage and ErrorCtxKeys;
//   - TypeAdapter (pydantic: TypeAdapter), Encoder, ParseJSON, and the dump
//     functions (DumpJSON, DumpJSONable, JSONable, AppendJSON, AppendJSONable)
//     with their DumpOption values;
//   - JSONSchema, SchemaGenerator, SchemaOption, Mode and Namer (pydantic:
//     model_json_schema and GenerateJsonSchema).
//
// The engine API is what the framework's own packages (the decoder of the
// request parameters, the extension packages graphql and grpcx, settings) use
// to build their codecs on the compiled types. It is not covered by the
// compatibility promise: it is shaped by what those packages need and may change
// in any release, in a minor or a patch version. Every identifier of it says
// "Unstable:" in its documentation. It consists of
//
//   - Compile, CompileFor, CompileWith and CompileField;
//   - Type and Field, with their fields and methods (the types of some fields,
//     such as Field.Meta, are internal to the module), and the types that
//     describe a Type: Kind, Source, BytesMode, Hooks, TypeName, EnumInfo,
//     EnumValue, UnionMode, Discriminator and DiscriminatorChoice;
//   - Decoder and its methods, and the methods of Type that validate or convert
//     a single value (CheckValue, CallHook, ValidateValue, ValidateHook,
//     SetFromString, SetFromStringUnchecked and SetFromStrings);
//   - Builder, Session and Stage, which attach the artifacts of a stage to a
//     Type;
//   - the reflection helpers for Opt and the unions: OptState, OptStateOf,
//     OptInner, OptSetValue, OptSetNull, OptClear, OptMarkDefault, UnionHeld
//     and UnionSet.
//
// An application does not need any of the engine API: declare the types and
// give them to the framework.
package schema
