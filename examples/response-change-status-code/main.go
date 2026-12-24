// Command response-change-status-code ports the FastAPI tutorial page "Response -
// Change Status Code" (docs/en/docs/advanced/response-change-status-code.md,
// docs_src/response_change_status_code/tutorial001.py).
//
// The StatusCode of the injected *Response, when it is not 0, replaces the status of
// the route (here 200). It is not applied to a Responder that the handler returns.
//
//	go run ./examples/response-change-status-code
package main

import (
	"context"
	"net/http"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001 is
//
//	tasks = {"foo": "Listen to the Bar Fighters"}
//
//	@app.put("/get-or-create-task/{task_id}", status_code=200)
//	def get_or_create_task(task_id: str, response: Response): ...
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	var mu sync.Mutex
	tasks := map[string]string{"foo": "Listen to the Bar Fighters"}
	app := fastapi.New()
	fastapi.Put(app, "/get-or-create-task/{task_id}", func(ctx context.Context, in struct {
		TaskID   string `path:"task_id"`
		Response *fastapi.Response
	}) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if _, ok := tasks[in.TaskID]; !ok {
			tasks[in.TaskID] = "This didn't exist before"
			in.Response.StatusCode = http.StatusCreated
		}
		return tasks[in.TaskID], nil
	}, fastapi.Name("get_or_create_task"), fastapi.Status(http.StatusOK))
	return app
}

//docs:end tutorial001

var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
