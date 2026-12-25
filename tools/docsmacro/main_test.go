package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const baseConfig = `site_name: FastAPI Go
site_url: https://example.github.io/fastapi-go/
repo_url: https://github.com/example/fastapi-go
plugins:
  - search
nav:
  - FastAPI Go: index.md
  - Tutorial:
    - tutorial/body.md
    - tutorial/stub.md
  - Reference:
    - reference/fastapi.md
  - compatibility/matrix.md
`

const compatMD = "## 3. m\n\n### 3.1 tutorial\n\n| No | Page | Tasks | Status | Notes |\n|---|---|---|---|---|\n| 1 | `tutorial/body.md` | P2-15 | Done | n |\n| 2 | `tutorial/stub.md` | P2-15 | Not started | n |\n\n## 4. x\n"

const bodyGo = "package main\n\n//docs:start item\ntype Item struct{}\n\n//docs:end item\n"

// writeRepo creates a small repository under a temporary directory.
func writeRepo(t *testing.T, extra map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"site/mkdocs.yml":                      baseConfig,
		"site/overrides/main.html":             "{% extends \"base.html\" %}\n",
		"site/docs/en/index.md":                "# FastAPI Go\n\nHome.\n",
		"site/docs/en/img/a.png":               "PNG",
		"site/docs/en/tutorial/body.md":        "# Request Body\n\n{* examples/body/main.go region[item] hl[1] *}\n\n## Differences from FastAPI { #differences-from-fastapi }\n\n{* @fastapi *}\n",
		"site/docs/en/tutorial/stub.md":        "---\nstub: true\n---\n\n# Stub Page\n\n{* @fastapi *}\n",
		"site/docs/en/reference/fastapi.md":    "# Reference\n",
		"site/docs/en/compatibility/matrix.md": "# Matrix\n\n{* @matrix *}\n",
		"examples/body/main.go":                bodyGo,
		"docs/compat.md":                       compatMD,
		"site/i18n/languages.tsv":              "ja\t日本語\ttrue\tja,en\n",
		"site/i18n/ja/nav.tsv":                 "Tutorial\tチュートリアル\nReference\tリファレンス\n",
		"site/i18n/ja/strings.tsv":             "status.compatible\t互換\nstub.title\t未執筆\nstub.body\t準備中\nsite_description\t説明\n",
		"site/i18n/ja/missing-translation.md":  "/// note | 未翻訳\n英語版を表示しています。\n///\n",
		"site/i18n/ja/outdated-translation.md": "/// warning | 古い\n///\n",
		"site/i18n/ja/translation-note.md":     "/// info | 翻訳\n英語版が正です。[en]({en_url})\n///\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	for p, c := range files {
		abs := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func readStaged(t *testing.T, root, lang, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "site", "build", "stage", lang, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func stage(t *testing.T, root, lang string) (string, error) {
	t.Helper()
	var log bytes.Buffer
	err := Stage(StageOptions{Root: root, Out: filepath.Join(root, "site", "build", "stage"), Lang: lang}, &log)
	return log.String(), err
}

func TestStageEnglish(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	if _, err := stage(t, root, "en"); err != nil {
		t.Fatal(err)
	}
	body := readStaged(t, root, "en", "docs/tutorial/body.md")
	for _, want := range []string{"```go hl_lines=\"1\"\ntype Item struct{}\n```", "Corresponding FastAPI page: [tutorial/body](https://fastapi.tiangolo.com/tutorial/body/) · Status: [**Compatible**](../compatibility/index.md#status)"} {
		if !strings.Contains(body, want) {
			t.Errorf("body.md lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "{*") {
		t.Errorf("a directive was left in:\n%s", body)
	}
	if got := readStaged(t, root, "en", "docs/img/a.png"); got != "PNG" {
		t.Errorf("asset not copied: %q", got)
	}
	stub := readStaged(t, root, "en", "docs/tutorial/stub.md")
	if !strings.Contains(stub, "# Stub Page\n\n/// warning | This page is not written yet\n\nThe page is planned, but its text has not been written.\n\n///\n") || !strings.Contains(stub, "stub: true") {
		t.Errorf("stub notice:\n%s", stub)
	}
	matrix := readStaged(t, root, "en", "docs/compatibility/matrix.md")
	if !strings.Contains(matrix, "| [tutorial/stub](https://fastapi.tiangolo.com/tutorial/stub/) | [tutorial/stub](../tutorial/stub.md) | Not verified yet |") {
		t.Errorf("matrix:\n%s", matrix)
	}
}

func TestStageEnglishConfig(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	if _, err := stage(t, root, "en"); err != nil {
		t.Fatal(err)
	}
	cfg := readStaged(t, root, "en", "mkdocs.yml")
	want := `INHERIT: ../../../mkdocs.yml
docs_dir: docs
site_dir: ../../html
edit_uri: edit/main/site/docs/en/
theme:
  language: en
  custom_dir: ../../../overrides
extra:
  alternate:
    - {name: English, link: https://example.github.io/fastapi-go/, lang: en}
    - {name: "日本語", link: https://example.github.io/fastapi-go/ja/, lang: ja}
`
	if !strings.HasSuffix(cfg, want) {
		t.Errorf("config:\n%s\nwant to end with\n%s", cfg, want)
	}
	if strings.Contains(cfg, "nav:") {
		t.Errorf("the English config inherits the nav")
	}
}

func TestStageEnglishOnlyHasNoLanguageSelector(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, map[string]string{"site/i18n/languages.tsv": "ja\t日本語\tfalse\tja,en\n"})
	if _, err := stage(t, root, "all"); err != nil {
		t.Fatal(err)
	}
	if cfg := readStaged(t, root, "en", "mkdocs.yml"); strings.Contains(cfg, "alternate") {
		t.Errorf("no selector while Japanese is disabled:\n%s", cfg)
	}
	if _, err := os.Stat(filepath.Join(root, "site", "build", "stage", "ja")); err == nil {
		t.Errorf("a disabled language must not be staged by -lang all")
	}
}

func TestStageJapaneseFallbackTranslationAndOutdated(t *testing.T) {
	t.Parallel()
	enBody := "# Request Body\n\n{* examples/body/main.go region[item] hl[1] *}\n\n## Differences from FastAPI { #differences-from-fastapi }\n\n{* @fastapi *}\n"
	root := writeRepo(t, nil)
	hash := sourceHashOf(enBody)
	ja := "---\nsource_hash: " + hash + "\n---\n\n# リクエストボディ\n\n{* examples/body/main.go region[item] hl[1] *}\n"
	if err := os.MkdirAll(filepath.Join(root, "site/docs/ja/tutorial"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "site/docs/ja/tutorial/body.md"), ja)
	if log, err := stage(t, root, "ja"); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}

	got := readStaged(t, root, "ja", "docs/tutorial/body.md")
	if !strings.Contains(got, "# リクエストボディ\n\n/// info | 翻訳\n英語版が正です。[en](https://example.github.io/fastapi-go/tutorial/body/)\n///\n") || strings.Contains(got, "古い") {
		t.Errorf("translated page:\n%s", got)
	}
	// An English page with no translation falls back with the notice and noindex metadata.
	home := readStaged(t, root, "ja", "docs/index.md")
	if !strings.HasPrefix(home, "---\ni18n_fallback: true\n---\n") || !strings.Contains(home, "# FastAPI Go\n\n/// note | 未翻訳\n") {
		t.Errorf("fallback page:\n%s", home)
	}
	// The generated parts are in Japanese.
	matrix := readStaged(t, root, "ja", "docs/compatibility/matrix.md")
	if !strings.Contains(matrix, "i18n_fallback: true") || strings.Contains(matrix, "未翻訳") || !strings.Contains(matrix, "| 互換 |") {
		t.Errorf("non-translated section (no notice, strings from strings.tsv):\n%s", matrix)
	}
	if ref := readStaged(t, root, "ja", "docs/reference/fastapi.md"); strings.Contains(ref, "未翻訳") {
		t.Errorf("reference/ gets no notice:\n%s", ref)
	}
	stub := readStaged(t, root, "ja", "docs/tutorial/stub.md")
	if !strings.Contains(stub, "/// warning | 未執筆\n\n準備中") {
		t.Errorf("stub notice in Japanese:\n%s", stub)
	}

	cfg := readStaged(t, root, "ja", "mkdocs.yml")
	for _, want := range []string{
		"site_dir: ../../html/ja\n", "site_url: https://example.github.io/fastapi-go/ja/\n", "site_description: \"説明\"\n", "edit_uri: edit/main/site/docs/ja/\n",
		"  language: ja\n", "plugins:\n  - search:\n      lang: [ja, en]\n", "nav:\n  - FastAPI Go: index.md\n  - チュートリアル:\n    - tutorial/body.md\n", "  - リファレンス:\n",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("ja config lacks %q:\n%s", want, cfg)
		}
	}

	// Changing the English page makes the translation outdated.
	mustWrite(t, filepath.Join(root, "site/docs/en/tutorial/body.md"), enBody+"\nMore.\n")
	if _, err := stage(t, root, "ja"); err != nil {
		t.Fatal(err)
	}
	if got := readStaged(t, root, "ja", "docs/tutorial/body.md"); !strings.Contains(got, "/// warning | 古い") {
		t.Errorf("outdated notice missing:\n%s", got)
	}
}

func TestStageReportsErrorsWithFileAndLine(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, map[string]string{
		"site/docs/en/tutorial/body.md": "# Request Body\n\ntext\n\n{* examples/body/main.go region[nope] *}\n",
	})
	_, err := stage(t, root, "en")
	if err == nil {
		t.Fatal("want an error")
	}
	want := `site/docs/en/tutorial/body.md: line 5: include: region "nope" not defined in examples/body/main.go (defined: item)`
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v\nwant it to contain %s", err, want)
	}
	// A failed staging does not leave a half-written tree.
	if _, serr := os.Stat(filepath.Join(root, "site", "build", "stage", "en", "mkdocs.yml")); serr == nil {
		t.Errorf("mkdocs.yml was written although staging failed")
	}
}

