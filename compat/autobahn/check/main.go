// Command check reads the index.json that the Autobahn fuzzingclient writes
// (reports/clients/index.json) and fails when a case is not OK, NON-STRICT or
// INFORMATIONAL. See scripts/autobahn.sh.
//
//	go run ./compat/autobahn/check [-expected N] reports/clients/index.json
//
// With -expected the run must contain exactly that many cases: the suite stops
// at a connection failure and still writes an index.json of what it did run.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// caseResult is one entry of index.json: agent -> case id -> result.
type caseResult struct {
	Behavior      string `json:"behavior"`
	BehaviorClose string `json:"behaviorClose"`
	Duration      int    `json:"duration"`
	ReportFile    string `json:"reportfile"`
}

// acceptable lists the behaviors that Autobahn's own documentation treats as a
// pass: OK, NON-STRICT (a valid but not the strictest reading of the RFC) and
// INFORMATIONAL (no pass / fail criterion).
var acceptable = []string{"OK", "NON-STRICT", "INFORMATIONAL"}

// summary counts the behaviors and lists the cases that fail.
type summary struct {
	Total  int
	Counts map[string]int
	Failed []string
}

func parse(r io.Reader) (summary, error) {
	var idx map[string]map[string]caseResult
	if err := json.NewDecoder(r).Decode(&idx); err != nil {
		return summary{}, fmt.Errorf("decode index.json: %w", err)
	}
	s := summary{Counts: map[string]int{}}
	for agent, cases := range idx {
		for id, c := range cases {
			s.Total++
			s.Counts[c.Behavior]++
			bad := ""
			if !slices.Contains(acceptable, c.Behavior) {
				bad = "behavior " + c.Behavior
			}
			if c.BehaviorClose != "" && !slices.Contains(acceptable, c.BehaviorClose) {
				if bad != "" {
					bad += ", "
				}
				bad += "behaviorClose " + c.BehaviorClose
			}
			if bad != "" {
				s.Failed = append(s.Failed, fmt.Sprintf("%s case %s: %s (%s)", agent, id, bad, c.ReportFile))
			}
		}
	}
	if s.Total == 0 {
		return s, fmt.Errorf("index.json has no cases")
	}
	sort.Slice(s.Failed, func(i, j int) bool { return caseLess(s.Failed[i], s.Failed[j]) })
	return s, nil
}

// caseLess orders "agent case 1.2.10: ..." lines by the numeric parts of the id.
func caseLess(a, b string) bool {
	ia, ib := idOf(a), idOf(b)
	for k := 0; k < len(ia) && k < len(ib); k++ {
		if ia[k] != ib[k] {
			return ia[k] < ib[k]
		}
	}
	return len(ia) < len(ib)
}

func idOf(line string) []int {
	f := strings.Fields(line)
	if len(f) < 3 {
		return nil
	}
	var out []int
	for _, p := range strings.Split(strings.TrimSuffix(f[2], ":"), ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

func run(path string, expected int, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	s, err := parse(f)
	if err != nil {
		return err
	}
	if expected > 0 && s.Total != expected {
		return fmt.Errorf("index.json has %d cases, the suite was asked to run %d (it stops at a connection failure)", s.Total, expected)
	}
	keys := make([]string, 0, len(s.Counts))
	for k := range s.Counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(out, "autobahn: %d cases\n", s.Total)
	for _, k := range keys {
		fmt.Fprintf(out, "  %-14s %d\n", k, s.Counts[k])
	}
	if len(s.Failed) > 0 {
		fmt.Fprintf(out, "autobahn: %d cases failed:\n", len(s.Failed))
		for _, l := range s.Failed {
			fmt.Fprintln(out, "  "+l)
		}
		return fmt.Errorf("%d cases are not OK, NON-STRICT or INFORMATIONAL", len(s.Failed))
	}
	fmt.Fprintln(out, "autobahn: all cases OK, NON-STRICT or INFORMATIONAL")
	return nil
}

func main() {
	expected := flag.Int("expected", 0, "number of cases the run must contain (0: do not check)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: check [-expected N] <reports/clients/index.json>")
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *expected, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "check:", err)
		os.Exit(1)
	}
}
