package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSettingsWiring checks the repository's .claude/settings.json: it must be
// valid JSON, keep the permissions and worktree settings, and wire every hook
// event to a command that this CLI knows.
func TestSettingsWiring(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".claude", "settings.json"))
	if err != nil {
		t.Skip("settings.json not found:", err)
	}
	var s struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Ask   []string `json:"ask"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
		Worktree struct {
			BaseRef string `json:"baseRef"`
		} `json:"worktree"`
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("settings.json is not valid JSON: %v", err)
	}

	// Existing configuration is preserved.
	if s.Worktree.BaseRef != "head" {
		t.Errorf("worktree.baseRef = %q, want head", s.Worktree.BaseRef)
	}
	for _, want := range []string{"Edit(/.ref/**)", "Agent(model:opus)", "Agent(model:sonnet)", "Agent(model:haiku)", "Agent(model:fable)"} {
		if !contains(s.Permissions.Deny, want) {
			t.Errorf("permissions.deny lost %q", want)
		}
	}
	if !contains(s.Permissions.Ask, "Bash(git push:*)") || !contains(s.Permissions.Allow, "Bash(./scripts/harness:*)") {
		t.Errorf("permissions.allow/ask changed: %v %v", s.Permissions.Allow, s.Permissions.Ask)
	}

	// event name -> (CLI event, a tool name its matcher must cover)
	wiring := map[string]struct {
		cli     string
		matches []string
	}{
		"SessionStart":  {"session-start", nil},
		"SubagentStart": {"subagent-start", []string{"fa-implementer", "fa-reviewer"}},
		"PreToolUse":    {"pre-tool", []string{"Edit", "Write", "MultiEdit", "NotebookEdit", "Bash"}},
		"PostToolUse":   {"post-edit", []string{"Edit", "Write", "MultiEdit"}},
		"SubagentStop":  {"subagent-stop", []string{"fa-implementer", "fa-tester", "fa-reviewer", "fa-designer", "fa-docwriter"}},
	}
	if len(s.Hooks) != len(wiring) {
		t.Errorf("hooks has %d events, want %d", len(s.Hooks), len(wiring))
	}
	for event, w := range wiring {
		groups := s.Hooks[event]
		if len(groups) == 0 {
			t.Errorf("%s is not wired", event)
			continue
		}
		var found bool
		for _, g := range groups {
			for _, h := range g.Hooks {
				if h.Type != "command" {
					t.Errorf("%s: hook type %q", event, h.Type)
				}
				if !strings.Contains(h.Command, "scripts/harness hook "+w.cli) {
					continue
				}
				found = true
				if !strings.Contains(h.Command, "$CLAUDE_PROJECT_DIR") {
					t.Errorf("%s: command must not depend on the cwd: %s", event, h.Command)
				}
				if h.Timeout <= 0 {
					t.Errorf("%s: no timeout", event)
				}
				if event == "SubagentStop" && h.Timeout < 600 {
					t.Errorf("SubagentStop timeout %ds is shorter than the verify-quick limit", h.Timeout)
				}
				for _, m := range w.matches {
					if !matcherCovers(g.Matcher, m) {
						t.Errorf("%s: matcher %q does not cover %q", event, g.Matcher, m)
					}
				}
			}
		}
		if !found {
			t.Errorf("%s: no command runs %q", event, "hook "+w.cli)
		}
		// Every wired event is one the CLI implements.
		if hookEvents[w.cli] == nil {
			t.Errorf("the CLI has no handler for %q", w.cli)
		}
	}
}

// matcherCovers evaluates a Claude Code matcher (regular expression anchored
// to the whole name, or empty for everything) the way a tool name is matched.
func matcherCovers(matcher, name string) bool {
	if matcher == "" || matcher == "*" {
		return true
	}
	for _, alt := range strings.Split(matcher, "|") {
		if alt == name {
			return true
		}
		if strings.HasSuffix(alt, ".*") && strings.HasPrefix(name, strings.TrimSuffix(alt, ".*")) {
			return true
		}
	}
	return false
}
