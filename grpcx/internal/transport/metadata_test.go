package transport

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"google.golang.org/grpc/metadata"
)

func TestMetadataFromRequest(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("POST", "/svc/Method", nil)
	r.Host = "example.com:50051"
	r.Header.Set("Content-Type", "application/grpc+proto")
	r.Header.Set("User-Agent", "grpc-go/1.84.1")
	r.Header.Set("Te", "trailers")
	r.Header.Set("Grpc-Timeout", "5S")
	r.Header.Set("Grpc-Encoding", "gzip")
	r.Header.Set("Grpc-Accept-Encoding", "gzip")
	r.Header.Set("X-Token", "abc")
	r.Header.Add("X-Multi", "1")
	r.Header.Add("X-Multi", "2")
	r.Header.Set("X-Blob-Bin", "CgsKCwoL/w") // unpadded base64, as grpc-go clients send it
	r.Header.Set("Grpc-Previous-Rpc-Attempts", "1")

	got, err := MetadataFromRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	want := metadata.MD{
		"content-type":               {"application/grpc+proto"},
		":authority":                 {"example.com:50051"},
		"user-agent":                 {"grpc-go/1.84.1"},
		"grpc-accept-encoding":       {"gzip"},
		"x-token":                    {"abc"},
		"x-multi":                    {"1", "2"},
		"x-blob-bin":                 {"\x0a\x0b\x0a\x0b\x0a\x0b\xff"},
		"grpc-previous-rpc-attempts": {"1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("metadata = %v\nwant       %v", got, want)
	}
}

func TestMetadataFromRequestBadBinary(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("POST", "/svc/Method", nil)
	r.Header.Set("X-Blob-Bin", "!!!")
	if _, err := MetadataFromRequest(r); err == nil {
		t.Fatal("a malformed -bin value was accepted")
	}
}

func TestAddMetadata(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	md := metadata.MD{
		"x-token":           {"a", "b"},
		"x-blob-bin":        {"\x00\x01\xfe"},
		"content-type":      {"evil"}, // reserved: dropped
		"grpc-status":       {"0"},
		"grpc-x":            {"kept"}, // grpc- is reserved only for the listed names
		":authority":        {"x"},
		"te":                {"x"},
		"grpc-message":      {"x"},
		"grpc-encoding":     {"x"},
		"grpc-timeout":      {"x"},
		"user-agent":        {"x"},
		"grpc-message-type": {"x"},
	}
	AddMetadata(h, md, "")
	if got := h.Values("X-Token"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("x-token = %v", got)
	}
	if got := h.Get("X-Blob-Bin"); got != "AAH+" {
		t.Errorf("x-blob-bin = %q", got)
	}
	if got := h.Get("Grpc-X"); got != "kept" {
		t.Errorf("grpc-x = %q", got)
	}
	for _, k := range []string{"Content-Type", "Grpc-Status", "Te", "Grpc-Message", "Grpc-Encoding", "Grpc-Timeout", "User-Agent", "Grpc-Message-Type"} {
		if _, ok := h[k]; ok {
			t.Errorf("reserved %s was sent", k)
		}
	}
	if len(h) != 3 {
		t.Errorf("headers = %v", h)
	}
}

func TestValidateMetadata(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		md      metadata.MD
		wantErr bool
	}{
		{"ok", metadata.MD{"x-a": {"v"}}, false},
		{"binary value may be anything", metadata.MD{"x-a-bin": {"\x00\xff"}}, false},
		{"upper-case key", metadata.MD{"X-A": {"v"}}, true},
		{"space in key", metadata.MD{"x a": {"v"}}, true},
		{"newline in value", metadata.MD{"x-a": {"v\n"}}, true},
		{"non-ascii value", metadata.MD{"x-a": {"☺"}}, true},
	}
	for _, tt := range tests {
		if err := ValidateMetadata(tt.md); (err != nil) != tt.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tt.name, err, tt.wantErr)
		}
	}
}
