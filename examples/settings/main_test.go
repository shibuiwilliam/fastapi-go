package main

import (
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/settings"
)

// TestGolden replays compat/cases/settings/* against the real FastAPI's answers. Each
// case names the environment (or the .env file) that the Python app was started with.
func TestGolden(t *testing.T) {
	t.Parallel()
	env := func(kv ...string) settings.Option {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return settings.Environ(m)
	}
	dotenv := "../../compat/cases/settings/app03/fixtures/.env"
	tutorials := map[string]func() *fastapi.App{
		"001": func() *fastapi.App {
			return tutorial001(env("ADMIN_EMAIL", "admin@example.com", "APP_NAME", "ChimichangApp", "ITEMS_PER_USER", "7"))
		},
		"app01": func() *fastapi.App { return tutorial001(env("ADMIN_EMAIL", "admin@example.com")) },
		"app02": func() *fastapi.App {
			return app02(env("ADMIN_EMAIL", "admin@example.com", "APP_NAME", "ChimichangApp", "ITEMS_PER_USER", "7"))
		},
		"app02-non-an": func() *fastapi.App {
			return app02(env("ADMIN_EMAIL", "admin@example.com", "APP_NAME", "ChimichangApp", "ITEMS_PER_USER", "7"))
		},
		"app03":        func() *fastapi.App { return app02(env(), settings.EnvFile(dotenv)) },
		"app03-non-an": func() *fastapi.App { return app02(env(), settings.EnvFile(dotenv)) },
	}
	golden.RunPage(t, "../../compat", "settings", tutorials, nil)
}
