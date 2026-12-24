package schema

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

type chkStatus string

func (chkStatus) EnumValues() []any { return []any{"active", "done"} }

type chkPrio int

func (chkPrio) EnumValues() []any { return []any{1, 2, 3} }

type chkRatio float64

func (chkRatio) EnumValues() []any { return []any{0.5, 1.5} }

// chkModel carries the constraints that CheckValue reads from a field.
type chkModel struct {
	Age    int            `json:"age" gt:"0" le:"150"`
	Count  uint8          `json:"count" ge:"2"`
	Name   string         `json:"name" min_length:"2" max_length:"5" pattern:"^[a-z]+$"`
	Score  float64        `json:"score" ge:"0.5" multiple_of:"0.5"`
	Blob   []byte         `json:"blob" min_length:"2"`
	Color  string         `json:"color" enum:"red,green"`
	Level  int32          `json:"level" enum:"1,2,3"`
	Big    uint64         `json:"big" enum:"1,18446744073709551615"`
	On     bool           `json:"on" enum:"true"`
	Ratio  float64        `json:"ratio" enum:"0.5,1.5"`
	Status chkStatus      `json:"status"`
	Prio   chkPrio        `json:"prio"`
	Rat    chkRatio       `json:"rat"`
	Tags   []string       `json:"tags" min_length:"1" max_length:"2"`
	Env    map[string]int `json:"env" min_length:"1"`
	Ptr    *int           `json:"ptr" gt:"0"`
	Opt    Opt[int]       `json:"opt" gt:"0"`
	PS     *chkStatus     `json:"ps"`
	Wait   time.Duration  `json:"wait" le:"3600"`
	Plain  string         `json:"plain"`
}

// CheckValue reports the errors of a Go value that the decoder reports for the same
// input: same type, message, ctx, loc and input.
func TestCheckValueMatchesDecoder(t *testing.T) {
	t.Parallel()
	typ, err := Compile(reflect.TypeFor[chkModel]())
	must(t, err)
	loc := Loc{"message", "x"}
	cases := []struct {
		field string
		in    any // the tree the decoder reads
		val   any // the Go value
	}{
		{"age", int64(0), 0},
		{"age", int64(200), 200},
		{"age", int64(50), 50},
		{"count", int64(1), uint8(1)},
		{"count", int64(2), uint8(2)},
		{"name", "a", "a"},
		{"name", "abcdef", "abcdef"},
		{"name", "AB", "AB"},
		{"name", "ok", "ok"},
		{"name", "ほげ", "ほげ"},
		{"score", 0.25, 0.25},
		{"score", 0.75, 0.75},
		{"score", 1.5, 1.5},
		{"color", "blue", "blue"},
		{"color", "red", "red"},
		{"level", int64(4), int32(4)},
		{"level", int64(2), int32(2)},
		{"big", int64(2), uint64(2)},
		{"big", int64(1), uint64(1)},
		{"on", false, false},
		{"on", true, true},
		{"ratio", 2.5, 2.5},
		{"ratio", 0.5, 0.5},
		{"status", "paused", chkStatus("paused")},
		{"status", "done", chkStatus("done")},
		{"prio", int64(9), chkPrio(9)},
		{"prio", int64(1), chkPrio(1)},
		{"rat", 3.0, chkRatio(3)},
		{"rat", 1.5, chkRatio(1.5)},
		{"tags", []any{}, []string{}},
		{"tags", []any{"a", "b", "c"}, []string{"a", "b", "c"}},
		{"tags", []any{"a"}, []string{"a"}},
		{"env", map[string]any{}, map[string]int{}},
		{"env", map[string]any{"a": int64(1)}, map[string]int{"a": 1}},
		{"ptr", int64(0), new(int)},
		{"opt", int64(-3), Some(-3)},
		{"opt", int64(3), Some(3)},
		{"wait", 7200.0, 2 * time.Hour},
		{"plain", "anything", "anything"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s=%v", tc.field, tc.val), func(t *testing.T) {
			f := typ.FieldByName(tc.field)
			if f == nil {
				t.Fatalf("no field %q", tc.field)
			}
			dec, err := f.Type.Decoder()
			must(t, err)
			dst := reflect.New(f.Type.GoType).Elem()
			want := dec.Decode(dst, tc.in, loc)
			got := f.Type.CheckValue(reflect.ValueOf(tc.val), tc.in, loc)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("CheckValue = %+v\nDecode     = %+v", got, want)
			}
		})
	}
}

