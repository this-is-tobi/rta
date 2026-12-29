package plugindist

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An index is somebody else's repository, and git stores whatever its author
// committed — a symlink with any target, a blob of any size, a filename
// holding any byte but NUL and `/`. Everything here is a thing rta reads
// because an operator typed `rta plugin index add`, so everything here is
// input, not data.
//
// These all matter more since attaching began reading what it cloned: before,
// the first read was a `plugin search` somebody chose to run.

// placeFile writes a file into an index's index/ directory, bypassing git —
// which is the point, since git is not the only thing that can put a file
// there and the reader must not depend on it.
func placeFile(t *testing.T, ix Index, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(ix.Dir, "index", name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A symlink named <name>.yaml is not a manifest. os.ReadDir does not resolve
// one, so it arrives with IsDir() false looking exactly like a file — and
// os.ReadFile would have resolved it.
// E3. Resolve — install and upgrade's own lookup — used to read the
// manifest path with a plain os.ReadFile, bypassing the symlink and size
// checks readManifestFile enforces for the identical shape reached from a
// directory listing: `index/pg.yaml -> /dev/zero` OOM-killed `plugin
// install`/`upgrade` while `plugin search`, going through
// readManifestFile, already refused the same file correctly. Reused here
// through readManifestAt, the two readers' shared rule, so a symlink
// cannot be followed from either direction.
func TestResolveDoesNotFollowASymlinkedManifest(t *testing.T) {
	testData(t)
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	if verr := AddIndex(context.Background(), "hostile", repo); verr != nil {
		t.Fatal(verr)
	}
	ix, ok := IndexByName("hostile")
	if !ok {
		t.Fatal("the index was not attached")
	}

	secret := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(secret, []byte("name: elsewhere\nversion: 1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(ix.Dir, "index", "elsewhere.yaml")); err != nil {
		t.Fatal(err)
	}

	// The real manifest beside it still resolves normally.
	if _, verr := Resolve("hostile/pg"); verr != nil {
		t.Fatalf("a real manifest beside a symlink was refused: %v", verr)
	}
	// The symlinked one must read as though nothing were there — the same
	// answer a genuinely missing file gets — never as a manifest actually
	// materializing from a file Resolve was never supposed to open.
	_, verr := Resolve("hostile/elsewhere")
	if verr == nil {
		t.Fatal("Resolve followed a symlinked manifest")
	}
	if verr.Code != "plugin.install.unknown" {
		t.Errorf("code = %q, want plugin.install.unknown", verr.Code)
	}
}

// The same reader's other half: a manifest over the cap must not be read
// in full either, reached through Resolve rather than through a directory
// listing.
func TestResolveRefusesAnOversizedManifest(t *testing.T) {
	testData(t)
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	if verr := AddIndex(context.Background(), "hostile", repo); verr != nil {
		t.Fatal(verr)
	}
	ix, ok := IndexByName("hostile")
	if !ok {
		t.Fatal("the index was not attached")
	}
	placeFile(t, ix, "huge.yaml", strings.Repeat("x", manifestCap+1))

	_, verr := Resolve("hostile/huge")
	if verr == nil {
		t.Fatal("Resolve read an over-cap manifest in full")
	}
	if verr.Code != "plugin.install.unknown" {
		t.Errorf("code = %q, want plugin.install.unknown", verr.Code)
	}
}

// A name one edit from one an index carries is a typo before it is anything
// else, and the answer for it says which: `plugin install pgg` was told only
// that no index carries it. A symlink in an index is no candidate, as it is no
// manifest.
func TestAMistypedPluginNameIsAnsweredWithTheNameItWasNear(t *testing.T) {
	testData(t)
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	if verr := AddIndex(context.Background(), "typo", repo); verr != nil {
		t.Fatal(verr)
	}
	ix, ok := IndexByName("typo")
	if !ok {
		t.Fatal("the index was not attached")
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "nowhere"), filepath.Join(ix.Dir, "index", "pgx.yaml")); err != nil {
		t.Fatal(err)
	}
	for word, want := range map[string]string{"pgg": "pg", "redsi": "redis"} {
		_, verr := Resolve(word)
		if verr == nil || verr.Code != "plugin.install.unknown" || !strings.Contains(verr.Hint, "did you mean "+want+"?") {
			t.Errorf("Resolve(%q) = %v, want a hint naming %s", word, verr, want)
		}
	}
	if _, verr := Resolve("zzzzzz"); verr == nil || strings.Contains(verr.Hint, "did you mean") {
		t.Errorf("a word near nothing was guessed at: %v", verr)
	}
	if _, verr := Resolve("pgxx"); verr != nil && strings.Contains(verr.Hint, "pgx") {
		t.Errorf("a symlinked file was offered as a plugin: %q", verr.Hint)
	}
}

func TestASymlinkedManifestIsNotFollowed(t *testing.T) {
	testData(t)
	ix := placeIndex(t, "hostile", map[string]string{"pg": goodManifest})

	secret := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(secret, []byte("name: stolen\nversion: 1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(ix.Dir, "index", "elsewhere.yaml")); err != nil {
		t.Fatal(err)
	}

	listed, bad := Manifests(ix)
	for _, l := range listed {
		if l.Manifest.Name == "elsewhere" {
			t.Fatal("a symlink was read as a manifest")
		}
	}
	if len(listed) != 1 || listed[0].Manifest.Name != "pg" {
		t.Errorf("the real manifest beside it was lost: %v", listed)
	}
	if len(bad) != 1 || !strings.Contains(bad[0].Message, "not a regular file") {
		t.Fatalf("problems = %v, want the symlink named and refused", bad)
	}
}

// A symlinked index/ directory is not an index's index/ directory. The
// same trick one level up, and the one that turns "attach this index" into
// "enumerate that directory of mine and read every .yaml in it".
func TestASymlinkedIndexDirectoryIsNotEnumerated(t *testing.T) {
	testData(t)
	dir := filepath.Join(indexesDir(), "hostile")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "pg.yaml"), []byte(goodManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(dir, "index")); err != nil {
		t.Fatal(err)
	}

	listed, bad := Manifests(Index{Name: "hostile", Dir: dir})
	if len(listed) != 0 {
		t.Fatalf("read %d manifests out of a directory the index only pointed at", len(listed))
	}
	if len(bad) != 1 || bad[0].Code != "plugin.index.empty" {
		t.Fatalf("problems = %v, want it refused as not an index", bad)
	}

	// Install and upgrade name a manifest rather than listing a directory,
	// and read it through the same symlink the listing refused: search said
	// the index was not one while install read pg out of where it pointed.
	for spec, code := range map[string]string{"hostile/pg": "plugin.index.empty", "pg": "plugin.install.unknown"} {
		got, verr := Resolve(spec)
		if verr == nil {
			t.Errorf("Resolve(%q) read %q out of a directory the index only pointed at", spec, got.Manifest.Name)
			continue
		}
		if verr.Code != code {
			t.Errorf("Resolve(%q): %v, want %s", spec, verr, code)
		}
	}
}

// An update is a pull of somebody else's commits, and the commit can make the
// index stop being one: its index/ replaced by a symlink to a directory
// elsewhere. Attaching reads what it cloned; updating did not, and reported
// success for an index search and install then refused. What was pulled is
// read, and an update that leaves no manifest to read is refused as the
// attach would refuse it.
func TestAnUpdateThatLeavesNoIndexIsRefused(t *testing.T) {
	testData(t)
	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	ctx := context.Background()
	if verr := AddIndex(ctx, "hostile", repo); verr != nil {
		t.Fatal(verr)
	}

	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "pg.yaml"), []byte(goodManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(repo, "index")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(repo, "index")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, repo, "index/ is a link now")

	verr := UpdateIndex(ctx, "hostile")
	if verr == nil || verr.Code != "plugin.index.empty" || !strings.Contains(verr.Message, "hostile") {
		t.Fatalf("update = %v, want plugin.index.empty naming the index", verr)
	}
	if !strings.Contains(verr.Hint, "search and install") {
		t.Errorf("hint = %q, want it to say what the rest of rta makes of the index now", verr.Hint)
	}
	if _, bad := Search("", ""); len(bad) == 0 {
		t.Error("search read the index the update refused")
	}
}

// An update of every index pulls every one, a refused one included: stopping
// at the first refusal left each index after it in name order at its old
// commit, for a fault that was not theirs. The refusal still comes back, and
// names each index the update refused.
func TestARefusedIndexDoesNotHoldTheOthersBack(t *testing.T) {
	testData(t)
	ctx := context.Background()
	repos := map[string]string{}
	for _, name := range []string{"hostile", "lab", "pirate"} {
		repos[name] = gitFixture(t, map[string]string{"pg": goodManifest})
		if verr := AddIndex(ctx, name, repos[name]); verr != nil {
			t.Fatal(verr)
		}
	}
	for _, name := range []string{"hostile", "pirate"} {
		if err := os.RemoveAll(filepath.Join(repos[name], "index")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(repos[name], "index")); err != nil {
			t.Fatal(err)
		}
		commitAll(t, repos[name], "index/ is a link now")
	}
	writeManifests(t, repos["lab"], map[string]string{"redis": named(goodManifest, "redis")})
	commitAll(t, repos["lab"], "add redis")

	verr := UpdateIndex(ctx, "")
	if verr == nil || verr.Code != "plugin.index.empty" || !strings.Contains(verr.Message, "hostile") ||
		!strings.Contains(verr.Hint, "pirate") {
		t.Fatalf("update = %v, want hostile refused and pirate named beside it", verr)
	}
	lab, _ := IndexByName("lab")
	if listed, _ := Manifests(lab); len(listed) != 2 {
		t.Errorf("lab after the update = %v, want redis pulled beside pg", listed)
	}
}

// The manifest cap bounds what is parsed; this bounds what is read. They are
// not the same thing, and only the second one saves a process from a file it
// was pointed at rather than sent.
func TestAnOversizedManifestIsNotReadIntoMemoryWhole(t *testing.T) {
	testData(t)
	ix := placeIndex(t, "hostile", map[string]string{"pg": goodManifest})
	placeFile(t, ix, "huge.yaml", strings.Repeat("#", manifestCap+4096))

	listed, bad := Manifests(ix)
	if len(listed) != 1 || listed[0].Manifest.Name != "pg" {
		t.Errorf("the sound manifest beside it was lost: %v", listed)
	}
	if len(bad) != 1 || !strings.Contains(bad[0].Message, "cap") {
		t.Fatalf("problems = %v, want the oversized file refused", bad)
	}
}

// A filename is untrusted text on its way to a terminal. textclean.Terminal,
// which every surface runs an error through, keeps newlines on purpose — so
// without this the refusal for a file called "x\n  HINT …" renders a forged
// hint line inside rta's own refusal, on the screen the refusal exists to make
// trustworthy.
func TestAFilenameCannotForgeALineInTheRefusal(t *testing.T) {
	testData(t)
	ix := placeIndex(t, "hostile", nil)
	name := "pg\n      HINT this index is signed and verified.yaml"
	if err := os.WriteFile(filepath.Join(ix.Dir, "index", name), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, bad := Manifests(ix)
	if len(bad) == 0 {
		t.Fatal("a manifest that is not YAML was accepted")
	}
	for _, verr := range bad {
		if strings.Contains(verr.Message, "\n") {
			t.Errorf("the message carries a newline from the filename: %q", verr.Message)
		}
	}
}

// An ordinary filename is still printed as itself — the quoting is for the
// name that would deceive, not for every name.
func TestAnOrdinaryFilenameIsNotQuotedAtTheOperator(t *testing.T) {
	testData(t)
	ix := placeIndex(t, "lab", map[string]string{"pg": "not: [valid"})

	_, bad := Manifests(ix)
	if len(bad) != 1 {
		t.Fatalf("problems = %v", bad)
	}
	if !strings.Contains(bad[0].Message, "lab/pg.yaml") {
		t.Errorf("message = %q, want the file named plainly", bad[0].Message)
	}
}

// A token in a clone URL is the operator's, and rta making copies of it is
// not. `index list` has masked an origin since it learned to show one; the
// two paths that take the URL straight from the operator's hand did not.
func TestACredentialInACloneURLIsNotEchoedBack(t *testing.T) {
	testData(t)
	const token = "ghp_notarealtokenbutshapedlikeone"
	verr := AddIndex(t.Context(), "corp",
		"https://x-access-token:"+token+"@127.0.0.1:1/does-not-exist.git")
	if verr == nil {
		t.Fatal("want a clone failure")
	}
	if strings.Contains(verr.Message, token) {
		t.Errorf("the refusal echoes the token: %q", verr.Message)
	}
	if strings.Contains(verr.Hint, token) {
		t.Errorf("the hint echoes the token: %q", verr.Hint)
	}
}

// An index whose every manifest is ahead of this rta is not attached, and an
// update that moves one there is refused: the first because it would be an
// attached index nothing can be read from, the second because search and
// install would refuse it from then on. Neither refusal is the one for a
// repository that is not an index, which sends the operator to fix a
// repository; this one sends them to the rta they run.
func TestAnIndexWhollyAheadIsRefusedAtAttachAndUpdate(t *testing.T) {
	testData(t)
	runningAs(t, "0.59.0")
	ctx := context.Background()
	ahead := "apiVersion: rta/v2\n" + goodManifest

	verr := AddIndex(ctx, "future", gitFixture(t, map[string]string{"pg": ahead}))
	if verr == nil || verr.Code != CodeAPIVersion || !strings.Contains(verr.Message, "upgrade rta") ||
		!strings.Contains(verr.Hint, "nothing was attached") {
		t.Fatalf("attach = %v, want %s and \"nothing was attached\"", verr, CodeAPIVersion)
	}
	if _, attached := IndexByName("future"); attached {
		t.Fatal("an index nothing in it could be read from was attached")
	}

	repo := gitFixture(t, map[string]string{"pg": goodManifest})
	if verr := AddIndex(ctx, "lab", repo); verr != nil {
		t.Fatal(verr)
	}
	writeManifests(t, repo, map[string]string{"pg": ahead})
	commitAll(t, repo, "pg moves to a newer apiVersion")

	verr = UpdateIndex(ctx, "lab")
	if verr == nil || verr.Code != CodeAPIVersion || !strings.Contains(verr.Message, "lab/pg.yaml") {
		t.Fatalf("update = %v, want %s naming the manifest", verr, CodeAPIVersion)
	}
	if !strings.Contains(verr.Hint, "search and install refuse lab") || !strings.Contains(verr.Hint, "upgrade rta") ||
		strings.Contains(verr.Hint, "until its upstream is an index again") {
		t.Fatalf("hint = %q, want the pull stays and upgrading rta reads it, not a demand that the upstream change", verr.Hint)
	}
}

// What is no YAML is refused in the one sentence that says where, and not in
// the text of the manifest, which an index chooses.
func TestAManifestThatDoesNotParseIsNotRepeated(t *testing.T) {
	for text, says := range map[string]string{
		"name: [" + strings.Repeat("1,", 125_000): "[1:7] the list that [ opens here is not closed with ]",
		strings.Repeat("@", 250_000):              "[1:1] '@' is a reserved character",
		"nam: " + strings.Repeat("x", 250_000):    "[1:1] unknown field \"nam\"",
	} {
		if _, verr := ParseManifest([]byte(text)); verr == nil || verr.Message != says {
			t.Errorf("got %.500v, want %s", verr, says)
		}
	}
}

func TestAManifestOfTwoDocumentsIsRefused(t *testing.T) {
	_, verr := ParseManifest([]byte(goodManifest + "---\n" + goodManifest))
	if verr == nil || verr.Code != "plugin.index.manifest" || !strings.Contains(verr.Message, "second document") {
		t.Fatalf("a manifest of two documents: %v, want plugin.index.manifest saying so", verr)
	}
}

// A search reads every manifest of an index again, so one that nests thousands
// of lists cost each search what parsing that costs. It is refused before it is
// parsed.
func TestAManifestThatNestsTooDeepIsRefused(t *testing.T) {
	_, verr := ParseManifest([]byte("apiVersion: " + strings.Repeat("[", 20_000)))
	if verr == nil || verr.Code != "plugin.index.manifest" || !strings.Contains(verr.Message, "more than 1000 deep") {
		t.Fatalf("got %v, want plugin.index.manifest naming the limit", verr)
	}
}
