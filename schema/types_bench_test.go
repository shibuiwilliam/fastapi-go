package schema

import (
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

func BenchmarkParseEmail(b *testing.B) {
	for _, in := range []string{"Foo.Bar@Example.COM", "Name <a+tag@sub.example.org>", "a@bücher.example"} {
		b.Run(in, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := ParseEmail(in); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkParseURL(b *testing.B) {
	for _, in := range []string{"http://example.com", "https://Example.com:8443/a/../b c?q=1&r=é#frag", "http://münchen.de/x"} {
		b.Run("HTTPURL/"+in, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := ParseHTTPURL(in); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("AnyURL/redis", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := ParseAnyURL("redis://u:p@localhost:6379/0"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkSet(b *testing.B) {
	node, err := Compile(reflect.TypeFor[Set[int]]())
	if err != nil {
		b.Fatal(err)
	}
	dec, err := node.Decoder()
	if err != nil {
		b.Fatal(err)
	}
	in, err := jsonx.ParseOrdered([]byte(`[5,3,9,1,3,7,5,2,8,4,6,0]`))
	if err != nil {
		b.Fatal(err)
	}
	b.Run("decode", func(b *testing.B) {
		b.ReportAllocs()
		var s Set[int]
		dst := reflect.ValueOf(&s).Elem()
		for b.Loop() {
			if errs := dec.Decode(dst, in, nil); errs != nil {
				b.Fatal(errs)
			}
		}
	})
	b.Run("encode", func(b *testing.B) {
		s := NewSet(5, 3, 9, 1, 7, 2, 8, 4, 6, 0)
		var buf []byte
		b.ReportAllocs()
		for b.Loop() {
			var err error
			if buf, err = AppendJSON(buf[:0], s); err != nil {
				b.Fatal(err)
			}
		}
	})
}
