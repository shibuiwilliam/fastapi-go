package security

import (
	"fmt"
	"log/slog"
)

// redacted is what a secret field shows in logs and in fmt output.
const redacted = "[REDACTED]"

// The credentials of this package never show a secret by accident: slog (LogValue) and fmt
// (%v, %+v, %#v, %s, String, GoString) print "[REDACTED]" for the password, the client
// secret and the credentials of an Authorization header, so logging a request's credentials
// or a whole struct that holds them is safe. JSON encoding and decoding and field access are
// not changed (the fields are what the client sent, and a handler needs them). An empty
// secret shows as "", which tells nothing.
//
// This is a precaution against logging by mistake, not a seal: reflection and a debugger
// still see the fields, the value of a field copied into a string is a plain string again,
// and slog's JSON handler encodes a slice, a map or a struct that merely contains a
// credentials value with encoding/json, which does not ask the elements for LogValue (log
// the credentials value itself, not a container of it).

// secretField is one field of a redacted display.
type secretField struct {
	name   string
	value  string
	secret bool
}

// show is the text of a field: the value, or the mask for a non-empty secret.
func (f secretField) show() string {
	if f.secret && f.value != "" {
		return redacted
	}
	return f.value
}

// optString is the field value of a *string: "<nil>" for nil, as fmt prints it.
func optString(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// formatSecret writes typ and its fields for one fmt verb: %#v is Go syntax, %+v names the
// fields, every other verb prints the fields in order, like fmt's own struct output.
func formatSecret(f fmt.State, verb rune, typ string, fields []secretField) {
	switch {
	case verb == 'v' && f.Flag('#'):
		_, _ = fmt.Fprint(f, goSyntax(typ, fields))
	case verb == 'v' && f.Flag('+'):
		out := "{"
		for i, fl := range fields {
			if i > 0 {
				out += " "
			}
			out += fl.name + ":" + fl.show()
		}
		_, _ = fmt.Fprint(f, out+"}")
	default:
		_, _ = fmt.Fprint(f, plainString(fields))
	}
}

// plainString is the fields in order, as fmt prints a struct with %v.
func plainString(fields []secretField) string {
	out := "{"
	for i, fl := range fields {
		if i > 0 {
			out += " "
		}
		out += fl.show()
	}
	return out + "}"
}

func goSyntax(typ string, fields []secretField) string {
	out := "security." + typ + "{"
	for i, fl := range fields {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%s:%q", fl.name, fl.show())
	}
	return out + "}"
}

func logGroup(fields []secretField) slog.Value {
	attrs := make([]slog.Attr, len(fields))
	for i, fl := range fields {
		attrs[i] = slog.String(fl.name, fl.show())
	}
	return slog.GroupValue(attrs...)
}

func (c HTTPBasicCredentials) fields() []secretField {
	return []secretField{{"Username", c.Username, false}, {"Password", c.Password, true}}
}

// LogValue implements slog.LogValuer: the password is [REDACTED].
func (c HTTPBasicCredentials) LogValue() slog.Value { return logGroup(c.fields()) }

// String is the fields in order with the password redacted.
func (c HTTPBasicCredentials) String() string { return plainString(c.fields()) }

// GoString is Go syntax with the password redacted (%#v).
func (c HTTPBasicCredentials) GoString() string { return goSyntax("HTTPBasicCredentials", c.fields()) }

// Format implements fmt.Formatter: no verb shows the password.
func (c HTTPBasicCredentials) Format(f fmt.State, verb rune) {
	formatSecret(f, verb, "HTTPBasicCredentials", c.fields())
}

func (c HTTPAuthorizationCredentials) fields() []secretField {
	return []secretField{{"Scheme", c.Scheme, false}, {"Credentials", c.Credentials, true}}
}

// LogValue implements slog.LogValuer: the credentials are [REDACTED].
func (c HTTPAuthorizationCredentials) LogValue() slog.Value { return logGroup(c.fields()) }

// String is the fields in order with the credentials redacted.
func (c HTTPAuthorizationCredentials) String() string { return plainString(c.fields()) }

// GoString is Go syntax with the credentials redacted (%#v).
func (c HTTPAuthorizationCredentials) GoString() string {
	return goSyntax("HTTPAuthorizationCredentials", c.fields())
}

// Format implements fmt.Formatter: no verb shows the credentials.
func (c HTTPAuthorizationCredentials) Format(f fmt.State, verb rune) {
	formatSecret(f, verb, "HTTPAuthorizationCredentials", c.fields())
}

func (c HTTPDigestCredentials) fields() []secretField {
	return []secretField{{"Scheme", c.Scheme, false}, {"Credentials", c.Credentials, true}}
}

// LogValue implements slog.LogValuer: the credentials are [REDACTED].
func (c HTTPDigestCredentials) LogValue() slog.Value { return logGroup(c.fields()) }

// String is the fields in order with the credentials redacted.
func (c HTTPDigestCredentials) String() string { return plainString(c.fields()) }

// GoString is Go syntax with the credentials redacted (%#v).
func (c HTTPDigestCredentials) GoString() string {
	return goSyntax("HTTPDigestCredentials", c.fields())
}

// Format implements fmt.Formatter: no verb shows the credentials.
func (c HTTPDigestCredentials) Format(f fmt.State, verb rune) {
	formatSecret(f, verb, "HTTPDigestCredentials", c.fields())
}

func (f OAuth2PasswordRequestForm) fields() []secretField {
	return []secretField{
		{"GrantType", optString(f.GrantType), false},
		{"Username", f.Username, false},
		{"Password", f.Password, true},
		{"Scope", f.Scope, false},
		{"ClientID", optString(f.ClientID), false},
		{"ClientSecret", optString(f.ClientSecret), true},
	}
}

// LogValue implements slog.LogValuer: the password and the client secret are [REDACTED].
func (f OAuth2PasswordRequestForm) LogValue() slog.Value { return logGroup(f.fields()) }

// String is the fields in order with the secrets redacted.
func (f OAuth2PasswordRequestForm) String() string { return plainString(f.fields()) }

// GoString is Go syntax with the secrets redacted (%#v).
func (f OAuth2PasswordRequestForm) GoString() string {
	return goSyntax("OAuth2PasswordRequestForm", f.fields())
}

// Format implements fmt.Formatter: no verb shows the password or the client secret.
func (f OAuth2PasswordRequestForm) Format(s fmt.State, verb rune) {
	formatSecret(s, verb, "OAuth2PasswordRequestForm", f.fields())
}

func (f OAuth2PasswordRequestFormStrict) fields() []secretField {
	return []secretField{
		{"GrantType", f.GrantType, false},
		{"Username", f.Username, false},
		{"Password", f.Password, true},
		{"Scope", f.Scope, false},
		{"ClientID", optString(f.ClientID), false},
		{"ClientSecret", optString(f.ClientSecret), true},
	}
}

// LogValue implements slog.LogValuer: the password and the client secret are [REDACTED].
func (f OAuth2PasswordRequestFormStrict) LogValue() slog.Value { return logGroup(f.fields()) }

// String is the fields in order with the secrets redacted.
func (f OAuth2PasswordRequestFormStrict) String() string { return plainString(f.fields()) }

// GoString is Go syntax with the secrets redacted (%#v).
func (f OAuth2PasswordRequestFormStrict) GoString() string {
	return goSyntax("OAuth2PasswordRequestFormStrict", f.fields())
}

// Format implements fmt.Formatter: no verb shows the password or the client secret.
func (f OAuth2PasswordRequestFormStrict) Format(s fmt.State, verb rune) {
	formatSecret(s, verb, "OAuth2PasswordRequestFormStrict", f.fields())
}

var (
	_ slog.LogValuer = HTTPBasicCredentials{}
	_ slog.LogValuer = HTTPAuthorizationCredentials{}
	_ slog.LogValuer = HTTPDigestCredentials{}
	_ slog.LogValuer = OAuth2PasswordRequestForm{}
	_ slog.LogValuer = OAuth2PasswordRequestFormStrict{}
)
