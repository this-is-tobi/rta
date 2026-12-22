package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppendLineStartsOnALineOfItsOwn(t *testing.T) {
	for name, tc := range map[string]struct{ before, after string }{
		"a file that is not there":         {"", "new\n"},
		"a file that ends in a newline":    {"one\n", "one\nnew\n"},
		"a last line cut short":            {"one\ntw", "one\ntw\nnew\n"},
		"a last line without its newline":  {"one", "one\nnew\n"},
		"a file that ends in a blank line": {"one\n\n", "one\n\nnew\n"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lines")
			if tc.before != "" {
				if err := os.WriteFile(path, []byte(tc.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := AppendLine(path, []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != tc.after {
				t.Errorf("the file holds %q (%v), want %q", got, err, tc.after)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("the file is %v (%v), want mode 0600", info.Mode(), err)
			}
		})
	}
}

func TestAppendLineLeavesTheLineItWasGivenAlone(t *testing.T) {
	backing := []byte("lineX")
	if err := AppendLine(filepath.Join(t.TempDir(), "lines"), backing[:4], 0o600); err != nil {
		t.Fatal(err)
	}
	if string(backing) != "lineX" {
		t.Errorf("the caller's bytes became %q", backing)
	}
}