func TestStageUnknownLanguageAndMissingNotes(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	if _, err := stage(t, root, "fr"); err == nil || !strings.Contains(err.Error(), `unknown language "fr"`) {
		t.Errorf("err = %v", err)
	}
	if err := os.Remove(filepath.Join(root, "site/i18n/ja/missing-translation.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := stage(t, root, "ja"); err == nil || !strings.Contains(err.Error(), "missing-translation.md") {
		t.Errorf("err = %v", err)
	}
}

func TestStageWarnsAboutOrphanTranslations(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, map[string]string{"site/docs/ja/ghost.md": "# G\n"})
	log, err := stage(t, root, "ja")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "warning: site/docs/ja/ghost.md has no English source; ignored") {
		t.Errorf("log = %q", log)
	}
	if _, err := os.Stat(filepath.Join(root, "site/build/stage/ja/docs/ghost.md")); err == nil {
		t.Errorf("an orphan must not be staged")
	}
}

func TestStageIsDeterministicAndOnlyWritesChanges(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	if _, err := stage(t, root, "en"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "site/build/stage/en/docs/tutorial/body.md")
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	first := readStaged(t, root, "en", "docs/tutorial/body.md")
	// a stale file is removed, an unchanged one is left alone
	mustWrite(t, filepath.Join(root, "site/build/stage/en/docs/stale/x.md"), "x")
	if _, err := stage(t, root, "en"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(p); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("an unchanged file was rewritten: %v %v", info, err)
	}
	if readStaged(t, root, "en", "docs/tutorial/body.md") != first {
		t.Errorf("the output is not deterministic")
	}
	if _, err := os.Stat(filepath.Join(root, "site/build/stage/en/docs/stale")); err == nil {
		t.Errorf("a stale file and its directory must be removed")
	}
}

