package uvicorn

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// fixedTimeForValidation is a time to run strftime on, to validate a datefmt.
var fixedTimeForValidation = time.Date(2026, 12, 23, 10, 11, 12, 0, time.UTC)

// The --log-config file: a subset of Python's logging.config.dictConfig, read
// from JSON (docs/design/api.md, "Logging"). The mapping to the Go side:
//
//	formatters  -> formatter (logfmt.go): "format" / "fmt" with %(name)s fields,
//	               "datefmt", "()" or "class" of logging.Formatter or one of
//	               uvicorn.logging.{Colourized,Default,Access}Formatter
//	handlers    -> outHandler (log.go): logging.StreamHandler (stream
//	               ext://sys.stderr -> Config.LogWriter, ext://sys.stdout ->
//	               Config.AccessLogWriter), logging.FileHandler, logging.NullHandler
//	loggers     -> the logger tree of uvicorn.error, uvicorn.access and
//	               uvicorn.asgi under uvicorn and the root; other names are accepted
//	               and unused (they name loggers of a Python application)
//
// Not supported, with an error: "incremental", "filters", custom classes and
// "()" factories for handlers, any style but "%", and the YAML and ini formats.

// dictConfig is a parsed --log-config (or the built-in default).
type dictConfig struct {
	isDefault       bool // the built-in configuration: --use-colors applies to it
	disableExisting bool
	formatters      map[string]*formatterSpec
	handlers        map[string]*handlerSpec
	loggers         map[string]*loggerSpec
	root            *loggerSpec
}

type formatterSpec struct {
	kind      fmtKind
	segs      []fmtSeg
	datefmt   string
	useColors *bool // nil: auto (stdout is a terminal)
}

type handlerKind int

const (
	handlerStream handlerKind = iota
	handlerFile
	handlerNull
)

type handlerSpec struct {
	kind      handlerKind
	stdout    bool // StreamHandler: ext://sys.stdout (else stderr)
	filename  string
	appendTo  bool // FileHandler mode "a" (the default), else "w"
	delay     bool
	level     int
	formatter string
}

type loggerSpec struct {
	hasLevel   bool
	level      int
	handlers   []string
	propagate  bool
	hasHandler bool
}

// defaultLogConfigJSON is uvicorn.config.LOGGING_CONFIG.
const defaultLogConfigJSON = `{
  "version": 1,
  "disable_existing_loggers": false,
  "formatters": {
    "default": {"()": "uvicorn.logging.DefaultFormatter", "fmt": "%(levelprefix)s %(message)s", "use_colors": null},
    "access": {"()": "uvicorn.logging.AccessFormatter", "fmt": "%(levelprefix)s %(client_addr)s - \"%(request_line)s\" %(status_code)s"}
  },
  "handlers": {
    "default": {"formatter": "default", "class": "logging.StreamHandler", "stream": "ext://sys.stderr"},
    "access": {"formatter": "access", "class": "logging.StreamHandler", "stream": "ext://sys.stdout"}
  },
  "loggers": {
    "uvicorn": {"handlers": ["default"], "level": "INFO", "propagate": false},
    "uvicorn.error": {"level": "INFO"},
    "uvicorn.access": {"handlers": ["access"], "level": "INFO", "propagate": false}
  }
}`

// defaultLogConfig returns a fresh copy of the built-in configuration.
func defaultLogConfig() *dictConfig {
	c, err := parseLogConfig([]byte(defaultLogConfigJSON))
	if err != nil {
		panic("uvicorn: the built-in log configuration is invalid: " + err.Error())
	}
	c.isDefault = true
	return c
}

