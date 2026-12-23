package settings

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"unicode"
)

// ParseDotenv parses the text of a .env file into a map (Starlette:
// Config._read_file). The rules are Starlette's, which are line based:
//
//   - a line is stripped; a line that starts with "#" or has no "=" is skipped;
//   - the line is split at the first "=" and key and value are stripped;
//   - a value of two or more characters that starts and ends with the same quote
//     (' or ") loses the quotes; nothing inside is unescaped, and "#" after a
//     value is part of the value (no inline comments);
//   - a later line overrides an earlier one with the same key.
//
// Differences from Starlette, which would otherwise produce odd keys: a UTF-8
// BOM at the start is dropped, an "export " prefix on the key is removed
// (python-dotenv accepts it), and a line with an empty key is skipped. "\r\n"
// and a lone "\r" end a line, as in Python's text mode.
//
// ParseDotenv never fails and does not expand variables.
func ParseDotenv(data []byte) map[string]string {
	out := make(map[string]string, bytes.Count(data, []byte{'\n'})+1)
	s := string(bytes.TrimPrefix(data, []byte("\ufeff")))
	for {
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			parseDotenvLine(out, s)
			return out
		}
		parseDotenvLine(out, s[:i])
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			i++ // "\r\n" is one line break
		}
		s = s[i+1:]
	}
}

// pyStrip is Python's str.strip(): it removes the white space of str.isspace,
// which is Unicode white space and also the separators U+001C to U+001F that
// strings.TrimSpace keeps.
func pyStrip(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) })
}

func parseDotenvLine(out map[string]string, line string) {
	line = pyStrip(line)
	if line == "" || line[0] == '#' {
		return
	}
	k, v, ok := strings.Cut(line, "=")
	if !ok {
		return
	}
	k = pyStrip(k)
	v = pyStrip(v)
	if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '"' || v[0] == '\'') {
		v = v[1 : len(v)-1]
	}
	if len(k) > len("export") && strings.HasPrefix(k, "export") && (k[6] == ' ' || k[6] == '\t') {
		k = pyStrip(k[6:])
	}
	if k == "" {
		return
	}
	out[k] = v
}

// readDotenvFiles reads the files in order; a later file overrides an earlier
// one. Like pydantic-settings (Path.is_file) it skips what is not a regular
// file: a path that does not exist, a directory, a socket, a FIFO or a device,
// and a path that cannot be followed (a symbolic link loop, a component that is
// not a directory). Any other error, such as a permission error, is returned.
// The paths are used as given: a path that comes from outside the program must
// be checked by the caller.
func readDotenvFiles(paths []string) (map[string]string, error) {
	var out map[string]string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
				continue
			}
			return nil, fmt.Errorf("settings: env file: %w", err)
		}
		if !st.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("settings: env file: %w", err)
		}
		vals := ParseDotenv(b)
		if out == nil {
			out = vals
			continue
		}
		for k, v := range vals {
			out[k] = v
		}
	}
	return out, nil
}
