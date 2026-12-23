package main

import (
	"fmt"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strings"
)

// The PreToolUse guard (CLAUDE.md sections 16.3, 16.7 and 16.9; decision D-019).
//
// guard is a pure function: it gets everything it needs in guardInput and
// returns a verdict, so that the rules can be tested exhaustively. The I/O
// around it (reading the hook input, resolving symbolic links) is in hook.go.
//
// Threat model. The guard stops the accidents of cooperating agents: editing
// PLAN.md, committing, a reviewer that writes a file. It cannot stop an
// adversary (the shell is too rich), and it is one of three layers together with
// permissions.deny and the SubagentStop scope check. It must close every bypass
// that was reproduced, and every form an accident plausibly takes (redirect-only
// commands, "cd dir && ... > PLAN.md", other letter case on case-insensitive
// file systems).
//
// Asymmetric policy for what cannot be analyzed:
//   - allowlist side (fa-reviewer's Bash, fa-docwriter): refuse. Anything that is
//     not understood completely is not read-only: command substitution, backticks,
//     here-documents, arithmetic, unparseable text, unknown programs;
//   - denylist side (PLAN.md, .ref/, .git/, git history commands for all other
//     sub-agents): refuse only what is recognized as a violation. A command that
//     cannot be parsed completely is allowed with a warning, because refusing
//     would stop legitimate work on a guess.
//
// Rules, for sub-agents only (the orchestrator is not restricted here):
//   - common: no edit of PLAN.md, docs/plan/ (the split plan: task files, decision
//     log, risks), .ref/, .git/ or the harness's own configuration
//     (.claude/settings.json, .claude/agents/, skills/, workflows/: they wire the
//     guard itself), no git command that changes history or the work tree, no
//     "harness plan set|split" or "harness plan summary --write";
//   - fa-reviewer: no file edits, and Bash only from a read-only allowlist;
//   - fa-docwriter: only documentation files, no Bash.

// guardInput describes one tool call.
type guardInput struct {
	AgentID   string   // set for every sub-agent call
	AgentType string   // e.g. fa-implementer
	Tool      string   // Edit, Write, MultiEdit, NotebookEdit, Bash, ...
	Paths     []string // target file of an edit tool; several entries when symbolic links were resolved
	Command   string   // Bash command line
	Cwd       string
	Home      string   // the home directory, for "~" (may be empty)
	Roots     []string // absolute repository roots (main tree, worktree), incl. symlink-resolved forms
}

// guardVerdict is the decision. Warn carries a note for an allowed call.
type guardVerdict struct {
	Deny   bool
	Reason string
	Warn   string
}

func deny(format string, args ...any) guardVerdict {
	return guardVerdict{Deny: true, Reason: fmt.Sprintf(format, args...)}
}

var permit = guardVerdict{}

// agentRoles maps the sub-agent types of CLAUDE.md section 16.3 to report roles.
var agentRoles = map[string]string{
	"fa-designer": "design", "fa-implementer": "impl", "fa-tester": "test",
	"fa-reviewer": "review", "fa-docwriter": "docs",
}

// roleOf returns the report role of an agent type, and whether the agent
// belongs to the harness (a "fa-" type, optionally namespaced by a plugin).
func roleOf(agentType string) (role string, harness bool) {
	if i := strings.LastIndexByte(agentType, ':'); i >= 0 {
		agentType = agentType[i+1:]
	}
	if !strings.HasPrefix(agentType, "fa-") {
		return "", false
	}
	return agentRoles[agentType], true
}

// docwriterAllow is what fa-docwriter may edit (CLAUDE.md section 16.3).
var docwriterAllow = []string{"docs/", "README.md", "CHANGELOG.md", "NOTICE", "examples/**/README.md"}

// guard decides whether a tool call may run.
func guard(in guardInput) guardVerdict {
	role, harness := roleOf(in.AgentType)
	if in.AgentID == "" && !harness {
		return permit // the main session
	}
	switch in.Tool {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return guardEdit(role, in)
	case "Bash":
		return guardBash(role, in)
	}
	return permit
}

func guardEdit(role string, in guardInput) guardVerdict {
	if role == "review" {
		return deny("fa-reviewer is read-only: it must not edit files (%s)", strings.Join(in.Paths, ", "))
	}
	for _, p := range in.Paths {
		if kind := in.protectedAny(p, []string{in.Cwd}); kind != "" {
			return deny("%s", protectedMessage(kind, p))
		}
	}
	if role == "docs" {
		for _, p := range in.Paths {
			if !docsAllowed(p, in.Cwd, in.Roots) {
				return deny("fa-docwriter may only edit docs/** (except docs/plan/**), README.md, CHANGELOG.md, NOTICE and examples/**/README.md (got %s)", p)
			}
		}
	}
	return permit
}

