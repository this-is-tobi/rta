package pathguard

import (
	"github.com/this-is-tobi/rta/internal/paths"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func rooted(t *testing.T) (*Guard, string) {
	t.Helper()
	root := t.TempDir()
	// t.TempDir is under /var on macOS, which is itself a symlink to
	// /private/var — so a guard that did not resolve its roots would refuse
	// every path under its own root. That is not a hypothetical: it is the
	// first thing that happened.
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	return g, root
}

func TestInsideTheRootIsAllowed(t *testing.T) {
	g, root := rooted(t)
	for _, p := range []string{
		root,
		filepath.Join(root, "file.txt"),
		filepath.Join(root, "a", "b", "c", "deep.txt"),
		filepath.Join(root, "does", "not", "exist", "yet"),
	} {
		if _, err := g.Check("path", p); err != nil {
			t.Errorf("%q was refused: %v", p, err)
		}
	}
}

func TestOutsideTheRootIsRefused(t *testing.T) {
	g, root := rooted(t)
	for _, p := range []string{
		"/etc/passwd",
		"/etc",
		filepath.Join(root, "..", "elsewhere"),
		filepath.Join(root, "..", "..", "etc", "passwd"),
	} {
		_, err := g.Check("path", p)
		if err == nil {
			t.Errorf("%q was allowed", p)
			continue
		}
		if err.Code != "core.mcp.path.outside" {
			t.Errorf("%q: code = %q", p, err.Code)
		}
	}
}

// A path the handler found is held to the same bounds as one it was sent,
// and refused in words for a caller who never sent it: "use a path inside"
// asked an agent to change an argument that was already inside the root.
func TestADerivedPathIsRefusedWithoutAskingForAnotherArgument(t *testing.T) {
	g, root := rooted(t)
	if got, err := g.Derived("path", filepath.Join(root, ".git")); err != nil {
		t.Fatalf("a derived path inside the root was refused: %v", err)
	} else if want, _ := g.Check("path", filepath.Join(root, ".git")); got != want {
		t.Errorf("Derived judged %q, Check %q", got, want)
	}

	outside := filepath.Join(root, "..", ".git")
	sent, err := g.Check("path", outside)
	if err == nil || sent != "" || !strings.Contains(err.Hint, "use a path inside") {
		t.Fatalf("Check of a sent path: %q, %v", sent, err)
	}
	found, err := g.Derived("path", outside)
	if err == nil || found != "" {
		t.Fatalf("a derived path outside the root was allowed: %q", found)
	}
	if err.Code != "core.mcp.path.outside" {
		t.Errorf("code = %q, want the same core.mcp.path.outside a sent path gets", err.Code)
	}
	if strings.Contains(err.Hint, "use a path inside") {
		t.Errorf("the hint asks for another argument: %s", err.Hint)
	}
	if !strings.Contains(err.Message, "reached from the path it was given") ||
		!strings.Contains(err.Hint, "--root") {
		t.Errorf("the refusal does not say where the path came from or who can widen the root: %s — %s",
			err.Message, err.Hint)
	}
}

// The escape a lexical check misses, and the reason resolve walks to the
// deepest existing ancestor rather than calling filepath.Clean and comparing
// strings. A link inside the root passes any prefix test and then opens
// whatever it points at.
func TestASymlinkOutOfTheRootIsRefused(t *testing.T) {
	g, root := rooted(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A link to the file itself.
	link := filepath.Join(root, "innocent.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Check("path", link); err == nil {
		t.Error("a symlink to a file outside the root was allowed")
	}

	// And a link to the directory, with the interesting part in the tail —
	// the case where the path being checked does not itself exist as a link.
	dirLink := filepath.Join(root, "elsewhere")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Check("path", filepath.Join(dirLink, "secret.txt")); err == nil {
		t.Error("a path through a symlinked directory escaped the root")
	}
	if _, err := g.Check("path", filepath.Join(dirLink, "not-created-yet.txt")); err == nil {
		t.Error("a non-existent path through a symlinked directory escaped the root")
	}
}

// "/home/user" is a string prefix of "/home/username", so a prefix test hands
// one account's files to another's root.
func TestASiblingWithASharedPrefixIsRefused(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "proj")
	sibling := filepath.Join(base, "project-secrets")
	for _, d := range []string{root, sibling} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Check("path", filepath.Join(sibling, "creds")); err == nil {
		t.Errorf("%q was allowed under root %q", sibling, root)
	}
}

// A relative value resolves under the working directory by construction, so
// anything that is not an absolute path passes untouched. That is what lets
// one field carry "example.com:443" or a PEM path and be confined either way.
//
// What this deliberately does NOT do is decide whether a string is a path at
// all. Check refuses any absolute location outside the roots, full stop, and
// it cannot tell "/etc/passwd" from a base64 payload that happens to start
// with "/" — base64's alphabet contains it, and a JPEG encodes to a leading
// "/9j/". Which arguments are paths is the caller's question, answered by
// Field.Type == Path in the bridge, which is why that type being closed and
// mandatory is load-bearing here and not only documentation.
// TestANonPathArgumentIsNotConfined in internal/mcp pins the other half.
//
// A remote address is the one shape it now does decide about, and the reason
// is that passing one through was never "untouched": resolve joins it to the
// working directory, so "https://host/repo.git" reached the handler as
// "/cwd/https:/host/repo.git" — see TestARemoteAddressIsNotAPath.
func TestRelativeValuesAreNotRefused(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	g, err := New(wd)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{
		"example.com:443",
		"kv.get",
		"notes@work",
		"sub/dir/file.txt",
		"",
		"   ",
	} {
		if _, err := g.Check("value", v); err != nil {
			t.Errorf("%q was refused: %v", v, err)
		}
	}
}

// Under a root, a path input is a local path and nothing else.
//
// Not a style rule: builtin/git's path input accepts a remote URL by design
// and clones it in memory, and the guard used to turn one into a local path
// nobody asked for — resolve treats it as relative, joins it to the working
// directory, and the handler opens "/cwd/https:/host/repo.git", which is not
// a repository and not the thing that was asked for either. Refusing is the
// right half of that fix rather than letting the URL through: a capability
// that fetches what a caller names is an outbound request an agent chose the
// destination of, from a `read` capability with no grant in front of it.
//
// The scp-like form has no scheme to give it away and is a git address all
// the same, so it is refused by shape.
func TestARemoteAddressIsNotAPath(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	g, err := New(wd)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{
		"https://example.com/a/b?c=d",
		"ssh://git@example.com/repo.git",
		"git://example.com/repo.git",
		"git@github.com:owner/repo.git",
	} {
		verr := func() *view.Error { _, e := g.Check("path", v); return e }()
		if verr == nil {
			t.Errorf("%q was accepted as a path under a root", v)
			continue
		}
		if verr.Code != "core.mcp.path.remote" {
			t.Errorf("%q refused as %q, want core.mcp.path.remote", v, verr.Code)
		}
	}
	// The refusal is kept in the record, and what masks a sentence there does not know a
	// password with a / in it from a path.
	if _, verr := g.Check("path", "https://ana:kx/ter2@example.com/a"); verr == nil || !strings.Contains(verr.Message, `"https://***@example.com/a" names a remote endpoint`) {
		t.Errorf("an address with a password: %v", verr)
	}
}

// A doubled forward slash is an ordinary absolute path that Clean collapses,
// not an address, so refusing it would break a caller who never asked for one.
func TestADoubledForwardSlashIsAnOrdinaryPath(t *testing.T) {
	dir := t.TempDir()
	g, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Spelled with a doubled separator, naming a path inside the root.
	got, verr := g.Check("path", "/"+strings.TrimPrefix(dir, "/")+"//sub/file")
	if verr != nil {
		t.Fatalf("a doubled slash inside the root was refused: %v", verr)
	}
	// Compared by suffix, not prefix: the root itself resolves through
	// symlinks here (/var is /private/var on macOS), so the prefix is the
	// resolved root rather than the one New was handed. The property under
	// test is that the doubled separator collapsed.
	if !strings.HasSuffix(got, string(filepath.Separator)+filepath.Join("sub", "file")) {
		t.Errorf("resolved to %q, want it to end at sub/file", got)
	}
}

// The one denylist entry, and it holds even inside a root: an operator who
// starts the server from their home directory has put the age identity back
// in scope without meaning to.
func TestRtasOwnDataDirectoryIsAlwaysRefused(t *testing.T) {
	data := t.TempDir()
	t.Setenv("RTA_DATA_DIR", data)
	// Rooted at the parent, so the data directory is inside the root and only
	// the explicit denial can refuse it.
	g, err := New(filepath.Dir(data))
	if err != nil {
		t.Fatal(err)
	}
	_, err2 := g.Check("path", filepath.Join(data, "kv.identity"))
	if err2 == nil {
		t.Fatal("a path inside rta's data directory was allowed")
	}
	if err2.Code != "core.mcp.path.protected" {
		t.Errorf("code = %q, want the protected-path code", err2.Code)
	}
	if !strings.Contains(err2.Hint, "secret store") {
		t.Errorf("the hint should say why: %q", err2.Hint)
	}
}

// The zero value allows everything, which is what the CLI and the TUI use:
// there is a person there who can already read their own files, and a guard
// would be an obstacle with no threat behind it.
func TestTheZeroGuardAllowsEverything(t *testing.T) {
	var g *Guard
	if _, err := g.Check("path", "/etc/passwd"); err != nil {
		t.Errorf("a nil guard refused something: %v", err)
	}
	if _, err := (&Guard{}).Check("path", "/etc/passwd"); err != nil {
		t.Errorf("a zero guard refused something: %v", err)
	}
}

func TestTildeExpands(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if got := ExpandTilde("~/x"); got != filepath.Join(home, "x") {
		t.Errorf("ExpandTilde(~/x) = %q", got)
	}
	if got := ExpandTilde("~"); got != home {
		t.Errorf("ExpandTilde(~) = %q", got)
	}
	// Not another account's home, and not a local file that starts with "~".
	if got := ExpandTilde("~other/x"); got != "~other/x" {
		t.Errorf("ExpandTilde(~other/x) = %q, want it left alone", got)
	}

	g, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Check("path", "~/.ssh/id_rsa"); err == nil {
		t.Error("~/.ssh/id_rsa was allowed under a temp-dir root; the tilde was not expanded")
	}
}

func TestAGuardNeedsARoot(t *testing.T) {
	if _, err := New(); err == nil {
		t.Error("a guard with no roots was built; it would allow everything while looking enforced")
	}
}

// A case variant of the data directory must be refused.
//
// The deny set compared paths as strings, and macOS is case-insensitive by
// default. Reproduced before the fix, on this machine: with the data
// directory denied, `…/rta/grants.key` was refused and `…/RTA/grants.key` was
// allowed — and read the same bytes. That is the seal key for every grant,
// named by an agent that changed one letter's case.
//
// The test asserts the outcome on whatever filesystem it runs on rather than
// assuming one: if the variant does not resolve to the same file, the
// filesystem is case-sensitive and there was nothing to defend.
func TestACaseVariantOfTheDataDirectoryIsRefused(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "rta")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", data)
	secret := filepath.Join(data, "grants.key")
	if err := os.WriteFile(secret, []byte("KEY"), 0o600); err != nil {
		t.Fatal(err)
	}

	g, err := New(base)
	if err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("out", secret); verr == nil {
		t.Fatal("the exact path was allowed, so the deny set is not working at all")
	}

	variant := filepath.Join(base, "RTA", "grants.key")
	reachesTheSameFile := false
	if b, rerr := os.ReadFile(variant); rerr == nil && string(b) == "KEY" {
		reachesTheSameFile = true
	}
	_, verr := g.Check("out", variant)
	switch {
	case reachesTheSameFile && verr == nil:
		t.Errorf("%q reads the seal key and was allowed", variant)
	case reachesTheSameFile && verr.Code != "core.mcp.path.protected":
		t.Errorf("refused for the wrong reason: %s", verr.Code)
	case !reachesTheSameFile:
		t.Logf("case-sensitive filesystem: %q names nothing, so there is nothing to defend", variant)
	}

	// A directory that merely starts with the same letters is not inside it.
	// The identity walk must not over-refuse.
	sibling := filepath.Join(base, "rta-notes")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("out", filepath.Join(sibling, "x.md")); verr != nil {
		t.Errorf("a sibling directory was refused: %v", verr)
	}
}

