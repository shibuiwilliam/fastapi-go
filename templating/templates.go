package templating

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"net/http"
	"strings"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// TemplateNotFoundError reports a template that does not exist, or whose name
// is not allowed (jinja2.TemplateNotFound). It wraps fs.ErrNotExist.
type TemplateNotFoundError struct {
	// Name is the requested template name.
	Name string
}

// Error implements error.
func (e *TemplateNotFoundError) Error() string {
	return fmt.Sprintf("templating: template %q not found", e.Name)
}

// Unwrap returns fs.ErrNotExist.
func (e *TemplateNotFoundError) Unwrap() error { return fs.ErrNotExist }

// Option configures Templates.
type Option func(*Templates)

// ContextProcessors adds functions that supply extra context for every
// TemplateResponse (Starlette: context_processors). They run in order after
// "request" is set, and their values replace the ones in the context passed to
// TemplateResponse.
//
// It panics if a function is nil (a programming error).
func ContextProcessors(fns ...func(*fastapi.Request) map[string]any) Option {
	for _, fn := range fns {
		if fn == nil {
			panic("templating: ContextProcessors: nil function")
		}
	}
	return func(t *Templates) { t.processors = append(t.processors, fns...) }
}

// Funcs adds template functions. They can replace the built-in url_for
// (Starlette: env.globals.setdefault, so a user-supplied url_for wins).
//
// Escaping: a function (or a context value) that returns template.HTML,
// template.HTMLAttr, template.JS, template.CSS or template.URL tells
// html/template that the content is already safe, and it is written without
// escaping. Never build those types from user input.
func Funcs(m template.FuncMap) Option {
	return func(t *Templates) {
		if t.funcs == nil {
			t.funcs = template.FuncMap{}
		}
		maps.Copy(t.funcs, m)
	}
}

// Delims sets the action delimiters (html/template: Delims); empty strings mean
// "{{" and "}}".
func Delims(left, right string) Option {
	return func(t *Templates) { t.left, t.right = left, right }
}

// Layouts names files (fs.Glob patterns, "/"-separated) that are parsed into
// every template, so that a page can use their {{define}}d templates and
// override their {{block}}s (the equivalent of Jinja2's {% extends %} and
// {% include %}). Template names are the file paths, for example
//
//	{{ template "layouts/base.html" . }}
//
// Each page gets its own copy, so blocks defined by one page do not leak into
// another.
func Layouts(patterns ...string) Option {
	return func(t *Templates) { t.layouts = append(t.layouts, patterns...) }
}

// AutoReload makes Templates read and parse a template on every use instead of
// caching it (jinja2: auto_reload). Use it in development.
func AutoReload(enabled bool) Option {
	return func(t *Templates) { t.autoReload = enabled }
}

// Templates renders html/template templates from a file system (Starlette:
// Jinja2Templates). It is safe for concurrent use.
//
// Differences from Starlette, recorded in docs/compat.md: the template syntax is
// Go's html/template, not Jinja2; escaping is contextual (HTML, attribute, URL,
// JS, CSS) and always on; templates are looked up by "/"-separated name relative
// to the root file system and the name is validated with fs.ValidPath, so a
// name with ".." or a leading "/" is "not found".
type Templates struct {
	fsys       fs.FS
	processors []func(*fastapi.Request) map[string]any
	funcs      template.FuncMap
	left       string
	right      string
	layouts    []string
	autoReload bool

	mu    sync.RWMutex // guards cache
	cache map[string]*template.Template

	baseMu sync.Mutex         // guards base
	base   *template.Template // parsed layouts, never executed; cloned per page
}

// New returns Templates that read templates from fsys (an embed.FS, Dirs(...),
// an os.DirFS). It panics if fsys is nil.
//
// Warning: os.DirFS follows symbolic links, including ones that point outside
// the directory, and New cannot prevent that for a file system it is given. The
// template names are validated, but a link inside the directory can still expose
// files elsewhere. Use NewDir or Dirs, which confine the lookup with os.Root, for
// directories that are not fully trusted.
func New(fsys fs.FS, opts ...Option) *Templates {
	if fsys == nil {
		panic("templating: New: nil file system")
	}
	t := &Templates{fsys: fsys, cache: map[string]*template.Template{}}
	for _, o := range opts {
		o(t)
	}
	return t
}

// NewDir returns Templates that read templates from a directory (Starlette:
// Jinja2Templates(directory=...)). For several directories use
// New(Dirs(a, b)).
//
// The directory is opened with os.OpenRoot (kept open for the life of the
// process): a symbolic link that leads out of it is refused and reported as
// "not found", while a link that stays inside is followed.
func NewDir(directory string, opts ...Option) *Templates {
	return New(openDir(directory), opts...)
}

// validName reports whether name can name a template: a non-empty,
// "/"-separated, relative path without "." or ".." elements.
func validName(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\\x00")
}

// Get returns the parsed template called name (Starlette: get_template). The
// result is shared: execute it, but do not Clone or modify it.
//
// Reading and parsing happen outside the lock, so a slow file system does not
// hold up other templates; if two goroutines parse the same name at once, the
// first result is kept.
func (t *Templates) Get(name string) (*template.Template, error) {
	if !validName(name) {
		return nil, &TemplateNotFoundError{Name: name}
	}
	if t.autoReload {
		return t.parse(name)
	}
	t.mu.RLock()
	tm, ok := t.cache[name]
	t.mu.RUnlock()
	if ok {
		return tm, nil
	}
	tm, err := t.parse(name)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if prev, ok := t.cache[name]; ok {
		return prev, nil
	}
	t.cache[name] = tm
	return tm, nil
}

