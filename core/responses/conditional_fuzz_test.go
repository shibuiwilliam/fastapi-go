package responses

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// FuzzIsNotModifiedTags compares the If-None-Match branch of IsNotModified
// with Starlette's StaticFiles.is_not_modified:
//
//	if_none_match.strip() == "*"  or  etag in [t.strip().removeprefix("W/") for t in if_none_match.split(",")]
func FuzzIsNotModifiedTags(f *testing.F) {
	f.Add(`"abc"`, `"abc"`)
	f.Add(`W/"abc", "def"`, `"def"`)
	f.Add(` * `, `"x"`)
	f.Add(`"a",,"b"`, `"b"`)
	f.Add(`W/W/"a"`, `"a"`)
	f.Add("\t\"a\"\x0b", `"a"`)
	f.Add(`"a"`, ``)
	f.Fuzz(func(t *testing.T, inm, etag string) {
		if inm == "" || etag == "" || strings.ContainsAny(etag, "\r\n") {
			return
		}
		want := pyStrip(inm) == "*"
		if !want {
			for _, tag := range strings.Split(inm, ",") {
				if strings.TrimPrefix(pyStrip(tag), "W/") == etag {
					want = true
				}
			}
		}
		resp := http.Header{"Etag": {etag}, "Last-Modified": {"Thu, 01 Jan 2099 00:00:00 GMT"}}
		req := http.Header{"If-None-Match": {inm}, "If-Modified-Since": {"Thu, 01 Jan 2100 00:00:00 GMT"}}
		// A non-empty If-None-Match decides alone, whatever If-Modified-Since says.
		if got := IsNotModified(resp, req); got != want {
			t.Fatalf("IsNotModified(etag=%q, If-None-Match=%q) = %v, want %v", etag, inm, got, want)
		}
	})
}

// FuzzIsNotModifiedDates checks the If-Modified-Since branch: 304 exactly when
// the request date is not before Last-Modified, in any of the accepted formats.
func FuzzIsNotModifiedDates(f *testing.F) {
	f.Add(int64(1700000000), int64(1700000000), uint8(0))
	f.Add(int64(1700000000), int64(1700000001), uint8(1))
	f.Add(int64(0), int64(0), uint8(2))
	f.Add(int64(253402300799), int64(1), uint8(3))
	f.Add(int64(86400), int64(86399), uint8(4))
	layouts := []string{http.TimeFormat, time.RFC850, time.ANSIC, time.RFC1123Z, "Mon, 2 Jan 2006 15:04:05 MST"}
	f.Fuzz(func(t *testing.T, imsSec, lmSec int64, lay uint8) {
		const maxSec = 253402300799 // 9999-12-31T23:59:59Z
		if imsSec < 0 || lmSec < 0 || imsSec > maxSec || lmSec > maxSec {
			return
		}
		// RFC 850 has a two-digit year: only dates the layout can read back unambiguously.
		layout := layouts[int(lay)%len(layouts)]
		ims := time.Unix(imsSec, 0).UTC().Format(layout)
		lm := time.Unix(lmSec, 0).UTC().Format(http.TimeFormat)
		if layout == time.RFC850 {
			if y := time.Unix(imsSec, 0).UTC().Year(); y < 1970 || y > 2068 {
				return
			}
			if y := time.Unix(lmSec, 0).UTC().Year(); y < 1970 || y > 2068 {
				return
			}
		}
		got := IsNotModified(http.Header{"Last-Modified": {lm}}, http.Header{"If-Modified-Since": {ims}})
		if want := imsSec >= lmSec; got != want {
			t.Fatalf("If-Modified-Since %q vs Last-Modified %q = %v, want %v", ims, lm, got, want)
		}
		// Without If-Modified-Since nothing is "not modified".
		if IsNotModified(http.Header{"Last-Modified": {lm}}, http.Header{}) {
			t.Fatal("304 without a validator")
		}
	})
}

type statInfo struct {
	mod  time.Time
	size int64
}

func (s statInfo) Name() string       { return "f" }
func (s statInfo) Size() int64        { return s.size }
func (s statInfo) Mode() fs.FileMode  { return 0o644 }
func (s statInfo) ModTime() time.Time { return s.mod }
func (s statInfo) IsDir() bool        { return false }
func (s statInfo) Sys() any           { return nil }

var etagRE = regexp.MustCompile(`^"[0-9a-f]{32}"$`)

