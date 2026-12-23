package security_test

import (
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/security"
)

func TestValidate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		scheme any
		want   []string // substrings of the error; none means valid
	}{
		{"APIKeyHeader", security.APIKeyHeader[tok]{Name: "X-API-Key"}, nil},
		{"APIKeyHeader without a name", security.APIKeyHeader[tok]{}, []string{"APIKeyHeader", "Name is empty"}},
		{"APIKeyQuery without a name", security.APIKeyQuery[tok]{}, []string{"APIKeyQuery", "Name is empty"}},
		{"APIKeyCookie without a name", security.APIKeyCookie[tok]{}, []string{"APIKeyCookie", "Name is empty"}},
		{"APIKeyQuery", security.APIKeyQuery[tok]{Name: "k"}, nil},
		{"APIKeyCookie", security.APIKeyCookie[tok]{Name: "k"}, nil},

		{"HTTPBasic", security.HTTPBasic{}, nil},
		{"HTTPBasic realm", security.HTTPBasic{Realm: "my realm"}, nil},
		{"HTTPBasic realm with CRLF", security.HTTPBasic{Realm: "a\r\nSet-Cookie: x"}, []string{"HTTPBasic", "Realm", "control"}},
		{"HTTPBearer", security.HTTPBearer{}, nil},
		{"HTTPDigest", security.HTTPDigest{}, nil},

		{"OAuth2PasswordBearer", security.OAuth2PasswordBearer[tok]{TokenURL: "token"}, nil},
		{"OAuth2PasswordBearer without TokenURL", security.OAuth2PasswordBearer[tok]{}, []string{"OAuth2PasswordBearer", "Password: TokenURL is empty"}},
		{"OAuth2PasswordBearer with an unnamed scope", security.OAuth2PasswordBearer[tok]{TokenURL: "t", Scopes: []security.OAuth2Scope{{Name: "a"}, {Description: "x"}}},
			[]string{"Scopes[1] has no Name"}},
		{"OAuth2AuthorizationCodeBearer", security.OAuth2AuthorizationCodeBearer[tok]{AuthorizationURL: "a", TokenURL: "t"}, nil},
		{"OAuth2AuthorizationCodeBearer without URLs", security.OAuth2AuthorizationCodeBearer[tok]{},
			[]string{"OAuth2AuthorizationCodeBearer", "AuthorizationURL is empty", "TokenURL is empty"}},
		{"OpenIDConnect", security.OpenIDConnect[tok]{OpenIDConnectURL: "https://e/.well-known"}, nil},
		{"OpenIDConnect without URL", security.OpenIDConnect[tok]{}, []string{"OpenIDConnect", "OpenIDConnectURL is empty"}},

		{"OAuth2 without flows", security.OAuth2[tok]{}, nil},
		{"OAuth2 with every flow right", security.OAuth2[tok]{Flows: &security.OAuth2Flows{
			Implicit:          &security.OAuth2Flow{AuthorizationURL: "a"},
			Password:          &security.OAuth2Flow{TokenURL: "t"},
			ClientCredentials: &security.OAuth2Flow{TokenURL: "t"},
			AuthorizationCode: &security.OAuth2Flow{AuthorizationURL: "a", TokenURL: "t", RefreshURL: "r"},
		}}, nil},
		// FastAPI's flow classes have no such field: the OpenAPI output would drop the URL silently.
		{"Implicit with a TokenURL", security.OAuth2[tok]{Flows: &security.OAuth2Flows{Implicit: &security.OAuth2Flow{AuthorizationURL: "a", TokenURL: "t"}}},
			[]string{"Implicit: TokenURL does not belong"}},
		{"Password with an AuthorizationURL", security.OAuth2[tok]{Flows: &security.OAuth2Flows{Password: &security.OAuth2Flow{TokenURL: "t", AuthorizationURL: "a"}}},
			[]string{"Password: AuthorizationURL does not belong"}},
		{"ClientCredentials with an AuthorizationURL", security.OAuth2[tok]{Flows: &security.OAuth2Flows{ClientCredentials: &security.OAuth2Flow{TokenURL: "t", AuthorizationURL: "a"}}},
			[]string{"ClientCredentials: AuthorizationURL does not belong"}},
		{"Implicit without an AuthorizationURL", security.OAuth2[tok]{Flows: &security.OAuth2Flows{Implicit: &security.OAuth2Flow{}}},
			[]string{"Implicit: AuthorizationURL is empty"}},
		{"AuthorizationCode without a TokenURL", security.OAuth2[tok]{Flows: &security.OAuth2Flows{AuthorizationCode: &security.OAuth2Flow{AuthorizationURL: "a"}}},
			[]string{"AuthorizationCode: TokenURL is empty"}},
		{"every problem is reported", security.OAuth2[tok]{Flows: &security.OAuth2Flows{
			Implicit: &security.OAuth2Flow{TokenURL: "t"},
			Password: &security.OAuth2Flow{AuthorizationURL: "a"},
		}}, []string{"Implicit: AuthorizationURL is empty", "Implicit: TokenURL does not belong", "Password: TokenURL is empty", "Password: AuthorizationURL does not belong"}},

		{"a nil *OAuth2Flows", (*security.OAuth2Flows)(nil), nil},
		{"not a scheme", 42, nil},
		{"nil", nil, nil},
	} {
		err := security.Validate(tc.scheme)
		if len(tc.want) == 0 {
			if err != nil {
				t.Errorf("%s: %v, want nil", tc.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: nil, want an error with %q", tc.name, tc.want)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q does not contain %q", tc.name, err, w)
			}
		}
	}
}

// Every scheme of the golden app is configured right, so Validate must accept it: a
// Validate that is too strict would refuse working apps.
func TestValidateAcceptsTheGoldenSchemes(t *testing.T) {
	t.Parallel()
	for _, e := range sgEndpoints() {
		if e.scheme == nil {
			continue
		}
		if err := security.Validate(e.scheme); err != nil {
			t.Errorf("%s: %v", e.path, err)
		}
	}
}

func TestValidateIsOptionalInterface(t *testing.T) {
	t.Parallel()
	var _ security.Validator = security.APIKeyHeader[tok]{}
	var _ security.Validator = (*security.OAuth2Flows)(nil)
}
