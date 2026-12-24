package protogen

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// FileOption is a string option of the generated file (go_package, java_package,
// ...). The name is the field name of google.protobuf.FileOptions.
type FileOption struct{ Name, Value string }

// MethodDef describes one method of a service.
type MethodDef struct {
	// Name is the method name (an identifier).
	Name string
	// ClientStream and ServerStream say which sides stream.
	ClientStream, ServerStream bool
	// In is the handler's input struct. For a unary or server-streaming method its
	// pb fields are the request message (none: google.protobuf.Empty; `pb:"*"`:
	// that field's type). For a client-streaming or bidi method it must have no
	// pb fields; the messages come from Req. May be nil.
	In reflect.Type
	// Req is the type of the streamed request messages of a client-streaming or
	// bidi method (a struct or a pointer to one). Unused otherwise.
	Req reflect.Type
	// Out is the response message type (the streamed element for a server-streaming
	// or bidi method): a struct or a pointer to one. An unnamed struct{} is
	// google.protobuf.Empty.
	Out reflect.Type
	// RequestName overrides <Method>Request, the name of the request message built
	// from In.
	RequestName string
	// Description is the comment of the rpc in the .proto text.
	Description string
	// Deprecated marks the rpc deprecated.
	Deprecated bool
}

// ServiceDef describes one service.
type ServiceDef struct {
	// FullName is "package.Service".
	FullName string
	// Description is the comment of the service in the .proto text.
	Description string
	// Deprecated marks the service deprecated.
	Deprecated bool
	// FileOptions are the options of the file this service goes to; services of
	// one package must agree on the ones they set.
	FileOptions []FileOption
	// Methods are the methods in registration order.
	Methods []MethodDef
}

// Result is the output of Build.
type Result struct {
	// Files are the generated files, in the order their package first appears in
	// the service list.
	Files []*File
	// Registry holds the files. It is local to the Result: nothing is registered
	// in the global registries.
	Registry *protoregistry.Files
}

// File is one generated .proto file (one per proto package).
type File struct {
	// Path is the file name, such as "items/v1/items.proto".
	Path string
	// Package is the proto package.
	Package string
	// Descriptor is the generated FileDescriptorProto.
	Descriptor *descriptorpb.FileDescriptorProto
	// File is the descriptor that protodesc built (and so validated) from it.
	File protoreflect.FileDescriptor
	// Services are the services of the file, in service-list order.
	Services []ServiceInfo

	comments map[string]string
	msgs     map[reflect.Type]protoreflect.FullName
	reg      resolver
}

// ServiceInfo describes a service of a file.
type ServiceInfo struct {
	// FullName is "package.Service".
	FullName string
	// Methods are in registration order.
	Methods []MethodInfo
}

// MethodInfo describes a method with resolved message descriptors.
type MethodInfo struct {
	Name                       string
	ClientStream, ServerStream bool
	// Request and Response are the messages on the wire (the element of a stream).
	Request, Response protoreflect.MessageDescriptor
}

// Source returns the .proto text of the file.
func (f *File) Source() string { return printFile(f.Descriptor, f.comments) }

// MessageOf returns the message that the Go struct type t (or a pointer to it)
// became in this file, or nil. A request message built from an In struct has no
// Go type of its own: find it through Services.
func (f *File) MessageOf(t reflect.Type) protoreflect.MessageDescriptor {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	name, ok := f.msgs[t]
	if !ok {
		return nil
	}
	d, err := f.reg.FindDescriptorByName(name)
	if err != nil {
		return nil
	}
	m, _ := d.(protoreflect.MessageDescriptor)
	return m
}

// resolver looks names up in the files of the Result and then the linked-in ones.
type resolver struct{ local *protoregistry.Files }

func (r resolver) FindFileByPath(p string) (protoreflect.FileDescriptor, error) {
	if fd, err := r.local.FindFileByPath(p); err == nil {
		return fd, nil
	}
	return protoregistry.GlobalFiles.FindFileByPath(p)
}

func (r resolver) FindDescriptorByName(n protoreflect.FullName) (protoreflect.Descriptor, error) {
	if d, err := r.local.FindDescriptorByName(n); err == nil {
		return d, nil
	}
	return protoregistry.GlobalFiles.FindDescriptorByName(n)
}

