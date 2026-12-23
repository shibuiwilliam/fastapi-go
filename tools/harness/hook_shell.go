package main

import (
	"path/filepath"
	"strings"
)

// A small, forgiving shell parser for the PreToolUse guard.
//
// It does not execute or expand anything. It splits a command line into simple
// commands (words and redirections), looks into command substitutions,
// subshells, "bash -c" strings and here-documents, and removes quoting, so that
// the guard can ask "which programs run, and which files do they write?". It is
// a best effort: the shell is too rich to analyze completely, which is why the
// guard is one layer of defence next to permissions and the SubagentStop scope
// check, and why the reviewer allowlist refuses what it cannot parse.
//
// Besides the commands, the parser reports which hard-to-analyze constructs the
// text uses (shellInfo): command substitution, here-documents, arithmetic.
// Expansions inside unquoted here-document bodies and inside $(( )) are parsed
// too, since they run.

// substMark stands in a word for a command substitution or arithmetic
// expansion whose value is unknown.
const substMark = "\x00"

// redirect is one redirection of a simple command.
type redirect struct {
	Op     string // >, >>, >|, &>, &>>, >&, <, <<, <<-, <<<, <&, <>
	Target string
}

// simpleCmd is one command: its words (quotes removed) and redirections.
type simpleCmd struct {
	Words  []string
	Redirs []redirect
}

type heredoc struct {
	delim  string
	strip  bool // "<<-": leading tabs of the body lines are ignored
	quoted bool // a quoted delimiter: the body is not expanded
}

type shParser struct {
	rs       []rune
	i        int
	cmds     []simpleCmd
	complete bool
	heredocs []heredoc

	subst, heredoc, arith bool // constructs seen (see shellInfo)
}

// shellInfo is the result of parsing a command line.
type shellInfo struct {
	Cmds     []simpleCmd
	Complete bool // false: the text ends inside a quote, substitution or here-document
	Subst    bool // command substitution, backticks or process substitution
	Heredoc  bool // a here-document ("<<", "<<-"; not "<<<")
	Arith    bool // $(( )) or (( ))
}

// parseShellInfo parses s. Inner commands (in substitutions, subshells and
// here-document expansions) come before the command that contains them.
func parseShellInfo(s string) shellInfo {
	p := &shParser{rs: []rune(s), complete: true}
	p.seq(false)
	return shellInfo{Cmds: p.cmds, Complete: p.complete, Subst: p.subst, Heredoc: p.heredoc, Arith: p.arith}
}

// parseShell returns every simple command found in s, including those inside
// substitutions and subshells (inner commands come before the command that
// contains them). complete is false when the text ends inside a quote,
// substitution or here-document; what was parsed up to there is still returned.
func parseShell(s string) (cmds []simpleCmd, complete bool) {
	info := parseShellInfo(s)
	return info.Cmds, info.Complete
}

func (p *shParser) merge(sub *shParser) {
	p.cmds = append(p.cmds, sub.cmds...)
	p.complete = p.complete && sub.complete
	p.subst = p.subst || sub.subst
	p.heredoc = p.heredoc || sub.heredoc
	p.arith = p.arith || sub.arith
}

// expandText parses the expansions ($(...), backticks, $(( ))) that occur in
// text the shell expands without word splitting: an unquoted here-document body
// or an arithmetic expression.
func (p *shParser) expandText(text string) {
	sub := &shParser{rs: []rune(text), complete: true}
	for sub.i < len(sub.rs) {
		switch r := sub.rs[sub.i]; {
		case r == '\\':
			sub.i += 2
		case r == '$' && sub.peek(1) == '(' && sub.peek(2) == '(':
			sub.arithmetic()
		case r == '$' && sub.peek(1) == '(':
			sub.i += 2
			sub.subst = true
			sub.seq(true)
		case r == '`':
			sub.i++
			sub.subst = true
			sub.backtick()
		default:
			sub.i++
		}
	}
	p.merge(sub)
}

func (p *shParser) peek(off int) rune {
	if p.i+off < len(p.rs) {
		return p.rs[p.i+off]
	}
	return 0
}

