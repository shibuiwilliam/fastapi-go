package uvicorn

import (
	"sort"
	"strings"
)

// closeMatches is Python's difflib.get_close_matches(word, possibilities)
// with the defaults n=3 and cutoff=0.6, which click uses for the "Did you mean"
// hint of an unknown long option. The result is ordered by similarity, best
// first (ties: the larger string first, as Python's heapq.nlargest on
// (score, string) tuples does).
func closeMatches(word string, possibilities []string) []string {
	const (
		n      = 3
		cutoff = 0.6
	)
	type scored struct {
		score float64
		s     string
	}
	var found []scored
	b := []rune(word)
	for _, p := range possibilities {
		a := []rune(p)
		if r := matchRatio(a, b); r >= cutoff {
			found = append(found, scored{r, p})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score > found[j].score
		}
		return found[i].s > found[j].s
	})
	if len(found) > n {
		found = found[:n]
	}
	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.s
	}
	return out
}

// matchRatio is difflib.SequenceMatcher(None, a, b).ratio(): twice the number
// of matched elements over the total length, where the matched elements are
// found by repeatedly taking the longest common block (the leftmost in a, then
// in b, among equals) and recursing on both sides. The inputs are short option
// names, so the autojunk heuristic (200 elements or more) never applies.
func matchRatio(a, b []rune) float64 {
	if len(a)+len(b) == 0 {
		return 1
	}
	return 2 * float64(matchedRunes(a, b, 0, len(a), 0, len(b))) / float64(len(a)+len(b))
}

func matchedRunes(a, b []rune, alo, ahi, blo, bhi int) int {
	i, j, k := longestMatch(a, b, alo, ahi, blo, bhi)
	if k == 0 {
		return 0
	}
	return k + matchedRunes(a, b, alo, i, blo, j) + matchedRunes(a, b, i+k, ahi, j+k, bhi)
}

// longestMatch is SequenceMatcher.find_longest_match without junk.
func longestMatch(a, b []rune, alo, ahi, blo, bhi int) (besti, bestj, bestsize int) {
	besti, bestj = alo, blo
	prev := make(map[int]int)
	for i := alo; i < ahi; i++ {
		cur := make(map[int]int)
		for j := blo; j < bhi; j++ {
			if a[i] != b[j] {
				continue
			}
			k := prev[j-1] + 1
			cur[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		prev = cur
	}
	return besti, bestj, bestsize
}

// didYouMean is click's format of the possibilities of NoSuchOption: sorted,
// quoted, "Did you mean 'x'?" for one and "(Did you mean one of: 'x', 'y'?)"
// for several.
func didYouMean(matches []string) string {
	sorted := append([]string(nil), matches...)
	sort.Strings(sorted)
	q := make([]string, len(sorted))
	for i, m := range sorted {
		q[i] = "'" + m + "'"
	}
	if len(q) == 1 {
		return "Did you mean " + q[0] + "?"
	}
	return "(Did you mean one of: " + strings.Join(q, ", ") + "?)"
}
