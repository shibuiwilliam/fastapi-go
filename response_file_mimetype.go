package fastapi

import "strings"

// extraMimeTypes are common types that CPython's built-in table lacks (it
// relies on the operating system's mime.types for them, which a Go binary
// cannot count on).
var extraMimeTypes = map[string]string{
	".avif":        "image/avif",
	".heic":        "image/heic",
	".jxl":         "image/jxl",
	".otf":         "font/otf",
	".ttf":         "font/ttf",
	".webmanifest": "application/manifest+json",
	".webp":        "image/webp",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
}

// guessMediaType is mimetypes.guess_type(name)[0] with strict=True: the media
// type for the extension of name, "" when unknown. It follows CPython: the
// suffix map is applied first (".tgz" is ".tar.gz"), then one encoding suffix
// (".gz", ".bz2", ...) is dropped, then the extension is looked up as is and in
// lower case. Unlike Python it never reads the operating system's mime.types,
// so the result does not depend on the machine; extraMimeTypes fills the gap
// for current web formats.
func guessMediaType(name string) string {
	base, ext := splitExt(name)
	for {
		repl, ok := pySuffixMap[ext]
		if !ok {
			break
		}
		base, ext = splitExt(base + repl)
	}
	if pyEncodingsMap[ext] {
		_, ext = splitExt(base)
	}
	if t, ok := pyMimeTypes[ext]; ok {
		return t
	}
	lower := strings.ToLower(ext)
	if t, ok := pyMimeTypes[lower]; ok {
		return t
	}
	return extraMimeTypes[lower]
}

// splitExt is posixpath.splitext: the extension starts at the last dot of the
// final path component, and leading dots of the component do not count.
func splitExt(p string) (root, ext string) {
	sep := strings.LastIndexByte(p, '/')
	dot := strings.LastIndexByte(p, '.')
	if dot > sep {
		for i := sep + 1; i < dot; i++ {
			if p[i] != '.' {
				return p[:dot], p[dot:]
			}
		}
	}
	return p, ""
}
