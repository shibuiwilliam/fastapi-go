package transport

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"
)

// EncodeMessage percent-encodes a status message for the grpc-message header: every byte
// outside the printable ASCII range, and "%" itself, becomes %XX. A byte sequence that is not
// UTF-8 is replaced with U+FFFD per byte, as grpc-go does.
func EncodeMessage(msg string) string {
	plain := true
	for i := 0; i < len(msg); i++ {
		if c := msg[i]; c < ' ' || c > '~' || c == '%' {
			plain = false
			break
		}
	}
	if plain {
		return msg
	}
	const hexUpper = "0123456789ABCDEF"
	var sb strings.Builder
	sb.Grow(len(msg) + 8)
	for msg != "" {
		r, size := utf8.DecodeRuneInString(msg)
		if size == 1 && r != utf8.RuneError {
			c := msg[0]
			if c >= ' ' && c <= '~' && c != '%' {
				sb.WriteByte(c)
			} else {
				sb.WriteByte('%')
				sb.WriteByte(hexUpper[c>>4])
				sb.WriteByte(hexUpper[c&15])
			}
		} else {
			for _, c := range []byte(string(r)) { // U+FFFD for a bad byte
				sb.WriteByte('%')
				sb.WriteByte(hexUpper[c>>4])
				sb.WriteByte(hexUpper[c&15])
			}
		}
		msg = msg[size:]
	}
	return sb.String()
}

// DecodeMessage reverses EncodeMessage (what a client does with grpc-message). A malformed
// escape is kept as it is.
func DecodeMessage(msg string) string {
	if !strings.Contains(msg, "%") {
		return msg
	}
	var out []byte
	for i := 0; i < len(msg); i++ {
		if msg[i] == '%' && i+2 < len(msg) {
			if hi, ok := unhex(msg[i+1]); ok {
				if lo, ok := unhex(msg[i+2]); ok {
					out = append(out, hi<<4|lo)
					i += 2
					continue
				}
			}
		}
		out = append(out, msg[i])
	}
	return string(out)
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// EncodeBinHeader encodes the value of a "-bin" header: standard base64 without padding.
func EncodeBinHeader(v []byte) string { return base64.RawStdEncoding.EncodeToString(v) }

// DecodeBinHeader decodes the value of a "-bin" header, with or without padding.
func DecodeBinHeader(v string) ([]byte, error) {
	if len(v)%4 == 0 {
		// Input was padded, or padding was not necessary.
		if b, err := base64.StdEncoding.DecodeString(v); err == nil {
			return b, nil
		}
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
}