// What is not there yet has no identity to be known by, and a file made under
// another spelling of its name is the one rta reads next, on a volume that
// takes the two for one, as APFS takes each pair here.
func TestADeniedFileThatIsNotThereIsRefusedInEverySpelling(t *testing.T) {
	proj := t.TempDir()
	t.Setenv("RTA_DATA_DIR", filepath.Join(proj, "stra\u00dfe", "\u00e9tat-\u03c2"))
	t.Setenv("RTA_CONFIG", filepath.Join(proj, "config.yaml"))
	g, err := New(proj)
	if err != nil {
		t.Fatal(err)
	}
	for spelled, own := range map[string]string{
		"POLICY.YAML":                           "policy.yaml",
		"Config.D/prod.yaml":                    "config.d/prod.yaml",
		"con\ufb01g.yaml":                       "config.yaml",
		"remote\u017f.yaml":                     "remotes.yaml",
		"\u212av.identity":                      "kv.identity",
		"STRASSE/E\u0301tat-\u03a3/grants.json": "stra\u00dfe/\u00e9tat-\u03c2/grants.json",
	} {
		if _, verr := g.Check("out", filepath.Join(proj, spelled)); verr == nil || verr.Code != "core.mcp.path.protected" {
			t.Errorf("%+q, another spelling of %+q, was allowed (%v)", spelled, own, verr)
		}
	}
	for _, beside := range []string{"policy.yaml.md", "Config.data", "POLICY.YML", "notes/policy.yaml", "Stra\u00dfe"} {
		if _, verr := g.Check("out", filepath.Join(proj, beside)); verr != nil {
			t.Errorf("%+q was refused: %v", beside, verr)
		}
	}
	// One that is there while rta's is not is a file of its own, as a letter of
	// double width makes it on any volume.
	other := filepath.Join(proj, "\uff50olicy.yaml")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("path", other); verr != nil {
		t.Errorf("a file that is there, and is not rta's, was refused: %v", verr)
	}
}

