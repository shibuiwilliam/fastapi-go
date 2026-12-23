// Command dependencies-with-yield ports the FastAPI tutorial page "Dependencies
// with yield" (docs/en/docs/tutorial/dependencies/dependencies-with-yield.md,
// docs_src/dependencies/tutorial007.py ... tutorial010b.py).
//
// A Python dependency with yield becomes a provider that returns a
// fastapi.Cleanup (registered with fastapi.ProvideWithCleanup), or a struct
// dependency with a Cleanup method. The cleanup receives the request's error,
// which replaces try/except/finally around the yield.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// trace is called with the name of each step of the dependencies of the chained
// example. The tests set it to see the order; the page prints from these places
// ("Dependencies with yield" shows the order with print statements).
var trace = func(string) {}

// DBSession stands in for a database session.
type DBSession struct{}

// Close releases the session.
func (*DBSession) Close() {}

// getDB is tutorial007:
//
//	async def get_db():
//	    db = DBSession()
//	    try:
//	        yield db
//	    finally:
//	        db.close()
//
// The cleanup always runs. Returning nil leaves the request's error unchanged,
// which is what "finally" does.
func getDB(ctx context.Context, _ struct{}) (*DBSession, fastapi.Cleanup, error) {
	db := &DBSession{}
	trace("start db")
	return db, func(ctx context.Context, err error) error {
		trace("close db")
		db.Close()
		return nil
	}, nil
}

// DepA, DepB and DepC show sub-dependencies with yield (tutorial008). Cleanups
// run in reverse order: C, then B, then A, so each cleanup can still use the
// values it depends on.
type (
	DepA struct{}
	DepB struct{}
	DepC struct{}
)

func dependencyA(ctx context.Context, _ struct{}) (*DepA, fastapi.Cleanup, error) {
	a := &DepA{}
	trace("start A")
	return a, func(ctx context.Context, err error) error { trace("exit A"); return nil }, nil
}

func dependencyB(ctx context.Context, in struct {
	A *DepA `depends:""`
}) (*DepB, fastapi.Cleanup, error) {
	b := &DepB{}
	trace("start B")
	return b, func(ctx context.Context, err error) error {
		_ = in.A // the cleanup can still use A
		trace("exit B")
		return nil
	}, nil
}

func dependencyC(ctx context.Context, in struct {
	B *DepB `depends:""`
}) (*DepC, fastapi.Cleanup, error) {
	c := &DepC{}
	trace("start C")
	return c, func(ctx context.Context, err error) error {
		_ = in.B // the cleanup can still use B
		trace("exit C")
		return nil
	}, nil
}

// Username is provided by getUsername. Named types keep string-typed
// dependencies apart.
type Username string

// OwnerError is tutorial008b's custom exception.
type OwnerError struct{ Username Username }

func (e *OwnerError) Error() string { return string(e.Username) }

var items = map[string]map[string]string{
	"plumbus":    {"description": "Freshly pickled plumbus", "owner": "Morty"},
	"portal-gun": {"description": "Gun to create portals", "owner": "Rick"},
}

// tutorial008b: a cleanup that converts an error into an HTTPException.
//
//	def get_username():
//	    try:
//	        yield "Rick"
//	    except OwnerError as e:
//	        raise HTTPException(status_code=400, detail=f"Owner error: {e}")
func tutorial008b() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, _ struct{}) (Username, fastapi.Cleanup, error) {
		return "Rick", func(ctx context.Context, err error) error {
			var oe *OwnerError
			if errors.As(err, &oe) {
				return fastapi.NewHTTPException(http.StatusBadRequest, "Owner error: "+oe.Error())
			}
			return nil
		}, nil
	})
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID   string   `path:"item_id"`
		Username Username `depends:""`
	}) (map[string]string, error) {
		item, ok := items[in.ItemID]
		if !ok {
			return nil, fastapi.NewHTTPException(http.StatusNotFound, "Item not found")
		}
		if item["owner"] != string(in.Username) {
			return nil, &OwnerError{Username: in.Username}
		}
		return item, nil
	}, fastapi.Name("get_item"))
	return app
}

// InternalError is tutorial008c/008d's exception.
type InternalError struct{ msg string }

func (e *InternalError) Error() string { return e.msg }

