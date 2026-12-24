package protogen

import (
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

var update = flag.Bool("update", false, "rewrite testdata/*.proto")

// Items service: the example of docs/design/grpc.md section 9.5.11.

// GetItemIn mixes a REST path parameter, a gRPC message field and metadata.
type GetItemIn struct {
	ItemID int64  `path:"item_id" pb:"1" ge:"1"`
	Token  string `metadata:"x-token"`
}

// ListItemsIn is the request of a server stream.
type ListItemsIn struct {
	Limit int32  `query:"limit" pb:"1"`
	Page  *int32 `query:"page" pb:"2"`
	Skip  string `query:"skip" pb:"-"`
}

// Item is the response model.
type Item struct {
	_         struct{}                `description:"An item in the store."`
	Name      string                  `pb:"1"`
	Price     float64                 `pb:"2"`
	Tax       *float64                `pb:"3"`
	Tags      []string                `pb:"4"`
	Attrs     map[string]int64        `pb:"5"`
	CreatedAt time.Time               `pb:"6"`
	Pet       schema.Union2[Cat, Dog] `pb:"7|8"`
	Status    Status                  `pb:"9"`
}

// ImportIn has no message fields: the messages come from the stream.
type ImportIn struct {
	Token string `metadata:"x-token"`
}

// ImportRow is one streamed request.
type ImportRow struct {
	Name  string  `pb:"1"`
	Price float64 `pb:"2"`
}

// ImportSummary is the response of the client stream.
type ImportSummary struct {
	Count int64 `pb:"1"`
}

// ChatMessage is both the request and the response of the bidi stream.
type ChatMessage struct {
	Text string `pb:"1"`
}

func itemsService() ServiceDef {
	return ServiceDef{
		FullName:    "items.v1.ItemService",
		Description: "Manages items.\nSecond line.",
		FileOptions: []FileOption{{Name: "go_package", Value: "example.com/items/itemsv1"}},
		Methods: []MethodDef{
			{Name: "GetItem", In: reflect.TypeFor[GetItemIn](), Out: reflect.TypeFor[*Item](), Description: "Fetch one item."},
			{Name: "ListItems", In: reflect.TypeFor[ListItemsIn](), Out: reflect.TypeFor[Item](), ServerStream: true},
			{Name: "ImportItems", In: reflect.TypeFor[ImportIn](), Req: reflect.TypeFor[ImportRow](), Out: reflect.TypeFor[ImportSummary](), ClientStream: true},
			{Name: "Chat", In: reflect.TypeFor[struct{}](), Req: reflect.TypeFor[ChatMessage](), Out: reflect.TypeFor[*ChatMessage](), ClientStream: true, ServerStream: true, Deprecated: true},
			{Name: "Ping", Out: reflect.TypeFor[struct{}]()},
		},
	}
}

func mustBuild(t testing.TB, defs ...ServiceDef) *Result {
	t.Helper()
	res, err := Build(defs)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return res
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the output (run with -update to accept):\n--- got ---\n%s", name, got)
	}
}

func TestItemsGolden(t *testing.T) {
	res := mustBuild(t, itemsService())
	if len(res.Files) != 1 || res.Files[0].Path != "items/v1/items.proto" {
		t.Fatalf("files = %v", res.Files)
	}
	golden(t, "items.v1.proto", res.Files[0].Source())
}

func TestKitchenGolden(t *testing.T) {
	res := mustBuild(t, kitchenService())
	golden(t, "kitchen.v1.proto", res.Files[0].Source())
}

func kitchenService() ServiceDef {
	return ServiceDef{
		FullName: "kitchen.v1.KitchenService",
		Methods: []MethodDef{
			{Name: "Get", Out: reflect.TypeFor[*Kitchen]()},
		},
	}
}

// The protoc comparison, the validation by protodesc and the registries.

