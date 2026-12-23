package core

import (
	"bufio"
	"fmt"
	"html"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The traceback pages of debug mode (Starlette: ServerErrorMiddleware.debug_response,
// generate_html and generate_plain_text). The page has Starlette's structure, styles
// and class names; the frames are those of the Go stack of the panic, innermost
// first, with the source lines around each frame when the source file can be read.

// debugResponse is ServerErrorMiddleware.debug_response: an HTML page when the
// client accepts text/html, plain text otherwise.
func debugResponse(r *http.Request, pe *srverr.PanicError) responses.Responder {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		return responses.NewHTMLResponse(http.StatusInternalServerError, debugHTML(pe))
	}
	return responses.NewPlainTextResponse(http.StatusInternalServerError, debugText(pe))
}

// panicHeadline is the "Type: message" line of the page (Starlette: the error of
// the template, "RuntimeError: Something went wrong"). An error value is shown with
// its Go type; anything else the way PanicError prints it.
func panicHeadline(pe *srverr.PanicError) string {
	if err, ok := pe.Value.(error); ok {
		return fmt.Sprintf("%T: %v", err, err)
	}
	return pe.Error()
}

// stackFrame is one frame of a Go stack.
type stackFrame struct {
	fn   string
	file string
	line int
}

// parseStack reads the text of runtime/debug.Stack into frames, innermost first,
// and drops the frames of the panic machinery and of this package that recovered
// it, so that the first frame is the one that panicked. The "created by" frame of
// the goroutine is not included.
func parseStack(stack []byte) []stackFrame {
	lines := strings.Split(strings.TrimSpace(string(stack)), "\n")
	var frames []stackFrame
	for i := 1; i < len(lines); i++ { // line 0 is "goroutine N [running]:"
		fn := lines[i]
		if strings.HasPrefix(fn, "\t") || strings.HasPrefix(fn, "...") {
			continue
		}
		if strings.HasPrefix(fn, "created by ") {
			break
		}
		f := stackFrame{fn: strings.TrimSpace(fn)}
		if i+1 < len(lines) && strings.HasPrefix(lines[i+1], "\t") {
			loc := strings.TrimSpace(lines[i+1])
			if k := strings.LastIndex(loc, " +0x"); k >= 0 {
				loc = loc[:k]
			}
			if k := strings.LastIndexByte(loc, ':'); k >= 0 {
				f.file = loc[:k]
				f.line, _ = strconv.Atoi(loc[k+1:])
			}
			i++
		}
		frames = append(frames, f)
	}
	// The panic itself: after the last "panic(...)" frame (an outer layer may have
	// recovered and raised again; the original panic is the deepest), skip the
	// runtime helpers that raised it.
	start := 0
	for i, f := range frames {
		if strings.HasPrefix(f.fn, "panic(") {
			start = i + 1
		}
	}
	if start == 0 {
		for start < len(frames) && (strings.HasPrefix(frames[start].fn, "runtime/debug.Stack") ||
			strings.Contains(frames[start].fn, "/internal/srverr.") || strings.HasPrefix(frames[start].fn, "github.com/shibuiwilliam/fastapi-go/core.handleServerError")) {
			start++
		}
	}
	for start < len(frames) && (strings.HasPrefix(frames[start].fn, "runtime.panic") ||
		strings.HasPrefix(frames[start].fn, "runtime.sigpanic") || strings.HasPrefix(frames[start].fn, "runtime.goPanic")) {
		start++
	}
	frames = frames[start:]
	for i := range frames {
		frames[i].fn = funcName(frames[i].fn)
	}
	return frames
}

// funcName drops the argument list that a stack line shows after the name:
// "pkg.(*T).Method(0x1, {0x2, 0x3})" is "pkg.(*T).Method".
func funcName(s string) string {
	if !strings.HasSuffix(s, ")") {
		return s
	}
	depth := 0
	for i := len(s) - 1; i >= 0; i-- {
		switch s[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return s[:i]
			}
		}
	}
	return s
}

// debugText is generate_plain_text: the headline and the stack, innermost first.
func debugText(pe *srverr.PanicError) string {
	var b strings.Builder
	b.WriteString(panicHeadline(pe))
	b.WriteString("\n\n")
	for _, f := range parseStack(pe.Stack) {
		b.WriteString(f.fn)
		b.WriteString("\n\t")
		b.WriteString(f.file)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(f.line))
		b.WriteByte('\n')
	}
	return b.String()
}

