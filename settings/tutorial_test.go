package settings_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/settings"
)

// Settings is docs_src/settings/app01/config.py (app02 and app03 are the same
// class; app03 adds model_config = SettingsConfigDict(env_file=".env"), which
// is the EnvFile option here).
type Settings struct {
	AppName      string `default:"Awesome API"`
	AdminEmail   string
	ItemsPerUser int `default:"50"`
}

// infoHandler is the /info path operation of the tutorial.
func infoHandler(get func() (Settings, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s, err := get()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"app_name": s.AppName, "admin_email": s.AdminEmail, "items_per_user": s.ItemsPerUser,
		})
	})
}

func getInfo(t *testing.T, h http.Handler) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/info", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var data map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// tutorial001 / app01: the settings come from the environment
// (ADMIN_EMAIL="deadpool@example.com" APP_NAME="ChimichangApp").
func TestTutorialEnvironmentVariables(t *testing.T) {
	t.Parallel()
	env := settings.Environ(map[string]string{"ADMIN_EMAIL": "deadpool@example.com", "APP_NAME": "ChimichangApp"})
	s, err := settings.Load[Settings](env)
	if err != nil {
		t.Fatal(err)
	}
	got := getInfo(t, infoHandler(func() (Settings, error) { return s, nil }))
	want := map[string]any{"app_name": "ChimichangApp", "admin_email": "deadpool@example.com", "items_per_user": float64(50)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("/info = %v, want %v", got, want)
	}

	// "Pydantic will read the environment variables in a case-insensitive way"
	s, err = settings.Load[Settings](settings.Environ(map[string]string{"admin_email": "x@example.com"}))
	if err != nil || s.AdminEmail != "x@example.com" || s.AppName != "Awesome API" {
		t.Fatalf("got %+v, %v", s, err)
	}

	// ADMIN_EMAIL has no default: pydantic raises a ValidationError "Field required".
	_, err = settings.Load[Settings](settings.Environ(map[string]string{}))
	ve, ok := err.(*schema.ValidationError)
	if !ok || len(ve.Errors()) != 1 || ve.Errors()[0].Type != "missing" || ve.Errors()[0].Loc[0] != "ADMIN_EMAIL" {
		t.Fatalf("err = %v", err)
	}
}

// app02: the settings are created in a function that is cached (lru_cache), and
// the test overrides it with Settings(admin_email="testing_admin@example.com").
func TestTutorialSettingsInADependency(t *testing.T) {
	t.Parallel()
	var loads atomic.Int32
	env := settings.Environ(map[string]string{"ADMIN_EMAIL": "deadpool@example.com"})
	getSettings := sync.OnceValues(func() (Settings, error) {
		loads.Add(1)
		return settings.Load[Settings](env)
	})
	h := infoHandler(getSettings)
	for range 3 {
		if got := getInfo(t, h)["admin_email"]; got != "deadpool@example.com" {
			t.Fatalf("admin_email = %v", got)
		}
	}
	if n := loads.Load(); n != 1 {
		t.Fatalf("Load ran %d times, want 1 (lru_cache)", n)
	}

	// test_main.py
	override := func() (Settings, error) {
		return settings.Load[Settings](settings.Environ(nil),
			settings.Init(map[string]string{"admin_email": "testing_admin@example.com"}))
	}
	got := getInfo(t, infoHandler(override))
	want := map[string]any{"app_name": "Awesome API", "admin_email": "testing_admin@example.com", "items_per_user": float64(50)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("/info = %v, want %v", got, want)
	}
}

// app03: the settings are read from a .env file.
func TestTutorialReadingAnEnvFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("ADMIN_EMAIL=\"deadpool@example.com\"\nAPP_NAME=\"ChimichangApp\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load[Settings](settings.EnvFile(path), settings.Environ(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{AppName: "ChimichangApp", AdminEmail: "deadpool@example.com", ItemsPerUser: 50}
	if s != want {
		t.Fatalf("got %+v, want %+v", s, want)
	}

	// An environment variable has priority over the .env file.
	s, err = settings.Load[Settings](settings.EnvFile(path), settings.Environ(map[string]string{"APP_NAME": "FromEnv"}))
	if err != nil || s.AppName != "FromEnv" || s.AdminEmail != "deadpool@example.com" {
		t.Fatalf("got %+v, %v", s, err)
	}
}
