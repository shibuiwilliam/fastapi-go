package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	// The depguard rule of the graphql package matches this directory by its name and does
	// not know OpenTelemetry; the test reads the spans back with the SDK's test exporter.
	sdktrace "go.opentelemetry.io/otel/sdk/trace"  //nolint:depguard // see above
	"go.opentelemetry.io/otel/sdk/trace/tracetest" //nolint:depguard // see above

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

func fullClient(t *testing.T, opts ...fastapi.AppOption) (*fastapitest.Client, *Store) {
	t.Helper()
	store := newStore()
	return fastapitest.New(t, newFullApp(store, opts...)), store
}

func gql(c *fastapitest.Client, query string, opts ...fastapitest.RequestOption) *fastapitest.Response {
	body := map[string]any{"query": query}
	return c.Post("/graphql", append([]fastapitest.RequestOption{fastapitest.JSON(body)}, opts...)...)
}

// The authors of four books come in one fetch of the loader (the N+1 of a list is one
// call), and every operation opens its session once and closes it.
func TestFullDataLoaderBatchesTheAuthors(t *testing.T) {
	c, store := fullClient(t)
	gql(c, `{ books { title author { name } } }`).
		AssertStatus(200).
		AssertJSON(`{"data":{"books":[
			{"title":"The Dispossessed","author":{"name":"Ursula K. Le Guin"}},
			{"title":"Solaris","author":{"name":"Stanislaw Lem"}},
			{"title":"Kindred","author":{"name":"Octavia E. Butler"}},
			{"title":"The Left Hand of Darkness","author":{"name":"Ursula K. Le Guin"}}]}}`)
	if n := store.authorFetches.Load(); n != 1 {
		t.Errorf("the loader fetched %d times, want 1", n)
	}
	if o, cl := store.opened.Load(), store.closed.Load(); o != 1 || cl != 1 {
		t.Errorf("sessions opened %d closed %d, want 1 and 1", o, cl)
	}
}

func TestFullArgumentsAreValidatedLikeRESTParameters(t *testing.T) {
	c, _ := fullClient(t)
	r := gql(c, `{ books(first: 500) { id } }`).AssertStatus(200)
	if !strings.Contains(r.Text(), `"code":"BAD_USER_INPUT"`) || !strings.Contains(r.Text(), "less than or equal to 100") {
		t.Fatalf("%s", r.Text())
	}
	gql(c, `{ books(first: 2) { id } }`).AssertJSON(`{"data":{"books":[{"id":1},{"id":2}]}}`)
}

func TestFullAnErrorTheClientCanRecognise(t *testing.T) {
	c, _ := fullClient(t)
	gql(c, `{ book(id: 99) { title } }`).AssertStatus(200).AssertJSON(`{
		"errors":[{"message":"book not found","locations":[{"line":1,"column":3}],"path":["book"],"extensions":{"code":"NOT_FOUND"}}],
		"data":{"book":null}}`)
}

// The page "DataLoader" advises one error for each key that fetch cannot find: only the
// field that asked for it fails, with a code the client can recognise.
func TestFullLoaderErrorOfAMissingKey(t *testing.T) {
	c, store := fullClient(t)
	store.mu.Lock()
	delete(store.authors, 2)
	store.mu.Unlock()
	r := gql(c, `{ books { id author { name } } }`).AssertStatus(200)
	if n := strings.Count(r.Text(), `"code":"NOT_FOUND"`); n != 1 {
		t.Fatalf("%d NOT_FOUND errors, want 1 (only the book of the missing author): %s", n, r.Text())
	}
	if !strings.Contains(r.Text(), `"path":["books",1,"author"]`) || !strings.Contains(r.Text(), `"name":"Octavia E. Butler"`) {
		t.Fatalf("%s", r.Text())
	}
}

