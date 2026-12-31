package plugindist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/session"
)

// builtOver puts builds of hello in the store, approved and oldest first, with
// the last of them current and recorded, and answers their digests.
func builtOver(t *testing.T, letters string) []string {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_SYSTEM_DIR", "")
	var digests []string
	for _, l := range strings.Split(letters, "") {
		d := strings.Repeat(l, 64)
		if verr := plugintrust.Add(d, "hello", stored(t, "hello", d, "ten bytes.")); verr != nil {
			t.Fatal(verr)
		}
		digests = append(digests, d)
	}
	last := digests[len(digests)-1]
	current(t, "hello", last)
	if verr := recordInstall(LockEntry{Name: "hello", Digest: last}, nil); verr != nil {
		t.Fatal(verr)
	}
	return digests
}

func wantStored(t *testing.T, digests ...string) {
	t.Helper()
	if got := StoredDigests("hello"); strings.Join(got, " ") != strings.Join(digests, " ") {
		t.Errorf("the store holds %v, want %v", got, digests)
	}
	trust := plugintrust.Load()
	for _, d := range digests {
		if !trust.Trusts(d) {
			t.Errorf("%s stays in the store and lost its approval", d[:12])
		}
	}
}

// What an upgrade leaves is the build it moved to and the one it moved off, which
// is where a move back lands. The approval of each older one goes with its bytes.
func TestAnUpgradeTakesOutTheBuildsBeforeTheOneItReplaces(t *testing.T) {
	d := builtOver(t, "abcd")

	preview := clearOlder("hello", true, d[3], d[2])
	if strings.Join(preview.Removed, " ") != d[0]+" "+d[1] || preview.Bytes != 20 || preview.Problem != nil {
		t.Fatalf("preview = %+v, want the two oldest and their 20 bytes", preview)
	}
	wantStored(t, d...)

	got := clearOlder("hello", false, d[3], d[2])
	if strings.Join(got.Removed, " ") != d[0]+" "+d[1] || got.Bytes != 20 || len(got.InUse) != 0 || got.Problem != nil {
		t.Fatalf("cleared = %+v, want the two oldest and their 20 bytes", got)
	}
	wantStored(t, d[2], d[3])
	if trust := plugintrust.Load(); trust.Trusts(d[0]) || trust.Trusts(d[1]) {
		t.Error("the approval of a build that is gone was left standing")
	}
}

// What bin/ points at and what rta.lock records stay whatever the upgrade says it
// moved between: another rta may have moved the plugin on since.
func TestWhatRunsIsNeverTakenOutByAnUpgrade(t *testing.T) {
	d := builtOver(t, "abcd")
	if verr := recordInstall(LockEntry{Name: "hello", Digest: d[2]}, nil); verr != nil {
		t.Fatal(verr)
	}
	if got := clearOlder("hello", false, d[0], d[1]); len(got.Removed) != 0 || got.Problem != nil {
		t.Fatalf("cleared = %+v, want nothing: one is linked and one is recorded", got)
	}
	wantStored(t, d...)
}

// An rta that has opened a build needs its file for as long as it runs: to start
// the plugin again, and on macOS for every certificate the plugin verifies. This
// process is that rta, and it opened the build without a call to it.
func TestABuildAnOpenRtaHasOpenedStays(t *testing.T) {
	testData(t)
	attach(t, helloManifest(t, hello(t), ""))
	rep, verr := Install(context.Background(), "hello")
	if verr != nil {
		t.Fatal(verr)
	}
	if _, verr := describeStored(context.Background(), "hello", rep.Digest, false); verr != nil {
		t.Fatal(verr)
	}
	newer := strings.Repeat("e", 64)
	replaceWith(t, newer)

	got := clearOlder("hello", false, newer)
	if len(got.Removed) != 0 || strings.Join(got.InUse, " ") != rep.Digest {
		t.Fatalf("cleared = %+v, want the open build left and named", got)
	}
	pruned, verr := Prune()
	if verr != nil || len(pruned) != 1 || strings.Join(pruned[0].InUse, " ") != rep.Digest || len(pruned[0].Removed) != 0 {
		t.Fatalf("pruned = %+v, %v; want the open build left and named", pruned, verr)
	}
	if _, err := os.Stat(rep.Path); err != nil {
		t.Errorf("the open build is gone: %v", err)
	}
	if !plugintrust.Load().Trusts(rep.Digest) {
		t.Error("the open build lost its approval")
	}
}

