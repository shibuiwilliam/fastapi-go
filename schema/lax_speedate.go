package schema

import (
	"math"
	"strings"
	"time"
)

// This file is a port of the parts of the Rust crate speedate (0.18.0) that
// pydantic-core uses to read datetime, date, time and timedelta strings. The
// error texts (spErr messages) are what pydantic reports in ctx.error. The
// behaviour is the one docs/reference/pydantic.md 3.6-3.10 describes; the
// golden file testdata/lax_golden.json pins it against real pydantic.

// spErr is a speedate ParseError; spOK means no error.
type spErr uint8

const (
	spOK spErr = iota
	spTooShort
	spExtraCharacters
	spInvalidCharDateTimeSep
	spInvalidCharDateSep
	spDateNotExact
	spInvalidCharYear
	spInvalidCharMonth
	spInvalidCharDay
	spInvalidCharTimeSep
	spInvalidCharHour
	spInvalidCharMinute
	spInvalidCharSecond
	spInvalidCharTzSign
	spInvalidCharTzHour
	spInvalidCharTzMinute
	spOutOfRangeTzMinute
	spOutOfRangeTz
	spOutOfRangeMonth
	spOutOfRangeDay
	spOutOfRangeHour
	spOutOfRangeMinute
	spOutOfRangeSecond
	spSecondFractionMissing
	spDurationInvalidNumber
	spDurationTRepeated
	spDurationInvalidFraction
	spDurationInvalidTimeUnit
	spDurationInvalidDateUnit
	spDurationInvalidDays
	spDurationValueTooLarge
	spDurationHourValueTooLarge
	spDurationDaysTooLarge
	spDateTooSmall
	spDateTooLarge
	spTimeTooLarge
)

// spMessages are the doc comments of speedate's ParseError variants, which
// pydantic-core puts in ctx.error (docs/reference/pydantic.md 3.10).
var spMessages = [...]string{
	spTooShort:                  "input is too short",
	spExtraCharacters:           "unexpected extra characters at the end of the input",
	spInvalidCharDateTimeSep:    "invalid datetime separator, expected `T`, `t`, `_` or space",
	spInvalidCharDateSep:        "invalid date separator, expected `-`",
	spDateNotExact:              "Timestamp is not an exact date",
	spInvalidCharYear:           "invalid character in year",
	spInvalidCharMonth:          "invalid character in month",
	spInvalidCharDay:            "invalid character in day",
	spInvalidCharTimeSep:        "invalid time separator, expected `:`",
	spInvalidCharHour:           "invalid character in hour",
	spInvalidCharMinute:         "invalid character in minute",
	spInvalidCharSecond:         "invalid character in second",
	spInvalidCharTzSign:         "invalid timezone sign",
	spInvalidCharTzHour:         "invalid timezone hour",
	spInvalidCharTzMinute:       "invalid timezone minute",
	spOutOfRangeTzMinute:        "timezone minute value is outside expected range of 0-59",
	spOutOfRangeTz:              "timezone offset must be less than 24 hours",
	spOutOfRangeMonth:           "month value is outside expected range of 1-12",
	spOutOfRangeDay:             "day value is outside expected range",
	spOutOfRangeHour:            "hour value is outside expected range of 0-23",
	spOutOfRangeMinute:          "minute value is outside expected range of 0-59",
	spOutOfRangeSecond:          "second value is outside expected range of 0-59",
	spSecondFractionMissing:     "second fraction digits missing after `.`",
	spDurationInvalidNumber:     "invalid digit in duration",
	spDurationTRepeated:         "`t` character repeated in duration",
	spDurationInvalidFraction:   "quantity fraction invalid in duration",
	spDurationInvalidTimeUnit:   "quantity invalid in time part of duration",
	spDurationInvalidDateUnit:   "quantity invalid in date part of duration",
	spDurationInvalidDays:       `"day" identifier in duration not correctly formatted`,
	spDurationValueTooLarge:     "a numeric value in the duration is too large",
	spDurationHourValueTooLarge: "durations may not exceed 999,999,999 hours",
	spDurationDaysTooLarge:      "durations may not exceed 999,999,999 days",
	spDateTooSmall:              "dates before 0000 are not supported as unix timestamps",
	spDateTooLarge:              "dates after 9999 are not supported as unix timestamps",
	spTimeTooLarge:              "numeric times may not exceed 86,399 seconds",
}

