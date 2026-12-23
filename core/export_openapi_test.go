package core

// OpenAPIWithRootPath exposes openAPIForRootPath to the external tests.
func OpenAPIWithRootPath(a *App, rootPath string) ([]byte, error) {
	return a.openAPIForRootPath(rootPath)
}

// OpenAPIMutations are the deliberate breakages of the generator (oaMutation) that the
// golden test must notice, by name.
var OpenAPIMutations = map[string]oaMutation{
	"no-sort":           {noSortSchemas: true},
	"no-dedup":          {noDedup: true},
	"no-required-wins":  {noRequiredWins: true},
	"always-422":        {always422: true},
	"never-422":         {never422: true},
	"no-body-model":     {noBodyModel: true},
	"no-content-merge":  {noContentMerge: true},
	"no-callback-route": {noCallbackRoutes: true},
}

// OpenAPIMutated generates the document of a with the named mutation, as JSON.
func OpenAPIMutated(a *App, name string) ([]byte, error) {
	if err := a.Build(); err != nil {
		return nil, err
	}
	doc, err := a.generateOpenAPIWith(OpenAPIMutations[name])
	if err != nil {
		return nil, err
	}
	return doc.AppendJSON(nil)
}
