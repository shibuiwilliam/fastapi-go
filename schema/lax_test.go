package schema

import (
	"encoding/json"
	"errors"
	"math"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// laxNode compiles T for the tests.
func laxNode[T any](t testing.TB) *Type {
	t.Helper()
	n, err := CompileFor[T]()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// laxConv converts s to a T, returning the value and the error.
func laxConv[T any](t testing.TB, s string) (T, *ErrorDetail) {
	t.Helper()
	var v T
	e := laxNode[T](t).SetFromString(reflect.ValueOf(&v).Elem(), s)
	return v, e
}

func wantLax[T comparable](t *testing.T, s string, want T) {
	t.Helper()
	got, e := laxConv[T](t, s)
	if e != nil {
		t.Errorf("%T(%q): unexpected error %+v", want, s, *e)
		return
	}
	if got != want {
		t.Errorf("%T(%q) = %v, want %v", want, s, got, want)
	}
}

func wantLaxErr[T any](t *testing.T, s, typ, msg string) *ErrorDetail {
	t.Helper()
	got, e := laxConv[T](t, s)
	if e == nil {
		t.Errorf("%T(%q) = %v, want error %s", got, s, got, typ)
		return nil
	}
	if e.Type != typ {
		t.Errorf("%T(%q): type %q (%s), want %q", got, s, e.Type, e.Msg, typ)
	}
	if msg != "" && e.Msg != msg {
		t.Errorf("%T(%q): msg %q, want %q", got, s, e.Msg, msg)
	}
	if e.Input != s {
		t.Errorf("%T(%q): input %v, want the string", got, s, e.Input)
	}
	if len(e.Loc) != 0 || e.Loc == nil {
		t.Errorf("%T(%q): loc %#v, want empty non-nil", got, s, e.Loc)
	}
	return e
}

func TestLaxBool(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"1", "t", "T", "y", "Y", "on", "ON", "On", "yes", "YES", "true", "TRUE", "TrUe"} {
		wantLax(t, s, true)
	}
	for _, s := range []string{"0", "f", "F", "n", "N", "off", "OFF", "no", "No", "false", "FALSE", "fAlSe"} {
		wantLax(t, s, false)
	}
	for _, s := range []string{"", " ", "2", "-1", "01", "00", "10", " true", "true ", "yes ", "1.0", "null", "None", "tru", "nope", "ſ", "yeſ", "oN\x00"} {
		wantLaxErr[bool](t, s, "bool_parsing", "Input should be a valid boolean, unable to interpret input")
	}
}

func TestLaxInt(t *testing.T) {
	t.Parallel()
	ok := map[string]int64{
		"0": 0, "-0": 0, "+0": 0, "1": 1, "+1": 1, "-1": -1, "007": 7, "-007": -7, "1_000": 1000, "0_1": 1,
		"  1  ": 1, "\t1\n": 1, " 1 ": 1, "1.0": 1, "1.00": 1, "-1.0": -1, "00.0": 0, "1_000.0": 1000,
		"9223372036854775807": math.MaxInt64, "-9223372036854775808": math.MinInt64,
	}
	for s, want := range ok {
		wantLax(t, s, want)
	}
	for _, s := range []string{"", " ", "-", "+", "1e3", "0x10", "0b1", "1 000", "inf", "nan", "+-1", "--1", "-+1", "++1",
		"1__0", "_1", "1_", "1.", "1.5", "1.10", "٣", "1,5", "true", "1\x00", ".0", "- 1", "1-"} {
		wantLaxErr[int64](t, s, "int_parsing", "Input should be a valid integer, unable to parse string as an integer")
	}
	// 4300 digits are read, 4301 are int_parsing_size (and then it is out of range for int64)
	wantLaxErr[int64](t, strings.Repeat("9", 4301), "int_parsing_size", "Unable to parse input string as an integer, exceeded maximum size")
	e := wantLaxErr[int64](t, strings.Repeat("9", 4300), "less_than_equal", "Input should be less than or equal to 9223372036854775807")
	if e != nil && e.Ctx["le"] != int64(math.MaxInt64) {
		t.Errorf("ctx = %#v", e.Ctx)
	}
	// "+" and "_" make the string take the cleaning path, where the size limit is int_parsing
	wantLaxErr[int64](t, "+"+strings.Repeat("9", 4301), "int_parsing", "")
}

func TestLaxIntRanges(t *testing.T) {
	t.Parallel()
	// decision D-027 D1: out of range for the Go type is less_than_equal / greater_than_equal
	// with the bound of the type in ctx
	type tc struct {
		name string
		fn   func(string) (any, *ErrorDetail)
		s    string
		typ  string
		ctx  any
	}
	conv := func(name string, f func(string) (any, *ErrorDetail)) func(string) (any, *ErrorDetail) { return f }
	i8 := conv("int8", func(s string) (any, *ErrorDetail) { return laxConv[int8](t, s) })
	u8 := conv("uint8", func(s string) (any, *ErrorDetail) { return laxConv[uint8](t, s) })
	u64 := conv("uint64", func(s string) (any, *ErrorDetail) { return laxConv[uint64](t, s) })
	i64 := conv("int64", func(s string) (any, *ErrorDetail) { return laxConv[int64](t, s) })
	for _, c := range []tc{
		{"int8", i8, "128", "less_than_equal", int64(127)},
		{"int8", i8, "-129", "greater_than_equal", int64(-128)},
		{"int8", i8, "99999999999999999999999", "less_than_equal", int64(127)},
		{"int8", i8, "-99999999999999999999999", "greater_than_equal", int64(-128)},
		{"uint8", u8, "256", "less_than_equal", int64(255)},
		{"uint8", u8, "-1", "greater_than_equal", int64(0)},
		{"uint8", u8, "-99999999999999999999999", "greater_than_equal", int64(0)},
		{"uint64", u64, "18446744073709551616", "less_than_equal", uint64(math.MaxUint64)},
		{"int64", i64, "9223372036854775808", "less_than_equal", int64(math.MaxInt64)},
		{"int64", i64, "-9223372036854775809", "greater_than_equal", int64(math.MinInt64)},
	} {
		_, e := c.fn(c.s)
		if e == nil {
			t.Errorf("%s(%q): no error", c.name, c.s)
			continue
		}
		key := "le"
		if c.typ == "greater_than_equal" {
			key = "ge"
		}
		if e.Type != c.typ || e.Ctx[key] != c.ctx {
			t.Errorf("%s(%q): %s ctx %#v, want %s %v", c.name, c.s, e.Type, e.Ctx, c.typ, c.ctx)
		}
	}
	wantLax(t, "127", int8(127))
	wantLax(t, "-128", int8(-128))
	wantLax(t, "-0", uint8(0))
	wantLax(t, "18446744073709551615", uint64(math.MaxUint64))
	wantLax(t, "255", uint8(255))
}

func TestLaxFloat(t *testing.T) {
	t.Parallel()
	ok := map[string]float64{
		"0": 0, "1": 1, "-1.5": -1.5, ".5": 0.5, "5.": 5, "1e3": 1000, "1E3": 1000, "1e+3": 1000, "1e-3": 0.001,
		"+.5": 0.5, "1_000.5": 1000.5, " 1.5 ": 1.5, " 1.5 ": 1.5, "1e400": math.Inf(1), "-1e400": math.Inf(-1),
		"1e-400": 0, "inf": math.Inf(1), "-INF": math.Inf(-1), "Infinity": math.Inf(1), "+infinity": math.Inf(1),
	}
	for s, want := range ok {
		wantLax(t, s, want)
	}
	if v, e := laxConv[float64](t, "nAn"); e != nil || !math.IsNaN(v) {
		t.Errorf("nAn = %v, %v", v, e)
	}
	for _, s := range []string{"", ".", "-", "e5", "1e", "1e+", "0x1p3", "0x10", "1,5", "1__0", "_1", "1_", " 1_0", "1_0 ",
		"1.5.5", "infinit", "٣", "1 e5", "--1", "+-1", "nan_", "1.5f"} {
		wantLaxErr[float64](t, s, "float_parsing", "Input should be a valid number, unable to parse string as a number")
	}
	// a float32 is range-checked like an integer; NaN and Inf are out of range
	wantLax(t, "3.4028234663852886e38", float32(math.MaxFloat32))
	e := wantLaxErr[float32](t, "3.4028235e38", "less_than_equal", "Input should be less than or equal to 340282346638528860000000000000000000000")
	if e != nil && e.Ctx["le"] != float64(math.MaxFloat32) {
		t.Errorf("ctx %#v", e.Ctx)
	}
	wantLaxErr[float32](t, "-3.4028235e38", "greater_than_equal", "")
	// a float32 holds NaN and Inf, so they are accepted like for a float64
	wantLax(t, "inf", float32(math.Inf(1)))
	wantLax(t, "-Infinity", float32(math.Inf(-1)))
	if v, e := laxConv[float32](t, "nan"); e != nil || v == v {
		t.Errorf("float32 nan = %v, %v", v, e)
	}
	wantLaxErr[float32](t, "1e39", "less_than_equal", "")
	wantLaxErr[float32](t, "-1e39", "greater_than_equal", "")
	wantLax(t, "1e400", float32(math.Inf(1))) // +Inf as a float64, so accepted
}

func TestLaxStringAndBytes(t *testing.T) {
	t.Parallel()
	wantLax(t, "  keep me  ", "  keep me  ")
	wantLax(t, "", "")
	b, e := laxConv[[]byte](t, "héllo")
	if e != nil || string(b) != "héllo" {
		t.Errorf("bytes = %q, %v", b, e)
	}
}

func TestLaxUUID(t *testing.T) {
	t.Parallel()
	want, _ := ParseUUID("12345678-1234-5678-1234-567812345678")
	for _, s := range []string{
		"12345678123456781234567812345678", "12345678-1234-5678-1234-567812345678", "{12345678-1234-5678-1234-567812345678}",
		"urn:uuid:12345678-1234-5678-1234-567812345678", "12345678-1234-5678-1234-567812345678",
	} {
		wantLax(t, s, want)
	}
	for s, msg := range map[string]string{
		"":                                      "invalid length: found 0",
		"x":                                     "invalid character: found `x` at 0",
		"12345678-1234-5678-1234-56781234567":   "invalid group length in group 4: expected 12, found 11",
		"12345678-1234-5678-1234-5678-12345678": "invalid group count: expected 5, found 6",
		"1234567812345678123456781234567":       "invalid length: found 31",
		strings.Repeat("0", 46):                 "invalid length: found 46",
	} {
		e := wantLaxErr[UUID](t, s, "uuid_parsing", "Input should be a valid UUID, "+msg)
		if e != nil && e.Ctx["error"] != msg {
			t.Errorf("ctx %#v", e.Ctx)
		}
	}
}

func TestLaxTime(t *testing.T) {
	t.Parallel()
	utc := func(y int, m time.Month, d, h, mi, s, us int) time.Time {
		return time.Date(y, m, d, h, mi, s, us*1000, time.UTC)
	}
	ok := map[string]time.Time{
		"2032-04-23T10:20:30":           utc(2032, 4, 23, 10, 20, 30, 0),
		"2032-04-23t10:20:30z":          utc(2032, 4, 23, 10, 20, 30, 0),
		"2032-04-23_10:20":              utc(2032, 4, 23, 10, 20, 0, 0),
		"2032-04-23 10:20:30.123456789": utc(2032, 4, 23, 10, 20, 30, 123456),
		"2032-04-23T10:20:30,5":         utc(2032, 4, 23, 10, 20, 30, 500000),
		"2032-04-23":                    utc(2032, 4, 23, 0, 0, 0, 0),
		"1700000000":                    utc(2023, 11, 14, 22, 13, 20, 0),
		"1700000000.5":                  utc(2023, 11, 14, 22, 13, 20, 500000),
		"20000000001":                   utc(1970, 8, 20, 11, 33, 20, 1000),
		"9999-12-31T23:59:59.999999":    utc(9999, 12, 31, 23, 59, 59, 999999),
	}
	for s, want := range ok {
		got, e := laxConv[time.Time](t, s)
		if e != nil || !got.Equal(want) {
			t.Errorf("%q = %v, %v; want %v", s, got, e, want)
		}
	}
	got, _ := laxConv[time.Time](t, "2032-04-23T10:20:30+05:30")
	if _, off := got.Zone(); off != 5*3600+30*60 || !got.Equal(utc(2032, 4, 23, 4, 50, 30, 0)) {
		t.Errorf("offset: %v", got)
	}
	got, _ = laxConv[time.Time](t, "2032-04-23T10:20:30−05:00")
	if _, off := got.Zone(); off != -5*3600 {
		t.Errorf("minus sign: %v", got)
	}
	// the error of a string that is not a datetime is the date's, as pydantic reports it
	wantLaxErr[time.Time](t, "abc", "datetime_from_date_parsing", "Input should be a valid datetime or date, input is too short")
	wantLaxErr[time.Time](t, "2032/04/23T10:20", "datetime_from_date_parsing", "Input should be a valid datetime or date, invalid date separator, expected `-`")
	wantLaxErr[time.Time](t, "2032-13-01T00:00", "datetime_from_date_parsing", "Input should be a valid datetime or date, month value is outside expected range of 1-12")
	wantLaxErr[time.Time](t, "2032-04-23T25:00", "datetime_from_date_parsing", "Input should be a valid datetime or date, unexpected extra characters at the end of the input")
	wantLaxErr[time.Time](t, "0000-01-01T00:00", "datetime_parsing", "Input should be a valid datetime, year 0 is out of range")
}

func TestLaxDateAndTime(t *testing.T) {
	t.Parallel()
	if d, e := laxDate("2032-04-23"); e != nil || d != (spDate{2032, 4, 23}) {
		t.Errorf("date = %v, %v", d, e)
	}
	if d, e := laxDate("1699920000"); e != nil || d != (spDate{2023, 11, 14}) {
		t.Errorf("date from timestamp = %v, %v", d, e)
	}
	for s, want := range map[string]string{
		"2032-04-23T10:20:30": "date_from_datetime_inexact",
		"1700000000":          "date_from_datetime_inexact",
		"2032-4-23":           "date_from_datetime_parsing",
		"2032-02-30":          "date_from_datetime_parsing",
		"0000-01-01":          "date_parsing",
	} {
		if _, e := laxDate(s); e == nil || e.Type != want {
			t.Errorf("date(%q) = %v, want %s", s, e, want)
		}
	}
	if tm, e := laxTime("10:20:30.123456+05:30"); e != nil || tm != (spTime{10, 20, 30, 123456, 19800, true}) {
		t.Errorf("time = %+v, %v", tm, e)
	}
	e := laxTimeErr(t, "24:00")
	if e.Type != "time_parsing" || e.Msg != "Input should be in a valid time format, hour value is outside expected range of 0-23" {
		t.Errorf("time error = %+v", e)
	}
	if e := laxTimeErr(t, "3600"); e.Msg != "Input should be in a valid time format, input is too short" {
		t.Errorf("time error = %+v", e)
	}
}

func laxTimeErr(t *testing.T, s string) *ErrorDetail {
	t.Helper()
	_, e := laxTime(s)
	if e == nil {
		t.Fatalf("time(%q): no error", s)
	}
	return e
}

func TestLaxDuration(t *testing.T) {
	t.Parallel()
	ok := map[string]time.Duration{
		"P1D": 24 * time.Hour, "PT1.5S": 1500 * time.Millisecond, "P1Y2M3W4DT5H6M7S": (365+60+21+4)*24*time.Hour + 5*time.Hour + 6*time.Minute + 7*time.Second,
		"-P1D": -24 * time.Hour, "+PT1S": time.Second, "1 day": 24 * time.Hour, "2 days, 01:02:03": 48*time.Hour + time.Hour + 2*time.Minute + 3*time.Second,
		"1d": 24 * time.Hour, "01:02:03": time.Hour + 2*time.Minute + 3*time.Second, "100:00:00": 100 * time.Hour,
		"-01:02:03.5": -(time.Hour + 2*time.Minute + 3*time.Second + 500*time.Millisecond), "P1DT1H1H": 26 * time.Hour,
	}
	for s, want := range ok {
		wantLax(t, s, want)
	}
	wantLaxErr[time.Duration](t, "3600", "time_delta_parsing", `Input should be a valid timedelta, "day" identifier in duration not correctly formatted`)
	wantLaxErr[time.Duration](t, "abc", "time_delta_parsing", "Input should be a valid timedelta, invalid digit in duration")
	wantLaxErr[time.Duration](t, "PT", "time_delta_parsing", "Input should be a valid timedelta, input is too short")
	wantLaxErr[time.Duration](t, "P1DT1.5H1M", "time_delta_parsing", "Input should be a valid timedelta, quantity fraction invalid in duration")
	wantLaxErr[time.Duration](t, "", "time_delta_parsing", "Input should be a valid timedelta, input is too short")
	// beyond what time.Duration holds (about 292 years), with pydantic's wording of the bound
	e := wantLaxErr[time.Duration](t, "P1000Y", "less_than_equal",
		"Input should be less than or equal to 106751 days and 23 hours and 47 minutes and 16 seconds and 854775 microseconds")
	if e != nil && e.Ctx["le"] != "106751 days and 23 hours and 47 minutes and 16 seconds and 854775 microseconds" {
		t.Errorf("ctx %#v", e.Ctx)
	}
	wantLaxErr[time.Duration](t, "-P1000Y", "greater_than_equal",
		"Input should be greater than or equal to -106752 days and 12 minutes and 43 seconds and 145225 microseconds")
}

func TestHumanTimedelta(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		us   int64
		want string
	}{
		{0, "0 seconds"}, {1, "1 microsecond"}, {1_000_000, "1 second"}, {86400 * 1_000_000, "1 day"},
		{90061 * 1_000_000, "1 day and 1 hour and 1 minute and 1 second"},
		{-1, "-1 days and 23 hours and 59 minutes and 59 seconds and 999999 microseconds"},
	} {
		if got := humanTimedelta(c.us); got != c.want {
			t.Errorf("humanTimedelta(%d) = %q, want %q", c.us, got, c.want)
		}
	}
}

