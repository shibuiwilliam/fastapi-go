package main

import (
	"strings"
	"testing"
)

const (
	gRoot     = "/repo"
	gWorktree = "/repo/.claude/worktrees/w1"
)

func gIn(agentType, tool string) guardInput {
	id := ""
	if agentType != "" {
		id = "agent-1"
	}
	return guardInput{AgentID: id, AgentType: agentType, Tool: tool, Cwd: gRoot, Home: "/home/u", Roots: []string{gRoot, gWorktree}}
}

func edit(agentType, path string) guardInput {
	in := gIn(agentType, "Edit")
	in.Paths = []string{path}
	return in
}

func bash(agentType, cmd string) guardInput {
	in := gIn(agentType, "Bash")
	in.Command = cmd
	return in
}

func TestGuardEditTools(t *testing.T) {
	tests := []struct {
		name string
		in   guardInput
		deny string // substring of the reason; "" = allowed
	}{
		// The orchestrator (no agent) may edit anything the permissions allow.
		{"main edits PLAN.md", edit("", "/repo/PLAN.md"), ""},
		{"main edits .ref", edit("", "/repo/.ref/x.py"), ""},

		// Common restrictions apply to every sub-agent.
		{"impl edits PLAN.md", edit("fa-implementer", "/repo/PLAN.md"), "PLAN.md"},
		{"impl relative PLAN.md", edit("fa-implementer", "PLAN.md"), "PLAN.md"},
		{"impl dotted PLAN.md", edit("fa-implementer", "./docs/../PLAN.md"), "PLAN.md"},
		{"impl PLAN.md in worktree", edit("fa-implementer", gWorktree+"/PLAN.md"), "PLAN.md"},
		{"impl .ref file", edit("fa-implementer", "/repo/.ref/fastapi/x.py"), ".ref"},
		{"impl .ref dir", edit("fa-implementer", "/repo/.ref"), ".ref"},
		{"impl .ref via relative path", edit("fa-implementer", ".ref/a"), ".ref"},
		{"impl .ref via worktree path", edit("fa-implementer", gWorktree+"/.ref/a"), ".ref"},
		{"impl ordinary file", edit("fa-implementer", "/repo/schema/a.go"), ""},
		{"impl docs/PLAN.md is not the plan", edit("fa-implementer", "/repo/docs/PLAN.md"), ""},
		{"impl .reference is not .ref", edit("fa-implementer", "/repo/.reference/a"), ""},
		{"impl outside the repo", edit("fa-implementer", "/tmp/scratch/a.txt"), ""},
		{"tester edits PLAN.md", edit("fa-tester", "/repo/PLAN.md"), "PLAN.md"},
		{"designer edits PLAN.md", edit("fa-designer", "/repo/PLAN.md"), "PLAN.md"},
		{"designer edits docs", edit("fa-designer", "/repo/docs/design/x.md"), ""},
		{"unknown agent type is a sub-agent too", edit("general-purpose", "/repo/PLAN.md"), "PLAN.md"},
		{"unknown agent type edits code", edit("general-purpose", "/repo/a.go"), ""},
		{"namespaced agent type", edit("harness:fa-implementer", "/repo/PLAN.md"), "PLAN.md"},
		{"Write tool", func() guardInput { in := edit("fa-implementer", "/repo/PLAN.md"); in.Tool = "Write"; return in }(), "PLAN.md"},
		{"MultiEdit tool", func() guardInput { in := edit("fa-implementer", "/repo/PLAN.md"); in.Tool = "MultiEdit"; return in }(), "PLAN.md"},
		{"NotebookEdit tool", func() guardInput { in := edit("fa-implementer", "/repo/PLAN.md"); in.Tool = "NotebookEdit"; return in }(), "PLAN.md"},
		{"symlink candidates are all checked", func() guardInput {
			in := edit("fa-implementer", "/repo/link.md")
			in.Paths = []string{"/repo/link.md", "/repo/PLAN.md"} // the second is the resolved target
			return in
		}(), "PLAN.md"},
		{"Read is never guarded", func() guardInput { in := edit("fa-implementer", "/repo/PLAN.md"); in.Tool = "Read"; return in }(), ""},

		// The reviewer is read-only.
		{"reviewer edit", edit("fa-reviewer", "/repo/schema/a.go"), "read-only"},
		{"reviewer write outside", edit("fa-reviewer", "/tmp/x"), "read-only"},

		// The documentation writer may only touch documentation.
		{"docs: docs dir", edit("fa-docwriter", "/repo/docs/guide/a.md"), ""},
		{"docs: nested docs", edit("fa-docwriter", "docs/reference/x.md"), ""},
		{"docs: README", edit("fa-docwriter", "/repo/README.md"), ""},
		{"docs: CHANGELOG", edit("fa-docwriter", "/repo/CHANGELOG.md"), ""},
		{"docs: NOTICE", edit("fa-docwriter", "/repo/NOTICE"), ""},
		{"docs: example README", edit("fa-docwriter", "/repo/examples/tutorial/first-steps/README.md"), ""},
		{"docs: example README at top", edit("fa-docwriter", "/repo/examples/README.md"), ""},
		{"docs: worktree docs", edit("fa-docwriter", gWorktree+"/docs/a.md"), ""},
		{"docs: example code", edit("fa-docwriter", "/repo/examples/tutorial/main.go"), "docwriter"},
		{"docs: source", edit("fa-docwriter", "/repo/schema/a.go"), "docwriter"},
		{"docs: PLAN.md", edit("fa-docwriter", "/repo/PLAN.md"), "PLAN.md"},
		{"docs: nested README.md", edit("fa-docwriter", "/repo/schema/README.md"), "docwriter"},
		{"docs: escape with ..", edit("fa-docwriter", "/repo/docs/../schema/a.go"), "docwriter"},
		{"docs: outside the repo", edit("fa-docwriter", "/tmp/x.md"), "docwriter"},
		{"docs: the docs directory itself", edit("fa-docwriter", "/repo/docs"), "docwriter"},
		{"docs: look-alike dir", edit("fa-docwriter", "/repo/docs2/a.md"), "docwriter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := guard(tt.in)
			if tt.deny == "" {
				if v.Deny {
					t.Fatalf("denied: %s", v.Reason)
				}
				return
			}
			if !v.Deny || !strings.Contains(v.Reason, tt.deny) {
				t.Fatalf("got deny=%v reason=%q; want a denial mentioning %q", v.Deny, v.Reason, tt.deny)
			}
		})
	}
}

