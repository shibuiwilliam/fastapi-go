package reflectx

import (
	"reflect"
	"testing"
)

func TestPythonTitle(t *testing.T) {
	t.Parallel()
	for _, c := range pyTitleGolden {
		if got := Title(c.in); got != c.want {
			t.Errorf("Title(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSummaryFromName(t *testing.T) {
	t.Parallel()
	for _, c := range pySummaryGolden {
		if got := SummaryFromName(c.name); got != c.want {
			t.Errorf("SummaryFromName(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestReplaceNonWord(t *testing.T) {
	t.Parallel()
	for _, c := range pyWordSubGolden {
		if got := ReplaceNonWord(c.in); got != c.want {
			t.Errorf("ReplaceNonWord(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestUniqueID(t *testing.T) {
	t.Parallel()
	for _, c := range pyUniqueIDGolden {
		if got := UniqueID(c.name, c.path, c.method); got != c.want {
			t.Errorf("UniqueID(%q, %q, %q) = %q, want %q", c.name, c.path, c.method, got, c.want)
		}
	}
}

func TestSnakeCase(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"", ""},
		{"readItem", "read_item"},
		{"ReadItem", "read_item"},
		{"read_item", "read_item"},
		{"item", "item"},
		{"ItemID", "item_id"},
		{"ItemId", "item_id"},
		{"itemID", "item_id"},
		{"ID", "id"},
		{"XToken", "x_token"},
		{"HTTPServer", "http_server"},
		{"getHTTPResponse", "get_http_response"},
		{"readHTTP", "read_http"},
		{"UserID2", "user_id2"},
		{"item2x", "item2x"},
		{"Item2X", "item2_x"},
		{"base64Encode", "base64_encode"},
		{"V2Items", "v2_items"},
		{"OAuth2Scope", "o_auth2_scope"},
		{"Foo_Bar", "foo_bar"},
		{"foo__bar", "foo__bar"},
		{"_foo", "_foo"},
		{"Foo_", "foo_"},
		{"fooBar_Baz", "foo_bar_baz"},
		{"URL", "url"},
		{"URLPath", "url_path"},
		{"IDs", "ids"},
		{"TraceIDs", "trace_ids"},
		{"URLs", "urls"},
		{"UserIDsList", "user_ids_list"},
		{"ItemIDs2", "item_ids2"},
		{"HTTPServer", "http_server"},
		{"ETag", "e_tag"},
		{"APIsAndURLs", "apis_and_urls"},
		{"IDsx", "i_dsx"},
		{"IsURL", "is_url"},
		{"A", "a"},
		{"aB", "a_b"},
		{"éÉa", "é_éa"},
		{"ÜberCool", "über_cool"},
		{"x-token", "x-token"},
		{"日本語Name", "日本語name"},
	}
	for _, c := range tests {
		if got := SnakeCase(c.in); got != c.want {
			t.Errorf("SnakeCase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestKebabCase(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"XToken", "x-token"},
		{"UserAgent", "user-agent"},
		{"x_token", "x-token"},
		{"IfNoneMatch", "if-none-match"},
		{"TraceIDs", "trace-ids"},
		{"ETag", "e-tag"},
		{"", ""},
	}
	for _, c := range tests {
		if got := KebabCase(c.in); got != c.want {
			t.Errorf("KebabCase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPathParamNames(t *testing.T) {
	t.Parallel()
	// FastAPI: set(re.findall("{(.*?)}", path)); we keep first-seen order.
	tests := []struct {
		in   string
		want []string
	}{
		{"/items", nil},
		{"/items/{item_id}", []string{"item_id"}},
		{"/a/{x}/b/{y}", []string{"x", "y"}},
		{"/a/{x}/b/{x}", []string{"x"}},
		{"/files/{file_path:path}", []string{"file_path:path"}},
		{"/{}", []string{""}},
		{"/{a{b}", []string{"a{b"}},
		{"/a}/{b}", []string{"b"}},
		{"/{a", nil},
	}
	for _, c := range tests {
		got := PathParamNames(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("PathParamNames(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestTitleFromName(t *testing.T) {
	t.Parallel()
	// FastAPI: field.name.replace("_", " ").title()
	tests := []struct{ in, want string }{
		{"item_id", "Item Id"},
		{"q", "Q"},
		{"x_token", "X Token"},
		{"skip", "Skip"},
	}
	for _, c := range tests {
		if got := TitleFromName(c.in); got != c.want {
			t.Errorf("TitleFromName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func BenchmarkSnakeCase(b *testing.B) {
	for b.Loop() {
		_ = SnakeCase("getHTTPResponseForItemID")
	}
}

func BenchmarkTitle(b *testing.B) {
	for b.Loop() {
		_ = Title("read item with long name")
	}
}

func BenchmarkUniqueID(b *testing.B) {
	for b.Loop() {
		_ = UniqueID("read_item", "/items/{item_id}", "GET")
	}
}

func FuzzNames(f *testing.F) {
	for _, s := range []string{"", "readItem", "ΑΣ", "ß", "á", "HTTPServer", "x-token", "\xff\xfe", "İ"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		// Must not panic on any input, including invalid UTF-8.
		_ = SnakeCase(s)
		_ = KebabCase(s)
		_ = Title(s)
		_ = SummaryFromName(s)
		_ = PathParamNames(s)
		w := ReplaceNonWord(s)
		if again := ReplaceNonWord(w); again != w {
			t.Fatalf("ReplaceNonWord not idempotent: %q -> %q -> %q", s, w, again)
		}
	})
}
