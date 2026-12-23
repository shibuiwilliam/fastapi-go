package schema

import (
	"math"
	"math/big"
	"net/netip"
	"reflect"
	"time"
	"unicode/utf8"
)

// This file converts the scalar values of a JSON body (bool, int, float, str) to
// Go scalars with pydantic's lax rules for a Python value (docs/reference/pydantic.md
// 3). A str input is converted exactly as a str from a path or query parameter, by
// Type.setString (lax.go); the other inputs are handled here.

// decodeScalar validates in against a scalar kind and stores it in dst.
func (d *decoder) decodeScalar(st *decState, dst reflect.Value, in any) {
	cons := d.activeCons(st)
	if s, ok := in.(string); ok {
		if !strIsExact(d.kind) {
			st.floor(exLax)
		}
		switch {
		case d.kind == KindString && cons == nil:
			dst.SetString(s)
		case st.noChecks:
			// a default: converted, not checked
			if e := d.t.convertString(dst, s); e != nil {
				st.addDetail(e)
			}
		default:
			// setString checks the constraint tags of the node after converting
			if e := d.t.setString(dst, s); e != nil {
				st.addDetail(e)
			}
		}
		return
	}
	switch d.kind {
	case KindBool:
		d.decodeBool(st, dst, in)
	case KindInt, KindUint:
		d.decodeInt(st, dst, in)
	case KindFloat:
		d.decodeFloat(st, dst, in)
	case KindString:
		if b, ok := in.([]byte); ok {
			st.floor(exLax)
			if !utf8.Valid(b) {
				st.add("string_unicode", in)
				return
			}
			str := string(b)
			if cons != nil {
				if e := cons.checkString(str); e != nil {
					e.setInput(in)
					st.addDetail(e)
					return
				}
			}
			dst.SetString(str)
			return
		}
		st.add("string_type", in)
	case KindBytes:
		if b, ok := in.([]byte); ok {
			if cons != nil {
				if e := cons.checkBytes(len(b)); e != nil {
					e.setInput(in)
					st.addDetail(e)
					return
				}
			}
			dst.SetBytes(append([]byte(nil), b...))
			return
		}
		st.add("bytes_type", in)
	case KindTime:
		st.floor(exLax)
		d.decodeTime(st, dst, in)
	case KindEmail:
		st.add("string_type", in)
	case KindWebURL:
		st.add("url_type", in)
	case KindDate:
		st.floor(exLax)
		d.decodeDate(st, dst, in)
	case KindTimeOfDay:
		st.floor(exLax)
		d.decodeTimeOfDay(st, dst, in)
	case KindDuration:
		st.floor(exLax)
		d.decodeDuration(st, dst, in)
	case KindUUID:
		st.add("uuid_type", in)
	case KindIP, KindPrefix:
		d.decodeIP(st, dst, in)
	case KindURL:
		st.add("url_type", in)
	case KindText:
		st.add("string_type", in)
	case KindEnum:
		st.floor(exLax)
		d.decodeEnum(st, dst, in)
	default:
		st.add("model_attributes_type", in)
	}
}

// decodeBool: bool; the ints 0 and 1; floats 0.0 and 1.0 (other whole floats are
// bool_parsing, the rest bool_type) (validate_bool, int_as_bool).
func (d *decoder) decodeBool(st *decState, dst reflect.Value, in any) {
	switch x := in.(type) {
	case bool:
		dst.SetBool(x)
	case int64:
		st.floor(exLax)
		if x != 0 && x != 1 {
			st.add("bool_parsing", in)
			return
		}
		dst.SetBool(x == 1)
	case float64:
		st.floor(exLax)
		// a whole float inside the i64 range follows the int rule (float_as_int)
		switch i, typ := floatAsInt(x); {
		case typ != "":
			st.add("bool_type", in)
		case i != 0 && i != 1:
			st.add("bool_parsing", in)
		default:
			dst.SetBool(i == 1)
		}
	default:
		st.add("bool_type", in)
	}
}

// pyIntOf reads a Python int out of an input: a bool counts as 0 or 1.
func pyIntOf(in any) (v int64, b *big.Int, ok bool) {
	switch x := in.(type) {
	case bool:
		if x {
			return 1, nil, true
		}
		return 0, nil, true
	case int64:
		return x, nil, true
	case *big.Int:
		return 0, x, true
	}
	return 0, nil, false
}

// floatAsInt is float_as_int: a whole float strictly inside the i64 range.
func floatAsInt(f float64) (v int64, typ string) {
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		return 0, "finite_number"
	case f != math.Trunc(f):
		return 0, "int_from_float"
	case f > -(1<<63) && f < 1<<63:
		return int64(f), ""
	}
	return 0, "int_parsing_size"
}

