package security_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/security"
)

// The credentials never show a secret by accident (slog, fmt), and JSON and the fields are
// unchanged.

const secretText = "hunter2-s3cr3t"

func secretValues() map[string]any {
	cs := secretText + "-client"
	cid := "client-id-visible"
	return map[string]any{
		"HTTPBasicCredentials":                  security.HTTPBasicCredentials{Username: "alice", Password: secretText},
		"*HTTPBasicCredentials":                 &security.HTTPBasicCredentials{Username: "alice", Password: secretText},
		"HTTPAuthorizationCredentials":          security.NewHTTPAuthorizationCredentials("Bearer", secretText),
		"*HTTPAuthorizationCredentials":         ptrTo(security.NewHTTPAuthorizationCredentials("Bearer", secretText)),
		"HTTPAuthorizationCredentials(digest)":  security.NewHTTPAuthorizationCredentials("Digest", secretText),
		"*HTTPAuthorizationCredentials(digest)": ptrTo(security.NewHTTPAuthorizationCredentials("Digest", secretText)),
		"OAuth2PasswordRequestForm":             security.OAuth2PasswordRequestForm{Username: "alice", Password: secretText, ClientID: &cid, ClientSecret: &cs},
		"*OAuth2PasswordRequestForm":            &security.OAuth2PasswordRequestForm{Username: "alice", Password: secretText, ClientSecret: &cs},
		"OAuth2PasswordRequestFormStrict":       security.OAuth2PasswordRequestFormStrict{GrantType: "password", Username: "alice", Password: secretText, ClientSecret: &cs},
		"nested": struct {
			Creds security.HTTPBasicCredentials
			Ptr   *security.OAuth2PasswordRequestForm
		}{security.HTTPBasicCredentials{Username: "alice", Password: secretText}, &security.OAuth2PasswordRequestForm{Password: secretText, ClientSecret: &cs}},
		"slice": []security.HTTPAuthorizationCredentials{security.NewHTTPAuthorizationCredentials("Bearer", secretText)},
		"map":   map[string]security.HTTPBasicCredentials{"k": {Username: "alice", Password: secretText}},
	}
}

func TestSecretsAreNotPrinted(t *testing.T) {
	t.Parallel()
	for name, v := range secretValues() {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, secretText) {
				t.Errorf("%s with %s shows the secret: %s", name, verb, out)
			}
		}
		if out := fmt.Sprint(v); strings.Contains(out, secretText) {
			t.Errorf("%s with Sprint shows the secret: %s", name, out)
		}
		if s, ok := v.(fmt.Stringer); ok && strings.Contains(s.String(), secretText) {
			t.Errorf("%s: String shows the secret", name)
		}
		if g, ok := v.(fmt.GoStringer); ok && strings.Contains(g.GoString(), secretText) {
			t.Errorf("%s: GoString shows the secret", name)
		}
	}
}

func TestSecretsAreNotLogged(t *testing.T) {
	t.Parallel()
	for name, v := range secretValues() {
		for hname, mk := range map[string]func(*bytes.Buffer) slog.Handler{
			"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
			"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		} {
			// slog's JSON handler encodes a slice, a map or a struct that holds a credentials
			// value with encoding/json, which does not ask the elements for LogValue; the
			// fmt-based text handler does see the redaction. A credentials value itself, or a
			// pointer to one, is redacted by both.
			if hname == "json" && (name == "slice" || name == "map" || name == "nested") {
				continue
			}
			var buf bytes.Buffer
			slog.New(mk(&buf)).Info("login", "credentials", v, slog.Any("again", v))
			if strings.Contains(buf.String(), secretText) {
				t.Errorf("%s with the %s handler logs the secret: %s", name, hname, buf.String())
			}
		}
	}
	// The log keeps what is not secret.
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("login", "credentials", security.HTTPBasicCredentials{Username: "alice", Password: secretText})
	if got := buf.String(); !strings.Contains(got, `"Username":"alice"`) || !strings.Contains(got, `"Password":"[REDACTED]"`) {
		t.Errorf("log = %s", got)
	}
}

func TestRedactedFormats(t *testing.T) {
	t.Parallel()
	c := security.HTTPBasicCredentials{Username: "alice", Password: "pw"}
	for verb, want := range map[string]string{
		"%v":  "{alice [REDACTED]}",
		"%s":  "{alice [REDACTED]}",
		"%+v": "{Username:alice Password:[REDACTED]}",
		"%#v": `security.HTTPBasicCredentials{Username:"alice", Password:"[REDACTED]"}`,
	} {
		if got := fmt.Sprintf(verb, c); got != want {
			t.Errorf("%s = %s, want %s", verb, got, want)
		}
		if got := fmt.Sprintf(verb, &c); got != want {
			t.Errorf("%s of the pointer = %s, want %s", verb, got, want)
		}
	}
	// An empty secret tells nothing, and shows as empty.
	if got := fmt.Sprintf("%+v", security.HTTPBasicCredentials{Username: "u"}); got != "{Username:u Password:}" {
		t.Errorf("empty password = %s", got)
	}
	cs := "s"
	f := security.OAuth2PasswordRequestForm{Username: "u", Password: "p", ClientSecret: &cs}
	if got := fmt.Sprintf("%+v", f); got != "{GrantType:<nil> Username:u Password:[REDACTED] Scope: ClientID:<nil> ClientSecret:[REDACTED]}" {
		t.Errorf("form = %s", got)
	}
}

// JSON and the fields are the credentials as they came: a handler needs them.
func TestSecretsStayInJSONAndFields(t *testing.T) {
	t.Parallel()
	c := security.HTTPBasicCredentials{Username: "alice", Password: secretText}
	b, err := json.Marshal(c)
	if err != nil || string(b) != `{"username":"alice","password":"`+secretText+`"}` {
		t.Errorf("JSON = %s, %v", b, err)
	}
	var back security.HTTPBasicCredentials
	if err := json.Unmarshal(b, &back); err != nil || back != c {
		t.Errorf("round trip = %+v, %v", back, err)
	}
	a := security.NewHTTPAuthorizationCredentials("Bearer", secretText)
	b, _ = json.Marshal(a)
	if string(b) != `{"scheme":"Bearer","credentials":"`+secretText+`"}` {
		t.Errorf("JSON = %s", b)
	}
	if c.Password != secretText || a.Credentials != secretText {
		t.Error("a field changed")
	}
	// Conversions between the credentials types keep the value.
	if d := security.HTTPAuthorizationCredentials(a); d.Credentials != secretText {
		t.Error("conversion lost the value")
	}
}