func TestCheckValueInput(t *testing.T) {
	t.Parallel()
	typ, err := Compile(reflect.TypeFor[chkModel]())
	must(t, err)
	check := func(field string, val any, input any) []ErrorDetail {
		return typ.FieldByName(field).Type.CheckValue(reflect.ValueOf(val), input, Loc{"message", field})
	}

	t.Run("the Go value is the input when none is given", func(t *testing.T) {
		errs := check("age", 0, nil)
		if len(errs) != 1 || errs[0].Input != 0 || errs[0].Type != "greater_than" {
			t.Fatalf("errs = %+v", errs)
		}
	})
	t.Run("an enum or literal reports its canonical value", func(t *testing.T) {
		errs := check("status", chkStatus("paused"), nil)
		if len(errs) != 1 || errs[0].Type != "enum" || errs[0].Input != "paused" {
			t.Fatalf("errs = %+v", errs)
		}
		if errs[0].Msg != "Input should be 'active' or 'done'" {
			t.Fatalf("msg = %q", errs[0].Msg)
		}
		if errs[0].Ctx["expected"] != "'active' or 'done'" {
			t.Fatalf("ctx = %v", errs[0].Ctx)
		}
		errs = check("prio", chkPrio(9), nil)
		if len(errs) != 1 || errs[0].Input != int64(9) || errs[0].Msg != "Input should be 1, 2 or 3" {
			t.Fatalf("errs = %+v", errs)
		}
		errs = check("level", int32(7), nil)
		if len(errs) != 1 || errs[0].Type != "literal_error" || errs[0].Input != int64(7) || errs[0].Msg != "Input should be 1, 2 or 3" {
			t.Fatalf("errs = %+v", errs)
		}
		errs = check("color", "blue", nil)
		if len(errs) != 1 || errs[0].Input != "blue" || errs[0].Msg != "Input should be 'red' or 'green'" {
			t.Fatalf("errs = %+v", errs)
		}
	})
	t.Run("the loc is a prefix", func(t *testing.T) {
		errs := check("age", 0, nil)
		if !reflect.DeepEqual(errs[0].Loc, Loc{"message", "age"}) {
			t.Fatalf("loc = %v", errs[0].Loc)
		}
	})
	t.Run("a nil loc gives an empty one", func(t *testing.T) {
		errs := typ.FieldByName("age").Type.CheckValue(reflect.ValueOf(0), nil, nil)
		if errs[0].Loc == nil || len(errs[0].Loc) != 0 {
			t.Fatalf("loc = %#v", errs[0].Loc)
		}
	})
}

func TestCheckValueNullable(t *testing.T) {
	t.Parallel()
	typ, err := Compile(reflect.TypeFor[chkModel]())
	must(t, err)
	loc := Loc{"message", "x"}

	for _, tc := range []struct {
		name string
		val  any
	}{
		{"nil pointer", (*int)(nil)},
		{"unset Opt", Opt[int]{}},
		{"null Opt", Null[int]()},
	} {
		field := map[string]string{"nil pointer": "ptr", "unset Opt": "opt", "null Opt": "opt"}[tc.name]
		if errs := typ.FieldByName(field).Type.CheckValue(reflect.ValueOf(tc.val), nil, loc); errs != nil {
			t.Errorf("%s: %+v", tc.name, errs)
		}
	}
	if errs := typ.FieldByName("ps").Type.CheckValue(reflect.ValueOf((*chkStatus)(nil)), nil, loc); errs != nil {
		t.Errorf("nil enum pointer: %+v", errs)
	}
	bad := chkStatus("nope")
	if errs := typ.FieldByName("ps").Type.CheckValue(reflect.ValueOf(&bad), nil, loc); len(errs) != 1 || errs[0].Type != "enum" {
		t.Errorf("enum behind a pointer: %+v", errs)
	}
	zero := 0
	if errs := typ.FieldByName("ptr").Type.CheckValue(reflect.ValueOf(&zero), nil, loc); len(errs) != 1 || errs[0].Type != "greater_than" || errs[0].Input != 0 {
		t.Errorf("constraint behind a pointer: %+v", errs)
	}
}

// chkHooked has a Validate method on the struct, one on a field type, and one on a list.
type chkEven int

func (e chkEven) Validate() error {
	if e%2 != 0 {
		return fmt.Errorf("%d is odd", int(e))
	}
	return nil
}

type chkList []string

func (l chkList) Validate() error {
	if len(l) > 1 {
		return NewCustomError("too_many", "at most {n} item", map[string]any{"n": 1})
	}
	return nil
}

type chkJoined struct {
	A chkEven `json:"a"`
	B int     `json:"b" gt:"0"`
}

func (j *chkJoined) Validate() error {
	var errs []error
	if j.B > 5 {
		errs = append(errs, errors.New("b is big"))
	}
	if j.A > 5 {
		errs = append(errs, NewValidationError(NewErrorDetail("too_long", nil, map[string]any{"field_type": "Value", "max_length": 1, "actual_length": 2})))
	}
	return errors.Join(errs...)
}

type chkHolder struct {
	Evens []chkEven    `json:"evens"`
	List  chkList      `json:"list"`
	Inner chkJoined    `json:"inner"`
	P     *chkEven     `json:"p"`
	O     Opt[chkEven] `json:"o"`
}

