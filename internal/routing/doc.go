// Package routing compiles Starlette-style path patterns and matches them.
//
// It is the Go port of the routing core of Starlette (routing.py:
// compile_path, replace_params, Route.matches, Mount.matches, Host.matches,
// get_route_path, URLPath; convertors.py). The router types themselves (Route,
// Mount, Host, Router, redirect_slashes, the 405 response) live in the root
// package; this package supplies what they need: compiled patterns, parameter
// extraction, reverse URL generation and a fast route table.
//
// # Patterns
//
// A pattern is a path such as "/users/{id:int}" (it must start with "/") or a
// host such as "{sub}.example.org" (anything that does not start with "/").
// "{name}" is shorthand for "{name:str}". Text that looks like a parameter but
// is not one ("{}", "{1a}", "{a:}") is literal text, exactly as in Starlette.
// Compile fails for an unknown convertor ("Unknown path convertor 'x'") and
// for duplicated parameter names ("Duplicated param names a, b at path ..."),
// with Starlette's messages.
//
// The built-in convertors are str ([^/]+), path (.*), int ([0-9]+), float
// ([0-9]+(\.[0-9]+)?) and uuid. Further convertors are added with [Register];
// the registry is guarded by a mutex and is the one deliberate piece of shared
// mutable state (CLAUDE.md section 12). [NewRegistry] gives an isolated one.
//
// # Matching without regexp
//
// Starlette compiles every pattern to one regular expression and relies on
// lookahead to let several parameters share a path segment ("/{a}-{b}.{c}").
// RE2 has no lookahead, and a regexp engine would allocate on the hot path
// anyway, so patterns are compiled to a flat list of steps (a literal, or a
// parameter with a matching kind) that a small backtracking matcher walks. The
// matcher reproduces the regex semantics exactly: greedy parameters, tried
// longest first; the "(?:(?!lit)[^/])+" and "(?:(?!lit).)*" forms Starlette
// uses for a second str/path parameter in the same segment; "." that does not
// match "\n" (so a path parameter cannot contain a newline); "\Z" anchoring
// (a trailing newline never matches); one parameter character is one rune.
// Hosts are matched case-insensitively (ASCII). The one deliberate
// approximation is a user-registered convertor whose regex is not one of the
// built-in ones: it is matched as "the longest prefix for which the regex
// matches in full", with backtracking over shorter prefixes, which is the
// greedy behaviour of any sensible convertor regex.
//
// # Work limit (DoS guard)
//
// Backtracking over several parameters can take polynomial time in the length
// of the path, and Python's re has no limit: a slow match is still a match.
// Here one Match call may spend budgetFloor + budgetPerByte*len(s) work units
// (a candidate end tried, four bytes scanned for a digit run or a segment
// extent, or a quarter of a byte given to a custom convertor's regexp), so one
// call is O(len(s)) however hostile the pattern and path are; the benchmarks
// in budget_test.go run the known attacks in milliseconds. A custom
// convertor's regexp is also never given more than 8 KiB for one parameter.
// When the budget runs out, or such a parameter is longer than that, the
// pattern DOES NOT MATCH. That is a deliberate difference from Python (a
// compat note), accepted so that a request path cannot hold a CPU; real
// traffic uses a handful of units. A [Table] or [Sequence] lookup runs each
// candidate route under its own budget, so its cost is the number of
// candidates the trie leaves times a linear cost.
//
// # Custom convertors are RE2
//
// A registered convertor's regex is a Go (RE2) expression. Python-only syntax
// (lookaround, backreferences, possessive quantifiers) is rejected by
// [Registry.Register]. Beyond that the matching differs from Python in ways
// that rarely matter: candidates are tried longest first, whereas Python
// follows the order of alternation branches and lazy quantifiers, so a
// pattern like "/{x:cv}b" may bind x differently when the regex is ambiguous;
// and the regex sees only the parameter text, so "\b", "^" and "$" treat its
// ends as the ends of the string rather than looking at the neighbouring
// characters. The built-in convertors do not have these differences.
//
// # Conversion differences
//
// The int convertor yields an int64 or, beyond that, a *big.Int. Python 3.11+
// refuses to convert an integer of more than 4300 digits (int() raises
// ValueError and the request ends as a 500); here the handler runs with the
// big number. Host matching folds ASCII case only, and a Host header with a byte
// above 0x7f never matches: ASGI hands the header over as Latin-1, so a host name
// that is UTF-8 (the Kelvin sign U+212A, the long s U+017F) is a few Latin-1
// characters that are not in the host syntax, and Starlette refuses it too.
//
// Match returns the parameter values as raw substrings of the path. They are
// not converted; use [Pattern.ConvertorAt] and [Convertor.Convert] when typed
// values are wanted (Starlette's path_params). Values go into a caller-owned
// [Params] buffer, so a lookup that reuses the buffer performs no allocation.
//
// The path handed to Match is the decoded path (ASGI scope["path"]); "%2F" has
// already become "/" by then. Use [RoutePath] to strip a root_path first.
//
// # The route table
//
// [Table] is the matcher for a list of routes. It keeps Starlette's rule that
// the first registered route that matches wins (design decision D-013): a FULL
// match is the lowest registration index whose pattern matches and whose
// method is allowed; failing that, the lowest index that matches only by path
// is returned as PARTIAL (the caller answers 405 with an Allow header from
// [Table.Methods]). A segment trie narrows the candidates: each route is filed
// under the literal segments its pattern starts with ("/users/me/{x}" under
// users, me), a lookup walks the request path through the trie, and the
// route lists found along the way are merged in registration order and tried
// one by one. The trie never decides anything; it only skips routes that
// cannot match, so the result is identical to scanning every route in order.
// The walk is capped at eight segments, which bounds both the work and the
// stack, whatever the path looks like.
//
// A [Table] is immutable once built and safe for concurrent use.
package routing
