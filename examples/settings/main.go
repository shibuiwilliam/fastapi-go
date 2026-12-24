// Command settings ports the FastAPI tutorial page "Settings and Environment Variables"
// (docs/en/docs/advanced/settings.md, docs_src/settings/tutorial001.py and the packages
// app01, app02, app03). The golden files compare each app with the real FastAPI
// (compat/cases/settings/NNN, see main_test.go).
//
// pydantic-settings' BaseSettings is the settings package: a struct, loaded from the
// environment (and a .env file) with settings.Load. The settings are loaded when the app
// is built (app01 and tutorial001 read them at import in Python; app02 and app03 read
// them once, lazily, through the get_settings dependency with lru_cache: here a provider
// that shares one loaded value).
//
//	ADMIN_EMAIL=deadpool@example.com go run ./examples/settings
package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/settings"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Settings is
//
//	class Settings(BaseSettings):
//	    app_name: str = "Awesome API"
//	    admin_email: str
//	    items_per_user: int = 50
//
//docs:start settings-type
type Settings struct {
	AppName      string `default:"Awesome API"`
	AdminEmail   string
	ItemsPerUser int `default:"50"`
}

//docs:end settings-type

type info struct {
	AppName      string `json:"app_name"`
	AdminEmail   string `json:"admin_email"`
	ItemsPerUser int    `json:"items_per_user"`
}

func (s Settings) info() info { return info(s) } // the same members, with the names of the JSON

// environ is os.Environ as a map.
func environ() map[string]string {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				env[kv[:i]] = kv[i+1:]
				break
			}
		}
	}
	return env
}

// tutorial001 and app01: the settings object is created when the app is built (at import in Python)
// and the endpoint reads it.
//
//docs:start tutorial001
func tutorial001(opts ...settings.Option) *fastapi.App {
	s := settings.Must[Settings](opts...)
	app := fastapi.New()
	fastapi.Get(app, "/info", func(ctx context.Context, _ struct{}) (any, error) {
		return s.info(), nil
	}, fastapi.Name("info"))
	return app
}

//docs:end tutorial001

// app02 and app03: get_settings is cached (lru_cache) and used as a dependency. The
// provider loads the settings the first time a request needs them. app03 reads a .env file.
//
//docs:start app02
func app02(opts ...settings.Option) *fastapi.App {
	getSettings := sync.OnceValues(func() (Settings, error) { return settings.Load[Settings](opts...) })
	app := fastapi.New()
	fastapi.Provide(app, func(ctx context.Context, _ struct{}) (Settings, error) { return getSettings() })
	fastapi.Get(app, "/info", func(ctx context.Context, in struct {
		Settings Settings `depends:""`
	}) (any, error) {
		return in.Settings.info(), nil
	}, fastapi.Name("info"))
	return app
}

//docs:end app02

// main reads the real environment; ADMIN_EMAIL is required.
//
//docs:start main
func main() {
	if _, ok := environ()["ADMIN_EMAIL"]; !ok {
		fmt.Fprintln(os.Stderr, "ADMIN_EMAIL is required")
		os.Exit(2)
	}
	uvicorn.Main(app02(settings.Environ(environ()), settings.EnvFile(".env")))
}

//docs:end main
