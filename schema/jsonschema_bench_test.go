package schema

import "testing"

// Generating a schema happens once per application (App.Build), so the benchmark
// is for orientation: a model with nested and generic types in both modes.
func BenchmarkJSONSchema(b *testing.B) {
	typ, err := CompileFor[JsGenericUser]()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := JSONSchema(typ, ModeValidation); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSchemaGeneratorDefinitions(b *testing.B) {
	types := []*Type{}
	for _, f := range []func() (*Type, error){CompileFor[JsDefaults], CompileFor[JsConstrained], CompileFor[JsContainers], CompileFor[JsGenericUser], CompileFor[JsHolder]} {
		t, err := f()
		if err != nil {
			b.Fatal(err)
		}
		types = append(types, t)
	}
	b.ReportAllocs()
	for b.Loop() {
		g := NewSchemaGenerator(WithRefTemplate("#/components/schemas/{model}"))
		for _, t := range types {
			for _, m := range []Mode{ModeValidation, ModeSerialization} {
				if _, err := g.Add(t, m); err != nil {
					b.Fatal(err)
				}
			}
		}
		if _, err := g.Definitions(); err != nil {
			b.Fatal(err)
		}
	}
}