func TestGuardBashCommon(t *testing.T) {
	sub := "fa-implementer"
	tests := []struct {
		name  string
		agent string
		cmd   string
		deny  string
	}{
		// git: history and work tree changes are the orchestrator's.
		{"commit", sub, "git commit -m x", "git commit"},
		{"commit -a", sub, "git commit -am 'wip'", "git commit"},
		{"commit with -C", sub, "git -C /repo commit -m x", "git commit"},
		{"commit with -c", sub, "git -c user.name=x commit -m x", "git commit"},
		{"commit in chain", sub, "cd x && git add -A && git commit -m x", "git commit"},
		{"commit in subshell", sub, "(git commit -m x)", "git commit"},
		{"commit via bash -c", sub, `bash -c "git commit -m x"`, "git commit"},
		{"commit via env", sub, "GIT_AUTHOR_NAME=x git commit -m x", "git commit"},
		{"commit via xargs", sub, "echo a | xargs git commit", "git commit"},
		{"commit with heredoc message", sub, "git commit -m \"$(cat <<'EOF'\nfeat: x\n\nbody\nEOF\n)\"", "git commit"},
		{"commit in substitution", sub, "echo $(git commit -m x)", "git commit"},
		{"commit in if", sub, "if true; then git commit -m x; fi", "git commit"},
		{"commit full path", sub, "/usr/bin/git commit", "git commit"},
		{"push", sub, "git push origin main", "git push"},
		{"push force", sub, "git push -f", "git push"},
		{"reset hard", sub, "git reset --hard HEAD~1", "git reset"},
		{"reset soft", sub, "git reset HEAD file", "git reset"},
		{"rebase", sub, "git rebase main", "git rebase"},
		{"checkout dashes", sub, "git checkout -- .", "git checkout"},
		{"checkout branch", sub, "git checkout main", "git checkout"},
		{"clean", sub, "git clean -fdx", "git clean"},
		{"restore", sub, "git restore file.go", "git restore"},
		{"stash", sub, "git stash", "git stash"},
		{"stash pop", sub, "git stash pop", "git stash"},
		{"merge", sub, "git merge feature", "git merge"},
		{"cherry-pick", sub, "git cherry-pick abc", "git cherry-pick"},
		{"switch", sub, "git switch x", "git switch"},
		{"pull", sub, "git pull", "git pull"},
		{"git rm", sub, "git rm a.go", "git rm"},
		{"branch delete", sub, "git branch -D x", "git branch"},
		{"branch create", sub, "git branch feature", "git branch"},
		{"tag create", sub, "git tag v1", "git tag"},
		{"worktree remove", sub, "git worktree remove w1", "git worktree"},
		{"update-ref", sub, "git update-ref -d refs/heads/x", "git update-ref"},
		{"git apply", sub, "git apply x.patch", "git apply"},
		{"commit as tester", "fa-tester", "git commit -m x", "git commit"},
		{"commit as designer", "fa-designer", "git commit -m x", "git commit"},
		{"commit as unknown sub-agent", "general-purpose", "git commit -m x", "git commit"},

		{"status ok", sub, "git status --short", ""},
		{"diff ok", sub, "git diff HEAD -- schema", ""},
		{"log ok", sub, "git log --oneline -5", ""},
		{"show ok", sub, "git show HEAD:a.go", ""},
		{"add ok", sub, "git add -A", ""},
		{"branch list ok", sub, "git branch", ""},
		{"branch list -a ok", sub, "git branch -a -v", ""},
		{"branch show-current ok", sub, "git branch --show-current", ""},
		{"tag list ok", sub, "git tag -l", ""},
		{"tag bare ok", sub, "git tag", ""},
		{"stash list ok", sub, "git stash list", ""},
		{"worktree list ok", sub, "git worktree list", ""},
		{"apply check ok", sub, "git apply --check x.patch", ""},
		{"config get ok", sub, "git config --get user.name", ""},
		{"commit-graph is not commit", sub, "git commit-graph verify", ""},
		{"git in a string", sub, `echo "git commit is done by the orchestrator"`, ""},
		{"git in grep", sub, `grep -rn "git commit" docs/`, ""},
		{"git in single quotes", sub, `echo 'git push'`, ""},
		{"git in a heredoc body", sub, "cat > /tmp/note.md <<'EOF'\ngit commit -m x\nEOF", ""},
		{"gitk is not git", sub, "gitk --all", ""},

		// PLAN.md and .ref/
		{"redirect to PLAN.md", sub, "echo x > PLAN.md", "PLAN.md"},
		{"append to PLAN.md", sub, "echo x >> ./PLAN.md", "PLAN.md"},
		{"absolute PLAN.md", sub, "echo x > /repo/PLAN.md", "PLAN.md"},
		{"heredoc into PLAN.md", sub, "cat >> PLAN.md <<'EOF'\nx\nEOF", "PLAN.md"},
		{"tee PLAN.md", sub, "echo x | tee PLAN.md", "PLAN.md"},
		{"tee -a PLAN.md", sub, "echo x | tee -a PLAN.md", "PLAN.md"},
		{"sed -i PLAN.md", sub, "sed -i 's/a/b/' PLAN.md", "PLAN.md"},
		{"sed -i.bak PLAN.md", sub, "sed -i.bak 's/a/b/' PLAN.md", "PLAN.md"},
		{"sed --in-place PLAN.md", sub, "sed --in-place s/a/b/ PLAN.md", "PLAN.md"},
		{"perl -pi PLAN.md", sub, "perl -pi -e 's/a/b/' PLAN.md", "PLAN.md"},
		{"mv PLAN.md", sub, "mv PLAN.md /tmp/p", "PLAN.md"},
		{"mv onto PLAN.md", sub, "mv /tmp/p PLAN.md", "PLAN.md"},
		{"cp onto PLAN.md", sub, "cp /tmp/p PLAN.md", "PLAN.md"},
		{"cp -t", sub, "cp -t /repo/.ref/x /tmp/a", ".ref"},
		{"rm PLAN.md", sub, "rm -f PLAN.md", "PLAN.md"},
		{"truncate PLAN.md", sub, "truncate -s 0 PLAN.md", "PLAN.md"},
		{"dd of=PLAN.md", sub, "dd if=/tmp/p of=PLAN.md", "PLAN.md"},
		{"variable path to PLAN.md", sub, `echo x > "$ROOT/PLAN.md"`, "PLAN.md"},
		{"PLAN.md through ..", sub, "echo x > docs/../PLAN.md", "PLAN.md"},
		{"harness plan set", sub, "./scripts/harness plan set PH-05 done", "plan set"},
		{"harness plan set bare", sub, "harness plan set PH-05 doing", "plan set"},
		{"harness plan set from cache", sub, "/repo/.harness/bin/harness plan set X done --note n", "plan set"},
		{"harness plan set in chain", sub, "cd /repo && ./scripts/harness plan set X done", "plan set"},
		{"rm .ref", sub, "rm -rf .ref", ".ref"},
		{"rm in .ref", sub, "rm /repo/.ref/fastapi/a.py", ".ref"},
		{"redirect into .ref", sub, "echo x > .ref/fastapi/a.py", ".ref"},
		{"mv out of .ref", sub, "mv .ref/a /tmp/a", ".ref"},
		{"touch .ref", sub, "touch .ref/a", ".ref"},
		{"sed -i .ref", sub, "sed -i s/a/b/ .ref/fastapi/a.py", ".ref"},
		{"redirect in worktree .ref", sub, "echo x > " + gWorktree + "/.ref/a", ".ref"},
		{"bash -c redirect", sub, `bash -c 'echo x > PLAN.md'`, "PLAN.md"},

		{"cat PLAN.md ok", sub, "cat PLAN.md", ""},
		{"grep PLAN.md ok", sub, "grep -n PH-05 PLAN.md", ""},
		{"cp from PLAN.md ok", sub, "cp PLAN.md /tmp/plan.md", ""},
		{"cp from .ref ok", sub, "cp -r .ref/fastapi/x /tmp/x", ""},
		{"ls .ref ok", sub, "ls .ref", ""},
		{"rg in .ref ok", sub, `rg "def get_dependant" .ref/fastapi`, ""},
		{"harness plan show ok", sub, "./scripts/harness plan show PH-05", ""},
		{"harness plan next ok", sub, "./scripts/harness plan next --limit 3", ""},
		{"harness report ok", sub, "./scripts/harness report validate --file x", ""},
		{"go test ok", sub, "go test -race ./tools/... 2>&1 | tail -20", ""},
		{"go test with redirect to null", sub, "go vet ./... >/dev/null 2>&1", ""},
		{"write a normal file ok", sub, "echo x > schema/a.go", ""},
		{"write to /tmp ok", sub, "git diff > /tmp/p.diff", ""},
		{"other PLAN.md ok", sub, "echo x > docs/PLAN.md", ""},
		{"not a sub-agent: commit ok", "", "git commit -m x", ""},
		{"not a sub-agent: PLAN.md ok", "", "echo x > PLAN.md", ""},
		{"not a sub-agent: plan set ok", "", "./scripts/harness plan set PH-05 done", ""},
		{"not a sub-agent: push ok", "", "git push", ""},
		{"unparseable is allowed for impl", sub, `echo "abc`, ""},
		{"empty command", sub, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := guard(bash(tt.agent, tt.cmd))
			if tt.deny == "" {
				if v.Deny {
					t.Fatalf("denied: %s", v.Reason)
				}
				return
			}
			if !v.Deny || !strings.Contains(v.Reason, tt.deny) {
				t.Fatalf("got deny=%v reason=%q; want a denial mentioning %q", v.Deny, v.Reason, tt.deny)
			}
		})
	}
}

