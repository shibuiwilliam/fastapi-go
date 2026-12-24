// Command configure-swagger-ui ports the how-to page "Configure Swagger UI"
// (docs/en/docs/how-to/configure-swagger-ui.md, docs_src/configure_swagger_ui/tutorial001..003.py).
//
// The three Python files differ only in swagger_ui_parameters, so the three apps differ
// only in the SwaggerUIParameters option:
//
//	go run ./examples/configure-swagger-ui --tutorial 002 --port 8000
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// readUser is
//
//	@app.get("/users/{username}")
//	async def read_user(username: str):
//	    return {"message": f"Hello {username}"}
//
//docs:start user
func readUser(ctx context.Context, in struct {
	Username string `path:"username"`
}) (any, error) {
	return map[string]string{"message": "Hello " + in.Username}, nil
}

//docs:end user

//docs:start app
func newApp(params map[string]any) *fastapi.App {
	app := fastapi.New(fastapi.SwaggerUIParameters(params))
	fastapi.Get(app, "/users/{username}", readUser) // name "read_user"
	return app
}

//docs:end app

// tutorial001 turns the syntax highlighting off:
//
//	app = FastAPI(swagger_ui_parameters={"syntaxHighlight": False})
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	return newApp(map[string]any{"syntaxHighlight": false})
}

//docs:end tutorial001

// tutorial002 changes the theme of the syntax highlighting:
//
//	app = FastAPI(swagger_ui_parameters={"syntaxHighlight": {"theme": "obsidian"}})
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	return newApp(map[string]any{"syntaxHighlight": map[string]any{"theme": "obsidian"}})
}

//docs:end tutorial002

// tutorial003 overrides one of the defaults (which are in fastapi.SwaggerUIDefaultParameters):
//
//	app = FastAPI(swagger_ui_parameters={"deepLinking": False})
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	return newApp(map[string]any{"deepLinking": false})
}

//docs:end tutorial003

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002, "003": tutorial003}

// selectTutorial removes --tutorial NAME (or --tutorial=NAME) from args and returns NAME,
// "001" when it is not given. The rest of the arguments are uvicorn's.
func selectTutorial(args []string) (name string, rest []string) {
	name = "001"
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--tutorial" && i+1 < len(args):
			name = args[i+1]
			i++
		case strings.HasPrefix(a, "--tutorial="):
			name = strings.TrimPrefix(a, "--tutorial=")
		default:
			rest = append(rest, a)
		}
	}
	return name, rest
}

func main() {
	name, rest := selectTutorial(os.Args[1:])
	build, ok := tutorials[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown --tutorial %q (001 to 003)\n", name)
		os.Exit(2)
	}
	os.Args = append(os.Args[:1], rest...)
	uvicorn.Main(build())
}
