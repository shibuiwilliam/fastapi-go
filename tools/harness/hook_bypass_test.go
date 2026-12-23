package main

import (
	"strings"
	"testing"
)

// bashAt is a Bash call of an agent in a given working directory.
func bashAt(agentType, cwd, cmd string) guardInput {
	in := bash(agentType, cmd)
	in.Cwd = cwd
	return in
}

func checkDeny(t *testing.T, in guardInput, deny string) {
	t.Helper()
	v := guard(in)
	if deny == "" {
		if v.Deny {
			t.Fatalf("denied: %s", v.Reason)
		}
		return
	}
	if !v.Deny || !strings.Contains(v.Reason, deny) {
		t.Fatalf("got deny=%v reason=%q; want a denial mentioning %q", v.Deny, v.Reason, deny)
	}
}

// Every bypass of the guard that was reproduced in review, as written there.
func TestGuardReproducedBypasses(t *testing.T) {
	const sub = "fa-implementer"
	tests := []struct {
		name, agent, cwd, cmd, deny string
	}{
		// redirect-only commands
		{"bare redirect", sub, gRoot, "> PLAN.md", "PLAN.md"},
		{"append only", sub, gRoot, ">> PLAN.md", "PLAN.md"},
		{"group redirect", sub, gRoot, "{ echo x; } > PLAN.md", "PLAN.md"},
		{"subshell redirect", sub, gRoot, "(echo x) > PLAN.md", "PLAN.md"},
		{"exec redirect", sub, gRoot, "exec > PLAN.md", "PLAN.md"},
		{"exec fd redirect", sub, gRoot, "exec 3> PLAN.md", "PLAN.md"},
		{"if redirect", sub, gRoot, "if true; then echo x; fi > PLAN.md", "PLAN.md"},
		{"while redirect", sub, gRoot, "while false; do :; done > PLAN.md", "PLAN.md"},
		{"colon redirect", sub, gRoot, ": > PLAN.md", "PLAN.md"},
		{"redirect to .ref", sub, gRoot, "> .ref/fastapi/a.py", ".ref"},
		{"redirect to .git", sub, gRoot, "echo x > .git/config", ".git"},
		{"redirect to .git/hooks", sub, gRoot, "cat > .git/hooks/pre-commit", ".git"},

		// substitutions in heredocs and arithmetic
		{"unquoted heredoc substitution", sub, gRoot, "cat <<EOF\n$(git commit -m x)\nEOF", "git commit"},
		{"unquoted heredoc backticks", sub, gRoot, "cat <<EOF\n`git push`\nEOF", "git push"},
		{"heredoc with dash", sub, gRoot, "cat <<-EOF\n\t$(git reset --hard)\n\tEOF", "git reset"},
		{"substitution in arithmetic", sub, gRoot, "echo $(( $(git commit -m x) + 1 ))", "git commit"},
		{"backticks in arithmetic", sub, gRoot, "echo $(( `git push` ))", "git push"},
		{"redirect inside heredoc substitution", sub, gRoot, "cat <<EOF\n$(echo x > PLAN.md)\nEOF", "PLAN.md"},

		// git
		{"alias via -c", sub, gRoot, "git -c alias.x=commit x -m y", "alias"},
		{"config alias", sub, gRoot, "git config alias.ci commit", "git config"},
		{"core.pager", sub, gRoot, "git -c core.pager='sh -c x' log", "core.pager"},
		{"config-env", sub, gRoot, "git --config-env=core.pager=P log", "core.pager"},
		{"exec-path", sub, gRoot, "git --exec-path=/tmp/x status", "exec-path"},
		{"checkout-index", sub, gRoot, "git checkout-index -a -f", "checkout-index"},
		{"read-tree", sub, gRoot, "git read-tree HEAD", "read-tree"},
		{"update-index", sub, gRoot, "git update-index --assume-unchanged x", "update-index"},
		{"fetch", sub, gRoot, "git fetch origin", "git fetch"},
		{"reflog expire", sub, gRoot, "git reflog expire --all", "reflog"},
		{"gc", sub, gRoot, "git gc --prune=now", "git gc"},
		{"submodule", sub, gRoot, "git submodule update --init", "submodule"},
		{"bisect", sub, gRoot, "git bisect start", "bisect"},
		{"commit-tree", sub, gRoot, "git commit-tree HEAD^{tree} -m x", "commit-tree"},
		{"apply with --apply", sub, gRoot, "git apply --check --apply x.patch", "git apply"},
		{"apply with --index", sub, gRoot, "git apply --check --index x.patch", "git apply"},
		{"config write", sub, gRoot, "git config user.name x", "git config"},
		{"config unset", sub, gRoot, "git config --get --unset x", "git config"},
		{"remote add", sub, gRoot, "git remote add x y", "git remote"},

		// plan set
		{"go run harness", sub, gRoot, "go run ./tools/harness plan set PH-05 done", "plan set"},
		{"bash -c", sub, gRoot, `bash -c './scripts/harness plan set PH-05 done'`, "plan set"},
		{"sh -c", sub, gRoot, `sh -c "./scripts/harness plan set PH-05 done"`, "plan set"},
		{"pipe to sh", sub, gRoot, `echo "./scripts/harness plan set PH-05 done" | sh`, "stdin"},
		{"pipe to bash -s", sub, gRoot, `echo "x" | bash -s`, "stdin"},
		{"eval", sub, gRoot, `eval './scripts/harness plan set PH-05 done'`, "plan set"},
		{"eval of several words", sub, gRoot, `eval ./scripts/harness plan set PH-05 done`, "plan set"},
		{"ANSI-C quoted word", sub, gRoot, `./scripts/harness $'plan' $'set' PH-05 done`, "plan set"},
		{"ANSI-C hex escape", sub, gRoot, `echo x > $'PLAN\x2emd'`, "PLAN.md"},
		{"ANSI-C quoted target", sub, gRoot, `echo $'it\'s' > $'PLAN.md'`, "PLAN.md"},

		// letter case (macOS)
		{"lower case plan.md", sub, gRoot, "echo x > plan.md", "PLAN.md"},
		{"mixed case Plan.MD", sub, gRoot, "echo x > Plan.MD", "PLAN.md"},
		{"upper case .REF", sub, gRoot, "rm -rf .REF", ".ref"},
		{"upper case .Ref file", sub, gRoot, "echo x > .Ref/a", ".ref"},
		{"upper case .GIT", sub, gRoot, "echo x > .GIT/config", ".git"},
		{"case in an absolute path", sub, gRoot, "echo x > /REPO/plan.md", "PLAN.md"},

		// working directory
		{"cd then relative", sub, gRoot + "/docs", "cd .. && echo x > PLAN.md", "PLAN.md"},
		{"cd up twice", sub, gRoot + "/docs/design", "cd ../.. && sed -i s/a/b/ PLAN.md", "PLAN.md"},
		{"cd with semicolon", sub, gRoot + "/docs", "cd /repo; rm PLAN.md", "PLAN.md"},
		{"cd into .ref", sub, gRoot, "cd .ref && rm -rf fastapi", ".ref"},
		{"pushd", sub, gRoot + "/docs", "pushd .. >/dev/null && echo x > PLAN.md", "PLAN.md"},
		{"cd absolute then dot", sub, "/tmp", "cd /repo && echo x > ./PLAN.md", "PLAN.md"},
		{"tilde", sub, "/tmp", "echo x > ~/PLAN.md", ""}, // /home/u is not the repository
		{"cd tilde", sub, "/tmp", "cd ~ && echo x > PLAN.md", ""},

		// variables and globs
		{"glob in the name", sub, gRoot, "echo x > PLAN.m?", "PLAN.md"},
		{"glob star in the name", sub, gRoot, "cp /tmp/x PLAN.*", "PLAN.md"},
		{"glob class", sub, gRoot, "rm PLAN.[m]d", "PLAN.md"},
		{"glob over the whole directory name", sub, gRoot, "rm *.md", "PLAN.md"},
		{"variable directory", sub, gRoot, `echo x > "$ROOT"/PLAN.md`, "PLAN.md"},
		{"braced variable directory", sub, gRoot, `echo x > ${ROOT}/PLAN.md`, "PLAN.md"},
		{"variable file name part", sub, gRoot, `echo x > PLAN.${EXT}`, "PLAN.md"},
		{"variable before .ref", sub, gRoot, `rm -rf $R/.ref`, ".ref"},
		{"glob for .ref", sub, gRoot, "rm -rf .r?f", ".ref"},
		{"command substitution as the directory", sub, gRoot, "echo x > $(pwd)/PLAN.md", "PLAN.md"},

		// the harness configuration (.claude/settings.json, agents, skills, workflows)
		{"redirect to settings.json", sub, gRoot, "echo '{}' > .claude/settings.json", ".claude"},
		{"append to settings.json", sub, gRoot, "cat >> .claude/settings.json <<'EOF'\n{}\nEOF", ".claude"},
		{"redirect-only to settings.json", sub, gRoot, "> .claude/settings.json", ".claude"},
		{"redirect to settings.local.json", sub, gRoot, "echo x > .claude/settings.local.json", ".claude"},
		{"redirect to an agent", sub, gRoot, "echo x > .claude/agents/fa-reviewer.md", ".claude"},
		{"tee into skills", sub, gRoot, "echo x | tee .claude/skills/task/SKILL.md", ".claude"},
		{"cp into workflows", sub, gRoot, "cp /tmp/x.js .claude/workflows/x.js", ".claude"},
		{"sed -i on settings", sub, gRoot, "sed -i s/a/b/ .claude/settings.json", ".claude"},
		{"perl -pi on an agent", sub, gRoot, "perl -pi -e 's/a/b/' .claude/agents/fa-tester.md", ".claude"},
		{"rm agents", sub, gRoot, "rm -rf .claude/agents", ".claude"},
		{"rm in agents", sub, gRoot, "rm .claude/agents/fa-tester.md", ".claude"},
		{"rm .claude", sub, gRoot, "rm -rf .claude", ".claude"},
		{"mv settings", sub, gRoot, "mv .claude/settings.json /tmp/s.json", ".claude"},
		{"mv onto settings", sub, gRoot, "mv /tmp/s.json .claude/settings.json", ".claude"},
		{"truncate settings", sub, gRoot, "truncate -s 0 .claude/settings.json", ".claude"},
		{"cd then relative", sub, gRoot, "cd .claude && echo x > settings.json", ".claude"},
		{"cd agents then relative", sub, gRoot + "/docs", "cd ../.claude/agents && echo x > a.md", ".claude"},
		{"upper case", sub, gRoot, "echo x > .CLAUDE/Settings.json", ".claude"},
		{"glob in the name", sub, gRoot, "rm .claude/settings.*", ".claude"},
		{"glob for the directory", sub, gRoot, "rm -rf .claud?/agents", ".claude"},
		{"variable directory", sub, gRoot, `echo x > "$R/.claude/settings.json"`, ".claude"},
		{"absolute path", sub, "/tmp", "echo x > /repo/.claude/settings.json", ".claude"},
		{"worktree path", sub, "/tmp", "echo x > " + gWorktree + "/.claude/agents/a.md", ".claude"},
		{"bash -c", sub, gRoot, `bash -c 'echo x > .claude/settings.json'`, ".claude"},
		{"designer too", "fa-designer", gRoot, "echo x > .claude/settings.json", ".claude"},
		{"tester too", "fa-tester", gRoot, "echo x > .claude/agents/a.md", ".claude"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := bashAt(tt.agent, tt.cwd, tt.cmd)
			in.Home = "/home/u"
			checkDeny(t, in, tt.deny)
		})
	}

	// "~" is the home directory: it protects PLAN.md only when that is the repository.
	in := bashAt(sub, "/tmp", "echo x > ~/PLAN.md")
	in.Home = gRoot
	checkDeny(t, in, "PLAN.md")
	in = bashAt(sub, "/tmp", "cd ~ && echo x > PLAN.md")
	in.Home = gRoot
	checkDeny(t, in, "PLAN.md")
}

