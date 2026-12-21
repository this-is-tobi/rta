package activity

import (
	"os"
	"path/filepath"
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
	old, fresh := filepath.Join(states, "claude-old.json"), filepath.Join(states, "claude-fresh.json")
	for path, mtime := range map[string]time.Time{old: now.Add(-50 * time.Hour), fresh: now.Add(-time.Hour)} {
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
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("a state older than the record keeps is still there: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a state of an open session went: %v", err)
	}
}