// `..` after a directory symlink used to escape every root, and the denylist
// with it.
//
// resolve called filepath.Abs and filepath.Clean before consulting the
// filesystem, and Clean cancels ".." against the component before it —
// lexically. So a directory symlink was gone from the string by the time
// EvalSymlinks ran, and the guard judged a path the kernel would never
// traverse. `root/link/id_rsa` was correctly refused; `root/link/../secrets/
// id_rsa` was allowed, and read the same bytes, because the kernel resolves
// link first and *then* applies "..".
//
// The paths here are built by concatenation, not filepath.Join. That is not
// style: Join calls Clean, so the crafted spelling cannot be expressed with
// it — which is exactly why the existing symlink tests above, which all use
// Join, could not catch this and still passed.
func TestDotDotAfterASymlinkDoesNotEscapeTheRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	secrets := filepath.Join(base, "secrets")
	for _, d := range []string{root, secrets} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(secrets, "id_rsa"), []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secrets, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("path", root+"/link/id_rsa"); verr == nil {
		t.Fatal("the direct spelling was allowed, so this test proves nothing")
	}
	if _, verr := g.Check("path", root+"/link/../secrets/id_rsa"); verr == nil {
		t.Error("`..` after a symlink escaped the root")
	}
}

// The same spelling reached rta's own data directory, where the grant seal
// key lives — the one thing the denylist exists to protect.
func TestDotDotAfterASymlinkDoesNotReachTheDataDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	data := filepath.Join(base, "state", "rta")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "grants.key"), []byte("SEAL"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", data)
	if err := os.Symlink(filepath.Join(base, "state"), filepath.Join(root, "s")); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("path", root+"/s/rta/grants.key"); verr == nil {
		t.Fatal("the direct spelling was allowed, so this test proves nothing")
	}
	if _, verr := g.Check("path", root+"/s/../state/rta/grants.key"); verr == nil {
		t.Error("`..` after a symlink reached the seal key")
	}
}

