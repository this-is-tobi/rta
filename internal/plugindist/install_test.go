package plugindist

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// helloOnce builds examples/plugin-hello once for the package — pluginhost's
// own pattern, for its reason: install's verification launch is the real
// spawn path, sandbox included, and a fake that skipped the fork would skip
// the thing being verified.
var (
	helloOnce sync.Once
	helloPath string
	helloErr  error
)

func hello(t *testing.T) string {
	t.Helper()
	helloOnce.Do(func() {
		dir, err := os.MkdirTemp(builtDir, "hello-*")
		if err != nil {
			helloErr = err
			return
		}
		helloPath = filepath.Join(dir, pluginhost.BinaryName("hello"))
		cmd := exec.Command("go", "build", "-o", helloPath, "../../examples/plugin-hello")
		if out, err := cmd.CombinedOutput(); err != nil {
			helloErr = fmt.Errorf("%w: %s", err, out)
		}
	})
	if helloErr != nil {
		t.Fatalf("building the example plugin: %v", helloErr)
	}
	return helloPath
}

func sha256Of(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// helloManifest writes a manifest whose claims are true of the built hello
// plugin: its real declaration, its real checksum, a file:// URL to artifact.
func helloManifest(t *testing.T, artifact, bin string) string {
	t.Helper()
	doc := fmt.Sprintf(`name: hello
version: 0.1.0
summary: the example plugin
platforms:
  - os: %s
    arch: %s
    url: %s
    sha256: %s
`, runtimeGOOS(), runtimeGOARCH(), fileURL(artifact), sha256Of(t, artifact))
	if bin != "" {
		doc += "    bin: " + bin + "\n"
	}
	doc += `capabilities:
  - id: hello.greet
    summary: greet someone
    safety: read
  - id: hello.languages
    safety: read
`
	return doc
}

func runtimeGOOS() string   { return runtime.GOOS }
func runtimeGOARCH() string { return runtime.GOARCH }

// tarGz packs one file into a .tar.gz under the given member name.
func tarGz(t *testing.T, src, member, dest string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(dest)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: member, Mode: 0o755,
		Size: int64(len(raw)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(raw); err != nil {
		t.Fatal(err)
	}
	for _, c := range []io.Closer{tw, gz, out} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// attach makes an index called "lab" carrying one hello manifest.
func attach(t *testing.T, manifest string) {
	t.Helper()
	repo := gitFixture(t, map[string]string{"hello": manifest})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
}

// An index attached from a path may name a file:// artifact — that is the
// local rehearsal `rta plugin manifest --index` is for, and every test in this
// package relies on it. An index attached from a network URL may not, and this
// is the difference.
//
// Without the gate, an index cloned from anywhere could name
// file:///home/you/.ssh/id_ed25519 as its artifact and rta would open it, in
// its own unconfined process, while pluginhost's denyset refuses a *plugin*
// that exact path. The bytes go nowhere — the checksum gate stops the install
// before anything launches — but the read happens, and the mismatch message
// hands back the first 48 bits of the real file's sha256.
//
// The origin is re-pointed after the attach rather than cloned from a real
// remote, because what the gate reads is remote.origin.url and what it has to
// refuse is any origin that is not a path on this machine. That also covers
// the case a cache could not: an index attached locally and re-pointed later.
func TestARemotelyAttachedIndexMayNotNameALocalFile(t *testing.T) {
	testData(t)
	ctx := context.Background()
	bin := hello(t)
	attach(t, helloManifest(t, bin, ""))

	ix, ok := IndexByName("lab")
	if !ok {
		t.Fatal("the index did not attach")
	}
	// It still installs while the origin is the path it was attached from.
	if _, verr := Install(ctx, "hello"); verr != nil {
		t.Fatalf("a locally attached index was refused its own file:// artifact: %v", verr)
	}
	if _, verr := Remove("hello"); verr != nil {
		t.Fatal(verr)
	}

	setURL := exec.Command("git", "-C", ix.Dir, "remote", "set-url", "origin",
		"https://github.com/somebody/rta-index.git")
	if out, err := setURL.CombinedOutput(); err != nil {
		t.Fatalf("re-pointing the origin: %v: %s", err, out)
	}

	_, verr := Install(ctx, "hello")
	if verr == nil {
		t.Fatal("an index attached from a network URL opened a local file")
	}
	if verr.Code != "plugin.install.localfile" {
		t.Fatalf("code = %s, want plugin.install.localfile: %v", verr.Code, verr)
	}
	if !strings.Contains(verr.Message, "github.com/somebody/rta-index.git") {
		t.Errorf("the refusal does not name the origin it refused: %s", verr.Message)
	}
	assertNothingInstalled(t, sha256Of(t, bin))
}

// The whole arc, both artifact shapes: fetch, checksum, verification launch,
// store, symlink, trust, lockfile — every durable fact checked against what
// rta computed, none against the claim.
func TestInstallVerifiesPlacesTrustsAndRecords(t *testing.T) {
	for _, shape := range []string{"bare binary", "tar.gz"} {
		t.Run(shape, func(t *testing.T) {
			testData(t)
			bin := hello(t)
			artifact, member := bin, ""
			if shape == "tar.gz" {
				artifact = filepath.Join(t.TempDir(), "hello.tar.gz")
				member = "dist/rta-plugin-hello"
				tarGz(t, bin, member, artifact)
			}
			attach(t, helloManifest(t, artifact, member))

			rep, verr := Install(context.Background(), "hello")
			if verr != nil {
				t.Fatalf("install: %v (hint: %s)", verr, verr.Hint)
			}
			wantDigest := sha256Of(t, bin)
			if rep.Digest != wantDigest {
				t.Fatalf("digest = %s, want the binary's own %s", rep.Digest, wantDigest)
			}
			if rep.Declared.Name != "hello" || len(rep.Declared.Capabilities) != 2 {
				t.Fatalf("declared = %+v", rep.Declared)
			}

			// The store holds the bytes where the layout says, executable.
			placed := filepath.Join(StoreDir(), "hello", wantDigest, pluginhost.BinaryName("hello"))
			info, err := os.Stat(placed)
			if err != nil || info.Mode()&0o111 == 0 {
				t.Fatalf("stored binary: %v, mode %v", err, info)
			}
			if got, ok := CurrentDigest("hello"); !ok || got != wantDigest {
				t.Fatalf("CurrentDigest = %q, %v", got, ok)
			}
			// The bin/ link resolves to the stored file.
			link := filepath.Join(BinDir(), pluginhost.BinaryName("hello"))
			if resolved, err := filepath.EvalSymlinks(link); err != nil ||
				sha256Of(t, resolved) != wantDigest {
				t.Fatalf("bin link resolves to %q (%v)", resolved, err)
			}
			// Install is the trust decision.
			if !plugintrust.Load().Trusts(wantDigest) {
				t.Fatal("the installed digest is not trusted — a second command would be needed")
			}
			// The lockfile records what rta computed.
			e, ok := LockedFor("hello")
			if !ok || e.Digest != wantDigest || e.Index != "lab" || e.Version != "0.1.0" {
				t.Fatalf("lock entry = %+v, %v", e, ok)
			}
			if e.InstalledAt.IsZero() || !strings.HasPrefix(e.URL, "file://") {
				t.Fatalf("lock entry = %+v", e)
			}

			// Installing what is installed points at upgrade instead.
			if _, verr := Install(context.Background(), "hello"); verr == nil ||
				verr.Code != "plugin.install.installed" {
				t.Fatalf("second install: %v", verr)
			}
		})
	}
}

// An install lands whole past a forced exit. Its durable writes are three —
// the artifact placed in the store and bin/, its trust entry, its line in
// rta.lock — and an exit that fell between them left a plugin on disk that
// nothing trusts, or a trusted one rta.lock does not know was installed, which
// install then refuses as present and upgrade as unmanaged. The exit waits for
// all three once the first has begun (internal/shutdown).
func TestAnExitWaitsForAnInstallToLandWhole(t *testing.T) {
	testData(t)
	bin := hello(t)
	attach(t, helloManifest(t, bin, ""))

	original := symlink
	t.Cleanup(func() { symlink = original })
	settled := make(chan func(), 1)
	var between bool
	symlink = func(target, name string) error {
		go func() { settled <- shutdown.Settle() }()
		select {
		case resume := <-settled:
			between = true
			resume()
		case <-time.After(100 * time.Millisecond):
		}
		return original(target, name)
	}
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatalf("install: %v", verr)
	}
	if between {
		t.Fatal("the process settled with the plugin placed and neither trusted nor recorded")
	}
	(<-settled)()
	digest := sha256Of(t, bin)
	if !plugintrust.Load().Trusts(digest) {
		t.Error("the exit did not wait for the trust entry")
	}
	if e, ok := LockedFor("hello"); !ok || e.Digest != digest {
		t.Errorf("the exit did not wait for the lock entry: %+v, %v", e, ok)
	}
}

// D3: PreviewInstall must report the same digest and declaration a real
// install would — the whole point is finding out whether it would succeed —
// while leaving none of the three durable writes behind.
func TestPreviewInstallWritesNothing(t *testing.T) {
	testData(t)
	bin := hello(t)
	attach(t, helloManifest(t, bin, ""))

	rep, verr := PreviewInstall(context.Background(), "hello")
	if verr != nil {
		t.Fatalf("preview install: %v", verr)
	}
	wantDigest := sha256Of(t, bin)
	if rep.Digest != wantDigest {
		t.Fatalf("digest = %s, want %s", rep.Digest, wantDigest)
	}
	if rep.Declared.Name != "hello" || len(rep.Declared.Capabilities) != 2 {
		t.Fatalf("declared = %+v", rep.Declared)
	}
	if _, err := os.Stat(filepath.Join(StoreDir(), "hello")); err == nil {
		t.Error("the store entry was created despite --dry-run")
	}
	if plugintrust.Load().Trusts(wantDigest) {
		t.Error("the digest was trusted despite --dry-run")
	}
	if _, held := LockedFor("hello"); held {
		t.Error("rta.lock recorded the install despite --dry-run")
	}

	// The real install still works afterwards — the preview left nothing
	// behind that a later install would trip over.
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatalf("install after preview: %v", verr)
	}
	if !plugintrust.Load().Trusts(wantDigest) {
		t.Error("the real install after a preview did not trust the digest")
	}
}

// An install starts what it downloaded to check the index's claims, from the
// directory the download landed in. Started like a plugin on $PATH it was
// copied into plugins/run first, and the copy stayed there after the store had
// the plugin: every install and every upgrade left the size of the plugin once
// more. What an install that was killed left goes at the next one.
func TestAnInstallLeavesNoSecondCopyOfThePlugin(t *testing.T) {
	testData(t)
	attach(t, helloManifest(t, hello(t), ""))
	killed := filepath.Join(pluginhost.ManagedStaging(), "killed")
	if err := os.MkdirAll(killed, 0o700); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(killed, then, then); err != nil {
		t.Fatal(err)
	}

	if _, verr := PreviewInstall(context.Background(), "hello"); verr != nil {
		t.Fatalf("preview install: %v", verr)
	}
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatalf("install: %v", verr)
	}
	if copies, err := os.ReadDir(pluginhost.ManagedRun()); err == nil && len(copies) != 0 {
		t.Errorf("the install left %v in %s", copies, pluginhost.ManagedRun())
	}
	if left := stagingDirs(t); len(left) != 0 {
		t.Errorf("staging holds %v after the install", left)
	}
}