func TestLaxIP(t *testing.T) {
	t.Parallel()
	if a, e := laxConv[netip.Addr](t, "127.0.0.1"); e != nil || a != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("ip = %v, %v", a, e)
	}
	if a, e := laxConv[netip.Addr](t, "2001:DB8::1"); e != nil || a != netip.MustParseAddr("2001:db8::1") {
		t.Errorf("ip6 = %v, %v", a, e)
	}
	for _, s := range []string{"", "1.2.3", "1.2.3.04", "256.0.0.1", " 1.2.3.4", "::g", "1::2::3", "fe80::1%"} {
		wantLaxErr[netip.Addr](t, s, "ip_any_address", "value is not a valid IPv4 or IPv6 address")
	}
	if p, e := laxConv[netip.Prefix](t, "10.0.0.0/8"); e != nil || p != netip.MustParsePrefix("10.0.0.0/8") {
		t.Errorf("prefix = %v, %v", p, e)
	}
	if p, e := laxConv[netip.Prefix](t, "10.0.0.1"); e != nil || p != netip.MustParsePrefix("10.0.0.1/32") {
		t.Errorf("prefix without mask = %v, %v", p, e)
	}
	for _, s := range []string{"10.0.0.1/8", "10.0.0.0/33", "", "10.0.0.0/"} {
		wantLaxErr[netip.Prefix](t, s, "ip_any_network", "value is not a valid IPv4 or IPv6 network")
	}
}

