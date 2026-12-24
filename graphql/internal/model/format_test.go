package model

import (
	"strings"
	"testing"
)

// The expected values below were produced by graphql-core 3.2.7 (the port of
// graphql-js v16 that the SDL format follows): print_ast(StringValueNode(...,
// block=is_printable_as_block_string(d))) as printed by print_schema's
// print_description, and print_string.
func TestPrintDescription(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, indent string
		first            bool
		want             string
	}{
		{"single line", "Get an item", "", true, "\"\"\"Get an item\"\"\"\n"},
		{"single line indented not first", "Get an item", "  ", false, "\n  \"\"\"Get an item\"\"\"\n"},
		{"single line indented first", "Get an item", "  ", true, "  \"\"\"Get an item\"\"\"\n"},
		{"two lines", "Line one\nLine two", "", true, "\"\"\"\nLine one\nLine two\n\"\"\"\n"},
		{"two lines indented", "Line one\nLine two", "  ", false, "\n  \"\"\"\n  Line one\n  Line two\n  \"\"\"\n"},
		{"71 characters go multi-line", strings.Repeat("x", 71), "", true, "\"\"\"\n" + strings.Repeat("x", 71) + "\n\"\"\"\n"},
		{"70 characters stay single-line", strings.Repeat("x", 70), "", true, "\"\"\"" + strings.Repeat("x", 70) + "\"\"\"\n"},
		{"leading space", "  leading space", "", true, "\"\"\"  leading space\"\"\"\n"},
		{"trailing quote", `ends with quote"`, "", true, "\"\"\"\nends with quote\"\n\"\"\"\n"},
		{"triple quotes", `has """ triple`, "", true, "\"\"\"has \\\"\"\" triple\"\"\"\n"},
		{"trailing backslash", `ends with backslash\`, "", true, "\"\"\"\nends with backslash\\\n\"\"\"\n"},
		{"tab", "tab\there", "", true, "\"\"\"tab\there\"\"\"\n"},
		{"control character falls back to a string", "ctrl\x01char", "", true, "\"ctrl\\u0001char\"\n"},
		{"leading newline falls back to a string", "\nleading newline", "", true, "\"\\nleading newline\"\n"},
		{"trailing newline falls back to a string", "trailing newline\n", "", true, "\"trailing newline\\n\"\n"},
		{"inner indentation", "indented\n  second", "", true, "\"\"\"\nindented\n  second\n\"\"\"\n"},
		{"inner indentation, indented block", "indented\n  second", "  ", false, "\n  \"\"\"\n  indented\n    second\n  \"\"\"\n"},
		{"common indent falls back", "a\n  b\n  c", "  ", false, "\n  \"\"\"\n  a\n    b\n    c\n  \"\"\"\n"},
		{"unicode", "unicode 日本語", "", true, "\"\"\"unicode 日本語\"\"\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := printDescription(tt.in, tt.indent, tt.first); got != tt.want {
				t.Errorf("printDescription(%q, %q, %v)\n got %q\nwant %q", tt.in, tt.indent, tt.first, got, tt.want)
			}
		})
	}
}

func TestPrintString(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"a\"b":        `"a\"b"`,
		"back\\slash": `"back\\slash"`,
		"nl\n":        `"nl\n"`,
		"\x7f":        `"\u007F"`,
		"é":           `"é"`,
		"\u0085":      `"\u0085"`,
		"\t\r\b\f":    `"\t\r\b\f"`,
		"\x00\x1f":    `"\u0000\u001F"`,
		"":            `""`,
	}
	for in, want := range tests {
		if got := printString(in); got != want {
			t.Errorf("printString(%q) = %s, want %s", in, got, want)
		}
	}
}