func TestFullMutationNeedsALoggedInUserAndValidInput(t *testing.T) {
	c, _ := fullClient(t)
	const add = `mutation { addBook(input: {title: "Dawn", price: 6.5, authorId: 3}) { id title } }`

	r := gql(c, add).AssertStatus(200)
	if !strings.Contains(r.Text(), `"message":"Not authenticated"`) || !strings.Contains(r.Text(), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("without a user: %s", r.Text())
	}
	gql(c, add, fastapitest.Header("X-User", "ann")).AssertJSON(`{"data":{"addBook":{"id":5,"title":"Dawn"}}}`)

	// The page "Dependencies and Validation" says: three problems in the detail list, in the
	// order of the fields, and a message that ends with "(and 2 more errors)".
	bad := gql(c, `mutation { addBook(input: {title: "", price: -1, authorId: 0}) { id } }`, fastapitest.Header("X-User", "ann")).AssertStatus(200)
	var body struct {
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code   string `json:"code"`
				Detail []struct {
					Loc []any `json:"loc"`
				} `json:"detail"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(bad.Body, &body); err != nil || len(body.Errors) != 1 {
		t.Fatalf("invalid input: %v %s", err, bad.Text())
	}
	e := body.Errors[0]
	if e.Extensions.Code != "BAD_USER_INPUT" || !strings.HasSuffix(e.Message, "(and 2 more errors)") {
		t.Fatalf("invalid input: %s", bad.Text())
	}
	var locs []string
	for _, d := range e.Extensions.Detail {
		locs = append(locs, fmt.Sprint(d.Loc))
	}
	if want := []string{"[args input title]", "[args input price]", "[args input authorId]"}; !slices.Equal(locs, want) {
		t.Fatalf("detail locs = %v, want %v", locs, want)
	}
	missing := gql(c, `mutation { addBook(input: {title: "x", price: 1, authorId: 42}) { id } }`, fastapitest.Header("X-User", "ann"))
	if !strings.Contains(missing.Text(), `"author 42 does not exist"`) {
		t.Fatalf("%s", missing.Text())
	}
}

// A subscription over graphql-transport-ws: a book that a mutation adds arrives as an event.
//
//docs:start test-subscription
func TestFullSubscriptionOverWebSocket(t *testing.T) {
	c, store := fullClient(t)
	ws := c.WebSocketConnect("/graphql", fastapitest.WebSocketSubprotocols("graphql-transport-ws"))
	ws.SendText(`{"type":"connection_init"}`)
	if got := ws.ReceiveText(); got != `{"type":"connection_ack"}` {
		t.Fatalf("ack = %s", got)
	}
	ws.SendText(`{"id":"1","type":"subscribe","payload":{"query":"subscription { bookAdded { id title } }"}}`)
	// The subscription is registered when the source starts: wait for it, then add a book.
	waitUntil(t, func() bool { store.mu.Lock(); defer store.mu.Unlock(); return len(store.subs) == 1 })
	gql(c, `mutation { addBook(input: {title: "Dawn", price: 6.5, authorId: 3}) { id } }`, fastapitest.Header("X-User", "ann")).AssertStatus(200)
	if got, want := ws.ReceiveText(), `{"id":"1","type":"next","payload":{"data":{"bookAdded":{"id":5,"title":"Dawn"}}}}`; got != want {
		t.Fatalf("event = %s", got)
	}
	ws.SendText(`{"id":"1","type":"complete"}`)
	waitUntil(t, func() bool { store.mu.Lock(); defer store.mu.Unlock(); return len(store.subs) == 0 })
	ws.Close()
}

//docs:end test-subscription

func TestFullGraphiQLAndSDL(t *testing.T) {
	c, _ := fullClient(t)
	page := c.Get("/graphql", fastapitest.Header("Accept", "text/html")).AssertStatus(200)
	if !strings.Contains(page.Header.Get("Content-Type"), "text/html") || !strings.Contains(page.Text(), "GraphiQL") {
		t.Fatalf("GraphiQL page: %s %.200s", page.Header.Get("Content-Type"), page.Text())
	}
	sdl := c.Get("/graphql/schema.graphql").AssertStatus(200).Text()
	for _, want := range []string{"type Book {", "title: String!", "input NewBookInput {", "type Subscription {", "bookAdded: Book!", "author: Author"} {
		if !strings.Contains(sdl, want) {
			t.Errorf("the SDL lacks %q:\n%s", want, sdl)
		}
	}
	if strings.Contains(sdl, "authorID") || strings.Contains(sdl, "AuthorID") {
		t.Errorf("the hidden field is in the SDL:\n%s", sdl)
	}
}

// SafeLimits: a query that asks for 20 lists of 100 books with their authors costs more than
// the limit of 5000 and is refused before anything runs.
func TestFullLimitsRefuseAnExpensiveQuery(t *testing.T) {
	c, store := fullClient(t)
	var b strings.Builder
	b.WriteString("{")
	for i := range 20 {
		fmt.Fprintf(&b, " a%d: books(first: 100) { title author { name } }", i)
	}
	b.WriteString(" }")
	r := gql(c, b.String())
	// The page "Query Limits" computes 1 + 100 x (1 + (1 + 1)) = 301 for one list, so
	// twenty aliases cost 20 x 301 = 6020.
	if !strings.Contains(r.Text(), "Query complexity 6020 exceeds the maximum allowed complexity of 5000.") {
		t.Fatalf("%d %s", r.StatusCode, r.Text())
	}
	if n := store.opened.Load(); n != 0 {
		t.Errorf("a refused query opened %d sessions", n)
	}
}

// With telemetry the operation is a span below the HTTP request, named after its type and
// name, and every resolver call is a span below it (TraceFields). The query text and the
// variables are not exported.
func TestFullTelemetry(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })
	tel := telemetry.New(telemetry.WithTracerProvider(tp), telemetry.Metrics(false), telemetry.Logs(false))
	c, _ := fullClient(t, fastapi.Telemetry(tel))

	r := c.Post("/graphql", fastapitest.JSON(map[string]any{
		"query":     `query Books($n: Int) { books(first: $n) { title author { name } } }`,
		"variables": map[string]any{"n": 7},
	})).AssertStatus(200)
	if strings.Contains(r.Text(), "errors") {
		t.Fatal(r.Text())
	}

	var names []string
	for _, s := range exp.GetSpans() {
		names = append(names, s.Name)
		for _, kv := range s.Attributes {
			if kv.Key == "graphql.document" || strings.Contains(kv.Value.String(), "$n") {
				t.Errorf("%s exports the query: %s=%s", s.Name, kv.Key, kv.Value.String())
			}
		}
	}
	for _, want := range []string{"POST /graphql", "query Books", "Query.books", "Book.author", "fastapi.graphql.parse", "fastapi.graphql.validate"} {
		if !slices.Contains(names, want) {
			t.Errorf("no span %q in %v", want, names)
		}
	}
	if n := strings.Count(strings.Join(names, ","), "Book.author"); n != 4 {
		t.Errorf("%d spans of Book.author, want 4 (one for each book)", n)
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	for range 2000 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}