func protectedMessage(kind, path string) string {
	switch kind {
	case "PLAN.md":
		return fmt.Sprintf("PLAN.md and docs/plan/ must not be modified by sub-agents (%s): only the orchestrator edits the plan; report the result instead (CLAUDE.md 13)", path)
	case ".git":
		return fmt.Sprintf(".git/ must not be modified directly by sub-agents (%s): history belongs to the orchestrator (CLAUDE.md 16.3)", path)
	case ".claude":
		return fmt.Sprintf("the harness configuration must not be modified by sub-agents (%s): .claude/settings.json and .claude/agents|skills|workflows wire the guards themselves, so only the orchestrator edits them (CLAUDE.md 16.3)", path)
	}
	return fmt.Sprintf(".ref/ is the read-only reference implementation; %s must not be modified (CLAUDE.md 16.9)", path)
}

// ---- paths ----

// absPath resolves p against cwd and cleans it.
func absPath(p, cwd string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// relToRoot returns p relative to root (slash-separated; "." for the root itself),
// ok=false if p is outside. The comparison ignores letter case, as the file
// systems of macOS and Windows do.
func relToRoot(p, root string) (string, bool) {
	p, root = filepath.ToSlash(filepath.Clean(p)), filepath.ToSlash(filepath.Clean(root))
	if strings.EqualFold(p, root) {
		return ".", true
	}
	if root == "/" {
		if strings.HasPrefix(p, "/") {
			return p[1:], true
		}
		return "", false
	}
	if len(p) > len(root) && p[len(root)] == '/' && strings.EqualFold(p[:len(root)], root) {
		return p[len(root)+1:], true
	}
	return "", false
}

// kindOfRel classifies a repository-relative path (letter case is ignored).
// The plan is PLAN.md and, in the split layout, everything below docs/plan/
// (docs/design/doc-structure.md section 5): both are kind "PLAN.md". Other
// files named plan.md (docs/PLAN.md) are not the plan.
func kindOfRel(rel string) string {
	l := strings.ToLower(rel)
	switch {
	case l == "plan.md" || l == "docs/plan" || strings.HasPrefix(l, "docs/plan/"):
		return "PLAN.md"
	case l == ".ref" || strings.HasPrefix(l, ".ref/"):
		return ".ref"
	case l == ".git" || strings.HasPrefix(l, ".git/"):
		return ".git"
	case l == ".claude" || isClaudeConfig(strings.TrimPrefix(l, ".claude/")) && strings.HasPrefix(l, ".claude/"):
		return ".claude"
	}
	return ""
}

// claudeConfigNames are the entries of .claude/ that configure the harness
// (.claude/worktrees/ is not among them).
var claudeConfigNames = []string{"settings.json", "settings.local.json", "agents", "skills", "workflows"}

// isClaudeConfig reports whether rel (relative to .claude/, lower case) is one of
// the harness's configuration files or lies below one of its directories.
func isClaudeConfig(rel string) bool {
	first, _, _ := strings.Cut(rel, "/")
	for _, n := range claudeConfigNames {
		if first == n {
			return true
		}
	}
	return false
}

func hasWild(s string) bool { return strings.ContainsAny(s, "*?[$"+substMark) }

// varsToStar replaces shell variables and substitution marks by "*".
func varsToStar(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case string(r) == substMark:
			b.WriteByte('*')
		case r == '$':
			b.WriteByte('*')
			if i+1 < len(rs) && rs[i+1] == '{' {
				for i+1 < len(rs) && rs[i] != '}' {
					i++
				}
				continue
			}
			for i+1 < len(rs) && (rs[i+1] == '_' || rs[i+1] >= 'a' && rs[i+1] <= 'z' || rs[i+1] >= 'A' && rs[i+1] <= 'Z' || rs[i+1] >= '0' && rs[i+1] <= '9') {
				i++
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func pureWild(s string) bool { return strings.Trim(s, "*") == "" }

// matchesName reports whether the glob pattern (a path element, not made of "*"
// only) can match the plain name, ignoring letter case.
func matchesName(pattern, name string) bool {
	if pureWild(pattern) {
		return false
	}
	ok, _ := pathpkg.Match(strings.ToLower(pattern), name)
	return ok
}

// globKind says which protected name a glob pattern (a path element) can match.
func globKind(pattern string) string {
	if pureWild(pattern) {
		return "" // "*" alone: too broad to call it a reference to PLAN.md
	}
	l := strings.ToLower(pattern)
	for _, c := range []struct{ name, kind string }{{"plan.md", "PLAN.md"}, {".ref", ".ref"}, {".git", ".git"}, {".claude", ".claude"}} {
		if ok, _ := pathpkg.Match(l, c.name); ok {
			return c.kind
		}
	}
	return ""
}

// expandHome replaces a leading "~" by home.
func expandHome(tok, home string) string {
	if home != "" && (tok == "~" || strings.HasPrefix(tok, "~/")) {
		return home + tok[1:]
	}
	return tok
}

// protectedKind returns "PLAN.md", ".ref" or ".git" if path is one of the
// protected locations in any of the roots, else "". A path with shell variables
// or glob characters is protected if it can refer to one (for "$ROOT/PLAN.md",
// "PLAN.m?", ".r?f/x"), except for patterns made of "*" only.
func protectedKind(path, cwd string, roots []string) string {
	if path == "" {
		return ""
	}
	if !hasWild(path) {
		abs := absPath(path, cwd)
		for _, root := range roots {
			if rel, ok := relToRoot(abs, root); ok {
				if k := kindOfRel(rel); k != "" {
					return k
				}
			}
		}
		return ""
	}
	p := filepath.ToSlash(varsToStar(path))
	dir, base := ".", p
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		dir, base = p[:i], p[i+1:]
		if dir == "" {
			dir = "/"
		}
	}
	if !hasWild(dir) {
		abs := absPath(dir, cwd)
		for _, root := range roots {
			rel, ok := relToRoot(abs, root)
			if !ok {
				continue
			}
			if k := kindOfRel(rel); k != "" && (k != ".claude" || !strings.EqualFold(rel, ".claude")) {
				return k // below a protected directory (".claude" itself is only matched by name, below)
			}
			if rel == "." {
				if k := globKind(base); k != "" {
					return k
				}
			}
			if strings.EqualFold(rel, "docs") && matchesName(base, "plan") {
				return "PLAN.md" // "docs/pl*", "docs/pla?"
			}
			if strings.EqualFold(rel, ".claude") && !pureWild(base) {
				for _, n := range claudeConfigNames {
					if ok, _ := pathpkg.Match(strings.ToLower(base), n); ok {
						return ".claude"
					}
				}
			}
		}
		return ""
	}
	parts := append(strings.Split(dir, "/"), base)
	for i, part := range parts {
		if k := globKind(part); k == ".ref" || k == ".git" {
			return k
		}
		if i+1 < len(parts) && matchesName(part, "docs") && matchesName(parts[i+1], "plan") {
			return "PLAN.md" // "$ROOT/docs/plan/x", "*/docs/pl*/x"
		}
		if !pureWild(part) {
			if ok, _ := pathpkg.Match(strings.ToLower(part), ".claude"); ok {
				if i+1 == len(parts) {
					return ".claude"
				}
				if next := parts[i+1]; !pureWild(next) {
					for _, n := range claudeConfigNames {
						if ok, _ := pathpkg.Match(strings.ToLower(next), n); ok {
							return ".claude"
						}
					}
				}
			}
		}
	}
	return globKind(base)
}

// protectedAny checks a path against several possible working directories.
func (in guardInput) protectedAny(tok string, cwds []string) string {
	tok = expandHome(tok, in.Home)
	for _, cwd := range cwds {
		if k := protectedKind(tok, cwd, in.Roots); k != "" {
			return k
		}
	}
	return ""
}

func docsAllowed(path, cwd string, roots []string) bool {
	abs := absPath(path, cwd)
	for _, root := range roots {
		if rel, ok := relToRoot(abs, root); ok && matchAny(docwriterAllow, rel) && kindOfRel(rel) != "PLAN.md" {
			return true
		}
	}
	return false
}

// ---- git ----

// gitAlwaysDenied are the git subcommands that change history, refs, the index
// or the work tree, or talk to a remote.
var gitAlwaysDenied = map[string]bool{
	"commit": true, "push": true, "reset": true, "rebase": true, "clean": true, "restore": true,
	"merge": true, "cherry-pick": true, "revert": true, "am": true, "pull": true, "switch": true,
	"checkout": true, "rm": true, "mv": true, "update-ref": true, "filter-branch": true,
	"symbolic-ref": true, "replace": true, "prune": true, "commit-tree": true, "checkout-index": true,
	"read-tree": true, "update-index": true, "fetch": true, "gc": true, "submodule": true,
	"bisect": true, "clone": true, "init": true, "repack": true, "pack-refs": true,
	"maintenance": true, "sparse-checkout": true, "write-tree": true, "hash-object": true,
	"mktag": true, "mktree": true, "fast-import": true,
}

func hasAnyArg(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}

// hasArgPrefix reports whether an argument starts with one of the prefixes.
func hasArgPrefix(args []string, prefixes ...string) bool {
	for _, a := range args {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				return true
			}
		}
	}
	return false
}