func TestGuardEditCaseAndGit(t *testing.T) {
	for _, tt := range []struct {
		path, deny string
	}{
		{"/repo/plan.md", "PLAN.md"},
		{"/repo/Plan.MD", "PLAN.md"},
		{"/REPO/PLAN.md", "PLAN.md"},
		{"/repo/.REF/a", ".ref"},
		{"/repo/.Ref", ".ref"},
		{"/repo/.git/config", ".git"},
		{"/repo/.git/hooks/pre-commit", ".git"},
		{"/repo/.GIT/HEAD", ".git"},
		{gWorktree + "/.git/x", ".git"},
		{"/repo/.gitignore", ""},
		{"/repo/.github/workflows/ci.yml", ""},
		{"/repo/docs/.git-notes.md", ""},
		{"/repo/.claude/settings.json", ".claude"},
		{"/repo/.claude/settings.local.json", ".claude"},
		{"/repo/.claude/agents/fa-reviewer.md", ".claude"},
		{"/repo/.claude/agents/new/x.md", ".claude"},
		{"/repo/.claude/skills/task/SKILL.md", ".claude"},
		{"/repo/.claude/workflows/pipeline.js", ".claude"},
		{"/repo/.CLAUDE/Settings.JSON", ".claude"},
		{"/repo/.Claude/AGENTS/x.md", ".claude"},
		{gWorktree + "/.claude/settings.json", ".claude"},
		{"/repo/.claude/worktrees/x/a.go", ""},
		{"/repo/.claude/worktrees/x/.claude/settings.json", ""}, // a worktree is a checkout, edited through its own root
		{"/repo/.claude", ".claude"},
		{"/repo/.claudeignore", ""},
		{"/repo/docs/.claude/settings.json", ""},
	} {
		for _, agent := range []string{"fa-implementer", "fa-tester", "fa-designer"} {
			t.Run(agent+" "+tt.path, func(t *testing.T) {
				checkDeny(t, edit(agent, tt.path), tt.deny)
			})
		}
	}
}

