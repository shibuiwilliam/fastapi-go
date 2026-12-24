package settings

import (
	"os"
	"strings"
)

// Option configures Load (pydantic-settings: the model_config of a BaseSettings
// class and the keyword arguments of its constructor).
type Option interface{ apply(*config) }

type optionFunc func(*config)

func (f optionFunc) apply(c *config) { f(c) }

type config struct {
	prefix        string
	files         []string
	environ       map[string]string
	environSet    bool
	init          map[string]string
	caseSensitive bool
	nested        string
	redactAll     bool
	ignoreEmpty   bool
}

// Prefix sets the prefix of the environment variable names derived from the
// field names (pydantic-settings: env_prefix; Starlette: Config(env_prefix=)).
// With Prefix("APP_"), the field AdminEmail is read from APP_ADMIN_EMAIL.
//
// As in pydantic-settings, a field with an explicit env tag (a validation
// alias there) is read from exactly the names of the tag: the prefix is not
// added to them.
func Prefix(p string) Option { return optionFunc(func(c *config) { c.prefix = p }) }

// EnvFile adds .env files to read (pydantic-settings: env_file; Starlette:
// Config(env_file=)). With several files, the later one overrides the earlier
// (pydantic: env_file=(".env", ".env.prod")). A file that does not exist is
// skipped silently, as pydantic-settings does (Starlette warns). The files have
// lower priority than the environment. See ParseDotenv for the syntax.
func EnvFile(paths ...string) Option {
	return optionFunc(func(c *config) { c.files = append(c.files, paths...) })
}

// Environ replaces the process environment as the source of variables (Starlette:
// Config(environ=)). Load never modifies the map. Environ(nil) means an empty
// environment, which is useful to isolate a test from the machine.
func Environ(env map[string]string) Option {
	return optionFunc(func(c *config) { c.environ, c.environSet = env, true })
}

// Init gives values that have priority over the environment and the .env files
// (pydantic-settings: the keyword arguments of the constructor, for example
// Settings(admin_email="testing@example.com") in the tutorial's test). The keys
// are field names in snake_case or the names of the env tag, compared without
// regard to case, and the values are text converted like a variable. The prefix
// is not applied to the keys. Only text values are accepted: a value that is
// not a string (a nested struct, a list) is given as the text a variable would
// hold, for example JSON.
func Init(values map[string]string) Option {
	return optionFunc(func(c *config) {
		if c.init == nil {
			c.init = make(map[string]string, len(values))
		}
		for k, v := range values {
			c.init[strings.ToLower(k)] = v
		}
	})
}

// CaseSensitive makes variable names case sensitive (pydantic-settings:
// case_sensitive=True). The default matches names without regard to case, so
// that app_name, APP_NAME and App_Name are the same variable; when several
// spellings are present the exact name wins, then the smallest one in byte order.
// CaseSensitive(false) is the default; when the option is given twice the last
// one wins.
func CaseSensitive(on bool) Option { return optionFunc(func(c *config) { c.caseSensitive = on }) }

// NestedDelimiter enables the variables of the members of a struct or map field
// (pydantic-settings: env_nested_delimiter). With NestedDelimiter("__") the field
// DB of struct type is filled from DB__HOST and DB__OPTIONS__SSL; a value in JSON
// form in DB itself is merged below them. Without it, such a field can only be
// given as JSON in one variable.
func NestedDelimiter(d string) Option { return optionFunc(func(c *config) { c.nested = d }) }

// IgnoreEmpty treats a variable with an empty value as not set, so that the
// default applies (pydantic-settings: env_ignore_empty=True). IgnoreEmpty(false)
// is the default; when the option is given twice the last one wins.
func IgnoreEmpty(on bool) Option { return optionFunc(func(c *config) { c.ignoreEmpty = on }) }

// RedactInputs replaces the input shown in every validation error with
// "**********". The default already hides the input of the fields of type
// Secret; use this when other fields carry sensitive text too, because a
// validation error is shown by pydantic with the offending input
// (input_value) and is typically logged at start-up. RedactInputs(false) is the
// default; when the option is given twice the last one wins.
func RedactInputs(on bool) Option { return optionFunc(func(c *config) { c.redactAll = on }) }

func newConfig(opts []Option) *config {
	c := &config{}
	for _, o := range opts {
		if o != nil {
			o.apply(c)
		}
	}
	return c
}

// processEnviron returns the variables of the process.
func processEnviron() map[string]string {
	kvs := os.Environ()
	m := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}