// decodeInt: ints (arbitrary precision), bools, whole floats; the value must fit the
// Go type, otherwise less_than_equal / greater_than_equal with the type's bound
// (decision D-027 D1).
func (d *decoder) decodeInt(st *decState, dst reflect.Value, in any) {
	iv, bv, ok := pyIntOf(in)
	if _, isBool := in.(bool); isBool {
		st.floor(exLax)
	}
	if !ok {
		f, isFloat := in.(float64)
		if !isFloat {
			st.add("int_type", in)
			return
		}
		st.floor(exLax)
		var typ string
		if iv, typ = floatAsInt(f); typ != "" {
			st.add(typ, in)
			return
		}
	}
	if p := d.activeCons(st); p != nil {
		// the plan holds the range of the type among its bounds, so a value that
		// passes fits the Go type
		v := pyIntOfInt64(iv)
		if bv != nil {
			v = pyIntOfBig(bv)
		}
		if e := p.checkInt(v); e != nil {
			e.setInput(in)
			st.addDetail(e)
			return
		}
		switch {
		case d.kind == KindInt:
			dst.SetInt(iv)
		case bv != nil:
			dst.SetUint(bv.Uint64())
		default:
			dst.SetUint(uint64(iv))
		}
		return
	}
	bits := d.t.Bits
	if d.kind == KindInt {
		lo, hi := minInt64(bits), maxInt64(bits)
		switch {
		case bv != nil && bv.Sign() < 0, bv == nil && iv < lo:
			st.add("greater_than_equal", in, "ge", lo)
		case bv != nil, iv > hi:
			st.add("less_than_equal", in, "le", hi)
		default:
			dst.SetInt(iv)
		}
		return
	}
	hi := maxUint64(bits)
	switch {
	case bv != nil && bv.Sign() < 0, bv == nil && iv < 0:
		st.add("greater_than_equal", in, "ge", int64(0))
	case bv != nil && (!bv.IsUint64() || bv.Uint64() > hi), bv == nil && uint64(iv) > hi:
		if hi > math.MaxInt64 {
			st.add("less_than_equal", in, "le", hi)
		} else {
			st.add("less_than_equal", in, "le", int64(hi))
		}
	case bv != nil:
		dst.SetUint(bv.Uint64())
	default:
		dst.SetUint(uint64(iv))
	}
}

// decodeFloat: floats, ints and bools (a huge int that does not fit a float is
// float_type, as pydantic's extraction fails). A float32 field is range checked
// like an integer (decision D-027 D1).
func (d *decoder) decodeFloat(st *decState, dst reflect.Value, in any) {
	var f float64
	switch x := in.(type) {
	case float64:
		f = x
	case int64:
		st.floor(exStrict)
		f = float64(x)
	case bool:
		st.floor(exLax)
		if x {
			f = 1
		}
	case *big.Int:
		st.floor(exStrict)
		var ok bool
		if f, ok = bigToFloat(x); !ok {
			st.add("float_type", in)
			return
		}
	default:
		st.add("float_type", in)
		return
	}
	if p := d.activeCons(st); p != nil {
		// the plan checks the range of a float32 in its place among the bounds
		if e := p.checkFloat(f); e != nil {
			e.setInput(in)
			st.addDetail(e)
			return
		}
		dst.SetFloat(f)
		return
	}
	if d.t.Bits == 32 && !math.IsNaN(f) && !math.IsInf(f, 0) {
		if f > math.MaxFloat32 {
			st.add("less_than_equal", in, "le", float64(math.MaxFloat32))
			return
		}
		if f < -math.MaxFloat32 {
			st.add("greater_than_equal", in, "ge", -float64(math.MaxFloat32))
			return
		}
	}
	dst.SetFloat(f)
}

// numberAsFloat reads an int, float or bool input as a float, the way the
// datetime and timedelta validators read a number: ok is false for other inputs
// and for an int too large for a float.
func numberAsFloat(in any) (f float64, ok bool) {
	switch x := in.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case *big.Int:
		return bigToFloat(x)
	}
	return 0, false
}

