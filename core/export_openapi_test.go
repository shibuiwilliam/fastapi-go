package core

import "github.com/shibuiwilliam/fastapi-go/schema"

// OpenAPIWithRootPath exposes openAPIForRootPath to the external tests.
func OpenAPIWithRootPath(a *App, rootPath string) ([]byte, error) {
	return a.openAPIForRootPath(rootPath)
}

// OpenAPIMutations are deliberate breakages of the generator (the replaceable steps of
// oaHooks) that the golden test must notice, by name.
var OpenAPIMutations = map[string]func(h *oaHooks){
	"none":    func(*oaHooks) {},
	"no-sort": func(h *oaHooks) { h.sortSchemas = func(*schema.Object) {} },
	"no-dedup": func(h *oaHooks) {
		h.dedup = func(list []*rawMap, _ []oaKey, _ []*rawMap) []any {
			out := make([]any, len(list))
			for i, m := range list {
				out[i] = m
			}
			return out
		}
	},
	"no-required-wins": func(h *oaHooks) {
		h.dedup = func(list []*rawMap, keys []oaKey, _ []*rawMap) []any { return oaDedup(list, keys, nil) }
	},
	"always-422":    func(h *oaHooks) { h.want422 = func(bool, *rawMap) bool { return true } },
	"never-422":     func(h *oaHooks) { h.want422 = func(bool, *rawMap) bool { return false } },
	"no-body-model": func(h *oaHooks) { h.bodyModel = func(bool) bool { return false } },
	"no-content-merge": func(h *oaHooks) {
		h.mergeResponse = func(dst, src *rawMap) {
			for k, v := range src.All() {
				dst.Set(k, v)
			}
		}
	},
	"no-callback-route": func(h *oaHooks) { h.callbacks = func() bool { return false } },
}

// OpenAPIMutated generates the document of a with the named mutation, as JSON.
func OpenAPIMutated(a *App, name string) ([]byte, error) {
	if err := a.Build(); err != nil {
		return nil, err
	}
	h := defaultOAHooks()
	OpenAPIMutations[name](&h)
	doc, err := a.generateOpenAPIWith(h)
	if err != nil {
		return nil, err
	}
	return doc.AppendJSON(nil)
}