// tutorial008d: a cleanup that observes the error and lets it propagate.
// In Go a cleanup cannot swallow an error (returning nil keeps it), so
// tutorial008c ("we didn't raise again") and tutorial008d behave the same: the
// client gets a 500 and the server logs the InternalError. FastAPI also answers
// 500 for 008c, but logs a "Response not awaited" error instead.
func tutorial008d() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, _ struct{}) (Username, fastapi.Cleanup, error) {
		return "Rick", func(ctx context.Context, err error) error {
			var ie *InternalError
			if errors.As(err, &ie) {
				log.Print("We don't swallow the internal error here, we raise again")
			}
			return nil
		}, nil
	})
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID   string   `path:"item_id"`
		Username Username `depends:""`
	}) (string, error) {
		if in.ItemID == "portal-gun" {
			return "", &InternalError{msg: fmt.Sprintf("The portal gun is too dangerous to be owned by %s", in.Username)}
		}
		if in.ItemID != "plumbus" {
			return "", fastapi.NewHTTPException(http.StatusNotFound, "Item not found, there's only a plumbus here")
		}
		return in.ItemID, nil
	}, fastapi.Name("get_item"))
	return app
}

// tutorial008e: scope="function" at the use site runs the cleanup after the
// handler returns and before the response is sent.
//
//	def get_user_me(username: Annotated[str, Depends(get_username, scope="function")]):
func tutorial008e() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, _ struct{}) (Username, fastapi.Cleanup, error) {
		return "Rick", func(ctx context.Context, err error) error {
			log.Print("Cleanup up before response is sent")
			return nil
		}, nil
	})
	fastapi.Get(app, "/users/me", func(ctx context.Context, in struct {
		Username Username `depends:"scope=function"`
	}) (Username, error) {
		return in.Username, nil
	}, fastapi.Name("get_user_me"))
	return app
}

// GitHubClient stands in for httpx.AsyncClient.
type GitHubClient struct{ *http.Client }

// tutorial010b: a lifespan-scoped dependency, created at startup, shared by all
// requests and closed at shutdown.
//
//	GitHubClient = Annotated[AsyncClient, Depends(github_client, scope="lifespan")]
func tutorial010b() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, _ struct{}) (*GitHubClient, fastapi.Cleanup, error) {
		c := &GitHubClient{Client: &http.Client{}}
		return c, func(ctx context.Context, err error) error {
			c.CloseIdleConnections()
			return nil
		}, nil
	}, fastapi.ProvideScope(fastapi.ScopeLifespan))
	fastapi.Get(app, "/release", func(ctx context.Context, in struct {
		GitHub *GitHubClient `depends:""`
	}) (any, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/fastapi/fastapi/releases/latest", http.NoBody)
		if err != nil {
			return nil, err
		}
		res, err := in.GitHub.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode >= http.StatusBadRequest {
			// Equivalent of raise_for_status in the Python tutorial.
			return nil, fmt.Errorf("github: %s", res.Status)
		}
		var release struct {
			TagName string `json:"tag_name"`
		}
		if err := json.NewDecoder(res.Body).Decode(&release); err != nil {
			return nil, err
		}
		return release.TagName, nil
	}, fastapi.Name("read_release"))
	return app
}

// Session is a struct dependency with teardown: the alternative to a provider
// function when the dependency is a type you own (tutorial007 as a class).
type Session struct {
	DB *DBSession `depends:""`
}

// Cleanup implements fastapi.CleanupHook.
func (s *Session) Cleanup(ctx context.Context, err error) error {
	trace("exit session")
	return nil
}

func chained() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideWithCleanup(app, getDB)
	fastapi.ProvideWithCleanup(app, dependencyA)
	fastapi.ProvideWithCleanup(app, dependencyB)
	fastapi.ProvideWithCleanup(app, dependencyC)
	fastapi.Get(app, "/chain", func(ctx context.Context, in struct {
		C       *DepC   `depends:""`
		Session Session `depends:""`
	}) (any, error) {
		trace("handler")
		return map[string]string{"status": "ok"}, nil
	}, fastapi.Name("chain"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"008b": tutorial008b, "008d": tutorial008d, "008e": tutorial008e, "010b": tutorial010b, "chained": chained,
}

func main() {
	uvicorn.Main(tutorials["008b"]())
}
