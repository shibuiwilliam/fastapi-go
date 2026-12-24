package main

// The fuller example of the GraphQL package: a small bookshop with a DataLoader, a
// subscription, dependency injection with a cleanup, validation, errors, GraphiQL, the SDL
// endpoint, query limits and telemetry. The first page of FastAPI's how-to (main.go) is
// only the first step.
//
//	GRAPHQL_EXAMPLE=full go run ./examples/graphql --port 8000
//
// Then open http://localhost:8000/graphql in a browser (GraphiQL), or
//
//	curl -X POST localhost:8000/graphql -H 'Content-Type: application/json' \
//	     -d '{"query": "{ books { title author { name } } }"}'
//	curl localhost:8000/graphql/schema.graphql
//
// What the page of FastAPI shows with Strawberry, and what it is here:
//
//	Strawberry (docs_src/graphql_/tutorial001.py)  | package graphql
//	-----------------------------------------------|--------------------------------------------------
//	@strawberry.type class User                    | a Go struct; json tags name the fields
//	@strawberry.field def user(self) -> User       | graphql.Query(s, "user", func(ctx, in) (User, error))
//	strawberry.Schema(query=Query)                 | graphql.NewSchema()
//	GraphQLRouter(schema) + include_router         | graphql.NewRouter(s), or graphql.Mount(app, path, s)
//	@strawberry.mutation                           | graphql.Mutation
//	@strawberry.subscription (async generator)     | graphql.Subscription, an iter.Seq2[T, error]
//	strawberry.argument(..)                        | the input struct: `arg:"first" default:"10" le:"100"`
//	info.context["request"] / Depends in a router  | `depends:""` fields: the same providers as the REST routes
//	DataLoader (strawberry.dataloader)             | graphql.NewLoader, provided once for each operation
//	extensions.MaxTokensLimiter, QueryDepthLimiter | graphql.SafeLimits, MaxDepth, MaxComplexity
//	graphql_ide="graphiql"                         | on by default, graphql.GraphiQL(false) to turn off
//	strawberry export-schema                       | graphql.SDLEndpoint(true), or the fastapi-go sdl command
//	OpenTelemetry extension                        | fastapi.Telemetry(telemetry.New()) and graphql.TraceFields

import (
	"context"
	"fmt"
	"iter"
	"sync"
	"sync/atomic"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// Author and Book are the object types. A field tagged json:"-" is not in the schema, the
// way it is not in a REST response either.
//
//docs:start full-types
type Author struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Book struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Price    float64 `json:"price"`
	AuthorID int     `json:"-"`
}

// NewBook is an input object. The constraint tags are the ones of the REST bodies: a value
// that breaks one is a BAD_USER_INPUT error of the field, with the same messages as a 422.
type NewBook struct {
	Title    string  `json:"title" min_length:"1" max_length:"100"`
	Price    float64 `json:"price" gt:"0"`
	AuthorID int     `json:"authorId" ge:"1"`
}

//docs:end full-types

// Store is the bookshop's data. A real one is a database; the Session below is what an
// operation holds of it.
type Store struct {
	mu      sync.Mutex
	authors map[int]*Author
	books   []*Book
	subs    map[chan *Book]struct{}

	authorFetches atomic.Int64 // calls of the author loader's fetch: the N+1 counter
	opened        atomic.Int64 // sessions opened
	closed        atomic.Int64 // sessions closed
}

func newStore() *Store {
	return &Store{
		authors: map[int]*Author{1: {1, "Ursula K. Le Guin"}, 2: {2, "Stanislaw Lem"}, 3: {3, "Octavia E. Butler"}},
		books: []*Book{
			{1, "The Dispossessed", 9.5, 1},
			{2, "Solaris", 7.25, 2},
			{3, "Kindred", 8, 3},
			{4, "The Left Hand of Darkness", 8.75, 1},
		},
		subs: map[chan *Book]struct{}{},
	}
}

