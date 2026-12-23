package multipart

import (
	"bytes"
	"fmt"
)

// Limits of python-multipart's MultipartParser that Starlette relies on.
const (
	maxBoundaryLength = 256        // MAX_BOUNDARY_LENGTH
	maxHeaderCount    = 8          // DEFAULT_MAX_HEADER_COUNT, per part
	maxHeaderSize     = 4096 + 128 // DEFAULT_MAX_HEADER_SIZE, per header line (without CRLF)
)

type mpState uint8

const (
	mpStart         mpState = iota // skipping leading CR/LF
	mpStartBoundary                // matching the opening "--boundary"
	mpPreamble                     // skipping text until a "\r\n--boundary" delimiter
	mpPadding                      // after a delimiter and [ \t]: expecting CRLF
	mpHeaders                      // reading part headers
	mpBody                         // reading part data until a delimiter
	mpEnd                          // after the closing delimiter: epilogue is discarded
)

type mpPart struct {
	headers        []Header
	disposition    string
	hasDisposition bool
	name           string
	file           *File
	data           []byte
}

// mpParser is a push parser for multipart/form-data with the accept/reject
// behaviour of python-multipart's MultipartParser as driven by Starlette's
// MultiPartParser. Input arrives in arbitrary chunks; at most a delimiter
// candidate or one header line is carried between chunks, so memory does not
// grow with the body.
//
// Behaviour worth knowing (all verified against python-multipart):
//   - only CRLF line endings are accepted;
//   - the delimiter is "\r\n--boundary" followed by CRLF, "--", or [ \t]+CRLF;
//     anything else is part data;
//   - the CRLF that ends the header block doubles as the delimiter's CRLF, so
//     a part may have an empty body;
//   - a body that ends without the closing delimiter is not an error (the
//     unfinished part is dropped); only a body in which no delimiter was ever
//     found is;
//   - data after the closing delimiter is ignored.
type mpParser struct {
	cfg        *config
	startDelim []byte // "--" + boundary
	delim      []byte // "\r\n--" + boundary

	state mpState
	buf   []byte // bytes carried over from the previous write

	padSeenCR    bool
	padCommitted bool // a delimiter was recognised: bad padding is an error, not preamble

	inLine   bool // the current header line was already counted
	needLF   bool // a header line ended in CR at a chunk boundary
	hdrCount int
	// Progress of the header line being held across writes (see scanHeader).
	hdrChecked  int
	hdrHasColon bool
	hdrColon    int
	skip        int // bytes at the start of the body window that are the header block's CRLF

	part    *mpPart
	nFields int
	nFiles  int
	items   []Item
	files   []*File
}

func newMPParser(boundary string, cfg *config) (*mpParser, error) {
	if len(boundary) > maxBoundaryLength {
		return nil, invalid("Boundary length %d exceeds maximum of %d", len(boundary), maxBoundaryLength)
	}
	if bytes.ContainsAny([]byte(boundary), "\r\n") {
		return nil, invalid("Boundary must not contain CR or LF")
	}
	return &mpParser{
		cfg:        cfg,
		startDelim: []byte("--" + boundary),
		delim:      []byte("\r\n--" + boundary),
	}, nil
}

// write feeds one chunk. The chunk is not retained.
func (p *mpParser) write(chunk []byte) error {
	data := chunk
	if len(p.buf) > 0 {
		p.buf = append(p.buf, chunk...)
		data = p.buf
	}
	n, err := p.run(data)
	if err != nil {
		return err
	}
	// copy handles the overlap when data aliases p.buf.
	p.buf = append(p.buf[:0], data[n:]...)
	return nil
}

func (p *mpParser) run(data []byte) (int, error) {
	i := 0
	for i < len(data) {
		var (
			n    int
			stop bool
			err  error
		)
		d := data[i:]
		switch p.state {
		case mpStart:
			n, stop, err = p.start(d)
		case mpStartBoundary:
			n, stop, err = p.startBoundary(d)
		case mpPreamble:
			n, stop, err = p.preamble(d)
		case mpPadding:
			n, stop, err = p.padding(d)
		case mpHeaders:
			n, stop, err = p.headers(d)
		case mpBody:
			n, stop, err = p.body(d)
		default: // mpEnd
			n = len(d)
		}
		if err != nil {
			return i, err
		}
		i += n
		if stop {
			break
		}
	}
	return i, nil
}

