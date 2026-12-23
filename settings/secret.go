package settings

import (
	"fmt"
	"log/slog"
)

// secretMask is what a Secret displays instead of its value (pydantic:
// SecretStr, Starlette: Secret.__repr__).
const secretMask = "**********"

// Secret holds a sensitive string such as a password or an API key
// (pydantic: SecretStr, Starlette: starlette.datastructures.Secret). It never
// shows its value by accident: String, GoString, fmt's verbs, MarshalText
// (and so encoding/json) and slog all give "**********" (an empty secret shows
// as ""), so logging a whole settings struct is safe. The value is only available
// through Reveal (pydantic: get_secret_value).
//
// Because MarshalText writes the mask, a Secret does not survive a round trip
// through JSON or any text encoding: marshalling a settings struct and reading
// it back loses the secrets, as it does with pydantic's SecretStr. Do not use
// Secret in a type that must be serialised with its value.
//
// The value sits behind a pointer, so that even reflection-based printing of a
// struct that holds a Secret in an unexported field (where fmt cannot call
// String) shows an address, not the text. For the same reason == and map keys
// compare pointers, not values: use Equal.
//
// A Secret is filled from an environment variable like a string and accepts the
// string constraint tags (min_length, max_length, pattern). Load hides the
// input of every error about a field whose type holds a Secret (the Secret
// itself, or a struct, slice or map containing one), and the text of errors
// returned by the Validate method of such a type; a Validate method should not
// put a secret in its messages in any case.
//
// OpenAPI and JSON Schema metadata for a secret (format: password, writeOnly:
// true) is not provided yet; it will be a method of Secret answering the
// schema package's JSON Schema hook.
type Secret struct {
	p *string
}

// NewSecret returns a Secret holding s.
func NewSecret(s string) Secret { return Secret{p: &s} }

// Reveal returns the secret value (pydantic: get_secret_value).
func (s Secret) Reveal() string {
	if s.p == nil {
		return ""
	}
	return *s.p
}

// IsEmpty reports whether the secret is the empty string (Starlette:
// bool(Secret("")) is false).
func (s Secret) IsEmpty() bool { return s.p == nil || *s.p == "" }

// Equal reports whether the two secrets hold the same value. The comparison
// takes the same time for values of the same length and does not copy them.
func (s Secret) Equal(o Secret) bool {
	a, b := s.Reveal(), o.Reveal()
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

// String returns "**********", or "" for an empty secret (pydantic: str(SecretStr)).
func (s Secret) String() string {
	if s.IsEmpty() {
		return ""
	}
	return secretMask
}

// GoString implements fmt.GoStringer (the %#v verb).
func (s Secret) GoString() string { return fmt.Sprintf("settings.Secret(%q)", s.String()) }

// MarshalText implements encoding.TextMarshaler. It writes the mask, never the
// value (pydantic: a SecretStr serializes to '**********'), so the value is lost
// by a round trip.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler: it is how Load fills a
// Secret from the text of a variable.
func (s *Secret) UnmarshalText(b []byte) error {
	v := string(b)
	s.p = &v
	return nil
}

// LogValue implements slog.LogValuer.
func (s Secret) LogValue() slog.Value { return slog.StringValue(s.String()) }
