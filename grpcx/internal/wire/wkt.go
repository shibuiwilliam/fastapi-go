package wire

import (
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The range of google.protobuf.Timestamp: 0001-01-01T00:00:00Z to
// 9999-12-31T23:59:59Z.
const (
	minTimestamp = -62135596800
	maxTimestamp = 253402300799
	// the largest whole number of seconds of a time.Duration
	maxDurationSeconds = math.MaxInt64 / int64(time.Second)
)

// scan calls fn for each field of the message x. fn returns the number of bytes
// it used, or -1 to have the field skipped as unknown.
func scan(x []byte, fn func(num protowire.Number, wt protowire.Type, b []byte) (int, error)) error {
	for len(x) > 0 {
		num, wt, k := protowire.ConsumeTag(x)
		if k < 0 {
			return parseError(k)
		}
		x = x[k:]
		used, err := fn(num, wt, x)
		if err != nil {
			return err
		}
		if used < 0 {
			if used = protowire.ConsumeFieldValue(num, wt, x); used < 0 {
				return parseError(used)
			}
		}
		x = x[used:]
	}
	return nil
}

// secondsNanos reads the two fields of Timestamp and Duration.
func secondsNanos(x []byte) (sec int64, nanos int32, err error) {
	err = scan(x, func(num protowire.Number, wt protowire.Type, b []byte) (int, error) {
		if wt != protowire.VarintType || (num != 1 && num != 2) {
			return -1, nil
		}
		u, c := protowire.ConsumeVarint(b)
		if c < 0 {
			return 0, parseError(c)
		}
		if num == 1 {
			sec = int64(u)
		} else {
			nanos = int32(u)
		}
		return c, nil
	})
	return sec, nanos, err
}

func (d *decoder) timestamp(v reflect.Value, x []byte) error {
	sec, nanos, err := secondsNanos(x)
	if err != nil {
		return err
	}
	if sec < minTimestamp || sec > maxTimestamp || nanos < 0 || nanos > 999999999 {
		d.addConv([]schema.ErrorDetail{schema.NewErrorDetail("datetime_type", nil, nil)})
		return nil
	}
	v.Set(reflect.ValueOf(time.Unix(sec, int64(nanos)).UTC()))
	return nil
}

func (d *decoder) duration(n *node, v reflect.Value, x []byte) error {
	sec, nanos, err := secondsNanos(x)
	if err != nil {
		return err
	}
	if nanos <= -1e9 || nanos >= 1e9 || (sec > 0 && nanos < 0) || (sec < 0 && nanos > 0) {
		d.addConv([]schema.ErrorDetail{schema.NewErrorDetail("time_delta_type", nil, nil)})
		return nil
	}
	if sec > maxDurationSeconds || sec < -maxDurationSeconds ||
		(sec == maxDurationSeconds && int64(nanos) > math.MaxInt64-sec*int64(time.Second)) ||
		(sec == -maxDurationSeconds && int64(nanos) < math.MinInt64-sec*int64(time.Second)) {
		d.overflow(n, v, float64(sec)+float64(nanos)/1e9) // schema reports it as it does for REST
		return nil
	}
	v.SetInt(sec*int64(time.Second) + int64(nanos))
	return nil
}

func (d *decoder) setAny(n *node, v reflect.Value, val any) {
	if n.raw {
		b, err := json.Marshal(val)
		if err != nil {
			e := schema.NewErrorDetail("value_error", nil, map[string]any{"error": err})
			d.addConv([]schema.ErrorDetail{e})
			return
		}
		v.SetBytes(b)
		return
	}
	if val == nil {
		v.SetZero()
		return
	}
	v.Set(reflect.ValueOf(val))
}

// valueMsg reads a google.protobuf.Value: nil, bool, float64, string,
// map[string]any or []any.
func (d *decoder) valueMsg(x []byte, depth int) (any, error) {
	if depth > d.lim.MaxDepth {
		return nil, decodeErrorf("exceeded the maximum nesting depth of %d", d.lim.MaxDepth)
	}
	d.mem += valueOverhead
	var out any
	err := scan(x, func(num protowire.Number, wt protowire.Type, b []byte) (int, error) {
		switch {
		case num == 1 && wt == protowire.VarintType:
			_, c := protowire.ConsumeVarint(b)
			if c < 0 {
				return 0, parseError(c)
			}
			out = nil
			return c, nil
		case num == 2 && wt == protowire.Fixed64Type:
			u, c := protowire.ConsumeFixed64(b)
			if c < 0 {
				return 0, parseError(c)
			}
			out = math.Float64frombits(u)
			return c, nil
		case num == 3 && wt == protowire.BytesType:
			s, c := protowire.ConsumeBytes(b)
			if c < 0 {
				return 0, parseError(c)
			}
			if !utf8.Valid(s) {
				return 0, decodeErrorf("invalid UTF-8 in a google.protobuf.Value string")
			}
			out = string(s)
			return c, nil
		case num == 4 && wt == protowire.VarintType:
			u, c := protowire.ConsumeVarint(b)
			if c < 0 {
				return 0, parseError(c)
			}
			out = u != 0
			return c, nil
		case num == 5 && wt == protowire.BytesType:
			s, c := protowire.ConsumeBytes(b)
			if c < 0 {
				return 0, parseError(c)
			}
			m, err := d.structMsg(s, depth+1)
			out = m
			return c, err
		case num == 6 && wt == protowire.BytesType:
			s, c := protowire.ConsumeBytes(b)
			if c < 0 {
				return 0, parseError(c)
			}
			l, err := d.listMsg(s, depth+1)
			out = l
			return c, err
		}
		return -1, nil
	})
	return out, err
}

// structMsg reads a google.protobuf.Struct.
func (d *decoder) structMsg(x []byte, depth int) (map[string]any, error) {
	if depth > d.lim.MaxDepth {
		return nil, decodeErrorf("exceeded the maximum nesting depth of %d", d.lim.MaxDepth)
	}
	out := map[string]any{}
	d.mem += structOverhead
	err := scan(x, func(num protowire.Number, wt protowire.Type, b []byte) (int, error) {
		if num != 1 || wt != protowire.BytesType {
			return -1, nil
		}
		entry, c := protowire.ConsumeBytes(b)
		if c < 0 {
			return 0, parseError(c)
		}
		var key string
		var val any
		err := scan(entry, func(num protowire.Number, wt protowire.Type, b []byte) (int, error) {
			switch {
			case num == 1 && wt == protowire.BytesType:
				s, c := protowire.ConsumeBytes(b)
				if c < 0 {
					return 0, parseError(c)
				}
				if !utf8.Valid(s) {
					return 0, decodeErrorf("invalid UTF-8 in a google.protobuf.Struct key")
				}
				key = string(s)
				return c, nil
			case num == 2 && wt == protowire.BytesType:
				s, c := protowire.ConsumeBytes(b)
				if c < 0 {
					return 0, parseError(c)
				}
				var err error
				val, err = d.valueMsg(s, depth+1)
				return c, err
			}
			return -1, nil
		})
		if err != nil {
			return 0, err
		}
		d.mem += valueOverhead + int64(len(key))
		if len(out) == 0 {
			d.mem += mapGroupCost
		}
		out[key] = val
		return c, nil
	})
	return out, err
}

// listMsg reads a google.protobuf.ListValue.
func (d *decoder) listMsg(x []byte, depth int) ([]any, error) {
	if depth > d.lim.MaxDepth {
		return nil, decodeErrorf("exceeded the maximum nesting depth of %d", d.lim.MaxDepth)
	}
	out := []any{}
	d.mem += listOverhead
	err := scan(x, func(num protowire.Number, wt protowire.Type, b []byte) (int, error) {
		if num != 1 || wt != protowire.BytesType {
			return -1, nil
		}
		s, c := protowire.ConsumeBytes(b)
		if c < 0 {
			return 0, parseError(c)
		}
		val, err := d.valueMsg(s, depth+1)
		if err != nil {
			return 0, err
		}
		out = append(out, val)
		return c, nil
	})
	return out, err
}

// wrapper reads a google.protobuf.XxxValue into v, the scalar the wrapper holds.
func (d *decoder) wrapper(n *node, v reflect.Value, x []byte, depth int) error {
	return scan(x, func(num protowire.Number, wt protowire.Type, b []byte) (int, error) {
		if num == 1 && wt == n.elem.wt {
			return d.readValue(n.elem, v, b, depth, instRef{})
		}
		return -1, nil
	})
}

// ---------------------------------------------------------------------------
// encoding

// appendTimestamp writes the fields of a Timestamp.
func appendTimestamp(b []byte, v reflect.Value) ([]byte, error) {
	var t time.Time
	if v.CanAddr() {
		t = *v.Addr().Interface().(*time.Time)
	} else {
		t = v.Interface().(time.Time)
	}
	sec := t.Unix()
	if sec < minTimestamp || sec > maxTimestamp {
		return b, encodeErrorf("the time %v is outside the range of google.protobuf.Timestamp (years 1 to 9999)", t)
	}
	if sec != 0 {
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(sec))
	}
	if ns := t.Nanosecond(); ns != 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(int64(ns)))
	}
	return b, nil
}