func TestDescriptorValidatesAndRegisters(t *testing.T) {
	res := mustBuild(t, itemsService(), kitchenService())
	for _, f := range res.Files {
		// protodesc.NewFile ran inside Build; running it again on the same proto
		// with the result's registry as resolver must agree.
		fd, err := protodesc.NewFile(f.Descriptor, protoregistry.GlobalFiles)
		if err != nil {
			t.Errorf("%s: %v", f.Path, err)
			continue
		}
		if fd.Path() != f.Path {
			t.Errorf("path = %q", fd.Path())
		}
		got, err := res.Registry.FindFileByPath(f.Path)
		if err != nil || got != f.File {
			t.Errorf("registry lookup of %s: %v %v", f.Path, got, err)
		}
	}
	// App-local: nothing leaks into the global registry.
	if _, err := protoregistry.GlobalFiles.FindFileByPath("items/v1/items.proto"); err == nil {
		t.Error("the file was registered globally")
	}
	if _, err := protoregistry.GlobalTypes.FindMessageByName("items.v1.Item"); err == nil {
		t.Error("the message type was registered globally")
	}
}

func TestMethodInfo(t *testing.T) {
	res := mustBuild(t, itemsService())
	f := res.Files[0]
	if len(f.Services) != 1 || f.Services[0].FullName != "items.v1.ItemService" {
		t.Fatalf("services = %+v", f.Services)
	}
	ms := f.Services[0].Methods
	want := []struct{ name, req, resp string }{
		{"GetItem", "items.v1.GetItemRequest", "items.v1.Item"},
		{"ListItems", "items.v1.ListItemsRequest", "items.v1.Item"},
		{"ImportItems", "items.v1.ImportRow", "items.v1.ImportSummary"},
		{"Chat", "items.v1.ChatMessage", "items.v1.ChatMessage"},
		{"Ping", "google.protobuf.Empty", "google.protobuf.Empty"},
	}
	if len(ms) != len(want) {
		t.Fatalf("methods = %d", len(ms))
	}
	for i, w := range want {
		m := ms[i]
		if m.Name != w.name || string(m.Request.FullName()) != w.req || string(m.Response.FullName()) != w.resp {
			t.Errorf("method %d = %s %s -> %s; want %+v", i, m.Name, m.Request.FullName(), m.Response.FullName(), w)
		}
	}
	// The descriptor's streaming flags.
	sd := f.Descriptor.Service[0]
	flags := func(i int) [2]bool {
		return [2]bool{sd.Method[i].GetClientStreaming(), sd.Method[i].GetServerStreaming()}
	}
	for i, w := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}, {false, false}} {
		if flags(i) != w {
			t.Errorf("method %d streaming = %v, want %v", i, flags(i), w)
		}
	}
	if !sd.Method[3].GetOptions().GetDeprecated() {
		t.Error("Chat is not deprecated")
	}
	if got := f.MessageOf(reflect.TypeFor[Item]()); got == nil || got.FullName() != "items.v1.Item" {
		t.Errorf("MessageOf(Item) = %v", got)
	}
	if f.MessageOf(reflect.TypeFor[GetItemIn]()) != nil {
		t.Error("MessageOf(an In type) should be nil: requests are looked up through the method")
	}
}

// protoc is the oracle: the descriptor that it builds from the printed .proto
// must equal the one that was generated.
func TestAgainstProtoc(t *testing.T) {
	protoc, err := exec.LookPath("protoc")
	if err != nil {
		t.Skip("protoc is not installed")
	}
	res := mustBuild(t, itemsService(), kitchenService())
	for _, f := range res.Files {
		dir := t.TempDir()
		src := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(src, []byte(f.Source()), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out.pb")
		cmd := exec.Command(protoc, "-I", dir, "--descriptor_set_out="+out, f.Path)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("protoc rejected %s: %v\n%s\n%s", f.Path, err, b, f.Source())
		}
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		var set descriptorpb.FileDescriptorSet
		if err := proto.Unmarshal(raw, &set); err != nil {
			t.Fatal(err)
		}
		if len(set.File) != 1 {
			t.Fatalf("protoc produced %d files", len(set.File))
		}
		if !proto.Equal(set.File[0], f.Descriptor) {
			t.Errorf("%s: the descriptor differs from protoc's\n--- generated ---\n%v\n--- protoc ---\n%v", f.Path, f.Descriptor, set.File[0])
		}
	}
}