// shortCluster reports whether args hold a single-dash option cluster that
// contains one of the letters.
func shortCluster(args []string, letters string) bool {
	for _, a := range args {
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a[1:], letters) {
			return true
		}
	}
	return false
}

var gitConfigRead = []string{"--get", "--get-all", "--get-regexp", "--list", "-l", "--get-urlmatch"}
var gitConfigWrite = []string{"--add", "--unset", "--unset-all", "--replace-all", "--edit", "-e", "--rename-section", "--remove-section"}

// gitMutates reports whether the git command changes history, refs, the index,
// configuration or the work tree (the commands sub-agents leave to the orchestrator).
func gitMutates(sub string, args []string) bool {
	switch {
	case gitAlwaysDenied[sub]:
		return true
	case sub == "stash":
		return len(args) == 0 || (args[0] != "list" && args[0] != "show")
	case sub == "worktree":
		return len(args) == 0 || args[0] != "list"
	case sub == "reflog":
		return len(args) > 0 && args[0] != "show"
	case sub == "remote":
		return len(args) > 0 && args[0] != "-v" && args[0] != "show" && args[0] != "get-url"
	case sub == "config":
		return !hasAnyArg(args, gitConfigRead...) || hasAnyArg(args, gitConfigWrite...)
	case sub == "apply":
		return !hasAnyArg(args, "--check", "--stat", "--numstat", "--summary") ||
			hasAnyArg(args, "--apply", "--index", "--cached", "--3way", "--reject") || shortCluster(args, "3")
	case sub == "tag":
		return len(nonOptions(args)) > 0 &&
			!hasAnyArg(args, "-l", "--list", "--contains", "--points-at", "--merged", "--no-merged", "-v", "--verify")
	case sub == "branch":
		if hasAnyArg(args, "--delete", "--move", "--copy", "--force", "--set-upstream-to", "--unset-upstream", "--edit-description") ||
			shortCluster(args, "dDmMcCfu") {
			return true
		}
		return len(nonOptions(args)) > 0 &&
			!hasAnyArg(args, "-l", "--list", "--contains", "--merged", "--no-merged", "--points-at")
	}
	return false
}

