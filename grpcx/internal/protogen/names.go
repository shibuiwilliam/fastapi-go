package protogen

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// MessageNamer is implemented (with a value receiver) by a struct type that
// names its own protobuf message (grpcx.MessageNamer).
type MessageNamer interface {
	ProtoMessageName() string
}

// messageName is the name of the message for the struct type gt: ProtoMessageName
// when the type has it, otherwise the Go type name with the type arguments of a
// generic type concatenated (Page[Item] gives PageItem). The second result is
// false when no valid identifier can be derived.
func messageName(gt reflect.Type, n schema.TypeName) (string, bool) {
	if v, ok := reflect.New(gt).Interface().(MessageNamer); ok {
		name := v.ProtoMessageName()
		return name, isIdent(name)
	}
	name := goName(n)
	return name, isIdent(name)
}

// goName turns a type name into a protobuf identifier.
func goName(n schema.TypeName) string {
	var b strings.Builder
	b.WriteString(sanitize(n.Name))
	for _, a := range n.Args {
		b.WriteString(argName(a))
	}
	return b.String()
}

func argName(a schema.TypeName) string {
	switch {
	case a.PkgPath == "" && a.Name == "*" && len(a.Args) == 1:
		return argName(a.Args[0])
	case a.PkgPath == "" && a.Name == "[]" && len(a.Args) == 1:
		return "List" + argName(a.Args[0])
	case a.PkgPath == "" && a.Name == "map" && len(a.Args) == 2:
		return "Map" + argName(a.Args[0]) + argName(a.Args[1])
	case a.PkgPath == "" && len(a.Args) == 1 && strings.HasPrefix(a.Name, "["):
		return "Array" + argName(a.Args[0])
	}
	return capitalize(goName(a))
}

// sanitize keeps the identifier characters.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// pascal converts a proto field name to the CamelCase that protoc uses for the
// names it derives (map entries and nested messages): the underscores are
// removed and the letter after each is capitalised.
func pascal(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		switch {
		case r == '_':
			up = true
		case up:
			b.WriteRune(unicode.ToUpper(r))
			up = false
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// lowerCamel is protoc's default json_name of a field: the underscores are
// removed and the letter after each is capitalised.
func lowerCamel(s string) string {
	var b strings.Builder
	up := false
	for _, r := range s {
		switch {
		case r == '_':
			up = true
		case up:
			b.WriteRune(unicode.ToUpper(r))
			up = false
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]+`)

// upperSnake converts a Go or free-form name to UPPER_SNAKE_CASE: "OnHold" and
// "on-hold" both give ON_HOLD.
func upperSnake(s string) string {
	s = nonAlnum.ReplaceAllString(reflectx.SnakeCase(nonAlnum.ReplaceAllString(s, "_")), "_")
	return strings.ToUpper(strings.Trim(s, "_"))
}

// protoFieldName is the proto name of a Go field: the name= option or the
// snake_case of the Go name.
func protoFieldName(sf reflect.StructField, tag Tag) string {
	if tag.Name != "" {
		return tag.Name
	}
	return reflectx.SnakeCase(sf.Name)
}

var versionElem = regexp.MustCompile(`^v\d+([a-z][a-z0-9]*)?$`)

// filePath is the path of the .proto file of a package: items.v1 gives
// items/v1/items.proto (the buf convention: the directories are the package, the
// file is named after the last element that is not a version).
func filePath(pkg string) string {
	parts := strings.Split(pkg, ".")
	base := parts[len(parts)-1]
	for i := len(parts) - 1; i >= 0; i-- {
		if !versionElem.MatchString(parts[i]) {
			base = parts[i]
			break
		}
	}
	return strings.Join(parts, "/") + "/" + base + ".proto"
}

// splitService splits a full service name into the package and the name.
func splitService(full string) (pkg, name string, err error) {
	i := strings.LastIndex(full, ".")
	if i <= 0 {
		return "", "", fmt.Errorf("grpcx: the service name %q has no package (write package.Service, such as items.v1.ItemService)", full)
	}
	pkg, name = full[:i], full[i+1:]
	for _, p := range strings.Split(pkg, ".") {
		if !isIdent(p) {
			return "", "", fmt.Errorf("grpcx: the service name %q is not valid: %q is not an identifier", full, p)
		}
	}
	if !isIdent(name) {
		return "", "", fmt.Errorf("grpcx: the service name %q is not valid: %q is not an identifier", full, name)
	}
	return pkg, name, nil
}
