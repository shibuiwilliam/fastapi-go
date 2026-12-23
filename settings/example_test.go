package settings_test

import (
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/settings"
)

type exampleSettings struct {
	AppName      string `default:"Awesome API"`
	AdminEmail   string
	ItemsPerUser int `default:"50" ge:"1"`
	Debug        bool
	Origins      []string        `default:""`
	SecretKey    settings.Secret `default:""`
}

func ExampleLoad() {
	s, err := settings.Load[exampleSettings](settings.Environ(map[string]string{
		"ADMIN_EMAIL": "deadpool@example.com",
		"DEBUG":       "yes",
		"ORIGINS":     "https://a.example, https://b.example",
		"SECRET_KEY":  "s3cret",
	}))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(s.AppName, s.AdminEmail, s.ItemsPerUser, s.Debug, s.Origins)
	fmt.Println(s.SecretKey, s.SecretKey.Reveal())
	// Output:
	// Awesome API deadpool@example.com 50 true [https://a.example https://b.example]
	// ********** s3cret
}

func ExampleLoad_errors() {
	_, err := settings.Load[exampleSettings](settings.Environ(map[string]string{"ITEMS_PER_USER": "0"}))
	fmt.Println(err)
	// Output:
	// 3 validation errors
	// ADMIN_EMAIL
	//   Field required [type=missing, input_value={}, input_type=dict]
	//     For further information visit https://errors.pydantic.dev/2.14/v/missing
	// ITEMS_PER_USER
	//   Input should be greater than or equal to 1 [type=greater_than_equal, input_value='0', input_type=str]
	//     For further information visit https://errors.pydantic.dev/2.14/v/greater_than_equal
	// DEBUG
	//   Field required [type=missing, input_value={}, input_type=dict]
	//     For further information visit https://errors.pydantic.dev/2.14/v/missing
}

// A settings struct can be logged: Secret hides its value.
func ExampleSecret() {
	s := exampleSettings{SecretKey: settings.NewSecret("s3cret")}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	logger.Info("settings", "key", s.SecretKey)
	fmt.Printf("%v\n", s.SecretKey)
	// Output:
	// level=INFO msg=settings key=**********
	// **********
}

// Load once and share the result, as FastAPI's get_settings with lru_cache
// does; in a test, call settings.Load with its own options instead.
func ExampleMust() {
	var getSettings = sync.OnceValue(func() exampleSettings {
		return settings.Must[exampleSettings](settings.Environ(map[string]string{
			"ADMIN_EMAIL": "a@example.com", "DEBUG": "0",
		}))
	})
	fmt.Println(getSettings().AdminEmail)
	// Output:
	// a@example.com
}