func (p *mpParser) start(d []byte) (int, bool, error) {
	j := 0
	for j < len(d) && (d[j] == '\r' || d[j] == '\n') {
		j++
	}
	if j < len(d) {
		if d[j] == '-' {
			p.state = mpStartBoundary
		} else {
			p.state = mpPreamble
		}
	}
	return j, false, nil
}

func (p *mpParser) startBoundary(d []byte) (int, bool, error) {
	sd := p.startDelim
	m := min(len(d), len(sd))
	if !bytes.Equal(d[:m], sd[:m]) {
		return 0, false, invalid("Expected boundary character %q at index %d", sd[firstDiff(d[:m], sd[:m])], firstDiff(d[:m], sd[:m]))
	}
	if len(d) <= len(sd) {
		return 0, true, nil
	}
	switch c := d[len(sd)]; c {
	case '-':
		if len(d) < len(sd)+2 {
			return 0, true, nil
		}
		if d[len(sd)+1] != '-' {
			return 0, false, invalid("Did not find - at end of boundary")
		}
		p.state = mpEnd
		return len(d), false, nil
	case ' ', '\t':
		p.enterPadding(true)
		return len(sd) + 1, false, nil
	case '\r':
		if len(d) < len(sd)+2 {
			return 0, true, nil
		}
		if d[len(sd)+1] != '\n' {
			return 0, false, invalid("Did not find LF at end of boundary")
		}
		p.beginPart()
		return len(sd) + 2, false, nil
	default:
		return 0, false, invalid("Did not find CR at end of boundary")
	}
}

func firstDiff(a, b []byte) int {
	for i := range a {
		if a[i] != b[i] {
			return i
		}
	}
	return 0
}

// tailHold returns the index of the start of the longest suffix of d that is
// a proper prefix of delim, or len(d) if there is none. Only the last CR in
// the window can start such a suffix because delim has a CR only at index 0.
func tailHold(d, delim []byte) int {
	start := max(len(d)-(len(delim)-1), 0)
	k := bytes.LastIndexByte(d[start:], '\r')
	if k < 0 {
		return len(d)
	}
	k += start
	if bytes.HasPrefix(delim, d[k:]) {
		return k
	}
	return len(d)
}

func (p *mpParser) enterPadding(committed bool) {
	p.state = mpPadding
	p.padCommitted = committed
	p.padSeenCR = false
}

func (p *mpParser) preamble(d []byte) (int, bool, error) {
	pos := bytes.Index(d, p.delim)
	if pos < 0 {
		return tailHold(d, p.delim), true, nil
	}
	dl := pos + len(p.delim)
	rest := d[dl:]
	if len(rest) == 0 {
		return pos, true, nil
	}
	switch rest[0] {
	case '\r':
		if len(rest) < 2 {
			return pos, true, nil
		}
		if rest[1] == '\n' {
			p.beginPart()
			return dl + 2, false, nil
		}
	case '-':
		if len(rest) < 2 {
			return pos, true, nil
		}
		if rest[1] == '-' {
			p.state = mpEnd
			return len(d), false, nil
		}
	case ' ', '\t':
		p.enterPadding(false)
		return dl + 1, false, nil
	}
	// Not a delimiter: keep scanning after it.
	return dl, false, nil
}

func (p *mpParser) padding(d []byte) (int, bool, error) {
	j := 0
	if !p.padSeenCR {
		for j < len(d) && (d[j] == ' ' || d[j] == '\t') {
			j++
		}
		if j == len(d) {
			return j, false, nil
		}
		if d[j] != '\r' {
			return j, false, p.badPadding()
		}
		p.padSeenCR = true
		j++
		if j == len(d) {
			return j, false, nil
		}
	}
	if d[j] != '\n' {
		return j, false, p.badPadding()
	}
	if p.part != nil {
		if err := p.endPart(); err != nil {
			return j, false, err
		}
	}
	p.beginPart()
	return j + 1, false, nil
}

// badPadding handles a byte that cannot continue "[ \t]*\r\n" after a
// delimiter: an error once a delimiter is certain, otherwise resume scanning
// the preamble at the offending byte.
func (p *mpParser) badPadding() error {
	if p.padCommitted {
		return invalid("Did not find CRLF after boundary padding")
	}
	p.state = mpPreamble
	p.padSeenCR = false
	return nil
}

func (p *mpParser) beginPart() {
	p.part = &mpPart{}
	p.hdrCount = 0
	p.endLine()
	p.needLF = false
	p.state = mpHeaders
}