func (e spErr) String() string { return spMessages[e] }

type spDate struct{ year, month, day int }

// spTime is a time of day; hasTZ tells whether tz (seconds east of UTC) is set.
type spTime struct {
	hour, minute, second, micro int
	tz                          int
	hasTZ                       bool
}

type spDateTime struct {
	date spDate
	time spTime
}

// spDuration is speedate's Duration: sign, days, seconds (< 86400) and microseconds.
type spDuration struct {
	positive             bool
	day, second, microus uint32
}

func isDig(c byte) bool { return c >= '0' && c <= '9' }

// digitAt returns the digit at b[i], and false if there is none.
func digitAt(b string, i int) (int, bool) {
	if i < len(b) && isDig(b[i]) {
		return int(b[i] - '0'), true
	}
	return 0, false
}

func isLeapYear(y int) bool {
	if y%100 == 0 {
		return y%400 == 0
	}
	return y%4 == 0
}

// spParseDatePartial is Date::parse_bytes_partial: YYYY-MM-DD at the start of b
// without a check for trailing characters.
func spParseDatePartial(b string) (spDate, spErr) {
	if len(b) < 10 {
		return spDate{}, spTooShort
	}
	var y int
	for i := 0; i < 4; i++ {
		d, ok := digitAt(b, i)
		if !ok {
			return spDate{}, spInvalidCharYear
		}
		y = y*10 + d
	}
	if b[4] != '-' {
		return spDate{}, spInvalidCharDateSep
	}
	m1, ok1 := digitAt(b, 5)
	m2, ok2 := digitAt(b, 6)
	if !ok1 || !ok2 {
		return spDate{}, spInvalidCharMonth
	}
	if b[7] != '-' {
		return spDate{}, spInvalidCharDateSep
	}
	d1, ok1 := digitAt(b, 8)
	d2, ok2 := digitAt(b, 9)
	if !ok1 || !ok2 {
		return spDate{}, spInvalidCharDay
	}
	month, day := m1*10+m2, d1*10+d2
	var maxDays int
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		maxDays = 31
	case 4, 6, 9, 11:
		maxDays = 30
	case 2:
		maxDays = 28
		if isLeapYear(y) {
			maxDays = 29
		}
	default:
		return spDate{}, spOutOfRangeMonth
	}
	if day < 1 || day > maxDays {
		return spDate{}, spOutOfRangeDay
	}
	return spDate{y, month, day}, spOK
}

const (
	msWatershed = 20_000_000_000
	unix9999    = 253_402_300_799
	unix0000    = -62_167_219_200
)

// spTimestampToSecondsMicros is timestamp_to_seconds_micros with the Infer unit
// (pydantic's default val_temporal_unit): values up to 2e10 in absolute value are
// seconds, larger ones milliseconds.
func spTimestampToSecondsMicros(ts int64) (sec int64, micro uint32, e spErr) {
	if ts == math.MinInt64 {
		return 0, 0, spDateTooSmall
	}
	abs := ts
	if abs < 0 {
		abs = -abs
	}
	if abs <= msWatershed {
		return ts, 0, spOK
	}
	sec = ts / 1000
	m := (ts % 1000) * 1000
	if m < 0 {
		sec--
		m += 1_000_000
	}
	return sec, uint32(m), spOK
}

// spDateFromSeconds is Date::from_timestamp_calc: the date and the seconds into
// the day of a Unix timestamp in seconds.
func spDateFromSeconds(sec int64) (spDate, int, spErr) {
	if sec < unix0000 {
		return spDate{}, 0, spDateTooSmall
	}
	if sec > unix9999 {
		return spDate{}, 0, spDateTooLarge
	}
	t := time.Unix(sec, 0).UTC()
	rem := int(((sec % 86400) + 86400) % 86400)
	return spDate{t.Year(), int(t.Month()), t.Day()}, rem, spOK
}