func TestDeterministic(t *testing.T) {
	var first string
	for i := 0; i < 5; i++ {
		res := mustBuild(t, kitchenService(), itemsService())
		var sb strings.Builder
		for _, f := range res.Files {
			sb.WriteString(f.Source())
		}
		if i == 0 {
			first = sb.String()
		} else if sb.String() != first {
			t.Fatal("the output changes between builds")
		}
	}
}

// fieldSig renders a field as "label type" for the table below.
func fieldSig(pkg string, m *descriptorpb.DescriptorProto, f *descriptorpb.FieldDescriptorProto) string {
	typ := ""
	switch {
	case f.TypeName != nil:
		typ = strings.TrimPrefix(strings.TrimPrefix(f.GetTypeName(), "."), pkg+".")
		if f.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
			for _, n := range m.NestedType {
				if n.GetOptions().GetMapEntry() && strings.HasSuffix(f.GetTypeName(), "."+n.GetName()) {
					typ = "map<" + fieldSig(pkg, n, n.Field[0]) + "," + fieldSig(pkg, n, n.Field[1]) + ">"
					return typ
				}
			}
		}
	default:
		typ = strings.ToLower(strings.TrimPrefix(f.GetType().String(), "TYPE_"))
	}
	prefix := ""
	switch {
	case f.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED:
		prefix = "repeated "
	case f.GetProto3Optional():
		prefix = "optional "
	case f.OneofIndex != nil:
		prefix = "oneof(" + m.OneofDecl[f.GetOneofIndex()].GetName() + ") "
	}
	return prefix + typ
}

func findMessage(f *descriptorpb.FileDescriptorProto, path string) *descriptorpb.DescriptorProto {
	var cur *descriptorpb.DescriptorProto
	msgs := f.MessageType
	for _, name := range strings.Split(path, ".") {
		cur = nil
		for _, m := range msgs {
			if m.GetName() == name {
				cur = m
			}
		}
		if cur == nil {
			return nil
		}
		msgs = cur.NestedType
	}
	return cur
}