func TestRunCommands(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, nil)
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"langs", "-root", root}, &out, &errb); code != 0 || out.String() != "en\nja\n" {
		t.Errorf("langs: %d %q %q", code, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"stage", "-root", root, "-lang", "en"}, &out, &errb); code != 0 {
		t.Errorf("stage: %d %q", code, errb.String())
	}
	if code := run(context.Background(), nil, &out, &errb); code != 2 {
		t.Errorf("no command: %d", code)
	}
	if code := run(context.Background(), []string{"bogus"}, &out, &errb); code != 2 {
		t.Errorf("unknown command: %d", code)
	}
	if code := run(context.Background(), []string{"stage", "-root", root, "-lang", "xx"}, &out, &errb); code != 1 {
		t.Errorf("unknown language: %d", code)
	}
	if code := run(context.Background(), []string{"stage", "-root", root, "extra"}, &out, &errb); code != 2 {
		t.Errorf("extra arg: %d", code)
	}
	if code := run(context.Background(), []string{"show", "-root", root}, &out, &errb); code != 2 {
		t.Errorf("show without a path: %d", code)
	}
}

func TestShow(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, map[string]string{"examples/body/two.go": "package main\n\n//docs:start a\nx := 1\n//docs:end a\n\n//docs:start b\n\ty := 2\n//docs:end b\n"})
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"show", "-root", root, "examples/body/two.go", "region[a,b]"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	want := "   1 x := 1\n     // ...\n   2 y := 2\n"
	if out.String() != want {
		t.Errorf("show:\n%q\nwant\n%q", out.String(), want)
	}
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"show", "-root", root, "examples/body/two.go", "region[zz]"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), `region "zz" not defined in examples/body/two.go (defined: a, b)`) {
		t.Errorf("unknown region: %d %q", code, errb.String())
	}
	if code := run(context.Background(), []string{"show", "-root", root, "../../etc/passwd"}, &out, &errb); code != 1 {
		t.Errorf("a path outside the allowed roots: %d", code)
	}
	if code := run(context.Background(), []string{"show", "-root", root, "examples/body/two.go", "hl[1]"}, &out, &errb); code != 2 {
		t.Errorf("a bad second argument: %d", code)
	}
}

