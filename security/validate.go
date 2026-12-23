package security

import (
	"errors"
	"fmt"
	"strings"
)

// Validator is implemented by the schemes that can tell a misconfiguration: a required
// field that was left empty (an APIKeyHeader without a Name, an OAuth2PasswordBearer without
// a TokenURL), or a flow that carries a URL that does not belong to it. FastAPI's
// constructors take these as required arguments (and pydantic rejects the flow models),
// so the mistake cannot be written there; a Go struct literal can omit them.
type Validator interface {
	// Validate returns nil for a usable scheme, else an error that names the scheme type
	// and every problem found.
	Validate() error
}

// Validate checks the configuration of a scheme before it is registered. It calls the
// scheme's Validate method when it has one (every scheme of this package does, except those
// with nothing to configure, which are always valid) and returns nil for any other value.
//
// fastapi.ProvideSecurity calls the scheme's Validate itself, and a configuration error is a
// Build error, so a program needs this function only to check a scheme earlier (before
// registering it, for a configuration it reads at start-up) or one that it does not register:
//
//	s := security.APIKeyHeader[Key]{Name: "X-API-Key"}
//	if err := security.Validate(s); err != nil {
//		log.Fatal(err)
//	}
//	fastapi.ProvideSecurity(app, s)
func Validate(scheme any) error {
	if v, ok := scheme.(Validator); ok {
		return v.Validate()
	}
	return nil
}

// problems joins the messages of one scheme type, nil when there are none.
func problems(typ string, msgs ...string) error {
	var errs []error
	for _, m := range msgs {
		if m != "" {
			errs = append(errs, fmt.Errorf("security: %s: %s", typ, m))
		}
	}
	return errors.Join(errs...)
}

// required returns the message "<field> is empty" when v is empty.
func required(field, v string) string {
	if v == "" {
		return field + " is empty"
	}
	return ""
}

// hasControl reports whether s contains a control character (a header value must not).
func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0
}

// Validate implements [Validator]: Name is required.
func (s APIKeyHeader[T]) Validate() error {
	return problems("APIKeyHeader", required("Name", s.Name))
}

// Validate implements [Validator]: Name is required.
func (s APIKeyQuery[T]) Validate() error {
	return problems("APIKeyQuery", required("Name", s.Name))
}

// Validate implements [Validator]: Name is required.
func (s APIKeyCookie[T]) Validate() error {
	return problems("APIKeyCookie", required("Name", s.Name))
}

// Validate implements [Validator]: Realm must not contain a control character.
func (s HTTPBasic) Validate() error {
	if hasControl(s.Realm) {
		return problems("HTTPBasic", "Realm contains a control character")
	}
	return nil
}

// Validate implements [Validator]: the flows must be consistent, see [OAuth2Flows.Validate].
func (s OAuth2[T]) Validate() error {
	return s.Flows.validate("OAuth2")
}

// Validate implements [Validator]: TokenURL is required, and the scopes must have names.
func (s OAuth2PasswordBearer[T]) Validate() error {
	return (&OAuth2Flows{Password: &OAuth2Flow{TokenURL: s.TokenURL, RefreshURL: s.RefreshURL, Scopes: s.Scopes}}).
		validate("OAuth2PasswordBearer")
}

// Validate implements [Validator]: AuthorizationURL and TokenURL are required, and the
// scopes must have names.
func (s OAuth2AuthorizationCodeBearer[T]) Validate() error {
	return (&OAuth2Flows{AuthorizationCode: &OAuth2Flow{
		AuthorizationURL: s.AuthorizationURL, TokenURL: s.TokenURL, RefreshURL: s.RefreshURL, Scopes: s.Scopes,
	}}).validate("OAuth2AuthorizationCodeBearer")
}

// Validate implements [Validator]: OpenIDConnectURL is required.
func (s OpenIDConnect[T]) Validate() error {
	return problems("OpenIDConnect", required("OpenIDConnectURL", s.OpenIDConnectURL))
}

// Validate checks the flows the way FastAPI's flow models do, which are one class per flow:
// the Implicit flow needs AuthorizationURL and has no TokenURL; Password and
// ClientCredentials need TokenURL and have no AuthorizationURL; AuthorizationCode needs
// both. OAuth2Flow merges the four classes into one, so a URL that does not belong to the
// flow it is stored in (which FastAPI could not express and the OpenAPI output would drop
// silently) is an error here; so is a scope without a name. Every problem is reported.
func (f *OAuth2Flows) Validate() error { return f.validate("OAuth2Flows") }

func (f *OAuth2Flows) validate(typ string) error {
	if f == nil {
		return nil
	}
	var msgs []string
	flow := func(name string, fl *OAuth2Flow, needAuth, needToken bool) {
		if fl == nil {
			return
		}
		check := func(field, v string, need bool) {
			switch {
			case need && v == "":
				msgs = append(msgs, name+": "+field+" is empty")
			case !need && v != "":
				msgs = append(msgs, name+": "+field+" does not belong to this flow (FastAPI's flow has no such field)")
			}
		}
		check("AuthorizationURL", fl.AuthorizationURL, needAuth)
		check("TokenURL", fl.TokenURL, needToken)
		for i, sc := range fl.Scopes {
			if sc.Name == "" {
				msgs = append(msgs, fmt.Sprintf("%s: Scopes[%d] has no Name", name, i))
			}
		}
	}
	flow("Implicit", f.Implicit, true, false)
	flow("Password", f.Password, false, true)
	flow("ClientCredentials", f.ClientCredentials, false, true)
	flow("AuthorizationCode", f.AuthorizationCode, true, true)
	return problems(typ, msgs...)
}

var (
	_ Validator = APIKeyHeader[string]{}
	_ Validator = APIKeyQuery[string]{}
	_ Validator = APIKeyCookie[string]{}
	_ Validator = HTTPBasic{}
	_ Validator = OAuth2[string]{}
	_ Validator = OAuth2PasswordBearer[string]{}
	_ Validator = OAuth2AuthorizationCodeBearer[string]{}
	_ Validator = OpenIDConnect[string]{}
	_ Validator = (*OAuth2Flows)(nil)
)
