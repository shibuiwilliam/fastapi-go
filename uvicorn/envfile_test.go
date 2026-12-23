package uvicorn

import (
	"path/filepath"
	"reflect"
	"testing"
)

// The expectations follow python-dotenv's load_dotenv(override=False), which is
// what uvicorn's --env-file calls.
func TestLoadEnvFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		env  map[string]string // existing environment
		want map[string]string // environment afterwards
	}{
		{"plain", "A=1\nB=two\n", nil, map[string]string{"A": "1", "B": "two"}},
		{"no trailing newline", "A=1", nil, map[string]string{"A": "1"}},
		{"crlf", "A=1\r\nB=2\r\n", nil, map[string]string{"A": "1", "B": "2"}},
		{"comments and blank lines", "# c\n\nA=1 # inline\n  # indented\nB=#notcomment\n", nil, map[string]string{"A": "1", "B": "#notcomment"}},
		{"export", "export A=1\nexport   B=2\n", nil, map[string]string{"A": "1", "B": "2"}},
		{"spaces around =", "A = 1\nB=  two words  \n", nil, map[string]string{"A": "1", "B": "two words"}},
		{"double quotes", "A=\"hello world\"\nB=\"a # b\"\nC=\"x\\ny\\\"z\"\n", nil, map[string]string{"A": "hello world", "B": "a # b", "C": "x\ny\"z"}},
		{"single quotes are literal", "A='a\\nb'\nB='it\\'s'\n", nil, map[string]string{"A": `a\nb`, "B": "it's"}},
		{"quoted then comment", "A=\"v\" # c\nB='w'#c\n", nil, map[string]string{"A": "v", "B": "w"}},
		{"multiline quoted", "A=\"l1\nl2\"\nB=3\n", nil, map[string]string{"A": "l1\nl2", "B": "3"}},
		{"empty value", "A=\nB=\"\"\n", nil, map[string]string{"A": "", "B": ""}},
		{"key without value is not set", "A\nB=1\n", nil, map[string]string{"B": "1"}},
		{"existing environment wins", "A=file\nB=file\n", map[string]string{"A": "env"}, map[string]string{"A": "env", "B": "file"}},
		{"expansion from the environment", "A=${HOME_X}/bin\n", map[string]string{"HOME_X": "/h"}, map[string]string{"HOME_X": "/h", "A": "/h/bin"}},
		{"expansion from earlier lines", "A=1\nB=${A}2\n", nil, map[string]string{"A": "1", "B": "12"}},
		{"expansion default", "A=${NOPE:-dflt}\nB=${NOPE}x\n", nil, map[string]string{"A": "dflt", "B": "x"}},
		{"expansion in single quotes too", "A='${B:-x}'\n", nil, map[string]string{"A": "x"}},
		{"garbage lines are skipped", "=nokey\nA=1\n!!\nB=2\n", nil, map[string]string{"A": "1", "B": "2"}},
		{"later duplicate wins within the file", "A=1\nA=2\n", nil, map[string]string{"A": "2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), ".env")
			writeFile(t, path, tt.file)
			env := map[string]string{}
			for k, v := range tt.env {
				env[k] = v
			}
			loaded, err := loadEnvFile(path, mapEnv(env))
			if err != nil || !loaded {
				t.Fatalf("loaded = %v, err = %v", loaded, err)
			}
			if !reflect.DeepEqual(env, tt.want) {
				t.Errorf("env = %q, want %q", env, tt.want)
			}
		})
	}
	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		loaded, err := loadEnvFile(filepath.Join(t.TempDir(), "none"), noEnv())
		if loaded || err != nil {
			t.Errorf("loaded = %v, err = %v", loaded, err)
		}
	})
}

func FuzzParseEnvFile(f *testing.F) {
	for _, s := range []string{"A=1\n", "export A='x'\n", "A=\"unterminated", "A=${B:-${C}}", "'A'=1", "A=\\", "\x00=\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		env := map[string]string{}
		applyEnvFile(s, mapEnv(env)) // must not panic or loop forever
	})
}
