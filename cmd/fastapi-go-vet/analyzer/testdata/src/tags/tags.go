package tags

import (
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

var _ = fastapi.New

// Typos of known tag keys.
type Typos struct {
	A int    `query:"a" maxlength:"3"`                // want `unknown tag "maxlength"; did you mean "max_length"`
	B int    `query:"b" gte:"1"`                      // want `unknown tag "gte"; did you mean "gt"`
	C string `query:"c" min_len:"2"`                  // want `unknown tag "min_len"; did you mean "min_length"`
	D string `quer:"d"`                               // want `unknown tag "quer"; did you mean "query"`
	E string `query:"e" descripton:"x"`               // want `unknown tag "descripton"; did you mean "description"`
	F []int  `query:"f" item_gt:"1"`                  // want `unknown tag "item_gt"; did you mean "items_gt"`
	G []int  `query:"g" items_gte:"1"`                // want `unknown tag "items_gte"`
	H []int  `query:"h" items_items_gt:"1"`           // want `only one level of items_`
	I string `query:"i" json:"i" db:"i" validate:"x"` // foreign keys are not typos
	J string `query:"j" len:"3" help:"x" name:"y"`    // foreign keys are not typos
}

// Source tag options and combinations.
type Sources struct {
	A string `query:"a" header:"a"`        // want `more than one source tag \(query, header\)`
	B string `query:"b,embed"`             // want `query: unknown option "embed"`
	C string `body:"c,emb"`                // want `body: unknown option "emb"`
	D string `file:"d,required"`           // want `file: unknown option "required"`
	E string `depends:"nocach"`            // want `depends: unknown option "nocach"`
	F string `depends:"scope=forever"`     // want `scope must be function, request or lifespan`
	G string `depends:"max_concurrency=0"` // want `max_concurrency must be an integer >= 1`
	H string `security:"a b,nocache"`
	I string `security:"a,scope=request"`
	J string `depends:"gt=1"`    // want `unknown option "gt=1"`
	K string `depends:"" gt:"1"` // want `tag "gt" is not allowed on a depends field`
	L string `body:"l,embed" description:"x"`
	M string `file:"m,optional"`
}

// Values of the constraint and metadata tags.
type Values struct {
	A int     `query:"a" gt:"x"`   // want `gt: "x" is not a finite number`
	B int     `query:"b" ge:"1.5"` // want `tag "ge": 1.5 is not an integer`
	C float64 `query:"c" ge:"1.5" le:"2"`
	D int     `query:"d" multiple_of:"0"`               // want `multiple_of: "0" must be greater than 0`
	E string  `query:"e" min_length:"-1"`               // want `min_length: "-1" is not a non-negative integer`
	F string  `query:"f" max_length:"abc"`              // want `max_length: "abc" is not a non-negative integer`
	G string  `query:"g" min_length:"5" max_length:"2"` // want `min_length \(5\) is greater than max_length \(2\)`
	H string  `query:"h" pattern:"(unclosed"`           // want `pattern: invalid regular expression "\(unclosed"`
	I string  `query:"i" required:"maybe"`              // want `required: "maybe" is not a boolean`
	J *string `query:"j" required:"" default:"x"`       // want `required and default cannot be combined`
	K string  `query:"k" deprecated:"yes"`              // want `deprecated: "yes" is not a boolean`
	L string  `query:"l" examples:"not json"`           // want `examples: "not json" is not a JSON array`
	M string  `query:"m" examples:"{\"a\":1}"`          // want `examples: .* is not a JSON array`
	N string  `query:"n" examples:"[\"a\",\"b\"]"`
	O string  `query:"o" enum:"a,b" min_length:"1"` // want `tag "enum" cannot be combined with "min_length"`
	P int     `body:"p" enum:"1,x"`                 // want `tag "enum": member "x" is not valid for int`
	Q int     `body:"q" enum:"1,2,1"`               // want `tag "enum": duplicate member "1"`
	R string  `query:"r" union_mode:"first"`        // want `union_mode: "first" must be "smart" or "left_to_right"`
	S []int   `query:"s" items_gt:"x"`              // want `items_gt: "x" is not a finite number`
	T int     `query:"t" multiple_of:"2.5"`         // want `tag "multiple_of": 2.5 is not an integer`
	U int     `query:"u" enum:""`                   // want `enum: no members`
}

// Constraint tags that do not suit the type of the field.
type Applicability struct {
	A int              `query:"a" min_length:"1"`  // want `min_length does not apply to int`
	B int              `query:"b" pattern:"^a"`    // want `pattern does not apply to int`
	C string           `query:"c" gt:"1"`          // want `gt does not apply to string`
	D string           `query:"d" multiple_of:"2"` // want `multiple_of does not apply to string`
	E bool             `query:"e" ge:"1"`          // want `ge does not apply to bool`
	F []string         `query:"f" pattern:"x"`     // want `pattern does not apply to \[\]string`
	G []string         `query:"g" min_length:"1" max_length:"3"`
	H map[string]int   `query:"h" lt:"3"`         // want `lt does not apply to map\[string\]int`
	I *int             `query:"i" max_length:"3"` // want `max_length does not apply to \*int`
	J fastapi.Opt[int] `query:"j" min_length:"3"` // want `min_length does not apply to fastapi.Opt\[int\]`
	K time.Time        `query:"k" gt:"1700000000" ge:"1"`
	L time.Time        `query:"l" min_length:"1"` // want `min_length does not apply to time.Time`
	M time.Duration    `query:"m" multiple_of:"2" gt:"1"`
	N time.Duration    `query:"n" max_length:"2"`        // want `max_length does not apply to time.Duration`
	O [3]int           `query:"o" min_length:"1"`        // want `min_length does not apply to \[3\]int`
	P []byte           `query:"p" min_length:"1" gt:"3"` // want `gt does not apply to \[\]byte`
	Q uint8            `query:"q" ge:"1" lt:"200"`
	R float32          `query:"r" multiple_of:"0.5" pattern:"x"` // want `pattern does not apply to float32`
	S int              `body:"s" enum:"1,2"`
	T []float64        `query:"t" items_gt:"0" items_min_length:"1"` // want `items_min_length does not apply to float64`
	U int              `query:"u" items_gt:"0"`                      // want `the items_ tags \(constraints of the elements\) apply to a slice, an array or a map, not to int`
	V []string         `query:"v" items_pattern:"^a" items_min_length:"2"`
	W map[string]int   `query:"w" items_ge:"1"`
	X Struct           `body:"x" gt:"1"`                // want `gt does not apply to tags.Struct`
	Y string           `query:"y" enum:"a" pattern:"a"` // want `tag "enum" cannot be combined with "pattern"`
	Z []int            `query:"z" items_gt:"1.5"`       // want `tag "items_gt": 1.5 is not an integer`
}

// An enum of numbers never matches the text of a query value.
type EnumText struct {
	A int      `query:"a" enum:"1,2"`     // want `the enum tag on int never matches`
	B *bool    `header:"b" enum:"true"`   // want `the enum tag on \*bool never matches`
	C []int    `query:"c" items_enum:"1"` // want `the items_enum tag on int never matches`
	D []string `query:"d" items_enum:"a"`
	E string   `query:"e" enum:"a"`
	F int      `body:"f" enum:"1"`
	G int      `form:"g" enum:"1"` // want `the enum tag on int never matches`
}

// Struct is an ordinary model.
type Struct struct {
	Name string `json:"name" min_length:"1"`
}

// Named types are classified only when it is certain what they are.
type Color string

type Level int

type Custom string

func (*Custom) UnmarshalText([]byte) error { return nil }

type Named struct {
	A Color  `query:"a" min_length:"1" pattern:"^a"`
	B Level  `query:"b" ge:"1"`
	C Level  `query:"c" min_length:"1"` // want `min_length does not apply to tags.Level`
	D Custom `query:"d" gt:"1"`         // unknown kind: Custom implements TextUnmarshaler
	E Color  `query:"e" gt:"1"`         // want `gt does not apply to tags.Color`
}

// Path parameters.
type PathTags struct {
	A *int             `path:"a"`             // want `path parameter is always required: it cannot be a pointer or Opt`
	B fastapi.Opt[int] `path:"b"`             // want `path parameter is always required: it cannot be a pointer or Opt`
	C int              `path:"c" default:"1"` // want `path parameter is always required: it cannot have a default`
	D Struct           `path:"d"`             // want `path parameter cannot be a struct`
	E int              `path:"e" required:""` // want `required has no effect on a non-pointer, non-Opt field`
}

// Model configuration on a blank field.
type Config struct {
	_ struct{} `extra:"forbid" title:"T" description:"D"`
	X int      `json:"x"`
}

type BadConfig struct {
	_ struct{} `extra:"deny" val_json_bytes:"b64"` // want `extra: "deny" must be forbid, allow or ignore` `val_json_bytes: "b64" must be utf8, base64 or hex`
	_ struct{} `etxra:"forbid"`                    // want `unknown tag "etxra"; did you mean "extra"`
}

// Duplicate keys.
type Dup struct {
	A string `query:"a" gt:"1" gt:"2"` // want `duplicate tag key "gt"`
}