type laxColor string

func (laxColor) EnumValues() []any { return []any{"red", "green", "blue"} }

type laxLevel int

func (laxLevel) EnumValues() []any { return []any{laxLevel(1), laxLevel(2), laxLevel(3)} }

type laxRatio float64

func (laxRatio) EnumValues() []any { return []any{laxRatio(0.5), laxRatio(1.5)} }

func TestLaxEnum(t *testing.T) {
	t.Parallel()
	wantLax(t, "green", laxColor("green"))
	wantLax(t, " 2 ", laxLevel(2))
	wantLax(t, "3.0", laxLevel(3))
	wantLax(t, "1.5", laxRatio(1.5))
	wantLax(t, "5e-1", laxRatio(0.5))
	wantLaxErr[laxColor](t, "Green", "enum", "Input should be 'red', 'green' or 'blue'")
	wantLaxErr[laxColor](t, "", "enum", "")
	// text that is not a number is a plain "enum" error, not int_parsing / float_parsing
	wantLaxErr[laxLevel](t, "x", "enum", "Input should be 1, 2 or 3")
	wantLaxErr[laxLevel](t, "4", "enum", "")
	wantLaxErr[laxRatio](t, "x", "enum", "Input should be 0.5 or 1.5")
	wantLaxErr[laxRatio](t, "nan", "enum", "")
	// an integer beyond int64 propagates int_parsing_size, with the integer as input
	_, e := laxConv[laxLevel](t, "9223372036854775808")
	if e == nil || e.Type != "int_parsing_size" {
		t.Fatalf("got %v", e)
	}
	if b, _ := json.Marshal(e.Input); string(b) != "9223372036854775808" {
		t.Errorf("input %s", b)
	}
}