// loadLogConfig reads the file named by --log-config. Like uvicorn it goes by the
// extension: ".json" is read; ".yaml" / ".yml" (PyYAML) and anything else (an
// ini file for logging.config.fileConfig) are not supported.
func loadLogConfig(path string) (*dictConfig, error) {
	bad := func(format string, args ...any) error {
		return &ConfigError{Option: "--log-config", Msg: fmt.Sprintf(format, args...)}
	}
	switch {
	case strings.HasSuffix(path, ".json"):
	case strings.HasSuffix(path, ".yaml"), strings.HasSuffix(path, ".yml"):
		return nil, bad("YAML log configuration files are not supported; use a .json file (%s)", path)
	default:
		return nil, bad("only .json log configuration files are supported; .ini files (logging.config.fileConfig) and YAML are not supported (%s)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, bad("%v", err)
	}
	c, err := parseLogConfig(data)
	if err != nil {
		return nil, bad("%s: %v", path, err)
	}
	return c, nil
}

func asObject(v any, what string) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object", what)
	}
	return m, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// levelNames is logging._nameToLevel, with TRACE that uvicorn adds. The names
// are case-sensitive in dictConfig.
var levelNames = map[string]int{
	"CRITICAL": levelCritical, "FATAL": levelCritical, "ERROR": levelError,
	"WARN": levelWarning, "WARNING": levelWarning, "INFO": levelInfo,
	"DEBUG": levelDebug, "TRACE": levelTrace, "NOTSET": 0,
}

func parseLevel(v any, what string) (int, error) {
	switch x := v.(type) {
	case string:
		if n, ok := levelNames[x]; ok {
			return n, nil
		}
		return 0, fmt.Errorf("%s: level %q is unknown (names are upper case: %s)", what, x, "CRITICAL ERROR WARNING INFO DEBUG TRACE NOTSET")
	case float64:
		if x != float64(int64(x)) || x < 0 || x > 1e9 {
			return 0, fmt.Errorf("%s: level %v must be a whole number between 0 and 1000000000", what, x)
		}
		return int(x), nil
	}
	return 0, fmt.Errorf("%s: level must be a name or a number", what)
}

func checkNoFilters(m map[string]any, what string) error {
	f, ok := m["filters"]
	if !ok || f == nil {
		return nil
	}
	switch x := f.(type) {
	case []any:
		if len(x) == 0 {
			return nil
		}
	case map[string]any:
		if len(x) == 0 {
			return nil
		}
	}
	return fmt.Errorf("%s: filters are not supported", what)
}

// parseLogConfig parses and validates a dictConfig document.
func parseLogConfig(data []byte) (*dictConfig, error) {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid JSON: %v", err)
	}
	top, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("the configuration must be a JSON object")
	}
	ver, ok := top["version"]
	if !ok {
		return nil, errors.New(`the dictionary doesn't specify a "version"`)
	}
	if v, isNum := ver.(float64); !isNum || v != 1 {
		return nil, fmt.Errorf(`unsupported "version" %#v: only 1 is`, ver)
	}
	if inc, ok := top["incremental"]; ok && inc != false && inc != nil {
		return nil, errors.New(`"incremental" configuration is not supported`)
	}
	if err := checkNoFilters(top, "configuration"); err != nil {
		return nil, err
	}
	c := &dictConfig{
		disableExisting: true,
		formatters:      map[string]*formatterSpec{},
		handlers:        map[string]*handlerSpec{},
		loggers:         map[string]*loggerSpec{},
	}
	if v, ok := top["disable_existing_loggers"]; ok && v != nil {
		b, isBool := v.(bool)
		if !isBool {
			return nil, errors.New(`"disable_existing_loggers" must be true or false`)
		}
		c.disableExisting = b
	}

	fm, err := asObject(top["formatters"], `"formatters"`)
	if err != nil {
		return nil, err
	}
	for _, name := range sortedKeys(fm) {
		spec, err := parseFormatter(name, fm[name])
		if err != nil {
			return nil, err
		}
		c.formatters[name] = spec
	}
	hm, err := asObject(top["handlers"], `"handlers"`)
	if err != nil {
		return nil, err
	}
	for _, name := range sortedKeys(hm) {
		spec, err := parseHandler(name, hm[name])
		if err != nil {
			return nil, err
		}
		if spec.formatter != "" && c.formatters[spec.formatter] == nil {
			return nil, fmt.Errorf("handler %q: unknown formatter %q", name, spec.formatter)
		}
		c.handlers[name] = spec
	}
	lm, err := asObject(top["loggers"], `"loggers"`)
	if err != nil {
		return nil, err
	}
	for _, name := range sortedKeys(lm) {
		spec, err := parseLoggerSpec(fmt.Sprintf("logger %q", name), lm[name], true)
		if err != nil {
			return nil, err
		}
		if err := checkHandlerRefs(c, spec, fmt.Sprintf("logger %q", name)); err != nil {
			return nil, err
		}
		c.loggers[name] = spec
	}
	if top["root"] != nil {
		spec, err := parseLoggerSpec("root", top["root"], false)
		if err != nil {
			return nil, err
		}
		if err := checkHandlerRefs(c, spec, "root"); err != nil {
			return nil, err
		}
		c.root = spec
	}
	return c, nil
}