var _ protodesc.Resolver = resolver{}

// The well-known type files that the generated files import.
var wktFiles = map[string]protoreflect.FileDescriptor{
	"google/protobuf/timestamp.proto": timestamppb.File_google_protobuf_timestamp_proto,
	"google/protobuf/duration.proto":  durationpb.File_google_protobuf_duration_proto,
	"google/protobuf/empty.proto":     emptypb.File_google_protobuf_empty_proto,
	"google/protobuf/wrappers.proto":  wrapperspb.File_google_protobuf_wrappers_proto,
	"google/protobuf/struct.proto":    structpb.File_google_protobuf_struct_proto,
}

// Build generates the files of the services: one file per proto package, holding
// the services of the package and every message and enum they reach. All the
// problems that can be found are returned together (errors.Join); the ones in a
// pb tag are *TagError values.
func Build(defs []ServiceDef) (*Result, error) {
	var errs []error
	order := []string{}
	byPkg := map[string]*fileBuilder{}
	seenSvc := map[string]bool{}
	for i := range defs {
		def := &defs[i]
		pkg, _, err := splitService(def.FullName)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if seenSvc[def.FullName] {
			errs = append(errs, fmt.Errorf("grpcx: the service %q is registered more than once", def.FullName))
			continue
		}
		seenSvc[def.FullName] = true
		fb := byPkg[pkg]
		if fb == nil {
			fb = newFileBuilder(pkg)
			byPkg[pkg] = fb
			order = append(order, pkg)
		}
		fb.service(def)
	}
	for _, pkg := range order {
		errs = append(errs, byPkg[pkg].errs...)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	res := &Result{Registry: new(protoregistry.Files)}
	rs := resolver{local: res.Registry}
	for _, pkg := range order {
		fb := byPkg[pkg]
		fd := fb.finish()
		if err := checkLinked(fd); err != nil {
			errs = append(errs, err)
			continue
		}
		file, err := protodesc.NewFile(fd, rs)
		if err != nil {
			errs = append(errs, fmt.Errorf("grpcx: the generated file %s is not valid: %w", fd.GetName(), err))
			continue
		}
		if err := res.Registry.RegisterFile(file); err != nil {
			errs = append(errs, fmt.Errorf("grpcx: the generated file %s cannot be registered: %w", fd.GetName(), err))
			continue
		}
		out := &File{Path: fd.GetName(), Package: pkg, Descriptor: fd, File: file, comments: fb.comments, msgs: map[reflect.Type]protoreflect.FullName{}, reg: rs}
		for t, n := range fb.typeNames {
			out.msgs[t] = protoreflect.FullName(n)
		}
		for _, sv := range fb.services {
			si := ServiceInfo{FullName: sv.full}
			for _, m := range sv.methods {
				mi := MethodInfo{Name: m.name, ClientStream: m.client, ServerStream: m.server}
				mi.Request = messageByName(rs, m.req)
				mi.Response = messageByName(rs, m.resp)
				si.Methods = append(si.Methods, mi)
			}
			out.Services = append(out.Services, si)
		}
		res.Files = append(res.Files, out)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return res, nil
}

func messageByName(r resolver, dotted string) protoreflect.MessageDescriptor {
	d, err := r.FindDescriptorByName(protoreflect.FullName(strings.TrimPrefix(dotted, ".")))
	if err != nil {
		return nil
	}
	m, _ := d.(protoreflect.MessageDescriptor)
	return m
}

// checkLinked reports a name or a path of the generated file that a linked-in
// generated file already has (grpc-go would register both and fail at start).
func checkLinked(fd *descriptorpb.FileDescriptorProto) error {
	var errs []error
	if _, err := protoregistry.GlobalFiles.FindFileByPath(fd.GetName()); err == nil {
		errs = append(errs, fmt.Errorf("grpcx: the generated file %s has the path of a linked-in generated file", fd.GetName()))
	}
	check := func(name string) {
		if _, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name)); err == nil {
			errs = append(errs, fmt.Errorf("grpcx: the generated name %s is already defined by a linked-in generated file (rename the type, or give it a ProtoMessageName)", name))
		}
	}
	pre := ""
	if p := fd.GetPackage(); p != "" {
		pre = p + "."
	}
	for _, m := range fd.MessageType {
		check(pre + m.GetName())
	}
	for _, e := range fd.EnumType {
		check(pre + e.GetName())
	}
	for _, s := range fd.Service {
		check(pre + s.GetName())
	}
	return errors.Join(errs...)
}