// dangerousGitConfig reports whether a "-c key=value" can run a program or
// define a command (alias).
func dangerousGitConfig(key string) bool {
	key = strings.ToLower(key)
	for _, p := range []string{"alias.", "credential.", "gpg.", "include.", "includeif.", "filter.", "pager.", "url."} {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	switch key {
	case "core.pager", "core.editor", "core.sshcommand", "core.fsmonitor", "core.hookspath", "core.askpass",
		"core.gitproxy", "diff.external", "sequence.editor", "merge.tool", "diff.tool":
		return true
	}
	return false
}

// gitGlobalProblem inspects git's global options (before the subcommand).
func gitGlobalProblem(globals []string) string {
	for i := 0; i < len(globals); i++ {
		g := globals[i]
		var kv string
		switch {
		case (g == "-c" || g == "--config-env") && i+1 < len(globals):
			kv = globals[i+1]
			i++
		case strings.HasPrefix(g, "--config-env="):
			kv = strings.TrimPrefix(g, "--config-env=")
		case g == "--exec-path" || strings.HasPrefix(g, "--exec-path="):
			return "git --exec-path can run arbitrary programs"
		}
		if kv != "" {
			key, _, _ := strings.Cut(kv, "=")
			if dangerousGitConfig(key) {
				return fmt.Sprintf("git -c %s can define a command or run a program", key)
			}
		}
	}
	return ""
}

// ---- Bash ----

// writeTargets returns the words a command may write to, for the commands
// whose effect on files is clear from their arguments.
func writeTargets(words []string) []string {
	if len(words) == 0 {
		return nil
	}
	name, args := filepath.Base(words[0]), words[1:]
	switch name {
	case "rm", "rmdir", "unlink", "truncate", "touch", "chmod", "chown", "chgrp", "shred", "tee", "mv":
		return nonOptions(args)
	case "cp", "install", "ln", "rsync":
		var out []string
		for i := 0; i < len(args); i++ {
			switch {
			case (args[i] == "-t" || args[i] == "--target-directory") && i+1 < len(args):
				out = append(out, args[i+1])
				i++
			case strings.HasPrefix(args[i], "--target-directory="):
				out = append(out, strings.TrimPrefix(args[i], "--target-directory="))
			}
		}
		if n := nonOptions(args); len(n) > 0 {
			out = append(out, n[len(n)-1])
		}
		return out
	case "sed", "gsed", "perl", "ruby":
		if hasAnyArg(args, "--in-place") || shortCluster(args, "i") {
			return nonOptions(args)
		}
	case "dd":
		var out []string
		for _, a := range args {
			if strings.HasPrefix(a, "of=") {
				out = append(out, strings.TrimPrefix(a, "of="))
			}
		}
		return out
	}
	return nil
}

var writeRedirOps = map[string]bool{">": true, ">>": true, ">|": true, "&>": true, "&>>": true, "<>": true, ">&": true}

// redirectWrites reports whether a redirection may create or write a file.
func redirectWrites(r redirect) bool {
	if !writeRedirOps[r.Op] {
		return false
	}
	if r.Op == ">&" && (isDigits(r.Target) || r.Target == "-") {
		return false // file descriptor duplication
	}
	return true
}

func guardBash(role string, in guardInput) guardVerdict {
	if role == "docs" {
		return deny("fa-docwriter has no Bash access (documentation files only)")
	}
	info := parseShellInfo(in.Command)
	cwds := []string{in.Cwd}
	for _, c := range effectiveCmds(info.Cmds, 0) {
		if v := commonBashRules(c, in, &cwds); v.Deny {
			return v
		}
	}
	if role == "review" {
		return reviewerBash(info, in)
	}
	if !info.Complete && strings.TrimSpace(in.Command) != "" {
		return guardVerdict{Warn: "the command could not be parsed completely; the PLAN.md/.ref/git rules were applied to the part that could be"}
	}
	return permit
}

// trackCd follows "cd DIR" and "pushd DIR": the directories the following
// commands may run in. Subshell scoping is not modeled, so every directory seen
// stays a candidate (the original one included).
func trackCd(words []string, in guardInput, cwds *[]string) {
	if len(words) == 0 {
		return
	}
	if n := filepath.Base(words[0]); n != "cd" && n != "pushd" {
		return
	}
	arg := "~"
	if no := nonOptions(words[1:]); len(no) > 0 {
		arg = no[0]
	}
	arg = expandHome(arg, in.Home)
	if arg == "-" || hasWild(arg) || arg == "~" || len(*cwds) >= 32 {
		return
	}
	for _, cwd := range append([]string(nil), *cwds...) {
		d := absPath(arg, cwd)
		dup := false
		for _, e := range *cwds {
			dup = dup || e == d
		}
		if !dup {
			*cwds = append(*cwds, d)
		}
	}
}

func commonBashRules(c simpleCmd, in guardInput, cwds *[]string) guardVerdict {
	trackCd(c.Words, in, cwds)
	for _, r := range c.Redirs {
		if redirectWrites(r) {
			if kind := in.protectedAny(r.Target, *cwds); kind != "" {
				return deny("%s", protectedMessage(kind, r.Target))
			}
		}
	}
	if globals, sub, args, ok := gitParse(c.Words); ok {
		if why := gitGlobalProblem(globals); why != "" {
			return deny("%s: not allowed for sub-agents (CLAUDE.md 16.3)", why)
		}
		if gitMutates(sub, args) {
			return deny("git %s is not allowed for sub-agents: it changes history, the index, the configuration or the work tree, and only the orchestrator does that (CLAUDE.md 16.3)", sub)
		}
	}
	if sub := planWrites(c.Words); sub != "" {
		return deny("harness plan %s edits PLAN.md and docs/plan/: only the orchestrator may run it (CLAUDE.md 13)", sub)
	}
	if shellReadsStdin(c.Words) {
		return deny("a shell that reads its commands from stdin cannot be checked; write the command out instead")
	}
	for _, t := range writeTargets(c.Words) {
		if kind := in.protectedAny(t, *cwds); kind != "" {
			return deny("%s", protectedMessage(kind, t))
		}
	}
	return permit
}

// planWrites returns the subcommand ("set", "split", "summary --write") if the
// words run a "harness plan" command that writes the plan files, "" otherwise.
// The program is found anywhere, so "go run ./tools/harness plan set" and wrappers
// match.
func planWrites(words []string) string {
	for i := 0; i+2 < len(words); i++ {
		if filepath.Base(words[i]) != "harness" || words[i+1] != "plan" {
			continue
		}
		switch sub := words[i+2]; sub {
		case "set", "split":
			return sub
		case "summary":
			for _, w := range words[i+3:] {
				if w == "--write" || w == "-write" || strings.HasPrefix(w, "--write=") || strings.HasPrefix(w, "-write=") {
					return "summary --write"
				}
			}
		}
	}
	return ""
}

// shellReadsStdin reports whether the command is a shell that runs what it
// reads from stdin ("... | sh", "bash -s", "bash -").
func shellReadsStdin(words []string) bool {
	if len(words) == 0 || !shellNames[filepath.Base(words[0])] {
		return false
	}
	for _, w := range words[1:] {
		switch {
		case w == "-s" || w == "-":
			return true
		case strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--") && strings.ContainsAny(w[1:], "c"):
			return false // "-c script"
		case !strings.HasPrefix(w, "-"):
			return false // a script file
		}
	}
	return true
}

// ---- fa-reviewer: read-only Bash allowlist ----

var reviewerSimple = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "grep": true, "egrep": true, "fgrep": true,
	"wc": true, "diff": true, "cmp": true, "cut": true, "tr": true, "nl": true,
	"pwd": true, "stat": true, "tree": true, "which": true, "basename": true,
	"dirname": true, "realpath": true, "readlink": true, "echo": true, "printf": true,
	"true": true, "false": true, ":": true, "test": true, "[": true, "date": true, "uname": true,
	"cd": true, "column": true, "fold": true, "expand": true, "comm": true, "join": true,
	"paste": true, "rev": true, "tac": true, "seq": true, "id": true, "whoami": true, "du": true,
	"df": true, "jq": true, "od": true,
}

