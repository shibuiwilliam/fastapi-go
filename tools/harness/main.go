// Command harness is the development harness CLI (CLAUDE.md section 16).
//
// It deals with the deterministic parts of the sub-agent workflow: parsing and
// updating PLAN.md, generating briefs, validating and recording reports,
// checking scopes, summarizing metrics and running the Claude Code hooks. It
// uses the standard library only.
package main

import (
	"fmt"
	"io"
	"os"
	"time"
)

const usage = `usage: harness <command> [args]

commands:
  plan     inspect and update PLAN.md and docs/plan/ (list, show, next, set, lint, summary, split)
  brief    generate the request for a sub-agent: brief <ID> --role R [--scope GLOB]...
  report   record, validate and show harness-report blocks (record, validate, show)
  scope    snapshot the git state and check the changes (snapshot, check)
  metrics  summarize .harness/metrics.jsonl
  hook     Claude Code hook entry point: hook <session-start|subagent-start|pre-tool|post-edit|subagent-stop>

run "harness <command> help" for details. State lives in $HARNESS_ROOT/.harness
(default: the directory holding PLAN.md).
`

// cli carries the process environment so that commands can be tested.
type cli struct {
	out, err io.Writer
	in       io.Reader // stdin for "report record|validate"
	now      func() time.Time
	getenv   func(string) string
	getwd    func() (string, error)
	// execFn runs an external program (tests replace it); nil means os/exec.
	execFn func(dir string, timeout time.Duration, name string, args ...string) ([]byte, error)
	// writeFileFn replaces writeFileAtomic for the plan files (tests inject failures); nil means the default.
	writeFileFn func(path string, data []byte) error
}

func (c *cli) run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(c.err, usage)
		return 2
	}
	switch args[0] {
	case "plan":
		return c.planCmd(args[1:])
	case "brief":
		return c.briefCmd(args[1:])
	case "report":
		return c.reportCmd(args[1:])
	case "scope":
		return c.scopeCmd(args[1:])
	case "metrics":
		return c.metricsCmd(args[1:])
	case "hook":
		return c.hookCmd(args[1:])
	case "help", "-h", "--help":
		fmt.Fprint(c.out, usage)
		return 0
	}
	fmt.Fprintf(c.err, "harness: unknown or not yet implemented command %q\n\n%s", args[0], usage)
	return 2
}

func main() {
	c := &cli{in: os.Stdin, out: os.Stdout, err: os.Stderr, now: time.Now, getenv: os.Getenv, getwd: os.Getwd}
	os.Exit(c.run(os.Args[1:]))
}