func TestTypeTable(t *testing.T) {
	res := mustBuild(t, kitchenService())
	fd := res.Files[0].Descriptor
	const pkg = "kitchen.v1"
	want := map[string]string{
		// scalars
		"Scalars.b": "bool", "Scalars.i": "int64", "Scalars.i8": "int32", "Scalars.i16": "int32",
		"Scalars.i32": "int32", "Scalars.i64": "int64", "Scalars.u": "uint64", "Scalars.u8": "uint32",
		"Scalars.u16": "uint32", "Scalars.u32": "uint32", "Scalars.u64": "uint64", "Scalars.f32": "float",
		"Scalars.f64": "double", "Scalars.s": "string", "Scalars.raw": "bytes", "Scalars.cnt": "int64",
		"Scalars.z32": "sint32", "Scalars.z64": "sint64", "Scalars.zi": "sint64",
		"Scalars.fs32": "sfixed32", "Scalars.fs64": "sfixed64", "Scalars.fu32": "fixed32",
		"Scalars.fu64": "fixed64", "Scalars.fu": "fixed32", "Scalars.legacy_name": "string", "Scalars.doc": "string",
		// presence
		"Presence.plain": "int64", "Presence.defaulted": "optional int64", "Presence.ptr": "optional int64",
		"Presence.o": "optional string", "Presence.ptr_w": "google.protobuf.Int64Value",
		"Presence.opt_w": "google.protobuf.BoolValue", "Presence.ptr_enum": "optional Status",
		"Presence.ptr_bytes": "optional bytes", "Presence.sub": "Inner", "Presence.sub_ptr": "Inner",
		"Presence.sub_opt": "Inner", "Presence.w_str": "google.protobuf.StringValue",
		"Presence.wi32": "google.protobuf.Int32Value", "Presence.wu32": "google.protobuf.UInt32Value",
		"Presence.wu64": "google.protobuf.UInt64Value", "Presence.wf32": "google.protobuf.FloatValue",
		"Presence.wf64": "google.protobuf.DoubleValue", "Presence.w_bytes": "google.protobuf.BytesValue",
		"Presence.def_str": "optional string",
		// containers
		"Containers.strs": "repeated string", "Containers.nums": "repeated int32",
		"Containers.fixed": "repeated double", "Containers.set": "repeated string",
		"Containers.m": "map<string,int64>", "Containers.mi": "map<int32,Inner>",
		"Containers.mp": "map<string,Inner>", "Containers.mb": "map<bool,string>",
		"Containers.mu": "map<uint64,Status>", "Containers.ptrs": "repeated Inner",
		"Containers.structs": "repeated Inner", "Containers.enums": "repeated Status",
		"Containers.ptr_slice": "repeated string", "Containers.opt_slice": "repeated string",
		"Containers.ptr_map": "map<string,string>", "Containers.bytes": "repeated bytes",
		"Containers.z": "repeated sint64", "Containers.anon": "repeated Containers.Anon",
		"Containers.ma": "google.protobuf.Struct", "Containers.page": "PageInner",
		"Containers.colors": "repeated string",
		// well-known types and text scalars
		"WellKnown.at": "google.protobuf.Timestamp", "WellKnown.at_ptr": "google.protobuf.Timestamp",
		"WellKnown.dur": "google.protobuf.Duration", "WellKnown.dur_ptr": "google.protobuf.Duration",
		"WellKnown.any": "google.protobuf.Value", "WellKnown.raw": "google.protobuf.Value",
		"WellKnown.obj": "google.protobuf.Struct", "WellKnown.list": "google.protobuf.ListValue",
		"WellKnown.uuid": "string", "WellKnown.email": "string", "WellKnown.url": "string",
		"WellKnown.addr": "string", "WellKnown.prefix": "string", "WellKnown.u": "string",
		"WellKnown.date": "string", "WellKnown.tod": "string", "WellKnown.any_url": "string",
		"WellKnown.color": "string", "WellKnown.raws": "repeated google.protobuf.Value",
		// oneofs and the synthetic oneofs that follow them
		"Unions.tax": "optional double", "Unions.pet": "", // checked below
		"Unions.cat": "oneof(pet) Cat", "Unions.dog": "oneof(pet) Dog",
		"Unions.bool_value": "oneof(prims) bool", "Unions.int64_value": "oneof(prims) int64",
		"Unions.string_value": "oneof(prims) string",
		"Unions.inner":        "oneof(opt) Inner", "Unions.count": "oneof(opt) int64",
		"Unions.page_inner": "oneof(choice) PageInner", "Unions.color": "oneof(choice) string",
		"Unions.sint32_value": "oneof(z) sint32", "Unions.bytes_value": "oneof(z) bytes",
		"Unions.maybe": "optional string",
		// top level of Kitchen
		"Kitchen.id": "int64", "Kitchen.scalars": "Scalars", "Kitchen.status": "Status",
		"Kitchen.nested": "Kitchen.Nested", "Kitchen.tree": "Tree",
		"Kitchen.Nested.x": "int32", "Kitchen.Nested.y": "Kitchen.Nested.Y", "Kitchen.Nested.Y.z": "string",
		"Tree.children": "repeated Tree", "Tree.parent": "Tree",
	}
	delete(want, "Unions.pet")
	seen := map[string]bool{}
	for key, sig := range want {
		i := strings.LastIndex(key, ".")
		m := findMessage(fd, key[:i])
		if m == nil {
			t.Errorf("%s: no message %s", key, key[:i])
			continue
		}
		var f *descriptorpb.FieldDescriptorProto
		for _, c := range m.Field {
			if c.GetName() == key[i+1:] {
				f = c
			}
		}
		if f == nil {
			t.Errorf("%s: no such field; have %v", key, fieldNames(m))
			continue
		}
		seen[key] = true
		if got := fieldSig(pkg, m, f); got != sig {
			t.Errorf("%s = %q, want %q", key, got, sig)
		}
	}
	// A field the table forgot is as bad as a wrong one.
	for _, mn := range []string{"Scalars", "Presence", "Containers", "WellKnown", "Unions"} {
		m := findMessage(fd, mn)
		for _, f := range m.Field {
			if !seen[mn+"."+f.GetName()] {
				t.Errorf("%s.%s is not in the table", mn, f.GetName())
			}
		}
	}
}

