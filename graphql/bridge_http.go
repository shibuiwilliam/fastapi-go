package graphql

import (
	"context"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// httpOp is one operation of an HTTP request whose dependency session is started
// (docs/design/graphql.md 8.6.4). A batch starts the sessions of all its operations
// one after the other on the request's goroutine, then runs the operations in
// parallel: starting a session reads the request's lazily built caches, which are
// not safe for concurrent use.
type httpOp struct {
	eng  *exec.Engine
	ctx  context.Context
	sess *operationSession
	once sync.Once
}

// openHTTP starts the session of one operation of the request conn (the connection
// of a route that has the bridge attached). The caller must end it with finish or run.
func (b *bridge) openHTTP(ctx context.Context, conn fastapi.HTTPConnection) (*httpOp, error) {
	eng, err := b.engine()
	if err != nil {
		return nil, err
	}
	ctx, sess, err := b.begin(ctx, conn, false)
	if err != nil {
		return nil, err
	}
	return &httpOp{eng: eng, ctx: ctx, sess: sess}, nil
}

// run executes the request in the session and ends the session. Like Execute it raises
// http.ErrAbortHandler again.
func (o *httpOp) run(req exec.Request) *exec.Response {
	defer o.finish()
	return o.eng.Execute(o.ctx, req)
}

// finish ends the session (the cleanups run as the route's own). It is idempotent.
func (o *httpOp) finish() { o.once.Do(func() { _ = o.sess.Finish(nil) }) }
