package graphql

import (
	"html/template"
	"net/http"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// The GraphiQL page (docs/design/graphql.md 8.6.7). GraphiQL is the in-browser GraphQL
// IDE of the GraphQL Foundation (MIT). The page is written for this package, not copied
// from Strawberry's template; it loads GraphiQL, React and ReactDOM from jsdelivr.
//
// Every file has an exact version and a Subresource Integrity hash, so that a changed or
// compromised file on the CDN is not run by the browser. The hashes are of the files as
// jsdelivr serves them at these URLs; TestGraphiQLIntegrityMatchesTheCDN (run with
// GRAPHQL_CDN_CHECK=1) downloads them again and compares. To move to another version,
// change the URL and the hash together and look at the page in a browser: GraphiQL 3.x
// is the line whose UMD build (graphiql.min.js: window.GraphiQL, with React 18 as
// peers) needs no bundler; later versions are ES modules only.
//
// The page answers with X-Frame-Options: DENY and Content-Security-Policy:
// frame-ancestors 'none' (it is never framed). It sets no other Content-Security-Policy,
// because it needs what a strict one forbids: scripts and a style sheet from
// cdn.jsdelivr.net, an inline script (the page's own few lines) and the inline styles
// that GraphiQL writes. A site that sends a strict CSP for all its pages (script-src
// 'self', style-src 'self') makes the page show "GraphiQL could not be loaded": either
// leave the GraphiQL path out of that policy, or host the files yourself with
// [GraphiQLAssets] and give that path its own policy (allow 'unsafe-inline' for scripts
// and styles, or a nonce or hash for the page's inline script; GraphiQL does not run
// without inline styles). Turn the page off in production ([GraphiQL]).
//
// The URLs that [GraphiQLAssets] gives must be http(s) URLs or relative ones: html/template
// replaces anything else (a javascript: URL, for instance) with "#ZgotmplZ", and the
// browser then loads nothing from it.

// cdnAsset is a file on the CDN with its Subresource Integrity value.
type cdnAsset struct {
	url, integrity string
}

const (
	graphiqlVersion = "3.9.0"
	reactVersion    = "18.3.1"
)

var (
	assetReact = cdnAsset{
		"https://cdn.jsdelivr.net/npm/react@" + reactVersion + "/umd/react.production.min.js",
		"sha384-DGyLxAyjq0f9SPpVevD6IgztCFlnMF6oW/XQGmfe+IsZ8TqEiDrcHkMLKI6fiB/Z",
	}
	assetReactDOM = cdnAsset{
		"https://cdn.jsdelivr.net/npm/react-dom@" + reactVersion + "/umd/react-dom.production.min.js",
		"sha384-gTGxhz21lVGYNMcdJOyq01Edg0jhn/c22nsx0kyqP0TxaV5WVdsSH1fSDUf5YJj1",
	}
	assetGraphiQLJS = cdnAsset{
		"https://cdn.jsdelivr.net/npm/graphiql@" + graphiqlVersion + "/graphiql.min.js",
		"sha384-8NGfVj4CVlqHajlZj+bPJT4thxPMHMJYn7DWK2CvtopLd02E7qsPHazniBYvVjOO",
	}
	assetGraphiQLCSS = cdnAsset{
		"https://cdn.jsdelivr.net/npm/graphiql@" + graphiqlVersion + "/graphiql.min.css",
		"sha384-QMux00XgRtwRLSYIY3kw2rj1ovk5AuuliAchk+HSQbqdbGFnz9GYuqIlOqxhwCE2",
	}

	// graphiqlAssets are the files of the default page.
	graphiqlAssets = []cdnAsset{assetReact, assetReactDOM, assetGraphiQLJS, assetGraphiQLCSS}
)

// pageAsset is a file as the template writes it. Attrs is the integrity and
// crossorigin attributes (trusted: they come from the table above); a file of another
// host that the application chose has none, because its content is not known here.
type pageAsset struct {
	URL   string
	Attrs template.HTMLAttr
}

func (a cdnAsset) page() pageAsset {
	return pageAsset{URL: a.url, Attrs: template.HTMLAttr(` integrity="` + a.integrity + `" crossorigin="anonymous"`)}
}

type graphiqlData struct {
	CSS, React, ReactDOM, JS pageAsset
	Subscriptions            bool
}

// The page does not contain anything from the request: the URLs that it talks to are
// built in the browser from window.location, so that it works under a root path or
// behind a proxy that adds a prefix, and a forged Host or X-Forwarded-* header cannot
// put anything into it. html/template escapes the URLs of the assets for their
// attribute (and refuses a javascript: URL).
var graphiqlTemplate = template.Must(template.New("graphiql").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>GraphiQL</title>
<style>
html, body { height: 100%; margin: 0; overflow: hidden; width: 100%; }
#graphiql { height: 100vh; }
</style>
<link rel="stylesheet" href="{{.CSS.URL}}"{{.CSS.Attrs}}>
</head>
<body>
<div id="graphiql">Loading GraphiQL...</div>
<script src="{{.React.URL}}"{{.React.Attrs}}></script>
<script src="{{.ReactDOM.URL}}"{{.ReactDOM.Attrs}}></script>
<script src="{{.JS.URL}}"{{.JS.Attrs}}></script>
<script>
(function () {
  var subscriptions = {{if .Subscriptions}}true{{else}}false{{end}};
  var root = document.getElementById("graphiql");
  if (!window.React || !window.ReactDOM || !window.GraphiQL) {
    root.textContent = "GraphiQL could not be loaded: its scripts did not load from the CDN. " +
      "Check the network and the content security policy, or serve the files yourself (graphql.GraphiQLAssets).";
    return;
  }
  var loc = window.location;
  var options = { url: loc.origin + loc.pathname };
  if (subscriptions) {
    options.subscriptionUrl = (loc.protocol === "https:" ? "wss://" : "ws://") + loc.host + loc.pathname;
  }
  var fetcher = window.GraphiQL.createFetcher(options);
  window.ReactDOM.createRoot(root).render(
    window.React.createElement(window.GraphiQL, { fetcher: fetcher, defaultEditorToolsVisibility: true })
  );
})();
</script>
</body>
</html>
`))

// newGraphiQL renders the page for the options of a mounting: nil when GraphiQL is off.
func newGraphiQL(cfg *mountConfig) func(req *fastapi.Request) (any, bool) {
	if !cfg.graphiqlOn() {
		return nil
	}
	d := graphiqlData{
		CSS: assetGraphiQLCSS.page(), React: assetReact.page(), ReactDOM: assetReactDOM.page(), JS: assetGraphiQLJS.page(),
		Subscriptions: cfg.websocket,
	}
	if cfg.graphiqlJS != "" {
		d.JS = pageAsset{URL: cfg.graphiqlJS}
	}
	if cfg.graphiqlCSS != "" {
		d.CSS = pageAsset{URL: cfg.graphiqlCSS}
	}
	var b strings.Builder
	if err := graphiqlTemplate.Execute(&b, d); err != nil {
		// Only a template or data error can fail here, and both are fixed.
		panic("graphql: GraphiQL page: " + err.Error())
	}
	page := b.String()
	return func(*fastapi.Request) (any, bool) {
		resp := fastapi.NewHTMLResponse(200, page)
		resp.Headers = http.Header{
			// The page is not meant to be framed: GraphiQL itself is not embedded, and a
			// page of another origin that frames it could be used to click through the
			// operations that the user's session may run (clickjacking). Both headers
			// say it, for the browsers that know only one of them.
			"X-Frame-Options":         {"DENY"},
			"Content-Security-Policy": {"frame-ancestors 'none'"},
		}
		return resp, true
	}
}
