package analyzer

import (
	"fmt"
	"strconv"
	"strings"
)

// tagPair is one key:"value" pair of a struct tag, with the value unquoted.
type tagPair struct{ key, value string }

// lexTag splits a struct tag into pairs, with the syntax of reflect.StructTag. It
// reports malformed input and duplicate keys (the runtime does the same, where
// reflect.StructTag.Lookup would silently ignore them).
func lexTag(tag string) ([]tagPair, error) {
	var out []tagPair
	for {
		tag = strings.TrimLeft(tag, " ")
		if tag == "" {
			return out, nil
		}
		i := 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 {
			return nil, fmt.Errorf("malformed tag %q: empty key", tag)
		}
		if i >= len(tag) || tag[i] != ':' {
			return nil, fmt.Errorf("malformed tag: expected a colon after key %q", tag[:i])
		}
		key := tag[:i]
		if i+1 >= len(tag) || tag[i+1] != '"' {
			return nil, fmt.Errorf("malformed tag: value of key %q must be a quoted string", key)
		}
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			return nil, fmt.Errorf("malformed tag: unterminated value of key %q", key)
		}
		value, err := strconv.Unquote(tag[:i+1])
		if err != nil {
			return nil, fmt.Errorf("malformed tag: invalid quoted value for key %q", key)
		}
		tag = tag[i+1:]
		for _, p := range out {
			if p.key == key {
				return nil, &duplicateKeyError{key}
			}
		}
		out = append(out, tagPair{key, value})
	}
}

// duplicateKeyError is the one lexing error that the analyzer reports: go vet's
// structtag check already reports the other syntax errors.
type duplicateKeyError struct{ key string }

func (e *duplicateKeyError) Error() string { return fmt.Sprintf("duplicate tag key %q", e.key) }

func (t tagPair) String() string { return t.key + ":" + strconv.Quote(t.value) }

// lookup returns the value of key in pairs.
func lookup(pairs []tagPair, key string) (string, bool) {
	for _, p := range pairs {
		if p.key == key {
			return p.value, true
		}
	}
	return "", false
}

// The source tags, in the order of docs/design/api.md section 4.1.
var sourceKeys = []string{"path", "query", "header", "cookie", "body", "form", "file", "depends", "security"}

func isSourceKey(k string) bool {
	for _, s := range sourceKeys {
		if s == k {
			return true
		}
	}
	return false
}

// sourceTag is the parsed source tag of a field.
type sourceTag struct {
	key  string // "" when the field has none
	name string
}

// parseSource extracts the (at most one) source tag and reports its mistakes,
// as internal/reflectx.parseSourceTag does.
func parseSource(pairs []tagPair) (st sourceTag, errs []string) {
	var found []tagPair
	for _, p := range pairs {
		if isSourceKey(p.key) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return st, nil
	case 1:
	default:
		keys := make([]string, len(found))
		for i, p := range found {
			keys[i] = p.key
		}
		return st, []string{fmt.Sprintf("more than one source tag (%s)", strings.Join(keys, ", "))}
	}
	p := found[0]
	st.key = p.key
	switch p.key {
	case "depends":
		var opts []string
		if p.value != "" {
			opts = strings.Split(p.value, ",")
		}
		errs = append(errs, depOptionErrors(p.key, opts)...)
	case "security":
		_, rest, hasOpts := strings.Cut(p.value, ",")
		if hasOpts {
			errs = append(errs, depOptionErrors(p.key, strings.Split(rest, ","))...)
		}
	case "body", "file":
		var opts string
		var has bool
		st.name, opts, has = strings.Cut(p.value, ",")
		if has {
			want := "embed"
			if p.key == "file" {
				want = "optional"
			}
			seen := false
			for _, o := range strings.Split(opts, ",") {
				switch strings.TrimSpace(o) {
				case want:
					if seen {
						errs = append(errs, fmt.Sprintf("%s: duplicate option %q", p.key, o))
					}
					seen = true
				case "":
					errs = append(errs, fmt.Sprintf("%s: empty option", p.key))
				default:
					errs = append(errs, fmt.Sprintf("%s: unknown option %q", p.key, o))
				}
			}
		}
	default:
		var opts string
		var has bool
		st.name, opts, has = strings.Cut(p.value, ",")
		if has {
			errs = append(errs, fmt.Sprintf("%s: unknown option %q", p.key, opts))
		}
	}
	return st, errs
}

