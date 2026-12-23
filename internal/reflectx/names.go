package reflectx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// SnakeCase converts a Go identifier to snake_case: "readItem" -> "read_item",
// "ItemID" -> "item_id", "HTTPServer" -> "http_server", "XToken" -> "x_token".
//
// A word boundary is inserted before an upper-case letter when the previous
// character is a lower-case letter or a digit, or when the previous character
// is upper case and the next one is lower case (the end of an acronym), except
// that a single "s" ending the word is the acronym's plural and stays attached:
// "IDs" -> "ids", "TraceIDs" -> "trace_ids", "URLs" -> "urls". A name whose
// first letter is a one-letter word is split after it: "ETag" -> "e_tag", so
// the HTTP header ETag needs an explicit tag (`header:"etag"`).
// Existing underscores and other characters are kept; no doubled underscore is
// introduced. Letters without case (CJK, for example) never start a boundary.
func SnakeCase(s string) string {
	return convertCase(s, '_')
}

// KebabCase converts a Go identifier to kebab-case: "XToken" -> "x-token".
// Underscores are converted to hyphens as well ("x_token" -> "x-token"), which
// is how FastAPI derives a Header() alias (convert_underscores=True).
func KebabCase(s string) string {
	return strings.ReplaceAll(SnakeCase(s), "_", "-")
}