func TestGuardReviewerBashAllowlist(t *testing.T) {
	tests := []struct {
		cmd   string
		allow bool
	}{
		// read-only inspection
		{"git diff", true},
		{"git diff HEAD~1 -- schema/", true},
		{"git status --short", true},
		{"git log -3 --stat", true},
		{"git show HEAD:a.go", true},
		{"git ls-files '*.go'", true},
		{"git blame -L1,5 a.go", true},
		{"git branch --show-current", true},
		{"git config --get user.name", true},
		{"git log $(git merge-base HEAD main)..HEAD", false}, // substitutions are never needed for a read-only check
		{"git diff HEAD > /dev/null", true},
		{"cd /repo && git status", true},
		{"ls -la", true},
		{"cat a.go | head -50", true},
		{"grep -rn foo . | wc -l", true},
		{"rg foo -n", true},
		{"find . -name '*.go' -newer x", true},
		{"sed -n '1,20p' a.go", true},
		{"sed 's/a/b/' a.go", true},
		{"diff a.go b.go", true},
		{"wc -l a.go", true},
		{"pwd", true},
		{"echo hello", true},
		{"FOO=1 ls", true},
		// verification
		{"go test -race ./schema/...", true},
		{"go test ./... 2>&1 | tail -30", true},
		{"go vet ./...", true},
		{"go build ./...", true},
		{"go list ./...", true},
		{"go doc fmt.Println", true},
		{"go version", true},
		{"gofmt -l .", true},
		{"gofmt -d a.go", true},
		{"golangci-lint run ./...", true},
		{"make test", true},
		{"make verify-quick", true},
		{"make lint", true},
		{"./scripts/verify-quick", true},
		{"./scripts/fmt-check", true},
		{"./scripts/harness plan show PH-05", true},
		{"./scripts/harness plan next", true},
		{"./scripts/harness plan lint", true},
		{"./scripts/harness report show PH-05", true},
		{"./scripts/harness scope check PH-05", true},
		{"./scripts/harness metrics", true},
		{"/repo/.harness/bin/harness plan list --phase P1", true},

		// writes and side effects
		{"rm a.go", false},
		{"echo x > a.go", false},
		{"cat a >> b", false},
		{"ls > out.txt", false},
		{"cat a | tee b", false},
		{"tee x", false},
		{"cp a b", false},
		{"mv a b", false},
		{"touch x", false},
		{"mkdir x", false},
		{"sed -i s/a/b/ a.go", false},
		{"sed -i.bak s/a/b/ a.go", false},
		{"sed --in-place s/a/b/ a.go", false},
		{"sed 'w out' a.go", false},
		{"sed 's/a/b/w out' a.go", false},
		{"git commit -m x", false},
		{"git checkout -- .", false},
		{"git push", false},
		{"git add -A", false},
		{"git branch newb", false},
		{"git diff --output=x", false},
		{"git config user.name x", false},
		{"git stash", false},
		{"go run main.go", false},
		{"go build -o x ./...", false},
		{"go test -o x ./...", false},
		{"go install ./...", false},
		{"go env -w X=1", false},
		{"go generate ./...", false},
		{"gofmt -w .", false},
		{"gofmt -l -w .", false},
		{"golangci-lint run --fix", false},
		{"make fmt", false},
		{"make ref", false},
		{"find . -delete", false},
		{"find . -exec rm {} \\;", false},
		{"find . -name x -fprint out", false},
		{"python3 x.py", false},
		{"curl http://example.com", false},
		{"./scripts/harness plan set X done", false},
		{"./scripts/harness brief X --role impl", false},
		{"bash -c 'ls'", false},
		{"sh x.sh", false},
		{"xargs rm", false},
		{"env ls", false},
		{"for f in *; do rm $f; done", false},
		{`echo "abc`, false}, // cannot be parsed: refuse
		{"ls $(rm x)", false},
		{"ls `rm x`", false},
		{"cat <(rm x)", false},
		{"ls; rm x", false},
		{"ls && rm x", false},
		{"ls | sh", false},
		{"awk 'BEGIN{system(\"rm x\")}'", false},
		{"", true}, // nothing to run
	}
	for _, tt := range tests {
		t.Run(tt.cmd, func(t *testing.T) {
			v := guard(bash("fa-reviewer", tt.cmd))
			if v.Deny == tt.allow {
				t.Fatalf("deny=%v reason=%q; want allow=%v", v.Deny, v.Reason, tt.allow)
			}
		})
	}
}