type laxTagged struct {
	Kind  string  `json:"kind" enum:"a,b,c"`
	Num   int     `json:"num" enum:"1,2"`
	Flag  *string `json:"flag" enum:"x"`
	Plain string  `json:"plain"`
}

func TestLaxLiteral(t *testing.T) {
	t.Parallel()
	ct, err := Compile(reflect.TypeFor[laxTagged]())
	if err != nil {
		t.Fatal(err)
	}
	var v laxTagged
	rv := reflect.ValueOf(&v).Elem()
	kind, num, flag := fieldOf(t, ct, "kind"), fieldOf(t, ct, "num"), fieldOf(t, ct, "flag")
	if e := kind.Type.SetFromString(rv.FieldByName("Kind"), "b"); e != nil || v.Kind != "b" {
		t.Errorf("literal: %v %q", e, v.Kind)
	}
	e := kind.Type.SetFromString(rv.FieldByName("Kind"), "d")
	if e == nil || e.Type != "literal_error" || e.Msg != "Input should be 'a', 'b' or 'c'" || e.Ctx["expected"] != "'a', 'b' or 'c'" {
		t.Errorf("literal error: %+v", e)
	}
	// Literal[1, 2] rejects the string "1": pydantic does not coerce for a Literal
	e = num.Type.SetFromString(rv.FieldByName("Num"), "1")
	if e == nil || e.Type != "literal_error" || e.Msg != "Input should be 1 or 2" {
		t.Errorf("int literal error: %+v", e)
	}
	// the enum tag sits on the pointee of a pointer field
	if e := flag.Type.SetFromString(rv.FieldByName("Flag"), "x"); e != nil || v.Flag == nil || *v.Flag != "x" {
		t.Errorf("pointer literal: %v %v", e, v.Flag)
	}
	if e := flag.Type.SetFromString(rv.FieldByName("Flag"), "y"); e == nil || e.Msg != "Input should be 'x'" {
		t.Errorf("pointer literal error: %+v", e)
	}
}