// spDateFromTimestamp is Date::from_timestamp with require_exact.
func spDateFromTimestamp(ts int64) (spDate, spErr) {
	sec, micro, e := spTimestampToSecondsMicros(ts)
	if e != spOK {
		return spDate{}, e
	}
	d, rem, e := spDateFromSeconds(sec)
	if e != spOK {
		return spDate{}, e
	}
	if rem != 0 || micro != 0 {
		return spDate{}, spDateNotExact
	}
	return d, spOK
}

type intParseResult uint8

const (
	ipInt intParseResult = iota
	ipDot                // the first invalid character is '.'
	ipOverflow
	ipErr
)

// spIntParse is int_parse_bytes_internal: an optionally signed run of digits that
// fits an i64. It tells apart the failures float_parse_bytes treats differently.
func spIntParse(s string) (int64, intParseResult) {
	if s == "" {
		return 0, ipErr
	}
	neg := false
	i := 0
	if len(s) >= 2 && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		i = 1
	}
	var v uint64
	overflow := false
	for ; i < len(s); i++ {
		c := s[i]
		if !isDig(c) {
			if overflow {
				return 0, ipOverflow
			}
			if c == '.' {
				return 0, ipDot
			}
			return 0, ipErr
		}
		d := uint64(c - '0')
		if v > (math.MaxUint64-d)/10 {
			overflow = true
			continue
		}
		v = v*10 + d
	}
	if overflow {
		return 0, ipOverflow
	}
	if neg {
		if v > 1<<63 {
			return 0, ipOverflow
		}
		return int64(-v), ipInt //nolint:gosec // two's complement negation of v <= 2^63
	}
	if v > math.MaxInt64 {
		return 0, ipOverflow
	}
	return int64(v), ipInt
}

// spFloatSyntax reports whether s is a number the way the lexical STANDARD
// format reads it, as far as it matters for timestamps: sign, digits with an
// optional fraction (the integer part may be empty when a fraction follows) and
// an optional exponent.
func spFloatSyntax(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	nInt := 0
	for i < len(s) && isDig(s[i]) {
		i++
		nInt++
	}
	nFrac := 0
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDig(s[i]) {
			i++
			nFrac++
		}
	}
	if nInt+nFrac == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		n := 0
		for i < len(s) && isDig(s[i]) {
			i++
			n++
		}
		if n == 0 {
			return false
		}
	}
	return i == len(s)
}