func TestGuardDocwriterBash(t *testing.T) {
	for _, cmd := range []string{"ls", "cat docs/a.md", "echo x > docs/a.md", "git status"} {
		if v := guard(bash("fa-docwriter", cmd)); !v.Deny || !strings.Contains(v.Reason, "docwriter") {
			t.Errorf("%q: deny=%v reason=%q; want a denial", cmd, v.Deny, v.Reason)
		}
	}
}

func TestGuardOtherTools(t *testing.T) {
	for _, tool := range []string{"Read", "Grep", "Glob", "WebFetch", "Agent", ""} {
		in := gIn("fa-reviewer", tool)
		in.Paths = []string{"/repo/PLAN.md"}
		in.Command = "rm -rf /"
		if v := guard(in); v.Deny {
			t.Errorf("tool %q was denied: %s", tool, v.Reason)
		}
	}
}

func TestRoleOf(t *testing.T) {
	tests := []struct {
		agentType string
		role      string
		harness   bool
	}{
		{"fa-implementer", "impl", true},
		{"fa-designer", "design", true},
		{"fa-tester", "test", true},
		{"fa-reviewer", "review", true},
		{"fa-docwriter", "docs", true},
		{"plugin:fa-reviewer", "review", true},
		{"fa-unknown", "", true},
		{"general-purpose", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		role, harness := roleOf(tt.agentType)
		if role != tt.role || harness != tt.harness {
			t.Errorf("roleOf(%q) = %q, %v; want %q, %v", tt.agentType, role, harness, tt.role, tt.harness)
		}
	}
}

func TestGuardIsSubagent(t *testing.T) {
	// An agent_id marks a sub-agent even without a known type; a fa-* type
	// without an agent_id (a session started with --agent) is a sub-agent too;
	// an unrelated agent type without an agent_id is the main session.
	for _, tt := range []struct {
		id, typ string
		sub     bool
	}{
		{"", "", false},
		{"a1", "", true},
		{"a1", "Explore", true},
		{"", "fa-implementer", true},
		{"", "general-purpose", false},
	} {
		in := guardInput{AgentID: tt.id, AgentType: tt.typ, Tool: "Edit", Paths: []string{"/repo/PLAN.md"}, Cwd: gRoot, Roots: []string{gRoot}}
		if got := guard(in).Deny; got != tt.sub {
			t.Errorf("id=%q type=%q: deny=%v, want %v", tt.id, tt.typ, got, tt.sub)
		}
	}
}
