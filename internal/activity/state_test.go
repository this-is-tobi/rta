package activity

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A session's state is kept as long as the session's own record, and no
// longer: past that there is nothing left it could be rebuilt from either.
func TestPruneRemovesStatesPastKeep(t *testing.T) {
	dir := t.TempDir()
	now := at(21, 12, 0)
	states := StateDir(dir)
	if err := os.MkdirAll(states, 0o700); err != nil {
		t.Fatal(err)
	}
	past := now.Add(-50 * time.Hour)
	fresh := filepath.Join(states, "claude-00112233445566aa.json")
	gone := []string{"claude-0011223344556677.json", "claude-0011223344556677.json.lock",
		"plan-copilot-0011223344556677.json", ".claude-0011223344556677.json-42.tmp"}
	// Whatever else is old in there, the folder being a link to somewhere, is not theirs.
	kept := []string{"claude-old.json", "thesis.txt"}
	files := map[string]time.Time{fresh: now.Add(-time.Hour)}
	for _, name := range slices.Concat(gone, kept) {
		files[filepath.Join(states, name)] = past
	}
	for path, mtime := range files {
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	if err := Prune(dir, Retention{Keep: 48 * time.Hour, MaxBytes: 1 << 30}, now); err != nil {
		t.Fatal(err)
	}
	for _, name := range gone {
		if _, err := os.Stat(filepath.Join(states, name)); !os.IsNotExist(err) {
			t.Errorf("%s, older than the record keeps, is still there: %v", name, err)
		}
	}
	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(states, name)); err != nil {
			t.Errorf("%s, which no hook wrote, went: %v", name, err)
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a state of an open session went: %v", err)
	}
}