// debugHTML is generate_html: the template of Starlette with one block per frame.
// The first frame is expanded and the others are collapsed.
func debugHTML(pe *srverr.PanicError) string {
	var frames strings.Builder
	for i, f := range parseStack(pe.Stack) {
		frames.WriteString(frameHTML(f, i > 0))
	}
	var b strings.Builder
	b.WriteString("\n<html>\n    <head>\n        <style type='text/css'>\n            ")
	b.WriteString(debugStyles)
	b.WriteString("\n        </style>\n        <title>FastAPI Go Debugger</title>\n    </head>\n    <body>\n        <h1>500 Server Error</h1>\n        <h2>")
	b.WriteString(html.EscapeString(panicHeadline(pe)))
	b.WriteString("</h2>\n        <div class=\"traceback-container\">\n            <p class=\"traceback-title\">Traceback</p>\n            <div>")
	b.WriteString(frames.String())
	b.WriteString("</div>\n        </div>\n        ")
	b.WriteString(debugJS)
	b.WriteString("\n    </body>\n</html>\n")
	return b.String()
}

// frameHTML is generate_frame_html (FRAME_TEMPLATE).
func frameHTML(f stackFrame, collapsed bool) string {
	id := html.EscapeString(f.file) + "-" + strconv.Itoa(f.line)
	button, class := "&#8210;", ""
	if collapsed {
		button, class = "+", "collapsed"
	}
	return fmt.Sprintf(`
<div>
    <p class="frame-title">File <span class="frame-filename">%s</span>,
    line <i>%d</i>,
    in <b>%s</b>
    <span class="collapse-btn" data-frame-id="%s" onclick="collapse(this)">%s</span>
    </p>
    <div id="%s" class="source-code %s">%s</div>
</div>
`, html.EscapeString(f.file), f.line, html.EscapeString(f.fn), id, button, id, class, sourceContext(f))
}

// sourceContext shows the source lines around the frame (Starlette: the code
// context of inspect.getinnerframes, 7 lines, the frame's line highlighted), or
// nothing when the file cannot be read.
func sourceContext(f stackFrame) string {
	const ctxLines = 7
	if f.file == "" || f.line <= 0 {
		return ""
	}
	file, err := os.Open(f.file)
	if err != nil {
		return ""
	}
	defer file.Close()
	from := max(1, f.line-ctxLines/2)
	to := f.line + ctxLines/2
	var b strings.Builder
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; sc.Scan() && n <= to; n++ {
		if n < from {
			continue
		}
		line := strings.ReplaceAll(html.EscapeString(strings.TrimRight(sc.Text(), "\r")), " ", "&nbsp")
		if n == f.line {
			fmt.Fprintf(&b, "\n<p class=\"center-line\"><span class=\"frame-line center-line\">\n<span class=\"lineno\">%d.</span> %s</span></p>\n", n, line)
		} else {
			fmt.Fprintf(&b, "\n<p><span class=\"frame-line\">\n<span class=\"lineno\">%d.</span> %s</span></p>\n", n, line)
		}
	}
	return b.String()
}

const debugStyles = `p {
    color: #211c1c;
}
.traceback-container {
    border: 1px solid #038BB8;
}
.traceback-title {
    background-color: #038BB8;
    color: lemonchiffon;
    padding: 12px;
    font-size: 20px;
    margin-top: 0px;
}
.frame-line {
    padding-left: 10px;
    font-family: monospace;
}
.frame-filename {
    font-family: monospace;
}
.center-line {
    background-color: #038BB8;
    color: #f9f6e1;
    padding: 5px 0px 5px 5px;
}
.lineno {
    margin-right: 5px;
}
.frame-title {
    font-weight: unset;
    padding: 10px 10px 10px 10px;
    background-color: #E4F4FD;
    margin-right: 10px;
    color: #191f21;
    font-size: 17px;
    border: 1px solid #c7dce8;
}
.collapse-btn {
    float: right;
    padding: 0px 5px 1px 5px;
    border: solid 1px #96aebb;
    cursor: pointer;
}
.collapsed {
  display: none;
}
.source-code {
  font-family: courier;
  font-size: small;
  padding-bottom: 10px;
}
`

const debugJS = `
<script type="text/javascript">
    function collapse(element){
        const frameId = element.getAttribute("data-frame-id");
        const frame = document.getElementById(frameId);

        if (frame.classList.contains("collapsed")){
            element.innerHTML = "&#8210;";
            frame.classList.remove("collapsed");
        } else {
            element.innerHTML = "+";
            frame.classList.add("collapsed");
        }
    }
</script>
`
