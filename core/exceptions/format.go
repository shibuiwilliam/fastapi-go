package exceptions

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// validationText is FastAPI's ValidationException.__str__:
//
//	2 validation errors:
//	  {'type': 'missing', 'loc': ('query', 'q'), 'msg': 'Field required', 'input': None}
//	  ...
//	  Endpoint: GET /items/{item_id}
func validationText(errs []schema.ErrorDetail, ep EndpointContext) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(errs)))
	b.WriteString(" validation error")
	if len(errs) != 1 {
		b.WriteByte('s')
	}
	b.WriteString(":\n")
	for i := range errs {
		b.WriteString("  ")
		writeErrorDict(&b, &errs[i])
		b.WriteByte('\n')
	}
	switch {
	case ep.File != "" && ep.Line != 0 && ep.Function != "":
		fmt.Fprintf(&b, "  File \"%s\", line %d, in %s", ep.File, ep.Line, ep.Function)
		if ep.Path != "" {
			b.WriteString("\n    " + ep.Path)
		}
	case ep.Path != "":
		b.WriteString("  Endpoint: " + ep.Path)
	}
	return strings.TrimRight(b.String(), " \t\r\n\f\v")
}

// writeErrorDict writes an error the way str() of pydantic's error dict shows it.
func writeErrorDict(b *strings.Builder, d *schema.ErrorDetail) {
	b.WriteString("{'type': ")
	b.WriteString(pyStr(d.Type))
	b.WriteString(", 'loc': (")
	for i, it := range d.Loc {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(pyRepr(it))
	}
	if len(d.Loc) == 1 {
		b.WriteByte(',')
	}
	b.WriteString("), 'msg': ")
	b.WriteString(pyStr(d.Msg))
	b.WriteString(", 'input': ")
	b.WriteString(pyRepr(d.Input))
	if len(d.Ctx) > 0 {
		b.WriteString(", 'ctx': ")
		b.WriteString(pyRepr(d.Ctx))
	}
	b.WriteByte('}')
}

// pyRepr is a small Python repr() for the values of an error: JSON-like values and
// the Go values that stand for them. Anything else is shown with %v.
func pyRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return pyStr(x)
	case []byte:
		return "b" + pyStr(string(x))
	case float64:
		return pyFloat(x)
	case float32:
		return pyFloat(float64(x))
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = pyRepr(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = pyStr(k) + ": " + pyRepr(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x)
	}
	return fmt.Sprintf("%v", v)
}

func pyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".en") {
		s += ".0"
	}
	return s
}

// pyStr is repr() of a str: single quotes unless the text has a single quote and
// no double quote.
func pyStr(s string) string {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	var b strings.Builder
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(q):
			b.WriteByte('\\')
			b.WriteByte(q)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r&0xff)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(q)
	return b.String()
}
