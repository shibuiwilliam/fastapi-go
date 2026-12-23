package schema

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"time"
)

// Date is a calendar date without a time or a zone (pydantic: datetime.date). It
// compiles to KindDate, is read from "2006-01-02" (or from a datetime at exactly
// midnight, or a Unix timestamp of a whole day, as pydantic's lax date does) and
// written as "2006-01-02". The JSON Schema is {"type": "string", "format": "date"}.
// The zero value is not a valid date (month 0), and writing a value that is not a date is
// an error. Unlike pydantic's date, the type takes no gt, ge, lt or le tag.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns the date of t in t's own zone.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

// Time returns midnight of the date in loc (UTC when loc is nil).
func (d Date) Time(loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
}

// IsZero reports whether d is the zero value, which is no date at all.
func (d Date) IsZero() bool { return d == Date{} }

// Compare returns -1, 0 or +1 as d is before, equal to or after o.
func (d Date) Compare(o Date) int {
	switch {
	case d.Year != o.Year:
		return cmpInt(d.Year, o.Year)
	case d.Month != o.Month:
		return cmpInt(int(d.Month), int(o.Month))
	}
	return cmpInt(d.Day, o.Day)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// String is the ISO 8601 form, "2006-01-02" (Python's date.isoformat()).
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// check reports a value that is not a calendar date (the zero value, month 13, 30 February,
// a year outside 1 to 9999): writing it would give text that no reader accepts.
func (d Date) check() error {
	if d.Year < 1 || d.Year > 9999 || d.Month < 1 || d.Month > 12 || d.Day < 1 ||
		d.Day > time.Date(d.Year, d.Month+1, 0, 0, 0, 0, 0, time.UTC).Day() {
		return fmt.Errorf("invalid date %04d-%02d-%02d", d.Year, int(d.Month), d.Day)
	}
	return nil
}

// MarshalText implements encoding.TextMarshaler. It fails for a value that is not a date.
func (d Date) MarshalText() ([]byte, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	return []byte(d.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseDate.
func (d *Date) UnmarshalText(text []byte) error {
	v, err := ParseDate(string(text))
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// ParseDate reads a date as pydantic's lax date validator reads a str. The error is
// the message of the pydantic error.
func ParseDate(s string) (Date, error) {
	d, e := laxDate(s)
	if e != nil {
		return Date{}, errors.New(e.Msg)
	}
	return Date{d.year, time.Month(d.month), d.day}, nil
}

// TimeOfDay is a time of day, with an optional UTC offset (pydantic: datetime.time).
// It compiles to KindTimeOfDay, is read from "15:04:05" with an optional fraction
// (up to 6 digits are kept) and an optional "Z" or offset, or from a number of
// seconds (which gives UTC, as pydantic does), and is written in isoformat(): the
// fraction is six digits when it is not zero, and a zone is "Z" for 0 or "+01:00".
// The JSON Schema is {"type": "string", "format": "time"}.
type TimeOfDay struct {
	Hour, Minute, Second, Microsecond int
	// HasOffset tells whether the time has a zone, and Offset is it in seconds east of
	// UTC.
	HasOffset bool
	Offset    int
}

// String is the ISO 8601 form (Python's time.isoformat()).
func (t TimeOfDay) String() string {
	b := make([]byte, 0, 32)
	b = fmt.Appendf(b, "%02d:%02d:%02d", t.Hour, t.Minute, t.Second)
	if t.Microsecond != 0 {
		b = fmt.Appendf(b, ".%06d", t.Microsecond)
	}
	if t.HasOffset {
		off := t.Offset
		if off == 0 {
			return string(append(b, 'Z'))
		}
		sign := byte('+')
		if off < 0 {
			sign, off = '-', -off
		}
		b = fmt.Appendf(b, "%c%02d:%02d", sign, off/3600, off%3600/60)
		if s := off % 60; s != 0 {
			b = fmt.Appendf(b, ":%02d", s)
		}
	}
	return string(b)
}

// check reports a value that is not a time of day (hour 24, a negative field, an offset of
// a day or more).
func (t TimeOfDay) check() error {
	if t.Hour < 0 || t.Hour > 23 || t.Minute < 0 || t.Minute > 59 || t.Second < 0 || t.Second > 59 ||
		t.Microsecond < 0 || t.Microsecond > 999999 || t.Offset <= -86400 || t.Offset >= 86400 {
		return fmt.Errorf("invalid time of day %s", t.String())
	}
	return nil
}

// MarshalText implements encoding.TextMarshaler. It fails for a value that is not a time.
func (t TimeOfDay) MarshalText() ([]byte, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	return []byte(t.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseTimeOfDay.
func (t *TimeOfDay) UnmarshalText(text []byte) error {
	v, err := ParseTimeOfDay(string(text))
	if err != nil {
		return err
	}
	*t = v
	return nil
}

// ParseTimeOfDay reads a time as pydantic's lax time validator reads a str.
func ParseTimeOfDay(s string) (TimeOfDay, error) {
	v, e := laxTime(s)
	if e != nil {
		return TimeOfDay{}, errors.New(e.Msg)
	}
	return timeOfDayOf(v), nil
}

func timeOfDayOf(v spTime) TimeOfDay {
	return TimeOfDay{Hour: v.hour, Minute: v.minute, Second: v.second, Microsecond: v.micro, HasOffset: v.hasTZ, Offset: v.tz}
}

var (
	typeDate      = reflect.TypeFor[Date]()
	typeTimeOfDay = reflect.TypeFor[TimeOfDay]()
)

// decodeDate validates a value that is not a string as a date: a Unix timestamp of
// a whole day (an int or a float), anything else is date_type (a bool included).
func (d *decoder) decodeDate(st *decState, dst reflect.Value, in any) {
	var dt spDateTime
	var e spErr
	switch x := in.(type) {
	case int64:
		dt, e = spFromTimestamp(x, 0, spInfer)
	case float64, *big.Int:
		f, ok := numberAsFloat(x)
		if !ok {
			st.add("date_type", in)
			return
		}
		dt, e = spFromFloat(f)
	default:
		st.add("date_type", in)
		return
	}
	if e != spOK {
		st.add("date_from_datetime_parsing", in, "error", e.String())
		return
	}
	if t := dt.time; t.hour != 0 || t.minute != 0 || t.second != 0 || t.micro != 0 {
		st.add("date_from_datetime_inexact", in)
		return
	}
	if dt.date.year == 0 {
		st.add("date_parsing", in, "error", "year 0 is out of range")
		return
	}
	dst.Set(reflect.ValueOf(Date{dt.date.year, time.Month(dt.date.month), dt.date.day}))
}

// decodeTimeOfDay validates a value that is not a string as a time: a number of
// seconds in [0, 86399] (the zone is UTC), anything else is time_type.
func (d *decoder) decodeTimeOfDay(st *decState, dst reflect.Value, in any) {
	var f float64
	switch x := in.(type) {
	case int64:
		if x < 0 {
			st.add("time_parsing", in, "error", "time in seconds should be positive")
			return
		}
		if x > 86399 {
			st.add("time_parsing", in, "error", spTimeTooLarge.String())
			return
		}
		dst.Set(reflect.ValueOf(secondsOfDay(int(x), 0)))
		return
	case float64, *big.Int:
		var ok bool
		if f, ok = numberAsFloat(x); !ok {
			st.add("time_type", in)
			return
		}
	default:
		st.add("time_type", in)
		return
	}
	if math.IsNaN(f) {
		st.add("time_parsing", in, "error", "NaN values not permitted")
		return
	}
	// pydantic: the whole seconds are the floor and the microseconds the rounded fraction
	whole := math.Floor(f)
	micro := int(math.Round(math.Abs(f-whole) * 1_000_000))
	if micro >= 1_000_000 { // the rounded fraction carries into the seconds
		whole++
		micro = 0
	}
	if whole < 0 {
		st.add("time_parsing", in, "error", "time in seconds should be positive")
		return
	}
	if whole > 86399 {
		st.add("time_parsing", in, "error", spTimeTooLarge.String())
		return
	}
	dst.Set(reflect.ValueOf(secondsOfDay(int(whole), micro)))
}

func secondsOfDay(sec, micro int) TimeOfDay {
	return TimeOfDay{Hour: sec / 3600, Minute: sec % 3600 / 60, Second: sec % 60, Microsecond: micro, HasOffset: true}
}