// fileBuilder builds the file of one proto package.
type fileBuilder struct {
	pkg      string
	fd       *descriptorpb.FileDescriptorProto
	owner    map[string]string // top-level name -> what claimed it
	models   map[reflect.Type]*modelInfo
	reqs     map[string]*reqInfo
	enums    map[reflect.Type]string
	imports  map[string]bool
	comments map[string]string
	// typeNames is the Go struct type -> full name of the message, for MessageOf.
	typeNames map[reflect.Type]string
	services  []*serviceInfo
	options   map[string]string
	optOwner  map[string]string
	errs      []error
}

type modelInfo struct{ full string }

type reqInfo struct {
	in   reflect.Type
	full string
}

type serviceInfo struct {
	full    string
	methods []methodInfo
}

type methodInfo struct {
	name           string
	client, server bool
	req, resp      string
}

func newFileBuilder(pkg string) *fileBuilder {
	return &fileBuilder{
		pkg:       pkg,
		fd:        &descriptorpb.FileDescriptorProto{Name: ptr(filePath(pkg)), Package: ptr(pkg), Syntax: ptr("proto3")},
		owner:     map[string]string{},
		models:    map[reflect.Type]*modelInfo{},
		reqs:      map[string]*reqInfo{},
		enums:     map[reflect.Type]string{},
		imports:   map[string]bool{},
		comments:  map[string]string{},
		typeNames: map[reflect.Type]string{},
		options:   map[string]string{},
		optOwner:  map[string]string{},
	}
}

func ptr[T any](v T) *T { return &v }

func (fb *fileBuilder) errorf(format string, args ...any) {
	fb.errs = append(fb.errs, fmt.Errorf(format, args...))
}

func (fb *fileBuilder) addErr(err error) {
	if err != nil {
		fb.errs = append(fb.errs, err)
	}
}

// claim reserves a top-level name for what; it reports false (and records the
// error) when another claimed it.
func (fb *fileBuilder) claim(name, what string) bool {
	if prev, ok := fb.owner[name]; ok && prev != what {
		fb.errorf("grpcx: two different Go types are named %s.%s in protobuf: %s and %s (give one of them a ProtoMessageName() string method)", fb.pkg, name, prev, what)
		return false
	}
	fb.owner[name] = what
	return true
}

func (fb *fileBuilder) comment(key, text string) {
	if strings.TrimSpace(text) != "" {
		fb.comments[key] = text
	}
}

func (fb *fileBuilder) use(path string) { fb.imports[path] = true }

// finish assembles the FileDescriptorProto.
func (fb *fileBuilder) finish() *descriptorpb.FileDescriptorProto {
	for p := range fb.imports {
		fb.fd.Dependency = append(fb.fd.Dependency, p)
	}
	sort.Strings(fb.fd.Dependency)
	if len(fb.options) > 0 {
		opts := &descriptorpb.FileOptions{}
		r := opts.ProtoReflect()
		names := make([]string, 0, len(fb.options))
		for n := range fb.options {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			f := r.Descriptor().Fields().ByName(protoreflect.Name(n))
			switch f.Kind() {
			case protoreflect.StringKind:
				r.Set(f, protoreflect.ValueOfString(fb.options[n]))
			case protoreflect.BoolKind:
				r.Set(f, protoreflect.ValueOfBool(fb.options[n] == "true"))
			}
		}
		fb.fd.Options = opts
	}
	return fb.fd
}