func TestGuardHarnessConfigMainSessionMayEdit(t *testing.T) {
	for _, p := range []string{"/repo/.claude/settings.json", "/repo/.claude/agents/fa-reviewer.md", "/repo/.claude/skills/x/SKILL.md", "/repo/.claude/workflows/w.js"} {
		checkDeny(t, edit("", p), "")
	}
}

func TestGuardReviewerBypasses(t *testing.T) {
	for _, cmd := range []string{
		// sed
		"sed -n '/x/ w out' f",
		"sed '/x/ w out' f",
		"sed -n '1,5w out' f",
		"sed --expression='w out' f",
		"sed --expression 'w out' f",
		"sed -e 'w out' f",
		"sed -ne 'w out' f",
		"sed -f script.sed f",
		"sed 'W out' f",
		"sed '1e id' f",
		"sed 'e id' f",
		"sed '/x/ r f' f",
		"sed '/x/R f' f",
		"sed 's/a/b/w out' f",
		"sed 's/a/b/e' f",
		"sed 's,a,b,w f,' f",
		"sed -n 'p;w out' f",
		"sed 's/a/b/;w out' f",
		"sed -i s/a/b/ f",
		"sed -s -n p f",
		"sed --in-place s/a/b/ f",
		"sed -z p f",
		"sed",
		// git
		"git -c core.pager=x log",
		"git -c alias.x=log x",
		"git --config-env=core.pager=P log",
		"git -p log",
		"git --paginate log",
		"git --git-dir=/tmp/x log",
		"git --work-tree=/tmp status",
		"git --exec-path=/x status",
		"git log --output=f",
		"git diff --output f",
		"git grep -O x",
		"git grep -Oless x",
		"git grep --open-files-in-pager=less x",
		"git log --paginate",
		"git diff --ext-diff",
		"git diff -O order.txt",
		"GIT_PAGER=less git log",
		"GIT_EXTERNAL_DIFF=x git diff",
		"GIT_DIR=/tmp/x git status",
		"git config --get user.name --add x y",
		"git config user.name x",
		"git branch -c a b",
		"git branch --edit-description",
		"git branch --set-upstream-to=x",
		"git tag -d v1",
		"git tag v1",
		"git tag -f v1",
		"git worktree add x",
		"git stash push",
		"git stash drop",
		"git reflog",
		"git remote add x y",
		"git fetch",
		"git add -A",
		"git apply --check x.patch",
		"git bisect log",
		// go
		"go test -o x ./...",
		"go test --o=x ./...",
		"go test --o x ./...",
		"go build -o x ./...",
		"go build --o=x ./...",
		"go test -exec=x ./...",
		"go test --exec x ./...",
		"go test -exec 'sh -c x' ./...",
		"go test -coverprofile=c.out ./...",
		"go test --coverprofile c.out ./...",
		"go test -cpuprofile c ./...",
		"go test -memprofile m ./...",
		"go test -blockprofile b ./...",
		"go test -mutexprofile m ./...",
		"go test -trace t ./...",
		"go test -fuzz=F ./...",
		"go test -fuzz F ./...",
		"go test -c ./...",
		"go test -args -test.coverprofile=x",
		"go test -test.cpuprofile=x",
		"go vet -vettool=x ./...",
		"go vet --vettool x ./...",
		"go build -toolexec=x ./...",
		"go build -overlay=o.json ./...",
		"go build -modfile=x.mod ./...",
		"go list -modfile=x.mod ./...",
		"go env -w X=1",
		"go env -u X",
		"go run main.go",
		"go install ./...",
		"go generate ./...",
		"go get x",
		"go mod tidy",
		"go clean -cache",
		"go tool pprof x",
		"GOFLAGS=-exec=x go test ./...",
		"GOFLAGS=-toolexec=x go build ./...",
		"GOROOT=/tmp go version",
		"GOBIN=/tmp go version",
		"PATH=/tmp:$PATH ls",
		"LD_PRELOAD=x ls",
		"DYLD_INSERT_LIBRARIES=x ls",
		// make
		"make test CC=x",
		"make FOO=1 test",
		"make test FOO=1",
		"make cover",
		"make bench",
		"make fmt",
		"make ref",
		"make compat",
		"make -f other.mk test",
		"make -C /tmp test",
		"make harness",
		"make help",
		// substitutions, heredocs, arithmetic
		"ls $(pwd)",
		"echo `pwd`",
		"echo \"$(pwd)\"",
		"cat <<EOF\nx\nEOF",
		"cat <<'EOF'\nx\nEOF",
		"cat <<-EOF\n\tx\n\tEOF",
		"echo $((1+2))",
		"(( 1 << 2 ))",
		"cat <(ls)",
		"diff <(git show a) <(git show b)",
		"ls >(cat)",
		"echo $(( $(rm x) ))",
		// other
		"> out.txt",
		"{ ls; } > out.txt",
		"(ls) > out.txt",
		"exec > out.txt",
		"if true; then ls; fi > out.txt",
		"ls 2> err.txt",
		"ls &> all.txt",
		"echo x | tee f",
		"file -C -m x",
		"rg --pre=sh x",
		"sort -o out f",
		"sort -ofoo f",
		"uniq a b",
		"tree -o out",
		"cat f | sh",
		"eval ls",
		"bash -c ls",
		"find . -fprint out",
		"gofmt -w .",
		"golangci-lint run --fix",
		"golangci-lint cache clean",
		"./scripts/harness brief X --role impl",
		"./scripts/harness plan set X done",
		"go run ./tools/harness plan set X done",
		"xargs ls",
		"env ls",
		"nohup ls",
		"curl http://x",
	} {
		t.Run(cmd, func(t *testing.T) {
			if v := guard(bash("fa-reviewer", cmd)); !v.Deny {
				t.Fatalf("allowed: %q", cmd)
			}
		})
	}
}