// seq parses commands until the end of input or, with inParen, the matching ")".
func (p *shParser) seq(inParen bool) {
	var (
		cur     simpleCmd
		word    strings.Builder
		inWord  bool
		quoted  bool // the current word contained quoting
		pending *redirect
	)
	endWord := func() {
		if !inWord {
			return
		}
		w, wasQuoted := word.String(), quoted
		word.Reset()
		inWord, quoted = false, false
		if pending != nil {
			pending.Target = w
			if strings.HasPrefix(pending.Op, "<<") && pending.Op != "<<<" {
				p.heredoc = true
				p.heredocs = append(p.heredocs, heredoc{delim: w, strip: pending.Op == "<<-", quoted: wasQuoted})
			}
			cur.Redirs = append(cur.Redirs, *pending)
			pending = nil
			return
		}
		cur.Words = append(cur.Words, w)
	}
	endCmd := func() {
		endWord()
		if pending != nil {
			cur.Redirs = append(cur.Redirs, *pending)
			pending = nil
		}
		if len(cur.Words) > 0 || len(cur.Redirs) > 0 {
			p.cmds = append(p.cmds, cur)
		}
		cur = simpleCmd{}
	}
	add := func(r rune) { word.WriteRune(r); inWord = true }
	subst := func() { // p.i is just after the opening "("
		p.i++
		p.subst = true
		p.seq(true)
		word.WriteString(substMark)
		inWord = true
	}
	startRedirect := func(op string) {
		// "2>file": a word made of digits right before the operator is a file descriptor.
		if inWord && pending == nil && isDigits(word.String()) {
			word.Reset()
			inWord = false
		}
		endWord()
		if pending != nil { // "> >": the previous operator had no target
			cur.Redirs = append(cur.Redirs, *pending)
		}
		pending = &redirect{Op: op}
	}

	for p.i < len(p.rs) {
		r := p.rs[p.i]
		switch {
		case r == ' ' || r == '\t' || r == '\r':
			endWord()
			p.i++
		case r == '\n':
			endCmd()
			p.i++
			p.skipHeredocs()
		case r == ';':
			endCmd()
			p.i++
		case r == '&':
			if p.peek(1) == '>' {
				op := "&>"
				p.i += 2
				if p.peek(0) == '>' {
					op = "&>>"
					p.i++
				}
				startRedirect(op)
				continue
			}
			endCmd()
			p.i++
			if p.peek(0) == '&' {
				p.i++
			}
		case r == '|':
			endCmd()
			p.i++
			if p.peek(0) == '|' || p.peek(0) == '&' {
				p.i++
			}
		case r == '(':
			if !inWord && pending == nil && len(cur.Words) == 0 && len(cur.Redirs) == 0 && p.peek(1) == '(' {
				if end, ok := p.arithCommandEnd(); ok { // "(( a << b ))" is arithmetic, not a subshell
					p.expandText(string(p.rs[p.i+2 : end]))
					p.arith = true
					p.i = end + 2
					continue
				}
			}
			endCmd()
			p.i++
		case r == ')':
			endCmd()
			p.i++
			if inParen {
				return
			}
		case r == '<' && p.peek(1) == '(', r == '>' && p.peek(1) == '(':
			p.i++
			subst()
		case r == '<':
			op := "<"
			switch {
			case p.peek(1) == '<' && p.peek(2) == '<':
				op = "<<<"
			case p.peek(1) == '<' && p.peek(2) == '-':
				op = "<<-"
			case p.peek(1) == '<':
				op = "<<"
			case p.peek(1) == '&':
				op = "<&"
			case p.peek(1) == '>':
				op = "<>"
			}
			p.i += len(op)
			startRedirect(op)
		case r == '>':
			op := ">"
			switch p.peek(1) {
			case '>':
				op = ">>"
			case '|':
				op = ">|"
			case '&':
				op = ">&"
			}
			p.i += len(op)
			startRedirect(op)
		case r == '#' && !inWord:
			for p.i < len(p.rs) && p.rs[p.i] != '\n' {
				p.i++
			}
		case r == '\\':
			p.i++
			if p.i >= len(p.rs) {
				break
			}
			if p.rs[p.i] != '\n' { // backslash-newline joins lines
				add(p.rs[p.i])
				quoted = true
			}
			p.i++
		case r == '\'':
			p.i++
			inWord, quoted = true, true
			closed := false
			for p.i < len(p.rs) {
				if p.rs[p.i] == '\'' {
					closed = true
					p.i++
					break
				}
				word.WriteRune(p.rs[p.i])
				p.i++
			}
			if !closed {
				p.complete = false
			}
		case r == '"':
			p.i++
			inWord, quoted = true, true
			p.doubleQuoted(&word)
		case r == '$' && p.peek(1) == '\'':
			p.i += 2
			inWord, quoted = true, true
			p.ansiC(&word)
		case r == '`':
			p.i++
			inWord = true
			p.subst = true
			p.backtick()
			word.WriteString(substMark)
		case r == '$' && p.peek(1) == '(' && p.peek(2) == '(':
			p.arithmetic()
			word.WriteString(substMark)
			inWord = true
		case r == '$' && p.peek(1) == '(':
			p.i++
			subst()
		default:
			add(r)
			p.i++
		}
	}
	endCmd()
	if inParen {
		p.complete = false // ran out of input before the closing ")"
	}
}

