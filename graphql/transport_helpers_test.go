package graphql

// Helpers of the HTTP transport tests (P10-08, docs/design/graphql.md 8.6).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

type tpUser struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// tpEvents records what the providers and the resolvers did, in order.
type tpEvents struct {
	mu sync.Mutex
	l  []string
}

func (e *tpEvents) add(s string) {
	e.mu.Lock()
	e.l = append(e.l, s)
	e.mu.Unlock()
}

func (e *tpEvents) all() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return strings.Join(e.l, ",")
}

type tpConn struct{ ID int }

// tpSchema is the schema of the transport tests: the tutorial001 schema plus fields
// that exercise errors, mutations, uploads and subscriptions.
func tpSchema(ev *tpEvents) *Schema {
	s := NewSchema()
	Query(s, "user", func(context.Context, struct{}) (tpUser, error) {
		return tpUser{Name: "Patrick", Age: 100}, nil
	})
	Query(s, "hello", func(_ context.Context, in struct {
		Name string `arg:"name" default:"world"`
	}) (string, error) {
		return "hello " + in.Name, nil
	})
	// A nullable field that fails: data is present, the error is a field error.
	Query(s, "maybe", func(context.Context, struct{}) (*string, error) {
		return nil, errors.New("secret detail")
	})
	// A non-null field that fails: data is null.
	Query(s, "must", func(context.Context, struct{}) (string, error) {
		return "", errors.New("secret detail")
	})
	Query(s, "known", func(context.Context, struct{}) (string, error) {
		return "", &Error{Message: "not allowed", Extensions: map[string]any{"code": "FORBIDDEN"}}
	})
	Query(s, "conn", func(_ context.Context, in struct {
		C *tpConn `depends:""`
	}) (int, error) {
		return in.C.ID, nil
	})
	Query(s, "who", func(_ context.Context, in struct {
		Name string  `header:"x-user"`
		Sess string  `cookie:"sid"`
		C    *tpConn `depends:""`
	}) (string, error) {
		return fmt.Sprintf("%s/%s/%d", in.Name, in.Sess, in.C.ID), nil
	})
	Query(s, "nested", func(context.Context, struct{}) (tpNest, error) {
		return tpNest{A: tpNest2{B: tpNest3{C: "deep"}}}, nil
	})
	Mutation(s, "setName", func(_ context.Context, in struct {
		Name string `arg:"name"`
	}) (string, error) {
		if ev != nil {
			ev.add("setName:" + in.Name)
		}
		return in.Name, nil
	})
	Mutation(s, "upload", func(_ context.Context, in struct {
		File *fastapi.UploadFile `file:"file"`
	}) (string, error) {
		b, err := io.ReadAll(in.File)
		if err != nil {
			return "", err
		}
		return in.File.Filename + ":" + string(b), nil
	})
	Mutation(s, "uploadMany", func(_ context.Context, in struct {
		Files []*fastapi.UploadFile `file:"files"`
	}) ([]string, error) {
		var out []string
		for _, f := range in.Files {
			b, err := io.ReadAll(f)
			if err != nil {
				return nil, err
			}
			out = append(out, f.Filename+":"+string(b))
		}
		return out, nil
	})
	Subscription(s, "ticks", func(context.Context, struct{}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) { yield(1, nil) }, nil
	})
	return s
}

type (
	tpNest struct {
		A tpNest2 `json:"a"`
	}
	tpNest2 struct {
		B tpNest3 `json:"b"`
	}
	tpNest3 struct {
		C string `json:"c"`
	}
)

// tpSchemaNoUpload has no Upload scalar.
func tpSchemaNoUpload() *Schema {
	s := NewSchema()
	Query(s, "user", func(context.Context, struct{}) (tpUser, error) { return tpUser{"Patrick", 100}, nil })
	Mutation(s, "setName", func(_ context.Context, in struct {
		Name string `arg:"name"`
	}) (string, error) {
		return in.Name, nil
	})
	return s
}

type tpEnv struct {
	t   *testing.T
	app *fastapi.App
	s   *Schema
	ev  *tpEvents
	c   *fastapitest.Client
}

// tpMount makes an App with the schema mounted at /graphql, and a client for it.
func tpMount(t *testing.T, opts ...MountOption) *tpEnv {
	t.Helper()
	return tpMountApp(t, nil, opts...)
}

func tpMountApp(t *testing.T, appOpts []fastapi.AppOption, opts ...MountOption) *tpEnv {
	t.Helper()
	return tpMountSchema(t, nil, appOpts, opts...)
}

// tpMountSchema mounts s (the transport tests' schema when nil).
func tpMountSchema(t *testing.T, s *Schema, appOpts []fastapi.AppOption, opts ...MountOption) *tpEnv {
	t.Helper()
	leakCheck(t)
	ev := &tpEvents{}
	app := fastapi.New(appOpts...)
	tpProviders(app, ev)
	if s == nil {
		s = tpSchema(ev)
	}
	Mount(app, "/graphql", s, opts...)
	return &tpEnv{t: t, app: app, s: s, ev: ev,
		c: fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))}
}

const (
	mtJSON = "application/json"
	mtGR   = "application/graphql-response+json"
)

// post sends a JSON body and the extra headers (name, value pairs).
func (e *tpEnv) post(body string, hdr ...string) *fastapitest.Response {
	e.t.Helper()
	return e.postRaw(body, mtJSON, hdr...)
}

func (e *tpEnv) postRaw(body, contentType string, hdr ...string) *fastapitest.Response {
	e.t.Helper()
	opts := []fastapitest.RequestOption{fastapitest.Body([]byte(body), contentType)}
	for i := 0; i+1 < len(hdr); i += 2 {
		opts = append(opts, fastapitest.Header(hdr[i], hdr[i+1]))
	}
	return e.c.Post("/graphql", opts...)
}

// get sends the query string parameters (name, value pairs).
func (e *tpEnv) get(params []string, hdr ...string) *fastapitest.Response {
	e.t.Helper()
	var opts []fastapitest.RequestOption
	for i := 0; i+1 < len(params); i += 2 {
		opts = append(opts, fastapitest.Query(params[i], params[i+1]))
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		opts = append(opts, fastapitest.Header(hdr[i], hdr[i+1]))
	}
	return e.c.Get("/graphql", opts...)
}

func wantBody(t *testing.T, r *fastapitest.Response, status int, body string) {
	t.Helper()
	if r.StatusCode != status {
		t.Errorf("status = %d, want %d; body %s", r.StatusCode, status, r.Text())
	}
	if body != "" && r.Text() != body {
		t.Errorf("body = %s\nwant   %s", r.Text(), body)
	}
}

func wantHeader(t *testing.T, r *fastapitest.Response, key, want string) {
	t.Helper()
	if got := r.Header.Get(key); got != want {
		t.Errorf("header %s = %q, want %q", key, got, want)
	}
}

var _ = http.StatusOK

// tpProviders registers the providers that tpSchema's resolvers use: a connection that
// is opened for each operation and closed by a cleanup.
func tpProviders(app *fastapi.App, ev *tpEvents) {
	var n atomic.Int32
	fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (*tpConn, fastapi.Cleanup, error) {
		id := int(n.Add(1))
		ev.add(fmt.Sprintf("open%d", id))
		return &tpConn{id}, func(context.Context, error) error {
			ev.add(fmt.Sprintf("close%d", id))
			return nil
		}, nil
	})
}