// service adds one service.
func (fb *fileBuilder) service(def *ServiceDef) {
	_, name, _ := splitService(def.FullName)
	if !fb.claim(name, "the service "+def.FullName) {
		return
	}
	fb.fileOptions(def)
	sd := &descriptorpb.ServiceDescriptorProto{Name: ptr(name)}
	if def.Deprecated {
		sd.Options = &descriptorpb.ServiceOptions{Deprecated: ptr(true)}
	}
	fb.comment(def.FullName, def.Description)
	si := &serviceInfo{full: def.FullName}
	seen := map[string]bool{}
	for i := range def.Methods {
		m := &def.Methods[i]
		if !isIdent(m.Name) {
			fb.errorf("grpcx: %s: the method name %q is not an identifier", def.FullName, m.Name)
			continue
		}
		if seen[m.Name] {
			fb.errorf("grpcx: %s: duplicate method %s", def.FullName, m.Name)
			continue
		}
		seen[m.Name] = true
		where := def.FullName + "." + m.Name
		req := fb.requestType(where, m)
		resp := fb.responseType(where, m)
		if req == "" || resp == "" {
			continue
		}
		md := &descriptorpb.MethodDescriptorProto{
			Name: ptr(m.Name), InputType: ptr(req), OutputType: ptr(resp),
		}
		if m.ClientStream {
			md.ClientStreaming = ptr(true)
		}
		if m.ServerStream {
			md.ServerStreaming = ptr(true)
		}
		if m.Deprecated {
			md.Options = &descriptorpb.MethodOptions{Deprecated: ptr(true)}
		}
		fb.comment(where, m.Description)
		sd.Method = append(sd.Method, md)
		si.methods = append(si.methods, methodInfo{name: m.Name, client: m.ClientStream, server: m.ServerStream, req: req, resp: resp})
	}
	fb.fd.Service = append(fb.fd.Service, sd)
	fb.services = append(fb.services, si)
}

// fileOptions merges the file options of a service into the file's.
func (fb *fileBuilder) fileOptions(def *ServiceDef) {
	fields := (&descriptorpb.FileOptions{}).ProtoReflect().Descriptor().Fields()
	for _, o := range def.FileOptions {
		f := fields.ByName(protoreflect.Name(o.Name))
		if f == nil || f.IsList() || f.IsMap() || (f.Kind() != protoreflect.StringKind && f.Kind() != protoreflect.BoolKind) {
			fb.errorf("grpcx: %s: %q is not a string or bool option of google.protobuf.FileOptions", def.FullName, o.Name)
			continue
		}
		if f.Kind() == protoreflect.BoolKind && o.Value != "true" && o.Value != "false" {
			fb.errorf("grpcx: %s: the file option %s is a bool: write \"true\" or \"false\"", def.FullName, o.Name)
			continue
		}
		if prev, ok := fb.options[o.Name]; ok && prev != o.Value {
			fb.errorf("grpcx: the services of package %s disagree on the file option %s: %q (%s) and %q (%s)", fb.pkg, o.Name, prev, fb.optOwner[o.Name], o.Value, def.FullName)
			continue
		}
		fb.options[o.Name] = o.Value
		fb.optOwner[o.Name] = def.FullName
	}
}

const emptyName = ".google.protobuf.Empty"

func (fb *fileBuilder) empty() string {
	fb.use("google/protobuf/empty.proto")
	return emptyName
}

// isEmptyStruct reports whether t is an unnamed struct without fields.
func isEmptyStruct(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t.Name() == "" && t.NumField() == 0
}

