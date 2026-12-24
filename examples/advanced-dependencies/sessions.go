package main

// The apps of this file are tutorial013 and tutorial014 of docs_src/dependencies
// ("Dependencies with yield and StreamingResponse" of the Advanced Dependencies page),
// without SQLModel and PostgreSQL: a Session that records when it is opened, read and
// closed stands in for sqlmodel.Session, and the stream does not sleep. The cases are
// compat/cases/dependencies-advanced/013 and 014. A Tracer is the Python apps' LOG: GET
// /log answers the events recorded since the previous GET /log, and "send" (the response
// starts) is recorded around the app by golden.WithSendLog.

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Tracer records events in order. It is provided as a dependency (ProvideValue), so every
// app has its own.
type Tracer struct {
	mu     sync.Mutex
	events []string
}

// Add records an event.
func (t *Tracer) Add(event string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.events = append(t.events, event)
}

// Take returns the events recorded and forgets them.
func (t *Tracer) Take() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	events := slices.Clone(t.events)
	t.events = nil
	if events == nil {
		events = []string{}
	}
	return events
}

// users is USERS of the Python app: the rows the session can read.
var users = map[int]string{1: "Rick", 2: "Morty"}

// Session stands in for sqlmodel.Session. Close can be called twice (closing a closed
// session does nothing, as in SQLAlchemy), which tutorial014 relies on.
type Session struct {
	trace  *Tracer
	mu     sync.Mutex
	closed bool
}

func openSession(t *Tracer) *Session {
	t.Add("session:open")
	return &Session{trace: t}
}

// Get is session.get(User, user_id): the user's name, or "" when there is none.
func (s *Session) Get(id int) string {
	s.trace.Add("session:get(" + strconv.Itoa(id) + ")")
	return users[id]
}

// Close releases the session once.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.trace.Add("session:close")
	}
}

// GetUser is tutorial013's
//
//	def get_user(user_id: int, session: Annotated[Session, Depends(get_session)]):
//	    user = session.get(User, user_id)
//	    if not user:
//	        raise HTTPException(status_code=403, detail="Not authorized")
//
//docs:start get-user
type GetUser struct {
	UserID  int      `query:"user_id"`
	Session *Session `depends:""`
}

// Resolve implements fastapi.ResolveHook.
func (g *GetUser) Resolve(ctx context.Context) error {
	if g.Session.Get(g.UserID) == "" {
		return fastapi.NewHTTPException(http.StatusForbidden, "Not authorized")
	}
	return nil
}

//docs:end get-user

// GetUserEarlyClose is tutorial014's get_user, which closes the session itself once it
// has checked the user, so that the connection is free while the response is sent.
//
//docs:start get-user-early-close
type GetUserEarlyClose struct {
	UserID  int      `query:"user_id"`
	Session *Session `depends:""`
}

// Resolve implements fastapi.ResolveHook.
func (g *GetUserEarlyClose) Resolve(ctx context.Context) error {
	if g.Session.Get(g.UserID) == "" {
		return fastapi.NewHTTPException(http.StatusForbidden, "Not authorized")
	}
	g.Session.Close()
	return nil
}

//docs:end get-user-early-close

// streamingApp is the app of tutorial013 (check = fastapi.Dep[GetUser]()) and of
// tutorial014 (fastapi.Dep[GetUserEarlyClose]()):
//
//	def get_session():
//	    with Session(engine) as session:
//	        yield session
//
//	@app.get("/generate", dependencies=[Depends(get_user)])
//	def generate(query: str):
//	    return StreamingResponse(content=generate_stream(query))
//
//docs:start streaming-app
func streamingApp(check fastapi.Dependency) (*fastapi.App, *Tracer) {
	app := fastapi.New()
	tr := &Tracer{}
	fastapi.ProvideValue(app, tr)
	fastapi.Get(app, "/log", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
	}) (any, error) {
		return in.Trace.Take(), nil
	}, fastapi.Name("read_log"), fastapi.IncludeInSchema(false))
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
	}) (*Session, fastapi.Cleanup, error) {
		s := openSession(in.Trace)
		return s, func(ctx context.Context, err error) error { s.Close(); return nil }, nil
	})
	fastapi.Get(app, "/generate", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		Query string  `query:"query"`
	}) (any, error) {
		in.Trace.Add("handler")
		// generate_stream yields the characters of the query.
		return fastapi.NewStreamingResponse(fastapi.StreamChunks(func(yield func(string) bool) {
			for _, ch := range in.Query {
				in.Trace.Add("chunk:" + string(ch))
				if !yield(string(ch)) {
					return
				}
			}
		}), ""), nil
	}, fastapi.Name("generate"), fastapi.Dependencies(check))
	return app, tr
}

//docs:end streaming-app

func tutorial013() (*fastapi.App, *Tracer) { return streamingApp(fastapi.Dep[GetUser]()) }
func tutorial014() (*fastapi.App, *Tracer) { return streamingApp(fastapi.Dep[GetUserEarlyClose]()) }