// Preload parses the named templates (and the layouts) now, so that a broken
// template is found at startup instead of on its first request. It returns every
// error, joined.
func (t *Templates) Preload(names ...string) error {
	var errs []error
	for _, n := range names {
		if _, err := t.Get(n); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// newRoot returns an empty template set with the delimiters and functions.
func (t *Templates) newRoot(name string) *template.Template {
	fm := builtinFuncs()
	maps.Copy(fm, t.funcs)
	return template.New(name).Delims(t.left, t.right).Funcs(fm)
}

// parse reads and parses one template. It takes no lock itself.
func (t *Templates) parse(name string) (*template.Template, error) {
	src, err := fs.ReadFile(t.fsys, name)
	if err != nil {
		if isNotFound(err) {
			return nil, &TemplateNotFoundError{Name: name}
		}
		return nil, fmt.Errorf("templating: read template %q: %w", name, err)
	}
	var tm *template.Template
	if len(t.layouts) == 0 {
		tm = t.newRoot(name)
	} else {
		base, err := t.layoutBase()
		if err != nil {
			return nil, err
		}
		clone, err := base.Clone()
		if err != nil {
			return nil, fmt.Errorf("templating: clone layouts for %q: %w", name, err)
		}
		tm = clone.New(name)
	}
	if _, err := tm.Parse(string(src)); err != nil {
		return nil, fmt.Errorf("templating: parse template %q: %w", name, err)
	}
	return tm, nil
}

// layoutBase returns the parsed layouts, which are never executed, only cloned.
// With AutoReload they are parsed again every time and not kept.
func (t *Templates) layoutBase() (*template.Template, error) {
	if !t.autoReload {
		t.baseMu.Lock()
		defer t.baseMu.Unlock()
		if t.base != nil {
			return t.base, nil
		}
	}
	base := t.newRoot("")
	seen := map[string]bool{}
	for _, pattern := range t.layouts {
		files, err := fs.Glob(t.fsys, pattern)
		if err != nil {
			return nil, fmt.Errorf("templating: layout pattern %q: %w", pattern, err)
		}
		for _, f := range files {
			if seen[f] {
				continue
			}
			seen[f] = true
			src, err := fs.ReadFile(t.fsys, f)
			if err != nil {
				return nil, fmt.Errorf("templating: read layout %q: %w", f, err)
			}
			if _, err := base.New(f).Parse(string(src)); err != nil {
				return nil, fmt.Errorf("templating: parse layout %q: %w", f, err)
			}
		}
	}
	if !t.autoReload {
		t.base = base
	}
	return base, nil
}

// TemplateResponse renders the template called name and returns an HTML response
// (Starlette: Jinja2Templates.TemplateResponse).
//
// The values of data are escaped for the place they are used in. The exceptions are
// values of the types template.HTML, HTMLAttr, JS, CSS, JSStr, Srcset and URL,
// which html/template treats as already safe: do not put user input in them.
// The template data is a copy of data (which may be nil), so the caller's map is
// not modified (Starlette mutates it): "request" is set to r unless data has one,
// then the context processors are applied. The template is rendered now, so a
// missing template, a template error or a url_for failure is returned here,
// before any byte is written; return it from the handler and it becomes a 500.
func (t *Templates) TemplateResponse(r *fastapi.Request, name string, data map[string]any, opts ...ResponseOption) (*TemplateResponse, error) {
	if r == nil {
		return nil, errors.New("templating: TemplateResponse: nil request")
	}
	values := make(map[string]any, len(data)+1)
	maps.Copy(values, data)
	if _, ok := values["request"]; !ok {
		values["request"] = r
	}
	for _, p := range t.processors {
		maps.Copy(values, p(r))
	}
	tm, err := t.Get(name)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tm.Execute(&buf, values); err != nil {
		return nil, fmt.Errorf("templating: render template %q: %w", name, err)
	}
	resp := &TemplateResponse{
		HTMLResponse: &fastapi.HTMLResponse{Content: buf.String()},
		name:         name, tmpl: tm, context: values,
	}
	for _, o := range opts {
		o(resp)
	}
	return resp, nil
}

// ResponseOption configures one TemplateResponse.
type ResponseOption func(*TemplateResponse)

// WithStatus sets the status code (Starlette: status_code, default 200).
func WithStatus(code int) ResponseOption {
	return func(r *TemplateResponse) { r.StatusCode = code }
}

// WithHeaders adds response headers (Starlette: headers). The header map is
// copied.
func WithHeaders(h http.Header) ResponseOption {
	h = h.Clone()
	return func(r *TemplateResponse) { r.Headers = h }
}

// WithMediaType overrides the media type, default text/html (Starlette:
// media_type).
func WithMediaType(mediaType string) ResponseOption {
	return func(r *TemplateResponse) { r.MediaType = mediaType }
}

// WithBackground sets tasks that run after the response is sent (Starlette:
// background).
func WithBackground(b *fastapi.BackgroundTasks) ResponseOption {
	return func(r *TemplateResponse) { r.Background = b }
}
