// Command advanced-types is the Go counterpart of the FastAPI advanced page "Advanced
// Python Types" (docs/en/docs/advanced/advanced-python-types.md).
//
// The Python page is about Union and Optional: "Optional[str]" is not "optional", it
// means "str or None"; whether the value may be left out is decided by the default. Go
// has different tools for the same questions, and this example shows them next to the
// Python they replace. The page has no docs_src, so the golden files are made from a
// Python app that declares the same things (compat/cases/advanced-types/001/app.py);
// main_test.go replays it.
//
//	Python                               Go
//	name: str | None                     Name *string `json:"name" required:"true"`
//	nickname: str | None = None          Nickname *string `json:"nickname"`
//	age: int | str                       Age fastapi.Union2[int, string]
//	color: Color = Color.red             Color Color `json:"color" default:"red"` (an Enum)
//	slug: Annotated[str, BeforeValidator(check)]   Slug (a type with UnmarshalText)
//	nickname: str | None = None  + model_fields_set   Nickname fastapi.Opt[string]
//
// A pointer is Go's "or None". It is optional unless the required tag says otherwise,
// like Python's x: T | None without a default would be if Python let a default be
// implied. fastapi.Opt[T] goes one step further and tells "left out" from "null" (what
// model_fields_set is for in Python), which a partial update needs.
//
//	go run ./examples/advanced-types
package main

import (
	"context"
	"errors"
	"regexp"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Color is the Python Enum
//
//	class Color(str, Enum):
//	    red = "red"
//	    green = "green"
//
// EnumValues implements schema.Enum: the type becomes a schema in the components and
// any other value is an "enum" validation error.
//
//docs:start enum
type Color string

// The members of Color.
const (
	Red   Color = "red"
	Green Color = "green"
)

// EnumValues lists the members.
func (Color) EnumValues() []any { return []any{Red, Green} }

//docs:end enum

// slugPattern is what check_slug of the Python app accepts.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Slug is a string with its own parser: Annotated[str, BeforeValidator(check_slug)] in
// Python. A type that implements encoding.TextUnmarshaler is read from a JSON string by
// that method; an error is a 422 of type value_error with the message of the error.
//
//docs:start slug
type Slug string

// UnmarshalText implements encoding.TextUnmarshaler.
func (s *Slug) UnmarshalText(text []byte) error {
	if !slugPattern.Match(text) {
		return errors.New("invalid slug")
	}
	*s = Slug(text)
	return nil
}

//docs:end slug

// Profile is the pydantic model
//
//	class Profile(BaseModel):
//	    name: str | None
//	    nickname: str | None = None
//	    age: int | str
//	    color: Color = Color.red
//	    slug: Slug
//
//docs:start profile
type Profile struct {
	Name     *string                     `json:"name" required:"true"`
	Nickname *string                     `json:"nickname"`
	Age      fastapi.Union2[int, string] `json:"age"`
	Color    Color                       `json:"color" default:"red"`
	Slug     Slug                        `json:"slug"`
}

//docs:end profile

// ProfilePatch is the model of a partial update
//
//	class ProfilePatch(BaseModel):
//	    nickname: str | None = None
//	    age: int | None = None
//
// with fastapi.Opt[T], which knows whether a member was sent.
//
//docs:start profile-patch
type ProfilePatch struct {
	Nickname fastapi.Opt[string] `json:"nickname"`
	Age      fastapi.Opt[int]    `json:"age"`
}

//docs:end profile-patch

// patched is the answer of patch_profile; the pointers are the nulls of the JSON.
type patched struct {
	ProfileID int      `json:"profile_id"`
	FieldsSet []string `json:"fields_set"`
	Nickname  *string  `json:"nickname"`
	Age       *int     `json:"age"`
}

// newApp is the app of compat/cases/advanced-types/001/app.py.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/profiles/", func(ctx context.Context, in struct {
		Profile Profile `body:""`
	}) (Profile, error) {
		return in.Profile, nil
	}, fastapi.Name("create_profile"))

	fastapi.Patch(app, "/profiles/{profile_id}", func(ctx context.Context, in struct {
		ProfileID int          `path:"profile_id"`
		Patch     ProfilePatch `body:""`
	}) (any, error) {
		out := patched{ProfileID: in.ProfileID, FieldsSet: fastapi.FieldsSet(in.Patch)}
		if v, ok := in.Patch.Nickname.Get(); ok {
			out.Nickname = &v
		}
		if v, ok := in.Patch.Age.Get(); ok {
			out.Age = &v
		}
		return out, nil
	}, fastapi.Name("patch_profile"))
	return app
}

//docs:end app

func main() {
	uvicorn.Main(newApp())
}
