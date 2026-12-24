// Command modeapp is the program that the tests of "fastapi-go run" and "dev" start to see
// the mode it was started in: GET /mode reports the debug mode of the app and the
// environment that the CLI gave it. It lives under testdata so that no pattern builds it.
package main

import (
	"context"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Mode is what GET /mode answers.
type Mode struct {
	Debug       bool   `json:"debug"`
	Env         string `json:"env"`
	DebugEnv    string `json:"debug_env"`
	ExportMark  string `json:"export_marker"`
	DebugEnvSet bool   `json:"debug_env_set"`
}

func main() {
	app := fastapi.New(fastapi.Title("Mode App"))
	fastapi.Get(app, "/mode", func(_ context.Context, _ struct{}) (Mode, error) {
		return mode(app), nil
	}, fastapi.Name("mode"))
	uvicorn.Main(app)
}

func mode(app *fastapi.App) Mode {
	_, set := os.LookupEnv("FASTAPI_GO_DEBUG")
	return Mode{
		Debug:       app.Debug(),
		Env:         os.Getenv("FASTAPI_ENV"),
		DebugEnv:    os.Getenv("FASTAPI_GO_DEBUG"),
		ExportMark:  os.Getenv("FASTAPI_GO_EXPORT"),
		DebugEnvSet: set,
	}
}