func TestLaxPointerAndOpt(t *testing.T) {
	t.Parallel()
	// "" and "null" are not None for Optional[int]: they are converted (and fail) as int
	p, e := laxConv[*int](t, "5")
	if e != nil || p == nil || *p != 5 {
		t.Errorf("*int = %v, %v", p, e)
	}
	for _, s := range []string{"", "null", "None"} {
		p, e = laxConv[*int](t, s)
		if e == nil || e.Type != "int_parsing" || p != nil {
			t.Errorf("*int(%q) = %v, %v", s, p, e)
		}
	}
	sp, e := laxConv[*string](t, "")
	if e != nil || sp == nil || *sp != "" {
		t.Errorf("*string(\"\") = %v, %v", sp, e)
	}
	o, e := laxConv[Opt[int]](t, "7")
	if v, ok := o.Get(); e != nil || !ok || v != 7 || !o.IsSet() {
		t.Errorf("Opt = %+v, %v", o, e)
	}
	o, e = laxConv[Opt[int]](t, "x")
	if e == nil || e.Type != "int_parsing" || o.IsSet() {
		t.Errorf("Opt on error = %+v, %v", o, e)
	}
}

type laxText struct{ s string }

func (l *laxText) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		return errors.New("empty")
	}
	l.s = strings.ToUpper(string(b))
	return nil
}

