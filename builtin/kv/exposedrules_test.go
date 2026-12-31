package kv

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kept is the copy and its key as they are now, and puts them back: what a
// program that saved both files earlier can do.
func kept(t *testing.T) (putBack func()) {
	t.Helper()
	was := map[string][]byte{}
	for _, path := range []string{exposedPath(), exposedIdentity()} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		was[path] = data
	}
	return func() {
		t.Helper()
		for path, data := range was {
			if err := atomicfile.Write(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func rewrite(t *testing.T, change func(c *exposedCopy)) {
	t.Helper()
	key, err := loadCopyKey()
	if err != nil || key == nil {
		t.Fatal(key, err)
	}
	c, err := readCopy(key)
	if err != nil {
		t.Fatal(err)
	}
	change(c)
	if err := writeCopy(key, *c); err != nil {
		t.Fatal(err)
	}
}

// A key that was replaced leaves nothing behind it in the store: with the old two
// files put back, what they name would otherwise be filled again, with the value
// it has now.
func TestAReplacedKeyExposesNothingWhenItComesBack(t *testing.T) {
	for name, replace := range map[string]func(t *testing.T){
		"both files removed": func(t *testing.T) {
			for _, path := range []string{exposedPath(), exposedIdentity()} {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
		},
		"a key nothing can read, done away with": func(t *testing.T) {
			if err := os.WriteFile(exposedIdentity(), []byte("garbage"), 0o600); err != nil {
				t.Fatal(err)
			}
			run(t, runUnexpose, nobody(map[string]any{"all": true}))
		},
	} {
		for next, h := range map[string]func(){
			"one exposed again": func() { run(t, runExpose, person(map[string]any{"key": []string{"a-token"}})) },
			"the store opened":  func() { run(t, runList, person(nil)) },
		} {
			t.Run(name+", "+next, func(t *testing.T) {
				twoSecrets(t)
				run(t, runExpose, person(map[string]any{"key": []string{"vault"}}))
				putBack := kept(t)
				replace(t)
				h()
				putBack()
				run(t, runSet, person(map[string]any{"key": "vault", "value": "root-2"}))
				run(t, runList, person(nil))
				if got := opensWithNothing(t, "vault"); got != "kv.passphrase.missing" {
					t.Errorf("vault = %q through a key that was replaced", got)
				}
			})
		}
	}
}

// Whose marks another key's are is told by where they were made: a machine that
// syncs the store, or another config directory over the same data, keeps its own.
func TestAnotherPlacesChoiceOutlivesAReplacedKey(t *testing.T) {
	twoSecrets(t)
	here := os.Getenv("RTA_CONFIG")
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	run(t, runUnexpose, nobody(map[string]any{"all": true}))
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}}))
	orig := machineID
	t.Cleanup(func() { machineID = orig })
	machineID = func() string { return "another machine" }
	t.Setenv("RTA_CONFIG", here)
	if err := os.Remove(exposedIdentity()); err != nil {
		t.Fatal(err)
	}
	run(t, runUnexpose, nobody(map[string]any{"all": true}))
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}}))
	if got := storedMarks(t); !slices.Equal(got, []string{"a-token", "vault", "vault"}) {
		t.Errorf("the store marks %v, want each place's own choice", got)
	}
}

// Two config directories over one data directory, each with a key: the copy is one
// file, and a read under one leaves what the other exposed.
func TestAReadLeavesACopyItCannotOpen(t *testing.T) {
	twoSecrets(t)
	run(t, runUnexpose, nobody(map[string]any{"all": true}))
	run(t, runList, person(nil))
	here := os.Getenv("RTA_CONFIG")
	there := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", there)
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}}))
	t.Setenv("RTA_CONFIG", here)
	run(t, runList, person(nil))
	t.Setenv("RTA_CONFIG", there)
	if got := opensWithNothing(t, "vault"); got != "root" {
		t.Errorf("vault = %q after a listing under another config directory", got)
	}
	// A write there is not silent about it, whichever write it is.
	run(t, runRemove, person(map[string]any{"key": "a-token"}))
	t.Setenv("RTA_CONFIG", here)
	got := run(t, runRestore, person(map[string]any{"key": "a-token"})).(view.Text)
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "kv.exposed.unreadable" {
		t.Errorf("a write that did away with the copy says %+v", got)
	}
}

