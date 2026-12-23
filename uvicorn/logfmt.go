package uvicorn

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The formatters of Python's logging as uvicorn uses them (uvicorn/logging.py):
// logging.Formatter, ColourizedFormatter, DefaultFormatter and AccessFormatter.

type fmtKind int

const (
	fmtPlain   fmtKind = iota // logging.Formatter
	fmtColour                 // uvicorn.logging.ColourizedFormatter
	fmtDefault                // uvicorn.logging.DefaultFormatter
	fmtAccess                 // uvicorn.logging.AccessFormatter
)

// accessInfo is the arguments of an access record (uvicorn: record.args).
type accessInfo struct {
	clientAddr, method, path, httpVersion string
	status                                int
}

// logRecord is one log call as the formatters see it.
type logRecord struct {
	name     string
	level    int
	msg      string // the message
	colorMsg string // extra={"color_message": ...}; used when colors are on
	access   *accessInfo
	clock    func() time.Time // the time source; read only when a format asks for the time
	t        time.Time
}

// when is the time of the record (%(asctime)s), read from the clock once.
func (r *logRecord) when() time.Time {
	if r.t.IsZero() && r.clock != nil {
		r.t = r.clock()
	}
	return r.t
}

// fmtSeg is a piece of a "%(name)s" style format: literal text, or a field.
type fmtSeg struct {
	lit   string
	field string // "" for a literal
	goFmt string // the fmt verb for the field, "" for the plain %s / %d
	verb  byte   // 's' or 'd'
}

// fieldVerbs lists the record attributes that a format may use and whether
// they take %d (Python: only numbers do).
var fieldVerbs = map[string]string{
	"asctime":      "s",
	"levelname":    "s",
	"levelno":      "sd",
	"levelprefix":  "s",
	"message":      "s",
	"msg":          "s",
	"name":         "s",
	"process":      "sd",
	"processName":  "s",
	"client_addr":  "s",
	"request_line": "s",
	"status_code":  "s",
}

const (
	defaultFormat = "%(levelprefix)s %(message)s"
	accessFormat  = `%(levelprefix)s %(client_addr)s - "%(request_line)s" %(status_code)s`
)

// parseFormat parses a "%(name)s" format (logging.PercentStyle with
// validation). Flags - + space and 0, a width and a precision are supported,
// as are the conversions s and d; "*" widths are not.
func parseFormat(format string) ([]fmtSeg, error) {
	var segs []fmtSeg
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			segs = append(segs, fmtSeg{lit: lit.String()})
			lit.Reset()
		}
	}
	fields := 0
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c != '%' {
			lit.WriteByte(c)
			continue
		}
		i++
		if i >= len(format) {
			return nil, fmt.Errorf("invalid format %q: ends with a lone %%", format)
		}
		if format[i] == '%' {
			lit.WriteByte('%')
			continue
		}
		if format[i] != '(' {
			return nil, fmt.Errorf("invalid format %q: only %%(name)s style fields are supported", format)
		}
		end := strings.IndexByte(format[i:], ')')
		if end < 0 {
			return nil, fmt.Errorf("invalid format %q: unterminated %%(", format)
		}
		name := format[i+1 : i+end]
		i += end + 1
		flags, width, prec := "", "", ""
		for i < len(format) && strings.IndexByte("-+ 0", format[i]) >= 0 {
			flags += string(format[i])
			i++
		}
		for i < len(format) && format[i] >= '0' && format[i] <= '9' {
			width += string(format[i])
			i++
		}
		hasPrec := false
		if i < len(format) && format[i] == '.' {
			hasPrec = true
			i++
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				prec += string(format[i])
				i++
			}
		}
		if len(width) > 4 || len(prec) > 4 {
			return nil, fmt.Errorf("invalid format %q: width or precision too large", format)
		}
		if i >= len(format) || (format[i] != 's' && format[i] != 'd') {
			return nil, fmt.Errorf("invalid format %q: the conversion of %%(%s) must be s or d (no * widths, no other conversions)", format, name)
		}
		verb := format[i]
		verbs, ok := fieldVerbs[name]
		if !ok {
			return nil, fmt.Errorf("invalid format %q: the field %%(%s) is not supported", format, name)
		}
		if strings.IndexByte(verbs, verb) < 0 {
			return nil, fmt.Errorf("invalid format %q: %%(%s) cannot be formatted with %%%c", format, name, verb)
		}
		seg := fmtSeg{field: name, verb: verb}
		if flags != "" || width != "" || hasPrec {
			seg.goFmt = "%" + flags + width
			if hasPrec {
				seg.goFmt += "." + prec
			}
			seg.goFmt += string(verb)
		}
		flush()
		segs = append(segs, seg)
		fields++
	}
	flush()
	if fields == 0 {
		return nil, fmt.Errorf("invalid format %q: it has no %%(name)s field", format)
	}
	return segs, nil
}