func fieldNames(m *descriptorpb.DescriptorProto) []string {
	var n []string
	for _, f := range m.Field {
		n = append(n, f.GetName())
	}
	return n
}

func TestOneofOrderAndNumbers(t *testing.T) {
	res := mustBuild(t, kitchenService())
	u := findMessage(res.Files[0].Descriptor, "Unions")
	var decls []string
	for _, o := range u.OneofDecl {
		decls = append(decls, o.GetName())
	}
	// Real oneofs first, in declaration order; the synthetic ones of proto3
	// optional fields after them (protodesc rejects any other order).
	want := []string{"pet", "prims", "opt", "choice", "z", "_tax", "_maybe"}
	if !reflect.DeepEqual(decls, want) {
		t.Errorf("oneof decls = %v, want %v", decls, want)
	}
	nums := map[string]int32{}
	for _, f := range u.Field {
		nums[f.GetName()] = f.GetNumber()
	}
	for name, n := range map[string]int32{"tax": 1, "cat": 2, "dog": 3, "bool_value": 4, "int64_value": 5, "string_value": 6,
		"inner": 7, "count": 8, "page_inner": 9, "color": 10, "sint32_value": 11, "bytes_value": 12, "maybe": 13} {
		if nums[name] != n {
			t.Errorf("number of %s = %d, want %d", name, nums[name], n)
		}
	}
}

func TestEnumAndJSONNames(t *testing.T) {
	res := mustBuild(t, kitchenService())
	fd := res.Files[0].Descriptor
	var st *descriptorpb.EnumDescriptorProto
	for _, e := range fd.EnumType {
		if e.GetName() == "Status" {
			st = e
		}
	}
	if st == nil {
		t.Fatal("no enum Status")
	}
	var got []string
	for _, v := range st.Value {
		got = append(got, v.GetName()+"="+string(rune('0'+v.GetNumber())))
	}
	want := []string{"STATUS_UNSPECIFIED=0", "STATUS_ACTIVE=1", "STATUS_ON_HOLD=2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("enum values = %v, want %v", got, want)
	}
	// json_name follows the REST name (schema Field.Name), here snake_case.
	m := findMessage(fd, "Scalars")
	for _, f := range m.Field {
		if f.GetName() == "legacy_name" && f.GetJsonName() != "old" {
			t.Errorf("json_name of legacy_name = %q, want the REST name %q", f.GetJsonName(), "old")
		}
		if f.GetName() == "z32" && f.GetJsonName() != "z32" {
			t.Errorf("json_name of z32 = %q", f.GetJsonName())
		}
	}
	if !findField(m, "legacy_name").GetOptions().GetDeprecated() {
		t.Error("deprecated tag not carried to the field options")
	}
}

func findField(m *descriptorpb.DescriptorProto, name string) *descriptorpb.FieldDescriptorProto {
	for _, f := range m.Field {
		if f.GetName() == name {
			return f
		}
	}
	return nil
}