func checkHandlerRefs(c *dictConfig, l *loggerSpec, what string) error {
	for _, h := range l.handlers {
		if c.handlers[h] == nil {
			return fmt.Errorf("%s: unknown handler %q", what, h)
		}
	}
	return nil
}

func parseLoggerSpec(what string, v any, allowPropagate bool) (*loggerSpec, error) {
	m, err := asObject(v, what)
	if err != nil {
		return nil, err
	}
	spec := &loggerSpec{propagate: true}
	if err := checkNoFilters(m, what); err != nil {
		return nil, err
	}
	if lv, ok := m["level"]; ok && lv != nil {
		n, err := parseLevel(lv, what)
		if err != nil {
			return nil, err
		}
		spec.hasLevel, spec.level = true, n
	}
	if p, ok := m["propagate"]; ok && p != nil {
		b, isBool := p.(bool)
		if !isBool {
			return nil, fmt.Errorf("%s: propagate must be true or false", what)
		}
		spec.propagate = b
	}
	if h, ok := m["handlers"]; ok && h != nil {
		list, isList := h.([]any)
		if !isList {
			return nil, fmt.Errorf("%s: handlers must be a list of handler names", what)
		}
		for _, x := range list {
			s, isStr := x.(string)
			if !isStr {
				return nil, fmt.Errorf("%s: handlers must be a list of handler names", what)
			}
			spec.handlers = append(spec.handlers, s)
		}
		spec.hasHandler = true
	}
	return spec, nil
}

var formatterClasses = map[string]fmtKind{
	"logging.Formatter":                   fmtPlain,
	"uvicorn.logging.ColourizedFormatter": fmtColour,
	"uvicorn.logging.DefaultFormatter":    fmtDefault,
	"uvicorn.logging.AccessFormatter":     fmtAccess,
}

func parseFormatter(name string, v any) (*formatterSpec, error) {
	what := fmt.Sprintf("formatter %q", name)
	m, err := asObject(v, what)
	if err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	str := func(key string) (string, bool, error) {
		x, ok := m[key]
		if !ok || x == nil {
			return "", false, nil
		}
		s, isStr := x.(string)
		if !isStr {
			return "", false, fmt.Errorf("%s: %q must be a string", what, key)
		}
		return s, true, nil
	}
	spec := &formatterSpec{kind: fmtPlain}
	var format string
	var hasFormat bool
	if fac, ok := m["()"]; ok {
		name, isStr := fac.(string)
		kind, known := formatterClasses[name]
		if !isStr || !known {
			return nil, fmt.Errorf(`%s: the factory %v is not supported (use logging.Formatter or uvicorn.logging.{Colourized,Default,Access}Formatter)`, what, fac)
		}
		spec.kind = kind
		// The other keys are keyword arguments of the factory.
		for _, k := range sortedKeys(m) {
			switch k {
			case "()", "fmt", "datefmt", "style", "use_colors":
			default:
				return nil, fmt.Errorf(`%s: unexpected key %q for a "()" factory (it takes fmt, datefmt, style and use_colors)`, what, k)
			}
		}
		if kind != fmtPlain {
			if uc, ok := m["use_colors"]; ok && uc != nil {
				b, isBool := uc.(bool)
				if !isBool {
					return nil, fmt.Errorf("%s: use_colors must be true, false or null", what)
				}
				spec.useColors = &b
			}
		} else if _, ok := m["use_colors"]; ok {
			return nil, fmt.Errorf("%s: logging.Formatter takes no use_colors", what)
		}
		if format, hasFormat, err = str("fmt"); err != nil {
			return nil, err
		}
	} else {
		if cls, ok := m["class"]; ok && cls != nil {
			name, isStr := cls.(string)
			kind, known := formatterClasses[name]
			if !isStr || !known {
				return nil, fmt.Errorf(`%s: the class %v is not supported (use logging.Formatter or uvicorn.logging.{Colourized,Default,Access}Formatter)`, what, cls)
			}
			spec.kind = kind
		}
		if format, hasFormat, err = str("format"); err != nil {
			return nil, err
		}
	}
	if style, ok, err := str("style"); err != nil {
		return nil, err
	} else if ok && style != "%" {
		return nil, fmt.Errorf(`%s: style %q is not supported (only "%%")`, what, style)
	}
	if df, ok, err := str("datefmt"); err != nil {
		return nil, err
	} else if ok {
		if _, err := strftime(fixedTimeForValidation, df); err != nil {
			return nil, fmt.Errorf("%s: %v", what, err)
		}
		spec.datefmt = df
	}
	if !hasFormat {
		format = "%(message)s"
	}
	spec.segs, err = parseFormat(format)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", what, err)
	}
	return spec, nil
}

