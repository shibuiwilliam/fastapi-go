package responses

import (
	"math"
	"slices"
	"strings"
)

// maxFileRanges is FileResponse.max_ranges: a Range header with more ranges
// than this is ignored and the whole file is sent.
const maxFileRanges = 100

// byteRange is a half-open byte range [start, end) of a file.
type byteRange struct{ start, end int64 }

// rangeKind is the outcome class of parseRangeHeader.
type rangeKind int

const (
	// rangeOK: the returned ranges are valid, sorted and merged.
	rangeOK rangeKind = iota
	// rangeIgnored: too many ranges; send the whole file with 200.
	rangeIgnored
	// rangeMalformed: answer 400 with the message.
	rangeMalformed
	// rangeNotSatisfiable: answer 416 with "Content-Range: bytes */size".
	rangeNotSatisfiable
)

type rangeOutcome struct {
	kind rangeKind
	msg  string // the 400 body for rangeMalformed
}

// pyIsSpace is str.isspace for a Latin-1 character. Starlette decodes header
// values as Latin-1, so every byte of the header is one character.
func pyIsSpace(c byte) bool {
	return c == ' ' || (c >= '\t' && c <= '\r') || (c >= 0x1c && c <= 0x1f) || c == 0x85 || c == 0xa0
}

// pyStrip is str.strip() for a Latin-1 string.
func pyStrip(s string) string {
	for s != "" && pyIsSpace(s[0]) {
		s = s[1:]
	}
	for s != "" && pyIsSpace(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

// intClamp bounds the numbers parsePyInt returns. Python's integers have no
// limit; every comparison the range logic makes against a file size is the
// same for any value this large.
const intClamp = 1 << 61

// maxIntDigits is CPython's default int_max_str_digits: int() of a longer
// decimal string raises ValueError, which the range parser treats as "not a
// number".
const maxIntDigits = 4300

// parsePyInt is int(s) for a decimal Latin-1 string without surrounding
// whitespace: an optional sign, then digits with single underscores between
// them. Values beyond +-intClamp are clamped. ok is false where Python raises
// ValueError.
func parsePyInt(s string) (v int64, ok bool) {
	if s == "" {
		return 0, false
	}
	i, neg := 0, false
	if s[0] == '+' || s[0] == '-' {
		neg = s[0] == '-'
		i = 1
	}
	digits := 0
	needDigit := true
	for ; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			d := int64(c - '0')
			if v > (intClamp-d)/10 {
				v = intClamp
			} else {
				v = v*10 + d
			}
			digits++
			needDigit = false
		case c == '_' && !needDigit:
			needDigit = true
		default:
			return 0, false
		}
	}
	if needDigit || digits > maxIntDigits {
		return 0, false
	}
	if neg {
		v = -v
	}
	return v, true
}

// asciiEqualFold reports whether s equals the lowercase ASCII string lower,
// ignoring ASCII case in s.
func asciiEqualFold(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// parseRangeHeader is FileResponse._parse_range_header: the ranges a Range
// header asks of a file of the given size, as sorted, merged half-open
// intervals. Like the original it tolerates garbage between the commas (parts
// that are not "start-end" with numbers are skipped) and only complains when
// nothing usable is left.
//
// The header is treated as a Latin-1 string, as Starlette decodes it: each byte
// is one character.
func parseRangeHeader(header string, size int64) ([]byteRange, rangeOutcome) {
	units, rest, found := strings.Cut(header, "=")
	if !found {
		return nil, rangeOutcome{rangeMalformed, "Malformed range header."}
	}
	if !asciiEqualFold(pyStrip(units), "bytes") {
		return nil, rangeOutcome{rangeMalformed, "Only support bytes range"}
	}
	if strings.Count(rest, ",")+1 > maxFileRanges {
		return nil, rangeOutcome{kind: rangeIgnored}
	}
	ranges := parseRanges(rest, size)
	if len(ranges) == 0 {
		return nil, rangeOutcome{rangeMalformed, "Range header: range must be requested"}
	}
	for _, r := range ranges {
		if r.start < 0 || r.start >= size {
			return nil, rangeOutcome{kind: rangeNotSatisfiable}
		}
	}
	for _, r := range ranges {
		if r.start >= r.end {
			return nil, rangeOutcome{rangeMalformed, "Range header: start must be less than end"}
		}
	}
	if len(ranges) == 1 {
		return ranges, rangeOutcome{}
	}
	// Merge overlapping and adjacent ranges.
	slices.SortFunc(ranges, func(a, b byteRange) int {
		if a.start != b.start {
			if a.start < b.start {
				return -1
			}
			return 1
		}
		switch {
		case a.end < b.end:
			return -1
		case a.end > b.end:
			return 1
		}
		return 0
	})
	out := ranges[:1]
	for _, r := range ranges[1:] {
		last := &out[len(out)-1]
		if r.start <= last.end {
			last.end = max(last.end, r.end)
		} else {
			out = append(out, r)
		}
	}
	return out, rangeOutcome{}
}

// parseRanges is FileResponse._parse_ranges: the "start-end" parts of a
// comma-separated list, in order, with a missing end meaning the end of the
// file, a missing start meaning "the last N bytes", and the inclusive end
// converted to an exclusive one. Unusable parts are skipped.
func parseRanges(list string, size int64) []byteRange {
	var ranges []byteRange
	for {
		part, rest, more := strings.Cut(list, ",")
		if part = pyStrip(part); part != "" && part != "-" {
			if startStr, endStr, ok := strings.Cut(part, "-"); ok {
				if r, ok := parseRangePart(pyStrip(startStr), pyStrip(endStr), size); ok {
					if ranges == nil {
						ranges = make([]byteRange, 0, 2)
					}
					ranges = append(ranges, r)
				}
			}
		}
		if !more {
			return ranges
		}
		list = rest
	}
}

func parseRangePart(startStr, endStr string, size int64) (byteRange, bool) {
	if startStr == "" {
		n, ok := parsePyInt(endStr)
		if !ok {
			return byteRange{}, false
		}
		start := size - n
		if n < 0 && start < size { // overflow
			start = math.MaxInt64
		}
		return byteRange{max(start, 0), size}, true
	}
	start, ok := parsePyInt(startStr)
	if !ok {
		return byteRange{}, false
	}
	end := size
	if endStr != "" {
		n, ok := parsePyInt(endStr)
		if !ok {
			return byteRange{}, false
		}
		if n < size {
			end = n + 1
		}
	}
	return byteRange{start, end}, true
}