var reviewerGitSubs = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "blame": true, "ls-files": true,
	"ls-tree": true, "rev-parse": true, "rev-list": true, "cat-file": true, "merge-base": true,
	"describe": true, "shortlog": true, "diff-tree": true, "show-ref": true, "name-rev": true,
	"grep": true, "for-each-ref": true, "cherry": true,
	"branch": true, "tag": true, "stash": true, "worktree": true, "config": true,
}

var reviewerMake = map[string]bool{"test": true, "lint": true, "verify": true, "verify-quick": true, "fmt-check": true}

var reviewerGo = map[string]bool{"test": true, "vet": true, "build": true, "list": true, "doc": true, "version": true, "env": true}

// goDeniedFlags are go command flags (compared without leading dashes, "test."
// prefix and value) that write files, run other programs or start long jobs.
var goDeniedFlags = map[string]bool{
	"o": true, "exec": true, "coverprofile": true, "cpuprofile": true, "memprofile": true,
	"blockprofile": true, "mutexprofile": true, "trace": true, "fuzz": true, "vettool": true,
	"toolexec": true, "overlay": true, "modfile": true, "c": true, "w": true, "outputdir": true,
	"fuzzcachedir": true, "testlogfile": true,
}

func goFlagDenied(sub string, args []string) (string, bool) {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		name := strings.TrimLeft(a, "-")
		name = strings.TrimPrefix(name, "test.")
		name, _, _ = strings.Cut(name, "=")
		if goDeniedFlags[name] || (sub == "env" && name == "u") {
			return a, true
		}
	}
	return "", false
}

