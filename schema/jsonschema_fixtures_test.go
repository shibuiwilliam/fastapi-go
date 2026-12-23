package schema

import (
	"net/netip"
	"net/url"
	"time"
)

// The types below mirror, one to one, the pydantic models of
// testdata/gen_jsonschema_golden.py: the type name is the class name, the json tag
// is the field name, and the tags are what the Field(...) arguments say.

type JsInner struct {
	X int `json:"x"`
}

type JsColor string

func (JsColor) EnumValues() []any { return []any{"red", "green"} }

type JsPriority int

func (JsPriority) EnumValues() []any { return []any{1, 2, 3} }

type JsRatio float64

func (JsRatio) EnumValues() []any { return []any{0.5, 1.5} }

type JsScalars struct {
	Flag     bool          `json:"flag"`
	Count    int           `json:"count"`
	Ratio    float64       `json:"ratio"`
	Name     string        `json:"name"`
	Data     []byte        `json:"data"`
	When     time.Time     `json:"when"`
	Span     time.Duration `json:"span"`
	UID      UUID          `json:"uid"`
	IP       netip.Addr    `json:"ip"`
	Net      netip.Prefix  `json:"net"`
	Link     url.URL       `json:"link"`
	Anything any           `json:"anything"`
}

type JsDefaults struct {
	A *int           `json:"a"`
	B *string        `json:"b"`
	C int            `json:"c" default:"5"`
	D string         `json:"d" default:"x"`
	E float64        `json:"e" default:"1"`
	F float64        `json:"f" default:"1.5"`
	G bool           `json:"g" default:"false"`
	H []int          `json:"h" default:"[1,2]"`
	I map[string]int `json:"i" default:"{\"a\":1}"`
	J *int           `json:"j" required:"true"`
	K time.Time      `json:"k" default:"2020-01-02T03:04:05Z"`
	L time.Duration  `json:"l" default:"1m30s"`
	M JsColor        `json:"m" default:"red"`
	N *JsColor       `json:"n"`
	O JsInner        `json:"o" default:"{\"x\":1}"`
	P *JsInner       `json:"p"`
	Q float64        `json:"q" default:"2.0"`
	R *int           `json:"r" default:"7"`
	S []JsInner      `json:"s" default:"[]"`
	T UUID           `json:"t" default:"12345678-1234-5678-1234-567812345678"`
	U string         `json:"u" default:""`
	V JsPriority     `json:"v" default:"2"`
	W time.Duration  `json:"w" default:"24h"`
	X time.Duration  `json:"x" default:"1.5s"`
}

type JsConstrained struct {
	A int            `json:"a" ge:"1" le:"10"`
	B int            `json:"b" gt:"0" lt:"100" multiple_of:"5"`
	C float64        `json:"c" ge:"0.5" lt:"2.5"`
	D string         `json:"d" min_length:"1" max_length:"10" pattern:"^[a-z]+$"`
	E []int          `json:"e" min_length:"1" max_length:"3"`
	F map[string]int `json:"f" min_length:"1" max_length:"2"`
	G *int           `json:"g" ge:"1"`
	H []byte         `json:"h" min_length:"1" max_length:"4"`
	I url.URL        `json:"i" max_length:"100"`
	J float64        `json:"j" ge:"0"`
	K int            `json:"k" ge:"0"`
	L time.Time      `json:"l" ge:"1577836800"`
	M time.Duration  `json:"m" gt:"1"`
	N float64        `json:"n" gt:"0" le:"1.5" multiple_of:"0.5"`
	O *[]int         `json:"o" min_length:"1"`
	P *string        `json:"p" max_length:"5"`
	Q int            `json:"q" gt:"-5" le:"5"`
	R int            `json:"r" ge:"1" default:"3"`
}

type JsMeta struct {
	A int            `json:"a" title:"Custom A" description:"the a" examples:"[1,2]"`
	B string         `json:"b" default:"x" description:"b desc" deprecated:"true"`
	C string         `json:"c" format:"password"`
	D JsInner        `json:"d" description:"inner"`
	E *JsInner       `json:"e"`
	F []JsInner      `json:"f"`
	G JsInner        `json:"g" title:"Custom"`
	H map[string]int `json:"h" examples:"[{\"b\":1,\"a\":2}]"`
	I *int           `json:"i" description:"optional i"`
	J JsInner        `json:"j" title:"JsInner"`
}