// Legitimate commands must not be refused: a wrong denial stops real work.
func TestGuardNotDeniedWhenLegitimate(t *testing.T) {
	impl := []string{
		"git status", "git diff", "git log --oneline -5", "git show HEAD:a.go", "git add -A", "git add .",
		"git branch", "git branch --list 'f*'", "git tag -l 'v*'", "git stash list", "git worktree list",
		"git -C /repo status", "git --no-pager log -1", "git config --get user.name", "git config --list",
		"git rev-parse --show-toplevel", "git ls-files", "git grep -n foo", "git diff --stat > /tmp/d.txt",
		"git apply --check x.patch", "git remote -v", "git reflog show", "git remote get-url origin",
		"go test ./...", "go test -race -count=1 ./tools/...", "go vet ./...", "go build ./...", "go build -o /tmp/x ./...",
		"make test", "make lint", "make fmt", "gofmt -l .", "gofmt -w a.go",
		"go test ./... > /dev/null", "go test ./... 2>&1", "go test ./... >/dev/null 2>&1", "go vet ./... 2> /dev/null",
		"echo hello > /tmp/x", "echo hello >> schema/a.go", "cat a.go | head -5 > /tmp/h", "ls > /tmp/ls.txt",
		"cd docs && ls", "cd schema && go test ./...", "cd /tmp && echo x > a.txt", "cd docs && echo x > a.md",
		"cat .claude/settings.json", "ls .claude/agents", "grep -rn hooks .claude/settings.json", "cp .claude/settings.json /tmp/s.json",
		"echo x > .claude/worktrees/x/a.go", "rm -rf .claude/worktrees/x", "cd .claude/worktrees/x && echo y > a.txt", "git worktree list",
		"echo x > docs/.claude/settings.json", "echo x > .claudeignore", "rm .claude/*.tmp", "echo x > .claude/notes.md",
		"echo x > docs/PLAN.md", "echo x > docs/plan.md", "echo x > schema/plan.md.bak", "rm docs/*.md",
		"rm -f /tmp/*.log", "cp PLAN.md /tmp/p", "cp .ref/a /tmp/a", "cat PLAN.md", "grep x PLAN.md .ref/a",
		"echo x > $OUT", `echo x > "$OUT"`, `echo x > "$TMP/out.txt"`, `rm -rf $DIR/*`, `echo $X > ${F}`,
		"echo x > $(mktemp)", "ls -la $(pwd)",
		"echo \"git commit\"", "echo 'PLAN.md'", "echo '> PLAN.md'", `echo "> PLAN.md"`, "echo x # > PLAN.md",
		"cat <<'EOF' > /tmp/n.md\n> PLAN.md\n$(git commit)\nEOF",
		"cat <<EOF > /tmp/n.md\nplain text\nEOF",
		"echo $(( 1 + 2 ))", "(( x = 1 << 2 ))", "echo $((1<<3))", "x=$((1 + 2)); echo $x",
		"for f in a b; do echo $f; done", "if true; then echo ok; fi > /tmp/x",
		"sed -n '1,5p' a.go", "sed -i s/a/b/ schema/a.go", "awk '{print}' a.go",
		"./scripts/harness plan show PH-05", "./scripts/harness plan next",
		"./scripts/harness report validate --file x", "go run ./tools/harness plan show PH-05",
		"python3 -c 'print(1)'", "bash script.sh", "bash -c 'echo hi'", "sh ./x.sh", "bash -lc 'go test ./...'",
		"gitk", "git-lfs version",
		"echo $'a\\tb'", `printf '%s\n' "a b"`, "echo a#b", "ls -R | head",
		"sleep 1 && echo done", "true && false || echo x", "echo x &",
	}
	for _, cmd := range impl {
		t.Run("impl "+cmd, func(t *testing.T) {
			checkDeny(t, bashAt("fa-implementer", gRoot, cmd), "")
		})
	}
	// the same commands for the main session are never refused
	for _, cmd := range []string{"git commit -m x", "echo x > PLAN.md", "./scripts/harness plan set X done", "echo x > .git/config",
		"echo x > .claude/settings.json", "rm -rf .claude/agents", "sed -i s/a/b/ .claude/agents/a.md"} {
		checkDeny(t, bashAt("", gRoot, cmd), "")
	}

	reviewer := []string{
		"git status", "git status --short", "git diff", "git diff HEAD~1 -- schema/", "git diff --stat", "git diff --name-only HEAD",
		"git log --oneline -10", "git log -3 --stat", "git log -p -1", "git log --format=%H -5", "git log --since=2.days",
		"git show HEAD", "git show HEAD:a.go", "git show --stat HEAD", "git blame -L1,5 a.go", "git rev-parse HEAD",
		"git ls-files", "git ls-files '*.go'", "git grep -n foo", "git grep -n -e foo -- '*.go'", "git grep -c foo",
		"git branch", "git branch -a", "git branch -vv", "git branch --list 'f*'", "git branch --show-current",
		"git branch --contains HEAD", "git tag", "git tag -l", "git tag -l 'v*'", "git tag --contains HEAD",
		"git stash list", "git stash show", "git worktree list", "git config --get user.name", "git config --list",
		"git -C /repo status", "git --no-pager diff", "git merge-base HEAD main", "git describe --tags",
		"git cat-file -p HEAD", "git for-each-ref '--format=%(refname)'", "git shortlog -sn", "git name-rev HEAD",
		"git diff HEAD > /dev/null", "git log 2>&1 | head -5",
		"go test ./...", "go test -race ./schema/...", "go test -race -count=1 -run TestX ./...", "go test -v -timeout 60s ./...",
		"go test -bench=. -benchmem -run '^$' ./...", "go vet ./...", "go build ./...", "go list ./...", "go list -m all",
		"go doc fmt.Println", "go version", "go env GOPATH", "go env", "go test ./... 2>&1 | tail -30", "go vet ./... 2>&1",
		"make test", "make lint", "make verify", "make verify-quick", "make fmt-check", "make -j4 test", "make -n test", "make",
		"gofmt -l .", "gofmt -d a.go", "gofmt -s -l .", "golangci-lint run ./...", "golangci-lint run",
		"./scripts/verify-quick", "./scripts/fmt-check", "./scripts/harness plan show PH-05", "./scripts/harness plan next --limit 3",
		"./scripts/harness plan lint", "./scripts/harness report show PH-05", "./scripts/harness scope check PH-05",
		"./scripts/harness metrics",
		"ls -la", "ls", "cat a.go", "cat a.go | head -50", "head -20 a.go", "tail -n 20 a.go", "wc -l a.go", "grep -rn foo .",
		"grep -rn foo . | wc -l", "rg foo", "rg -n 'foo' schema/", "find . -name '*.go'", "find . -name '*.go' -newer x -type f",
		"sed -n '1,20p' a.go", "sed -n '/foo/p' a.go", "sed -n '10p' a.go", "sed -n '$p' a.go", "sed -n '5,$p' a.go",
		"sed -n -E '/a|b/p' a.go", "sed 's/a/b/' a.go", "sed 's/a/b/g' a.go", "sed -E 's/(a)/\\1/gI' a.go", "sed 's|a|b|' a.go",
		"sed -n '/x/,/y/p' a.go", "sed -n '2,+3p' a.go", "sed -n '/x/!p' a.go",
		"diff a.go b.go", "pwd", "echo hello", "printf '%s\\n' x", "date", "stat a.go", "tree -L 2", "which go",
		"cd /repo && git status", "cd /repo; ls", "git diff && git status", "ls | sort | uniq", "sort -u f", "sort f | uniq -c",
		"cut -d: -f1 f", "tr a b < f", "jq . f.json", "test -f a.go", "[ -d docs ]", "true", ": ",
		"FOO=1 ls", "LANGUAGE=C ls", "ls 2>/dev/null", "ls > /dev/null 2>&1", "ls &> /dev/null", "ls >/dev/null",
		"git diff >/dev/null; echo $?",
		"ls # comment",
	}
	for _, cmd := range reviewer {
		t.Run("reviewer "+cmd, func(t *testing.T) {
			checkDeny(t, bashAt("fa-reviewer", gRoot, cmd), "")
		})
	}
}

func TestGuardUnparseableCommonRulesWarn(t *testing.T) {
	// Denylist side: what cannot be parsed is allowed with a warning, never refused on a guess.
	v := guard(bash("fa-implementer", `echo "abc`))
	if v.Deny || v.Warn == "" {
		t.Errorf("verdict %+v; want an allow with a warning", v)
	}
	// ... but what is recognized in the parsed part is still refused.
	if v := guard(bash("fa-implementer", `git commit -m "abc`)); !v.Deny {
		t.Errorf("git commit with an open quote must still be refused: %+v", v)
	}
	// Allowlist side: refuse.
	if v := guard(bash("fa-reviewer", `echo "abc`)); !v.Deny {
		t.Errorf("reviewer: %+v", v)
	}
	if v := guard(bash("fa-implementer", "ls")); v.Warn != "" {
		t.Errorf("a parseable command must not warn: %+v", v)
	}
}
