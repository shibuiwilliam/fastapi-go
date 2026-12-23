// Package settings loads typed settings from environment variables and .env
// files (pydantic-settings BaseSettings and Starlette Config equivalent). It is
// the Go counterpart of the "Settings and Environment Variables" page of the
// FastAPI documentation.
//
// A settings type is a struct; Load reads it:
//
//	type Settings struct {
//		AppName      string `default:"Awesome API"`
//		AdminEmail   string                  // required
//		ItemsPerUser int    `default:"50" ge:"1"`
//		SecretKey    settings.Secret         // never printed
//		Origins      []string                // "a, b" or ["a", "b"]
//	}
//
//	s, err := settings.Load[Settings](settings.EnvFile(".env"))
//
// AdminEmail comes from ADMIN_EMAIL (the name is the field name in upper snake
// case, matched without regard to case), with the priority environment, then
// .env, then the default tag. Validation errors are reported all at once in
// pydantic's format as a *schema.ValidationError whose loc is the variable name.
//
// To use the settings in a handler, load them once and share the result, as
// FastAPI's get_settings with lru_cache does:
//
//	var getSettings = sync.OnceValues(func() (Settings, error) {
//		return settings.Load[Settings](settings.EnvFile(".env"))
//	})
//
// and give the function to the application as the provider of Settings (the
// provider is replaced in tests with an override, like
// app.dependency_overrides[get_settings]). A package-level
// settings.Must[Settings]() does the same when failing at start-up with a panic
// is fine.
//
// # Differences from pydantic-settings and Starlette
//
//   - The loc of a validation error starts with the name of the environment
//     variable ("ADMIN_EMAIL"), where pydantic-settings reports the lower-case
//     field name. A settings error is shown to the person who starts the program,
//     and the variable is the thing they have to change.
//   - A field with an explicit env tag is read from exactly the names of the tag;
//     Prefix is not added to them (pydantic-settings: a validation alias).
//     Starlette's Config always adds its env_prefix.
//   - A .env file that does not exist is skipped silently, as in pydantic-settings
//     (Starlette warns). Unknown variables and unknown keys of a .env file are
//     ignored (pydantic-settings forbids some unknown .env keys).
//   - Only Secret fields hide their input in validation errors by default
//     (pydantic always shows input_value); RedactInputs hides all of them.
//
// # The .env syntax
//
// A .env file is read with Starlette's rules (ParseDotenv), which are simpler
// than python-dotenv's, the library pydantic-settings uses. Differences that
// matter when a file is shared with a Python service:
//
//   - there are no inline comments: DEBUG=true # on is the value "true # on";
//   - a quoted value loses its quotes but nothing inside is unescaped ("a\nb"
//     keeps the backslash), and a value is on one line: there are no multi-line
//     values;
//   - there is no ${VAR} expansion;
//   - a line without "=" is skipped (python-dotenv reads it as a key with no
//     value).
//
// An "export " prefix on a key and a UTF-8 byte order mark are accepted, which
// Starlette would keep as part of the key.
//
// Secret keeps a sensitive value out of logs and error messages.
//
// The package depends only on the standard library, package schema and
// internal packages.
package settings