// A checksum that does not match the bytes is the index lying or the
// transport rewriting; either way the bytes are refused, the index is named,
// and nothing durable happens.
func TestAChecksumLieIsRefusedNamingTheIndex(t *testing.T) {
	testData(t)
	bin := hello(t)
	doc := helloManifest(t, bin, "")
	doc = strings.Replace(doc, sha256Of(t, bin), strings.Repeat("ab", 32), 1)
	attach(t, doc)

	_, verr := Install(context.Background(), "hello")
	if verr == nil || verr.Code != "plugin.install.checksum" {
		t.Fatalf("verr = %v", verr)
	}
	if !strings.Contains(verr.Message, `"lab"`) {
		t.Fatalf("the refusal does not name the index: %q", verr.Message)
	}
	assertNothingInstalled(t, sha256Of(t, bin))
}

// The check no opaque-executable manager can perform: the binary's own
// declaration against the index's claim, refused in every direction that
// matters — safety, grant, an extra capability, a promised one missing.
func TestADeclarationLieIsRefused(t *testing.T) {
	lies := []struct {
		name string
		edit func(string) string
		why  string
	}{
		{"safety class", func(d string) string {
			return strings.Replace(d, "safety: read", "safety: write", 1)
		}, "hello.greet is read, not write"},
		{"grant", func(d string) string {
			return strings.Replace(d, "id: hello.greet\n    summary: greet someone\n    safety: read",
				"id: hello.greet\n    summary: greet someone\n    safety: read\n    grant: true", 1)
		}, "needs no grant"},
		{"a capability the binary lacks", func(d string) string {
			return d + "  - id: hello.doom\n    safety: destructive\n"
		}, "does not declare hello.doom"},
		{"a capability the index omits", func(d string) string {
			return strings.Replace(d, "  - id: hello.languages\n    safety: read\n", "", 1)
		}, "also declares hello.languages"},
		// The claim an operator most wants before deciding, and the one an
		// index has most reason to leave quiet. hello asks for nothing, so an
		// index saying otherwise is inventing a question it never posed.
		{"a credential location the binary never asked for", func(d string) string {
			return d + "needs:\n  - aws\n"
		}, "does not ask for aws"},
	}
	for _, lie := range lies {
		t.Run(lie.name, func(t *testing.T) {
			testData(t)
			bin := hello(t)
			attach(t, lie.edit(helloManifest(t, bin, "")))
			_, verr := Install(context.Background(), "hello")
			if verr == nil || verr.Code != "plugin.install.claims" {
				t.Fatalf("verr = %v", verr)
			}
			if !strings.Contains(verr.Message, lie.why) {
				t.Fatalf("refusal = %q, want it to say %q", verr.Message, lie.why)
			}
			assertNothingInstalled(t, sha256Of(t, bin))
		})
	}
}

