package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const masked = "**********"

func TestSecretNeverPrintsTheValue(t *testing.T) {
	t.Parallel()
	s := NewSecret("hunter2")
	if got := s.Reveal(); got != "hunter2" {
		t.Fatalf("Reveal = %q", got)
	}
	type holder struct {
		Key  Secret
		key  Secret // unexported: fmt cannot call methods on it
		Keys []Secret
		Ptr  *Secret
	}
	h := holder{Key: s, key: s, Keys: []Secret{s}, Ptr: &s}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		for _, arg := range []any{s, &s, h, &h, []Secret{s}, map[string]Secret{"k": s}} {
			if out := fmt.Sprintf(verb, arg); strings.Contains(out, "hunter2") || strings.Contains(out, "68756e746572") {
				t.Errorf("Sprintf(%q, %T) leaked the secret: %s", verb, arg, out)
			}
		}
	}
	if s.String() != masked {
		t.Errorf("String = %q, want %q", s.String(), masked)
	}
	if got := fmt.Sprintf("%#v", s); got != `settings.Secret("`+masked+`")` {
		t.Errorf("GoString = %q", got)
	}
}

func TestSecretEmptyShowsEmpty(t *testing.T) {
	t.Parallel()
	// pydantic SecretStr('') displays '' (an empty secret is not hidden), as does a zero Secret.
	var zero Secret
	if zero.String() != "" || NewSecret("").String() != "" {
		t.Errorf("empty secret String = %q / %q", zero.String(), NewSecret("").String())
	}
	if !zero.IsEmpty() || NewSecret("x").IsEmpty() {
		t.Error("IsEmpty")
	}
	if zero.Reveal() != "" {
		t.Error("Reveal")
	}
}

func TestSecretJSONAndText(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(struct {
		K Secret `json:"k"`
		E Secret `json:"e"`
	}{NewSecret("hunter2"), Secret{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"k":"`+masked+`","e":""}`; got != want {
		t.Fatalf("json = %s, want %s", got, want)
	}
	var s Secret
	if err := s.UnmarshalText([]byte("abc")); err != nil || s.Reveal() != "abc" {
		t.Fatalf("UnmarshalText: %v %q", err, s.Reveal())
	}
	var j struct{ K Secret }
	if err := json.Unmarshal([]byte(`{"K":"xyz"}`), &j); err != nil || j.K.Reveal() != "xyz" {
		t.Fatalf("json.Unmarshal: %v %q", err, j.K.Reveal())
	}
}

func TestSecretSlog(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	log.Info("cfg", "key", NewSecret("hunter2"), slog.Group("g", "k", NewSecret("hunter2")))
	if strings.Contains(buf.String(), "hunter2") || !strings.Contains(buf.String(), masked) {
		t.Fatalf("slog output = %s", buf.String())
	}
	buf.Reset()
	slog.New(slog.NewTextHandler(&buf, nil)).Info("cfg", "key", NewSecret("hunter2"))
	if strings.Contains(buf.String(), "hunter2") {
		t.Fatalf("slog text output = %s", buf.String())
	}
}

func TestSecretEqual(t *testing.T) {
	t.Parallel()
	if !NewSecret("a").Equal(NewSecret("a")) || NewSecret("a").Equal(NewSecret("b")) || !(Secret{}).Equal(NewSecret("")) {
		t.Error("Equal")
	}
}