type JsDoc struct {
	_ struct{} `title:"Doc Title" description:"A documented model." extra:"forbid" examples:"[{\"b\":1,\"a\":2}]"`
	A int      `json:"a"`
	B int      `json:"b" default:"1"`
}

type JsAllow struct {
	_ struct{} `extra:"allow"`
	A int      `json:"a"`
}

type JsIgnore struct {
	_ struct{} `extra:"ignore"`
	A int      `json:"a"`
}

type JsEmpty struct{}

type JsContainers struct {
	A []string           `json:"a"`
	B []JsInner          `json:"b"`
	C map[string]JsInner `json:"c"`
	D map[string]any     `json:"d"`
	E map[int]string     `json:"e"`
	F map[JsColor]int    `json:"f"`
	G map[UUID]int       `json:"g"`
	H [3]int             `json:"h"`
	I [2]JsInner         `json:"i"`
	J [][]int            `json:"j"`
	K []*int             `json:"k"`
	L map[string][]int   `json:"l"`
	M []any              `json:"m"`
	N *[]int             `json:"n"`
	O map[string]*int    `json:"o"`
	P [0]int             `json:"p"`
	Q map[float64]int    `json:"q"`
	R map[bool]int       `json:"r"`
}

type JsOuter struct {
	A JsInner  `json:"a"`
	B JsInner  `json:"b"`
	C *JsInner `json:"c"`
}

type JsNode struct {
	Value    int      `json:"value"`
	Children []JsNode `json:"children" default:"[]"`
	Parent   *JsNode  `json:"parent"`
}

type JsMutA struct {
	B JsMutB   `json:"b"`
	C []JsMutA `json:"c" default:"[]"`
}

type JsMutB struct {
	A *JsMutA `json:"a"`
	N int     `json:"n"`
}

type JsEnums struct {
	Color JsColor               `json:"color"`
	Prio  JsPriority            `json:"prio"`
	Ratio JsRatio               `json:"ratio"`
	Opt   *JsColor              `json:"opt"`
	Many  []JsColor             `json:"many"`
	By    map[string]JsPriority `json:"by"`
}

type JsLiterals struct {
	One    string  `json:"one" enum:"a"`
	Two    string  `json:"two" enum:"a,b"`
	Num    int     `json:"num" enum:"1,2"`
	OneNum int     `json:"one_num" enum:"3"`
	Flag   bool    `json:"flag" enum:"true"`
	Opt    *string `json:"opt" enum:"x,y"`
	Fl     float64 `json:"fl" enum:"0.5,1.5"`
	Dflt   string  `json:"dflt" enum:"u,v" default:"u"`
}

type JsPage[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type JsPair[A, B any] struct {
	First  A `json:"first"`
	Second B `json:"second"`
}

type JsGenericUser struct {
	A JsPage[int]             `json:"a"`
	B JsPage[string]          `json:"b"`
	C JsPage[JsInner]         `json:"c"`
	D JsPair[string, JsInner] `json:"d"`
}

// JsSecret extends the generated schema (JSONSchemaExtender).
type JsSecret string

func (JsSecret) JSONSchemaExtra(Mode) map[string]any {
	return map[string]any{"format": "password", "writeOnly": true}
}

// JsReplaced replaces the schema (JSONSchemaer) with an ordered "properties".
type JsReplaced string

func (JsReplaced) JSONSchema(Mode) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": NewObject(
			Member{Key: "z", Value: map[string]any{"type": "integer"}},
			Member{Key: "a", Value: map[string]any{"type": "string"}},
		),
		"required": []any{"z"},
		"examples": []any{map[string]any{"b": 1, "a": 2}},
	}
}

// JsModal has a different schema in each mode.
type JsModal string

func (JsModal) JSONSchema(mode Mode) map[string]any {
	if mode == ModeValidation {
		return map[string]any{"type": "string"}
	}
	return map[string]any{"type": "integer"}
}