func parseHandler(name string, v any) (*handlerSpec, error) {
	what := fmt.Sprintf("handler %q", name)
	m, err := asObject(v, what)
	if err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	if _, ok := m["()"]; ok {
		return nil, fmt.Errorf(`%s: "()" factories are not supported`, what)
	}
	if err := checkNoFilters(m, what); err != nil {
		return nil, err
	}
	cls, ok := m["class"].(string)
	if !ok {
		return nil, fmt.Errorf(`%s: "class" is required (logging.StreamHandler, logging.FileHandler or logging.NullHandler)`, what)
	}
	spec := &handlerSpec{appendTo: true}
	var allowed []string
	switch cls {
	case "logging.StreamHandler":
		spec.kind, allowed = handlerStream, []string{"stream"}
	case "logging.FileHandler":
		spec.kind, allowed = handlerFile, []string{"filename", "mode", "encoding", "delay", "errors"}
	case "logging.NullHandler":
		spec.kind = handlerNull
	default:
		return nil, fmt.Errorf("%s: the class %q is not supported (use logging.StreamHandler, logging.FileHandler or logging.NullHandler)", what, cls)
	}
	for _, k := range sortedKeys(m) {
		switch k {
		case "class", "level", "formatter", "filters":
		default:
			if !slices.Contains(allowed, k) {
				return nil, fmt.Errorf("%s: unexpected key %q for %s", what, k, cls)
			}
		}
	}
	if lv, ok := m["level"]; ok && lv != nil {
		if spec.level, err = parseLevel(lv, what); err != nil {
			return nil, err
		}
	}
	if f, ok := m["formatter"]; ok && f != nil {
		s, isStr := f.(string)
		if !isStr {
			return nil, fmt.Errorf("%s: formatter must be a name", what)
		}
		spec.formatter = s
	}
	switch spec.kind {
	case handlerStream:
		switch s := m["stream"]; s {
		case nil, "ext://sys.stderr":
		case "ext://sys.stdout":
			spec.stdout = true
		default:
			return nil, fmt.Errorf(`%s: stream %v is not supported (ext://sys.stderr or ext://sys.stdout)`, what, s)
		}
	case handlerFile:
		fn, ok := m["filename"].(string)
		if !ok || fn == "" {
			return nil, fmt.Errorf(`%s: "filename" is required`, what)
		}
		spec.filename = fn
		if mode, ok := m["mode"]; ok && mode != nil {
			ms, _ := mode.(string)
			switch ms {
			case "a":
			case "w":
				spec.appendTo = false
			default:
				return nil, fmt.Errorf(`%s: mode %v is not supported ("a" or "w")`, what, mode)
			}
		}
		if d, ok := m["delay"]; ok && d != nil {
			b, isBool := d.(bool)
			if !isBool {
				return nil, fmt.Errorf("%s: delay must be true or false", what)
			}
			spec.delay = b
		}
	}
	return spec, nil
}
