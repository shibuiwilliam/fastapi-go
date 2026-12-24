package protogen

import (
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

type renderIn struct {
	Name string `pb:"1"`
}

type renderOut struct {
	Tags  []string          `pb:"1"`
	Attrs map[string]string `pb:"2"`
	Note  *string           `pb:"3"`
}

// Render prints a descriptor that has no comments exactly as Source prints the file it came
// from, so a standard-mode file and a code-first file read the same.
func TestRenderMatchesSource(t *testing.T) {
	res := mustBuild(t, ServiceDef{
		FullName: "render.v1.Echo",
		Methods: []MethodDef{
			{Name: "Say", In: reflect.TypeFor[renderIn](), Out: reflect.TypeFor[renderOut]()},
			{Name: "Watch", In: reflect.TypeFor[renderIn](), Out: reflect.TypeFor[renderOut](), ServerStream: true},
		},
	})
	f := res.Files[0]
	got, err := Render(f.File)
	if err != nil {
		t.Fatal(err)
	}
	if want := f.Source(); got != want {
		t.Errorf("Render differs from Source:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestRenderNestedEnums(t *testing.T) {
	fd := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("nested/v1/n.proto"),
		Package: proto.String("nested.v1"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Outer"),
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("kind"), Number: proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
				TypeName: proto.String(".nested.v1.Outer.Kind"), JsonName: proto.String("kind"),
			}},
			EnumType: []*descriptorpb.EnumDescriptorProto{{
				Name: proto.String("Kind"),
				Value: []*descriptorpb.EnumValueDescriptorProto{
					{Name: proto.String("KIND_UNSPECIFIED"), Number: proto.Int32(0)},
					{Name: proto.String("KIND_A"), Number: proto.Int32(1)},
				},
			}},
		}},
	}
	file, err := protodesc.NewFile(fd, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Render(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"message Outer {", "  Outer.Kind kind = 1;", "  enum Kind {", "    KIND_A = 1;"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestRenderRefusesOtherSyntaxes(t *testing.T) {
	fd := &descriptorpb.FileDescriptorProto{Name: proto.String("p2.proto"), Package: proto.String("p2")}
	file, err := protodesc.NewFile(fd, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Render(file); err == nil || !strings.Contains(err.Error(), "proto2") {
		t.Errorf("Render of a proto2 file: err = %v, want one that names proto2", err)
	}
}