// depOptionErrors checks the options of a depends / security tag (nocache,
// scope=function|request|lifespan, max_concurrency=N).
func depOptionErrors(key string, items []string) (errs []string) {
	seen := map[string]bool{}
	for _, raw := range items {
		item := strings.TrimSpace(raw)
		name, val, hasVal := strings.Cut(item, "=")
		switch name {
		case "":
			errs = append(errs, fmt.Sprintf("%s: empty option", key))
			continue
		case "nocache":
			if hasVal {
				errs = append(errs, fmt.Sprintf("%s: option nocache takes no value", key))
			}
		case "scope":
			switch val {
			case "function", "request", "lifespan":
			default:
				errs = append(errs, fmt.Sprintf("%s: option scope must be function, request or lifespan, got %q", key, val))
			}
		case "max_concurrency":
			n, err := strconv.Atoi(val)
			if !hasVal || err != nil || n < 1 {
				errs = append(errs, fmt.Sprintf("%s: option max_concurrency must be an integer >= 1, got %q", key, val))
			}
		default:
			errs = append(errs, fmt.Sprintf("%s: unknown option %q", key, item))
			continue
		}
		if seen[name] {
			errs = append(errs, fmt.Sprintf("%s: duplicate option %s", key, name))
		}
		seen[name] = true
	}
	return errs
}

// The keys the framework interprets, in the order suggestions are searched (the
// order of internal/reflectx.knownTagKeys).
var knownTagKeys = append(append([]string{"json", "extra"}, sourceKeys...),
	"gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length", "pattern", "enum",
	"format", "default", "required", "title", "description", "examples", "deprecated", "hidden",
	"discriminator", "union_mode", "val_json_bytes", "ser_json_bytes")

// foreignTagKeys are well-known keys of other libraries (and of the gRPC and
// GraphQL modes of fastapi-go); they are never reported as typos.
var foreignTagKeys = toSet("xml", "yaml", "yml", "toml", "db", "bson", "gorm", "sql", "validate",
	"validator", "binding", "mapstructure", "msgpack", "protobuf", "pb", "arg", "graphql", "metadata",
	"env", "csv", "ini", "uri", "param", "name", "type", "tag", "doc", "id", "long", "short", "flag",
	"koanf", "hcl", "cbor", "avro", "parquet", "spanner", "dynamodbav", "firestore", "datastore", "ldap",
	"redis", "column", "table", "index", "primary", "unique", "mapping", "label", "comment", "len", "help", "kong")

func toSet(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

func isKnownKey(k string) bool {
	for _, kk := range knownTagKeys {
		if kk == k {
			return true
		}
	}
	return false
}

func normalizeKey(k string) string {
	var b strings.Builder
	for i := 0; i < len(k); i++ {
		switch c := k[i]; {
		case c == '_' || c == '-':
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// typoErrors reports the unknown keys that look like a misspelling of a key of
// the framework (internal/reflectx.checkTypos): such a tag would be ignored
// silently at run time and the constraint lost. A key is suspicious when,
// ignoring case, '_' and '-', it is within edit distance 2 of a known key (1 for
// short keys) or is a prefix (4+ letters) of one. Keys of other libraries are
// left alone.
func typoErrors(pairs []tagPair) (errs []string) {
	for _, p := range pairs {
		if isKnownKey(p.key) || strings.HasPrefix(p.key, itemsPrefix) {
			continue // the items_ keys are checked with the constraints
		}
		if p.key == "items" || strings.HasPrefix(p.key, "item_") {
			suffix := strings.TrimPrefix(strings.TrimPrefix(p.key, "items"), "item_")
			errs = append(errs, fmt.Sprintf("unknown tag %q; did you mean %q? (the constraints of the elements are written items_gt, items_min_length, ...)",
				p.key, itemsPrefix+strings.TrimPrefix(suffix, "_")))
			continue
		}
		if foreignTagKeys[p.key] {
			continue
		}
		nk := normalizeKey(p.key)
		if len(nk) < 3 {
			continue
		}
		best, bestD := "", 1<<30
		for _, k := range knownTagKeys {
			nk2 := normalizeKey(k)
			d := levenshtein(nk, nk2)
			limit := 2
			if len(nk2) <= 3 {
				limit = 1
			}
			if d > limit {
				d = 1 << 30
				if len(nk) >= 4 && len(nk) < len(nk2) && strings.HasPrefix(nk2, nk) {
					d = len(nk2) - len(nk) // prefix abbreviation
				}
			}
			if d < bestD {
				best, bestD = k, d
			}
		}
		if best != "" && bestD < 1<<30 {
			errs = append(errs, fmt.Sprintf("unknown tag %q; did you mean %q? (unknown tags are ignored, so a misspelled constraint would be lost)", p.key, best))
		}
	}
	return errs
}

// levenshtein is the edit distance between a and b (byte-wise; tag keys are ASCII).
func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
