package responses

import (
	"crypto/md5"
	"encoding/hex"
	"io/fs"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// pyFloatRepr is Python's repr(float): the shortest string that round-trips,
// in fixed notation for decimal exponents -4 up to 15 and in exponent notation
// ("1e-05", "1.5e+16") otherwise, always with a fractional part or an exponent.
func pyFloatRepr(f float64) string {
	if f == 0 {
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde+XX
	i := strings.LastIndexByte(e, 'e')
	exp, _ := strconv.Atoi(e[i+1:])
	if exp < -4 || exp >= 16 {
		return e
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// pyMtime is os.stat_result.st_mtime: seconds plus nanoseconds as a float64,
// computed the way CPython does (sec + nsec * 1e-9). The conversions keep the
// compiler from fusing the multiplication and the addition.
func pyMtime(t time.Time) float64 {
	return float64(t.Unix()) + float64(float64(t.Nanosecond())*1e-9)
}

// fileETag is the ETag FileResponse.set_stat_headers computes: the quoted MD5
// of "<st_mtime>-<st_size>", st_mtime printed as a Python float.
func fileETag(mtime time.Time, size int64) string {
	sum := md5.Sum([]byte(pyFloatRepr(pyMtime(mtime)) + "-" + strconv.FormatInt(size, 10)))
	var buf [34]byte
	buf[0] = '"'
	hex.Encode(buf[1:33], sum[:])
	buf[33] = '"'
	return string(buf[:])
}

// fileLastModified is email.utils.formatdate(st_mtime, usegmt=True). Python
// goes through datetime.fromtimestamp, which rounds the fraction to
// microseconds, so a time less than half a microsecond before a full second
// shows that second.
func fileLastModified(mtime time.Time) string {
	whole, frac := math.Modf(pyMtime(mtime))
	sec := int64(whole)
	switch us := math.RoundToEven(frac * 1e6); {
	case us >= 1e6:
		sec++
	case us < 0:
		sec--
	}
	return time.Unix(sec, 0).UTC().Format(http.TimeFormat)
}

// FileETag returns the ETag that FileResponse sends for a file with this stat
// (Starlette: FileResponse.set_stat_headers): the quoted MD5 of the modification
// time and the size. StaticFiles-like handlers use it for conditional requests.
func FileETag(info fs.FileInfo) string { return fileETag(info.ModTime(), info.Size()) }

// FileLastModified returns the Last-Modified value that FileResponse sends for a
// file with this stat.
func FileLastModified(info fs.FileInfo) string { return fileLastModified(info.ModTime()) }

// notModifiedHeaders are the headers a 304 response keeps
// (Starlette: NotModifiedResponse.NOT_MODIFIED_HEADERS).
var notModifiedHeaders = [...]string{"Cache-Control", "Content-Location", "Date", "Etag", "Expires", "Vary"}

// NewNotModifiedResponse returns the 304 response StaticFiles sends in place of
// a file (Starlette: NotModifiedResponse): no body, and only the Cache-Control,
// Content-Location, Date, ETag, Expires and Vary headers of respHeader.
func NewNotModifiedResponse(respHeader http.Header) *Response {
	h := make(http.Header, len(notModifiedHeaders))
	for _, k := range notModifiedHeaders {
		if vs := respHeader.Values(k); len(vs) > 0 {
			h[k] = append([]string(nil), vs...)
		}
	}
	return &Response{StatusCode: http.StatusNotModified, Headers: h}
}

// IsNotModified reports whether a 304 can be sent instead of the file
// (Starlette: StaticFiles.is_not_modified). respHeader are the headers of the
// FileResponse (ETag, Last-Modified), reqHeader those of the request.
//
// A non-empty If-None-Match decides alone: "*", or one of its entity tags
// (weak prefix removed) equals the response's ETag. Otherwise If-Modified-Since
// is compared with Last-Modified; the date is read leniently like
// email.utils.parsedate, which ignores the time zone.
func IsNotModified(respHeader, reqHeader http.Header) bool {
	if inm := reqHeader.Get("If-None-Match"); inm != "" {
		if pyStrip(inm) == "*" {
			return true
		}
		etag := respHeader.Get("Etag")
		if etag == "" {
			return false
		}
		for tag := range strings.SplitSeq(inm, ",") {
			if strings.TrimPrefix(pyStrip(tag), "W/") == etag {
				return true
			}
		}
		return false
	}
	ims, ok := parseLenientDate(reqHeader.Get("If-Modified-Since"))
	if !ok {
		return false
	}
	lm, ok := parseLenientDate(respHeader.Get("Last-Modified"))
	return ok && !ims.Before(lm)
}

// dateLayouts are the formats parseLenientDate accepts: the three HTTP-date
// formats and the common RFC 2822 variants.
var dateLayouts = [...]string{
	http.TimeFormat, time.RFC850, time.ANSIC, time.RFC1123Z, time.RFC1123,
	"Mon, 2 Jan 2006 15:04:05 MST", "Mon, 2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 MST", "2 Jan 2006 15:04:05 -0700",
	"Mon, 02 Jan 2006 15:04:05", "Mon, 2 Jan 2006 15:04:05",
}

// parseLenientDate parses an HTTP or RFC 2822 date and returns its wall-clock
// fields as UTC, ignoring the zone: Python's email.utils.parsedate drops the
// offset and StaticFiles compares the resulting tuples.
func parseLenientDate(s string) (time.Time, bool) {
	s = pyStrip(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			y, mo, d := t.Date()
			hh, mm, ss := t.Clock()
			return time.Date(y, mo, d, hh, mm, ss, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}