// FuzzFileValidators checks the validators FileResponse derives from a stat:
// the ETag shape, a Last-Modified that is a valid HTTP date within a second of
// the mtime, and that a client echoing both gets a 304 from IsNotModified.
func FuzzFileValidators(f *testing.F) {
	f.Add(int64(1700000000), int32(123456789), int64(5))
	f.Add(int64(0), int32(0), int64(0))
	f.Add(int64(1700000000), int32(999999999), int64(1<<40))
	f.Add(int64(253402300799), int32(500000000), int64(1))
	f.Fuzz(func(t *testing.T, sec int64, nsec int32, size int64) {
		if sec < 0 || sec > 253402300799 || nsec < 0 || nsec >= 1e9 || size < 0 {
			return
		}
		info := statInfo{time.Unix(sec, int64(nsec)), size}
		etag, lm := FileETag(info), FileLastModified(info)
		if !etagRE.MatchString(etag) {
			t.Fatalf("ETag %q", etag)
		}
		if etag != FileETag(info) {
			t.Fatal("ETag is not deterministic")
		}
		if other := FileETag(statInfo{info.mod, size + 1}); other == etag {
			t.Fatalf("ETag does not depend on the size: %q", etag)
		}
		parsed, err := http.ParseTime(lm)
		if err != nil {
			t.Fatalf("Last-Modified %q: %v", lm, err)
		}
		if d := parsed.Sub(info.mod); d < -time.Second || d > time.Second {
			t.Fatalf("Last-Modified %q is %v away from %v", lm, d, info.mod)
		}
		resp := http.Header{"Etag": {etag}, "Last-Modified": {lm}}
		if !IsNotModified(resp, http.Header{"If-None-Match": {etag}}) || !IsNotModified(resp, http.Header{"If-Modified-Since": {lm}}) {
			t.Fatalf("echoing the validators %q %q is not a 304", etag, lm)
		}
	})
}

// FuzzPyFloatRepr: the two implementations of Python's repr(float) in this
// repository (the ETag input here, the JSON encoder in jsonx) must agree.
func FuzzPyFloatRepr(f *testing.F) {
	for _, v := range []float64{0, 1, 1700000000.123456, 1e15, 1e16, 1e-4, 1e-5, 123456789012345680, 5e-324, 1.7976931348623157e308, -2.5} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v float64) {
		out, err := jsonx.AppendPyFloat(nil, v)
		if err != nil {
			return // NaN and Inf have no JSON form
		}
		if got := pyFloatRepr(v); got != string(out) {
			t.Fatalf("pyFloatRepr(%v) = %q, jsonx.AppendPyFloat = %q", v, got, out)
		}
	})
}

// FuzzMediaTypeHeader follows Starlette's init_headers: text/* types get a
// charset unless one is already there (any case), everything else is kept.
func FuzzMediaTypeHeader(f *testing.F) {
	for _, s := range []string{"", "text/plain", "text/html", "text/csv", "text/csv; CHARSET=latin-1", "application/json", "TEXT/plain", "text/", "image/png; x=charset="} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, mt string) {
		got := mediaTypeHeader(mt)
		want := mt
		if strings.HasPrefix(mt, "text/") && !strings.Contains(strings.ToLower(mt), "charset=") {
			want += "; charset=utf-8"
		}
		if got != want {
			t.Fatalf("mediaTypeHeader(%q) = %q, want %q", mt, got, want)
		}
		if again := mediaTypeHeader(got); again != got {
			t.Fatalf("not idempotent: %q -> %q", got, again)
		}
	})
}

// FuzzIfRange: Starlette honours Range only when If-Range equals the ETag or
// the Last-Modified exactly and is not a weak validator (_should_use_range).
func FuzzIfRange(f *testing.F) {
	f.Add("", uint8(0))
	f.Add("W/\"x\"", uint8(0))
	f.Add("", uint8(1))
	f.Add("", uint8(2))
	f.Add("Thu, 01 Jan 1970 00:00:00 GMT", uint8(3))
	f.Fuzz(func(t *testing.T, ifRange string, pick uint8) {
		mfs := fstest.MapFS{"f": {Data: []byte("0123456789"), ModTime: time.Unix(1700000000, 0)}}
		probe := httptest.NewRecorder()
		if err := (&FileResponse{FS: mfs, Path: "f"}).WriteResponse(probe, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
			t.Fatal(err)
		}
		etag, lm := probe.Header().Get("Etag"), probe.Header().Get("Last-Modified")
		switch pick % 4 {
		case 1:
			ifRange = etag
		case 2:
			ifRange = lm
		case 3:
			ifRange = "W/" + etag
		}
		if strings.ContainsAny(ifRange, "\r\n") {
			return
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header["Range"] = []string{"bytes=0-1"}
		req.Header["If-Range"] = []string{ifRange}
		rec := httptest.NewRecorder()
		if err := (&FileResponse{FS: mfs, Path: "f"}).WriteResponse(rec, req); err != nil {
			t.Fatal(err)
		}
		wantPartial := !strings.HasPrefix(ifRange, "W/") && (ifRange == etag || ifRange == lm)
		if wantPartial != (rec.Code == http.StatusPartialContent) {
			t.Fatalf("If-Range %q: status %d, partial expected %v", ifRange, rec.Code, wantPartial)
		}
		if wantPartial && rec.Body.String() != "01" {
			t.Fatalf("body %q", rec.Body.String())
		}
		if !wantPartial && rec.Body.String() != "0123456789" {
			t.Fatalf("full body expected, got %q", rec.Body.String())
		}
	})
}