// reviewerEnvDenied reports whether a leading VAR=value assignment can change
// what a command does beyond its arguments (git, go, the loader, the shell).
func reviewerEnvDenied(name string) bool {
	for _, p := range []string{"GIT_", "GO", "LD_", "DYLD_", "XDG_", "BASH_", "LC_"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	switch name {
	case "PATH", "PAGER", "EDITOR", "VISUAL", "IFS", "SHELL", "HOME", "ENV", "CDPATH", "PROMPT_COMMAND", "LANG":
		return true
	}
	return false
}

func reviewerBash(info shellInfo, in guardInput) guardVerdict {
	if !info.Complete {
		return deny("fa-reviewer: the command cannot be fully parsed, so it cannot be shown to be read-only: %s", truncate(in.Command, 80))
	}
	if info.Subst || info.Heredoc || info.Arith {
		return deny("fa-reviewer: command substitution, backticks, here-documents and arithmetic expansion are not allowed (read-only checks do not need them): %s", truncate(in.Command, 80))
	}
	for _, c := range info.Cmds {
		for _, r := range c.Redirs {
			if redirectWrites(r) && r.Target != "/dev/null" {
				return deny("fa-reviewer is read-only: redirection %s%s writes a file", r.Op, r.Target)
			}
		}
		for _, w := range c.Words {
			if !isAssignment(w) {
				break
			}
			if name, _, _ := strings.Cut(w, "="); reviewerEnvDenied(name) {
				return deny("fa-reviewer may not set %s for a command (it can change what git, go or the shell do)", name)
			}
		}
		words := stripLeading(c.Words)
		if len(words) == 0 {
			continue
		}
		if ok, why := reviewerAllows(words); !ok {
			return deny("fa-reviewer may only run read-only commands (allowlist, CLAUDE.md 16.3): %s: %s", truncate(strings.Join(words, " "), 60), why)
		}
	}
	return permit
}

var systemDirs = []string{"/bin/", "/usr/bin/", "/usr/local/bin/", "/opt/homebrew/bin/", "/usr/sbin/", "/sbin/"}

// reviewerAllows checks one command against the read-only allowlist.
func reviewerAllows(words []string) (bool, string) {
	name := words[0]
	base := filepath.Base(name)
	args := words[1:]
	if strings.Contains(name, "/") {
		switch base {
		case "harness", "verify-quick", "fmt-check":
		default:
			sys := false
			for _, d := range systemDirs {
				sys = sys || strings.HasPrefix(name, d)
			}
			if !sys {
				return false, "unknown program path"
			}
		}
	}
	switch base {
	case "git":
		return reviewerGitAllows(words)
	case "go":
		if len(args) == 0 || !reviewerGo[args[0]] {
			return false, "go subcommand not allowed (build, vet, test, list, doc, version and env only)"
		}
		if f, bad := goFlagDenied(args[0], args[1:]); bad {
			return false, "go flag " + f + " writes files or runs a program"
		}
		return true, ""
	case "gofmt":
		if hasAnyArg(args, "-w", "--w") || shortCluster(args, "w") {
			return false, "gofmt -w rewrites files"
		}
		return true, ""
	case "golangci-lint":
		if len(args) == 0 || args[0] != "run" || hasAnyArg(args, "--fix", "-fix") {
			return false, "only golangci-lint run (without --fix) is allowed"
		}
		return true, ""
	case "make":
		for _, a := range args {
			switch {
			case a == "--no-print-directory" || a == "-n" || a == "-s" || a == "-k" || strings.HasPrefix(a, "-j"):
			case strings.HasPrefix(a, "-"):
				return false, "make option not allowed"
			case isAssignment(a):
				return false, "make variable assignments are not allowed"
			case !reviewerMake[a]:
				return false, "make target " + a + " is not allowed (test, lint, verify, verify-quick, fmt-check)"
			}
		}
		return true, ""
	case "harness":
		if len(args) == 0 {
			return true, ""
		}
		switch args[0] {
		case "plan":
			if len(args) > 1 && (args[1] == "list" || args[1] == "show" || args[1] == "next" || args[1] == "lint" || args[1] == "summary") {
				return true, ""
			}
		case "report":
			if len(args) > 1 && (args[1] == "show" || args[1] == "validate") {
				return true, ""
			}
		case "scope":
			if len(args) > 1 && args[1] == "check" {
				return true, ""
			}
		case "metrics", "help":
			return true, ""
		}
		return false, "harness subcommand not allowed"
	case "verify-quick", "fmt-check":
		return true, ""
	case "find":
		if hasAnyArg(args, "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf", "-fls") {
			return false, "find option deletes, writes or executes"
		}
		return true, ""
	case "sed", "gsed":
		return sedReadOnly(args)
	case "sort":
		if hasAnyArg(args, "-o", "--output") || shortCluster(args, "o") {
			return false, "sort -o writes a file"
		}
		return true, ""
	case "uniq":
		if len(nonOptions(args)) > 1 {
			return false, "uniq with an output file"
		}
		return true, ""
	case "rg":
		if hasAnyArg(args, "--pre", "--hostname-bin") {
			return false, "rg --pre runs a program"
		}
		return true, ""
	case "tree":
		if hasAnyArg(args, "-o") {
			return false, "tree -o writes a file"
		}
		return true, ""
	}
	if reviewerSimple[base] {
		return true, ""
	}
	return false, "not in the allowlist"
}

// reviewerGitAllows applies the read-only git allowlist: only -C and a few
// harmless global options, only the listed subcommands, and no flag that writes
// a file or starts a program.
func reviewerGitAllows(words []string) (bool, string) {
	globals, sub, args, ok := gitParse(words)
	if !ok {
		return false, "no git subcommand"
	}
	for i := 0; i < len(globals); i++ {
		g := globals[i]
		switch g {
		case "-C":
			i++
		case "--no-pager", "--no-optional-locks":
		default:
			return false, "git global option " + g + " is not allowed (only -C DIR)"
		}
	}
	if !reviewerGitSubs[sub] {
		return false, "git " + sub + " is not read-only"
	}
	if gitMutates(sub, args) {
		return false, "git " + sub + " would change the repository"
	}
	if hasArgPrefix(args, "--output", "-O", "--ext-diff", "--paginate", "--open-files-in-pager", "--exec", "--upload-pack", "--git-dir", "--work-tree") {
		return false, "git option writes a file or starts a program"
	}
	switch sub {
	case "branch":
		for _, a := range args {
			if strings.HasPrefix(a, "-") && !branchFlagOK(a) {
				return false, "git branch flag " + a + " is not a listing flag"
			}
		}
	case "tag":
		for _, a := range args {
			if strings.HasPrefix(a, "-") && !tagFlagOK(a) {
				return false, "git tag flag " + a + " is not a listing flag"
			}
		}
	}
	return true, ""
}

func flagIn(a string, exact []string, prefixes []string) bool {
	for _, e := range exact {
		if a == e {
			return true
		}
	}
	for _, p := range prefixes {
		if strings.HasPrefix(a, p) {
			return true
		}
	}
	return false
}

func branchFlagOK(a string) bool {
	return flagIn(a, []string{"-a", "-r", "-v", "-vv", "-l", "--list", "--show-current", "--contains", "--no-contains",
		"--merged", "--no-merged", "--points-at", "--all", "--remotes", "--verbose", "-q", "--column", "--no-column",
		"--color", "--no-color", "--omit-empty", "-i", "--ignore-case"}, []string{"--format=", "--sort=", "--abbrev=", "--contains=", "--merged=", "--no-merged=", "--points-at="})
}

func tagFlagOK(a string) bool {
	if strings.HasPrefix(a, "-n") {
		return true
	}
	return flagIn(a, []string{"-l", "--list", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at",
		"-i", "--ignore-case", "--column", "--no-column", "--color", "--no-color"}, []string{"--format=", "--sort=", "--contains=", "--merged=", "--no-merged=", "--points-at="})
}

var (
	sedAddrPrint = regexp.MustCompile(`^(?:(?:\d+|\$|/[^/\\]*/I?)(?:,(?:\d+|\$|/[^/\\]*/I?|\+\d+))?)?\s*!?\s*p$`)
	sedFlags     = regexp.MustCompile(`^[gpiImM0-9]*$`)
)

// sedReadOnly allows sed only for simple printing and one substitution: no -i,
// -e, -f or --expression, and no script that can contain w, W, e, r or R
// commands or flags.
func sedReadOnly(args []string) (bool, string) {
	var script string
	haveScript := false
	for _, a := range args {
		switch {
		case a == "--":
			continue
		case a == "-n" || a == "-E" || a == "-r" || a == "--quiet" || a == "--silent" || a == "--regexp-extended" ||
			(len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.Trim(a[1:], "nEr") == ""):
		case strings.HasPrefix(a, "-"):
			return false, "sed option " + a + " is not allowed (only -n, -E, -r)"
		case !haveScript:
			script, haveScript = a, true
		}
	}
	if !haveScript {
		return false, "sed without a script"
	}
	if strings.ContainsAny(script, "\n\r") {
		return false, "sed script with several lines"
	}
	if sedAddrPrint.MatchString(strings.TrimSpace(script)) || sedSubstOK(strings.TrimSpace(script)) {
		return true, ""
	}
	return false, "sed script is not a plain print (N,Mp, /re/p) or a single s/old/new/[gpiI] substitution"
}

// sedSubstOK recognizes one "s" command whose flags cannot write or execute.
func sedSubstOK(script string) bool {
	rs := []rune(script)
	if len(rs) < 4 || rs[0] != 's' {
		return false
	}
	delim := rs[1]
	if delim == '\\' || delim == ' ' || delim == ';' || delim == '\n' || delim >= '0' && delim <= '9' || delim >= 'a' && delim <= 'z' || delim >= 'A' && delim <= 'Z' {
		return false
	}
	seen := 0
	i := 2
	for ; i < len(rs) && seen < 2; i++ {
		switch rs[i] {
		case '\\':
			i++
		case delim:
			seen++
		}
	}
	return seen == 2 && sedFlags.MatchString(string(rs[i:]))
}