func TestLaxTextAndAny(t *testing.T) {
	t.Parallel()
	v, e := laxConv[laxText](t, "abc")
	if e != nil || v.s != "ABC" {
		t.Errorf("text = %+v, %v", v, e)
	}
	_, e = laxConv[laxText](t, "")
	if e == nil || e.Type != "value_error" || e.Msg != "Value error, empty" {
		t.Errorf("text error = %+v", e)
	}
	a, e := laxConv[any](t, "x")
	if e != nil || a != "x" {
		t.Errorf("any = %v, %v", a, e)
	}
	raw, e := laxConv[json.RawMessage](t, `a"b<&>`)
	if e != nil || string(raw) != `"a\"b<&>"` {
		t.Errorf("raw = %s, %v", raw, e)
	}
}

func TestLaxWrongShapes(t *testing.T) {
	t.Parallel()
	type S struct {
		A int `json:"a"`
	}
	wantLaxErr[S](t, "x", "model_attributes_type", "Input should be a valid dictionary or object to extract fields from")
	wantLaxErr[map[string]int](t, "x", "dict_type", "Input should be a valid dictionary")
	wantLaxErr[[]int](t, "x", "list_type", "Input should be a valid list")
	wantLaxErr[[2]int](t, "x", "tuple_type", "Input should be a valid tuple")
}

func TestLaxSetFromStrings(t *testing.T) {
	t.Parallel()
	node := laxNode[[]int32](t)
	var got []int32
	dst := reflect.ValueOf(&got).Elem()
	if errs := node.SetFromStrings(dst, []string{"1", "2", "3"}); errs != nil || !reflect.DeepEqual(got, []int32{1, 2, 3}) {
		t.Errorf("got %v, %v", got, errs)
	}
	// all element errors are reported, with the index in loc; dst is left alone
	errs := node.SetFromStrings(dst, []string{"1", "x", "3", "99999999999"})
	if len(errs) != 2 || !reflect.DeepEqual(errs[0].Loc, Loc{1}) || errs[0].Type != "int_parsing" ||
		!reflect.DeepEqual(errs[1].Loc, Loc{3}) || errs[1].Type != "less_than_equal" || errs[1].Input != "99999999999" {
		t.Errorf("errs = %+v", errs)
	}
	if !reflect.DeepEqual(got, []int32{1, 2, 3}) {
		t.Errorf("dst modified on error: %v", got)
	}
	// no values: an empty, non-nil slice
	if errs := node.SetFromStrings(dst, nil); errs != nil || got == nil || len(got) != 0 {
		t.Errorf("empty: %v, %v", got, errs)
	}

	// an array is a Python tuple of fixed length
	arr := laxNode[[3]int](t)
	var a3 [3]int
	ad := reflect.ValueOf(&a3).Elem()
	if errs := arr.SetFromStrings(ad, []string{"1", "2", "3"}); errs != nil || a3 != [3]int{1, 2, 3} {
		t.Errorf("array %v, %v", a3, errs)
	}
	errs = arr.SetFromStrings(ad, []string{"1", "2"})
	if len(errs) != 1 || errs[0].Type != "missing" || !reflect.DeepEqual(errs[0].Loc, Loc{2}) || errs[0].Msg != "Field required" {
		t.Errorf("short array: %+v", errs)
	}
	errs = arr.SetFromStrings(ad, []string{"1", "x", "3", "4"})
	if len(errs) != 1 || errs[0].Type != "too_long" || errs[0].Msg != "Tuple should have at most 3 items after validation, not 4" ||
		len(errs[0].Loc) != 0 || errs[0].Ctx["actual_length"] != 4 {
		t.Errorf("long array: %+v", errs)
	}

	// pointer and Opt around a slice, elements that are pointers
	pn := laxNode[*[]string](t)
	var ps *[]string
	if errs := pn.SetFromStrings(reflect.ValueOf(&ps).Elem(), []string{"a", "b"}); errs != nil || ps == nil || !reflect.DeepEqual(*ps, []string{"a", "b"}) {
		t.Errorf("ptr slice: %v, %v", ps, errs)
	}
	on := laxNode[Opt[[]int]](t)
	var os Opt[[]int]
	if errs := on.SetFromStrings(reflect.ValueOf(&os).Elem(), []string{"4"}); errs != nil {
		t.Fatal(errs)
	}
	if v, ok := os.Get(); !ok || !reflect.DeepEqual(v, []int{4}) {
		t.Errorf("opt slice: %+v", os)
	}
	en := laxNode[[]*int](t)
	var eps []*int
	if errs := en.SetFromStrings(reflect.ValueOf(&eps).Elem(), []string{"1", "2"}); errs != nil || *eps[1] != 2 {
		t.Errorf("slice of pointers: %v, %v", eps, errs)
	}

	// a scalar with several values takes the last one (Starlette's QueryParams.get)
	sn := laxNode[int](t)
	var si int
	if errs := sn.SetFromStrings(reflect.ValueOf(&si).Elem(), []string{"1", "2", "7"}); errs != nil || si != 7 {
		t.Errorf("scalar: %v, %v", si, errs)
	}
	errs = sn.SetFromStrings(reflect.ValueOf(&si).Elem(), nil)
	if len(errs) != 1 || errs[0].Type != "missing" {
		t.Errorf("scalar without values: %+v", errs)
	}
	errs = sn.SetFromStrings(reflect.ValueOf(&si).Elem(), []string{"1", "x"})
	if len(errs) != 1 || errs[0].Type != "int_parsing" {
		t.Errorf("scalar error: %+v", errs)
	}
}