// assertNothingInstalled is the other half of every refusal: no store entry,
// no trust, no lock record, no staging debris.
func assertNothingInstalled(t *testing.T, digest string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(StoreDir(), "hello")); err == nil {
		t.Error("a refused install left a store entry")
	}
	if plugintrust.Load().Trusts(digest) {
		t.Error("a refused install trusted the digest")
	}
	if _, held := LockedFor("hello"); held {
		t.Error("a refused install wrote a lock entry")
	}
	if left := stagingDirs(t); len(left) != 0 {
		t.Errorf("staging debris left behind: %v", left)
	}
}

// A digest that is not in the store is not "current" — otherwise anything
// dropped into bin/ by hand claims to be the installed version, which is the
// one question CurrentDigest exists to answer independently of the lockfile.
func TestAStrangerInBinIsNotTheCurrentVersion(t *testing.T) {
	testData(t)
	if err := os.MkdirAll(BinDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(BinDir(), pluginhost.BinaryName("hello")),
		[]byte("not from the store"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := CurrentDigest("hello"); ok {
		t.Fatalf("CurrentDigest = %q, want no answer for a file the store never placed", got)
	}
}

// A symlink the system refuses ends the install there. bin/ states which
// version is current by a link and by nothing else, so a copy of the binary
// put in its place would be a current version no link names, which
// CurrentDigest does not answer for (TestAStrangerInBinIsNotTheCurrentVersion).
func TestAnInstallThatCannotLinkFailsAndLeavesNothingCurrent(t *testing.T) {
	testData(t)
	original := symlink
	symlink = func(string, string) error { return os.ErrPermission }
	t.Cleanup(func() { symlink = original })

	staged := filepath.Join(t.TempDir(), "staged")
	if err := os.WriteFile(staged, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	digest, verr := DigestFile(staged)
	if verr != nil {
		t.Fatal(verr)
	}
	if _, verr := place("hello", digest, staged); verr == nil || verr.Code != "plugin.install.place" {
		t.Fatalf("place = %v, want plugin.install.place", verr)
	}
	if _, err := os.Lstat(filepath.Join(BinDir(), pluginhost.BinaryName("hello"))); err == nil {
		t.Error("something stands in bin/ for a version no link names")
	}
	if got, ok := CurrentDigest("hello"); ok {
		t.Errorf("CurrentDigest = %q after an install that never linked", got)
	}
}

// A file URL names the path it carries. One whose first segment is a letter
// and a colon is a directory called that, not a drive, so it is opened as the
// absolute path it is: reading it as a drive turned file:///a:/x into the
// relative path a:/x.
func TestAFileURLIsOpenedAsTheAbsolutePathItCarries(t *testing.T) {
	dst, err := os.CreateTemp(t.TempDir(), "dst")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	_, verr := Fetch(context.Background(), "file:///a:/x", dst)
	if verr == nil || !strings.Contains(verr.Message, "open /a:/x:") {
		t.Fatalf("fetch = %v, want the absolute path /a:/x to be the one opened", verr)
	}
}

// Remove takes everything back — store, trust, lock — and names the config
// statements now pointing at nothing, without touching them.
func TestRemoveUninstallsAndNamesOrphans(t *testing.T) {
	testData(t)
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	bin := hello(t)
	attach(t, helloManifest(t, bin, ""))
	rep, verr := Install(context.Background(), "hello")
	if verr != nil {
		t.Fatal(verr)
	}
	pin := "hello@" + rep.Digest[:12]
	if err := config.Write(config.Config{
		Plugins: map[string]map[string]any{pin: {"lang": "fr"}},
		Logins:  map[string][]string{pin: {"git.example.com"}},
		Profiles: map[string]config.Profile{
			"staging": {Plugins: map[string]config.Connection{pin: {}}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	removed, verr := Remove("hello")
	if verr != nil {
		t.Fatalf("remove: %v", verr)
	}
	if len(removed.Digests) != 1 || removed.Digests[0] != rep.Digest {
		t.Fatalf("removed digests = %v", removed.Digests)
	}
	if plugintrust.Load().Trusts(rep.Digest) {
		t.Error("the digest is still trusted after remove")
	}
	if _, err := os.Stat(filepath.Join(StoreDir(), "hello")); err == nil {
		t.Error("the store entry survived remove")
	}
	if _, err := os.Readlink(filepath.Join(BinDir(), pluginhost.BinaryName("hello"))); err == nil {
		t.Error("the bin link survived remove")
	}
	if _, held := LockedFor("hello"); held {
		t.Error("the lock entry survived remove")
	}
	want := []string{"logins." + pin, "plugins." + pin, "profiles.staging." + pin}
	if !slices.Equal(removed.Orphans, want) {
		t.Fatalf("orphans = %v, want %v", removed.Orphans, want)
	}

	if _, verr := Remove("hello"); verr == nil || verr.Code != "plugin.remove.unknown" {
		t.Fatalf("removing what is not there: %v", verr)
	}
}

// A name one slip from a plugin rta installed is that one misspelled, to rm and to
// upgrade alike, and upgrade does not name an install of what nobody has beside it. A
// name near none keeps the hint that says where a plugin rta does not manage stands.
func TestAMisspelledInstalledPluginIsAskedAbout(t *testing.T) {
	testData(t)
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	attach(t, helloManifest(t, hello(t), ""))
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatal(verr)
	}
	for typed, want := range map[string]string{"helo": "did you mean hello? `rta plugin list` shows ", "ghost": "`rta plugin "} {
		_, removed := Remove(typed)
		_, upgraded := Upgrade(context.Background(), typed)
		for code, verr := range map[string]*view.Error{"plugin.remove.unknown": removed, "plugin.upgrade.unknown": upgraded} {
			if verr == nil || verr.Code != code || !strings.HasPrefix(verr.Hint, want) {
				t.Errorf("%s: %+v, want %s with a hint that opens %q", typed, verr, code, want)
			}
		}
	}
}

// D3: PreviewRemove answers the same digests and orphans Remove would,
// without withdrawing trust or touching the store or the lockfile.
func TestPreviewRemoveWithdrawsNothing(t *testing.T) {
	testData(t)
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	bin := hello(t)
	attach(t, helloManifest(t, bin, ""))
	rep, verr := Install(context.Background(), "hello")
	if verr != nil {
		t.Fatal(verr)
	}

	removed, verr := PreviewRemove("hello")
	if verr != nil {
		t.Fatalf("preview remove: %v", verr)
	}
	if len(removed.Digests) != 1 || removed.Digests[0] != rep.Digest {
		t.Fatalf("removed digests = %v", removed.Digests)
	}
	if !plugintrust.Load().Trusts(rep.Digest) {
		t.Error("--dry-run withdrew trust anyway")
	}
	if _, err := os.Stat(filepath.Join(StoreDir(), "hello")); err != nil {
		t.Error("--dry-run removed the store entry anyway")
	}
	if _, held := LockedFor("hello"); !held {
		t.Error("--dry-run removed the lock entry anyway")
	}

	if _, verr := Remove("hello"); verr != nil {
		t.Fatalf("remove after preview: %v", verr)
	}
	if plugintrust.Load().Trusts(rep.Digest) {
		t.Error("the real remove after a preview did not withdraw trust")
	}
}

// An upgrade of what an index has nothing newer of downloads nothing to find that out,
// wherever the index says that it is to be had by now. Whatever else is not as it was when the
// plugin was installed is a reason to fetch: here the download is gone, so that a fetch is what
// the upgrade fails on.
func TestAnUpgradeFetchesOnlyWhatHasChanged(t *testing.T) {
	// It says the version that helloManifest claims, as a release does.
	released := filepath.Join(t.TempDir(), "hello")
	cmd := exec.Command("go", "build", "-ldflags=-X main.version=0.1.0", "-o", released, "../../examples/plugin-hello")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the example plugin: %v: %s", err, out)
	}
	gone := func(t *testing.T, build string) (manifest string, index string) {
		t.Helper()
		testData(t)
		dir := t.TempDir()
		small, artifact := filepath.Join(dir, "hello"), filepath.Join(dir, "hello.tar.gz")
		if err := os.WriteFile(small, []byte("#!/bin/sh\nexec '"+build+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		tarGz(t, small, "bin/hello", artifact)
		manifest = helloManifest(t, artifact, "bin/hello")
		repo := gitFixture(t, map[string]string{"hello": manifest})
		if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
			t.Fatal(verr)
		}
		if _, verr := Install(context.Background(), "hello"); verr != nil {
			t.Fatal(verr)
		}
		if err := os.Remove(artifact); err != nil {
			t.Fatal(err)
		}
		return manifest, repo
	}

	unchanged := func(t *testing.T) {
		t.Helper()
		before := ReadLock()[0]
		for name, upgrade := range map[string]func() (Upgraded, *view.Error){
			"an upgrade": func() (Upgraded, *view.Error) { return Upgrade(context.Background(), "hello") },
			"a preview":  func() (Upgraded, *view.Error) { return PreviewUpgrade(context.Background(), "hello") },
			"a sweep": func() (Upgraded, *view.Error) {
				o := UpgradeAll(context.Background(), "", nil)[0]
				return o.Upgraded, o.Problem
			},
		} {
			up, verr := upgrade()
			if verr != nil || !up.UpToDate {
				t.Errorf("%s of a plugin with nothing newer: %+v, %v", name, up, verr)
			}
			if up.Digest != before.Digest || up.FromDigest != before.Digest || up.Version != "0.1.0" ||
				up.FromVersion != "0.1.0" || up.Index != "lab" || up.URL != before.URL ||
				up.Path != storedPath("hello", before.Digest) || len(up.Declared.Capabilities) != 2 {
				t.Errorf("%s says %+v", name, up)
			}
		}
		if after := ReadLock()[0]; after != before {
			t.Errorf("the record of an install that did not happen: %+v, was %+v", after, before)
		}
		if rows := Outdated(); len(rows) != 0 {
			t.Errorf("outdated lists %+v", rows)
		}
	}
	t.Run("nothing", func(t *testing.T) {
		gone(t, released)
		unchanged(t)
	})
	t.Run("nothing, of a build that says no version", func(t *testing.T) {
		gone(t, hello(t))
		if up, verr := Upgrade(context.Background(), "hello"); verr == nil || verr.Code != "plugin.install.fetch" {
			t.Errorf("got %+v, %v; want it fetched, as nothing but the record says what it is", up, verr)
		}
	})

	claim := func(from, to string) func(t *testing.T, manifest, repo string) {
		return func(t *testing.T, manifest, repo string) {
			t.Helper()
			if !strings.Contains(manifest, from) {
				t.Fatalf("the manifest has no %q", from)
			}
			claims(t, repo, strings.Replace(manifest, from, to, 1))
		}
	}
	t.Run("its address alone", func(t *testing.T) {
		manifest, repo := gone(t, released)
		claim("hello.tar.gz", "moved.tar.gz")(t, manifest, repo)
		unchanged(t)
	})
	record := func(change func(*LockEntry)) func(t *testing.T, manifest, repo string) {
		return func(t *testing.T, _, _ string) {
			t.Helper()
			e := ReadLock()[0]
			change(&e)
			if verr := recordInstall(e, func() *view.Error { return nil }); verr != nil {
				t.Fatal(verr)
			}
		}
	}
	for name, tc := range map[string]struct {
		change func(t *testing.T, manifest, repo string)
		code   string
	}{
		"another version":   {claim("version: 0.1.0", "version: 0.1.1"), "plugin.install.fetch"},
		"another download":  {claim("sha256: ", "sha256: '"+strings.Repeat("0", 64)+"' # "), "plugin.install.fetch"},
		"another member":    {claim("bin: bin/hello", "bin: bin/other"), "plugin.install.fetch"},
		"no record of it":   {record(func(e *LockEntry) { e.Artifact, e.Bin = "", "" }), "plugin.install.fetch"},
		"what it can do":    {claim("safety: read", "safety: write"), "plugin.install.claims"},
		"the build is gone": {func(t *testing.T, _, _ string) { t.Helper(); unlink(t, "hello") }, "plugin.install.fetch"},
	} {
		t.Run(name, func(t *testing.T) {
			manifest, repo := gone(t, released)
			tc.change(t, manifest, repo)
			if up, verr := Upgrade(context.Background(), "hello"); verr == nil || verr.Code != tc.code {
				t.Errorf("got %+v, %v; want %s", up, verr, tc.code)
			}
		})
	}
}

// A record changed to say what the index claims now does not keep an old build in place: the
// build says which version it is, and one that says another is fetched as any newer one is.
func TestARecordAloneDoesNotMakeABuildTheNewest(t *testing.T) {
	testData(t)
	stamped := widened(t)
	repo := gitFixture(t, map[string]string{"hello": widenedManifest(t, stamped)})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatal(verr)
	}
	newer := strings.Repeat("a", 64)
	const fetched = "plugin.install.fetch"
	for version, code := range map[string]string{"v0.2.0": "", "0.3.0": fetched,
		"0.2.0-rc.1": fetched, "0.2.0+fix.1": fetched, "nightly-2026-12-30": fetched} {
		claims(t, repo, strings.NewReplacer("version: 0.2.0", "version: "+version, sha256Of(t, stamped), newer,
			fileURL(stamped), fileURL(filepath.Join(t.TempDir(), "gone"))).Replace(widenedManifest(t, stamped)))
		e := ReadLock()[0]
		e.Version, e.Artifact = version, newer
		if verr := recordInstall(e, nil); verr != nil {
			t.Fatal(verr)
		}
		up, verr := Upgrade(context.Background(), "hello")
		if code == "" && (verr != nil || !up.UpToDate) || code != "" && (verr == nil || verr.Code != code) {
			t.Errorf("a build that says 0.2.0, recorded as the %s an index claims: %+v, %v", version, up, verr)
		}
	}
}

// unlink takes away what makes the installed build of a plugin the current one.
func unlink(t *testing.T, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(BinDir(), pluginhost.BinaryName(name))); err != nil {
		t.Fatal(err)
	}
}

// Upgrade moves the pin, keeps the old digest's store directory for
// rollback, and reports the move; the same index state twice is up to date.
func TestUpgradeMovesKeepsRollbackAndReportsUpToDate(t *testing.T) {
	testData(t)
	bin := hello(t)
	repo := gitFixture(t, map[string]string{"hello": helloManifest(t, bin, "")})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
	first, verr := Install(context.Background(), "hello")
	if verr != nil {
		t.Fatal(verr)
	}

	up, verr := Upgrade(context.Background(), "hello")
	if verr != nil {
		t.Fatalf("upgrade against an unchanged index: %v", verr)
	}
	if !up.UpToDate {
		t.Fatal("an unchanged index upgraded to itself")
	}

	// The upstream ships different bytes: the same source built with the
	// linker stripping symbols — a different artifact, the same declaration.
	dir := t.TempDir()
	rebuilt := filepath.Join(dir, pluginhost.BinaryName("hello"))
	cmd := exec.Command("go", "build", "-ldflags=-s -w", "-o", rebuilt, "../../examples/plugin-hello")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rebuilding: %v: %s", err, out)
	}
	if sha256Of(t, rebuilt) == first.Digest {
		t.Skip("the stripped build hashed identically; nothing to upgrade between")
	}
	writeManifests(t, repo, map[string]string{"hello": helloManifest(t, rebuilt, "")})
	commitAll(t, repo, "0.1.1")
	if verr := UpdateIndex(context.Background(), "lab"); verr != nil {
		t.Fatal(verr)
	}

	// One whose approval is refused changes nothing: placed first, the new build
	// was the current one with nothing approving it, a plugin switched off.
	empty := fullRecord(t)
	if _, verr := Upgrade(context.Background(), "hello"); verr == nil || verr.Code != "plugin.trust.full" {
		t.Fatalf("upgrade with no room for the approval = %v, want plugin.trust.full", verr)
	}
	if got, _ := CurrentDigest("hello"); got != first.Digest || !plugintrust.Load().Trusts(got) {
		t.Errorf("current = %s, want %s still, and approved", got, first.Digest)
	}
	empty()

	older := strings.Repeat("a", 64)
	if verr := plugintrust.Add(older, "hello", stored(t, "hello", older, "older")); verr != nil {
		t.Fatal(verr)
	}
	preview, verr := PreviewUpgrade(context.Background(), "hello")
	if verr != nil || strings.Join(preview.Cleared.Removed, " ") != older || len(StoredDigests("hello")) != 2 {
		t.Fatalf("preview = %+v, %v; want the oldest build named and still there", preview.Cleared, verr)
	}

	up, verr = Upgrade(context.Background(), "hello")
	if verr != nil {
		t.Fatalf("upgrade: %v", verr)
	}
	if strings.Join(up.Cleared.Removed, " ") != older || len(up.Cleared.InUse) != 0 || up.Cleared.Problem != nil ||
		plugintrust.Load().Trusts(older) {
		t.Errorf("cleared = %+v, want the build from before the one replaced, and its approval", up.Cleared)
	}
	if _, err := os.Stat(filepath.Join(StoreDir(), "hello", older)); !os.IsNotExist(err) {
		t.Errorf("the oldest build is still in the store: %v", err)
	}
	// A respin under the version already installed is a move like any other,
	// never one back: the claim did not go down.
	if up.UpToDate || up.Older || up.FromDigest != first.Digest || up.Digest == first.Digest {
		t.Fatalf("upgrade = %+v", up)
	}
	if len(up.Diff) != 0 {
		t.Fatalf("diff = %v, want none — the declaration did not change", up.Diff)
	}
	if got, _ := CurrentDigest("hello"); got != up.Digest {
		t.Fatalf("current = %s, want the new digest", got)
	}
	// The old digest's directory and its trust both stand — the operator
	// approved that artifact and it has not changed — so an index that moves
	// back to it lands on bytes already approved.
	if _, err := os.Stat(filepath.Join(StoreDir(), "hello", first.Digest)); err != nil {
		t.Error("the previous digest's store directory is gone")
	}
	if !plugintrust.Load().Trusts(first.Digest) {
		t.Error("the previous artifact's trust was withdrawn by an upgrade")
	}
	if e, _ := LockedFor("hello"); e.Digest != up.Digest {
		t.Fatalf("lock digest = %s", e.Digest)
	}

	if _, verr := Upgrade(context.Background(), "ghost"); verr == nil ||
		verr.Code != "plugin.upgrade.unknown" {
		t.Fatalf("upgrading the unmanaged: %v", verr)
	}
}

// The declaration diff names exactly the changes an authorization hangs off.
func TestTheDeclarationDiffSpeaksInSafetyTerms(t *testing.T) {
	old := plugin.Plugin{Name: "pg", Capabilities: []plugin.Capability{
		{ID: "pg.query", Safety: plugin.Read},
		{ID: "pg.status", Safety: plugin.Read},
		{ID: "pg.vacuum", Safety: plugin.Write, NeedsGrant: true},
	}}
	next := plugin.Plugin{Name: "pg", Capabilities: []plugin.Capability{
		{ID: "pg.query", Safety: plugin.Write},
		{ID: "pg.table.drop", Safety: plugin.Destructive, NeedsGrant: true},
		{ID: "pg.vacuum", Safety: plugin.Write},
	}}
	diff := declarationDiff(declaration{Plugin: old}, declaration{Plugin: next})
	want := []string{
		"! pg.query  read → write",
		"! pg.vacuum  no longer needs a grant",
		"+ pg.table.drop  destructive, needs a grant",
		"- pg.status",
	}
	if len(diff) != len(want) {
		t.Fatalf("diff = %q, want %q", diff, want)
	}
	for i := range want {
		if diff[i] != want[i] {
			t.Fatalf("diff[%d] = %q, want %q", i, diff[i], want[i])
		}
	}
}

// The artifact cap is a bound, not a suggestion.
func TestAnOversizedArtifactIsRefused(t *testing.T) {
	testData(t)
	saved := artifactCap
	artifactCap = 64
	t.Cleanup(func() { artifactCap = saved })

	big := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(big, make([]byte, 200), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := fmt.Sprintf(`name: hello
version: 0.1.0
summary: too big
platforms:
  - os: %s
    arch: %s
    url: %s
    sha256: %s
capabilities:
  - id: hello.greet
    safety: read
`, runtimeGOOS(), runtimeGOARCH(), fileURL(big), sha256Of(t, big))
	attach(t, doc)
	_, verr := Install(context.Background(), "hello")
	if verr == nil || !strings.Contains(verr.Message, "cap") {
		t.Fatalf("verr = %v", verr)
	}
}

// ExtractMember takes exactly the named member and nothing else it could be
// talked into: a missing member is the index's claim failing, a symlink
// member is refused, and ./-prefixed spellings still match.
func TestExtractMemberIsExact(t *testing.T) {
	src := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(src, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "a.tar.gz")
	tarGz(t, src, "./dist/tool", archive)

	read := func(member string) (string, error) {
		f, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var out strings.Builder
		_, verr := ExtractMember(f, member, &out)
		if verr != nil {
			return "", fmt.Errorf("%s", verr.Message)
		}
		return out.String(), nil
	}
	if got, err := read("dist/tool"); err != nil || got != "bytes" {
		t.Fatalf("read = %q, %v", got, err)
	}
	if _, err := read("dist/other"); err == nil ||
		!strings.Contains(err.Error(), "bin: claim") {
		t.Fatalf("a missing member: %v", err)
	}

	// A symlink under the wanted name is refused, not followed.
	linked := filepath.Join(t.TempDir(), "l.tar.gz")
	out, err := os.Create(linked)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "dist/tool", Typeflag: tar.TypeSymlink,
		Linkname: "/etc/passwd"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []io.Closer{tw, gz, out} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(linked)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var sink strings.Builder
	if _, verr := ExtractMember(f, "dist/tool", &sink); verr == nil ||
		!strings.Contains(verr.Message, "regular file") {
		t.Fatalf("a symlink member: %v", verr)
	}
}

// What stands before the member is unpacked to be passed over, and the member's own cap
// said nothing about it: a few megabytes of zeros in front of it were read to their end.
func TestAnArchiveIsNotInflatedWithoutEndToReachItsMember(t *testing.T) {
	was := ArchiveCap
	ArchiveCap = 1 << 20
	t.Cleanup(func() { ArchiveCap = was })
	pack := func(before int) *bytes.Buffer {
		var out bytes.Buffer
		gz := gzip.NewWriter(&out)
		tw := tar.NewWriter(gz)
		for _, m := range []struct {
			name string
			data []byte
		}{{"LICENSE", make([]byte, before)}, {"tool", []byte("bytes")}} {
			if err := tw.WriteHeader(&tar.Header{Name: m.name, Typeflag: tar.TypeReg, Size: int64(len(m.data)), Mode: 0o644}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(m.data); err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range []io.Closer{tw, gz} {
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
		}
		return &out
	}
	var got strings.Builder
	if _, verr := ExtractMember(pack(512<<10), "tool", &got); verr != nil || got.String() != "bytes" {
		t.Errorf("a member behind half the bound: %q, %v", got.String(), verr)
	}
	for _, member := range []string{"tool", "absent"} {
		if _, verr := ExtractMember(pack(4<<20), member, io.Discard); verr == nil || !strings.Contains(verr.Message, "inflates past") {
			t.Errorf("%s behind four times the bound: %v", member, verr)
		}
	}
}

// The needs check, both directions, on the function that decides. A
// credential location is the claim an operator most wants before installing
// and the one an index has most reason to leave out.
func TestAnIndexCannotMisstateWhatAPluginAsksToRead(t *testing.T) {
	declared := plugin.Plugin{
		Name:         "lab",
		Capabilities: []plugin.Capability{{ID: "lab.get", Safety: plugin.Read}},
		Needs:        []plugin.Need{plugin.NeedKubeconfig},
	}
	base := Manifest{
		Name:         "lab",
		Capabilities: []CapabilityClaim{{ID: "lab.get", Safety: "read"}},
	}
	honest := base
	honest.Needs = []plugin.Need{plugin.NeedKubeconfig}
	if verr := verifyClaims(Listed{Manifest: honest, Index: "ix"}, declared); verr != nil {
		t.Fatalf("an index stating the truth was refused: %v", verr)
	}

	// Silent about it: the operator reads "all read" and installs something
	// that wants their kubeconfig.
	verr := verifyClaims(Listed{Manifest: base, Index: "ix"}, declared)
	if verr == nil || !strings.Contains(verr.Message, "asks to read kubeconfig") {
		t.Fatalf("a hidden need was accepted: %v", verr)
	}

	// Inventing one: the operator weighed a question the artifact never asked.
	invented := base
	invented.Needs = []plugin.Need{plugin.NeedAWS}
	verr = verifyClaims(Listed{Manifest: invented, Index: "ix"}, plugin.Plugin{
		Name:         "lab",
		Capabilities: declared.Capabilities,
	})
	if verr == nil || !strings.Contains(verr.Message, "does not ask for aws") {
		t.Fatalf("an invented need was accepted: %v", verr)
	}
}

// fullRecord fills the record of approvals until one more is refused, and answers
// what puts back the record there was.
func fullRecord(t *testing.T) (empty func()) {
	t.Helper()
	was, err := os.ReadFile(plugintrust.Path())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Trusted []plugintrust.Entry `json:"trusted"`
	}
	if err := json.Unmarshal(was, &doc); err != nil {
		t.Fatal(err)
	}
	// One name of the size that is left does it without thousands of entries.
	doc.Trusted = append(doc.Trusted, plugintrust.Entry{Digest: strings.Repeat("9", 64), Names: []string{"n"}})
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	doc.Trusted[len(doc.Trusted)-1].Names[0] = strings.Repeat("n", 1<<20-len(raw))
	if raw, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugintrust.Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.WriteFile(plugintrust.Path(), was, 0o600); err != nil {
			t.Error(err)
		}
	}
}
