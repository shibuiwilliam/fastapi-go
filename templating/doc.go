// Package templating renders html/template templates as responses
// (Starlette's Jinja2Templates equivalent).
//
//	tpl := templating.NewDir("templates")
//
//	func readItem(ctx context.Context, in struct {
//		Req *fastapi.Request
//		ID  string `path:"id"`
//	}) (*templating.TemplateResponse, error) {
//		return tpl.TemplateResponse(in.Req, "item.html", map[string]any{"id": in.ID})
//	}
//
// and in templates/item.html:
//
//	<link href="{{ url_for $ "static" "path" "/styles.css" }}" rel="stylesheet">
//
// # url_for
//
// url_for builds the absolute URL of a named route (Starlette: url_for). Its
// first argument is the template context "$" or the request, then the route name
// and name/value pairs for the path parameters:
//
//	{{ url_for $ "read_item" "id" .id }}
//	{{ url_for .request "static" "path" "/styles.css" }}
//	{{ (url_for $ "static" "path" "/styles.css").Path }}   {{/* path only */}}
//	{{ range .items }}{{ url_for $.request "read_item" "id" .ID }}{{ end }}
//
// "$" is the data of the template being executed. In a template called with
// other data ({{ template "row" .item }}) it is that data, so url_for $ fails
// there with "no request in the template context". Workarounds: call the
// template with the whole context ({{ template "row" . }}) and read .item
// inside; or pass data that carries the request (a map with a "request" entry, or
// a struct with a Request field) and call {{ url_for .request ... }} or
// {{ url_for .Request ... }} in the template.
//
// # Syntax and escaping
//
// The syntax is Go's html/template, not Jinja2. Escaping is contextual (HTML,
// attribute, URL, JS, CSS) and always on, for every template name. Values of the
// types template.HTML, template.JS, template.URL and the like are written
// unescaped; never build them from user input.
//
// # Files
//
// NewDir and Dirs confine template lookup to the directories with os.Root: a
// symbolic link that leaves a directory is "not found". Names with "..", a
// leading "/" or a backslash are "not found" as well.
package templating
