package settings

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

func writeEnv(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func validation(t *testing.T, err error) []schema.ErrorDetail {
	t.Helper()
	var ve *schema.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error is %T (%v), want *schema.ValidationError", err, err)
	}
	return ve.Errors()
}

// The settings of Starlette's test_config translated to a struct.
type starletteConfig struct {
	Debug           bool
	DatabaseURL     url.URL `env:"DATABASE_URL"`
	RequestTimeout  int     `default:"10"`
	RequestHostname string
	MailHostname    *string
	SecretKey       Secret
	UnsetSecret     *Secret
	EmptySecret     Secret `default:""`
	BoolAsInt       bool
}

func TestLoadStarletteConfig(t *testing.T) {
	t.Parallel()
	path := writeEnv(t, "# Do not commit to source control\n"+
		"DATABASE_URL=postgres://user:pass@localhost/dbname\nREQUEST_HOSTNAME=example.com\n"+
		"SECRET_KEY=12345\nBOOL_AS_INT=0\n\n\n")
	cfg, err := Load[starletteConfig](EnvFile(path), Environ(map[string]string{"DEBUG": "true"}))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Debug || cfg.BoolAsInt {
		t.Errorf("Debug=%v BoolAsInt=%v", cfg.Debug, cfg.BoolAsInt)
	}
	if cfg.DatabaseURL.Path != "/dbname" || cfg.DatabaseURL.User.Username() != "user" {
		t.Errorf("DatabaseURL = %v", cfg.DatabaseURL)
	}
	if pw, _ := cfg.DatabaseURL.User.Password(); pw != "pass" {
		t.Errorf("password = %q", pw)
	}
	if cfg.RequestTimeout != 10 || cfg.RequestHostname != "example.com" || cfg.MailHostname != nil {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.SecretKey.String() != masked || cfg.SecretKey.Reveal() != "12345" || cfg.SecretKey.IsEmpty() {
		t.Errorf("SecretKey = %q / %q", cfg.SecretKey.String(), cfg.SecretKey.Reveal())
	}
	if cfg.UnsetSecret != nil || !cfg.EmptySecret.IsEmpty() {
		t.Errorf("UnsetSecret=%v EmptySecret=%v", cfg.UnsetSecret, cfg.EmptySecret)
	}
}

func TestLoadBoolCasts(t *testing.T) {
	t.Parallel()
	type S struct{ Flag bool }
	// pydantic's lax bool (a superset of Starlette's true / 1 / false / 0).
	for in, want := range map[string]bool{
		"true": true, "True": true, "TRUE": true, "1": true, "yes": true, "on": true, "t": true, "y": true,
		"false": false, "False": false, "0": false, "no": false, "off": false, "f": false, "n": false,
	} {
		s, err := Load[S](Environ(map[string]string{"FLAG": in}))
		if err != nil || s.Flag != want {
			t.Errorf("FLAG=%q: got %v, %v; want %v", in, s.Flag, err, want)
		}
	}
	for _, in := range []string{"2", "", "maybe", " true"} {
		_, err := Load[S](Environ(map[string]string{"FLAG": in}))
		errs := validation(t, err)
		if len(errs) != 1 || errs[0].Type != "bool_parsing" || !reflect.DeepEqual(errs[0].Loc, schema.Loc{"FLAG"}) ||
			errs[0].Msg != "Input should be a valid boolean, unable to interpret input" || errs[0].Input != in {
			t.Errorf("FLAG=%q: errors = %+v", in, errs)
		}
	}
}

func TestLoadIntError(t *testing.T) {
	t.Parallel()
	type S struct {
		RequestTimeout int `default:"10"`
	}
	_, err := Load[S](Environ(map[string]string{"REQUEST_TIMEOUT": "abc"}))
	errs := validation(t, err)
	want := schema.ErrorDetail{
		Type: "int_parsing", Loc: schema.Loc{"REQUEST_TIMEOUT"},
		Msg: "Input should be a valid integer, unable to parse string as an integer", Input: "abc",
	}
	if len(errs) != 1 || !reflect.DeepEqual(errs[0], want) {
		t.Fatalf("errors = %+v, want [%+v]", errs, want)
	}
}

func TestLoadMissingRequired(t *testing.T) {
	t.Parallel()
	type S struct {
		AdminEmail string
		DBPassword Secret
		Other      int `default:"1"`
	}
	_, err := Load[S](Environ(map[string]string{"SECRET_IN_ENV": "x"}))
	errs := validation(t, err)
	if len(errs) != 2 {
		t.Fatalf("errors = %+v", errs)
	}
	for i, name := range []string{"ADMIN_EMAIL", "DB_PASSWORD"} {
		e := errs[i]
		if e.Type != "missing" || e.Msg != "Field required" || !reflect.DeepEqual(e.Loc, schema.Loc{name}) {
			t.Errorf("errors[%d] = %+v", i, e)
		}
		// A missing error carries an empty dict, not the sources (pydantic shows the whole input dict).
		if m, ok := e.Input.(map[string]any); !ok || len(m) != 0 {
			t.Errorf("errors[%d].Input = %#v, want an empty map", i, e.Input)
		}
	}
	if msg := err.Error(); !strings.HasPrefix(msg, "2 validation errors\nADMIN_EMAIL\n  Field required [type=missing") {
		t.Errorf("Error() = %q", msg)
	}
}

func TestLoadAggregatesAllErrorsInDeclarationOrder(t *testing.T) {
	t.Parallel()
	type S struct {
		A int
		B bool
		C string
		D float64 `default:"1.5"`
	}
	_, err := Load[S](Environ(map[string]string{"A": "x", "B": "z", "D": "q"}))
	errs := validation(t, err)
	var got []string
	for _, e := range errs {
		got = append(got, e.Loc[0].(string)+":"+e.Type)
	}
	want := []string{"A:int_parsing", "B:bool_parsing", "C:missing", "D:float_parsing"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("errors = %v, want %v", got, want)
	}
}

func TestLoadPriority(t *testing.T) {
	t.Parallel()
	type S struct {
		A string
		B string
		C string
		D string `default:"d-default"`
	}
	f1 := writeEnv(t, "A=file1-a\nB=file1-b\nC=file1-c\n")
	f2 := writeEnv(t, "B=file2-b\nC=file2-c\n")
	env := map[string]string{"C": "env-c"}

	s, err := Load[S](EnvFile(f1, f2), Environ(env))
	if err != nil {
		t.Fatal(err)
	}
	// environment > later .env > earlier .env > default
	if s != (S{A: "file1-a", B: "file2-b", C: "env-c", D: "d-default"}) {
		t.Fatalf("got %+v", s)
	}

	// init values beat the environment
	s, err = Load[S](EnvFile(f1, f2), Environ(env), Init(map[string]string{"c": "init-c", "A": "init-a"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.A != "init-a" || s.C != "init-c" || s.B != "file2-b" {
		t.Fatalf("got %+v", s)
	}
}

func TestLoadMissingEnvFileIsIgnored(t *testing.T) {
	t.Parallel()
	type S struct {
		A string `default:"x"`
	}
	s, err := Load[S](EnvFile(filepath.Join(t.TempDir(), "nope.env")), Environ(nil))
	if err != nil || s.A != "x" {
		t.Fatalf("got %+v, %v", s, err)
	}
	// a directory is not a file either
	s, err = Load[S](EnvFile(t.TempDir()), Environ(nil))
	if err != nil || s.A != "x" {
		t.Fatalf("directory: got %+v, %v", s, err)
	}
}

func TestLoadUnreadableEnvFileIsAnError(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	p := writeEnv(t, "A=1\n")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	type S struct{ A string }
	_, err := Load[S](EnvFile(p), Environ(nil))
	var ve *schema.ValidationError
	if err == nil || errors.As(err, &ve) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadPrefix(t *testing.T) {
	t.Parallel()
	type S struct {
		Debug string
		Env   string `default:"none"`
	}
	env := map[string]string{"APP_DEBUG": "value", "ENV": "dev", "DEBUG": "wrong"}
	s, err := Load[S](Prefix("APP_"), Environ(env))
	if err != nil || s.Debug != "value" || s.Env != "none" {
		t.Fatalf("got %+v, %v", s, err)
	}
	_, err = Load[S](Prefix("OTHER_"), Environ(env))
	errs := validation(t, err)
	if len(errs) != 1 || !reflect.DeepEqual(errs[0].Loc, schema.Loc{"OTHER_DEBUG"}) {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadEnvTagIgnoresPrefix(t *testing.T) {
	t.Parallel()
	// pydantic-settings: a field with an alias (validation_alias) is not prefixed.
	type S struct {
		Token  string `env:"AUTH_TOKEN"`
		Choice string `env:"PRIMARY,SECONDARY"`
		Skip   string `env:"-" default:"skipped"`
	}
	s, err := Load[S](Prefix("APP_"), Environ(map[string]string{
		"AUTH_TOKEN": "t", "APP_AUTH_TOKEN": "no", "SECONDARY": "s2", "SKIP": "no", "APP_SKIP": "no",
	}))
	if err != nil || s.Token != "t" || s.Choice != "s2" || s.Skip != "skipped" {
		t.Fatalf("got %+v, %v", s, err)
	}
	s, err = Load[S](Environ(map[string]string{"AUTH_TOKEN": "t", "PRIMARY": "p", "SECONDARY": "s"}))
	if err != nil || s.Choice != "p" {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestLoadCaseSensitivity(t *testing.T) {
	t.Parallel()
	type S struct{ AppName string }
	for _, key := range []string{"APP_NAME", "app_name", "App_Name"} {
		s, err := Load[S](Environ(map[string]string{key: "v"}))
		if err != nil || s.AppName != "v" {
			t.Errorf("%s: got %+v, %v", key, s, err)
		}
	}
	if _, err := Load[S](CaseSensitive(true), Environ(map[string]string{"app_name": "v"})); err == nil {
		t.Error("CaseSensitive: lower-case name must not match")
	}
	if s, err := Load[S](CaseSensitive(true), Environ(map[string]string{"APP_NAME": "v"})); err != nil || s.AppName != "v" {
		t.Errorf("CaseSensitive: got %+v, %v", s, err)
	}
	// the exact name wins over a differently cased one
	s, err := Load[S](Environ(map[string]string{"app_name": "lower", "APP_NAME": "upper"}))
	if err != nil || s.AppName != "upper" {
		t.Errorf("exact: got %+v, %v", s, err)
	}
}

func TestLoadIgnoreEmpty(t *testing.T) {
	t.Parallel()
	type S struct {
		A string `default:"dflt"`
	}
	s, _ := Load[S](Environ(map[string]string{"A": ""}))
	if s.A != "" {
		t.Errorf("empty value is a value: %+v", s)
	}
	s, _ = Load[S](IgnoreEmpty(true), Environ(map[string]string{"A": ""}))
	if s.A != "dflt" {
		t.Errorf("IgnoreEmpty: %+v", s)
	}
}

func TestLoadTypes(t *testing.T) {
	t.Parallel()
	type Level string
	type S struct {
		Port     uint16
		Ratio    float64
		Timeout  time.Duration
		Origins  []string
		Ports    []int
		Pair     [2]int
		Ptr      *int
		Name     *string
		Labels   map[string]string
		Started  time.Time
		Optional schema.Opt[int]
	}
	s, err := Load[S](Environ(map[string]string{
		"PORT": "8000", "RATIO": "0.5", "TIMEOUT": "PT1M30S",
		"ORIGINS": "https://a.example, https://b.example ,'c'",
		"PORTS":   "[1, 2, 3]", "PAIR": "7,8", "PTR": "5",
		"LABELS": `{"a":"b","n":"1"}`, "STARTED": "2024-01-02T03:04:05Z", "OPTIONAL": "9",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if s.Port != 8000 || s.Ratio != 0.5 || s.Timeout != 90*time.Second {
		t.Errorf("scalars: %+v", s)
	}
	if !reflect.DeepEqual(s.Origins, []string{"https://a.example", "https://b.example", "c"}) {
		t.Errorf("Origins = %q", s.Origins)
	}
	if !reflect.DeepEqual(s.Ports, []int{1, 2, 3}) || s.Pair != [2]int{7, 8} || s.Ptr == nil || *s.Ptr != 5 || s.Name != nil {
		t.Errorf("composites: %+v", s)
	}
	if !reflect.DeepEqual(s.Labels, map[string]string{"a": "b", "n": "1"}) {
		t.Errorf("Labels = %v", s.Labels)
	}
	if !s.Started.Equal(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("Started = %v", s.Started)
	}
	if v, ok := s.Optional.Get(); !ok || v != 9 {
		t.Errorf("Optional = %+v", s.Optional)
	}
}

func TestLoadSliceErrors(t *testing.T) {
	t.Parallel()
	type S struct{ Ports []int }
	_, err := Load[S](Environ(map[string]string{"PORTS": "1,x,3,y"}))
	errs := validation(t, err)
	if len(errs) != 2 || !reflect.DeepEqual(errs[0].Loc, schema.Loc{"PORTS", 1}) || !reflect.DeepEqual(errs[1].Loc, schema.Loc{"PORTS", 3}) ||
		errs[0].Type != "int_parsing" || errs[0].Input != "x" {
		t.Fatalf("errors = %+v", errs)
	}
	s, err := Load[S](Environ(map[string]string{"PORTS": ""}))
	if err != nil || len(s.Ports) != 0 {
		t.Fatalf("empty list: %+v, %v", s, err)
	}
}

func TestLoadConstraints(t *testing.T) {
	t.Parallel()
	type S struct {
		Port    int      `ge:"1" le:"65535"`
		Ratio   float64  `gt:"0" lt:"1"`
		Even    int      `multiple_of:"2" default:"2"`
		Name    string   `min_length:"2" max_length:"4" default:"abc"`
		Code    string   `pattern:"^[A-Z]{3}$" default:"ABC"`
		Mode    string   `enum:"dev,prod" default:"dev"`
		Origins []string `min_length:"1" max_length:"2" default:"a"`
	}
	base := map[string]string{"PORT": "80", "RATIO": "0.5"}
	if _, err := Load[S](Environ(base)); err != nil {
		t.Fatal(err)
	}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		env     map[string]string
		loc     string
		typ     string
		msg     string
		wantCtx map[string]any
	}{
		{with("PORT", "0"), "PORT", "greater_than_equal", "Input should be greater than or equal to 1", map[string]any{"ge": int64(1)}},
		{with("PORT", "70000"), "PORT", "less_than_equal", "Input should be less than or equal to 65535", map[string]any{"le": int64(65535)}},
		{with("RATIO", "1"), "RATIO", "less_than", "Input should be less than 1", map[string]any{"lt": float64(1)}},
		{with("RATIO", "0"), "RATIO", "greater_than", "Input should be greater than 0", map[string]any{"gt": float64(0)}},
		{with("EVEN", "3"), "EVEN", "multiple_of", "Input should be a multiple of 2", map[string]any{"multiple_of": int64(2)}},
		{with("NAME", "a"), "NAME", "string_too_short", "String should have at least 2 characters", map[string]any{"min_length": 2}},
		{with("NAME", "abcde"), "NAME", "string_too_long", "String should have at most 4 characters", map[string]any{"max_length": 4}},
		{with("NAME", "ééééé"), "NAME", "string_too_long", "String should have at most 4 characters", map[string]any{"max_length": 4}},
		{with("CODE", "abc"), "CODE", "string_pattern_mismatch", "String should match pattern '^[A-Z]{3}$'", map[string]any{"pattern": "^[A-Z]{3}$"}},
		{with("MODE", "test"), "MODE", "literal_error", "Input should be 'dev' or 'prod'", map[string]any{"expected": "'dev' or 'prod'"}},
		{with("ORIGINS", "a,b,c"), "ORIGINS", "too_long", "List should have at most 2 items after validation, not 3", map[string]any{"field_type": "List", "max_length": 2, "actual_length": 3}},
		{with("ORIGINS", ""), "ORIGINS", "too_short", "List should have at least 1 item after validation, not 0", map[string]any{"field_type": "List", "min_length": 1, "actual_length": 0}},
	}
	for _, tt := range tests {
		_, err := Load[S](Environ(tt.env))
		errs := validation(t, err)
		if len(errs) != 1 {
			t.Errorf("%s: errors = %+v", tt.loc, errs)
			continue
		}
		e := errs[0]
		if e.Type != tt.typ || e.Msg != tt.msg || !reflect.DeepEqual(e.Loc, schema.Loc{tt.loc}) || !reflect.DeepEqual(e.Ctx, tt.wantCtx) {
			t.Errorf("%s: got %+v, want type %s msg %q ctx %v", tt.loc, e, tt.typ, tt.msg, tt.wantCtx)
		}
	}
}

func TestLoadDefaultsAreNotValidated(t *testing.T) {
	t.Parallel()
	// pydantic does not validate defaults.
	type S struct {
		N int `ge:"10" default:"1"`
	}
	s, err := Load[S](Environ(nil))
	if err != nil || s.N != 1 {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestLoadBadDefaultIsADefinitionError(t *testing.T) {
	t.Parallel()
	type S struct {
		N int `default:"abc"`
	}
	_, err := Load[S](Environ(nil))
	var ve *schema.ValidationError
	if err == nil || errors.As(err, &ve) || !strings.Contains(err.Error(), "default") || !strings.Contains(err.Error(), "N") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadRejectsNonStruct(t *testing.T) {
	t.Parallel()
	if _, err := Load[int](Environ(nil)); err == nil {
		t.Error("Load[int] must fail")
	}
	if _, err := Load[*struct{}](Environ(nil)); err == nil {
		t.Error("Load[*struct{}] must fail")
	}
	type Bad struct {
		F func() `default:"x"`
	}
	if _, err := Load[Bad](Environ(nil)); err == nil {
		t.Error("an unsupported field type is a compile error")
	}
}

type validated struct {
	Min int `default:"1"`
	Max int `default:"5"`
}

func (v *validated) Validate() error {
	if v.Min > v.Max {
		return errors.New("min must not exceed max")
	}
	return nil
}

func TestLoadValidateHook(t *testing.T) {
	t.Parallel()
	if _, err := Load[validated](Environ(nil)); err != nil {
		t.Fatal(err)
	}
	_, err := Load[validated](Environ(map[string]string{"MIN": "9", "MAX": "3"}))
	errs := validation(t, err)
	if len(errs) != 1 || errs[0].Type != "value_error" || errs[0].Msg != "Value error, min must not exceed max" || len(errs[0].Loc) != 0 {
		t.Fatalf("errors = %+v", errs)
	}
	// the hook is not called when a field already failed
	_, err = Load[validated](Environ(map[string]string{"MIN": "x"}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "int_parsing" {
		t.Fatalf("errors = %+v", errs)
	}
}

type dbSettings struct {
	Host     string
	Port     int `default:"5432"`
	Password Secret
	Options  map[string]string `default:"{}"`
}

func TestLoadNestedJSON(t *testing.T) {
	t.Parallel()
	type S struct {
		DB  dbSettings
		Opt *dbSettings
	}
	s, err := Load[S](Environ(map[string]string{
		"DB": `{"host":"h","password":"pw","options":{"ssl":"on"}}`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if s.DB.Host != "h" || s.DB.Port != 5432 || s.DB.Password.Reveal() != "pw" || s.DB.Options["ssl"] != "on" || s.Opt != nil {
		t.Fatalf("got %+v", s)
	}
	_, err = Load[S](Environ(map[string]string{"DB": `{"host":"h","port":"x"}`}))
	errs := validation(t, err)
	// DB.password is missing, DB.port is wrong
	var got []string
	for _, e := range errs {
		got = append(got, locString(e.Loc)+":"+e.Type)
	}
	if !reflect.DeepEqual(got, []string{"DB.port:int_parsing", "DB.password:missing"}) {
		t.Fatalf("errors = %v", got)
	}
	_, err = Load[S](Environ(map[string]string{"DB": `not json`}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "json_invalid" || !reflect.DeepEqual(errs[0].Loc, schema.Loc{"DB"}) {
		t.Fatalf("errors = %+v", errs)
	}
}

func locString(l schema.Loc) string {
	parts := make([]string, len(l))
	for i, p := range l {
		if _, ok := p.(int); ok {
			parts[i] = "#"
			continue
		}
		parts[i] = p.(string)
	}
	return strings.Join(parts, ".")
}

func TestLoadNestedDelimiter(t *testing.T) {
	t.Parallel()
	type S struct {
		DB  dbSettings
		Opt *dbSettings
	}
	env := map[string]string{
		"APP_DB__HOST": "h", "APP_DB__password": "pw", "APP_DB__OPTIONS__SSL": "on", "APP_DB__OPTIONS__mode": "x",
		"APP_OPT__HOST": "o", "APP_OPT__PASSWORD": "p2",
	}
	s, err := Load[S](Prefix("APP_"), NestedDelimiter("__"), Environ(env))
	if err != nil {
		t.Fatal(err)
	}
	if s.DB.Host != "h" || s.DB.Password.Reveal() != "pw" || !reflect.DeepEqual(s.DB.Options, map[string]string{"ssl": "on", "mode": "x"}) {
		t.Fatalf("DB = %+v", s.DB)
	}
	if s.Opt == nil || s.Opt.Host != "o" {
		t.Fatalf("Opt = %+v", s.Opt)
	}
	// without the delimiter option the variables are not seen
	if _, err := Load[S](Prefix("APP_"), Environ(env)); err == nil {
		t.Error("nested variables must need NestedDelimiter")
	}
	// the delimiter variables override a JSON value of lower priority in the same source
	s, err = Load[S](Prefix("APP_"), NestedDelimiter("__"), Environ(map[string]string{
		"APP_DB": `{"host":"json","password":"pw"}`, "APP_DB__HOST": "delim",
	}))
	if err != nil || s.DB.Host != "delim" || s.DB.Password.Reveal() != "pw" {
		t.Fatalf("merge: %+v, %v", s.DB, err)
	}
	// .env is merged below the environment
	f := writeEnv(t, "APP_DB__HOST=file\nAPP_DB__PASSWORD=fpw\n")
	s, err = Load[S](Prefix("APP_"), NestedDelimiter("__"), EnvFile(f), Environ(map[string]string{"APP_DB__HOST": "env"}))
	if err != nil || s.DB.Host != "env" || s.DB.Password.Reveal() != "fpw" {
		t.Fatalf("file merge: %+v, %v", s.DB, err)
	}
}

func TestLoadPromotedFieldsOfEmbeddedStruct(t *testing.T) {
	t.Parallel()
	type Base struct {
		BaseURL string `default:"http://localhost"`
	}
	type S struct {
		Base
		Name string `default:"n"`
	}
	s, err := Load[S](Environ(map[string]string{"BASE_URL": "http://x"}))
	if err != nil || s.BaseURL != "http://x" || s.Name != "n" {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestSecretsAreRedactedInErrors(t *testing.T) {
	t.Parallel()
	type S struct {
		Keys   []Secret
		Key    *Secret `min_length:"100"`
		Plain  int
		Hidden int `default:"1"`
	}
	env := map[string]string{"KEYS": "hunter2,hunter3", "KEY": "hunter4", "PLAIN": "hunter5", "HIDDEN": "hunter6"}
	_, err := Load[S](Environ(env))
	if err == nil {
		t.Fatal("want a validation error")
	}
	for _, v := range []string{"hunter2", "hunter3", "hunter4"} {
		if strings.Contains(err.Error(), v) {
			t.Errorf("error text leaks %s: %v", v, err)
		}
	}
	for _, e := range validation(t, err) {
		if s, ok := e.Input.(string); ok && strings.Contains(s, "hunter2") {
			t.Errorf("input leaks: %+v", e)
		}
	}
	// a non-secret value is shown, like pydantic does
	if !strings.Contains(err.Error(), "hunter5") {
		t.Errorf("plain input should be shown: %v", err)
	}
	// RedactInputs hides every input
	_, err = Load[S](Environ(env), RedactInputs(true))
	if err == nil || strings.Contains(err.Error(), "hunter") {
		t.Errorf("RedactInputs: %v", err)
	}
	for _, e := range validation(t, err) {
		if e.Input != masked {
			t.Errorf("Input = %v, want %q", e.Input, masked)
		}
	}
}

func TestMust(t *testing.T) {
	t.Parallel()
	type S struct{ A string }
	if s := Must[S](Environ(map[string]string{"A": "v"})); s.A != "v" {
		t.Fatalf("got %+v", s)
	}
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Must must panic")
		}
		if err, ok := r.(error); !ok || !strings.Contains(err.Error(), "A") {
			t.Fatalf("panic value = %v", r)
		}
	}()
	Must[S](Environ(nil))
}

func TestLoadIsConcurrencySafe(t *testing.T) {
	t.Parallel()
	type S struct {
		A int `default:"1"`
		B []string
	}
	done := make(chan struct{})
	for i := range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 50 {
				s, err := Load[S](Environ(map[string]string{"A": "2", "B": "x,y"}))
				if err != nil || s.A != 2 || len(s.B) != 2 {
					t.Errorf("goroutine %d: %+v, %v", i, s, err)
					return
				}
			}
		}()
	}
	for range 8 {
		<-done
	}
}

func BenchmarkLoad(b *testing.B) {
	type S struct {
		AppName      string `default:"Awesome API"`
		AdminEmail   string
		ItemsPerUser int `default:"50"`
		Debug        bool
		Origins      []string
		Token        Secret
	}
	env := map[string]string{"ADMIN_EMAIL": "a@example.com", "DEBUG": "true", "ORIGINS": "a,b,c", "TOKEN": "t"}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Load[S](Environ(env)); err != nil {
			b.Fatal(err)
		}
	}
}