// tokenChars marks the RFC 7230 token characters allowed in a header name.
var tokenChars = func() (t [256]bool) {
	for c := 0; c < 256; c++ {
		b := byte(c)
		t[c] = b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
			bytes.IndexByte([]byte("!#$%&'*+-.^_`|~"), b) >= 0
	}
	return t
}()

// scanHeader validates d[p.hdrChecked:end] of the header line that starts at
// d[0] and advances hdrChecked, so a line held across writes is never
// re-validated: the name must be token characters up to the first colon (which
// must not be at index 0), the value may not contain a bare LF, and the whole
// line may not exceed maxHeaderSize.
func (p *mpParser) scanHeader(d []byte, end int) error {
	from := p.hdrChecked
	if !p.hdrHasColon {
		nameEnd := end
		colon := bytes.IndexByte(d[from:end], ':')
		if colon >= 0 {
			nameEnd = from + colon
		}
		for _, c := range d[from:nameEnd] {
			if !tokenChars[c] {
				return invalid("Found invalid character %q in header", c)
			}
		}
		if colon >= 0 {
			if nameEnd == 0 {
				return invalid("Found 0-length header")
			}
			p.hdrHasColon, p.hdrColon = true, nameEnd
			from = nameEnd + 1
		} else {
			from = end
		}
	}
	if p.hdrHasColon && from < end && bytes.IndexByte(d[from:end], '\n') >= 0 {
		return invalid("Found bare LF in header value")
	}
	p.hdrChecked = end
	if end > maxHeaderSize {
		return invalid("Maximum header size exceeded")
	}
	return nil
}

func (p *mpParser) headers(d []byte) (int, bool, error) {
	if p.needLF {
		if d[0] != '\n' {
			return 0, false, invalid("Did not find LF character at end of header")
		}
		p.needLF = false
		return 1, false, nil
	}
	if d[0] == '\r' && !p.inLine {
		if len(d) < 2 {
			return 0, true, nil
		}
		if d[1] != '\n' {
			return 0, false, invalid("Did not find LF at end of headers")
		}
		if err := p.headersFinished(); err != nil {
			return 0, false, err
		}
		// The CRLF stays: it may also begin the next delimiter.
		p.state = mpBody
		p.skip = 2
		return 0, false, nil
	}
	if !p.inLine {
		p.inLine = true
		p.hdrCount++
		if p.hdrCount > maxHeaderCount {
			return 0, false, invalid("Maximum header count exceeded")
		}
	}
	cr := bytes.IndexByte(d[p.hdrChecked:], '\r')
	end := len(d)
	if cr >= 0 {
		cr += p.hdrChecked
		end = cr
	}
	if err := p.scanHeader(d, end); err != nil {
		return 0, false, err
	}
	if cr < 0 {
		return 0, true, nil
	}
	if !p.hdrHasColon {
		return 0, false, invalid("Found invalid character %q in header", '\r')
	}
	value := d[p.hdrColon+1 : cr]
	for len(value) > 0 && value[0] == ' ' {
		value = value[1:]
	}
	if err := p.headerEnd(d[:p.hdrColon], value); err != nil {
		return 0, false, err
	}
	p.endLine()
	if cr+1 < len(d) {
		if d[cr+1] != '\n' {
			return 0, false, invalid("Did not find LF character at end of header")
		}
		return cr + 2, false, nil
	}
	p.needLF = true
	return cr + 1, false, nil
}

func (p *mpParser) endLine() {
	p.inLine = false
	p.hdrChecked = 0
	p.hdrHasColon = false
	p.hdrColon = 0
}

// headerEnd is MultiPartParser.on_header_end.
func (p *mpParser) headerEnd(name, value []byte) error {
	lname := asciiLower(string(name))
	if lname == "content-disposition" {
		if p.part.hasDisposition {
			return &Error{Message: `Duplicate "Content-Disposition" header.`}
		}
		p.part.hasDisposition = true
		p.part.disposition = string(value)
	}
	p.part.headers = append(p.part.headers, Header{Name: lname, Value: latin1String(value)})
	return nil
}