// decodeTime: an int or float is a Unix timestamp (seconds, or milliseconds above
// 2e10), UTC; a bool is datetime_type (int_as_datetime, float_as_datetime).
func (d *decoder) decodeTime(st *decState, dst reflect.Value, in any) {
	var dt spDateTime
	var e spErr
	switch x := in.(type) {
	case int64:
		dt, e = spFromTimestamp(x, 0, spInfer)
	case float64, *big.Int:
		f, ok := numberAsFloat(x)
		if !ok {
			st.add("datetime_type", in)
			return
		}
		dt, e = spFromFloat(f)
	default:
		st.add("datetime_type", in)
		return
	}
	if e != spOK {
		st.add("datetime_parsing", in, "error", e.String())
		return
	}
	if dt.date.year == 0 {
		st.add("datetime_parsing", in, "error", "year 0 is out of range")
		return
	}
	tm := dt.goTime()
	if p := d.activeCons(st); p != nil {
		if e := p.checkTime(tm); e != nil {
			e.setInput(in)
			st.addDetail(e)
			return
		}
	}
	setValue(dst, tm)
}

// decodeDuration: an int, float or bool is a number of seconds (int_as_duration,
// float_as_duration); the result must fit time.Duration (decision D-027 D1).
func (d *decoder) decodeDuration(st *decState, dst reflect.Value, in any) {
	var sd spDuration
	var e spErr
	switch x := in.(type) {
	case bool:
		sd, e = durationFromSeconds(btoi(x))
	case int64:
		sd, e = durationFromSeconds(x)
	case float64, *big.Int:
		f, ok := numberAsFloat(x)
		if !ok {
			st.add("time_delta_type", in)
			return
		}
		sd, e = durationFromFloat(f)
	default:
		st.add("time_delta_type", in)
		return
	}
	if e != spOK {
		st.add("time_delta_parsing", in, "error", e.String())
		return
	}
	secs := uint64(sd.day)*86400 + uint64(sd.second)
	if secs > maxDurationMicro/1_000_000 || secs*1_000_000+uint64(sd.microus) > maxDurationMicro {
		if sd.positive {
			st.add("less_than_equal", in, "le", humanTimedelta(maxDurationMicro))
		} else {
			st.add("greater_than_equal", in, "ge", humanTimedelta(-maxDurationMicro))
		}
		return
	}
	us := int64(secs*1_000_000 + uint64(sd.microus))
	if !sd.positive {
		us = -us
	}
	if p := d.activeCons(st); p != nil {
		if e := p.checkDuration(time.Duration(us * 1000)); e != nil {
			e.setInput(in)
			st.addDetail(e)
			return
		}
	}
	dst.SetInt(us * 1000)
}

// activeCons returns the constraint plan of the node, or nil when there is none or
// the decode is of a default, which is not checked.
func (d *decoder) activeCons(st *decState) *constraintPlan {
	if st.noChecks {
		return nil
	}
	return d.cons
}