// appendDuration writes the fields of a Duration.
func appendDuration(b []byte, v reflect.Value) []byte {
	d := v.Int()
	if sec := d / int64(time.Second); sec != 0 {
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(sec))
	}
	if ns := d % int64(time.Second); ns != 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(ns))
	}
	return b
}

var (
	anyType    = reflect.TypeFor[any]()
	mapAnyType = reflect.TypeFor[map[string]any]()
	listType   = reflect.TypeFor[[]any]()
)

// valueOf reads the Go value of a google.protobuf.Value position.
func valueOf(n *node, v reflect.Value) (any, error) {
	if n.raw {
		if v.Len() == 0 {
			return nil, nil
		}
		var x any
		if err := json.Unmarshal(v.Bytes(), &x); err != nil {
			return nil, encodeErrorf("the json.RawMessage is not valid JSON: %v", err)
		}
		return x, nil
	}
	if v.IsNil() {
		return nil, nil
	}
	return v.Interface(), nil
}

// appendValueBody writes the fields of a google.protobuf.Value for x.
func appendValueBody(b []byte, x any, depth int) ([]byte, error) {
	if depth > MaxDepth {
		return b, encodeErrorf("a google.protobuf.Value is nested deeper than %d", MaxDepth)
	}
	switch t := x.(type) {
	case nil:
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		return protowire.AppendVarint(b, 0), nil
	case bool:
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		return protowire.AppendVarint(b, protowire.EncodeBool(t)), nil
	case float64:
		b = protowire.AppendTag(b, 2, protowire.Fixed64Type)
		return protowire.AppendFixed64(b, math.Float64bits(t)), nil
	case string:
		if !utf8.ValidString(t) {
			return b, encodeErrorf("a google.protobuf.Value string is not valid UTF-8")
		}
		b = protowire.AppendTag(b, 3, protowire.BytesType)
		return protowire.AppendString(b, t), nil
	case map[string]any:
		b = protowire.AppendTag(b, 5, protowire.BytesType)
		b, pos := beginLen(b)
		b, err := appendStructBody(b, t, depth+1)
		return endLen(b, pos), err
	case []any:
		b = protowire.AppendTag(b, 6, protowire.BytesType)
		b, pos := beginLen(b)
		b, err := appendListBody(b, t, depth+1)
		return endLen(b, pos), err
	case int:
		return appendValueBody(b, float64(t), depth)
	case int8:
		return appendValueBody(b, float64(t), depth)
	case int16:
		return appendValueBody(b, float64(t), depth)
	case int32:
		return appendValueBody(b, float64(t), depth)
	case int64:
		return appendValueBody(b, float64(t), depth)
	case uint:
		return appendValueBody(b, float64(t), depth)
	case uint8:
		return appendValueBody(b, float64(t), depth)
	case uint16:
		return appendValueBody(b, float64(t), depth)
	case uint32:
		return appendValueBody(b, float64(t), depth)
	case uint64:
		return appendValueBody(b, float64(t), depth)
	case float32:
		return appendValueBody(b, float64(t), depth)
	}
	// Any other Go value is what its JSON form says.
	raw, err := json.Marshal(x)
	if err != nil {
		return b, encodeErrorf("the value %T cannot be written as a google.protobuf.Value: %v", x, err)
	}
	var y any
	if err := json.Unmarshal(raw, &y); err != nil {
		return b, encodeErrorf("the value %T cannot be written as a google.protobuf.Value: %v", x, err)
	}
	switch y.(type) {
	case nil, bool, float64, string, map[string]any, []any:
		return appendValueBody(b, y, depth)
	}
	return b, encodeErrorf("the value %T cannot be written as a google.protobuf.Value", x)
}

func appendStructBody(b []byte, m map[string]any, depth int) ([]byte, error) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !utf8.ValidString(k) {
			return b, encodeErrorf("a google.protobuf.Struct key is not valid UTF-8")
		}
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		var pos int
		b, pos = beginLen(b)
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, k)
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		var vpos int
		b, vpos = beginLen(b)
		var err error
		if b, err = appendValueBody(b, m[k], depth+1); err != nil {
			return b, err
		}
		b = endLen(b, vpos)
		b = endLen(b, pos)
	}
	return b, nil
}

func appendListBody(b []byte, l []any, depth int) ([]byte, error) {
	for _, x := range l {
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		var pos int
		b, pos = beginLen(b)
		var err error
		if b, err = appendValueBody(b, x, depth+1); err != nil {
			return b, err
		}
		b = endLen(b, pos)
	}
	return b, nil
}
