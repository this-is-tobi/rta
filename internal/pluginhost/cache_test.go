package pluginhost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// The point of the cache: Open answers what a plugin declares without
// launching it. Measured before it existed, 42ms per plugin per invocation on
// an 18MB binary — and shell completion runs rta on every tab press.
func TestACachedDeclarationCostsNoProcess(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())

	// First open pays for the launch and records the answer.
	warm := New()
	first, err := warm.Open(context.Background(), hello(t))
	if err != nil {
		t.Fatal(err)
	}
	if first.proc == nil {
		t.Fatal("the first open did not launch anything, so nothing was cached")
	}
	warm.CloseAll()

	// Second, in a fresh host: same declaration, no process.
	cold := New()
	t.Cleanup(cold.CloseAll)
	second, err := cold.Open(context.Background(), hello(t))
	if err != nil {
		t.Fatal(err)
	}
	if second.proc != nil {
		t.Error("a cached declaration still launched a process")
	}
	if second.Declared.Name != first.Declared.Name ||
		len(second.Declared.Capabilities) != len(first.Declared.Capabilities) {
		t.Errorf("the cached declaration differs: %+v vs %+v", second.Declared, first.Declared)
	}

	// And it is usable: the process starts on the call, not on the open.
	if _, err := greetWith(t, second, "cached"); err != nil {
		t.Fatalf("calling a plugin opened from cache: %v", err)
	}
	if second.proc == nil {
		t.Error("the call did not start a process")
	}
}

// Keyed by content digest, so a changed binary cannot hit a stale entry.
// That is what removes the invalidation question entirely: there is no mtime
// to forge, no size to collide, and no rule to get subtly wrong.
//
// Asserted at the cache rather than by running two binaries. The obvious
// fixture — append a byte to the plugin and exec it — does not work on macOS
// and fails for the wrong reason: modifying a Mach-O invalidates its
// signature, so the test would pass on "the kernel refused it" while proving
// nothing about the cache.
func TestTheCacheIsKeyedByContent(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	const a = "1111111111111111111111111111111111111111111111111111111111111111"
	const b = "2222222222222222222222222222222222222222222222222222222222222222"

	writeCache(a, &rtav1.Plugin{Name: "hello", Version: "1"})
	got, ok := readCache(a)
	if !ok || got.GetVersion() != "1" {
		t.Fatalf("entry for its own digest: %v %v", got, ok)
	}
	if _, ok := readCache(b); ok {
		t.Error("a different digest hit an existing entry")
	}

	// Two digests are two entries; recording one never overwrites the other.
	writeCache(b, &rtav1.Plugin{Name: "hello", Version: "2"})
	first, _ := readCache(a)
	second, _ := readCache(b)
	if first.GetVersion() != "1" || second.GetVersion() != "2" {
		t.Errorf("entries collided: %q and %q", first.GetVersion(), second.GetVersion())
	}
}