// A read that cannot bring the copy up to date leaves it as it was, refused.
func TestAReadThatCannotWriteTheCopyLeavesItStale(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: nothing is permission-denied")
	}
	staleStore(t)
	key, err := loadCopyKey()
	if err != nil {
		t.Fatal(err)
	}
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	s.reading = true
	plan := s.settleExposed(plugin.SurfaceCLI)
	before, err := os.ReadFile(exposedPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(exposedPath()), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(exposedPath()), 0o700) })
	plan.write(plugin.SurfaceCLI, s, s.digest)
	if err := os.Chmod(filepath.Dir(exposedPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(exposedPath()); !bytes.Equal(before, after) || key == nil {
		t.Error("the copy was changed or taken away")
	}
}

// With the store open to rta, what a program wrote into the copy counts for
// nothing, and opening the store writes over it.
func TestAValueWrittenIntoTheCopyLastsUntilTheStoreIsOpened(t *testing.T) {
	for name, forge := range map[string]func(e *exposedEntry){
		"a value":    func(e *exposedEntry) { e.Value = []byte("planted") },
		"a variable": func(e *exposedEntry) { e.Env = "PLANTED" },
	} {
		t.Run(name, func(t *testing.T) {
			twoSecrets(t)
			rewrite(t, func(c *exposedCopy) {
				e := c.Entries["a-token"]
				forge(&e)
				c.Entries["a-token"] = e
			})
			env := func(r plugin.Request) string { return body(t, runEnv, r) }
			const want = "export A_TOKEN='tok-1'"
			t.Setenv(passphraseEnv, storePass)
			if got := env(nobody(map[string]any{"key": []string{"a-token"}})); got != want {
				t.Errorf("with the store open: %s", got)
			}
			t.Setenv(passphraseEnv, "")
			run(t, runList, person(nil))
			if got := env(nobody(map[string]any{"key": []string{"a-token"}})); got != want {
				t.Errorf("once the store was opened: %s", got)
			}
		})
	}
}

// What kv env prints is evaluated by a shell, and the copy is a file any program
// running as the person can write.
func TestAVariableNoShellTakesIsNotPrinted(t *testing.T) {
	twoSecrets(t)
	rewrite(t, func(c *exposedCopy) {
		e := c.Entries["a-token"]
		e.Env = "X=1; echo INJECTED; Y"
		c.Entries["a-token"] = e
	})
	if got := body(t, runEnv, nobody(map[string]any{"key": []string{"a-token"}})); got != "export A_TOKEN='tok-1'" {
		t.Errorf("kv env = %q", got)
	}
}

// Neither a refusal nor a variable's name tells an agent which entries open.
func TestAnAgentsRefusalIsTheSameForAnExposedEntry(t *testing.T) {
	staleStore(t)
	said := map[string]string{}
	for _, k := range []string{"a-token", "vault"} {
		verr := refusal(t, runGet, plugin.NewRequest(map[string]any{"key": k}, false, false).WithSurface(plugin.SurfaceMCP))
		said[k] = strings.ReplaceAll(verr.Code+verr.Message+verr.Hint, k, "KEY")
	}
	if said["a-token"] != said["vault"] {
		t.Errorf("an agent is told %q of an exposed entry and %q of another", said["a-token"], said["vault"])
	}
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}, "env": "CHOSEN"}))
	got := body(t, runEnv, plugin.NewRequest(map[string]any{"key": []string{"a-token"}, "prefix": "my_"}, false, false).
		WithSurface(plugin.SurfaceMCP))
	if !strings.HasPrefix(got, "export MY_A_TOKEN=") {
		t.Errorf("an agent is handed %q", got)
	}
}

