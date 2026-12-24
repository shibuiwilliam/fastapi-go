package schema

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// BytesMode is how a []byte is read from and written to a JSON string (pydantic:
// val_json_bytes and ser_json_bytes; FastAPI's "JSON with Bytes as Base64"). It is
// set on the model with the val_json_bytes and ser_json_bytes tags of the blank field
// (`_ struct{} `val_json_bytes:"base64" ser_json_bytes:"base64"“, docs/design/api.md
// 4.3), or on one member with `format:"base64"` or `format:"hex"` (both directions).
// The default is BytesUTF8: the string's UTF-8 bytes.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type BytesMode = reflectx.BytesMode

// The bytes modes.
const (
	BytesUTF8   = reflectx.BytesUTF8
	BytesBase64 = reflectx.BytesBase64
	BytesHex    = reflectx.BytesHex
)

// bytesLeaf reports whether t is a bytes node or reaches one through pointers, Opt,
// slices, arrays and maps: what a bytes mode set on a member applies to.
func bytesLeaf(t *Type, seen map[*Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind {
	case KindBytes:
		return true
	case KindPtr, KindOpt, KindSlice, KindArray, KindMap:
		return bytesLeaf(t.Elem, seen)
	}
	return false
}

// withBytesMode returns t with the bytes nodes in it (behind pointers, Opt, slices,
// arrays and the values of maps) replaced by copies that read in val and write in
// ser. The canonical nodes are shared and stay as they are; a node that already has
// the modes, and one that has no bytes in it, is returned as it is. A struct is a
// model of its own with its own config, so it is not entered.
func withBytesMode(t *Type, val, ser BytesMode, seen map[*Type]bool) *Type {
	if t == nil || seen[t] {
		return t
	}
	seen[t] = true
	switch t.Kind {
	case KindBytes:
		if t.ValBytes == val && t.SerBytes == ser {
			return t
		}
		d := t.derive()
		d.ValBytes, d.SerBytes = val, ser
		return d
	case KindPtr, KindOpt, KindSlice, KindArray, KindMap:
		e := withBytesMode(t.Elem, val, ser, seen)
		if e == t.Elem {
			return t
		}
		d := t.derive()
		d.Elem = e
		return d
	}
	return t
}

// bytesFormat is the mode a `format:"base64"` or `format:"hex"` tag stands for.
func bytesFormat(format *string) (BytesMode, bool) {
	if format == nil {
		return BytesUTF8, false
	}
	switch *format {
	case "base64":
		return BytesBase64, true
	case "hex":
		return BytesHex, true
	}
	return BytesUTF8, false
}

// bytesModesOf returns the modes a member's bytes are read and written in: the
// member's own format tag (both directions), else the model's config. ok is false
// when both are the default, so there is nothing to apply.
func bytesModesOf(cfg *reflectx.ModelConfig, m *reflectx.Meta) (val, ser BytesMode, ok bool) {
	if mode, isMode := bytesFormat(m.Format); isMode {
		return mode, mode, true
	}
	return cfg.ValJSONBytes, cfg.SerJSONBytes, cfg.ValJSONBytes != BytesUTF8 || cfg.SerJSONBytes != BytesUTF8
}

// bytesString converts a JSON string to the bytes it stands for in the node's
// ValBytes mode (pydantic: ValBytesMode.deserialize_string). A bad base64 or hex
// text is bytes_invalid_encoding, with the message of the Rust crate pydantic uses.
func (t *Type) bytesString(s string) ([]byte, *ErrorDetail) {
	switch t.ValBytes {
	case BytesBase64:
		b, msg := decodeBase64(s)
		if msg != "" {
			return nil, errDetail("bytes_invalid_encoding", s, "encoding", "base64", "encoding_error", msg)
		}
		return b, nil
	case BytesHex:
		b, msg := decodeHex(s)
		if msg != "" {
			return nil, errDetail("bytes_invalid_encoding", s, "encoding", "hex", "encoding_error", msg)
		}
		return b, nil
	}
	return []byte(s), nil
}

// ---- base64 ----------------------------------------------------------------

// pydantic-core reads base64 with the Rust base64 crate: the URL-safe alphabet with
// the padding optional (DecodePaddingMode::Indifferent), and when that fails on a
// "+" or "/" the standard alphabet. Trailing bits that the last symbol would drop are
// an error. The messages are the crate's, and so are the offsets, which count the
// bytes of the UTF-8 text. The function below follows the crate's algorithm
// (engine/general_purpose/decode.rs and decode_suffix.rs, base64 0.23) closely
// enough to give the same error for any text: the byte that is checked first, and
// what counts as the last symbol, decide which error is reported.

type b64Alphabet struct {
	table [256]int8
}

func newB64Alphabet(chars string) *b64Alphabet {
	a := &b64Alphabet{}
	for i := range a.table {
		a.table[i] = -1
	}
	for i := 0; i < len(chars); i++ {
		a.table[chars[i]] = int8(i)
	}
	return a
}

var (
	b64URLSafe = newB64Alphabet("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_")
	b64Std     = newB64Alphabet("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/")
)

type b64ErrKind uint8

const (
	b64InvalidByte b64ErrKind = iota + 1
	b64InvalidLength
	b64InvalidLastSymbol
)

type b64Error struct {
	kind   b64ErrKind
	offset int  // InvalidByte, InvalidLastSymbol
	symbol byte // InvalidByte, InvalidLastSymbol
	value  byte // InvalidLastSymbol: the 6 bits of the symbol
	length int  // InvalidLength
}

func (e *b64Error) message() string {
	switch e.kind {
	case b64InvalidByte:
		return fmt.Sprintf("Invalid symbol %d, offset %d.", e.symbol, e.offset)
	case b64InvalidLength:
		return fmt.Sprintf("Invalid input length: %d", e.length)
	}
	// Rust's {:#010b} counts the "0b" in the width of 10: eight digits
	return fmt.Sprintf("Invalid last symbol %#4x ('%c') at offset %d, decoded as 0b%08b.", e.symbol, e.symbol, e.offset, e.value)
}

// decodeBase64 returns the bytes, or the message of the error (never both).
func decodeBase64(s string) ([]byte, string) {
	b, err := b64Decode(s, b64URLSafe)
	if err != nil && err.kind == b64InvalidByte && (err.symbol == '/' || err.symbol == '+') {
		b, err = b64Decode(s, b64Std)
	}
	if err != nil {
		return nil, err.message()
	}
	return b, ""
}

func b64Decode(in string, a *b64Alphabet) ([]byte, *b64Error) {
	n := len(in)
	rem := n % 4
	if rem == 1 {
		// a trailing invalid byte (a newline, say) is reported before anything earlier
		if last := in[n-1]; last != '=' && a.table[last] < 0 {
			return nil, &b64Error{kind: b64InvalidByte, offset: n - 1, symbol: last}
		}
	}
	// the complete quads before the last one, which may hold padding
	end := n - rem
	if rem == 0 {
		end = max(end-4, 0)
	}
	out := make([]byte, 0, (n+3)/4*3)
	for i := 0; i < end; i += 4 {
		var acc uint32
		for j := 0; j < 4; j++ {
			c := in[i+j]
			v := a.table[c]
			if v < 0 {
				return nil, &b64Error{kind: b64InvalidByte, offset: i + j, symbol: c}
			}
			acc = acc<<6 | uint32(v)
		}
		out = append(out, byte(acc>>16), byte(acc>>8), byte(acc))
	}
	// the last 0 to 4 bytes
	var morsels [4]byte
	count, padding, firstPad := 0, 0, 0
	var lastSym, lastVal byte
	for k := 0; end+k < n; k++ {
		c := in[end+k]
		if c == '=' {
			if k < 2 {
				return nil, &b64Error{kind: b64InvalidByte, offset: end + k, symbol: c}
			}
			if padding == 0 {
				firstPad = k
			}
			padding++
			continue
		}
		if padding > 0 {
			return nil, &b64Error{kind: b64InvalidByte, offset: end + firstPad, symbol: '='}
		}
		lastSym = c
		v := a.table[c]
		if v < 0 {
			return nil, &b64Error{kind: b64InvalidByte, offset: end + k, symbol: c}
		}
		lastVal = byte(v)
		morsels[count] = byte(v)
		count++
	}
	if n > 0 && count < 2 {
		return nil, &b64Error{kind: b64InvalidLength, length: end + count}
	}
	extra := count * 6 / 8
	num := uint32(morsels[0])<<26 | uint32(morsels[1])<<20 | uint32(morsels[2])<<14 | uint32(morsels[3])<<8
	if num&(^uint32(0)>>(extra*8)) != 0 {
		return nil, &b64Error{kind: b64InvalidLastSymbol, offset: end + count - 1, symbol: lastSym, value: lastVal}
	}
	for ; extra > 0; extra-- {
		out = append(out, byte(num>>24))
		num <<= 8
	}
	return out, nil
}

// ---- hex -------------------------------------------------------------------

// decodeHex reads text as the Rust hex crate does (hex::decode): an even number of
// digits, upper or lower case. The message of an invalid byte names it as a Rust char
// (the byte as a Latin-1 character, in Debug form) and its index in the bytes of the
// UTF-8 text.
func decodeHex(s string) ([]byte, string) {
	if len(s)%2 != 0 {
		return nil, "Odd number of digits"
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		hi, lo := hexNibble(s[i]), hexNibble(s[i+1])
		if hi < 0 {
			return nil, fmt.Sprintf("Invalid character %s at position %d", rustCharDebug(rune(s[i])), i)
		}
		if lo < 0 {
			return nil, fmt.Sprintf("Invalid character %s at position %d", rustCharDebug(rune(s[i+1])), i+1)
		}
		out[i/2] = byte(hi<<4 | lo)
	}
	return out, ""
}

func hexNibble(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// rustCharDebug writes a character of U+0000 to U+00FF the way Rust's {:?} does for
// a char: in single quotes, with \t \r \n \\ \' \0 as escapes and the characters that
// are not printable as \u{hex}.
func rustCharDebug(r rune) string {
	switch r {
	case 0:
		return `'\0'`
	case '\t':
		return `'\t'`
	case '\r':
		return `'\r'`
	case '\n':
		return `'\n'`
	case '\\':
		return `'\\'`
	case '\'':
		return `'\''`
	}
	if r < 0x20 || (r >= 0x7f && r <= 0xa0) || r == 0xad {
		return `'\u{` + strconv.FormatInt(int64(r), 16) + `}'`
	}
	return "'" + string(r) + "'"
}

// ---- encoding --------------------------------------------------------------

// appendBytesJSON writes b as a JSON string in the mode: URL-safe base64 with padding
// (pydantic: base64.urlsafe_b64encode) or lower-case hex.
func appendBytesJSON(dst, b []byte, mode BytesMode) []byte {
	dst = append(dst, '"')
	if mode == BytesHex {
		dst = hex.AppendEncode(dst, b)
	} else {
		dst = base64.URLEncoding.AppendEncode(dst, b)
	}
	return append(dst, '"')
}
