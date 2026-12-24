package main

import (
	"os"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		json       string
		wantFailed []string
		wantErr    bool
	}{
		{"all acceptable", `{"a":{"1.1.1":{"behavior":"OK","behaviorClose":"OK"},"6.4.1":{"behavior":"NON-STRICT","behaviorClose":"OK"},"7.1.1":{"behavior":"INFORMATIONAL","behaviorClose":"INFORMATIONAL"}}}`, nil, false},
		{"failed behavior", `{"a":{"1.1.1":{"behavior":"FAILED","behaviorClose":"OK","reportfile":"r.json"}}}`, []string{"a case 1.1.1: behavior FAILED (r.json)"}, false},
		{"failed close", `{"a":{"7.5.1":{"behavior":"OK","behaviorClose":"WRONG CODE"}}}`, []string{"a case 7.5.1: behaviorClose WRONG CODE ()"}, false},
		{"unimplemented", `{"a":{"2.1":{"behavior":"UNIMPLEMENTED","behaviorClose":"UNIMPLEMENTED"}}}`, []string{"a case 2.1: behavior UNIMPLEMENTED, behaviorClose UNIMPLEMENTED ()"}, false},
		{"numeric order", `{"a":{"1.10":{"behavior":"FAILED"},"1.9":{"behavior":"FAILED"}}}`, []string{"a case 1.9: behavior FAILED ()", "a case 1.10: behavior FAILED ()"}, false},
		{"empty", `{}`, nil, true},
		{"not json", `[`, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, err := parse(strings.NewReader(tc.json))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if strings.Join(s.Failed, "\n") != strings.Join(tc.wantFailed, "\n") {
				t.Fatalf("failed = %q, want %q", s.Failed, tc.wantFailed)
			}
		})
	}
}

func TestRunExpected(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/index.json"
	if err := os.WriteFile(path, []byte(`{"a":{"1.1.1":{"behavior":"OK","behaviorClose":"OK"},"1.1.2":{"behavior":"OK","behaviorClose":"OK"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := run(path, 2, &out); err != nil {
		t.Fatalf("expected 2 cases: %v", err)
	}
	if err := run(path, 0, &out); err != nil {
		t.Fatalf("no expectation: %v", err)
	}
	if err := run(path, 3, &out); err == nil || !strings.Contains(err.Error(), "has 2 cases") {
		t.Fatalf("a truncated run must fail, got %v", err)
	}
}
