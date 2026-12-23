package golden

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestPlanPage(t *testing.T) {
	t.Parallel()
	mk := func() http.Handler { return http.NotFoundHandler() }
	names := []string{"page/001", "page/002", "page/003", "page/003/nested", "other/001", "plain"}
	tests := []struct {
		name     string
		page     string
		apps     map[string]func() http.Handler
		blocked  map[string]string
		variants []string
		problems []string // substrings, in order
	}{
		{name: "complete", page: "page", apps: map[string]func() http.Handler{"001": mk, "002": mk}, blocked: map[string]string{"003": "why"},
			variants: []string{"001", "002", "003"}},
		{name: "a case without a port", page: "page", apps: map[string]func() http.Handler{"001": mk}, blocked: map[string]string{"003": "why"},
			variants: []string{"001", "002", "003"}, problems: []string{"case page/002 has no Go port"}},
		{name: "an app without a case", page: "page", apps: map[string]func() http.Handler{"001": mk, "002": mk, "004": mk}, blocked: map[string]string{"003": "why"},
			variants: []string{"001", "002", "003"}, problems: []string{`app "004" has no case page/004`}},
		{name: "a blocked variant without a case", page: "page", apps: map[string]func() http.Handler{"001": mk, "002": mk}, blocked: map[string]string{"003": "why", "009": "why"},
			variants: []string{"001", "002", "003"}, problems: []string{`blocked variant "009" has no case page/009`}},
		{name: "both a port and blocked", page: "page", apps: map[string]func() http.Handler{"001": mk, "002": mk, "003": mk}, blocked: map[string]string{"003": "why"},
			variants: []string{"001", "002", "003"}, problems: []string{`variant "003" is registered both`}},
		{name: "a page without cases", page: "absent", apps: map[string]func() http.Handler{"001": mk},
			problems: []string{"no cases under cases/absent"}},
		{name: "a name that merely starts like the page", page: "pag", apps: map[string]func() http.Handler{"001": mk},
			problems: []string{"no cases under cases/pag"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			variants, problems := planPage(names, tt.page, tt.apps, tt.blocked)
			if !reflect.DeepEqual(variants, tt.variants) {
				t.Errorf("variants = %v, want %v", variants, tt.variants)
			}
			if len(problems) != len(tt.problems) {
				t.Fatalf("problems = %q, want %d matching %q", problems, len(tt.problems), tt.problems)
			}
			for i, sub := range tt.problems {
				if !strings.Contains(problems[i], sub) {
					t.Errorf("problem[%d] = %q, want substring %q", i, problems[i], sub)
				}
			}
		})
	}
}
