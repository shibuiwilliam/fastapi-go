package docsfmt

import (
	"strings"
	"testing"
)

func TestFindRefRegion(t *testing.T) {
	tests := []struct {
		name         string
		src          string
		start, end   int
		wantErrWords string
	}{
		{"none", "# T\n\ntext\n", -1, -1, ""},
		{"region", "# T\n<!-- docsref:start -->\nx\n<!-- docsref:end -->\ntail\n", 1, 3, ""},
		{"indented markers", "  <!-- docsref:start -->  \n<!-- docsref:end -->\n", 0, 1, ""},
		{"empty region", "<!-- docsref:start -->\n<!-- docsref:end -->\n", 0, 1, ""},
		{"never closed", "<!-- docsref:start -->\nx\n", -1, -1, "never closed"},
		{"end first", "<!-- docsref:end -->\n", -1, -1, "without a preceding"},
		{"two regions", "<!-- docsref:start -->\n<!-- docsref:end -->\n<!-- docsref:start -->\n", -1, -1, "more than one"},
		{"two ends", "<!-- docsref:start -->\n<!-- docsref:end -->\n<!-- docsref:end -->\n", -1, -1, "more than one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, e, err := FindRefRegion(SplitLines(tt.src))
			if tt.wantErrWords != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrWords) {
					t.Fatalf("error = %v, want %q", err, tt.wantErrWords)
				}
				return
			}
			if err != nil || s != tt.start || e != tt.end {
				t.Errorf("got (%d, %d, %v), want (%d, %d)", s, e, err, tt.start, tt.end)
			}
		})
	}
}
