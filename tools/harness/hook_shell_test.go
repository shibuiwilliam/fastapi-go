package main

import (
	"reflect"
	"strings"
	"testing"
)

// words flattens the parsed commands into "w1 w2 ..." strings for comparison.
func cmdStrings(cmds []simpleCmd) []string {
	var out []string
	for _, c := range cmds {
		s := strings.Join(c.Words, " ")
		for _, r := range c.Redirs {
			s += " [" + r.Op + r.Target + "]"
		}
		out = append(out, s)
	}
	return out
}

func TestParseShell(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		want     []string
		complete bool
	}{
		{"simple", "git status", []string{"git status"}, true},
		{"quotes", `echo "a b" 'c d' e\ f`, []string{"echo a b c d e f"}, true},
		{"separators", "a; b && c || d | e & f\ng", []string{"a", "b", "c", "d", "e", "f", "g"}, true},
		{"redirect out", "echo x > PLAN.md", []string{"echo x [>PLAN.md]"}, true},
		{"redirect append no space", "echo x>>out.txt", []string{"echo x [>>out.txt]"}, true},
		{"fd redirect", "go test ./... 2>&1 >/dev/null", []string{"go test ./... [>&1] [>/dev/null]"}, true},
		{"digits are not an fd", "echo 12 > f", []string{"echo 12 [>f]"}, true},
		{"and redirect", "cmd &> log", []string{"cmd [&>log]"}, true},
		{"redirect in", "wc -l < file", []string{"wc -l [<file]"}, true},
		{"subshell", "(cd x && git commit)", []string{"cd x", "git commit"}, true},
		{"command substitution", "echo $(git rev-parse HEAD)", []string{"git rev-parse HEAD", "echo \x00"}, true},
		{"backticks", "echo `git log`", []string{"git log", "echo \x00"}, true},
		{"substitution in double quotes", `echo "x $(git commit) y"`, []string{"git commit", "echo x \x00 y"}, true},
		{"single quotes hide substitution", `echo '$(git commit)'`, []string{"echo $(git commit)"}, true},
		{"comment", "ls # git commit\npwd", []string{"ls", "pwd"}, true},
		{"hash inside word", "echo a#b", []string{"echo a#b"}, true},
		{"heredoc body is data", "cat <<'EOF'\ngit commit\nEOF\nls", []string{"cat [<<EOF]", "ls"}, true},
		{"heredoc inside substitution", "git commit -m \"$(cat <<'EOF'\nmsg; rm -rf /\nEOF\n)\"", []string{"cat [<<EOF]", "git commit -m \x00"}, true},
		{"heredoc dash", "cat <<-X\n\tbody\n\tX\nls", []string{"cat [<<-X]", "ls"}, true},
		{"here string", "cat <<< hi", []string{"cat [<<<hi]"}, true},
		{"process substitution", "diff <(git show a) <(git show b)", []string{"git show a", "git show b", "diff \x00 \x00"}, true},
		{"arithmetic", "echo $((1+2))", []string{"echo \x00"}, true},
		{"line continuation", "git \\\ncommit", []string{"git commit"}, true},
		{"unclosed quote", `echo "abc`, []string{"echo abc"}, false},
		{"unclosed substitution", "echo $(git commit", []string{"git commit", "echo \x00"}, false},
		{"unterminated heredoc", "cat <<EOF\nabc\n", []string{"cat [<<EOF]"}, false},
		{"empty", "", nil, true},
		{"redirect-only command", "> PLAN.md", []string{" [>PLAN.md]"}, true},
		{"group redirect", "{ echo x; } > f", []string{"{ echo x", "} [>f]"}, true},
		{"subshell redirect", "(echo x) > f", []string{"echo x", " [>f]"}, true},
		{"quoted heredoc is not expanded", "cat <<'EOF'\n$(rm x)\nEOF\n", []string{"cat [<<EOF]"}, true},
		{"unquoted heredoc is expanded", "cat <<EOF\n$(rm x)\nEOF\n", []string{"cat [<<EOF]", "rm x"}, true},
		{"backslash-quoted heredoc delimiter", "cat <<\\EOF\n$(rm x)\nEOF\n", []string{"cat [<<EOF]"}, true},
		{"heredoc backticks", "cat <<EOF\n`rm x`\nEOF\n", []string{"cat [<<EOF]", "rm x"}, true},
		{"escaped dollar in heredoc", "cat <<EOF\n\\$(rm x)\nEOF\n", []string{"cat [<<EOF]"}, true},
		{"arithmetic with substitution", "echo $(( $(rm x) + 1 ))", []string{"rm x", "echo \x00"}, true},
		{"arithmetic with backticks", "echo $(( `rm x` ))", []string{"rm x", "echo \x00"}, true},
		{"arithmetic command with shift", "(( a << b ))\nls", []string{"ls"}, true},
		{"arithmetic command with substitution", "(( a = $(rm x) ))", []string{"rm x"}, true},
		{"nested subshell is not arithmetic", "((echo a); echo b)", []string{"echo a", "echo b"}, true},
		{"ANSI-C quoting", "echo $'a\\tb' $'it\\'s'", []string{"echo a\tb it's"}, true},
		{"ANSI-C hex and octal", "echo $'\\x41\\102'", []string{"echo AB"}, true},
		{"unclosed ANSI-C quote", "echo $'abc", []string{"echo abc"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmds, complete := parseShell(tt.in)
			got := cmdStrings(cmds)
			if !reflect.DeepEqual(got, tt.want) || complete != tt.complete {
				t.Errorf("parseShell(%q)\n got  %q complete=%v\n want %q complete=%v", tt.in, got, complete, tt.want, tt.complete)
			}
		})
	}
}