// doubleQuoted reads up to the closing quote; p.i is just after the opening one.
func (p *shParser) doubleQuoted(word *strings.Builder) {
	for p.i < len(p.rs) {
		r := p.rs[p.i]
		switch {
		case r == '"':
			p.i++
			return
		case r == '\\' && p.i+1 < len(p.rs):
			switch n := p.rs[p.i+1]; n {
			case '"', '\\', '$', '`':
				word.WriteRune(n)
			case '\n':
			default:
				word.WriteRune('\\')
				word.WriteRune(n)
			}
			p.i += 2
		case r == '$' && p.peek(1) == '(' && p.peek(2) == '(':
			p.arithmetic()
			word.WriteString(substMark)
		case r == '$' && p.peek(1) == '(':
			p.i += 2
			p.subst = true
			p.seq(true)
			word.WriteString(substMark)
		case r == '`':
			p.i++
			p.subst = true
			p.backtick()
			word.WriteString(substMark)
		default:
			word.WriteRune(r)
			p.i++
		}
	}
	p.complete = false
}

// backtick parses `...`; p.i is just after the opening backtick.
func (p *shParser) backtick() {
	start := p.i
	for p.i < len(p.rs) {
		switch p.rs[p.i] {
		case '\\':
			p.i += 2
			continue
		case '`':
			sub := &shParser{rs: p.rs[start:p.i], complete: true}
			sub.seq(false)
			p.merge(sub)
			p.i++
			return
		}
		p.i++
	}
	sub := &shParser{rs: p.rs[start:], complete: true}
	sub.seq(false)
	p.merge(sub)
	p.complete = false
}

// arithmetic skips $(( ... )) and parses the expansions inside it; p.i is at the "$".
func (p *shParser) arithmetic() {
	p.arith = true
	p.i += 3
	start := p.i
	depth := 0
	for p.i < len(p.rs) {
		switch p.rs[p.i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				p.expandText(string(p.rs[start:p.i]))
				p.i++
				if p.peek(0) == ')' {
					p.i++
				}
				return
			}
			depth--
		}
		p.i++
	}
	p.expandText(string(p.rs[start:]))
	p.complete = false
}

// arithCommandEnd finds the "))" that closes a "((" command at p.i. ok is false
// if the text is rather a nested subshell such as "((a); b)".
func (p *shParser) arithCommandEnd() (end int, ok bool) {
	depth := 0
	for j := p.i + 2; j < len(p.rs); j++ {
		switch p.rs[j] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
				continue
			}
			if j+1 < len(p.rs) && p.rs[j+1] == ')' {
				return j, true
			}
			return 0, false
		}
	}
	return 0, false
}

