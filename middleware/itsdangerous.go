package middleware

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // itsdangerous signs with HMAC-SHA1; the cookies must interoperate with Starlette's.
	"encoding/base64"
	"encoding/binary"
	"math"
	"strings"
)

// timestampSigner is itsdangerous.TimestampSigner with its defaults (what Starlette's
// SessionMiddleware uses): the key is SHA-1("itsdangerous.Signer" + "signer" + secret)
// (key_derivation "django-concat"), the signature is HMAC-SHA1 of "value.timestamp" in
// URL-safe base64 without padding, and a signed value is
//
//	value "." base64url(timestamp as big-endian bytes without leading zeros) "." signature
//
// Signing and checking are the same bytes as the Python library produces and accepts, so a
// cookie made by one can be read by the other. It is immutable and safe for concurrent use.
//
// Differences from itsdangerous, all of them on the side of refusing: the base64 of a
// signature or timestamp must be the URL-safe alphabet (Python skips characters outside
// the alphabet, and accepts "+" and "/"), and there are no rotating keys or salts.
type timestampSigner struct {
	key []byte
}

func newTimestampSigner(secret string) *timestampSigner {
	h := sha1.New() //nolint:gosec // see above
	h.Write([]byte("itsdangerous.Signer" + "signer" + secret))
	return &timestampSigner{key: h.Sum(nil)}
}

// mac is HMAC-SHA1(key, value).
func (s *timestampSigner) mac(value string) []byte {
	m := hmac.New(sha1.New, s.key) //nolint:gosec // see above
	m.Write([]byte(value))
	return m.Sum(nil)
}

// sign is TimestampSigner.sign with the timestamp ts: value + "." + timestamp + "." + signature.
func (s *timestampSigner) sign(value string, ts uint64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], ts)
	i := 0
	for i < len(buf) && buf[i] == 0 { // int_to_bytes: lstrip(b"\x00")
		i++
	}
	var b strings.Builder
	b.Grow(len(value) + 2 + base64.RawURLEncoding.EncodedLen(8) + base64.RawURLEncoding.EncodedLen(sha1.Size))
	b.WriteString(value)
	b.WriteByte('.')
	var tsb [12]byte
	n := base64.RawURLEncoding.EncodedLen(len(buf) - i)
	base64.RawURLEncoding.Encode(tsb[:n], buf[i:])
	b.Write(tsb[:n])
	signed := b.String()
	var sb [28]byte
	sig := s.mac(signed)
	n = base64.RawURLEncoding.EncodedLen(len(sig))
	base64.RawURLEncoding.Encode(sb[:n], sig)
	return signed + "." + string(sb[:n])
}

// unsign is TimestampSigner.unsign: the value, if the signature is good, the timestamp is
// a number and, when hasMaxAge, the value is not older than maxAge seconds at now (Unix
// seconds) and not from the future. ok is false for anything else; itsdangerous raises
// BadSignature, BadTimeSignature or SignatureExpired.
func (s *timestampSigner) unsign(signed string, maxAge int64, hasMaxAge bool, now int64) (value string, ok bool) {
	i := strings.LastIndexByte(signed, '.')
	if i < 0 {
		return "", false
	}
	result, sig := signed[:i], signed[i+1:]
	want, ok := b64urlDecode(sig)
	if !ok || !hmac.Equal(want, s.mac(result)) {
		return "", false
	}
	j := strings.LastIndexByte(result, '.')
	if j < 0 {
		return "", false // "timestamp missing"
	}
	value, tsText := result[:j], result[j+1:]
	tsBytes, ok := b64urlDecode(tsText)
	if !ok || len(tsBytes) > 8 {
		return "", false // "Malformed timestamp"
	}
	var ts uint64
	for _, c := range tsBytes { // bytes_to_int: rjust(8, b"\x00") and unpack(">Q")
		ts = ts<<8 | uint64(c)
	}
	if hasMaxAge {
		if ts > math.MaxInt64 {
			return "", false // an age below 0
		}
		age := now - int64(ts)
		if age > maxAge || age < 0 {
			return "", false
		}
	}
	return value, true
}

// b64urlDecode is itsdangerous.base64_decode for a well-formed input: URL-safe base64
// with or without the "=" padding. The empty string is the empty value.
func b64urlDecode(s string) ([]byte, bool) {
	if strings.ContainsAny(s, "\r\n") { // encoding/base64 skips them
		return nil, false
	}
	if strings.ContainsAny(s, "+/") { // Python's urlsafe_b64decode takes both alphabets
		b := []byte(s)
		for i, c := range b {
			switch c {
			case '+':
				b[i] = '-'
			case '/':
				b[i] = '_'
			}
		}
		s = string(b)
	}
	enc := base64.RawURLEncoding
	if strings.HasSuffix(s, "=") {
		enc = base64.URLEncoding
	}
	b, err := enc.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return b, true
}
