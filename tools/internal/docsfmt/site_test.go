package docsfmt

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseTSV(t *testing.T) {
	t.Parallel()
	rows := ParseTSV("# comment\n\na\tb\n\nc\td\te\n")
	if len(rows) != 2 || rows[0].Line != 3 || !reflect.DeepEqual(rows[1].Fields, []string{"c", "d", "e"}) {
		t.Errorf("rows = %+v", rows)
	}
}

func TestLoadLanguages(t *testing.T) {
	t.Parallel()
	r := mkRepo(t, map[string]string{"site/i18n/languages.tsv": "# code\tname\tenabled\tsearch_lang\nja\t日本語\tfalse\tja,en\nfr\tFrançais\ttrue\n"})
	langs, err := LoadLanguages(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	want := []Language{{"ja", "日本語", false, "ja,en"}, {"fr", "Français", true, ""}}
	if !reflect.DeepEqual(langs, want) {
		t.Errorf("langs = %+v", langs)
	}
	for name, src := range map[string]string{
		"few columns": "ja\tx\n", "bad enabled": "ja\tx\tyes\n", "english": "en\tEnglish\ttrue\n",
	} {
		r := mkRepo(t, map[string]string{"site/i18n/languages.tsv": src})
		if _, err := LoadLanguages(r.Root); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if langs, err := LoadLanguages(t.TempDir()); err != nil || langs != nil {
		t.Errorf("a missing file is no languages: %v %v", langs, err)
	}
}

func TestLoadStrings(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := filepath.Join(dir, "strings.tsv")
	if err := os.WriteFile(f, []byte("status.compatible\t互換\nfull.title\t全体\\n行\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStrings(f)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get("status.compatible") != "互換" || s.Get("full.title") != "全体\n行" || s.Get("status.approx") != "Compatible with approximations" {
		t.Errorf("strings = %v", s)
	}
	if s, err := LoadStrings(filepath.Join(dir, "none.tsv")); err != nil || s.Get("status.alternative") != "Alternative" {
		t.Errorf("a missing file gives the defaults: %v", err)
	}
	if err := os.WriteFile(f, []byte("only-key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStrings(f); err == nil {
		t.Errorf("a line without a value must fail")
	}
}

const cfgSample = `site_name: FastAPI Go
site_url: "https://example.github.io/fastapi-go/"  # comment
repo_url: https://github.com/example/fastapi-go
theme:
  name: material
  custom_dir: overrides
plugins:
  - search
  - macros:
      x: 1
extra:
  custom_dir: not-theme
nav:
  - a.md
`

func TestConfigHelpers(t *testing.T) {
	t.Parallel()
	if v, line := ConfigScalar(cfgSample, "site_url"); v != "https://example.github.io/fastapi-go/" || line != 2 {
		t.Errorf("site_url = %q line %d", v, line)
	}
	if v, line := ConfigScalar(cfgSample, "missing"); v != "" || line != 0 {
		t.Errorf("missing = %q %d", v, line)
	}
	names, lines, found := ConfigPlugins(cfgSample)
	if !found || !reflect.DeepEqual(names, []string{"search", "macros"}) || lines[1] != 9 {
		t.Errorf("plugins = %v %v %v", names, lines, found)
	}
	if _, ok := ConfigHasNestedKey(cfgSample, "theme", "custom_dir"); !ok {
		t.Errorf("theme.custom_dir exists")
	}
	if _, ok := ConfigHasNestedKey(cfgSample, "extra", "docs_dir"); ok {
		t.Errorf("extra.docs_dir does not exist")
	}
	if line, ok := ConfigHasNestedKey(cfgSample, "extra", "custom_dir"); !ok || line != 12 {
		t.Errorf("extra.custom_dir: %d %v", line, ok)
	}
	if _, ok := ConfigHasKey(cfgSample, "INHERIT"); ok {
		t.Errorf("INHERIT does not exist")
	}
	if _, ok := ConfigHasKey(cfgSample, "theme"); !ok {
		t.Errorf("theme exists")
	}
	if strings.Contains(strings.Join(names, ","), "nav") {
		t.Errorf("plugin scan ran past the plugins block: %v", names)
	}
}