// ansiC reads a $'...' string (p.i is after the opening quote), decoding the
// common backslash escapes so that the resulting word is what the shell sees.
func (p *shParser) ansiC(word *strings.Builder) {
	for p.i < len(p.rs) {
		r := p.rs[p.i]
		if r == '\'' {
			p.i++
			return
		}
		if r != '\\' || p.i+1 >= len(p.rs) {
			word.WriteRune(r)
			p.i++
			continue
		}
		n := p.rs[p.i+1]
		p.i += 2
		switch {
		case n == 'n':
			word.WriteByte('\n')
		case n == 't':
			word.WriteByte('\t')
		case n == 'r':
			word.WriteByte('\r')
		case n == 'a':
			word.WriteByte(7)
		case n == 'b':
			word.WriteByte(8)
		case n == 'f':
			word.WriteByte(12)
		case n == 'v':
			word.WriteByte(11)
		case n == 'e' || n == 'E':
			word.WriteByte(27)
		case n == 'x':
			v, k := 0, 0
			for k < 2 && p.i < len(p.rs) && isHexDigit(p.rs[p.i]) {
				v = v*16 + hexVal(p.rs[p.i])
				p.i++
				k++
			}
			word.WriteRune(rune(v))
		case n >= '0' && n <= '7':
			v, k := int(n-'0'), 1
			for k < 3 && p.i < len(p.rs) && p.rs[p.i] >= '0' && p.rs[p.i] <= '7' {
				v = v*8 + int(p.rs[p.i]-'0')
				p.i++
				k++
			}
			word.WriteRune(rune(v))
		default: // \\ \' \" \? and unknown escapes
			if n != '\\' && n != '\'' && n != '"' && n != '?' {
				word.WriteRune('\\')
			}
			word.WriteRune(n)
		}
	}
	p.complete = false
}

func isHexDigit(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

func hexVal(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	}
	return int(r-'A') + 10
}

// skipHeredocs consumes the bodies of the here-documents opened on the line
// that just ended. The body of an unquoted here-document is expanded by the
// shell, so the substitutions in it are parsed.
func (p *shParser) skipHeredocs() {
	for _, h := range p.heredocs {
		found := false
		var body strings.Builder
		for p.i < len(p.rs) {
			end := p.i
			for end < len(p.rs) && p.rs[end] != '\n' {
				end++
			}
			line := string(p.rs[p.i:end])
			p.i = end
			if p.i < len(p.rs) {
				p.i++
			}
			cmp := line
			if h.strip {
				cmp = strings.TrimLeft(line, "\t")
			}
			if cmp == h.delim {
				found = true
				break
			}
			body.WriteString(line + "\n")
		}
		if !found {
			p.complete = false
		}
		if !h.quoted {
			p.expandText(body.String())
		}
	}
	p.heredocs = nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// reservedLeading are shell keywords that may precede a command.
var reservedLeading = map[string]bool{
	"{": true, "}": true, "!": true, "if": true, "then": true, "elif": true, "else": true,
	"fi": true, "do": true, "done": true, "while": true, "until": true, "time": true,
}

var shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true}

