package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// P6-05: the checks that FastAPI does not make. A scheme that reports a configuration
// error (Validate() error, which every scheme of package security has) fails Build; two
// different schemes under one components.securitySchemes key fail the document (FastAPI
// keeps the last one silently, so the first scheme is missing from the document).

type (
	snA string
	snB string
	snC string
)

// snValidated is a scheme with a Validate method, as package security's are.
type snValidated[T ~string] struct {
	sgScheme[T]
	err error
}

func (s snValidated[T]) Validate() error { return s.err }

func TestProvideSecurityCallsValidate(t *testing.T) {
	t.Parallel()
	bad := errors.New("security: Fake: Name is empty")
	a := New()
	ProvideSecurity(a, snValidated[snA]{sgScheme[snA]{"A", &openapi.HTTPBearer{}}, bad})
	ProvideSecurity(a, snValidated[snB]{sgScheme[snB]{"B", &openapi.HTTPBearer{}}, nil})
	Get(a, "/a", grH[struct {
		T snA `security:""`
	}], Name("a"))
	Get(a, "/b", grH[struct {
		T snB `security:""`
	}], Name("b"))
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "Name is empty") || !errors.Is(err, bad) {
		t.Fatalf("Build = %v, want the error of Validate", err)
	}
	if strings.Count(err.Error(), "Name is empty") != 1 {
		t.Errorf("the valid scheme was reported too: %v", err)
	}
	// The error says which scheme it is.
	if !strings.Contains(err.Error(), "snA") && !strings.Contains(err.Error(), `"A"`) {
		t.Errorf("Build = %v does not name the scheme", err)
	}
}

func TestProvideSecurityWithoutValidateIsAccepted(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideSecurity(a, sgScheme[snA]{"A", &openapi.HTTPBearer{}})
	Get(a, "/a", grH[struct {
		T snA `security:""`
	}], Name("a"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
}

// A nil *scheme with a Validate on a value receiver must not panic here: it is its own
// definition error.
func TestProvideSecurityTypedNilWithValidate(t *testing.T) {
	t.Parallel()
	a := New()
	var s *snValidated[snA]
	ProvideSecurity[snA](a, s)
	if err := a.Build(); err == nil || !strings.Contains(err.Error(), "nil") {
		t.Fatalf("Build = %v, want the typed-nil error", err)
	}
}

func snNameApp(register func(a *App)) *App {
	a := New()
	register(a)
	return a
}

func TestSecuritySchemeNameCollision(t *testing.T) {
	t.Parallel()
	bearer := func() openapi.SecurityScheme { return &openapi.HTTPBearer{} }
	jwt := func() openapi.SecurityScheme { return &openapi.HTTPBearer{BearerFormat: "JWT"} }
	for _, tc := range []struct {
		name    string
		same    bool // routes in one route (true) or in two routes (false)
		objA    openapi.SecurityScheme
		objB    openapi.SecurityScheme
		wantErr bool
	}{
		{"two routes, different objects", false, bearer(), jwt(), true},
		{"one route, different objects", true, bearer(), jwt(), true},
		{"two routes, equal objects", false, bearer(), bearer(), false},
		{"one route, equal objects", true, bearer(), bearer(), false},
	} {
		a := snNameApp(func(a *App) {
			ProvideSecurity(a, sgScheme[snA]{"Same", tc.objA})
			ProvideSecurity(a, sgScheme[snB]{"Same", tc.objB})
			if tc.same {
				Get(a, "/x", grH[struct {
					A snA `security:""`
					B snB `security:""`
				}], Name("x"))
				return
			}
			Get(a, "/a", grH[struct {
				A snA `security:""`
			}], Name("a"))
			Get(a, "/b", grH[struct {
				B snB `security:""`
			}], Name("b"))
		})
		err := a.Build()
		if tc.wantErr {
			if err == nil || !strings.Contains(err.Error(), `"Same"`) || !strings.Contains(err.Error(), "SchemeName") {
				t.Errorf("%s: Build = %v, want the name collision", tc.name, err)
			}
			if _, e := a.OpenAPIJSON(); e == nil {
				t.Errorf("%s: OpenAPIJSON has no error", tc.name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: Build = %v", tc.name, err)
			continue
		}
		b, _ := a.OpenAPIJSON()
		if strings.Count(string(b), `"Same":{"type":"http"`) != 1 {
			t.Errorf("%s: the scheme is not documented once: %s", tc.name, b)
		}
	}
}

// A callback's schemes are not documented (FastAPI drops them: openapi/utils.py keeps only
// the callback paths), so a name that two different schemes share inside a callback is not
// an error and the document has no securitySchemes from it.
func TestSecuritySchemeNameCollisionInACallbackIsNotAnError(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideSecurity(a, sgScheme[snA]{"Same", &openapi.HTTPBearer{}})
	ProvideSecurity(a, sgScheme[snB]{"Same", &openapi.HTTPBearer{BearerFormat: "JWT"}})
	cb := NewRouter()
	Post(cb, "{$request.body#/callbackUrl}", grH[struct {
		A snA `security:""`
		B snB `security:""`
	}], Name("notify"))
	Post(a, "/subscribe", grH[struct{}], Name("subscribe"), Callbacks(cb))
	if err := a.Build(); err != nil {
		t.Fatalf("Build = %v", err)
	}
	b, err := a.OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "securitySchemes") {
		t.Errorf("the schemes of a callback are documented: %s", b)
	}
}

// One credentials type for two schemes gets the hint that the registry's own message lacks.
func TestProvideSecurityDuplicateTypeHint(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideSecurity(a, sgScheme[snA]{"One", &openapi.HTTPBearer{}})
	ProvideSecurity(a, sgScheme[snA]{"Two", &openapi.HTTPBearer{}})
	Get(a, "/a", grH[struct {
		T snA `security:""`
	}], Name("a"))
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "provided more than once") || !strings.Contains(err.Error(), "security.HTTPCredentials") {
		t.Fatalf("Build = %v, want the duplicate error with the hint", err)
	}
	// No hint without a duplicate.
	b := New()
	ProvideSecurity(b, sgScheme[snA]{"One", &openapi.HTTPBearer{}})
	Get(b, "/a", grH[struct {
		T snA `security:""`
	}], Name("a"))
	if err := b.Build(); err != nil {
		t.Fatal(err)
	}
}

// The same scheme in several routes is not a collision.
func TestSecuritySchemeNameSameSchemeManyRoutes(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideSecurity(a, sgScheme[snA]{"One", &openapi.HTTPBearer{}})
	for _, p := range []string{"/1", "/2", "/3"} {
		Get(a, p, grH[struct {
			A snA `security:"s"`
		}], Name("r"+p[1:]))
	}
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
}