func btoi(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// durationFromSeconds is int_as_duration.
func durationFromSeconds(total int64) (spDuration, spErr) {
	positive := total >= 0
	var abs uint64
	if positive {
		abs = uint64(total)
	} else {
		abs = -uint64(total) // wraps correctly for math.MinInt64
	}
	if abs/86400 > math.MaxUint32 {
		return spDuration{}, spDurationDaysTooLarge
	}
	sd := spDuration{positive: positive, day: uint32(abs / 86400), second: uint32(abs % 86400)}
	e := sd.normalize()
	return sd, e
}

// durationFromFloat is float_as_duration.
func durationFromFloat(f float64) (spDuration, spErr) {
	positive := f >= 0
	abs := math.Abs(f)
	micro := math.Round((abs - math.Trunc(abs)) * 1_000_000)
	var secs uint64
	if abs >= math.MaxUint64 {
		secs = math.MaxUint64
	} else {
		secs = uint64(abs)
	}
	sd := spDuration{positive: positive, day: spSatUint32(abs / 86400), second: uint32(secs % 86400), microus: spSatUint32(micro)}
	e := sd.normalize()
	return sd, e
}

// decodeIP: IPvAnyAddress / IPvAnyNetwork also accept an int (and a bool, which is
// an int in Python): 0 to 2**32-1 is an IPv4 address, up to 2**128-1 an IPv6
// address; a network from an int is a host network (/32 or /128). Anything else is
// ip_any_address / ip_any_network.
func (d *decoder) decodeIP(st *decState, dst reflect.Value, in any) {
	fail := "ip_any_address"
	if d.kind == KindPrefix {
		fail = "ip_any_network"
	}
	iv, bv, ok := pyIntOf(in)
	if !ok || (bv == nil && iv < 0) || (bv != nil && (bv.Sign() < 0 || bv.BitLen() > 128)) {
		st.add(fail, in)
		return
	}
	n := bv
	if n == nil {
		n = big.NewInt(iv)
	}
	var a netip.Addr
	if n.BitLen() <= 32 {
		var b [4]byte
		n.FillBytes(b[:])
		a = netip.AddrFrom4(b)
	} else {
		var b [16]byte
		n.FillBytes(b[:])
		a = netip.AddrFrom16(b)
	}
	if d.kind == KindPrefix {
		setValue(dst, netip.PrefixFrom(a, a.BitLen()))
		return
	}
	setValue(dst, a)
}

// decodeEnum: the member of an Enum type for a non-string input (a string goes
// through setEnum). A str enum accepts only a str. An int enum takes ints, bools
// and whole floats (lax int); a float enum takes floats, ints and bools. A big
// int is int_parsing_size for an int enum; anything else is "enum".
func (d *decoder) decodeEnum(st *decState, dst reflect.Value, in any) {
	info := d.t.Enum
	switch info.Base {
	case KindInt, KindUint:
		var i int64
		switch x := in.(type) {
		case bool:
			i = btoi(x)
		case int64:
			i = x
		case *big.Int:
			st.add("int_parsing_size", in)
			return
		case float64:
			v, typ := floatAsInt(x)
			if typ != "" {
				d.enumError(st, in)
				return
			}
			i = v
		default:
			d.enumError(st, in)
			return
		}
		for _, m := range info.Values {
			switch v := m.Value.(type) {
			case int64:
				if v == i {
					dst.Set(m.Go)
					return
				}
			case uint64:
				if i >= 0 && v == uint64(i) {
					dst.Set(m.Go)
					return
				}
			}
		}
	case KindFloat:
		f, ok := numberAsFloat(in)
		if b, isBool := in.(bool); isBool {
			f, ok = float64(btoi(b)), true
		}
		if ok {
			for _, m := range info.Values {
				if m.Value.(float64) == f {
					dst.Set(m.Go)
					return
				}
			}
		}
	}
	d.enumError(st, in)
}

func (d *decoder) enumError(st *decState, in any) {
	vals := make([]any, len(d.t.Enum.Values))
	for i, m := range d.t.Enum.Values {
		vals[i] = m.Value
	}
	st.add("enum", in, "expected", expectedRepr(vals))
}

// decodeLiteral validates a field with an `enum` tag (pydantic: Literal). A str
// literal matches only an equal str. A numeric or bool literal matches by Python
// equality, so 1, 1.0 and true all match Literal[1]; a str never does. An int
// literal given an int beyond i64 is int_parsing_size (literal.rs validate).
func (d *decoder) decodeLiteral(st *decState, dst reflect.Value, in any) {
	t := d.t
	fail := func() { st.add("literal_error", in, "expected", expectedRepr(t.Literal)) }
	if t.Kind == KindString {
		s, ok := in.(string)
		if !ok {
			fail()
			return
		}
		for _, m := range t.Literal {
			if m.(string) == s {
				dst.SetString(s)
				return
			}
		}
		fail()
		return
	}
	// the numeric value of the input, as a float for the comparison
	var f float64
	switch x := in.(type) {
	case bool:
		f = float64(btoi(x))
	case int64:
		f = float64(x)
	case float64:
		f = x
	case *big.Int:
		if t.Kind == KindInt || t.Kind == KindUint {
			st.add("int_parsing_size", in)
			return
		}
		var ok bool
		if f, ok = bigToFloat(x); !ok {
			fail()
			return
		}
	default:
		fail()
		return
	}
	if i, ok := in.(int64); ok && (t.Kind == KindInt || t.Kind == KindUint) {
		// exact comparison for large ints (a float cannot tell 2**53 and 2**53+1 apart)
		for _, m := range t.Literal {
			switch v := m.(type) {
			case int64:
				if v == i {
					dst.SetInt(v)
					return
				}
			case uint64:
				if i >= 0 && v == uint64(i) {
					dst.SetUint(v)
					return
				}
			}
		}
		fail()
		return
	}
	for _, m := range t.Literal {
		switch v := m.(type) {
		case int64:
			if float64(v) == f {
				dst.SetInt(v)
				return
			}
		case uint64:
			if float64(v) == f {
				dst.SetUint(v)
				return
			}
		case float64:
			if v == f {
				dst.SetFloat(v)
				return
			}
		case bool:
			if f == float64(btoi(v)) {
				dst.SetBool(v)
				return
			}
		}
	}
	fail()
}

// strIsExact reports whether a str input is an exact match for a node of the kind:
// a str for a str, and for the types that pydantic validates with a plain function
// (an IP address or network, an e-mail address, a custom text type), which does not
// lower the exactness. Every other conversion of a str is a lax one.
func strIsExact(k Kind) bool {
	switch k {
	case KindString, KindIP, KindPrefix, KindText, KindEmail:
		return true
	}
	return false
}
