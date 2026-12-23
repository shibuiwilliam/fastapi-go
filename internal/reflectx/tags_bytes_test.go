package reflectx

import (
	"strings"
	"testing"
)

func TestParseModelConfigBytes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		tag      string
		val, ser BytesMode
		wantErr  string
	}{
		{tag: `val_json_bytes:"base64"`, val: BytesBase64},
		{tag: `ser_json_bytes:"base64"`, ser: BytesBase64},
		{tag: `val_json_bytes:"hex" ser_json_bytes:"base64"`, val: BytesHex, ser: BytesBase64},
		{tag: `val_json_bytes:"utf8" ser_json_bytes:"utf8"`},
		{tag: `val_json_bytes:"base32"`, wantErr: "utf8, base64 or hex"},
		{tag: `ser_json_bytes:""`, wantErr: "ser_json_bytes"},
		{tag: `val_json_byte:"base64"`, wantErr: "val_json_bytes"},
	}
	for _, tc := range tests {
		mc, err := ParseModelConfig(tc.tag)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("ParseModelConfig(%q) error = %v, want containing %q", tc.tag, err, tc.wantErr)
			}
			continue
		}
		if err != nil || mc.ValJSONBytes != tc.val || mc.SerJSONBytes != tc.ser {
			t.Errorf("ParseModelConfig(%q) = %+v, %v; want val %v ser %v", tc.tag, mc, err, tc.val, tc.ser)
		}
	}
}

func TestModelConfigBytesMergeOverride(t *testing.T) {
	t.Parallel()
	a, _ := ParseModelConfig(`val_json_bytes:"base64"`)
	b, _ := ParseModelConfig(`ser_json_bytes:"hex"`)
	if err := a.merge(b); err != nil || a.ValJSONBytes != BytesBase64 || a.SerJSONBytes != BytesHex {
		t.Errorf("merge = %+v, %v", a, err)
	}
	c, _ := ParseModelConfig(`val_json_bytes:"hex"`)
	if err := a.merge(c); err == nil || !strings.Contains(err.Error(), "val_json_bytes") {
		t.Errorf("merging a second val_json_bytes: %v", err)
	}
	d, _ := ParseModelConfig(`val_json_bytes:"utf8"`)
	o := a.override(d)
	if o.ValJSONBytes != BytesUTF8 || o.SerJSONBytes != BytesHex {
		t.Errorf("override = %+v", o)
	}
}

func TestBytesModeNames(t *testing.T) {
	t.Parallel()
	for _, m := range []BytesMode{BytesUTF8, BytesBase64, BytesHex} {
		got, ok := ParseBytesMode(m.String())
		if !ok || got != m {
			t.Errorf("ParseBytesMode(%q) = %v, %v", m.String(), got, ok)
		}
	}
}