func isAssignment(w string) bool {
	i := strings.IndexByte(w, '=')
	if i <= 0 {
		return false
	}
	for j, r := range w[:i] {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (j == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// stripLeading removes variable assignments and shell keywords in front of a command.
func stripLeading(words []string) []string {
	for len(words) > 0 && (isAssignment(words[0]) || reservedLeading[words[0]]) {
		words = words[1:]
	}
	return words
}

// optionsWithArg lists, per wrapper command, the options that consume the next word.
var wrapperOptArg = map[string]map[string]bool{
	"env":     {"-u": true, "-C": true, "-S": true, "--unset": true, "--chdir": true},
	"sudo":    {"-u": true, "-g": true, "-h": true, "-p": true, "-C": true, "-D": true, "-R": true, "-T": true, "-U": true},
	"doas":    {"-u": true, "-C": true},
	"nice":    {"-n": true},
	"ionice":  {"-c": true, "-n": true, "-p": true},
	"timeout": {"-s": true, "-k": true, "--signal": true, "--kill-after": true},
	"xargs":   {"-n": true, "-I": true, "-L": true, "-P": true, "-s": true, "-E": true, "-d": true, "-a": true},
	"stdbuf":  {"-i": true, "-o": true, "-e": true},
	"command": {}, "builtin": {}, "exec": {}, "nohup": {}, "setsid": {},
}

// unwrap removes wrapper commands (env, sudo, command, timeout, xargs, ...) in
// front of the command that actually runs.
func unwrap(words []string) []string {
	for range 8 {
		words = stripLeading(words)
		if len(words) == 0 {
			return words
		}
		name := filepath.Base(words[0])
		optArg, isWrapper := wrapperOptArg[name]
		if !isWrapper {
			return words
		}
		rest := words[1:]
		for len(rest) > 0 {
			w := rest[0]
			switch {
			case w == "--":
				rest = rest[1:]
				goto done
			case strings.HasPrefix(w, "-") && len(w) > 1:
				if optArg[w] && len(rest) > 1 {
					rest = rest[2:]
				} else {
					rest = rest[1:]
				}
			case name == "env" && isAssignment(w):
				rest = rest[1:]
			case name == "timeout" && isDuration(w):
				rest = rest[1:]
				goto done
			default:
				goto done
			}
		}
	done:
		words = rest
	}
	return words
}

func isDuration(w string) bool {
	if w == "" {
		return false
	}
	for i, r := range w {
		if r >= '0' && r <= '9' || r == '.' {
			continue
		}
		return i == len(w)-1 && strings.ContainsRune("smhd", r)
	}
	return true
}

// effectiveCmds returns the commands that really run: wrappers and leading
// assignments are removed, and the scripts given to "sh -c" are parsed and
// added (before the shell command itself).
func effectiveCmds(cmds []simpleCmd, depth int) []simpleCmd {
	var out []simpleCmd
	for _, c := range cmds {
		words := unwrap(c.Words)
		if len(words) == 0 {
			// "> PLAN.md", "{ ...; } > PLAN.md", "exec > PLAN.md": nothing runs, but the
			// redirections still do.
			if len(c.Redirs) > 0 {
				out = append(out, simpleCmd{Redirs: c.Redirs})
			}
			continue
		}
		if filepath.Base(words[0]) == "eval" && depth < 4 {
			inner, _ := parseShell(strings.Join(words[1:], " "))
			out = append(out, effectiveCmds(inner, depth+1)...)
		}
		if shellNames[filepath.Base(words[0])] && depth < 4 {
			for i := 1; i < len(words); i++ {
				w := words[i]
				if strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--") && strings.ContainsRune(w[1:], 'c') && i+1 < len(words) {
					inner, _ := parseShell(words[i+1])
					out = append(out, effectiveCmds(inner, depth+1)...)
					break
				}
				if !strings.HasPrefix(w, "-") {
					break
				}
			}
		}
		out = append(out, simpleCmd{Words: words, Redirs: c.Redirs})
	}
	return out
}

// gitOptArg are the global git options that take their value as the next word.
var gitOptArg = map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true,
	"--exec-path": true, "--super-prefix": true, "--config-env": true}

// gitParse splits a git command line into its global options (with their
// values), the subcommand and the subcommand's arguments. ok is false if the
// command is not git or has no subcommand.
func gitParse(words []string) (globals []string, sub string, args []string, ok bool) {
	if len(words) == 0 || filepath.Base(words[0]) != "git" {
		return nil, "", nil, false
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case gitOptArg[w]:
			globals = append(globals, w)
			if i+1 < len(words) {
				globals = append(globals, words[i+1])
			}
			i++
		case strings.HasPrefix(w, "-"):
			globals = append(globals, w)
		default:
			return globals, w, words[i+1:], true
		}
	}
	return globals, "", nil, false
}

// gitSubcommand returns the git subcommand and its arguments, skipping git's
// global options. ok is false if the command is not git or has no subcommand.
func gitSubcommand(words []string) (sub string, args []string, ok bool) {
	_, sub, args, ok = gitParse(words)
	return sub, args, ok
}

// nonOptions returns the words that do not start with "-".
func nonOptions(words []string) []string {
	var out []string
	for _, w := range words {
		if !strings.HasPrefix(w, "-") || w == "-" {
			out = append(out, w)
		}
	}
	return out
}
