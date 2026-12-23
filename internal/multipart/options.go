package multipart

import "fmt"

// Defaults copied from Starlette's Request.form and MultiPartParser.
const (
	// DefaultMaxFields is Starlette's max_fields default.
	DefaultMaxFields = 1000
	// DefaultMaxFiles is Starlette's max_files default.
	DefaultMaxFiles = 1000
	// DefaultMaxPartSize is Starlette's max_part_size default (1 MiB).
	DefaultMaxPartSize = 1024 * 1024
	// DefaultSpoolMaxSize is MultiPartParser.spool_max_size (1 MiB): the
	// largest file kept in memory.
	DefaultSpoolMaxSize = 1024 * 1024

	// Unlimited disables a limit (Starlette passes float("inf")).
	Unlimited = -1
)

// Limits are the form limits of FastAPI's form_limits
// (max_fields, max_files, max_part_size). A negative value, or Unlimited,
// disables the limit; zero is a real limit that allows nothing.
//
// Beware the zero value: Limits{} means "no fields, no files, no part data",
// not "defaults". Start from DefaultLimits (or use the individual WithMax*
// options, which keep the other defaults). The fastapi layer resolves
// form_limits per key (each omitted key inherits the default or the outer
// level) and must pass the fully merged values here.
type Limits struct {
	MaxFields   int
	MaxFiles    int
	MaxPartSize int
}

// DefaultLimits returns Starlette's defaults: 1000 fields, 1000 files and
// 1 MiB per non-file part.
func DefaultLimits() Limits {
	return Limits{MaxFields: DefaultMaxFields, MaxFiles: DefaultMaxFiles, MaxPartSize: DefaultMaxPartSize}
}

type config struct {
	limits   Limits
	spoolMax int
	tempDir  string
	fileHook func(*File) // test hook
}

// Option configures Parse, ParseMultipart, ParseURLEncoded and NewFile.
// Unset options keep Starlette's defaults.
type Option func(*config)

func newConfig(opts []Option) *config {
	c := &config{limits: DefaultLimits(), spoolMax: DefaultSpoolMaxSize}
	for _, o := range opts {
		o(c)
	}
	return c
}

// WithLimits sets all three limits at once.
func WithLimits(l Limits) Option { return func(c *config) { c.limits = l } }

// WithMaxFields sets max_fields (non-file parts, or url-encoded fields).
func WithMaxFields(n int) Option { return func(c *config) { c.limits.MaxFields = n } }

// WithMaxFiles sets max_files (multipart parts that carry a filename).
func WithMaxFiles(n int) Option { return func(c *config) { c.limits.MaxFiles = n } }

// WithMaxPartSize sets max_part_size in bytes: the cap on a non-file multipart
// part, or on name plus value of a url-encoded field. Files are not limited by it.
func WithMaxPartSize(n int) Option { return func(c *config) { c.limits.MaxPartSize = n } }

// WithSpoolMaxSize sets the largest file kept in memory before it moves to a
// temporary file (default 1 MiB; a file of exactly that size stays in memory).
// Like SpooledTemporaryFile(max_size=0), zero or a negative value means the
// file never spills to disk and is held entirely in memory.
func WithSpoolMaxSize(n int) Option { return func(c *config) { c.spoolMax = n } }

// WithTempDir sets the directory for spilled files (default os.TempDir()).
func WithTempDir(dir string) Option { return func(c *config) { c.tempDir = dir } }

// withFileHook observes every File created by the parser (tests only).
func withFileHook(fn func(*File)) Option { return func(c *config) { c.fileHook = fn } }

// Error is Starlette's MultiPartException: a client error in the form body
// that the HTTP layer reports as 400 with Message as the detail.
type Error struct {
	// Message is the exact Starlette text, for example
	// "Too many fields. Maximum number of fields is 1000.".
	Message string
	cause   string
}

func (e *Error) Error() string { return e.Message }

// Detail returns the underlying parser diagnostic when Message is the generic
// "Invalid multipart data." (python-multipart's FormParserError text). It is
// for logs only; do not send it to clients.
func (e *Error) Detail() string { return e.cause }

const msgInvalidMultipart = "Invalid multipart data."

func invalid(format string, args ...any) *Error {
	return &Error{Message: msgInvalidMultipart, cause: fmt.Sprintf(format, args...)}
}
