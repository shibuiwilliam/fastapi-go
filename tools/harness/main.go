// Command harness is the development harness CLI (CLAUDE.md section 16).
//
// It deals with the deterministic parts of the sub-agent workflow: parsing and
// updating PLAN.md, and (in later tasks) generating briefs, validating reports,
// checking scopes and running hooks. It uses the standard library only.
package main

import (
	"fmt"
	"io"
	"os"
	"time"
)

const usage = `usage: harness <command> [args]

commands:
  plan    inspect and update PLAN.md (list, show, next, set, lint, summary)

run "harness plan help" for details.
`

// cli carries the process environment so that commands can be tested.
type cli struct {
	out, err io.Writer
	now      func() time.Time
	getenv   func(string) string
	getwd    func() (string, error)
}

func (c *cli) run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(c.err, usage)
		return 2
	}
	switch args[0] {
	case "plan":
		return c.planCmd(args[1:])
	case "help", "-h", "--help":
		fmt.Fprint(c.out, usage)
		return 0
	}
	fmt.Fprintf(c.err, "harness: unknown or not yet implemented command %q\n\n%s", args[0], usage)
	return 2
}

func main() {
	c := &cli{out: os.Stdout, err: os.Stderr, now: time.Now, getenv: os.Getenv, getwd: os.Getwd}
	os.Exit(c.run(os.Args[1:]))
}