// Each real directory level under a root bought one more "..", so the reach
// was arbitrary rather than limited to the link's parent.
func TestDotDotDoesNotWalkUpOnceLevelPerRealDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	deep := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(deep, "link")); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("path", root+"/a/b/link/../../etc/hosts"); verr == nil {
		t.Error("a crafted `..` chain reached outside the root")
	}
}

// Check hands back the path it judged, so a caller can open that rather than
// the spelling it was given. Two readers of one string is how the previous
// bug became exploitable at all: builtin/fs survived it only because its own
// resolvePath happened to Clean the same way.
func TestCheckReturnsTheResolvedPathItJudged(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	inner := filepath.Join(root, "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inner, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	got, verr := g.Check("path", root+"/alias/notes.md")
	if verr != nil {
		t.Fatalf("a path inside the root was refused: %v", verr)
	}
	want, err := filepath.EvalSymlinks(inner)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(want, "notes.md") {
		t.Errorf("Check returned %q, want the resolved %q", got, filepath.Join(want, "notes.md"))
	}
}

// A path that does not exist yet still resolves — the property the original
// walk-up-to-the-deepest-ancestor code was written for, and the one a
// component-wise rewrite could easily lose. --out names a file to create.
func TestAPathThatDoesNotExistYetStillResolves(t *testing.T) {
	root := t.TempDir()
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, verr := g.Check("out", filepath.Join(root, "nope", "deeper", "report.md")); verr != nil {
		t.Errorf("a path that does not exist yet was refused: %v", verr)
	}
}

// rta's own configuration is denied with its state. config.yaml names every
// environment an operator has, remotes.yaml beside it every server they
// operate, and plugin confinement has denied both to plugins from the start
// — this gate denied only the data directory, so an operator serving from
// their home directory had put the inventory an ungranted agent is refused
// one fs_tree away.
func TestRtasOwnConfigDirectoryIsRefused(t *testing.T) {
	root := t.TempDir()
	t.Setenv("RTA_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	t.Setenv("RTA_CONFIG", "")
	// The user's config directory, under the root: XDG on Linux, HOME on macOS.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv("HOME", root)
	own := paths.OwnConfigDir()
	if !strings.HasPrefix(own, root) {
		t.Fatalf("the user's config directory (%q) did not land under the root", own)
	}
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.yaml", "remotes.yaml"} {
		if err := os.WriteFile(filepath.Join(own, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	elsewhere := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(elsewhere, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.yaml", "remotes.yaml"} {
		if _, verr := g.Check("path", filepath.Join(own, name)); verr == nil || verr.Code != "core.mcp.path.protected" {
			t.Errorf("%s in rta's config directory was allowed (%v)", name, verr)
		}
	}
	if _, verr := g.Check("path", elsewhere); verr != nil {
		t.Errorf("a file beside the config directory was refused: %v", verr)
	}
}

// A config file named by RTA_CONFIG can sit anywhere, including inside the
// root — the container recipe puts it in the data directory, a project might
// carry one — so its directory is not denied: that could be the root itself,
// and a gate that refuses every path is a server nobody can use. The file
// is, and so is everything rta reads or keeps beside it: the key a
// `kv init --generate` store opens with, the operator's policy, and a drop-in,
// which is configuration for whoever can write one.
func TestAnExplicitConfigFileIsRefusedWithoutTakingItsDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("RTA_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(proj, "rta.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rta.yaml", "remotes.yaml", "policy.yaml", "kv.identity", "kv-exposed.identity", "rta.d/prod.yaml", "README.md"} {
		if err := os.WriteFile(filepath.Join(proj, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RTA_CONFIG", filepath.Join(proj, "rta.yaml"))
	g, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"rta.yaml", "remotes.yaml", "policy.yaml", "kv.identity", "kv-exposed.identity", "rta.d", "rta.d/prod.yaml",
		"rta.d/not-there-yet.yaml",
	} {
		if _, verr := g.Check("path", filepath.Join(proj, name)); verr == nil || verr.Code != "core.mcp.path.protected" {
			t.Errorf("%s was allowed (%v)", name, verr)
		}
	}
	if _, verr := g.Check("path", filepath.Join(proj, "README.md")); verr != nil {
		t.Errorf("a sibling of the config file was refused with it: %v", verr)
	}
	if _, verr := g.Check("path", proj); verr != nil {
		t.Errorf("the config file's directory was refused with it: %v", verr)
	}
}

// The system takes a `..` after a link for the directory above where the link
// leads, and the store's key is opened by its variable as it is written.
func TestTheKeyIsRefusedWhereAPathThatGoesBackUpOpensIt(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, "data"))
	if err := os.MkdirAll(filepath.Join(home, "disk", "now"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "disk", "now"), filepath.Join(home, "now")); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(home, "disk", "key")
	if err := os.WriteFile(key, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(home)
	for _, written := range []string{home + "/now/../key", "~/disk/key", "now/../key"} {
		t.Setenv("RTA_KV_IDENTITY", written)
		g, err := New(home)
		if err != nil {
			t.Fatal(err)
		}
		if at, verr := g.Check("path", key); verr == nil || verr.Code != "core.mcp.path.protected" {
			t.Errorf("with the key written %s a caller names it: %s (%v)", written, at, verr)
		}
	}
}

// Names are joined to the data directory, which leaves no `..` in them: what rta opens is in
// the directory of the cleaned name.
func TestADataDirectoryThatGoesBackUpIsRefusedWhereItsFilesAre(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("RTA_CONFIG", "")
	for _, dir := range []string{"disk/now", "data"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(home, "disk", "now"), filepath.Join(home, "now")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", home+"/now/../data")
	key := filepath.Join(paths.Data(), "grants.key")
	if err := os.WriteFile(key, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	if at, verr := g.Check("path", key); verr == nil || verr.Code != "core.mcp.path.protected" {
		t.Errorf("a caller names %s (%v)", at, verr)
	}
}