// formatter is a Python logging.Formatter.
type formatter struct {
	kind      fmtKind
	segs      []fmtSeg
	datefmt   string
	useColors bool // resolved: colourized kinds only
	// plain is what an AccessFormatter uses for a record that is not an
	// access record (Python would raise there).
	plain []fmtSeg
	pid   int
}

// newFormatter builds a formatter. colors is the resolved use_colors.
func newFormatter(kind fmtKind, segs []fmtSeg, datefmt string, colors bool) *formatter {
	f := &formatter{kind: kind, segs: segs, datefmt: datefmt, useColors: colors, pid: os.Getpid()}
	if kind == fmtAccess {
		f.plain, _ = parseFormat(defaultFormat)
	}
	return f
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(" ", n)
}

const ansiReset = "\x1b[0m"

// ansiStyle is uvicorn._ansi.style.
func ansiStyle(text string, fg int, bold bool) string {
	var b strings.Builder
	if fg != 0 {
		b.WriteString("\x1b[" + strconv.Itoa(fg) + "m")
	}
	if bold {
		b.WriteString("\x1b[1m")
	}
	b.WriteString(text)
	b.WriteString(ansiReset)
	return b.String()
}

// levelColor is ColourizedFormatter.level_name_colors; 0 is "no color".
func levelColor(level int) int {
	switch level {
	case levelTrace:
		return 34 // blue
	case levelDebug:
		return 36 // cyan
	case levelInfo:
		return 32 // green
	case levelWarning:
		return 33 // yellow
	case levelError:
		return 31 // red
	case levelCritical:
		return 91 // bright_red
	}
	return 0
}

// statusColor is AccessFormatter.status_code_colours by the hundreds digit.
func statusColor(status int) int {
	switch status / 100 {
	case 1:
		return 97 // bright_white
	case 2:
		return 32
	case 3:
		return 33
	case 4:
		return 31
	case 5:
		return 91
	}
	return 0
}