type JsHooks struct {
	Secret    JsSecret   `json:"secret"`
	Replaced  JsReplaced `json:"replaced"`
	OptSecret *JsSecret  `json:"opt_secret"`
	Secrets   []JsSecret `json:"secrets"`
	Desc      JsSecret   `json:"desc" description:"d" default:"s"`
}

type JsModalModel struct {
	M JsModal `json:"m"`
	N int     `json:"n"`
}

type JsHolder struct {
	Inner JsModalModel `json:"inner"`
	Other JsInner      `json:"other"`
}

type JsExtended struct {
	A int `json:"a"`
}

func (JsExtended) JSONSchemaExtra(Mode) map[string]any {
	return map[string]any{"x-note": "n", "title": "Overridden"}
}

type JsReplacedModel struct {
	A int `json:"a"`
}

func (JsReplacedModel) JSONSchema(Mode) map[string]any {
	return map[string]any{"type": "object", "description": "custom"}
}

type JsReplacedHolder struct {
	M JsReplacedModel  `json:"m"`
	N *JsReplacedModel `json:"n"`
}

type JsTitles struct {
	ItemID int    `json:"item_id"`
	Tok    string `json:"x-token"`
	A      string `json:"itemID2fa"`
	B      string `json:"aliasName"`
	C      string `json:"3d_model"`
	D      string `json:"a1b2c3"`
	E      string `json:"x__y"`
	F      string `json:"_private"`
	G      string `json:"trailing_"`
	H      string `json:"user.name"`
	I      string `json:"o'neil"` //nolint:staticcheck // the name is the test
	J      string `json:"snake_case_ID"`
	K      string `json:"ß_straße"`
	L      string `json:"HTTPStatus"`
}

type JsFloatDefault struct {
	A float64 `json:"a" default:"0"`
	B float64 `json:"b" default:"0.0"`
	C float64 `json:"c" default:"10"`
	D float64 `json:"d" default:"1e20"`
	E float64 `json:"e" default:"0.1"`
}

type JsBytes struct {
	A []byte  `json:"a"`
	B []byte  `json:"b" min_length:"1"`
	C *[]byte `json:"c"`
}

// Same-named types that pydantic sees in different modules (JsDupA, JsDupB: moda.JsDup
// and modb.JsDup) or twice in one module (JsTwinA, JsTwinB). The golden test gives
// them their names with a Namer.
type JsDupA struct {
	X int `json:"x"`
}

type JsDupB struct {
	Y string `json:"y"`
}

type JsDupUser struct {
	A JsDupA `json:"a"`
	B JsDupB `json:"b"`
}

type JsTwinA struct {
	X int `json:"x"`
}

type JsTwinB struct {
	Y string `json:"y"`
}

type JsTwinUser struct {
	A JsTwinA `json:"a"`
	B JsTwinB `json:"b"`
}

type JsOptModel struct {
	A Opt[int]     `json:"a"`
	B Opt[int]     `json:"b" required:"true"`
	C Opt[JsInner] `json:"c"`
	D Opt[JsInner] `json:"d" required:"true"`
}

// JsAnon has unnamed structs: they are described in place, as pydantic describes a
// typed dict schema that has no ref (see _AnonQ in the generator).
type JsAnon struct {
	C struct {
		Q int `json:"q"`
	} `json:"c"`
	D []struct {
		Q int `json:"q"`
	} `json:"d"`
	E map[string]struct {
		Q int `json:"q"`
	} `json:"e"`
	F *struct {
		Q int `json:"q"`
	} `json:"f"`
}

type JsEmbedded struct {
	JsInner
	Y    int    `json:"y"`
	Skip int    `json:"-"`
	Z    int    `json:"z,omitempty"`
	W    string `json:"w,omitzero"`
}

type JsIntBounds struct {
	A int     `json:"a" ge:"1.0"`
	B int     `json:"b" gt:"2.0" le:"9.0" multiple_of:"2.0"`
	C float64 `json:"c" ge:"1.5" le:"2"`
	D int     `json:"d" lt:"10.0"`
}

type JsTree []JsTree

type JsDict map[string]JsDict

type JsTreeHolder struct {
	T JsTree  `json:"t"`
	D JsDict  `json:"d"`
	O *JsTree `json:"o"`
}