func TestPackagesAndFiles(t *testing.T) {
	a := ServiceDef{FullName: "a.v1.One", Methods: []MethodDef{{Name: "Get", Out: reflect.TypeFor[Inner]()}}}
	b := ServiceDef{FullName: "b.v1.Two", Methods: []MethodDef{{Name: "Get", Out: reflect.TypeFor[Inner]()}}}
	a2 := ServiceDef{FullName: "a.v1.Three", Methods: []MethodDef{{Name: "Get", Out: reflect.TypeFor[Cat]()}}}
	deep := ServiceDef{FullName: "acme.store.items.v2beta1.Four", Methods: []MethodDef{{Name: "Get", Out: reflect.TypeFor[Inner]()}}}
	flat := ServiceDef{FullName: "plain.Five", Methods: []MethodDef{{Name: "Get", Out: reflect.TypeFor[Inner]()}}}
	res := mustBuild(t, a, b, a2, deep, flat)
	var paths []string
	for _, f := range res.Files {
		paths = append(paths, f.Path)
	}
	want := []string{"a/v1/a.proto", "b/v1/b.proto", "acme/store/items/v2beta1/items.proto", "plain/plain.proto"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
	// One file per package holds all of its services; the same Go type gives one
	// message per package.
	if n := len(res.Files[0].Descriptor.Service); n != 2 {
		t.Errorf("a.v1 has %d services", n)
	}
	for _, name := range []protoreflect.FullName{"a.v1.Inner", "b.v1.Inner", "a.v1.Cat"} {
		if _, err := res.Registry.FindDescriptorByName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if m := res.Files[0].MessageOf(reflect.TypeFor[Inner]()); m == nil || m.FullName() != "a.v1.Inner" {
		t.Errorf("a.v1 MessageOf(Inner) = %v", m)
	}
	if m := res.Files[1].MessageOf(reflect.TypeFor[Inner]()); m == nil || m.FullName() != "b.v1.Inner" {
		t.Errorf("b.v1 MessageOf(Inner) = %v", m)
	}
}

func TestFileOptions(t *testing.T) {
	def := itemsService()
	def.FileOptions = []FileOption{{Name: "go_package", Value: "example.com/x"}, {Name: "java_package", Value: "com.example"}}
	res := mustBuild(t, def)
	o := res.Files[0].Descriptor.GetOptions()
	if o.GetGoPackage() != "example.com/x" || o.GetJavaPackage() != "com.example" {
		t.Errorf("options = %v", o)
	}
	other := itemsService()
	other.FullName = "items.v1.Other"
	other.FileOptions = []FileOption{{Name: "go_package", Value: "example.com/different"}}
	if _, err := Build([]ServiceDef{def, other}); err == nil || !strings.Contains(err.Error(), "go_package") {
		t.Errorf("conflicting file options: err = %v", err)
	}
	bad := itemsService()
	bad.FileOptions = []FileOption{{Name: "no_such_option", Value: "x"}}
	if _, err := Build([]ServiceDef{bad}); err == nil || !strings.Contains(err.Error(), "no_such_option") {
		t.Errorf("unknown file option: err = %v", err)
	}
}

// ProtoMessageName renames a message.

// Renamed implements the naming hook.
type Renamed struct {
	V int32 `pb:"1"`
}

// ProtoMessageName implements MessageNamer.
func (Renamed) ProtoMessageName() string { return "Custom" }

// ClashA and ClashB both claim the name Clash.
type ClashA struct {
	V int32 `pb:"1"`
}

// ProtoMessageName implements MessageNamer.
func (ClashA) ProtoMessageName() string { return "Clash" }

// ClashB is the second claimant.
type ClashB struct {
	V int32 `pb:"1"`
}

// ProtoMessageName implements MessageNamer.
func (ClashB) ProtoMessageName() string { return "Clash" }

func TestMessageNames(t *testing.T) {
	def := ServiceDef{FullName: "n.v1.S", Methods: []MethodDef{
		{Name: "A", Out: reflect.TypeFor[Renamed]()},
		{Name: "B", In: reflect.TypeFor[struct {
			X int32 `pb:"1"`
		}](), Out: reflect.TypeFor[struct {
			Y int32 `pb:"1"`
		}]()},
		{Name: "C", Out: reflect.TypeFor[Page[Inner]]()},
		{Name: "D", In: reflect.TypeFor[struct {
			Body Inner `pb:"*"`
		}](), Out: reflect.TypeFor[Page[[]byte]]()},
		{Name: "E", In: reflect.TypeFor[GetItemIn](), RequestName: "FetchArgs", Out: reflect.TypeFor[Inner]()},
	}}
	res := mustBuild(t, def)
	var got []string
	for _, m := range res.Files[0].Services[0].Methods {
		got = append(got, string(m.Request.FullName())+" -> "+string(m.Response.FullName()))
	}
	want := []string{
		"google.protobuf.Empty -> n.v1.Custom",
		"n.v1.BRequest -> n.v1.BResponse",
		"google.protobuf.Empty -> n.v1.PageInner",
		"n.v1.Inner -> n.v1.PageListUint8",
		"n.v1.FetchArgs -> n.v1.Inner",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("names =\n%v\nwant\n%v", got, want)
	}

	clash := ServiceDef{FullName: "n.v1.S", Methods: []MethodDef{
		{Name: "A", Out: reflect.TypeFor[ClashA]()},
		{Name: "B", Out: reflect.TypeFor[ClashB]()},
	}}
	_, err := Build([]ServiceDef{clash})
	if err == nil || !strings.Contains(err.Error(), "ClashA") || !strings.Contains(err.Error(), "ClashB") || !strings.Contains(err.Error(), "ProtoMessageName") {
		t.Errorf("clash error = %v", err)
	}
}

// Timestamp collides with the linked-in google.protobuf.Timestamp.

// Timestamp has the name of a linked-in message.
type Timestamp struct {
	V int32 `pb:"1"`
}

func TestCollisionWithLinkedMessages(t *testing.T) {
	def := ServiceDef{FullName: "google.protobuf.Fake", Methods: []MethodDef{{Name: "Get", Out: reflect.TypeFor[Timestamp]()}}}
	_, err := Build([]ServiceDef{def})
	if err == nil || !strings.Contains(err.Error(), "google.protobuf.Timestamp") {
		t.Errorf("err = %v", err)
	}
}

func TestServiceErrors(t *testing.T) {
	cases := map[string]struct {
		defs []ServiceDef
		want string
	}{
		"no package": {[]ServiceDef{{FullName: "Svc", Methods: []MethodDef{{Name: "M", Out: reflect.TypeFor[Inner]()}}}}, "package"},
		"bad name":   {[]ServiceDef{{FullName: "a.1bad", Methods: []MethodDef{{Name: "M", Out: reflect.TypeFor[Inner]()}}}}, "service name"},
		"duplicate service": {[]ServiceDef{
			{FullName: "a.v1.S", Methods: []MethodDef{{Name: "M", Out: reflect.TypeFor[Inner]()}}},
			{FullName: "a.v1.S", Methods: []MethodDef{{Name: "M", Out: reflect.TypeFor[Inner]()}}}}, "more than once"},
		"duplicate method": {[]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{
			{Name: "M", Out: reflect.TypeFor[Inner]()}, {Name: "M", Out: reflect.TypeFor[Inner]()}}}}, "duplicate"},
		"bad method":     {[]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{{Name: "1M", Out: reflect.TypeFor[Inner]()}}}}, "method name"},
		"no out":         {[]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{{Name: "M"}}}}, "response"},
		"out not struct": {[]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{{Name: "M", Out: reflect.TypeFor[int]()}}}}, "struct"},
		"client stream without Req": {[]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{
			{Name: "M", ClientStream: true, Out: reflect.TypeFor[Inner]()}}}}, "streamed request"},
		"bad request name": {[]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{
			{Name: "M", RequestName: "9x", In: reflect.TypeFor[GetItemIn](), Out: reflect.TypeFor[Inner]()}}}}, "request name"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Build(c.defs)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestBuildCollectsAllErrors(t *testing.T) {
	type bad1 struct {
		A int
	}
	type bad2 struct {
		B string `pb:"1,zigzag"`
	}
	_, err := Build([]ServiceDef{{FullName: "a.v1.S", Methods: []MethodDef{
		{Name: "One", Out: reflect.TypeFor[bad1]()},
		{Name: "Two", Out: reflect.TypeFor[bad2]()},
	}}})
	if err == nil {
		t.Fatal("no error")
	}
	for _, w := range []string{"bad1", "bad2"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error does not mention %s: %v", w, err)
		}
	}
	var te *TagError
	if !errors.As(err, &te) {
		t.Errorf("error does not unwrap to *TagError: %v", err)
	}
}