// A server from before builds were held says which ones it started with in its
// record, and only while it is open.
func TestABuildAnOpenServerStartedWithStays(t *testing.T) {
	d := builtOver(t, "abc")
	server := session.Record{ID: "0123abcd", Since: time.Now(), Plugins: map[string]string{"hello": d[0], "other": d[1]}}
	if err := session.Start(server); err != nil {
		t.Fatal(err)
	}
	got := clearOlder("hello", false, d[2])
	if strings.Join(got.InUse, " ") != d[0] || strings.Join(got.Removed, " ") != d[1] {
		t.Fatalf("cleared = %+v, want the server's build left and the other gone", got)
	}
	wantStored(t, d[0], d[2])

	// The machine slept, and woke a moment ago: no server has beaten since.
	night := time.Now().Add(-10 * time.Hour)
	if err := os.Chtimes(filepath.Join(session.Dir(), server.ID+".json"), night, night); err != nil {
		t.Fatal(err)
	}
	if got := clearOlder("hello", false, d[2]); strings.Join(got.InUse, " ") != d[0] {
		t.Fatalf("cleared = %+v, want the build left to a server that may be waking", got)
	}
	// One that holds its builds itself has let go of them by ending, however it
	// ended, and what it left behind says nothing.
	server.Holds = true
	if err := session.Start(server); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(session.Dir(), server.ID+".json"), night, night); err != nil {
		t.Fatal(err)
	}
	if got := clearOlder("hello", false, d[2]); strings.Join(got.Removed, " ") != d[0] {
		t.Fatalf("cleared = %+v, want the build of the server that was killed", got)
	}
}

