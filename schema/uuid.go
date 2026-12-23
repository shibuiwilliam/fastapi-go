package schema

import (
	"errors"
	"fmt"
)

// UUID is a 128-bit universally unique identifier (pydantic: uuid.UUID). The Go
// standard library has no UUID type, so the schema package provides one. It
// compiles to KindUUID and is documented as {"type":"string","format":"uuid"}.
type UUID [16]byte

const hexDigits = "0123456789abcdef"

// String returns the canonical lower-case 8-4-4-4-12 form.
func (u UUID) String() string {
	var b [36]byte
	j := 0
	for i, c := range u {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			b[j] = '-'
			j++
		}
		b[j] = hexDigits[c>>4]
		b[j+1] = hexDigits[c&0x0f]
		j += 2
	}
	return string(b[:])
}

// Version returns the version number stored in the identifier (its 13th hex
// digit; 4 for a random UUID).
func (u UUID) Version() int { return int(u[6] >> 4) }

// IsZero reports whether u is the nil UUID.
func (u UUID) IsZero() bool { return u == UUID{} }

// MarshalText implements encoding.TextMarshaler.
func (u UUID) MarshalText() ([]byte, error) { return []byte(u.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler using ParseUUID.
func (u *UUID) UnmarshalText(text []byte) error {
	v, err := ParseUUID(string(text))
	if err != nil {
		return err
	}
	*u = v
	return nil
}

// ParseUUID parses the four textual forms pydantic-core accepts (uuid crate
// Uuid::parse_str): 32 hex digits, the hyphenated 8-4-4-4-12 form, the
// hyphenated form in braces, and "urn:uuid:" followed by the hyphenated form.
// Hex digits are case-insensitive and the input is not trimmed.
//
// The error text is a plain description; the exact "invalid group length ..."
// wording of pydantic's uuid_parsing error is produced by the lax converter.
func ParseUUID(s string) (UUID, error) {
	var u UUID
	var err error
	switch len(s) {
	case 32:
		err = parseHexRun(&u, s)
	case 36:
		err = parseHyphenated(&u, s)
	case 38:
		if s[0] != '{' || s[37] != '}' {
			return UUID{}, errors.New("invalid UUID: 38 characters must be enclosed in braces")
		}
		err = parseHyphenated(&u, s[1:37])
	case 45:
		if s[:9] != "urn:uuid:" {
			return UUID{}, errors.New(`invalid UUID: 45 characters must start with "urn:uuid:"`)
		}
		err = parseHyphenated(&u, s[9:])
	default:
		err = fmt.Errorf("invalid UUID: invalid length: found %d", len(s))
	}
	if err != nil {
		return UUID{}, err
	}
	return u, nil
}

var uuidGroups = [5][2]int{{0, 8}, {9, 13}, {14, 18}, {19, 23}, {24, 36}}

func parseHyphenated(u *UUID, s string) error {
	if len(s) != 36 {
		return fmt.Errorf("invalid UUID: invalid length: found %d", len(s))
	}
	for _, i := range [...]int{8, 13, 18, 23} {
		if s[i] != '-' {
			return fmt.Errorf("invalid UUID: expected '-' at position %d", i)
		}
	}
	j := 0
	for _, g := range uuidGroups {
		for i := g[0]; i < g[1]; i += 2 {
			hi, ok1 := unhex(s[i])
			lo, ok2 := unhex(s[i+1])
			if !ok1 || !ok2 {
				return fmt.Errorf("invalid UUID: invalid character at position %d", i)
			}
			u[j] = hi<<4 | lo
			j++
		}
	}
	return nil
}

func parseHexRun(u *UUID, s string) error {
	for i := 0; i < 16; i++ {
		hi, ok1 := unhex(s[2*i])
		lo, ok2 := unhex(s[2*i+1])
		if !ok1 || !ok2 {
			return fmt.Errorf("invalid UUID: invalid character at position %d", 2*i)
		}
		u[i] = hi<<4 | lo
	}
	return nil
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