func (s *Store) add(nb NewBook) (*Book, error) {
	s.mu.Lock()
	if _, ok := s.authors[nb.AuthorID]; !ok {
		s.mu.Unlock()
		return nil, &graphql.Error{Message: fmt.Sprintf("author %d does not exist", nb.AuthorID), Extensions: map[string]any{"code": "NOT_FOUND"}}
	}
	b := &Book{ID: len(s.books) + 1, Title: nb.Title, Price: nb.Price, AuthorID: nb.AuthorID}
	s.books = append(s.books, b)
	subs := make([]chan *Book, 0, len(s.subs))
	for c := range s.subs {
		subs = append(subs, c)
	}
	s.mu.Unlock()
	for _, c := range subs {
		select {
		case c <- b:
		default: // a subscriber that does not keep up misses the event
		}
	}
	return b, nil
}

// watch yields the books that are added, until ctx ends or the consumer stops.
//
//docs:start full-watch
func (s *Store) watch(ctx context.Context) iter.Seq2[Book, error] {
	return func(yield func(Book, error) bool) {
		c := make(chan *Book, 16)
		s.mu.Lock()
		s.subs[c] = struct{}{}
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.subs, c)
			s.mu.Unlock()
		}()
		for {
			select {
			case b := <-c:
				if !yield(*b, nil) {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}
}

//docs:end full-watch

// Session is what an operation holds of the store: opened when the first resolver asks for
// it and closed after the operation, by the cleanup of the provider (the way a database
// session of a REST route is).
type Session struct{ Store *Store }

// CurrentUser is the user that the X-User header names. The provider is the same function
// that a REST route would use with `depends:""`.
type CurrentUser string

// authorLoader batches the authors that the books of one operation ask for.
//
//docs:start full-loader-type
type authorLoader = graphql.Loader[int, *Author]

//docs:end full-loader-type

// newFullApp makes the App: the providers, the schema and the endpoint. The options are the
// App's (the tests give a Telemetry).
//
//docs:start full-app
func newFullApp(store *Store, opts ...fastapi.AppOption) *fastapi.App {
	app := fastapi.New(opts...)
	registerProviders(app, store)
	app.IncludeRouter(graphql.NewRouter(newFullSchema(),
		graphql.SafeLimits(),      // MaxTokens 15000, MaxDepth 12, MaxComplexity 5000, 32 operations per WebSocket
		graphql.SDLEndpoint(true), // GET /graphql/schema.graphql
		graphql.TraceFields(true), // a span for each resolver call; for looking into a slow operation
		graphql.WebSocketAllowedOrigins("http://localhost:8000"),
	), fastapi.Prefix("/graphql"))
	return app
}

//docs:end full-app

//docs:start full-providers
func registerProviders(app *fastapi.App, store *Store) {
	//docs:start full-session
	// The session is opened once for each operation (the default scope of a provider is the
	// request, and an operation is a request for the providers) and closed by its cleanup.
	fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (*Session, fastapi.Cleanup, error) {
		store.opened.Add(1)
		return &Session{store}, func(context.Context, error) error {
			store.closed.Add(1)
			return nil
		}, nil
	})
	//docs:end full-session

	//docs:start full-current-user
	// An HTTPException of a provider is the error of the field that used it, with the
	// extensions.code UNAUTHENTICATED (a 401 of a REST route).
	fastapi.Provide(app, func(_ context.Context, in struct {
		User string `header:"x-user" default:""`
	}) (CurrentUser, error) {
		if in.User == "" {
			return "", fastapi.NewHTTPException(401, "Not authenticated")
		}
		return CurrentUser(in.User), nil
	})
	//docs:end full-current-user

	//docs:start full-loader
	// One loader for each operation: the cache and the batch belong to it.
	fastapi.Provide(app, func(_ context.Context, in struct {
		S *Session `depends:""`
	}) (*authorLoader, error) {
		return graphql.NewLoader(func(_ context.Context, ids []int) ([]*Author, []error) {
			in.S.Store.authorFetches.Add(1) // one call for all the authors of the operation
			in.S.Store.mu.Lock()
			defer in.S.Store.mu.Unlock()
			authors, errs := make([]*Author, len(ids)), make([]error, len(ids))
			for i, id := range ids {
				if a, ok := in.S.Store.authors[id]; ok {
					authors[i] = a
				} else {
					errs[i] = &graphql.Error{Message: fmt.Sprintf("author %d does not exist", id), Extensions: map[string]any{"code": "NOT_FOUND"}}
				}
			}
			return authors, errs
		}), nil
	})
	//docs:end full-loader
}

