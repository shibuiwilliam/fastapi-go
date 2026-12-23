package main

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/tools/internal/docsfmt"
)

var (
	bareIDRE  = regexp.MustCompile(`\{[^}]*#([A-Za-z0-9_-]+)[^}]*\}`)
	htmlIDRE  = regexp.MustCompile(`\bid\s*=\s*"([^"]+)"`)
	vagueText = map[string]bool{"here": true, "click here": true, "this": true}
)

// anchorIDs returns the ids that a page defines explicitly: heading ids,
// attribute lists and HTML id attributes.
func (p *pageFile) anchorIDs() map[string]bool {
	ids := map[string]bool{}
	for _, l := range p.Doc.Lines {
		if l.Kind != docsfmt.LineText {
			continue
		}
		for _, m := range bareIDRE.FindAllStringSubmatch(l.Text, -1) {
			ids[m[1]] = true
		}
		for _, m := range htmlIDRE.FindAllStringSubmatch(l.Text, -1) {
			ids[m[1]] = true
		}
	}
	return ids
}

// resolvePage finds the page that a relative link from p points to. A page of
// a translation falls back to the English tree, as the site does.
func (c *checker) resolvePage(p *pageFile, rel string) *pageFile {
	if t := c.pages[p.Lang][rel]; t != nil {
		return t
	}
	return c.pages["en"][rel]
}

// checkLinks is C03.
func (c *checker) checkLinks() {
	repoURL, _ := docsfmt.ConfigScalar(c.mkdocs, "repo_url")
	repoURL = strings.TrimRight(repoURL, "/")
	for _, p := range c.allPages() {
		for _, lk := range p.Doc.Links() {
			if lk.Image {
				continue // C12
			}
			c.checkLink(p, lk, repoURL)
		}
	}
}

func (c *checker) checkLink(p *pageFile, lk docsfmt.Link, repoURL string) {
	dest := lk.Dest
	if !lk.HTML && vagueText[strings.ToLower(strings.TrimSpace(lk.Text))] {
		c.add(p.Path, lk.Line, SevError, "C03", "link: the text %q does not say where the link goes", lk.Text)
	}
	switch {
	case strings.HasPrefix(dest, "mailto:"), strings.HasPrefix(dest, "tel:"):
		return
	case strings.Contains(dest, "://"):
		c.checkRepoLink(p, lk, repoURL)
		return
	case strings.HasPrefix(dest, "//"):
		return
	}
	pathPart, anchor, _ := strings.Cut(dest, "#")
	pathPart, _, _ = strings.Cut(pathPart, "?")
	if u, err := url.PathUnescape(pathPart); err == nil {
		pathPart = u
	}
	if pathPart == "" { // #anchor in the same page
		c.checkAnchor(p, lk, p, anchor)
		return
	}
	if strings.HasPrefix(pathPart, "/") {
		c.add(p.Path, lk.Line, SevError, "C03", "link: use a relative link to a .md file, not the site path %s", pathPart)
		return
	}
	if strings.HasSuffix(pathPart, ".html") {
		c.add(p.Path, lk.Line, SevError, "C03", "link: use a relative link to a .md file, not %s", pathPart)
		return
	}
	target := path.Join(path.Dir(p.Rel), pathPart)
	if strings.HasPrefix(target, "../") || target == ".." {
		c.add(p.Path, lk.Line, SevError, "C03", "link: target %s is outside the docs directory", pathPart)
		return
	}
	switch ext := strings.ToLower(path.Ext(target)); ext {
	case ".md":
		t := c.resolvePage(p, target)
		if t == nil {
			c.add(p.Path, lk.Line, SevError, "C03", "link: target not found: %s", pathPart)
			return
		}
		if anchor != "" {
			c.checkAnchor(p, lk, t, anchor)
		}
	case "":
		c.add(p.Path, lk.Line, SevError, "C03", "link: use a relative link to a .md file, not the site path %s", pathPart)
	default:
		if _, err := os.Stat(filepath.Join(c.opts.Root, "site", "docs", "en", filepath.FromSlash(target))); err != nil {
			c.add(p.Path, lk.Line, SevError, "C03", "link: target not found: %s", pathPart)
		}
	}
}

func (c *checker) checkAnchor(from *pageFile, lk docsfmt.Link, target *pageFile, anchor string) {
	if anchor == "" {
		return
	}
	if !target.anchorIDs()[anchor] && !headingHasID(target, anchor) {
		name := target.Rel
		if target == from {
			name = "this page"
		}
		c.add(from.Path, lk.Line, SevError, "C03", "link: anchor #%s not found in %s", anchor, name)
	}
}

func headingHasID(p *pageFile, id string) bool {
	for _, h := range p.Doc.Headings() {
		if h.ID == id {
			return true
		}
	}
	return false
}

// checkRepoLink checks that a link into the repository's own tree points at
// something that exists.
func (c *checker) checkRepoLink(p *pageFile, lk docsfmt.Link, repoURL string) {
	if repoURL == "" {
		return
	}
	for _, kind := range []string{"/blob/main/", "/tree/main/"} {
		rest, ok := strings.CutPrefix(lk.Dest, repoURL+kind)
		if !ok {
			continue
		}
		rest, _, _ = strings.Cut(rest, "#")
		rest, _, _ = strings.Cut(rest, "?")
		rest = strings.TrimRight(rest, "/")
		if rest == "" {
			return
		}
		if _, err := os.Stat(filepath.Join(c.opts.Root, filepath.FromSlash(rest))); err != nil {
			c.add(p.Path, lk.Line, SevError, "C03", "link: %s does not exist in the repository", rest)
		}
		return
	}
}
