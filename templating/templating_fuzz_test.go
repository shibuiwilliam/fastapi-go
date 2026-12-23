package templating_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/templating"
)

// FuzzTemplateName checks that no template name reaches a file outside the
// template directory.
func FuzzTemplateName(f *testing.F) {
	root := f.TempDir()
	dir := filepath.Join(root, "templates")
	writeFile(f, dir, "ok.html", "ok")
	writeFile(f, dir, "sub/in.html", "in")
	writeFile(f, root, "secret.html", "TOP-SECRET")
	tpl := templating.NewDir(dir)
	for _, s := range []string{"ok.html", "../secret.html", "sub/../../secret.html", `..\secret.html`, "/secret.html", "sub//in.html", "./ok.html"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		resp, err := tpl.TemplateResponse(newReq("/"), name, nil)
		if err != nil {
			return
		}
		if strings.Contains(resp.Content, "TOP-SECRET") {
			t.Fatalf("name %q escaped the template directory", name)
		}
		if resp.Content != "ok" && resp.Content != "in" {
			t.Fatalf("name %q rendered %q", name, resp.Content)
		}
	})
}