func convertCase(s string, sep byte) string {
	if s == "" {
		return ""
	}
	// Fast path: nothing upper-case or non-ASCII, so nothing to convert.
	needs := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf || (c >= 'A' && c <= 'Z') {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i, r := range rs {
		if unicode.IsUpper(r) && i > 0 {
			prev := rs[i-1]
			boundary := false
			switch {
			case unicode.IsLower(prev) || unicode.IsDigit(prev):
				boundary = true
			case unicode.IsUpper(prev) && i+1 < len(rs) && unicode.IsLower(rs[i+1]):
				// The end of an acronym ("HTTPServer" -> "http_server"), except
				// for its plural: a single "s" that ends the word keeps the
				// acronym whole ("IDs" -> "ids", "TraceIDs" -> "trace_ids").
				plural := rs[i+1] == 's' && (i+2 == len(rs) || unicode.IsUpper(rs[i+2]) || unicode.IsDigit(rs[i+2]))
				boundary = !plural
			}
			if boundary {
				b.WriteByte(sep)
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// isPyWord reports whether r matches Python's \w for str patterns: a letter,
// a number, or an underscore.
func isPyWord(r rune) bool {
	if r < utf8.RuneSelf {
		return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// ReplaceNonWord is re.sub(r"\W", "_", s): every character that is not a
// Unicode word character (letter, number or underscore) becomes "_".
// FastAPI uses it in generate_unique_id.
func ReplaceNonWord(s string) string {
	clean := true
	for _, r := range s {
		if !isPyWord(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isPyWord(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// UniqueID is FastAPI's generate_unique_id: re.sub(r"\W", "_", name+pathFormat)
// + "_" + method.lower(). pathFormat is the path with convertors removed
// ("/items/{item_id}"). Example: read_item, /items/{item_id}, GET ->
// "read_item_items__item_id__get".
func UniqueID(name, pathFormat, method string) string {
	return ReplaceNonWord(name+pathFormat) + "_" + strings.ToLower(method)
}

// SummaryFromName is FastAPI's default operation summary:
// name.replace("_", " ").title() ("read_item" -> "Read Item").
func SummaryFromName(name string) string {
	return Title(strings.ReplaceAll(name, "_", " "))
}

// TitleFromName is FastAPI's default title for a parameter or body field:
// name.replace("_", " ").title(). It is the same computation as
// SummaryFromName.
func TitleFromName(name string) string { return SummaryFromName(name) }

// PathParamNames is FastAPI's get_path_param_names: the matches of
// re.findall("{(.*?)}", path) in first-seen order without duplicates.
// FastAPI returns a set; the order here is for determinism. The text between the
// braces is returned as written, so "{file_path:path}" yields "file_path:path".
func PathParamNames(path string) []string {
	var out []string
	seen := map[string]struct{}{}
	for i := 0; i < len(path); i++ {
		if path[i] != '{' {
			continue
		}
		j := strings.IndexByte(path[i+1:], '}')
		if j < 0 {
			break
		}
		name := path[i+1 : i+1+j]
		if strings.IndexByte(name, '\n') >= 0 {
			// "." does not match a newline; the match attempt at this "{" fails.
			continue
		}
		if _, dup := seen[name]; !dup {
			seen[name] = struct{}{}
			out = append(out, name)
		}
		i += 1 + j
	}
	return out
}

// Title is Python's str.title(): the first cased character of every run of
// cased characters is title-cased and the rest are lower-cased, using the full
// (possibly multi-character) case mappings and the final-sigma rule.
// Examples: "item2x" -> "Item2X", "they're" -> "They'Re", "straße" -> "Straße".
func Title(s string) string {
	if s == "" {
		return ""
	}
	rs := []rune(s)
	out := make([]rune, 0, len(rs)+2)
	prevCased := false
	for i, r := range rs {
		if prevCased {
			out = appendLowerFull(out, rs, i)
		} else {
			out = appendTitleFull(out, r)
		}
		prevCased = isCased(r)
	}
	return string(out)
}

func isCased(r rune) bool {
	if r < utf8.RuneSelf {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

// isCaseIgnorable approximates the Unicode Case_Ignorable property: general
// categories Mn, Me, Cf, Lm, Sk and the Word_Break MidLetter, MidNumLet and
// Single_Quote characters.
func isCaseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', 0x00B7, 0x0387, 0x055F, 0x05F4, 0x2018, 0x2019, 0x2024, 0x2027,
		0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

func appendLowerFull(out, rs []rune, i int) []rune {
	switch r := rs[i]; r {
	case 0x0130: // LATIN CAPITAL LETTER I WITH DOT ABOVE
		return append(out, 'i', 0x0307)
	case 0x03A3: // GREEK CAPITAL LETTER SIGMA
		if isFinalSigma(rs, i) {
			return append(out, 0x03C2)
		}
		return append(out, 0x03C3)
	default:
		return append(out, unicode.ToLower(r))
	}
}

// isFinalSigma implements the Final_Sigma context of CPython's
// handle_capital_sigma: preceded by a cased letter (ignoring case-ignorable
// characters) and not followed by one.
func isFinalSigma(rs []rune, i int) bool {
	j := i - 1
	for ; j >= 0; j-- {
		if !isCaseIgnorable(rs[j]) {
			break
		}
	}
	if j < 0 || !isCased(rs[j]) {
		return false
	}
	for j = i + 1; j < len(rs); j++ {
		if !isCaseIgnorable(rs[j]) {
			break
		}
	}
	return j == len(rs) || !isCased(rs[j])
}

func appendTitleFull(out []rune, r rune) []rune {
	if r < utf8.RuneSelf {
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		return append(out, r)
	}
	if m, ok := titleSpecial[r]; ok {
		return append(out, []rune(m)...)
	}
	return append(out, unicode.ToTitle(r))
}

// titleSpecial holds the unconditional multi-character title-case mappings
// of Unicode SpecialCasing.txt.
var titleSpecial = map[rune]string{
	0x00DF: "Ss",
	0x0149: "ʼN",
	0x01F0: "J̌",
	0x0390: "Ϊ́",
	0x03B0: "Ϋ́",
	0x0587: "Եւ",
	0x1E96: "H̱",
	0x1E97: "T̈",
	0x1E98: "W̊",
	0x1E99: "Y̊",
	0x1E9A: "Aʾ",
	0x1F50: "Υ̓",
	0x1F52: "Υ̓̀",
	0x1F54: "Υ̓́",
	0x1F56: "Υ̓͂",
	0x1FB2: "Ὰͅ",
	0x1FB4: "Άͅ",
	0x1FB6: "Α͂",
	0x1FB7: "ᾼ͂",
	0x1FC2: "Ὴͅ",
	0x1FC4: "Ήͅ",
	0x1FC6: "Η͂",
	0x1FC7: "ῌ͂",
	0x1FD2: "Ϊ̀",
	0x1FD3: "Ϊ́",
	0x1FD6: "Ι͂",
	0x1FD7: "Ϊ͂",
	0x1FE2: "Ϋ̀",
	0x1FE3: "Ϋ́",
	0x1FE4: "Ρ̓",
	0x1FE6: "Υ͂",
	0x1FE7: "Ϋ͂",
	0x1FF2: "Ὼͅ",
	0x1FF4: "Ώͅ",
	0x1FF6: "Ω͂",
	0x1FF7: "ῼ͂",
	0xFB00: "Ff",
	0xFB01: "Fi",
	0xFB02: "Fl",
	0xFB03: "Ffi",
	0xFB04: "Ffl",
	0xFB05: "St",
	0xFB06: "St",
	0xFB13: "Մն",
	0xFB14: "Մե",
	0xFB15: "Մի",
	0xFB16: "Վն",
	0xFB17: "Մխ",
}