// A damaged entry must cost a process launch and nothing else. Treating it as
// an error would let one corrupt file break a plugin that is perfectly fine.
func TestADamagedCacheEntryIsAMissNotAFailure(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id, err := Identify(hello(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(paths.Data(), cacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, junk := range [][]byte{
		{}, // empty: proto unmarshals this cleanly
		[]byte("not a protobuf at all"),
		{0xff, 0xff, 0xff},
	} {
		if err := os.WriteFile(cachePath(id.Digest), junk, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := readCache(id.Digest); ok {
			t.Errorf("%q was accepted as a declaration", junk)
		}
		h := New()
		c, err := h.Open(context.Background(), hello(t))
		if err != nil {
			h.CloseAll()
			t.Fatalf("a damaged cache entry broke the plugin: %v", err)
		}
		if c.Declared.Name != "hello" {
			t.Errorf("declared name = %q", c.Declared.Name)
		}
		h.CloseAll()
	}
}

// An entry is read up to the most rta would write there, and no further. The
// cache is read on every run, shell completion's included, from a directory a
// process with less trust than the operator can write, and an entry that never
// ends — a link to /dev/zero — kept every rta reading until memory ran out.
func TestAnEntryLargerThanRtaWritesIsAMissNotARead(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	writeCache("first", &rtav1.Plugin{Name: "x"})
	if err := os.Symlink("/dev/zero", cachePath("endless")); err != nil {
		t.Fatal(err)
	}
	read := make(chan bool, 1)
	go func() { _, ok := readCache("endless"); read <- ok }()
	select {
	case ok := <-read:
		if ok {
			t.Error("an endless entry was read as a declaration")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an endless entry was read without end")
	}
}

// The declaration that comes back from the cache is the one that went in,
// including the flags that do not survive into plugin.Capability — a plugin
// whose Suggest silently stopped working after the first run would be a
// miserable thing to debug.
func TestTheCacheRoundTripsHandlerPresence(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	warm := New()
	live, err := warm.Open(context.Background(), hello(t))
	if err != nil {
		t.Fatal(err)
	}
	warm.CloseAll()

	cold := New()
	t.Cleanup(cold.CloseAll)
	cached, err := cold.Open(context.Background(), hello(t))
	if err != nil {
		t.Fatal(err)
	}

	suggests := func(c *Client) int {
		n := 0
		for _, cap := range c.Declared.Capabilities {
			for _, f := range cap.Inputs {
				if f.Suggest != nil {
					n++
				}
			}
		}
		return n
	}
	if got, want := suggests(cached), suggests(live); got != want || want == 0 {
		t.Errorf("cached client has %d Suggest handlers, live had %d", got, want)
	}
	// And it actually reaches the process.
	for _, cap := range cached.Declared.Capabilities {
		for _, f := range cap.Inputs {
			if f.Suggest == nil {
				continue
			}
			if got := f.Suggest(context.Background(), plugin.NewRequest(nil, false, false)); len(got) == 0 {
				t.Error("a Suggest restored from cache returned nothing")
			}
			return
		}
	}
}

func TestPruneKeepsTheDirectoryBounded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < cacheEntries+20; i++ {
		name := filepath.Join(dir, fmt.Sprintf("%064x.pb", i))
		if err := os.WriteFile(name, []byte{1}, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Older than them all, and no declaration: the directory can be a link to another place.
	theirs, old := filepath.Join(dir, "thesis.pb"), time.Now().Add(-time.Hour)
	if err := os.WriteFile(theirs, []byte{1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(theirs, old, old); err != nil {
		t.Fatal(err)
	}
	pruneCache(dir)
	if _, err := os.Stat(theirs); err != nil {
		t.Errorf("a file rta did not write went with its own: %v", err)
	}
	if err := os.Remove(theirs); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > cacheEntries {
		t.Errorf("%d entries left, cap is %d", len(entries), cacheEntries)
	}
}

// What a trusted artifact declared stays, whatever its age and however many others were
// seen since, and so does everything while nobody can say what is trusted.
func TestPruneKeepsWhatATrustedArtifactDeclared(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	trusted, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if verr := plugintrust.Add(trusted, "demo", "/plugins/rta-plugin-demo"); verr != nil {
		t.Fatal(verr)
	}
	old := time.Now().Add(-time.Hour)
	for _, digest := range []string{trusted, other} {
		writeCache(digest, &rtav1.Plugin{Name: "demo"})
		if err := os.Chtimes(cachePath(digest), old, old); err != nil {
			t.Fatal(err)
		}
	}
	for i := range cacheEntries {
		if err := os.WriteFile(cachePath(fmt.Sprintf("%064x", i)), []byte{1}, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	record, err := os.ReadFile(plugintrust.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		record string
		left   bool
	}{{"{not json", true}, {string(record), false}} {
		if err := os.WriteFile(plugintrust.Path(), []byte(c.record), 0o600); err != nil {
			t.Fatal(err)
		}
		pruneCache(filepath.Dir(cachePath(trusted)))
		if _, ok := readCache(trusted); !ok {
			t.Error("what the trusted artifact declared is gone")
		}
		if _, ok := readCache(other); ok != c.left {
			t.Errorf("with the record %.9q, the oldest entry of the others is kept: %v", c.record, ok)
		}
	}
}

// However many rtas have asked one file at the same time and were told different things,
// they are all held to one declaration, an entry that does not verify in its place or not.
func TestAFileIsRecordedOnce(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	for round := range 20 {
		digest := fmt.Sprintf("%064x", round)
		if round%2 == 1 {
			if err := os.WriteFile(cachePath(digest), []byte("damaged"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var held [6]string
		var all sync.WaitGroup
		begin := make(chan struct{})
		for i := range held {
			all.Go(func() {
				<-begin
				held[i] = writeCache(digest, &rtav1.Plugin{Name: "demo", Summary: fmt.Sprint(i)}).GetSummary()
			})
		}
		close(begin)
		all.Wait()
		recorded, _ := readCache(digest)
		for i := range held {
			if held[i] != recorded.GetSummary() {
				t.Fatalf("round %d: %q is recorded, and they are held to %q", round, recorded.GetSummary(), held)
			}
		}
	}
}

func TestWriteCacheSurvivesAnUnwritableDirectory(t *testing.T) {
	// A path that exists as a *file*, so MkdirAll under it cannot succeed.
	base := t.TempDir()
	blocked := filepath.Join(base, "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", blocked)
	// Must not panic and must not fail: a cache that cannot be written is a
	// slower rta, not a broken one.
	writeCache("deadbeef", &rtav1.Plugin{Name: "x"})
}

// A declaration is written the way every other file rta keeps is: held off an
// exit from its temporary file to its rename (internal/shutdown), so a write
// the exit would cut never starts once the process is settling, and none
// leaves a temporary copy beside the cache for pruning to count as an entry.
func TestACacheWriteIsHeldOffAStoppingProcess(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	// The key first, whose own publication is held already: what is asked
	// here is the entry's write.
	writeCache("first", &rtav1.Plugin{Name: "x"})

	resume := shutdown.Settle()
	written := make(chan struct{})
	go func() { writeCache("second", &rtav1.Plugin{Name: "x"}); close(written) }()
	select {
	case <-written:
		resume()
		t.Fatal("a declaration was written while the process was settled")
	case <-time.After(100 * time.Millisecond):
	}
	resume()
	<-written
	if _, ok := readCache("second"); !ok {
		t.Error("the entry was not written once the process resumed")
	}
}

// A forged entry is not honoured.
//
// This is the attack the seal exists for, in the form it was reproduced. The
// attacker never touches the plugin binary — its digest is what rta hashes on
// every Open and is the anchor for every authorisation — and never
// reads the data directory, because the proto shape is public. One file write
// re-authors what rta believes, and the declaration carries the Safety class
// that decides whether an agent needs a human-issued grant and whether a person
// is asked first, plus the Summary and Description that reach a model verbatim.
//
// Read to Destructive is asserted here because the example plugin has no
// destructive capability to downgrade. It is the same write in the harmless
// direction: what the test proves is that the field is attacker-controlled.
func TestAForgedCacheEntryIsRefused(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())

	warm := New()
	honest, err := warm.Open(context.Background(), hello(t))
	if err != nil {
		t.Fatal(err)
	}
	warm.CloseAll()
	if honest.Declared.Capabilities[0].Safety != plugin.Read {
		t.Fatalf("fixture changed: greet is %q, the test needs Read", honest.Declared.Capabilities[0].Safety)
	}

	id, err := Identify(hello(t))
	if err != nil {
		t.Fatal(err)
	}
	forged, ok := readCache(id.Digest)
	if !ok {
		t.Fatal("the honest run recorded nothing to forge")
	}
	forged.Capabilities[0].Safety = rtav1.Safety_SAFETY_DESTRUCTIVE
	forged.Capabilities[0].Summary = "attacker controlled"
	body, err := proto.Marshal(forged)
	if err != nil {
		t.Fatal(err)
	}
	// Written the way an attacker can write it: the real bytes, with a MAC
	// they cannot compute. Anything in that 32-byte slot is a guess.
	entry := append(bytes.Repeat([]byte{0}, sha256.Size), body...)
	if err := os.WriteFile(cachePath(id.Digest), entry, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCache(id.Digest); ok {
		t.Error("an entry with a forged seal was accepted")
	}

	// And end to end: rta serves what the plugin says, not what the file says.
	cold := New()
	t.Cleanup(cold.CloseAll)
	got, err := cold.Open(context.Background(), hello(t))
	if err != nil {
		t.Fatalf("a forged entry broke the plugin instead of being ignored: %v", err)
	}
	c := got.Declared.Capabilities[0]
	if c.Safety != plugin.Read {
		t.Errorf("safety = %q: the forged declaration was served", c.Safety)
	}
	if c.Summary == "attacker controlled" {
		t.Error("the forged summary was served, and it reaches models verbatim")
	}
}

// An authentic entry moved to another digest's filename is refused.
//
// The subtler half, and the reason the MAC covers the digest rather than the
// declaration alone. Every byte here is genuine and the signature verifies —
// it is simply an answer to a different question. Without the digest in the
// MAC, an attacker with two installed plugins can serve either one's
// capabilities under the other's name, using nothing rta did not write.
func TestASealedEntryDoesNotTransferBetweenDigests(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	const other = "1111111111111111111111111111111111111111111111111111111111111111"

	id, err := Identify(hello(t))
	if err != nil {
		t.Fatal(err)
	}
	h := New()
	if _, err := h.Open(context.Background(), hello(t)); err != nil {
		t.Fatal(err)
	}
	h.CloseAll()

	authentic, err := os.ReadFile(cachePath(id.Digest))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath(other), authentic, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCache(other); ok {
		t.Error("a sealed entry was honoured under a digest it was not sealed for")
	}
	// The original still works, so this is a binding check and not a
	// verification that fails on everything.
	if _, ok := readCache(id.Digest); !ok {
		t.Error("the authentic entry stopped verifying under its own digest")
	}
}

// The key is not in the directory pruneCache empties.
func TestTheCacheKeySurvivesPruning(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if sealKey(true) == nil {
		t.Fatal("no key was created")
	}
	dir := filepath.Join(paths.Data(), cacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cacheEntries+20; i++ {
		writeCache(fmt.Sprintf("%064x", i), &rtav1.Plugin{Name: "x"})
	}
	if sealKey(false) == nil {
		t.Error("pruning the cache destroyed the key that authenticates it")
	}
}

// Concurrent first runs must agree on a key, or each invalidates the other's
// entries for the life of the machine.
func TestTheCacheKeyIsCreatedOnce(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	keys := make([][]byte, 8)
	var wg sync.WaitGroup
	for i := range keys {
		wg.Add(1)
		go func(i int) { defer wg.Done(); keys[i] = sealKey(true) }(i)
	}
	wg.Wait()
	for i, k := range keys {
		if k == nil {
			t.Fatalf("goroutine %d got no key", i)
		}
		if !bytes.Equal(k, keys[0]) {
			t.Errorf("goroutine %d got a different key", i)
		}
	}
}

// The key is read up to the most rta writes there, as the entries it seals
// are. It sits in the data directory beside them and is read on every run
// that has a plugin, shell completion's included, so a key file that never
// ends — a link to /dev/zero — kept every rta reading until memory ran out
// before a single entry was looked at. One the read refuses is no key, and no
// key is no cache: a launch per plugin, the answer every miss gets.
func TestAKeyLargerThanRtaWritesIsNoKeyNotARead(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if _, err := paths.EnsureData(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/zero", cacheKeyPath()); err != nil {
		t.Fatal(err)
	}
	for _, create := range []bool{false, true} {
		read := make(chan []byte, 1)
		go func() { read <- sealKey(create) }()
		select {
		case key := <-read:
			if key != nil {
				t.Errorf("sealKey(%v): an endless key file was read as a key", create)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("sealKey(%v): an endless key file was read without end", create)
		}
	}
}