func TestLaxDstUnchangedOnError(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func() bool{
		"int": func() bool { v := 5; laxNode[int](t).SetFromString(reflect.ValueOf(&v).Elem(), "x"); return v == 5 },
		"float": func() bool {
			v := 5.5
			laxNode[float64](t).SetFromString(reflect.ValueOf(&v).Elem(), "x")
			return v == 5.5
		},
		"bool": func() bool { v := true; laxNode[bool](t).SetFromString(reflect.ValueOf(&v).Elem(), "x"); return v }, //nolint:unparam
		"time": func() bool {
			v := time.Unix(5, 0)
			laxNode[time.Time](t).SetFromString(reflect.ValueOf(&v).Elem(), "x")
			return v.Equal(time.Unix(5, 0))
		},
	} {
		if !run() {
			t.Errorf("%s: dst changed on error", name)
		}
	}
}

// TestLaxMessagesInCatalog checks that every error a converter produces is a
// catalog type whose message is the rendering of its ctx.
func TestLaxMessagesInCatalog(t *testing.T) {
	t.Parallel()
	inputs := []string{"", "x", "1", "-1", "1.5", "1e3", "true", "2032-04-23", "2032-13-45", "P1D", "PT", "9999999999999999999999",
		"12345678-1234-5678-1234-567812345678", "fe80::1", "10.0.0.0/8", "nan", "inf", " "}
	nodes := []*Type{laxNode[bool](t), laxNode[int8](t), laxNode[uint16](t), laxNode[float32](t), laxNode[time.Time](t),
		laxNode[time.Duration](t), laxNode[UUID](t), laxNode[netip.Addr](t), laxNode[netip.Prefix](t), laxNode[laxColor](t),
		laxNode[laxLevel](t), laxNode[laxRatio](t), laxNode[*int](t), laxNode[map[string]int](t)}
	for _, n := range nodes {
		for _, s := range inputs {
			dst := reflect.New(n.GoType).Elem()
			e := n.SetFromString(dst, s)
			if e == nil {
				continue
			}
			msg, ok := ErrorMessage(e.Type, e.Ctx)
			if !ok || msg != e.Msg {
				t.Errorf("%v(%q): msg %q, catalog renders %q (known %v)", n.GoType, s, e.Msg, msg, ok)
			}
			if got := len(ErrorCtxKeys(e.Type)); got != len(e.Ctx) {
				t.Errorf("%v(%q): %s has %d ctx entries, the catalog lists %d", n.GoType, s, e.Type, len(e.Ctx), got)
			}
		}
	}
}