func TestStamp(t *testing.T) {
	t.Parallel()
	root := writeRepo(t, map[string]string{"site/docs/ja/index.md": "---\nsource_hash: old\n---\n\n# ホーム\n"})
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"stamp", "-root", root, "site/docs/ja/index.md"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	b, _ := os.ReadFile(filepath.Join(root, "site/docs/ja/index.md"))
	want := "---\nsource_hash: " + sourceHashOf("# FastAPI Go\n\nHome.\n") + "\n---\n\n# ホーム\n"
	if string(b) != want {
		t.Errorf("stamped:\n%q\nwant\n%q", b, want)
	}
	if code := run(context.Background(), []string{"stamp", "-root", root, "site/docs/en/index.md"}, &out, &errb); code != 2 {
		t.Errorf("stamping an English page: %d", code)
	}
	if code := run(context.Background(), []string{"stamp", "-root", root, "README.md"}, &out, &errb); code != 2 {
		t.Errorf("stamping a file outside site/docs: %d", code)
	}
	mustWrite(t, filepath.Join(root, "site/docs/ja/ghost.md"), "# G\n")
	if code := run(context.Background(), []string{"stamp", "-root", root, "site/docs/ja/ghost.md"}, &out, &errb); code != 1 {
		t.Errorf("a translation without an English page: %d", code)
	}
}

func TestWatchRestagesOnChangeAndStopsOnCancel(t *testing.T) {
	root := writeRepo(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	var out, errb safeBuffer
	done := make(chan error, 1)
	go func() {
		done <- Watch(ctx, StageOptions{Root: root, Out: filepath.Join(root, "site/build/stage"), Lang: "en"}, 10*time.Millisecond, &out, &errb)
	}()
	waitFor(t, func() bool { return strings.Contains(out.String(), "watching") })
	mustWrite(t, filepath.Join(root, "site/docs/en/index.md"), "# FastAPI Go\n\nChanged home page.\n")
	waitFor(t, func() bool {
		b, err := os.ReadFile(filepath.Join(root, "site/build/stage/en/docs/index.md"))
		return err == nil && strings.Contains(string(b), "Changed home page.")
	})
	// A broken page is reported and watching goes on.
	mustWrite(t, filepath.Join(root, "site/docs/en/tutorial/body.md"), "# B\n\n{* examples/body/main.go region[nope] *}\n")
	waitFor(t, func() bool { return strings.Contains(errb.String(), `region "nope"`) })
	mustWrite(t, filepath.Join(root, "site/docs/en/tutorial/body.md"), "# B\n\nfixed\n")
	waitFor(t, func() bool {
		b, err := os.ReadFile(filepath.Join(root, "site/build/stage/en/docs/tutorial/body.md"))
		return err == nil && strings.Contains(string(b), "fixed")
	})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Watch returned %v after cancel", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not stop after the context was cancelled")
	}
	if err := Watch(context.Background(), StageOptions{Root: root}, 0, &out, &errb); err == nil {
		t.Errorf("a zero interval must be rejected")
	}
}

func TestInsertAfterH1(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"# T\n\ntext\n", "# T\n\nNOTE\n\ntext\n"},
		{"# T\ntext\n", "# T\n\nNOTE\n\ntext\n"},
		{"---\na: 1\n---\n\n# T\n", "---\na: 1\n---\n\n# T\n\nNOTE\n"},
		{"---\na: 1\n---\n\ntext\n", "---\na: 1\n---\n\nNOTE\n\ntext\n"},
		{"```md\n# not a heading\n```\n# T\n", "```md\n# not a heading\n```\n# T\n\nNOTE\n"},
	}
	for _, c := range cases {
		if got := insertAfterH1(c.in, "NOTE"); got != c.want {
			t.Errorf("insertAfterH1(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := insertAfterH1("# T\n", "  "); got != "# T\n" {
		t.Errorf("an empty block changes nothing: %q", got)
	}
}

func mustWrite(t *testing.T, p, c string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the condition")
}

// safeBuffer is a bytes.Buffer that the watcher goroutine and the test can use together.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