// The same bytes in a file of the operator's own, approved there, keep that
// approval, as long as the file has them: a later build under its name is another
// artifact, and an approval of bytes that nobody has is for nothing.
func TestAnApprovalOfAFileOutsideTheStoreStays(t *testing.T) {
	const content = "ten bytes."
	sum := sha256.Sum256([]byte(content))
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct {
		name, holds string
		stays       bool
	}{{"the file is there", content, true}, {"it is a later build", "a later build", false}, {"it is gone", "", false},
		{"it is the store's own", content, false}, {"it is a link to the store's own", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			d := builtOver(t, "bc")
			own := stored(t, "hello", digest, content)
			if tc.name != "it is the store's own" {
				own = filepath.Join(t.TempDir(), pluginhost.BinaryName("hello"))
			}
			if tc.holds != "" {
				if err := os.WriteFile(own, []byte(tc.holds), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "it is a link to the store's own" {
				if err := os.Symlink(stored(t, "hello", digest, content), own); err != nil {
					t.Fatal(err)
				}
			}
			if verr := plugintrust.Add(digest, "hello", own); verr != nil {
				t.Fatal(verr)
			}
			got := clearOlder("hello", false, d[1], d[0])
			if strings.Join(got.Removed, " ") != digest || (len(got.Approved) == 1) != tc.stays {
				t.Fatalf("cleared = %+v, want the oldest, its approval staying = %v", got, tc.stays)
			}
			if trusts := plugintrust.Load().Trusts(digest); trusts != tc.stays {
				t.Errorf("trusted after = %v, want %v", trusts, tc.stays)
			}
		})
	}
}

// A plugin of the operator's own on $PATH goes on loading when the same bytes are
// installed from an index, and taken out of the store some upgrades later.
func TestAnInstallDoesNotTakeAnApprovalFromTheFileItWasGivenFor(t *testing.T) {
	testData(t)
	t.Setenv("RTA_SYSTEM_DIR", "")
	raw, err := os.ReadFile(hello(t))
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(t.TempDir(), pluginhost.BinaryName("hello"))
	if err := os.WriteFile(own, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	if verr := plugintrust.Add(sha256Of(t, own), "hello", own); verr != nil {
		t.Fatal(verr)
	}
	attach(t, helloManifest(t, hello(t), ""))
	rep, verr := Install(context.Background(), "hello")
	if verr != nil {
		t.Fatal(verr)
	}
	newer := strings.Repeat("e", 64)
	replaceWith(t, newer)
	if got := clearOlder("hello", false, newer); strings.Join(got.Removed, " ") != rep.Digest {
		t.Fatalf("cleared = %+v, want the build that was installed", got)
	}
	if !plugintrust.Load().Trusts(rep.Digest) {
		t.Errorf("%s is there with the bytes that were approved, and is not trusted", own)
	}
}

// What the system root approved is the root's to say, and no file of the
// operator's own: the approval an install gives is recorded with the store's path.
func TestAnInstallRecordsItsOwnPathBesideTheSystemRoot(t *testing.T) {
	testData(t)
	root := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", root)
	theirs := filepath.Join(root, pluginhost.BinaryName("hello"))
	if err := os.WriteFile(theirs, []byte("ten bytes."), 0o755); err != nil {
		t.Fatal(err)
	}
	digest := sha256Of(t, theirs)
	if err := os.WriteFile(filepath.Join(root, "trusted.json"),
		[]byte(`{"trusted":[{"digest":"`+digest+`","names":["hello"],"path":"`+theirs+`","at":"2026-01-01T00:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := approvedPath(digest, storedPath("hello", digest)), storedPath("hello", digest); got != want {
		t.Errorf("recorded with %s, want %s", got, want)
	}
}

// replaceWith makes another build of hello the current and recorded one.
func replaceWith(t *testing.T, digest string) {
	t.Helper()
	stored(t, "hello", digest, "newer")
	if err := os.Remove(filepath.Join(BinDir(), pluginhost.BinaryName("hello"))); err != nil {
		t.Fatal(err)
	}
	current(t, "hello", digest)
	if verr := recordInstall(LockEntry{Name: "hello", Digest: digest}, nil); verr != nil {
		t.Fatal(verr)
	}
}

// The system root has the same build, and the access the operator gave it stands
// in their entry for it: the plugin goes on running from the root, and with it.
func TestAccessGivenToABuildTheSystemRootHasStays(t *testing.T) {
	d := builtOver(t, "abc")
	root := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", root)
	if err := os.WriteFile(filepath.Join(root, "trusted.json"),
		[]byte(`{"trusted":[{"digest":"`+d[0]+`","names":["hello"],"path":"/opt/rta-plugin-hello","at":"2026-01-01T00:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if verr := plugintrust.Allow(d[0], []string{"kubeconfig"}); verr != nil {
		t.Fatal(verr)
	}
	got := clearOlder("hello", false, d[2], d[1])
	if strings.Join(got.Removed, " ") != d[0] || strings.Join(got.Approved, " ") != d[0] {
		t.Fatalf("cleared = %+v, want the oldest, its approval staying", got)
	}
	if len(plugintrust.Load().Allowed(d[0])) != 1 {
		t.Error("the access given to the build that the system root has is gone")
	}
}

// What is in the store and is not a build of rta's stays, and nothing is found
// through a link in the place of a plugin's directory: each name that went took
// the approval of that name with it, and a name can be another plugin's.
func TestOnlyWhatRtaPlacedIsTakenOut(t *testing.T) {
	d := builtOver(t, "abc")
	other := strings.Repeat("9", 64)
	if verr := plugintrust.Add(other, "vault", "/usr/local/bin/rta-plugin-vault"); verr != nil {
		t.Fatal(verr)
	}
	theirs := filepath.Join(StoreDir(), "hello", "vault")
	if err := os.Mkdir(theirs, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := clearOlder("hello", false, d[2], d[1]); strings.Join(got.Removed, " ") != d[0] {
		t.Errorf("cleared = %+v, want the oldest build alone", got)
	}
	if _, err := os.Stat(theirs); err != nil || !plugintrust.Load().Trusts(other) {
		t.Errorf("a directory that is no build went, or the approval of the plugin it is named after: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "documents")
	if err := os.Rename(filepath.Join(StoreDir(), "hello"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(StoreDir(), "hello")); err != nil {
		t.Fatal(err)
	}
	if got := clearOlder("hello", false, d[2]); len(got.Removed) != 0 {
		t.Errorf("cleared = %+v through a link", got)
	}
	if _, err := os.Stat(filepath.Join(outside, d[1])); err != nil {
		t.Errorf("what the link leads to was removed: %v", err)
	}
}

// An rta that looked a plugin up a moment before an upgrade and a prune took that
// build out is told so. Its declaration is in the cache, and the plugin was on
// offer until the first call to it failed.
func TestABuildThatWentSinceItWasLookedUpIsNotOpened(t *testing.T) {
	testData(t)
	attach(t, helloManifest(t, hello(t), ""))
	rep, verr := Install(context.Background(), "hello")
	if verr != nil {
		t.Fatal(verr)
	}
	id, err := pluginhost.Identify(rep.Path)
	if err != nil {
		t.Fatal(err)
	}
	replaceWith(t, strings.Repeat("e", 64))
	if _, verr := Prune(); verr != nil {
		t.Fatal(verr)
	}
	if _, err := os.Stat(rep.Path); !os.IsNotExist(err) {
		t.Fatalf("the build is still there: %v", err)
	}
	h := pluginhost.New()
	defer h.CloseAll()
	if _, err := h.OpenIdentified(context.Background(), id); err == nil || !strings.Contains(err.Error(), "was removed while") {
		t.Errorf("open = %v, want that the build was removed", err)
	}
}

// Between an install placing a build and linking it, nothing names that build. A
// prune or an upgrade that looked then took it out from under the install, so
// each removes under the lock the install holds.
func TestNoBuildIsTakenOutWhileAnotherMayLand(t *testing.T) {
	for name, clear := range map[string]func(){
		"an upgrade": func() { clearOlder("hello", false) },
		"a prune":    func() { _, _ = Prune() },
	} {
		t.Run(name, func(t *testing.T) {
			builtOver(t, "ab")
			held := heldAtEachRemoval(t)
			clear()
			if len(*held) != 1 || (*held)[0] == "" {
				t.Errorf("the lock at each removal = %q, want it held at one", *held)
			}
		})
	}
}

// heldAtEachRemoval collects what the install lock's file says at each removal
// from the store: every holder writes a token of its own there.
func heldAtEachRemoval(t *testing.T) *[]string {
	t.Helper()
	original := removeAll
	t.Cleanup(func() { removeAll = original })
	var held []string
	removeAll = func(path string) error {
		token, _ := os.ReadFile(LockPath() + ".lock")
		held = append(held, string(token))
		return original(path)
	}
	return &held
}

// A prune of a store with hundreds of builds takes longer than an install waits
// for the lock, so it lets go of it between one plugin and the next.
func TestAPruneLetsAnInstallInBetweenPlugins(t *testing.T) {
	builtOver(t, "ab")
	stored(t, "other", strings.Repeat("a", 64), "old")
	stored(t, "other", strings.Repeat("b", 64), "current")
	current(t, "other", strings.Repeat("b", 64))
	held := heldAtEachRemoval(t)
	if _, verr := Prune(); verr != nil {
		t.Fatal(verr)
	}
	if len(*held) != 2 || (*held)[0] == "" || (*held)[1] == "" || (*held)[0] == (*held)[1] {
		t.Errorf("the lock at each removal = %q, want one of its own for each plugin", *held)
	}
}

// Nothing goes on the word of a record that cannot be read, in a preview or for
// real, and it is a line on the receipt: the upgrade had landed by then.
func TestNothingIsTakenOutWithARecordThatDoesNotRead(t *testing.T) {
	d := builtOver(t, "abc")
	if err := os.WriteFile(LockPath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		if got := clearOlder("hello", dryRun, d[2]); got.Problem == nil || len(got.Removed) != 0 {
			t.Errorf("clearOlder(dryRun %v) = %+v, want a problem and nothing gone", dryRun, got)
		}
	}
	wantStored(t, d...)
}

// A list of open servers that cannot be read is not a list with nobody on it.
func TestNothingIsTakenOutWhenTheOpenServersCannotBeRead(t *testing.T) {
	d := builtOver(t, "abc")
	if err := os.WriteFile(session.Dir(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := clearOlder("hello", false, d[2]); got.Problem == nil || got.Problem.Code != "plugin.prune.open" || len(got.Removed) != 0 {
		t.Errorf("cleared = %+v, want a refusal and nothing gone", got)
	}
	if pruned, verr := Prune(); verr == nil || verr.Code != "plugin.prune.open" {
		t.Errorf("pruned = %+v, %v; want a refusal", pruned, verr)
	}
	wantStored(t, d...)
}

// One build that cannot be removed does not hide the ones that were, nor keep them.
func TestOneBuildThatCannotGoKeepsNoOther(t *testing.T) {
	d := builtOver(t, "abcd")
	original := removeAll
	t.Cleanup(func() { removeAll = original })
	removeAll = func(path string) error {
		if path == filepath.Join(StoreDir(), "hello", d[1]) {
			return errors.New("not today")
		}
		return original(path)
	}
	got := clearOlder("hello", false, d[3])
	if strings.Join(got.Removed, " ") != d[0]+" "+d[2] || got.Bytes != 20 || got.Problem == nil || !strings.Contains(got.Problem.Message, "not today") {
		t.Errorf("cleared = %+v, want the others, their 20 bytes and why the second stayed", got)
	}
	removeAll = original
	if got := clearOlder("hello", false, d[3]); strings.Join(got.Removed, " ") != d[1] || got.Problem != nil {
		t.Errorf("cleared = %+v, want the one that stayed", got)
	}
}

// Nor does it keep the builds of the plugins after it, and what went is answered.
func TestAPruneGoesOnPastABuildThatCannotGo(t *testing.T) {
	d := builtOver(t, "ab")
	for _, name := range []string{"aaa", "zzz"} {
		stored(t, name, strings.Repeat("1", 64), "old")
		stored(t, name, strings.Repeat("2", 64), "current")
		current(t, name, strings.Repeat("2", 64))
	}
	original := removeAll
	t.Cleanup(func() { removeAll = original })
	removeAll = func(path string) error {
		if path == filepath.Join(StoreDir(), "hello", d[0]) {
			return errors.New("not today")
		}
		return original(path)
	}
	out, verr := Prune()
	if verr != nil || len(out) != 3 || len(out[0].Removed) != 1 || out[1].Problem == nil || len(out[1].Removed) != 0 || len(out[2].Removed) != 1 {
		t.Errorf("pruned = %+v, %v; want aaa and zzz pruned and why hello was not", out, verr)
	}
}

// What stops a prune half way is answered with what went before it: the approvals
// of those are gone, and no other line says so.
func TestAPruneThatStopsHalfWaySaysWhatWent(t *testing.T) {
	d := builtOver(t, "ab")
	stored(t, "aaa", strings.Repeat("1", 64), "old")
	stored(t, "aaa", strings.Repeat("2", 64), "current")
	current(t, "aaa", strings.Repeat("2", 64))
	original := removeAll
	t.Cleanup(func() { removeAll = original })
	removeAll = func(path string) error {
		if err := os.WriteFile(LockPath(), []byte("not a record"), 0o600); err != nil {
			t.Fatal(err)
		}
		return original(path)
	}
	if out, verr := Prune(); verr == nil || len(out) != 1 || out[0].Name != "aaa" || len(out[0].Removed) != 1 {
		t.Errorf("pruned = %+v, %v; want what went of aaa, and the refusal", out, verr)
	}
	wantStored(t, d...)
}

// A build whose approval could not be withdrawn stays: gone from the store, it
// would be approved for as long as nobody looked.
func TestABuildStaysWhereItsApprovalCannotBeWithdrawn(t *testing.T) {
	d := builtOver(t, "abc")
	if err := os.WriteFile(plugintrust.Path(), []byte("not a record"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := clearOlder("hello", false, d[2]); got.Problem == nil || len(got.Removed) != 0 {
		t.Errorf("cleared = %+v, want a refusal and nothing gone", got)
	}
	if left := StoredDigests("hello"); len(left) != 3 {
		t.Errorf("the store holds %v, want all three", left)
	}
}

// Every claim on a build is an open file, and a store can hold more builds of one
// plugin than a process may have open: none of them could go then, ever.
func TestBuildsAreClaimedAFewAtATime(t *testing.T) {
	d := builtOver(t, "f")
	for n := range atOnce + 8 {
		stored(t, "hello", fmt.Sprintf("%064x", n), "old")
	}
	original := removeAll
	t.Cleanup(func() { removeAll = original })
	unclaimed := -1
	removeAll = func(path string) error {
		if unclaimed < 0 {
			unclaimed = 0
			for n := range atOnce + 8 {
				release, free := pluginhost.ClaimStored(filepath.Join(StoreDir(), "hello", fmt.Sprintf("%064x", n)))
				release()
				if free {
					unclaimed++
				}
			}
		}
		return original(path)
	}
	if got := clearOlder("hello", false); len(got.Removed) != atOnce+8 || got.Problem != nil {
		t.Errorf("cleared %d, %v; want all %d", len(got.Removed), got.Problem, atOnce+8)
	}
	if unclaimed != 8 {
		t.Errorf("%d builds were not claimed at the first removal, want the 8 of the next round", unclaimed)
	}
	wantStored(t, d[0])
}

// The operator's own directory for the builds of one plugin, linked into the
// store, is not cleared, and `plugin rm` still finds what was approved there.
func TestRemoveWithdrawsWhatALinkedDirectoryHolds(t *testing.T) {
	d := builtOver(t, "ab")
	dir, outside := filepath.Join(StoreDir(), "hello"), filepath.Join(t.TempDir(), "builds")
	if err := os.Rename(dir, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	if _, verr := Remove("hello"); verr != nil {
		t.Fatal(verr)
	}
	if trust := plugintrust.Load(); trust.Trusts(d[0]) || trust.Trusts(d[1]) {
		t.Error("the plugin was removed and its builds are still approved")
	}
	if _, err := os.Stat(filepath.Join(outside, d[1])); err != nil {
		t.Errorf("what the link leads to was removed: %v", err)
	}
}

// An install that could not place its build takes back the approval it gave, where
// the system root has one of its own as well: that one can go, and this would stay.
// One that the operator gave before it is not its to take.
func TestAnInstallThatFailedLeavesNoApproval(t *testing.T) {
	testData(t)
	root := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", root)
	digest := sha256Of(t, hello(t))
	if err := os.WriteFile(filepath.Join(root, "trusted.json"),
		[]byte(`{"trusted":[{"digest":"`+digest+`","names":["hello"],"at":"2026-01-01T00:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	attach(t, helloManifest(t, hello(t), ""))
	original := symlink
	t.Cleanup(func() { symlink = original })
	symlink = func(string, string) error { return os.ErrPermission }
	if _, verr := Install(context.Background(), "hello"); verr == nil {
		t.Fatal("installed")
	}
	if !plugintrust.Load().Trusts(digest) {
		t.Fatal("the system root's own approval went")
	}
	t.Setenv("RTA_SYSTEM_DIR", "")
	if plugintrust.Load().Trusts(digest) {
		t.Error("an install that failed left an approval of the operator's")
	}

	if verr := plugintrust.Add(digest, "hello", ""); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Install(context.Background(), "hello"); verr == nil {
		t.Fatal("installed")
	}
	if !plugintrust.Load().Trusts(digest) {
		t.Error("an install that failed took back an approval from before it")
	}
}
