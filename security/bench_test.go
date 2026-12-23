package security_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The schemes run on every request of a protected route, so their cost is watched
// (go test -run '^$' -bench . -benchmem ./security/): the header is read once and the
// only allocations are the strings and the credentials that the scheme returns.

func benchRequest(b *testing.B, target string, headers ...string) *fastapi.Request {
	b.Helper()
	r := httptest.NewRequest(http.MethodGet, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	return fastapi.NewRequest(r)
}

func BenchmarkOAuth2PasswordBearer(b *testing.B) {
	s := security.OAuth2PasswordBearer[tok]{TokenURL: "token"}
	r := benchRequest(b, "/", "Authorization", "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.e30.abcdef")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHTTPBearer(b *testing.B) {
	s := security.DefaultHTTPBearer{}
	r := benchRequest(b, "/", "Authorization", "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.e30.abcdef")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

// A credentials type of its own costs the same as the default one.
func BenchmarkHTTPBearerCustomType(b *testing.B) {
	s := security.HTTPBearer[benchAdminToken]{SchemeName: "Admin"}
	r := benchRequest(b, "/", "Authorization", "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.e30.abcdef")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

type benchAdminToken struct{ security.HTTPCredentials }

func BenchmarkHTTPBasic(b *testing.B) {
	s := security.HTTPBasic{}
	r := benchRequest(b, "/", "Authorization", "Basic c3RhbmxleWpvYnNvbjpzd29yZGZpc2g=")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAPIKeyHeader(b *testing.B) {
	s := security.APIKeyHeader[tok]{Name: "X-API-Key"}
	r := benchRequest(b, "/", "X-API-Key", "0123456789abcdef")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAPIKeyQuery(b *testing.B) {
	s := security.APIKeyQuery[tok]{Name: "api_key"}
	r := benchRequest(b, "/?api_key=0123456789abcdef")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAPIKeyCookie(b *testing.B) {
	s := security.APIKeyCookie[tok]{Name: "session"}
	r := benchRequest(b, "/", "Cookie", "a=1; session=0123456789abcdef; b=2")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAPIKeyHeaderMissing(b *testing.B) {
	s := security.APIKeyHeader[tok]{Name: "X-API-Key", DisableAutoError: true}
	r := benchRequest(b, "/")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Authenticate(ctx, r); err != nil {
			b.Fatal(err)
		}
	}
}