func TestLaxConcurrent(t *testing.T) {
	t.Parallel()
	node := laxNode[[]int32](t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				var v []int32
				if errs := node.SetFromStrings(reflect.ValueOf(&v).Elem(), []string{"1", "2", "x"}); len(errs) != 1 {
					t.Errorf("errs = %v", errs)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestLaxDecimal(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]string{
		"1": "1", "-1.50": "-1.50", ".5": "0.5", "5.": "5", "1e3": "1E+3", "1E-3": "0.001", "1e-9": "1E-9", "007": "7",
		"1_000": "1000", " 1 ": "1", "0.0000001": "1E-7", "-0": "-0", "١٢٣": "123", "123456789012345678901234567890.1": "123456789012345678901234567890.1",
	} {
		if got, e := laxDecimal(s); e != nil || got != want {
			t.Errorf("laxDecimal(%q) = %q, %v; want %q", s, got, e, want)
		}
	}
	for _, s := range []string{"", "x", ".", "1e", "e5", "1.5.5", "0x10", "1,5"} {
		if _, e := laxDecimal(s); e == nil || e.Type != "decimal_parsing" || e.Msg != "Input should be a valid decimal" {
			t.Errorf("laxDecimal(%q) = %v", s, e)
		}
	}
	for _, s := range []string{"inf", "-Infinity", "nan", "NaN", "sNaN123"} {
		if _, e := laxDecimal(s); e == nil || e.Type != "finite_number" {
			t.Errorf("laxDecimal(%q) = %v", s, e)
		}
	}
}

type laxMyAddr netip.Addr

func TestSetValueConverts(t *testing.T) {
	t.Parallel()
	// a named type with the underlying type of the value goes through conversion
	var dst laxMyAddr
	setValue(reflect.ValueOf(&dst).Elem(), netip.MustParseAddr("10.0.0.1"))
	if netip.Addr(dst) != netip.MustParseAddr("10.0.0.1") {
		t.Errorf("dst = %v", dst)
	}
	// an unaddressable destination cannot be reached through its address either
	var arr [1]netip.Addr
	setValue(reflect.ValueOf(&arr).Elem().Index(0), netip.MustParseAddr("::1"))
	if arr[0] != netip.MustParseAddr("::1") {
		t.Errorf("arr = %v", arr)
	}
}

func TestLaxNaiveDatetime(t *testing.T) {
	t.Parallel()
	naive := map[string]bool{
		"2024-01-01T00:00:00": true, "2024-01-01 10:20": true, "2024-01-01": true, "2024-01-01T10:20:30.5": true,
		"2024-01-01T00:00:00Z": false, "2024-01-01T00:00:00+00:00": false, "2024-01-01T00:00:00+09:00": false,
		"1700000000": false, "1700000000.5": false,
	}
	for s, wantNaive := range naive {
		tm, e := laxConv[time.Time](t, s)
		if e != nil {
			t.Errorf("%q: %v", s, e)
			continue
		}
		if IsNaive(tm) != wantNaive || (tm.Location() == NaiveLocation) != wantNaive {
			t.Errorf("%q: naive = %v, want %v (location %v)", s, IsNaive(tm), wantNaive, tm.Location())
		}
	}
	// a naive time is the wall clock, compared as UTC; the aware ones are not naive
	n, _ := laxConv[time.Time](t, "2024-01-01T10:20:30")
	u, _ := laxConv[time.Time](t, "2024-01-01T10:20:30Z")
	if !n.Equal(u) || n.Location() == u.Location() || u.Location() != time.UTC {
		t.Errorf("naive %v, utc %v", n.Location(), u.Location())
	}
	if IsNaive(time.Now()) || IsNaive(time.Now().UTC()) || IsNaive(n.UTC()) {
		t.Error("only NaiveLocation is naive")
	}
	// the encoders write no offset for a naive time
	for _, c := range []struct{ in, dump, jsonable string }{
		{"2024-01-01T00:00:00", `"2024-01-01T00:00:00"`, `"2024-01-01T00:00:00"`},
		{"2024-01-01T00:00:00Z", `"2024-01-01T00:00:00Z"`, `"2024-01-01T00:00:00+00:00"`},
		{"2024-01-01T00:00:00.25+09:00", `"2024-01-01T00:00:00.250000+09:00"`, `"2024-01-01T00:00:00.250000+09:00"`},
		{"2024-01-01", `"2024-01-01T00:00:00"`, `"2024-01-01T00:00:00"`},
	} {
		tm, _ := laxConv[time.Time](t, c.in)
		if got, err := AppendJSON(nil, tm); err != nil || string(got) != c.dump {
			t.Errorf("AppendJSON(%q) = %s, %v; want %s", c.in, got, err, c.dump)
		}
		if got, err := AppendJSONable(nil, tm); err != nil || string(got) != c.jsonable {
			t.Errorf("AppendJSONable(%q) = %s, %v; want %s", c.in, got, err, c.jsonable)
		}
	}
}

type laxTextFail struct{ n int }

func (l *laxTextFail) UnmarshalText(b []byte) error {
	l.n = 99 // changes the receiver and then fails
	return errors.New("no")
}

func TestLaxTextLeavesDstOnError(t *testing.T) {
	t.Parallel()
	v := laxTextFail{n: 5}
	e := laxNode[laxTextFail](t).SetFromString(reflect.ValueOf(&v).Elem(), "x")
	if e == nil || e.Type != "value_error" || v.n != 5 {
		t.Errorf("e = %v, v = %+v", e, v)
	}
}

func TestLiteralNeverMatchesString(t *testing.T) {
	t.Parallel()
	type S struct {
		Str   string   `json:"str" enum:"a,b"`
		Int   int      `json:"int" enum:"1,2"`
		PInt  *int     `json:"pint" enum:"1"`
		Bool  bool     `json:"bool" enum:"true"`
		OInt  Opt[int] `json:"oint" enum:"3"`
		Plain int      `json:"plain"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"str": false, "int": true, "pint": true, "bool": true, "oint": true, "plain": false} {
		if got := fieldOf(t, ct, name).Type.LiteralNeverMatchesString(); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestUnicodeDigitValue(t *testing.T) {
	t.Parallel()
	for r, want := range map[rune]int{'0': 0, '9': 9, '\u0660': 0, '\u0669': 9, '\u0663': 3, '\U0001D7CE': 0, '\U0001D7D8': 0,
		'\U0001D7D9': 1, '\U0001D7E1': 9, '\U0001D7FF': 9, '\uFF13': 3} {
		if got := unicodeDigitValue(r); got != want {
			t.Errorf("unicodeDigitValue(%U) = %d, want %d", r, got, want)
		}
	}
	if got, e := laxDecimal("\U0001D7D8\U0001D7D9\U0001D7E1"); e != nil || got != "19" {
		t.Errorf("laxDecimal = %q, %v", got, e)
	}
}