//docs:end full-providers

//docs:start full-schema
func newFullSchema() *graphql.Schema {
	s := graphql.NewSchema()

	//docs:start full-books
	// books(first: Int! = 10): [Book!]!. `first` is an argument with a default and a
	// constraint, and the name of the list size for the complexity limit.
	graphql.Query(s, "books", func(_ context.Context, in struct {
		First int      `arg:"first" default:"10" ge:"1" le:"100"`
		S     *Session `depends:""`
	}) ([]Book, error) {
		in.S.Store.mu.Lock()
		defer in.S.Store.mu.Unlock()
		n := min(in.First, len(in.S.Store.books))
		out := make([]Book, n)
		for i, b := range in.S.Store.books[:n] {
			out[i] = *b
		}
		return out, nil
	}, graphql.ListSizeArg("first"))
	//docs:end full-books

	//docs:start full-book
	// book(id: Int!): Book. A book that is not there is an error that the client can
	// recognise by its code, next to a null.
	graphql.Query(s, "book", func(_ context.Context, in struct {
		ID int      `arg:"id" ge:"1"`
		S  *Session `depends:""`
	}) (*Book, error) {
		in.S.Store.mu.Lock()
		defer in.S.Store.mu.Unlock()
		for _, b := range in.S.Store.books {
			if b.ID == in.ID {
				return b, nil
			}
		}
		return nil, &graphql.Error{Message: "book not found", Extensions: map[string]any{"code": "NOT_FOUND"}}
	})
	//docs:end full-book

	//docs:start full-author-field
	// Book.author: the N+1 query of a list of books, in one fetch by the loader.
	graphql.Field[Book](s, "author", func(ctx context.Context, b *Book, in struct {
		Authors *authorLoader `depends:""`
	}) (*Author, error) {
		return in.Authors.Load(ctx, b.AuthorID)
	})
	//docs:end full-author-field

	//docs:start full-add-book
	// addBook(input: NewBookInput!): Book!. Only a user that is logged in may add one.
	graphql.Mutation(s, "addBook", func(_ context.Context, in struct {
		Input NewBook     `arg:"input"`
		User  CurrentUser `depends:""`
		S     *Session    `depends:""`
	}) (Book, error) {
		b, err := in.S.Store.add(in.Input)
		if err != nil {
			return Book{}, err
		}
		return *b, nil
	})
	//docs:end full-add-book

	//docs:start full-subscription
	// bookAdded: Book!. A subscription is a function that returns an iterator; the
	// iterator ends when the client leaves (ctx) or stops reading.
	graphql.Subscription(s, "bookAdded", func(ctx context.Context, in struct {
		S *Session `depends:""`
	}) (iter.Seq2[Book, error], error) {
		return in.S.Store.watch(ctx), nil
	})
	//docs:end full-subscription
	return s
}

//docs:end full-schema

// newTelemetry is the Instrumentation of the example: the global OpenTelemetry providers,
// which an application or an auto-configured exporter sets up (see examples/opentelemetry).
// The query text is not exported (telemetry.GraphQLDocument(false) is the default).
//
//docs:start full-telemetry
func newTelemetry() fastapi.Instrumentation {
	return telemetry.New()
}

//docs:end full-telemetry