func TestCallHook(t *testing.T) {
	t.Parallel()
	typ, err := Compile(reflect.TypeFor[chkHolder]())
	must(t, err)
	loc := Loc{"message", "x"}

	t.Run("a named scalar", func(t *testing.T) {
		et := typ.FieldByName("evens").Type.Elem
		if errs := et.CallHook(reflect.ValueOf(chkEven(2)), nil, loc); errs != nil {
			t.Fatalf("even: %+v", errs)
		}
		errs := et.CallHook(reflect.ValueOf(chkEven(3)), nil, loc)
		if len(errs) != 1 || errs[0].Type != "value_error" || errs[0].Msg != "Value error, 3 is odd" || errs[0].Input != chkEven(3) || !reflect.DeepEqual(errs[0].Loc, loc) {
			t.Fatalf("errs = %+v", errs)
		}
	})
	t.Run("the input given is reported", func(t *testing.T) {
		et := typ.FieldByName("evens").Type.Elem
		errs := et.CallHook(reflect.ValueOf(chkEven(3)), int64(3), loc)
		if len(errs) != 1 || errs[0].Input != int64(3) {
			t.Fatalf("errs = %+v", errs)
		}
	})
	t.Run("only the hook of the type itself, not the elements", func(t *testing.T) {
		st := typ.FieldByName("evens").Type
		if errs := st.CallHook(reflect.ValueOf([]chkEven{1, 3}), nil, loc); errs != nil {
			t.Fatalf("the elements are the caller's: %+v", errs)
		}
		lt := typ.FieldByName("list").Type
		errs := lt.CallHook(reflect.ValueOf(chkList{"a", "b"}), nil, loc)
		if len(errs) != 1 || errs[0].Type != "too_many" || errs[0].Msg != "at most 1 item" {
			t.Fatalf("errs = %+v", errs)
		}
		if errs := lt.CallHook(reflect.ValueOf(chkList{"a"}), nil, loc); errs != nil {
			t.Fatalf("errs = %+v", errs)
		}
	})
	t.Run("a struct runs its own Validate and not its members", func(t *testing.T) {
		it := typ.FieldByName("inner").Type
		// A is odd and B violates gt, but only the Validate of the struct runs
		if errs := it.CallHook(reflect.ValueOf(chkJoined{A: 3, B: -1}), nil, loc); errs != nil {
			t.Fatalf("errs = %+v", errs)
		}
		errs := it.CallHook(reflect.ValueOf(chkJoined{A: 6, B: 9}), nil, loc)
		if len(errs) != 2 {
			t.Fatalf("errs = %+v", errs)
		}
		if errs[0].Type != "value_error" || errs[0].Msg != "Value error, b is big" || errs[1].Type != "too_long" {
			t.Fatalf("errs = %+v", errs)
		}
		for _, e := range errs {
			if !reflect.DeepEqual(e.Loc[:2], loc) {
				t.Errorf("loc = %v", e.Loc)
			}
		}
	})
	t.Run("same as the decoder for a value that decoded without error", func(t *testing.T) {
		it := typ.FieldByName("inner").Type
		dec, err := it.Decoder()
		must(t, err)
		in := map[string]any{"a": int64(2), "b": int64(9)}
		var got chkJoined
		want := dec.Decode(reflect.ValueOf(&got).Elem(), in, loc)
		if len(want) != 1 {
			t.Fatalf("decoder: %+v", want)
		}
		errs := it.CallHook(reflect.ValueOf(&got).Elem(), in, loc)
		if !reflect.DeepEqual(errs, want) {
			t.Fatalf("CallHook = %+v\nDecode   = %+v", errs, want)
		}
	})
	t.Run("pointers and Opt are looked through", func(t *testing.T) {
		pt := typ.FieldByName("p").Type
		if errs := pt.CallHook(reflect.ValueOf((*chkEven)(nil)), nil, loc); errs != nil {
			t.Fatalf("nil: %+v", errs)
		}
		odd := chkEven(1)
		if errs := pt.CallHook(reflect.ValueOf(&odd), nil, loc); len(errs) != 1 {
			t.Fatalf("errs = %+v", errs)
		}
		ot := typ.FieldByName("o").Type
		if errs := ot.CallHook(reflect.ValueOf(Opt[chkEven]{}), nil, loc); errs != nil {
			t.Fatalf("unset: %+v", errs)
		}
		if errs := ot.CallHook(reflect.ValueOf(Some(chkEven(1))), nil, loc); len(errs) != 1 {
			t.Fatalf("errs = %+v", errs)
		}
	})
	t.Run("a type without a hook", func(t *testing.T) {
		pt := typ.FieldByName("evens").Type
		if errs := pt.CallHook(reflect.ValueOf([]chkEven{1}), nil, loc); errs != nil {
			t.Fatalf("errs = %+v", errs)
		}
		if typ.CallHook(reflect.ValueOf(chkHolder{}), nil, loc) != nil {
			t.Fatal("no hook")
		}
	})
}