// format renders rec (Formatter.format: the message through formatMessage).
func (f *formatter) format(rec *logRecord) string {
	levelname := levelName(rec.level)
	message := rec.msg
	prefixName := levelname
	colourized := f.kind != fmtPlain
	if colourized && f.useColors {
		if c := levelColor(rec.level); c != 0 {
			prefixName = ansiStyle(levelname, c, false)
		}
		if rec.colorMsg != "" {
			message = rec.colorMsg
		}
	}
	levelprefix := prefixName + ":" + spaces(8-len(levelname))

	segs := f.segs
	var clientAddr, requestLine, statusCode string
	if f.kind == fmtAccess {
		if rec.access == nil {
			segs = f.plain
		} else {
			a := rec.access
			clientAddr = a.clientAddr
			requestLine = a.method + " " + a.path + " HTTP/" + a.httpVersion
			statusCode = strconv.Itoa(a.status) + " " + statusPhrase(a.status)
			if f.useColors {
				requestLine = ansiStyle(requestLine, 0, true)
				if c := statusColor(a.status); c != 0 {
					statusCode = ansiStyle(statusCode, c, false)
				}
			}
		}
	}

	var b strings.Builder
	for _, s := range segs {
		if s.field == "" {
			b.WriteString(s.lit)
			continue
		}
		var v any
		switch s.field {
		case "asctime":
			v = f.asctime(rec.when())
		case "levelname":
			v = levelname
		case "levelno":
			v = rec.level
		case "levelprefix":
			v = levelprefix
		case "message", "msg":
			v = message
			if s.field == "msg" {
				v = rec.msg
			}
		case "name":
			v = rec.name
		case "process":
			v = f.pid
		case "processName":
			v = "MainProcess"
		case "client_addr":
			v = clientAddr
		case "request_line":
			v = requestLine
		case "status_code":
			v = statusCode
		}
		switch {
		case s.goFmt != "":
			fmt.Fprintf(&b, s.goFmt, v)
		case s.verb == 'd':
			fmt.Fprintf(&b, "%d", v)
		default:
			if str, ok := v.(string); ok {
				b.WriteString(str)
			} else {
				fmt.Fprint(&b, v)
			}
		}
	}
	return b.String()
}

// asctime is Formatter.formatTime.
func (f *formatter) asctime(t time.Time) string {
	if f.datefmt != "" {
		s, _ := strftime(t, f.datefmt)
		return s
	}
	return fmt.Sprintf("%s,%03d", t.Format("2006-01-02 15:04:05"), t.Nanosecond()/1_000_000)
}

// strftime formats t with the C directives that datefmt may use: %Y %y %m %d
// %H %M %S %I %p %j %a %A %b %B %z %Z and %%. Any other directive is an error,
// which parseLogConfig reports at load time.
func strftime(t time.Time, layout string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(layout); i++ {
		c := layout[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(layout) {
			return "", fmt.Errorf("datefmt %q ends with a lone %%", layout)
		}
		switch layout[i] {
		case 'Y':
			b.WriteString(t.Format("2006"))
		case 'y':
			b.WriteString(t.Format("06"))
		case 'm':
			b.WriteString(t.Format("01"))
		case 'd':
			b.WriteString(t.Format("02"))
		case 'H':
			b.WriteString(t.Format("15"))
		case 'M':
			b.WriteString(t.Format("04"))
		case 'S':
			b.WriteString(t.Format("05"))
		case 'I':
			b.WriteString(t.Format("03"))
		case 'p':
			b.WriteString(t.Format("PM"))
		case 'j':
			fmt.Fprintf(&b, "%03d", t.YearDay())
		case 'a':
			b.WriteString(t.Format("Mon"))
		case 'A':
			b.WriteString(t.Format("Monday"))
		case 'b':
			b.WriteString(t.Format("Jan"))
		case 'B':
			b.WriteString(t.Format("January"))
		case 'z':
			b.WriteString(t.Format("-0700"))
		case 'Z':
			b.WriteString(t.Format("MST"))
		case '%':
			b.WriteByte('%')
		default:
			return "", fmt.Errorf("datefmt %q: the directive %%%c is not supported (supported: Y y m d H M S I p j a A b B z Z %%)", layout, layout[i])
		}
	}
	return b.String(), nil
}

// safeText makes untrusted text (a request line, a panic value, an error from a
// client) safe to put in one log line: control characters (C0, DEL, C1), the
// Unicode line and paragraph separators and invalid UTF-8 become escapes, so
// neither a newline that forges a second record nor a terminal escape sequence
// can get through. \n, \r and \t are written as such.
func safeText(s string) string { return escapeText(s, false) }

// safeMessage is safeText for a message that may span lines (a traceback): \n
// and \t stay.
func safeMessage(s string) string { return escapeText(s, true) }

func escapeText(s string, keepLines bool) string {
	clean := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x7f {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case (r == '\n' || r == '\t') && keepLines:
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			fmt.Fprintf(&b, `\x%02x`, r)
		case r == 0x2028 || r == 0x2029:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}