// spParseTime is PureTime::parse followed by the timezone of
// Time::parse_bytes_offset: HH:MM[:SS[.f]][tz] starting at offset, to the end of b.
func spParseTime(b string, offset int) (spTime, spErr) {
	if len(b)-offset < 5 {
		return spTime{}, spTooShort
	}
	h1, ok1 := digitAt(b, offset)
	h2, ok2 := digitAt(b, offset+1)
	if !ok1 || !ok2 {
		return spTime{}, spInvalidCharHour
	}
	if b[offset+2] != ':' {
		return spTime{}, spInvalidCharTimeSep
	}
	m1, ok1 := digitAt(b, offset+3)
	m2, ok2 := digitAt(b, offset+4)
	if !ok1 || !ok2 {
		return spTime{}, spInvalidCharMinute
	}
	hour, minute := h1*10+h2, m1*10+m2
	if hour > 23 {
		return spTime{}, spOutOfRangeHour
	}
	if minute > 59 {
		return spTime{}, spOutOfRangeMinute
	}
	t := spTime{hour: hour, minute: minute}
	pos := offset + 5
	if pos < len(b) && b[pos] == ':' {
		s1, ok1 := digitAt(b, offset+6)
		s2, ok2 := digitAt(b, offset+7)
		if !ok1 || !ok2 {
			return spTime{}, spInvalidCharSecond
		}
		t.second = s1*10 + s2
		if t.second > 59 {
			return spTime{}, spOutOfRangeSecond
		}
		pos = offset + 8
		if pos < len(b) && (b[pos] == '.' || b[pos] == ',') {
			pos++
			n := 0
			for pos < len(b) && isDig(b[pos]) {
				if n < 6 {
					t.micro = t.micro*10 + int(b[pos]-'0')
				}
				n++
				pos++
			}
			if n == 0 {
				return spTime{}, spSecondFractionMissing
			}
			for i := n; i < 6; i++ {
				t.micro *= 10
			}
		}
	}
	// the timezone
	if pos < len(b) {
		c := b[pos]
		pos++
		if c == 'Z' || c == 'z' {
			t.hasTZ = true
		} else {
			sign := 1
			switch c {
			case '+':
			case '-':
				sign = -1
			case 226: // U+2212 MINUS SIGN is E2 88 92
				if pos >= len(b) || b[pos] != 136 || pos+1 >= len(b) || b[pos+1] != 146 {
					return spTime{}, spInvalidCharTzSign
				}
				pos += 2
				sign = -1
			default:
				return spTime{}, spInvalidCharTzSign
			}
			th1, ok1 := digitAt(b, pos)
			th2, ok2 := digitAt(b, pos+1)
			if !ok1 || !ok2 {
				return spTime{}, spInvalidCharTzHour
			}
			var tm1 int
			switch {
			case pos+2 < len(b) && b[pos+2] == ':':
				pos += 3
				d, ok := digitAt(b, pos)
				if !ok {
					return spTime{}, spInvalidCharTzMinute
				}
				tm1 = d
			case pos+2 < len(b) && isDig(b[pos+2]):
				pos += 2
				tm1 = int(b[pos] - '0')
			default:
				return spTime{}, spInvalidCharTzMinute
			}
			tm2, ok := digitAt(b, pos+1)
			if !ok {
				return spTime{}, spInvalidCharTzMinute
			}
			minuteSeconds := tm1*600 + tm2*60
			if minuteSeconds >= 3600 {
				return spTime{}, spOutOfRangeTzMinute
			}
			off := sign * (th1*36000 + th2*3600 + minuteSeconds)
			if off >= 86400 || off <= -86400 {
				return spTime{}, spOutOfRangeTz
			}
			t.hasTZ, t.tz = true, off
			pos += 2
		}
	}
	if len(b) > pos {
		return spTime{}, spExtraCharacters
	}
	return t, spOK
}

// spParseDateStr is Date::parse_bytes_with_config: YYYY-MM-DD, else an integer
// Unix timestamp that is exactly midnight.
func spParseDateStr(s string) (spDate, spErr) {
	d, e := spParseDatePartial(s)
	if e == spOK && len(s) > 10 {
		d, e = spDate{}, spExtraCharacters
	}
	if e == spOK {
		return d, spOK
	}
	if ts, r := spIntParse(s); r == ipInt {
		return spDateFromTimestamp(ts)
	}
	return spDate{}, e
}

// spParseDateTimeRFC3339 is DateTime::parse_bytes_rfc3339_with_config.
func spParseDateTimeRFC3339(s string) (spDateTime, spErr) {
	d, e := spParseDatePartial(s)
	if e != spOK {
		return spDateTime{}, e
	}
	if len(s) <= 10 {
		return spDateTime{}, spInvalidCharDateTimeSep
	}
	switch s[10] {
	case 'T', 't', ' ', '_':
	default:
		return spDateTime{}, spInvalidCharDateTimeSep
	}
	t, e := spParseTime(s, 11)
	if e != spOK {
		return spDateTime{}, e
	}
	return spDateTime{d, t}, spOK
}

// spFromTimestamp is DateTime::from_timestamp_with_unit (Infer): the result is
// UTC ("+00:00").
func spFromTimestamp(ts int64, tsMicro uint32, unit spUnit) (spDateTime, spErr) {
	var sec int64
	var extra uint32
	switch unit {
	case spMillisecond:
		sec = ts / 1000
		m := (ts % 1000) * 1000
		if m < 0 {
			sec--
			m += 1_000_000
		}
		extra = uint32(m)
	case spSecond:
		sec = ts
	default:
		var e spErr
		sec, extra, e = spTimestampToSecondsMicros(ts)
		if e != spOK {
			return spDateTime{}, e
		}
	}
	total := uint64(tsMicro) + uint64(extra)
	if total >= 1_000_000 {
		sec += int64(total / 1_000_000)
		total %= 1_000_000
	}
	d, rem, e := spDateFromSeconds(sec)
	if e != spOK {
		return spDateTime{}, e
	}
	return spDateTime{d, spTime{hour: rem / 3600, minute: rem % 3600 / 60, second: rem % 60,
		micro: int(total), hasTZ: true}}, spOK
}

