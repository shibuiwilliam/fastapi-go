# Settings and Environment Variables

An app often needs settings that change between environments: an admin email, a database address, a secret key. You should not write them in the source code. The `settings` package reads them from environment variables and from a `.env` file, checks them with the same rules as the rest of your input, and gives you a typed struct.

## Declare the settings { #declare-the-settings }

A settings type is a struct. Its fields are validated like the members of a model: the `default` tag gives a default, a field without one is required, and the constraint tags such as `ge` and `pattern` work:

{* examples/settings/main.go region[settings-type] *}

The name of the environment variable is the field name in upper snake case, so `AdminEmail` reads `ADMIN_EMAIL`, and the match ignores case. `AppName` is optional, because it has a default. `AdminEmail` has none, so it is required.

Read them with `settings.Load[Settings]()`, which returns the settings and an error. `Load` returns every problem at once, as a `*schema.ValidationError` in the same format as a `422` response. The `loc` starts with the name of the variable, because the person who starts the program has to change that variable. A missing required field has the type `missing` and the message `Field required`.

When failing at startup with a panic is fine, use `settings.Must[Settings]()`, which does the same and panics on an error. The first app of the example does that:

{* examples/settings/main.go region[tutorial001] hl[2] *}

## Where the values come from { #where-the-values-come-from }

For each field, `Load` takes the first value it finds in these places, in this order:

1. The values that you give with `settings.Init(map[string]string{...})`, which are the arguments of the constructor in pydantic-settings.
2. The environment. By default this is the process environment. `settings.Environ(map)` replaces it with a map, which isolates a test from the machine.
3. The `.env` files that you list with `settings.EnvFile(paths...)`. When you list several files, the later ones win.
4. The `default` tag.

The example passes the process environment as a map with `settings.Environ`, so that its tests can give another one. `settings.IgnoreEmpty(true)` treats an empty variable as not set. `Prefix` adds a prefix to every name, `settings.CaseSensitive(true)` turns off the case-insensitive match, and the tag `env:"NAME"` gives the exact variable names of one field.

Values are converted with the same lax rules as query strings, so `"true"`, `"1"`, `"yes"`, and `"on"` are all true, and a `time.Duration` reads `PT1M30S`. A slice takes a JSON array (`[1, 2]`) or comma-separated items (`a, b, 'c d'`).

## Use the settings in the app { #use-the-settings-in-the-app }

You have two ways to give the settings to the handlers.

### As a value, read at startup { #as-a-value-read-at-startup }

The first app of the example, shown above, creates the settings when it is built, and the handler reads the variable. This is the simplest way, and the value is a plain variable that the handler shares.

### As a dependency { #as-a-dependency }

The second way makes the settings a dependency. A handler asks for the `Settings` type, and a test can replace it with an override. See [Testing dependencies](testing-dependencies.md).

You load the settings once and share the result. `sync.OnceValues` does that, as `lru_cache` does for `get_settings` in Python. Without it, every request would read the environment and the file again:

{* examples/settings/main.go region[app02] hl[2,4,6] *}

The first request loads the settings. A later request gets the same value. If the settings are invalid, the dependency returns the error, and the request fails with a `500`. For a required setting, prefer to fail at startup, so load once when the app is built and fail the start.

Run the example from the root of the repository. The setting `ADMIN_EMAIL` is required, so the program refuses to start without it:

{* examples/settings/main.go region[main] *}

```sh
ADMIN_EMAIL=deadpool@example.com go run ./examples/settings
```

Open `http://127.0.0.1:8000/info`. With the environment of the tests, the answer is:

{* compat/testdata/golden/settings/app02/responses.json case[info] *}

## A `.env` file { #a-env-file }

A file named `.env` is a convenient place for the settings of a development machine. Each line is `NAME=value`:

```text
ADMIN_EMAIL="deadpool@example.com"
APP_NAME="ChimichangApp"
```

Tell `Load` about it with `settings.EnvFile(".env")`, as the example's `main` does. The environment wins over the file, so a variable that you set in the shell or in the deployment overrides the file. A file that does not exist is skipped without an error.

The relative path of `.env` is relative to the directory that you start the program from, so the app reads another file if you start it from another directory. Use an absolute path for a deployed app.

The `.env` syntax follows Starlette's rules, which are simpler than those of python-dotenv. Keep these differences in mind when you share a file with a Python service:

- There are no inline comments: `DEBUG=true # on` is the value `true # on`.
- A quoted value loses its quotes, and nothing inside is unescaped. A value stays on one line.
- There is no `${VAR}` expansion.
- A line without `=` is skipped.

/// danger | Do not commit `.env`
A `.env` file usually holds secrets. Add it to `.gitignore`, and do not copy it into a container image. In production, give the values as real environment variables or through your platform's secret store.
///

## Keep secrets out of logs { #keep-secrets-out-of-logs }

Give a secret field the type `settings.Secret`, for example `SecretKey settings.Secret`. It never shows its value by accident: `fmt`, `slog`, and `encoding/json` all print `**********`, so logging the whole settings struct is safe. You read the value on purpose with `Reveal()`.

Because a `Secret` prints the mask in JSON, it does not survive a round trip through JSON. Do not use it in a type that you serialize with its value.

Only `Secret` fields hide their input when a validation error is reported. To hide the input of every field, pass `settings.RedactInputs(true)`. A missing required field never shows the environment.

## Settings and tests { #settings-and-tests }

Because `settings.Environ` takes a map, a test can pass the variables it needs and does not have to change the real environment. To replace the settings of an app that provides them as a dependency, use `fastapi.Override`. See [Testing dependencies](testing-dependencies.md).

## Recap { #recap }

- A settings type is a struct, and `settings.Load[T]()` reads it from the environment and `.env` files, with defaults and validation.
- Share the loaded value with `sync.OnceValues` or load it once at startup.
- The environment beats `.env`, which beats the default.
- Use `settings.Secret` for secrets, and keep `.env` out of version control.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A struct and `Load`, not `BaseSettings`.** pydantic-settings reads a `BaseSettings` subclass when it is instantiated. FastAPI Go has `settings.Load[T]()` and `settings.Must[T]()`, with the tags of the rest of the framework.
* **The `loc` of an error is the variable name.** pydantic-settings reports the lower-case field name (`admin_email`). FastAPI Go reports `ADMIN_EMAIL`, because that is what the operator has to change.
* **An explicit `env` tag is exact.** A field with `env:"NAME"` reads exactly those names, and the `Prefix` is not added to them. pydantic-settings treats this as a validation alias.
* **The `.env` dialect is Starlette's.** python-dotenv has inline comments, escapes, multi-line values, and `${VAR}` expansion. `settings.ParseDotenv` does not. An `export ` prefix and a UTF-8 byte order mark are accepted.
* **Unknown names are ignored.** Unknown variables and unknown keys of a `.env` file are ignored, and a missing `.env` file is skipped silently (Starlette's `Config` warns).
* **Inputs are shown only for secrets.** pydantic shows the input of every error. Only `Secret` fields hide it by default here, and `RedactInputs` hides all of them.
* **No `lru_cache`.** Use `sync.OnceValues` for a cached loader.

See also: [Intentional differences](../compatibility/differences.md).
