package schema

import (
	"strings"
	"testing"
)

func TestParseUUID(t *testing.T) {
	t.Parallel()
	const canon = "12345678-1234-5678-1234-567812345678"
	want := UUID{0x12, 0x34, 0x56, 0x78, 0x12, 0x34, 0x56, 0x78, 0x12, 0x34, 0x56, 0x78, 0x12, 0x34, 0x56, 0x78}
	valid := []string{
		canon,
		strings.ToUpper(canon),
		"12345678123456781234567812345678",
		"{" + canon + "}",
		"urn:uuid:" + canon,
	}
	for _, s := range valid {
		got, err := ParseUUID(s)
		if err != nil {
			t.Errorf("ParseUUID(%q): %v", s, err)
			continue
		}
		if got != want {
			t.Errorf("ParseUUID(%q) = %v", s, got)
		}
	}
	invalid := []string{
		"", "x", canon[:35], canon + "0", "1234567812345678123456781234567",
		"12345678-1234-5678-1234-56781234567g", "{" + canon, "urn:uuid:" + canon[1:],
		"12345678-1234-5678-1234567812345678", "1234-5678-1234-5678-1234-5678-1234",
	}
	for _, s := range invalid {
		if got, err := ParseUUID(s); err == nil {
			t.Errorf("ParseUUID(%q) = %v, want an error", s, got)
		}
	}
}

func TestUUIDString(t *testing.T) {
	t.Parallel()
	u := UUID{0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x47, 0x89, 0xa0, 0xb1, 0xc2, 0xd3, 0xe4, 0xf5, 0x06, 0x17}
	const want = "abcdef01-2345-4789-a0b1-c2d3e4f50617"
	if got := u.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if got := u.Version(); got != 4 {
		t.Errorf("Version() = %d, want 4", got)
	}
	if (UUID{}).String() != "00000000-0000-0000-0000-000000000000" {
		t.Error("zero UUID string")
	}
	if !(UUID{}).IsZero() || u.IsZero() {
		t.Error("IsZero")
	}
	b, err := u.MarshalText()
	if err != nil || string(b) != want {
		t.Errorf("MarshalText = %q, %v", b, err)
	}
	var back UUID
	if err := back.UnmarshalText([]byte(want)); err != nil || back != u {
		t.Errorf("UnmarshalText = %v, %v", back, err)
	}
	if err := back.UnmarshalText([]byte("nope")); err == nil {
		t.Error("UnmarshalText accepted garbage")
	}
}
