package schema

import "time"

// NaiveLocation marks a time.Time as naive: a datetime without a timezone, which
// Python represents with tzinfo=None and Go has no way to express. The lax
// conversion of a string without a zone ("2024-01-01T00:00:00", or a date alone)
// returns a time.Time whose Location() is NaiveLocation, holding the wall-clock
// time; a string with "Z" or an offset, and a numeric Unix timestamp, are aware
// (time.UTC or a fixed zone). The serializers write a naive time without any
// offset ("2024-01-01T00:00:00", as pydantic and jsonable_encoder do) where an
// aware one gets "Z" or "+00:00".
//
// NaiveLocation is a distinct *time.Location with a zero offset, so it is
// recognised by pointer identity: t.Location() == schema.NaiveLocation. For
// everything else it behaves as UTC: Equal, Before, Sub and Unix treat the wall
// clock as UTC, so a naive time compares equal to the same wall clock in UTC.
// Operations that rebuild the location (t.UTC(), t.In(time.UTC), t.Local())
// produce an aware time.
var NaiveLocation = time.FixedZone("naive", 0)

// IsNaive reports whether t is a naive datetime (its location is NaiveLocation).
func IsNaive(t time.Time) bool { return t.Location() == NaiveLocation }