// headersFinished is MultiPartParser.on_headers_finished.
func (p *mpParser) headersFinished() error {
	pt := p.part
	var opts map[string]string
	if pt.hasDisposition {
		_, opts = ParseOptionsHeader(pt.disposition)
	}
	name, ok := opts["name"]
	if !ok {
		return &Error{Message: `The Content-Disposition header field "name" must be provided.`}
	}
	pt.name = userSafeDecode([]byte(name))
	if filename, ok := opts["filename"]; ok {
		p.nFiles++
		if m := p.cfg.limits.MaxFiles; m >= 0 && p.nFiles > m {
			return &Error{Message: fmt.Sprintf("Too many files. Maximum number of files is %d.", m)}
		}
		f := newFile(userSafeDecode([]byte(filename)), pt.headers, p.cfg)
		p.files = append(p.files, f)
		if p.cfg.fileHook != nil {
			p.cfg.fileHook(f)
		}
		pt.file = f
		return nil
	}
	p.nFields++
	if m := p.cfg.limits.MaxFields; m >= 0 && p.nFields > m {
		return &Error{Message: fmt.Sprintf("Too many fields. Maximum number of fields is %d.", m)}
	}
	return nil
}

func (p *mpParser) endPart() error {
	pt := p.part
	p.part = nil
	if pt.file != nil {
		p.items = append(p.items, Item{Name: pt.name, File: pt.file})
		return nil
	}
	p.items = append(p.items, Item{Name: pt.name, Value: userSafeDecode(pt.data)})
	return nil
}

// partData is MultiPartParser.on_part_data (plus the file write Starlette
// does after each chunk).
func (p *mpParser) partData(b []byte) error {
	pt := p.part
	if pt.file != nil {
		_, err := pt.file.Write(b)
		return err
	}
	if m := p.cfg.limits.MaxPartSize; m >= 0 && len(pt.data)+len(b) > m {
		return &Error{Message: fmt.Sprintf("Part exceeded maximum size of %dKB.", m/1024)}
	}
	pt.data = append(pt.data, b...)
	return nil
}

// emit writes d[from:to] as part data, ignoring the virtual CRLF prefix.
func (p *mpParser) emit(d []byte, from, to int) error {
	if from < p.skip {
		from = p.skip
	}
	if to > from {
		return p.partData(d[from:to])
	}
	return nil
}

// hold emits the data before a delimiter candidate at pos that needs more
// input to be classified, and keeps the candidate for the next write.
func (p *mpParser) hold(d []byte, pos int) (int, bool, error) {
	if err := p.emit(d, 0, pos); err != nil {
		return 0, false, err
	}
	if pos > 0 {
		p.skip = 0
	}
	return pos, true, nil
}

func (p *mpParser) body(d []byte) (int, bool, error) {
	pos := bytes.Index(d, p.delim)
	if pos < 0 {
		k := tailHold(d, p.delim)
		return p.hold(d, k)
	}
	dl := pos + len(p.delim)
	rest := d[dl:]
	if len(rest) == 0 {
		return p.hold(d, pos)
	}
	switch rest[0] {
	case '\r':
		if len(rest) < 2 {
			return p.hold(d, pos)
		}
		if rest[1] == '\n' {
			if err := p.emit(d, 0, pos); err != nil {
				return 0, false, err
			}
			p.skip = 0
			if err := p.endPart(); err != nil {
				return 0, false, err
			}
			p.beginPart()
			return dl + 2, false, nil
		}
	case '-':
		if len(rest) < 2 {
			return p.hold(d, pos)
		}
		if rest[1] == '-' {
			if err := p.emit(d, 0, pos); err != nil {
				return 0, false, err
			}
			p.skip = 0
			if err := p.endPart(); err != nil {
				return 0, false, err
			}
			p.state = mpEnd
			return len(d), false, nil
		}
	case ' ', '\t':
		if err := p.emit(d, 0, pos); err != nil {
			return 0, false, err
		}
		p.skip = 0
		p.enterPadding(true)
		return dl + 1, false, nil
	}
	// Not a delimiter: the candidate is data.
	if err := p.emit(d, 0, dl); err != nil {
		return 0, false, err
	}
	p.skip = 0
	return dl, false, nil
}

// finish is MultipartParser.finalize plus cleanup of the unfinished part.
func (p *mpParser) finish() error {
	if p.state == mpPreamble || (p.state == mpPadding && !p.padCommitted) {
		return invalid("No boundary found in multipart body")
	}
	if p.part != nil && p.part.file != nil {
		_ = p.part.file.Close()
	}
	return nil
}

// abort closes every file created so far.
func (p *mpParser) abort() {
	for _, f := range p.files {
		_ = f.Close()
	}
}