func deref(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// messageType returns the message for a type used as a response or a streamed
// request: Empty for an unnamed struct{}, else the model message.
func (fb *fileBuilder) messageType(where, role string, t reflect.Type, fallback string) string {
	if t == nil {
		fb.errorf("grpcx: %s: the %s type is missing", where, role)
		return ""
	}
	st := deref(t)
	if st.Kind() != reflect.Struct {
		fb.errorf("grpcx: %s: the %s type %v must be a struct or a pointer to a struct", where, role, t)
		return ""
	}
	if isEmptyStruct(st) {
		return fb.empty()
	}
	return fb.modelMessage(st, fallback)
}

func (fb *fileBuilder) responseType(where string, m *MethodDef) string {
	return fb.messageType(where, "response", m.Out, m.Name+"Response")
}

func (fb *fileBuilder) requestType(where string, m *MethodDef) string {
	if m.ClientStream {
		// The messages come from the stream; In carries no message fields.
		bad := false
		if m.In != nil {
			walkInput(deref(m.In), nil, func(sf reflect.StructField, tag Tag, _ []int, err error) {
				if err != nil {
					fb.addErr(err)
					bad = true
					return
				}
				if !tag.Skip {
					fb.errorf("grpcx: %s: the In field %s has a pb tag, but the messages of a client-streaming or bidi method come from the stream (the request type); use pb:\"-\" or remove it", where, sf.Name)
					bad = true
				}
			})
		}
		if bad {
			return ""
		}
		if m.Req == nil {
			fb.errorf("grpcx: %s: a client-streaming or bidi method needs the streamed request type", where)
			return ""
		}
		return fb.messageType(where, "streamed request", m.Req, m.Name+"Request")
	}
	if m.In == nil {
		return fb.empty()
	}
	in := deref(m.In)
	if in.Kind() != reflect.Struct {
		fb.errorf("grpcx: %s: the In type %v must be a struct", where, m.In)
		return ""
	}
	var members []member
	var star *member
	nstar, other := 0, 0
	bad := false
	walkInput(in, nil, func(sf reflect.StructField, tag Tag, idx []int, err error) {
		if err != nil {
			fb.addErr(err)
			bad = true
			return
		}
		if tag.Skip {
			return
		}
		if conflict := inputConflict(sf); conflict != "" {
			fb.addErr(&TagError{Type: in, Field: sf.Name, Tag: sf.Tag.Get("pb"), Msg: conflict})
			bad = true
			return
		}
		if tag.Star {
			nstar++
			m := member{sf: sf, tag: tag}
			star = &m
			return
		}
		other++
		f, cerr := schema.CompileField(sf)
		if cerr != nil {
			fb.addErr(cerr)
			bad = true
			return
		}
		f.Index = idx
		members = append(members, member{sf: sf, f: f, tag: tag})
	})
	switch {
	case bad:
		return ""
	case nstar > 1 || (nstar == 1 && other > 0):
		fb.addErr(&TagError{Type: in, Field: star.sf.Name, Tag: "*", Msg: `pb:"*" makes the field's type the request message; it cannot be combined with other pb fields or a second "*"`})
		return ""
	case nstar == 1:
		ft := deref(star.sf.Type)
		if ft.Kind() != reflect.Struct {
			fb.addErr(&TagError{Type: in, Field: star.sf.Name, Tag: "*", Msg: fmt.Sprintf(`pb:"*" needs a struct (or a pointer to one), not %v`, star.sf.Type)})
			return ""
		}
		return fb.messageType(where, "request", ft, m.Name+"Request")
	case len(members) == 0:
		return fb.empty()
	}
	name := m.RequestName
	if name == "" {
		name = m.Name + "Request"
	}
	if !isIdent(name) {
		fb.errorf("grpcx: %s: the request name %q is not an identifier", where, name)
		return ""
	}
	if r, ok := fb.reqs[name]; ok {
		if r.in == in {
			return r.full
		}
		fb.errorf("grpcx: %s: the request message name %s is already used by the In type %v (use RequestName)", where, name, r.in)
		return ""
	}
	if !fb.claim(name, "the request of "+where) {
		return ""
	}
	full := "." + fb.pkg + "." + name
	fb.reqs[name] = &reqInfo{in: in, full: full}
	d := &descriptorpb.DescriptorProto{Name: ptr(name)}
	fb.fd.MessageType = append(fb.fd.MessageType, d)
	fb.fill(newScope(d, fb.pkg+"."+name, in), members)
	return full
}

// inputConflict says what is wrong with a pb field that is also something else.
func inputConflict(sf reflect.StructField) string {
	for _, k := range []string{"metadata", "depends", "security"} {
		if _, ok := sf.Tag.Lookup(k); ok {
			return fmt.Sprintf("a field cannot have both a pb tag and a %s tag (it is either a message field or %s)", k, k)
		}
	}
	if k := injectKind(sf); k != "" {
		return fmt.Sprintf("a field of the injected type %v cannot have a pb tag", sf.Type)
	}
	return ""
}
