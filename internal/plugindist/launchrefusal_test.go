package plugindist

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/pkg/view"
)

// olderSays is what a plugin on an SDK too old for this rta does when it is started, which
// is how the host knows one (pluginhost's older).
const olderSays = "#!/bin/sh\necho 'This binary is a plugin. These are not meant to be executed directly.' >&2\nexit 1\n"

// A refusal the launch already coded reaches the operator as itself, from an
// install's verification and a manifest's generation alike. Describe re-coded
// every failed launch as plugin.declaration.unreadable, with a hint of its own,
// so a build that is too old for this rta was reported as a binary that cannot
// answer, and what replaces it was left unsaid.
func TestALaunchRefusalIsPassedOnAsItself(t *testing.T) {
	testData(t)
	script := filepath.Join(t.TempDir(), "rta-plugin-any")
	if err := os.WriteFile(script, []byte(olderSays), 0o755); err != nil {
		t.Fatal(err)
	}
	_, verr := Describe(context.Background(), script)
	if verr == nil || verr.Code != pluginhost.CodeOlder || !strings.Contains(verr.Hint, "`rta plugin index update`") {
		t.Fatalf("Describe = %v, want the launch's own %s and what brings a newer build", verr, pluginhost.CodeOlder)
	}
	// This one is not installed, and an upgrade looks at what is.
	if strings.Contains(verr.Hint, "rta plugin upgrade") {
		t.Errorf("the hint is %q, for a build that is not installed", verr.Hint)
	}
}

// What a build declared when it ran here once does not say that it runs now. An install
// took it for the launch that is to verify the build, and one that is too old for this rta
// was installed, and refused by the first call to it.
func TestAnInstallStartsWhatItIsAboutToInstall(t *testing.T) {
	testData(t)
	before, older := ranOnceAndIsTooOldNow(t)
	repo := gitFixture(t, map[string]string{"hello": claiming(t, older, "0.1.0")})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatal(verr)
	}
	if err := os.Remove(before); err != nil {
		t.Fatal(err)
	}
	if _, verr := Remove("hello"); verr != nil {
		t.Fatal(verr)
	}
	if r, verr := Install(context.Background(), "hello"); verr == nil || verr.Code != pluginhost.CodeOlder {
		t.Errorf("got %v, want the %s refusal of a build that does not run (%s)", verr, pluginhost.CodeOlder, r.Digest)
	}
	if left := ReadLock(); len(left) != 0 {
		t.Errorf("recorded as installed: %+v", left)
	}
}

// ranOnceAndIsTooOldNow is a build that answers for as long as the file at before is there,
// as one does until rta is upgraded.
func ranOnceAndIsTooOldNow(t *testing.T) (before, build string) {
	t.Helper()
	before, build = filepath.Join(t.TempDir(), "before"), filepath.Join(t.TempDir(), "older")
	says := strings.Replace(olderSays, "\n", "\n[ -e '"+before+"' ] && exec '"+hello(t)+"'\n", 1)
	for path, content := range map[string]string{before: "", build: says} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return before, build
}

// An installed build that is too old to run is replaced as any other: what it declared is
// remembered from when it ran, so the new build is compared with that and the old one is
// not started. Where it is not remembered, the refusal's own hint would name the upgrade
// that has just been refused, so what is said is how to replace a build that nothing can
// be read of.
func TestABuildTooOldToRunIsReplacedByAnUpgrade(t *testing.T) {
	testData(t)
	before, older := ranOnceAndIsTooOldNow(t)
	repo := gitFixture(t, map[string]string{"hello": claiming(t, older, "0.1.0")})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatal(verr)
	}
	if err := os.Remove(before); err != nil {
		t.Fatal(err)
	}
	claims(t, repo, claiming(t, hello(t), "0.2.0"))

	remembered := filepath.Join(paths.Data(), "plugin-cache")
	if err := os.Rename(remembered, remembered+".aside"); err != nil {
		t.Fatal(err)
	}
	_, verr := Upgrade(context.Background(), "hello")
	if verr == nil || verr.Code != "plugin.upgrade.old" || !strings.Contains(verr.Message, "0.98.0") {
		t.Fatalf("got %v, want plugin.upgrade.old saying what it is too old for", verr)
	}
	if !strings.Contains(verr.Hint, "`rta plugin rm hello`") || strings.Contains(verr.Hint, "upgrade") {
		t.Errorf("the hint is not the way out of here: %q", verr.Hint)
	}

	if err := os.RemoveAll(remembered); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(remembered+".aside", remembered); err != nil {
		t.Fatal(err)
	}
	up, verr := Upgrade(context.Background(), "hello")
	if verr != nil || up.Digest != sha256Of(t, hello(t)) || up.UpToDate {
		t.Fatalf("the upgrade came to %+v, %v", up, verr)
	}
}

// A name where a program was wanted is told apart from a program that ran and
// could not answer. `rta plugin doc pg` is the mistake of anyone who has
// installed pg, and its refusal explained how rta learns a declaration — true,
// and about a binary that ran — instead of saying what the argument is.
func TestANameWhereAProgramIsWantedSaysWhatIsWanted(t *testing.T) {
	testData(t)
	for _, path := range []string{"hello", filepath.Join(t.TempDir(), "rta-plugin-absent")} {
		_, verr := Describe(context.Background(), path)
		if verr == nil || verr.Code != "plugin.declaration.unreadable" {
			t.Fatalf("Describe(%q) = %v, want plugin.declaration.unreadable", path, verr)
		}
		if !strings.Contains(verr.Hint, "executable itself") || !strings.Contains(verr.Hint, "rta-plugin-<name>") {
			t.Errorf("Describe(%q) hint %q does not say what the argument is", path, verr.Hint)
		}
	}
}

// Anything the launch did not code is still the caller's to name.
func TestALaunchFailureWithNoCodeIsNamedByItsCaller(t *testing.T) {
	testData(t)
	_, verr := Describe(context.Background(), filepath.Join(t.TempDir(), "rta-plugin-absent"))
	if verr == nil || verr.Code != "plugin.declaration.unreadable" {
		t.Fatalf("Describe = %v, want plugin.declaration.unreadable", verr)
	}
}

// Nor is such a build up to date where its index has no other, which is how an index is found
// that has not been updated since rta was. What rta remembers of the build says nothing of that.
func TestABuildTooOldToRunIsNotUpToDate(t *testing.T) {
	testData(t)
	before, older := ranOnceAndIsTooOldNow(t)
	repo := gitFixture(t, map[string]string{"hello": claiming(t, older, "0.1.0")})
	if verr := AddIndex(context.Background(), "lab", repo); verr != nil {
		t.Fatal(verr)
	}
	if _, verr := Install(context.Background(), "hello"); verr != nil {
		t.Fatal(verr)
	}
	if err := os.Remove(before); err != nil {
		t.Fatal(err)
	}
	for name, upgrade := range map[string]func() *view.Error{
		"an upgrade": func() *view.Error { _, verr := Upgrade(context.Background(), "hello"); return verr },
		"a sweep":    func() *view.Error { return UpgradeAll(context.Background(), "", nil)[0].Problem },
	} {
		verr := upgrade()
		if verr == nil || verr.Code != pluginhost.CodeOlder {
			t.Fatalf("%s: %v, want %s", name, verr, pluginhost.CodeOlder)
		}
		if !strings.Contains(verr.Hint, "`rta plugin index update`") || strings.Contains(verr.Hint, "plugin upgrade") {
			t.Errorf("%s: the hint is not the way out of here: %q", name, verr.Hint)
		}
	}
}