// The TUI's session answers for a new value and never for one the store has: with
// the entry exposed, kv.restore would put its earlier values in the copy.
func TestAWarmSessionExposesNoEntryThatWasThere(t *testing.T) {
	setup(t)
	t.Cleanup(forgetSession)
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-1"}))
	run(t, runSet, person(map[string]any{"key": "vault", "value": "root"}))
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}}))
	set := func(key string) plugin.Request {
		return plugin.NewRequest(map[string]any{"key": key, "value": "typed", "expose": true, "passphrase": storePass}, false, false).
			WithSurface(plugin.SurfaceTUI)
	}
	rememberSession(storePass)
	verr := refusal(t, runSet, set("vault"))
	if verr.Code != "kv.set.expose" || verr.Input != "expose" || !strings.Contains(verr.Hint, "`kv.expose`") {
		t.Errorf("got %+v", verr)
	}
	run(t, runSet, set("new"))
	run(t, runSet, set("a-token"))
	forgetSession()
	// Typed into this very form, it is the confirmation kv.expose asks for.
	run(t, runSet, set("vault"))
	if got := opensWithNothing(t, "vault"); got != "typed" {
		t.Errorf("vault = %q", got)
	}
}

// Locking an entry again waits for no one who is being asked something.
func TestUnexposeDoesNotWaitForSomebodyAtAPrompt(t *testing.T) {
	calls := map[string]struct {
		h plugin.Handler
		r plugin.Request
	}{
		"kv.rename": {runRename, cliReq(map[string]any{"key": "vault", "new-name": "safe"})},
		"kv.rm":     {runRemove, cliReq(map[string]any{"key": "vault"})},
		"kv.set":    {runSet, cliReq(map[string]any{"key": "vault", "value": "v"})},
		"a label for an entry not there yet, whose value is asked for": {runSet, cliReq(map[string]any{"key": "new", "description": "d"})},
		"kv.expose":  {runExpose, cliReq(map[string]any{"key": []string{"vault"}})},
		"a refresh":  {runExpose, cliReq(nil)},
		"kv.restore": {runRestore, cliReq(map[string]any{"key": "vault", "revision": 1})},
	}
	for name, c := range calls {
		t.Run(name, func(t *testing.T) {
			twoSecrets(t)
			run(t, runSet, person(map[string]any{"key": "vault", "value": "root-2"}))
			tm := newTerminal(t)
			tm.existing = storePass
			unexpose := func() {
				t.Helper()
				release, verr := lockStore()
				if verr != nil {
					t.Fatalf("the store is locked while a person is asked: %v", verr)
				}
				release()
			}
			ask, askValue := promptPassphrase, promptValue
			promptPassphrase = func() (string, error) { unexpose(); return ask() }
			promptValue = func(k string) ([]byte, bool, error) { unexpose(); return askValue(k) }
			run(t, c.h, c.r)
			if len(tm.events) == 0 {
				t.Fatal("nobody was asked anything")
			}
		})
	}
}

// The lock is given back while the value is typed, so what was written meanwhile is
// read before the store is.
func TestAWriteMadeWhileAValueIsTypedIsKept(t *testing.T) {
	twoSecrets(t)
	tm := newTerminal(t)
	tm.existing = storePass
	ask := promptValue
	promptValue = func(k string) ([]byte, bool, error) {
		run(t, runSet, person(map[string]any{"key": "new", "value": "first"}))
		return ask(k)
	}
	run(t, runSet, cliReq(map[string]any{"key": "new", "description": "d"}))
	s, verr := load(context.Background(), person(nil))
	if verr != nil {
		t.Fatal(verr)
	}
	if e := s.Entries["new"]; string(e.Value) != tm.value || len(e.Previous) != 1 || string(e.Previous[0].Value) != "first" {
		t.Errorf("new = %+v, want what was typed over the write made meanwhile", e)
	}
}

