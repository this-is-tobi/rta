package plugindist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
)

// stored puts one version of a plugin in the store the way place does,
// without an install: a directory named by digest holding the binary.
func stored(t *testing.T, name, digest, content string) string {
	t.Helper()
	dir := filepath.Join(StoreDir(), name, digest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, pluginhost.BinaryName(name))
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// current points bin/ at one stored version, the relative link place writes.
func current(t *testing.T, name, digest string) {
	t.Helper()
	if err := os.MkdirAll(BinDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join("..", "store", name, digest, pluginhost.BinaryName(name))
	if err := os.Symlink(target, filepath.Join(BinDir(), pluginhost.BinaryName(name))); err != nil {
		t.Fatal(err)
	}
}

// An upgrade keeps the previous artifact and nothing ever took the older
// ones out. Pruning keeps what runs — the version bin/ points at, which is
// the one rta.lock records — and withdraws trust from the rest, the way
// remove does; the preview touches nothing.
func TestPruneKeepsWhatRunsAndWithdrawsTrustFromTheRest(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", "")
	older, old, cur := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	for _, d := range []string{older, old, cur} {
		path := stored(t, "hello", d, "version "+d[:1])
		if verr := plugintrust.Add(d, "hello", path); verr != nil {
			t.Fatal(verr)
		}
	}
	current(t, "hello", cur)
	if verr := recordInstall(LockEntry{Name: "hello", Digest: cur}, nil); verr != nil {
		t.Fatal(verr)
	}

	preview, verr := PreviewPrune()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(preview) != 1 || preview[0].Name != "hello" ||
		strings.Join(preview[0].Removed, " ") != older+" "+old ||
		strings.Join(preview[0].Kept, " ") != cur || preview[0].Bytes == 0 {
		t.Fatalf("preview = %+v, want the two older versions named and the current one kept", preview)
	}
	if got := StoredDigests("hello"); len(got) != 3 {
		t.Fatalf("the preview removed something: %v", got)
	}
	if !plugintrust.Load().Trusts(old) {
		t.Fatal("the preview withdrew trust")
	}

	pruned, verr := Prune()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(pruned) != 1 || strings.Join(pruned[0].Removed, " ") != older+" "+old {
		t.Fatalf("pruned = %+v", pruned)
	}
	if got := StoredDigests("hello"); strings.Join(got, " ") != cur {
		t.Errorf("store holds %v, want the current version alone", got)
	}
	set := plugintrust.Load()
	if set.Trusts(older) || set.Trusts(old) {
		t.Error("trust was left standing for bytes that are gone")
	}
	if !set.Trusts(cur) {
		t.Error("trust was withdrawn from the version that runs")
	}
	if l, ok := LockedFor("hello"); !ok || l.Digest != cur {
		t.Errorf("lock = %+v, want the current version still recorded", l)
	}

	again, verr := Prune()
	if verr != nil || len(again) != 0 {
		t.Errorf("a second prune found %+v, want nothing", again)
	}
}

// The copies plugins on $PATH are run from count as space a prune gives back,
// once nobody has started one in a day; the preview touches nothing.
func TestPruneCopiesTakesWhatNobodyStartedInADay(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	then := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"old", "older", "fresh"} {
		dir := filepath.Join(pluginhost.ManagedRun(), name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rta-plugin-hello"), []byte("ten bytes."), 0o700); err != nil {
			t.Fatal(err)
		}
		if name != "fresh" {
			if err := os.Chtimes(dir, then, then); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, dryRun := range []bool{true, false} {
		if n, size := PruneCopies(dryRun); n != 2 || size != 20 {
			t.Fatalf("PruneCopies(%v) = %d copies, %d bytes; want 2 and 20", dryRun, n, size)
		}
	}
	if n, size := PruneCopies(false); n != 0 || size != 0 {
		t.Errorf("a second prune took %d copies, %d bytes", n, size)
	}
	if entries, err := os.ReadDir(pluginhost.ManagedRun()); err != nil || len(entries) != 1 {
		t.Errorf("left %v, %v; want the fresh copy", entries, err)
	}
}

// A stored copy whose digest the system root trusts too, after the
// operator's own approval of it was withdrawn: remove and prune refused it
// for being trusted by a record rta does not write, and the copy could not
// be deleted at all. The system root's trust is not theirs to take, and not
// a reason to keep a file in the store.
func TestAStoredCopyTheSystemRootAlsoTrustsCanStillGo(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	system := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", system)
	shared, old, cur := strings.Repeat("e", 64), strings.Repeat("f", 64), strings.Repeat("0", 64)
	record := `{"trusted":[{"digest":"` + shared + `","names":["hello"]},{"digest":"` + old + `","names":["lab"]}]}`
	if err := os.WriteFile(filepath.Join(system, "trusted.json"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}

	path := stored(t, "hello", shared, "shared")
	current(t, "hello", shared)
	if verr := plugintrust.Add(shared, "hello", path); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := plugintrust.Remove("hello"); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Remove("hello"); verr != nil {
		t.Fatalf("remove refused a copy the system root trusts: %v", verr)
	}
	if got := StoredDigests("hello"); len(got) != 0 {
		t.Errorf("store still holds %v", got)
	}

	stored(t, "lab", old, "old")
	current(t, "lab", cur)
	if verr := plugintrust.Add(cur, "lab", stored(t, "lab", cur, "cur")); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Prune(); verr != nil {
		t.Fatalf("prune refused a version the system root trusts: %v", verr)
	}
	if got := StoredDigests("lab"); strings.Join(got, " ") != cur {
		t.Errorf("store holds %v, want the current version alone", got)
	}
	if !plugintrust.Load().Trusts(shared) || !plugintrust.Load().Trusts(old) {
		t.Error("the system root's trust was taken with the copies")
	}
}

// A plugin whose store names no current version — no bin/ link and no lock
// record — is left as it is and said so, because nothing here may guess
// which copy somebody runs.
func TestPruneLeavesAPluginWithNoCurrentVersionAlone(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", "")
	d := strings.Repeat("d", 64)
	stored(t, "orphan", d, "version")

	pruned, verr := Prune()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(pruned) != 1 || !pruned[0].Unclear || len(pruned[0].Removed) != 0 {
		t.Fatalf("pruned = %+v, want the plugin reported as unclear and untouched", pruned)
	}
	if got := StoredDigests("orphan"); strings.Join(got, " ") != d {
		t.Errorf("store holds %v, want the one version still there", got)
	}
}