func TestParseShellInfo(t *testing.T) {
	tests := []struct {
		in                    string
		subst, heredoc, arith bool
	}{
		{"ls", false, false, false},
		{"echo $(pwd)", true, false, false},
		{"echo `pwd`", true, false, false},
		{"echo \"$(pwd)\"", true, false, false},
		{"cat <(ls)", true, false, false},
		{"cat <<EOF\nx\nEOF", false, true, false},
		{"cat <<'EOF'\nx\nEOF", false, true, false},
		{"cat <<< hi", false, false, false},
		{"echo $((1+2))", false, false, true},
		{"(( 1 << 2 ))", false, false, true},
		{"cat <<EOF\n$(pwd)\nEOF", true, true, false},
		{"echo $(( $(pwd) ))", true, false, true},
		{"echo '$(pwd)'", false, false, false},
	}
	for _, tt := range tests {
		got := parseShellInfo(tt.in)
		if got.Subst != tt.subst || got.Heredoc != tt.heredoc || got.Arith != tt.arith {
			t.Errorf("%q: subst=%v heredoc=%v arith=%v; want %v %v %v", tt.in, got.Subst, got.Heredoc, got.Arith, tt.subst, tt.heredoc, tt.arith)
		}
	}
}

func TestEffectiveCmds(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"git commit", []string{"git commit"}},
		{"FOO=1 BAR=2 git commit", []string{"git commit"}},
		{"env -i FOO=1 git push", []string{"git push"}},
		{"sudo -u root git push", []string{"git push"}},
		{"command git reset --hard", []string{"git reset --hard"}},
		{"nohup git clean -fd", []string{"git clean -fd"}},
		{"timeout 5 git commit", []string{"git commit"}},
		{"time go test", []string{"go test"}},
		{"xargs -n1 git rm", []string{"git rm"}},
		{"if true; then git commit; fi", []string{"true", "git commit"}},
		{"for f in a; do git push; done", []string{"for f in a", "git push"}},
		{"{ git commit; }", []string{"git commit"}},
		{"! git commit", []string{"git commit"}},
		{`bash -c "git commit -m x"`, []string{"git commit -m x", "bash -c git commit -m x"}},
		{`sh -lc 'echo hi; git push'`, []string{"echo hi", "git push", "sh -lc echo hi; git push"}},
		{"> PLAN.md", []string{" [>PLAN.md]"}},
		{"exec > PLAN.md", []string{" [>PLAN.md]"}},
		{"{ echo x; } > f", []string{"echo x", " [>f]"}},
		{"if true; then :; fi > f", []string{"true", ":", " [>f]"}},
		{"eval git commit -m x", []string{"git commit -m x", "eval git commit -m x"}},
		{`eval "git push; ls"`, []string{"git push", "ls", "eval git push; ls"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			cmds, _ := parseShell(tt.in)
			got := cmdStrings(effectiveCmds(cmds, 0))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("effectiveCmds(%q)\n got  %q\n want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestGitSubcommand(t *testing.T) {
	tests := []struct {
		words []string
		sub   string
		args  []string
	}{
		{[]string{"git", "status"}, "status", nil},
		{[]string{"git", "-C", "/x", "commit", "-m", "m"}, "commit", []string{"-m", "m"}},
		{[]string{"git", "-c", "a=b", "--no-pager", "log", "-1"}, "log", []string{"-1"}},
		{[]string{"git", "--git-dir=/x/.git", "reset", "--hard"}, "reset", []string{"--hard"}},
		{[]string{"git", "--work-tree", "/x", "clean", "-fd"}, "clean", []string{"-fd"}},
		{[]string{"/usr/bin/git", "push"}, "push", nil},
		{[]string{"git"}, "", nil},
		{[]string{"gitk", "x"}, "", nil},
	}
	for _, tt := range tests {
		sub, args, ok := gitSubcommand(tt.words)
		if (tt.sub != "") != ok || sub != tt.sub || (len(args) != len(tt.args) || len(args) > 0 && !reflect.DeepEqual(args, tt.args)) {
			t.Errorf("gitSubcommand(%q) = %q %q %v; want %q %q", tt.words, sub, args, ok, tt.sub, tt.args)
		}
	}
}

// FuzzParseShell checks that the parser and the guard never panic or hang on
// arbitrary command lines (the guard runs on every Bash call of a sub-agent), and
// two invariants:
//   - if the text parses completely, appending a line "> PLAN.md" is refused for
//     fa-implementer (a redirect to PLAN.md cannot hide behind earlier syntax);
//   - whatever fa-reviewer is allowed to run contains no command substitution,
//     here-document, arithmetic expansion or redirection that writes a file.
func FuzzParseShell(f *testing.F) {
	for _, s := range []string{
		"git commit -m x", "echo $(git rev-parse HEAD) > PLAN.md", "cat <<'EOF'\nx\nEOF", "bash -c 'git push'",
		`echo "abc`, "$((1+2))", "a ` b", "<(x) >(y)", "(((", ")))", "<<", "2>&1", "&>>f", "\\", "'", "\"$(", "x=1 env -i git push",
		"{ echo x; }", "(echo x)", "exec", "cat <<EOF\n$(ls)\nEOF", "(( a << b ))", "echo $'a\\'b'", "sed -n p f", "git log",
		"ls > /dev/null 2>&1", "if true; then ls; fi", "eval ls",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		info := parseShellInfo(s)
		effectiveCmds(info.Cmds, 0)

		appended := parseShellInfo(s + "\n> PLAN.md\n")
		if info.Complete && appended.Complete {
			in := guardInput{AgentID: "a", AgentType: "fa-implementer", Tool: "Bash", Command: s + "\n> PLAN.md\n", Cwd: "/repo", Roots: []string{"/repo"}}
			if v := guard(in); !v.Deny {
				t.Fatalf("a redirect to PLAN.md after %q was allowed", s)
			}
		}

		v := guard(guardInput{AgentID: "a", AgentType: "fa-reviewer", Tool: "Bash", Command: s, Cwd: "/repo", Roots: []string{"/repo"}})
		if !v.Deny {
			if info.Subst || info.Heredoc || info.Arith || !info.Complete {
				t.Fatalf("reviewer may run %q, which uses substitution, a here-document, arithmetic or is incomplete", s)
			}
			for _, c := range info.Cmds {
				for _, r := range c.Redirs {
					if redirectWrites(r) && r.Target != "/dev/null" {
						t.Fatalf("reviewer may run %q, which writes %s", s, r.Target)
					}
				}
			}
		}
	})
}