// spUnit is the unit of a timestamp: spInfer applies the watershed rule to an
// integer, spSecond and spMillisecond are what it resolved to for a float.
type spUnit uint8

const (
	spInfer spUnit = iota
	spSecond
	spMillisecond
)

// spSatInt64 is Rust's saturating float to i64 cast (NaN is 0).
func spSatInt64(f float64) int64 {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

// spFromFloat is DateTime::from_float_with_unit for a float read from a string.
func spFromFloat(f float64) (spDateTime, spErr) {
	unit := spSecond
	if math.Abs(f) > msWatershed {
		unit = spMillisecond
	}
	fraction := f - math.Floor(f)
	var micros float64
	if unit == spMillisecond {
		micros = fraction * 1_000
	} else {
		micros = fraction * 1_000_000
	}
	r := math.Round(micros)
	var um uint32
	switch {
	case r >= math.MaxUint32:
		um = math.MaxUint32
	case r > 0:
		um = uint32(r)
	}
	return spFromTimestamp(spSatInt64(math.Floor(f)), um, unit)
}

// spParseDateTimeStr is DateTime::parse_bytes_with_config as pydantic-core calls
// it: RFC 3339, else a number read as a Unix timestamp (seconds, or milliseconds
// above 2e10).
func spParseDateTimeStr(s string) (spDateTime, spErr) {
	dt, e := spParseDateTimeRFC3339(s)
	if e == spOK {
		return dt, spOK
	}
	v, r := spIntParse(s)
	switch r {
	case ipInt:
		return spFromTimestamp(v, 0, spInfer)
	case ipDot, ipOverflow:
		if r == ipOverflow && strings.IndexByte(s, '.') < 0 {
			return spDateTime{}, e
		}
		if spFloatSyntax(s) {
			f, ok := parseFloatPlain(s)
			if ok {
				return spFromFloat(f)
			}
		}
	}
	return spDateTime{}, e
}

// ---------------------------------------------------------------------------
// durations

// spCheckedMul and spCheckedAdd are checked uint32 arithmetic.
func spCheckedMul(a, b uint32) (uint32, bool) {
	p := uint64(a) * uint64(b)
	return uint32(p), p > math.MaxUint32
}

func spCheckedAdd(a, b uint32) (uint32, bool) {
	s := uint64(a) + uint64(b)
	return uint32(s), s > math.MaxUint32
}

// spParseNumber is Duration::parse_number: a run of digits as u32.
func spParseNumber(b string, pos int) (v uint32, next int, e spErr) {
	if pos >= len(b) || !isDig(b[pos]) {
		return 0, pos, spDurationInvalidNumber
	}
	next = pos
	for next < len(b) && isDig(b[next]) {
		var o1, o2 bool
		v, o1 = spCheckedMul(v, 10)
		v, o2 = spCheckedAdd(v, uint32(b[next]-'0'))
		if o1 || o2 {
			return 0, next, spDurationValueTooLarge
		}
		next++
	}
	return v, next, spOK
}

// spParseNumberFrac is Duration::parse_number_frac: digits with an optional
// fraction after '.' or ','.
func spParseNumberFrac(b string, pos int) (v uint32, frac float64, hasFrac bool, next int, e spErr) {
	v, next, e = spParseNumber(b, pos)
	if e != spOK {
		return
	}
	if next < len(b) && (b[next] == '.' || b[next] == ',') {
		var dec, den float64 = 0, 1
		for {
			next++
			if next < len(b) && isDig(b[next]) {
				dec = dec*10 + float64(b[next]-'0')
				den *= 10
				continue
			}
			return v, dec / den, true, next, spOK
		}
	}
	return v, 0, false, next, spOK
}

func (d *spDuration) normalize() spErr {
	if d.microus >= 1_000_000 {
		s, o := spCheckedAdd(d.second, d.microus/1_000_000)
		if o {
			return spDurationValueTooLarge
		}
		d.second = s
		d.microus %= 1_000_000
	}
	if d.second >= 86_400 {
		dy, o := spCheckedAdd(d.day, d.second/86_400)
		if o {
			return spDurationValueTooLarge
		}
		d.day = dy
		d.second %= 86_400
	}
	if d.day > 999_999_999 {
		return spDurationDaysTooLarge
	}
	return spOK
}

// spSatUint32 is Rust's saturating f64 to u32 cast.
func spSatUint32(f float64) uint32 {
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0
	case f >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(f)
}

func spParseISODuration(b string) (spDuration, spErr) {
	var d spDuration
	gotT, lastFrac := false, false
	pos := 0
	for pos < len(b) {
		if b[pos] == 'T' {
			if gotT {
				return d, spDurationTRepeated
			}
			gotT = true
			pos++
			continue
		}
		value, frac, hasFrac, next, e := spParseNumberFrac(b, pos)
		if e != spOK {
			return d, e
		}
		if lastFrac {
			return d, spDurationInvalidFraction
		}
		if hasFrac {
			lastFrac = true
		}
		pos = next
		var unit byte
		if pos < len(b) {
			unit = b[pos]
		}
		var o bool
		if gotT {
			var mult uint32
			switch unit {
			case 'H':
				mult = 3600
			case 'M':
				mult = 60
			case 'S':
				mult = 1
			default:
				return d, spDurationInvalidTimeUnit
			}
			var p uint32
			p, o = spCheckedMul(mult, value)
			if o {
				return d, spDurationValueTooLarge
			}
			d.second, o = spCheckedAdd(d.second, p)
			if o {
				return d, spDurationValueTooLarge
			}
			if hasFrac {
				extra := frac * float64(mult)
				full := math.Trunc(extra)
				d.second, o = spCheckedAdd(d.second, spSatUint32(full))
				if o {
					return d, spDurationValueTooLarge
				}
				d.microus, o = spCheckedAdd(d.microus, spSatUint32(math.Round((extra-full)*1_000_000)))
				if o {
					return d, spDurationValueTooLarge
				}
			}
		} else {
			var mult uint32
			switch unit {
			case 'Y':
				mult = 365
			case 'M':
				mult = 30
			case 'W':
				mult = 7
			case 'D':
				mult = 1
			default:
				return d, spDurationInvalidDateUnit
			}
			var p uint32
			p, o = spCheckedMul(value, mult)
			if o {
				return d, spDurationValueTooLarge
			}
			d.day, o = spCheckedAdd(d.day, p)
			if o {
				return d, spDurationValueTooLarge
			}
			if hasFrac {
				extraDays := frac * float64(mult)
				fullDays := math.Trunc(extraDays)
				d.day, o = spCheckedAdd(d.day, spSatUint32(fullDays))
				if o {
					return d, spDurationValueTooLarge
				}
				extraSec := (extraDays - fullDays) * 86_400
				fullSec := math.Trunc(extraSec)
				d.second, o = spCheckedAdd(d.second, spSatUint32(fullSec))
				if o {
					return d, spDurationValueTooLarge
				}
				// speedate adds without a check here; the sum stays far below u32::MAX
				d.microus += spSatUint32(math.Round((extraSec - fullSec) * 1_000_000))
			}
		}
		pos++
	}
	if pos < 2 {
		return d, spTooShort
	}
	return d, spOK
}

// spParseDurationTime is Duration::parse_time: HH:MM[:SS[.f]] where HH may have up
// to 10 digits and may exceed 24.
func spParseDurationTime(b string) (spDuration, spErr) {
	if len(b) < 5 {
		return spDuration{}, spTooShort
	}
	const hourLimit = 24 * 100_000_000
	colon := strings.IndexByte(b, ':')
	if colon < 0 {
		return spDuration{}, spInvalidCharHour
	}
	hourPart, remaining := b[:colon], b[colon+1:]
	if len(hourPart) > 10 {
		return spDuration{}, spDurationHourValueTooLarge
	}
	var hour int64
	for i := 0; i < len(hourPart); i++ {
		if !isDig(hourPart[i]) {
			return spDuration{}, spInvalidCharHour
		}
		hour = hour*10 + int64(hourPart[i]-'0')
	}
	if hour > hourLimit {
		return spDuration{}, spDurationHourValueTooLarge
	}
	// the rest is parsed as the time "00:" + remaining, truncated to the template length
	const tmplLen = len("00:00:00.000000")
	if 3+len(remaining) > tmplLen {
		remaining = remaining[:tmplLen-3]
	}
	nb := "00:" + remaining
	t, e := spParseTimePure(nb)
	if e != spOK {
		return spDuration{}, e
	}
	if t.end < len(nb) {
		return spDuration{}, spExtraCharacters
	}
	day := uint32(hour / 24)
	hour %= 24
	return spDuration{day: day, second: uint32(t.t.hour*3600+t.t.minute*60+t.t.second) + uint32(hour)*3600,
		microus: uint32(t.t.micro)}, spOK
}

type spPure struct {
	t   spTime
	end int
}

// spParseTimePure parses HH:MM[:SS[.f]] from the start of b and reports where it
// ended (PureTime::parse), without the timezone.
func spParseTimePure(b string) (spPure, spErr) {
	// reuse spParseTime on the part without a timezone: find where the pure time ends
	end := 5
	if len(b) > 5 && b[5] == ':' {
		end = 8
		if len(b) > 8 && (b[8] == '.' || b[8] == ',') {
			end = 9
			for end < len(b) && isDig(b[end]) {
				end++
			}
		}
	}
	if end > len(b) {
		end = len(b)
	}
	t, e := spParseTime(b[:end], 0)
	return spPure{t, end}, e
}

func isDurationDateFormat(b string) bool { return strings.ContainsAny(b, "dD") }

// spParseDaysTime is Duration::parse_days_time: "N day[s][,] [HH:MM[:SS[.f]]]".
func spParseDaysTime(b string) (spDuration, spErr) {
	if b == "" {
		return spDuration{}, spTooShort
	}
	day, pos, e := spParseNumber(b, 0)
	if e != spOK {
		return spDuration{}, e
	}
	rest := b[pos:]
	switch {
	case strings.HasPrefix(rest, " d") || strings.HasPrefix(rest, " D"):
		rest = rest[2:]
	case strings.HasPrefix(rest, "d") || strings.HasPrefix(rest, "D"):
		rest = rest[1:]
	default:
		return spDuration{}, spDurationInvalidDays
	}
	switch {
	case strings.HasPrefix(rest, "ays"), strings.HasPrefix(rest, "AYS"):
		rest = rest[3:]
	case strings.HasPrefix(rest, "ay"), strings.HasPrefix(rest, "AY"):
		rest = rest[2:]
	case strings.HasPrefix(rest, "a"), strings.HasPrefix(rest, "A"):
		return spDuration{}, spDurationInvalidDays
	}
	switch {
	case strings.HasPrefix(rest, ", "):
		rest = rest[2:]
	case strings.HasPrefix(rest, ","), strings.HasPrefix(rest, " "):
		rest = rest[1:]
	}
	if rest == "" {
		return spDuration{day: day}, spOK
	}
	t, e := spParseDurationTime(rest)
	if e != spOK {
		return spDuration{}, e
	}
	if t.day > 0 {
		return spDuration{}, spDurationHourValueTooLarge
	}
	return spDuration{day: day, second: t.second, microus: t.microus}, spOK
}

// spParseDuration is Duration::parse_bytes_with_config: ISO 8601 ("P1DT2H"), the
// "1 day, 02:03:04" form or HH:MM:SS.
func spParseDuration(s string) (spDuration, spErr) {
	positive := true
	b := s
	switch {
	case strings.HasPrefix(b, "-"):
		positive, b = false, b[1:]
	case strings.HasPrefix(b, "+"):
		b = b[1:]
	}
	var d spDuration
	var e spErr
	switch {
	case b == "":
		return d, spTooShort
	case b[0] == 'P':
		d, e = spParseISODuration(b[1:])
	case isDurationDateFormat(b) || len(b) < 5:
		d, e = spParseDaysTime(b)
	default:
		d, e = spParseDurationTime(b)
	}
	if e != spOK {
		return d, e
	}
	d.positive = positive
	if e = d.normalize(); e != spOK {
		return d, e
	}
	return d, spOK
}