// And for a write that is under way it waits longer than another write would.
func TestUnexposeTakesTheStoresLock(t *testing.T) {
	twoSecrets(t)
	orig := unexposeWait
	t.Cleanup(func() { unexposeWait = orig })
	unexposeWait = 50 * time.Millisecond
	release, verr := lockStore()
	if verr != nil {
		t.Fatal(verr)
	}
	refused := refusal(t, runUnexpose, nobody(map[string]any{"key": []string{"a-token"}}))
	if refused.Code != "kv.store.lock" || !strings.Contains(refused.Hint, "again") {
		t.Errorf("got %+v", refused)
	}
	unexposeWait = orig
	time.AfterFunc(100*time.Millisecond, release)
	run(t, runUnexpose, nobody(map[string]any{"key": []string{"a-token"}}))
	if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
		t.Errorf("a-token = %q", got)
	}
}

// Calls that only look change nothing on disk, stale copy or not, and take no lock
// while nobody is writing: that is a file made and removed, which the directory's
// own date tells.
func TestAReadThatIsNoPersonsSettlesNothing(t *testing.T) {
	staleStore(t)
	before := files(t)
	dir, long := os.Getenv("RTA_DATA_DIR"), time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(dir, long, long); err != nil {
		t.Fatal(err)
	}
	if got := opensWithNothing(t, "a-token"); got != "kv.exposed.stale" {
		t.Errorf("a-token = %q", got)
	}
	if info, err := os.Stat(dir); err != nil || !info.ModTime().Equal(long) {
		t.Errorf("a file was made and removed in the data directory: %v, %v", info, err)
	}
	t.Setenv(passphraseEnv, storePass)
	dry := plugin.NewRequest(map[string]any{"passphrase": storePass}, true, false).WithSurface(plugin.SurfaceCLI)
	run(t, runList, dry)
	if _, verr := Reveal("a-token"); verr != nil {
		t.Fatal(verr)
	}
	run(t, runGet, plugin.NewRequest(map[string]any{"key": "a-token", "passphrase": storePass}, false, false).
		WithSurface(plugin.SurfaceMCP))
	if after := files(t); !sameFiles(before, after) {
		t.Errorf("the files changed: %v, then %v", before, after)
	}
}

func sameFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// The store read a moment ago is not the one to settle from once another write has
// been made.
func TestSettlingLeavesAWriteMadeSince(t *testing.T) {
	staleStore(t)
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-3"}))
	settleCopy(context.Background(), person(nil), s)
	if got := opensWithNothing(t, "a-token"); got != "tok-3" {
		t.Errorf("a-token = %q, want the last write's", got)
	}
}

func TestAWriteSaysWhatItCouldNotDoToTheCopy(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(t *testing.T)
		marks []string
	}{
		"the key cannot be read": {
			spoil: func(t *testing.T) {
				if err := os.WriteFile(exposedIdentity(), []byte("garbage"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			// Whose they are is not known, so they are left.
			marks: []string{"a-token"},
		},
		"the key is elsewhere": {
			spoil: func(t *testing.T) { t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml")) },
			marks: []string{"a-token"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			twoSecrets(t)
			c.spoil(t)
			got := run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"})).(view.Text)
			if len(got.Warnings) != 1 || got.Warnings[0].Code != "kv.exposed.key" {
				t.Errorf("the person is told %+v", got)
			}
			t.Setenv(passphraseEnv, storePass)
			if problem, verr := Store("fresh", "v", "", "profile:x"); verr != nil || problem == nil || problem.Code != "kv.exposed.key" {
				t.Errorf("the credential action is told %v and %v", problem, verr)
			}
			if marks := storedMarks(t); !slices.Equal(marks, c.marks) {
				t.Errorf("the store marks %v, want %v", marks, c.marks)
			}
		})
	}
}

func TestACopyFromANewerRtaIsNotRead(t *testing.T) {
	twoSecrets(t)
	key, err := loadCopyKey()
	if err != nil {
		t.Fatal(err)
	}
	c, err := readCopy(key)
	if err != nil {
		t.Fatal(err)
	}
	c.Version = copyVersion + 1
	plaintext, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := sealCopy(key, plaintext); err != nil {
		t.Fatal(err)
	}
	if verr := refusal(t, runExposed, nobody(nil)); verr.Code == "" {
		t.Error("a copy of a newer shape was read")
	}
}
