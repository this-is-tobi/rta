package kv

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const storePass = "correct horse battery staple"

// person is a request somebody at a terminal makes with the passphrase, and
// nobody the same request from a program that has none and cannot be asked.
func person(values map[string]any) plugin.Request {
	if values == nil {
		values = map[string]any{}
	}
	values["passphrase"] = storePass
	return cliReq(values)
}

func nobody(values map[string]any) plugin.Request { return cliReq(values) }

func run(t *testing.T, h plugin.Handler, r plugin.Request) view.View {
	t.Helper()
	v, err := h(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func body(t *testing.T, h plugin.Handler, r plugin.Request) string {
	t.Helper()
	return run(t, h, r).(view.Text).Body
}

func refusal(t *testing.T, h plugin.Handler, r plugin.Request) *view.Error {
	t.Helper()
	v, err := h(context.Background(), r)
	var verr *view.Error
	if !errors.As(err, &verr) {
		t.Fatalf("want a refusal, got %v and %v", v, err)
	}
	return verr
}

// twoSecrets is a store holding a-token, exposed, and vault, not.
func twoSecrets(t *testing.T) {
	t.Helper()
	setup(t)
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-1"}))
	run(t, runSet, person(map[string]any{"key": "vault", "value": "root"}))
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}}))
}

// opensWithNothing is the value a program with no passphrase gets for key, or
// the code it is refused with.
func opensWithNothing(t *testing.T, key string) string {
	t.Helper()
	v, err := runGet(context.Background(), nobody(map[string]any{"key": key}))
	if err != nil {
		var verr *view.Error
		if !errors.As(err, &verr) {
			t.Fatal(err)
		}
		return verr.Code
	}
	return v.(view.Text).Body
}

func TestAnExposedEntryOpensWithNoPassphraseAndNoOtherDoes(t *testing.T) {
	locks := map[string]struct {
		lock func(t *testing.T) map[string]any
		code string
	}{
		"a passphrase": {
			lock: func(*testing.T) map[string]any { return map[string]any{"passphrase": storePass} },
			code: "kv.passphrase.missing",
		},
		"a key with a passphrase, named by the environment": {
			lock: func(t *testing.T) map[string]any {
				t.Setenv(identityEnv, writeLockedSSHKey(t, t.TempDir(), "id_locked", storePass))
				return map[string]any{"identity": os.Getenv(identityEnv), "passphrase": storePass}
			},
			code: "kv.identity.locked",
		},
		"a key that is not there": {
			lock: func(t *testing.T) map[string]any {
				t.Setenv(identityEnv, filepath.Join(t.TempDir(), "gone"))
				key, _ := writeSSHKeypair(t, t.TempDir(), "id_plain")
				return map[string]any{"identity": key}
			},
			code: "kv.identity.unreadable",
		},
	}
	for name, l := range locks {
		t.Run(name, func(t *testing.T) {
			setup(t)
			lock := l.lock(t)
			with := func(values map[string]any) plugin.Request { return cliReq(values).With(lock) }
			run(t, runSet, with(map[string]any{"key": "a-token", "value": "tok-1"}))
			run(t, runSet, with(map[string]any{"key": "vault", "value": "root"}))
			if got := opensWithNothing(t, "a-token"); got != l.code {
				t.Fatalf("before exposing it: %q, want %q", got, l.code)
			}
			run(t, runExpose, with(map[string]any{"key": []string{"a-token"}}))

			if got := opensWithNothing(t, "a-token"); got != "tok-1" {
				t.Errorf("a-token = %q, want its value", got)
			}
			if got := opensWithNothing(t, "vault"); got != l.code {
				t.Errorf("vault = %q, want %q", got, l.code)
			}
			env := run(t, runEnv, nobody(map[string]any{"key": []string{"a-token"}})).(view.Text)
			if env.Body != "export A_TOKEN='tok-1'" || env.Syntax != "shell" {
				t.Errorf("kv env = %q in %q", env.Body, env.Syntax)
			}
			if got, verr := Reveal("a-token"); verr != nil || got != "tok-1" {
				t.Errorf("a profile's credential = %q, %v", got, verr)
			}
			if _, verr := Reveal("vault"); verr == nil || verr.Code != l.code {
				t.Errorf("a profile's credential that is not exposed: %v, want %s", verr, l.code)
			}
			// One that is and one that is not is a call for the store.
			if verr := refusal(t, runEnv, nobody(map[string]any{"key": []string{"a-token", "vault"}})); verr.Code != l.code {
				t.Errorf("kv env of both = %v, want %s", verr, l.code)
			}
			// And no key at all is every key.
			if verr := refusal(t, runEnv, nobody(nil)); verr.Code != l.code {
				t.Errorf("kv env of everything = %v, want %s", verr, l.code)
			}
		})
	}
}

// Every way an entry changes reaches the program that reads it, with no step of
// its own to forget.
func TestEveryWriteReachesTheExposedCopy(t *testing.T) {
	t.Run("set", func(t *testing.T) {
		twoSecrets(t)
		got := body(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"}))
		if !strings.Contains(got, "also updated in the exposed copy") {
			t.Errorf("the receipt does not say the exposed copy changed too: %q", got)
		}
		if got := opensWithNothing(t, "a-token"); got != "tok-2" {
			t.Errorf("a-token = %q, want tok-2", got)
		}
	})
	t.Run("set of another entry", func(t *testing.T) {
		twoSecrets(t)
		got := body(t, runSet, person(map[string]any{"key": "vault", "value": "root-2"}))
		if strings.Contains(got, "exposed") {
			t.Errorf("the receipt of an entry that is not exposed talks of it: %q", got)
		}
		if got := opensWithNothing(t, "a-token"); got != "tok-1" {
			t.Errorf("a-token = %q, want tok-1", got)
		}
	})
	t.Run("edit", func(t *testing.T) {
		twoSecrets(t)
		stubEditor(t, replaceWith("tok-edited"))
		if _, err := cliEdit(t, "a-token"); err != nil {
			t.Fatal(err)
		}
		canPrompt = func(plugin.Request) bool { return false }
		if got := opensWithNothing(t, "a-token"); got != "tok-edited" {
			t.Errorf("a-token = %q, want the edited value", got)
		}
	})
	t.Run("rename", func(t *testing.T) {
		twoSecrets(t)
		run(t, runRename, person(map[string]any{"key": "a-token", "new-name": "ci/token"}))
		if got := opensWithNothing(t, "ci/token"); got != "tok-1" {
			t.Errorf("ci/token = %q, want the value it was exposed with", got)
		}
		if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
			t.Errorf("a-token = %q after it was renamed", got)
		}
	})
	t.Run("restore of an earlier value", func(t *testing.T) {
		twoSecrets(t)
		run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"}))
		run(t, runRestore, person(map[string]any{"key": "a-token", "revision": 1}))
		if got := opensWithNothing(t, "a-token"); got != "tok-1" {
			t.Errorf("a-token = %q, want the restored value", got)
		}
	})
	t.Run("rm, and restore", func(t *testing.T) {
		twoSecrets(t)
		if got := body(t, runRemove, person(map[string]any{"key": "a-token"})); !strings.Contains(got, "was exposed, and is not any more") {
			t.Errorf("the receipt does not say it is no longer exposed: %q", got)
		}
		if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
			t.Errorf("a-token = %q after it was removed", got)
		}
		run(t, runRestore, person(map[string]any{"key": "a-token"}))
		if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
			t.Errorf("a-token = %q: bringing an entry back exposed it, and nobody asked for that", got)
		}
	})
	t.Run("rm, and set again", func(t *testing.T) {
		twoSecrets(t)
		run(t, runRemove, person(map[string]any{"key": "a-token", "purge": true}))
		run(t, runSet, person(map[string]any{"key": "a-token", "value": "another secret"}))
		if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
			t.Errorf("a-token = %q: a new secret under an old name was exposed by the old one's choice", got)
		}
	})
	t.Run("rekey", func(t *testing.T) {
		twoSecrets(t)
		key, _ := writeSSHKeypair(t, t.TempDir(), "id_new")
		run(t, runRekey, person(map[string]any{"only": true, "recipient": []string{key}}))
		if got := opensWithNothing(t, "a-token"); got != "tok-1" {
			t.Errorf("a-token = %q after the lock changed", got)
		}
		if got := opensWithNothing(t, "vault"); got != "kv.identity.required" {
			t.Errorf("vault = %q after the lock changed", got)
		}
	})
	t.Run("the TUI's credential action", func(t *testing.T) {
		twoSecrets(t)
		t.Setenv(passphraseEnv, storePass)
		if _, verr := Store("new", "v", "", "typed"); verr != nil {
			t.Fatal(verr)
		}
		t.Setenv(passphraseEnv, "")
		if got := opensWithNothing(t, "a-token"); got != "tok-1" {
			t.Errorf("a-token = %q", got)
		}
	})
}

// Taking an entry back asks for nothing and is done when it returns, and nothing
// that writes the store afterwards undoes it, although the store still holds the
// mark until somebody opens it.
func TestUnexposeIsAtOnceAndStaysDone(t *testing.T) {
	for name, values := range map[string]map[string]any{
		"one": {"key": []string{"a-token"}},
		"all": {"all": true},
	} {
		t.Run(name, func(t *testing.T) {
			twoSecrets(t)
			run(t, runUnexpose, nobody(values))
			if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
				t.Fatalf("a-token = %q after it was locked again", got)
			}
			if fileExists(exposedPath()) {
				t.Error("the copy is still there with nothing left in it")
			}
			run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"}))
			if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
				t.Errorf("a-token = %q: a write brought it back", got)
			}
		})
	}
}

func TestUnexposeLeavesTheOthersExposed(t *testing.T) {
	twoSecrets(t)
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}}))
	run(t, runUnexpose, nobody(map[string]any{"key": []string{"a-token"}}))
	if got := opensWithNothing(t, "vault"); got != "root" {
		t.Errorf("vault = %q, want it still exposed", got)
	}
	// Until the store is next opened the mark is all that is left of the choice,
	// and then it is gone too.
	run(t, runList, person(nil))
	if marks := storedMarks(t); !slices.Equal(marks, []string{"vault"}) {
		t.Errorf("the store marks %v, want vault alone", marks)
	}
}

// A name mistyped here is an entry its owner would believe locked.
func TestUnexposeSaysWhatItDidNotFind(t *testing.T) {
	twoSecrets(t)
	got := body(t, runUnexpose, nobody(map[string]any{"key": []string{"a-tokn"}}))
	if !strings.Contains(got, "a-tokn is not exposed") || !strings.Contains(got, "a-token") {
		t.Errorf("got %q, want the miss and the name that was meant", got)
	}
	if got := opensWithNothing(t, "a-token"); got != "tok-1" {
		t.Errorf("a-token = %q", got)
	}
}

func storedMarks(t *testing.T) []string {
	t.Helper()
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	var out []string
	for _, marks := range s.Exposed {
		for name := range marks {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// The copy is encrypted to a public key, so any program running as the person can
// write one. A name it adds is not a choice anybody made, and is never filled.
func TestANameWrittenIntoTheCopyIsNeverFilled(t *testing.T) {
	twoSecrets(t)
	key, err := loadCopyKey()
	if err != nil {
		t.Fatal(err)
	}
	c, err := readCopy(key)
	if err != nil {
		t.Fatal(err)
	}
	c.Entries["vault"] = exposedEntry{Value: []byte("bait")}
	if err := writeCopy(key, *c); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]func(){
		"a read":  func() { run(t, runList, person(nil)) },
		"a write": func() { run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"})) },
	} {
		h()
		if got := opensWithNothing(t, "vault"); got == "root" {
			t.Fatalf("after %s the copy holds an entry nobody exposed", name)
		}
	}
	if got := opensWithNothing(t, "vault"); got != "kv.passphrase.missing" {
		t.Errorf("vault = %q, want it out of the copy", got)
	}
}

// staleStore puts back a store the copy was not made from, as a restored backup
// or a synced folder does: a-token is tok-1 again and the copy says tok-2.
func staleStore(t *testing.T) {
	t.Helper()
	twoSecrets(t)
	old, err := os.ReadFile(storePath())
	if err != nil {
		t.Fatal(err)
	}
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"}))
	if err := atomicfile.Write(storePath(), old, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestACopyOfAnotherStoreIsRefusedUntilTheStoreIsOpened(t *testing.T) {
	opens := map[string]func(t *testing.T){
		"kv list":     func(t *testing.T) { run(t, runList, person(nil)) },
		"kv show":     func(t *testing.T) { run(t, runShow, person(map[string]any{"key": "vault"})) },
		"kv overview": func(t *testing.T) { run(t, runOverview, person(nil)) },
		"kv expose":   func(t *testing.T) { run(t, runExpose, person(nil)) },
		"the TUI's unlock": func(t *testing.T) {
			if verr := StartSession(storePass, time.Hour); verr != nil {
				t.Fatal(verr)
			}
			forgetSession()
		},
	}
	for name, open := range opens {
		t.Run(name, func(t *testing.T) {
			staleStore(t)
			verr := refusal(t, runGet, nobody(map[string]any{"key": "a-token"}))
			if verr.Code != "kv.exposed.stale" || !strings.Contains(verr.Hint, "rta kv expose") {
				t.Fatalf("want kv.exposed.stale with what repairs it, got %+v", verr)
			}
			if _, verr := RevealForServer("a-token"); verr == nil || verr.Code != "kv.exposed.stale" {
				t.Errorf("a server's credential from the stale copy: %v", verr)
			}
			if tbl := run(t, runExposed, nobody(nil)).(view.Table); len(tbl.Warnings) != 1 || len(tbl.Rows) != 1 {
				t.Errorf("kv exposed over a stale copy: %+v", tbl)
			}
			open(t)
			if got := opensWithNothing(t, "a-token"); got != "tok-1" {
				t.Errorf("a-token = %q after the store was opened, want what the store holds", got)
			}
		})
	}
}

// An older rta drops the marks it does not know. What it leaves is refused, and
// the choice is made again rather than guessed.
func TestAStoreWrittenWithoutTheMarksExposesNothing(t *testing.T) {
	twoSecrets(t)
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	marks := s.Exposed
	s.Exposed = nil
	recipients, _, _, verr := writeKeys(req(nil, false), nil)
	if verr != nil {
		t.Fatal(verr)
	}
	// As that rta writes it: the store alone.
	key, copied := exposedIdentity(), exposedPath()
	for _, p := range []string{key, copied} {
		if err := os.Rename(p, p+".aside"); err != nil {
			t.Fatal(err)
		}
	}
	if _, verr := saveTo(context.Background(), plugin.SurfaceCLI, s, recipients, nil); verr != nil {
		t.Fatal(verr)
	}
	for _, p := range []string{key, copied} {
		if err := os.Rename(p+".aside", p); err != nil {
			t.Fatal(err)
		}
	}
	if len(marks) != 1 {
		t.Fatalf("the store held marks for %d copies", len(marks))
	}
	if got := opensWithNothing(t, "a-token"); got != "kv.exposed.stale" {
		t.Errorf("a-token = %q, want the stale copy refused", got)
	}
	run(t, runList, person(nil))
	if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
		t.Errorf("a-token = %q, want nothing exposed", got)
	}
}

func TestAStoreFromANewerRtaIsRefused(t *testing.T) {
	setup(t)
	_, verr := decodeStore([]byte(fmt.Sprintf(`{"version":%d,"entries":{}}`, storeVersion+1)))
	if verr == nil || verr.Code != "kv.store.newer" || !strings.Contains(verr.Hint, "update rta") {
		t.Fatalf("want kv.store.newer saying to update, got %+v", verr)
	}
}

// A store synced to another machine, or restored on one, exposes nothing there,
// and what each machine exposes is its own.
func TestWhatIsExposedIsOneMachinesChoice(t *testing.T) {
	twoSecrets(t)
	here := os.Getenv("RTA_CONFIG")
	hereData := os.Getenv("RTA_DATA_DIR")
	store, err := os.ReadFile(storePath())
	if err != nil {
		t.Fatal(err)
	}
	// The other machine: its own config directory, and the synced store alone.
	there := filepath.Join(t.TempDir(), "config.yaml")
	thereData := t.TempDir()
	on := func(cfg, data string) { t.Setenv("RTA_CONFIG", cfg); t.Setenv("RTA_DATA_DIR", data) }
	on(there, thereData)
	if err := atomicfile.Write(storePath(), store, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
		t.Fatalf("a-token = %q on a machine that exposed nothing", got)
	}
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}}))
	if got := opensWithNothing(t, "vault"); got != "root" {
		t.Errorf("vault = %q where it was exposed", got)
	}
	if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
		t.Errorf("a-token = %q on the machine that exposed another entry", got)
	}
	// Synced back: the first machine's choice survived the other one's write.
	if store, err = os.ReadFile(storePath()); err != nil {
		t.Fatal(err)
	}
	on(here, hereData)
	if err := atomicfile.Write(storePath(), store, 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, runList, person(nil))
	if got := opensWithNothing(t, "a-token"); got != "tok-1" {
		t.Errorf("a-token = %q where it was exposed", got)
	}
	if got := opensWithNothing(t, "vault"); got != "kv.passphrase.missing" {
		t.Errorf("vault = %q where it was not", got)
	}
}

// Two data directories under one config directory share the copy's key, and what
// one of them does leaves the other's choice alone.
func TestTwoStoresUnderOneConfigKeepTheirOwnChoices(t *testing.T) {
	twoSecrets(t)
	first := os.Getenv("RTA_DATA_DIR")
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "other"}))
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}}))
	run(t, runUnexpose, nobody(map[string]any{"all": true}))
	run(t, runSet, person(map[string]any{"key": "b", "value": "v"}))
	if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
		t.Errorf("a-token = %q in the store that locked it again", got)
	}
	t.Setenv("RTA_DATA_DIR", first)
	if got := opensWithNothing(t, "a-token"); got != "tok-1" {
		t.Errorf("a-token = %q in the store that did not", got)
	}
}

// What an agent is told, and what its calls do to the files, are what they were
// before anything could be exposed.
func TestAnAgentIsNotToldWhichEntriesOpen(t *testing.T) {
	twoSecrets(t)
	t.Setenv(passphraseEnv, storePass)
	mcp := func(values map[string]any) plugin.Request {
		return plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceMCP).With(map[string]any{"passphrase": storePass})
	}
	calls := map[string]struct {
		h plugin.Handler
		r plugin.Request
	}{
		"kv.list":     {runList, mcp(nil)},
		"kv.show":     {runShow, mcp(map[string]any{"key": "a-token"})},
		"kv.status":   {runStatus, mcp(nil)},
		"kv.overview": {runOverview, mcp(map[string]any{"detail": true})},
		"kv.set":      {runSet, mcp(map[string]any{"key": "a-token", "value": "tok-2"})},
		"kv.rename":   {runRename, mcp(map[string]any{"key": "a-token", "new-name": "b-token"})},
		"kv.rm":       {runRemove, mcp(map[string]any{"key": "b-token"})},
	}
	for _, id := range []string{"kv.list", "kv.show", "kv.status", "kv.overview", "kv.set", "kv.rename", "kv.rm"} {
		if got := fmt.Sprintf("%+v", run(t, calls[id].h, calls[id].r)); strings.Contains(strings.ToLower(got), "expose") {
			t.Errorf("%s tells an agent what is exposed: %s", id, got)
		}
	}
	for _, c := range Plugin().Capabilities {
		switch c.ID {
		case "kv.expose", "kv.unexpose", "kv.exposed":
			if !c.HumanOnly {
				t.Errorf("%s is a tool", c.ID)
			}
		default:
			if strings.Contains(strings.ToLower(c.Description+c.Agent+c.Summary), "expose") {
				t.Errorf("%s says to an agent that entries can be exposed", c.ID)
			}
		}
	}
}

// An agent's read of an exposed entry is still an agent's read: what it is
// refused with says what to run, as the operator's to run.
func TestARefusedReadOffersToExposeTheEntryAlone(t *testing.T) {
	twoSecrets(t)
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "run `rta kv expose vault` once at a terminal",
		plugin.SurfaceMCP: "to run `rta kv expose vault`",
	} {
		verr := refusal(t, runGet, plugin.NewRequest(map[string]any{"key": "vault"}, false, false).WithSurface(sf))
		if !strings.Contains(verr.Hint, want) {
			t.Errorf("%v: hint %q, want %q in it", sf, verr.Hint, want)
		}
	}
	for name, reveal := range map[string]func(string) (string, *view.Error){
		"Reveal": Reveal, "RevealForServer": RevealForServer, "RevealAs(CLI)": RevealAs(plugin.SurfaceCLI),
	} {
		if _, verr := reveal("vault"); verr == nil || strings.Count(verr.Hint, "rta kv expose vault") != 1 {
			t.Errorf("%s: %+v, want the command once", name, verr)
		}
	}
}

// files is every file of the two directories, with its bytes.
func files(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range []string{os.Getenv("RTA_DATA_DIR"), filepath.Dir(os.Getenv("RTA_CONFIG"))} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = string(data)
		}
	}
	return out
}

// Reading an exposed entry writes nothing, so it works where a container mounts
// the data directory read-only, and an agent's read stays a read whatever state
// the copy is in.
func TestReadingAnExposedEntryWritesNothing(t *testing.T) {
	twoSecrets(t)
	dir := os.Getenv("RTA_DATA_DIR")
	_ = os.Remove(filepath.Join(dir, "kv.lock"))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if got := opensWithNothing(t, "a-token"); got != "tok-1" {
		t.Errorf("a-token = %q from a directory nobody can write", got)
	}
	if tbl := run(t, runExposed, nobody(nil)).(view.Table); len(tbl.Rows) != 1 {
		t.Errorf("kv exposed from a directory nobody can write: %+v", tbl)
	}
	_ = os.Chmod(dir, 0o700)

	staleStore(t)
	before := files(t)
	mcp := plugin.NewRequest(map[string]any{"passphrase": storePass}, false, false).WithSurface(plugin.SurfaceMCP)
	run(t, runList, mcp)
	if after := files(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Error("an agent's list wrote the store or the copy")
	}
}

// A reader never meets the moment between the store's write and the copy's.
func TestReadingWhileTheEntryChangesAlwaysAnswers(t *testing.T) {
	twoSecrets(t)
	const writes = 25
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(done)
		for i := range writes {
			if _, err := runSet(context.Background(), person(map[string]any{"key": "a-token", "value": fmt.Sprintf("tok-%d", i)})); err != nil {
				t.Errorf("write %d: %v", i, err)
				return
			}
		}
	}()
	reads := 0
	for {
		select {
		case <-done:
			wg.Wait()
			if reads == 0 {
				t.Error("nothing was read while the entry was changing")
			}
			return
		default:
		}
		if got := opensWithNothing(t, "a-token"); !strings.HasPrefix(got, "tok-") {
			t.Fatalf("read %d answered %q", reads, got)
		}
		reads++
	}
}

func TestTheVariableAnEntryIsHandedOverAs(t *testing.T) {
	twoSecrets(t)
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}, "env": "GH_TOKEN"}))
	want := "export GH_TOKEN='tok-1'"
	for name, r := range map[string]plugin.Request{
		"from the copy":  nobody(map[string]any{"key": []string{"a-token"}}),
		"from the store": person(map[string]any{"key": []string{"a-token"}}),
		"with a prefix":  person(map[string]any{"key": []string{"a-token"}, "prefix": "APP_"}),
	} {
		if got := body(t, runEnv, r); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// It is the entry's, so it stays through what happens to the entry and to the
	// choice, until another is given.
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"}))
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}}))
	run(t, runRename, person(map[string]any{"key": "a-token", "new-name": "gh"}))
	if got := body(t, runEnv, nobody(map[string]any{"key": []string{"gh"}})); got != "export GH_TOKEN='tok-2'" {
		t.Errorf("after set, expose and rename: %q", got)
	}
	// The name's own is no choice, and follows the name.
	run(t, runExpose, person(map[string]any{"key": []string{"gh"}, "env": "GH"}))
	run(t, runRename, person(map[string]any{"key": "gh", "new-name": "forge"}))
	if got := body(t, runEnv, nobody(map[string]any{"key": []string{"forge"}})); got != "export FORGE='tok-2'" {
		t.Errorf("after its own name was given back and the entry renamed: %q", got)
	}
}

// A chosen variable is used as it was written, so the prefix that tells two names
// apart does nothing for it, and the way out is to choose another.
func TestTwoEntriesUnderAChosenVariableAreToldApartByAnother(t *testing.T) {
	twoSecrets(t)
	run(t, runExpose, person(map[string]any{"key": []string{"a-token"}, "env": "VAULT"}))
	both := map[string]any{"key": []string{"a-token", "vault"}}
	verr := refusal(t, runEnv, person(maps.Clone(both)))
	if verr.Code != "kv.env.collision" || !strings.Contains(verr.Hint, "`rta kv expose a-token --env <name>`") ||
		strings.Contains(verr.Hint, "prefix") {
		t.Errorf("at a terminal: %v (%s)", verr, verr.Hint)
	}
	// An agent is handed the names its keys give, which tell the two apart.
	if got := body(t, runEnv, person(maps.Clone(both)).WithSurface(plugin.SurfaceMCP)); got != "export A_TOKEN='tok-1'\nexport VAULT='root'" {
		t.Errorf("an agent is handed %q", got)
	}
}

func TestExposeRefusesWhatItCannotDo(t *testing.T) {
	twoSecrets(t)
	for name, c := range map[string]struct {
		values map[string]any
		code   string
	}{
		"a key that is not there":          {map[string]any{"key": []string{"nope"}}, "kv.notfound"},
		"one of two that is not there":     {map[string]any{"key": []string{"vault", "nope"}}, "kv.notfound"},
		"one variable for two":             {map[string]any{"key": []string{"a-token", "vault"}, "env": "X"}, "kv.expose.env"},
		"a variable no shell would take":   {map[string]any{"key": []string{"vault"}, "env": "A-B"}, "kv.expose.env"},
		"a variable that is a command":     {map[string]any{"key": []string{"vault"}, "env": "A=$(id)\nB"}, "kv.expose.env"},
		"a variable that opens on a digit": {map[string]any{"key": []string{"vault"}, "env": "1A"}, "kv.expose.env"},
	} {
		if verr := refusal(t, runExpose, person(c.values)); verr.Code != c.code {
			t.Errorf("%s: %v, want %s", name, verr, c.code)
		}
		if got := opensWithNothing(t, "vault"); got != "kv.passphrase.missing" {
			t.Fatalf("%s: vault = %q, want nothing exposed by a refused call", name, got)
		}
	}
	if verr := refusal(t, runExpose, nobody(map[string]any{"key": []string{"vault"}})); verr.Code != "kv.passphrase.missing" {
		t.Errorf("exposing without what opens the store: %v", verr)
	}
	run(t, runUnexpose, nobody(map[string]any{"all": true}))
	if verr := refusal(t, runExpose, nobody(nil)); verr.Code != "kv.expose.nokey" {
		t.Errorf("no key and nothing exposed: %v, want it said before anything is asked", verr)
	}
}

func TestADryRunExposesAndLocksNothing(t *testing.T) {
	twoSecrets(t)
	before := files(t)
	dry := func(values map[string]any) plugin.Request {
		return plugin.NewRequest(values, true, false).WithSurface(plugin.SurfaceCLI).With(map[string]any{"passphrase": storePass})
	}
	for name, got := range map[string]string{
		"expose":         body(t, runExpose, dry(map[string]any{"key": []string{"vault"}})),
		"expose, no key": body(t, runExpose, dry(nil)),
		"unexpose":       body(t, runUnexpose, dry(map[string]any{"key": []string{"a-token"}})),
		"unexpose all":   body(t, runUnexpose, dry(map[string]any{"all": true})),
		"set --expose":   body(t, runSet, dry(map[string]any{"key": "vault", "value": "x", "expose": true})),
	} {
		if !strings.HasPrefix(got, "would ") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if fmt.Sprint(files(t)) != fmt.Sprint(before) {
		t.Error("a dry run changed a file")
	}
}

func TestSetCanExposeWhatItSets(t *testing.T) {
	setup(t)
	got := body(t, runSet, person(map[string]any{"key": "ci", "value": "v1", "expose": true}))
	if !strings.Contains(got, "exposed ci") || !strings.Contains(got, "rta kv unexpose ci") {
		t.Errorf("the receipt does not say what was done and how it is undone: %q", got)
	}
	if got := opensWithNothing(t, "ci"); got != "v1" {
		t.Errorf("ci = %q", got)
	}
	// Never the value an entry already has: the TUI's session opens the store for
	// this call without asking, and that would expose a secret unseen.
	run(t, runSet, person(map[string]any{"key": "vault", "value": "root"}))
	verr := refusal(t, runSet, person(map[string]any{"key": "vault", "description": "d", "expose": true}))
	if verr.Code != "kv.set.expose" || !strings.Contains(verr.Hint, "rta kv expose vault") {
		t.Errorf("got %+v, want kv.set.expose and the command that does it", verr)
	}
	if got := opensWithNothing(t, "vault"); got != "kv.passphrase.missing" {
		t.Errorf("vault = %q", got)
	}
}

func TestTheReceiptCountsWhatItExposed(t *testing.T) {
	twoSecrets(t)
	for keys, want := range map[string]string{"vault": "can read it with", "a-token vault": "can read them with"} {
		if got := body(t, runExpose, person(map[string]any{"key": strings.Fields(keys)})); !strings.Contains(got, want) {
			t.Errorf("exposing %s says %q, want %q in it", keys, got, want)
		}
	}
}

func TestTheReceiptSaysWhenTheStoreIsOpenAnyway(t *testing.T) {
	twoSecrets(t)
	if got := body(t, runExpose, person(map[string]any{"key": []string{"vault"}})); !strings.Contains(got, "as locked as it was") {
		t.Errorf("a store locked with a passphrase nobody exported: %q", got)
	}
	t.Setenv(passphraseEnv, storePass)
	if got := body(t, runExpose, person(map[string]any{"key": []string{"vault"}})); strings.Contains(got, "as locked as it was") ||
		!strings.Contains(got, passphraseEnv) {
		t.Errorf("a store the environment opens is said to be locked: %q", got)
	}
}

func TestTheListAndThePagesSayWhatIsExposed(t *testing.T) {
	twoSecrets(t)
	tbl := run(t, runList, person(nil)).(view.Table)
	at := col(t, tbl, "Exposed")
	got := map[string]string{}
	for _, row := range tbl.Rows {
		got[row[0]] = row[at]
	}
	if got["a-token"] != "yes" || got["vault"] != "" {
		t.Errorf("the list says %v", got)
	}
	if got := showPairs(t, "a-token")["exposed"]; !strings.Contains(got, "A_TOKEN") {
		t.Errorf("kv show a-token: exposed = %q", got)
	}
	if got, there := showPairs(t, "vault")["exposed"]; there {
		t.Errorf("kv show vault: exposed = %q", got)
	}
	// Said by the pages that open nothing, too.
	for name, h := range map[string]plugin.Handler{"kv status": runStatus, "kv overview": runOverview} {
		line := ""
		for _, p := range run(t, h, nobody(nil)).(view.KeyValue).Pairs {
			if p.Key == "exposed" {
				line = p.Value
			}
		}
		if line != "1 — a-token" {
			t.Errorf("%s: exposed = %q", name, line)
		}
	}
	page := run(t, runExposed, nobody(nil)).(view.Table)
	if len(page.Rows) != 1 || page.Rows[0][0] != "a-token" || page.Rows[0][1] != "A_TOKEN" {
		t.Errorf("kv exposed = %v", page.Rows)
	}

	// And none of it once nothing is.
	run(t, runUnexpose, nobody(map[string]any{"all": true}))
	for _, c := range run(t, runList, person(nil)).(view.Table).Columns {
		if c.Name == "Exposed" {
			t.Error("a column for what no entry is")
		}
	}
	if page := run(t, runExposed, nobody(nil)).(view.Table); len(page.Rows) != 0 || page.Empty == "" {
		t.Errorf("kv exposed with nothing exposed = %+v", page)
	}
}

func TestExposedNamesCompleteWhileTheStoreIsShut(t *testing.T) {
	twoSecrets(t)
	r := plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceCompletion)
	if got := suggestKeys(context.Background(), r); len(got) != 1 || !strings.HasPrefix(got[0], "a-token\t") {
		t.Errorf("completion with the store shut = %q", got)
	}
	t.Setenv(passphraseEnv, storePass)
	if got := suggestKeys(context.Background(), r); len(got) != 2 {
		t.Errorf("completion with the store open = %q", got)
	}
}

func TestTheCopyAndItsKeyAreTheOwnersAlone(t *testing.T) {
	twoSecrets(t)
	for _, path := range []string{exposedPath(), exposedIdentity()} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v", path, info.Mode().Perm())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "tok-1") || strings.Contains(string(data), "a-token") {
			t.Errorf("%s holds an entry in the clear", path)
		}
	}
	if filepath.Dir(exposedPath()) == filepath.Dir(exposedIdentity()) {
		t.Error("the key is beside what it opens")
	}
}

// Nothing here is a reason a person cannot take an entry back, a file that was
// cut short or a key that is gone among them.
func TestEverythingCanBeLockedAgainWhateverStateTheFilesAreIn(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T){
		"a copy cut short": func(t *testing.T) {
			if err := os.WriteFile(exposedPath(), []byte("age-encryption.org/v1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a key that is gone": func(t *testing.T) {
			if err := os.Remove(exposedIdentity()); err != nil {
				t.Fatal(err)
			}
		},
		"a key that is not one": func(t *testing.T) {
			if err := os.WriteFile(exposedIdentity(), []byte("nothing\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			twoSecrets(t)
			spoil(t)
			for _, h := range []plugin.Handler{runExposed, runUnexpose} {
				verr := refusal(t, h, nobody(map[string]any{"key": []string{"a-token"}}))
				if !strings.Contains(verr.Hint, "rta kv unexpose --all") {
					t.Errorf("got %+v, want what does away with it", verr)
				}
			}
			// The store is none the worse, and what is exposed asks as the rest does.
			if got := opensWithNothing(t, "a-token"); got != "kv.passphrase.missing" {
				t.Errorf("a-token = %q", got)
			}
			run(t, runUnexpose, nobody(map[string]any{"all": true}))
			run(t, runExpose, person(map[string]any{"key": []string{"a-token"}}))
			if got := opensWithNothing(t, "a-token"); got != "tok-1" {
				t.Errorf("a-token = %q once exposed again", got)
			}
		})
	}
}

// A copy that cannot be written is not left holding a value that was replaced.
func TestACopyThatCannotBeWrittenDoesNotKeepTheOldValue(t *testing.T) {
	twoSecrets(t)
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	plan := s.settleExposed(plugin.SurfaceTUI)
	// A directory in the copy's place is one no file can be renamed onto.
	if err := os.Remove(exposedPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(exposedPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	plan.write(plugin.SurfaceTUI, s, s.digest)
	if plan.problem == nil || plan.after["a-token"] {
		t.Errorf("the plan says the copy was written: %+v", plan)
	}
	// Not fileExists, which answers no for a directory whatever became of it.
	if _, err := os.Lstat(exposedPath()); !os.IsNotExist(err) {
		t.Errorf("something is left in the copy's place: %v", err)
	}
	// As a warning, which opens the answer as a page: the TUI's footer holds one
	// line and shows nothing of an answer that has two.
	got := plan.receipt(plugin.SurfaceTUI, "a-token", "updated a-token")
	if got.Body != "updated a-token" || len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0].Message, "could not be written") {
		t.Errorf("the person is told %+v", got)
	}
	if got := plan.receipt(plugin.SurfaceMCP, "a-token", "updated a-token"); len(got.Warnings) != 0 {
		t.Errorf("an agent is told %+v", got)
	}
}

// The TUI's footer drops an answer of more than one line, and with it what the
// write did.
func TestTheTUIsReceiptsAreOneLine(t *testing.T) {
	twoSecrets(t)
	tui := func(values map[string]any) plugin.Request {
		values["passphrase"] = storePass
		return plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceTUI)
	}
	t.Cleanup(forgetSession)
	for _, c := range []struct {
		name string
		h    plugin.Handler
		r    plugin.Request
		want string
	}{
		{"expose", runExpose, tui(map[string]any{"key": "vault"}), "exposed vault"},
		{"set", runSet, tui(map[string]any{"key": "a-token", "value": "tok-2"}), "in the exposed copy too"},
		{"set and expose", runSet, tui(map[string]any{"key": "new", "value": "n-1", "expose": true}), "exposed new"},
		{"unexpose", runUnexpose, tui(map[string]any{"key": "vault"}), "vault is locked again"},
		{"rm", runRemove, tui(map[string]any{"key": "a-token", "purge": true}), "no longer exposed"},
	} {
		got := body(t, c.h, c.r)
		if !strings.Contains(got, c.want) || strings.Contains(got, "\n") || len(got) > 120 {
			t.Errorf("%s: %q (%d bytes), want one line of at most 120 saying %q", c.name, got, len(got), c.want)
		}
	}
}

func TestTheStampMovesWhenAnEntryIsLockedAgain(t *testing.T) {
	twoSecrets(t)
	before := StoreStamp()
	run(t, runUnexpose, nobody(map[string]any{"key": []string{"a-token"}}))
	if StoreStamp() == before {
		t.Error("a credential resolved from the copy is kept after the entry was locked again")
	}
}

// Before an entry is locked again, or changed, somebody asks what stops working:
// the profiles that name it, and the servers an AI client starts with it.
func TestTheStoreSaysWhichServersReadAnEntry(t *testing.T) {
	twoSecrets(t)
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Named by whoever wrote the file, and shown on a terminal.
	if err := os.WriteFile(filepath.Join(home, ".cursor", "mcp.json"), []byte(`{"mcpServers": {
		"argocd\u001b[31m": {"command": "rta", "args": ["kv", "exec", "T=a-token", "U=a-token", "vault", "--", "argocd-mcp"]},
		"docs": {"type": "http", "url": "https://mcp.example.com/", "headersHelper": "rta kv headers 'A: {vault}' 'B: {a-token}'"},
		"later": {"command": "rta", "args": ["kv", "exec", "vault", "--", "x"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("RTA_CONFIG"),
		[]byte("profiles:\n  prod:\n    plugins:\n      pg:\n        secrets:\n          password: kv:a-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	usedBy := func(h plugin.Handler, r plugin.Request) map[string]string {
		tbl := run(t, h, r).(view.Table)
		at, by := col(t, tbl, "Used By"), map[string]string{}
		for _, row := range tbl.Rows {
			by[row[0]] = row[at]
		}
		return by
	}
	const readers = `prod, "argocd\u001b[31m" in Cursor, docs in Cursor`
	if got := usedBy(runList, person(nil)); got["a-token"] != readers || got["vault"] != `"argocd\u001b[31m" in Cursor, docs in Cursor, later in Cursor` {
		t.Errorf("kv list: used by %v", got)
	}
	if got := usedBy(runExposed, nobody(nil))["a-token"]; got != readers {
		t.Errorf("kv exposed: used by %q, want %q", got, readers)
	}
	if got := showPairs(t, "a-token")["used by"]; got != readers {
		t.Errorf("kv show: used by %q, want %q", got, readers)
	}

	// Locking it again stops them, and their client says only that they failed.
	one, all := map[string]any{"key": []string{"a-token"}}, map[string]any{"all": true}
	for _, step := range []struct {
		values map[string]any
		dry    bool
	}{{one, true}, {all, true}, {one, false}, {all, false}} {
		r := nobody(step.values)
		r.DryRun = step.dry
		got := run(t, runUnexpose, r).(view.Text).Body
		if want := "\nno longer starts: \"argocd\\u001b[31m\" in Cursor\nno longer called with its header: docs in Cursor"; !strings.HasSuffix(got, want) {
			t.Errorf("unexpose %v, dry %v: %q does not end with %q", step.values, step.dry, got, want)
		}
		if !step.dry {
			run(t, runExpose, person(one))
		}
	}

	// Named once, however many of its entries go.
	both := map[string]any{"key": []string{"a-token", "vault"}}
	run(t, runExpose, person(both))
	if got := run(t, runUnexpose, nobody(both)).(view.Text).Body; !strings.HasSuffix(got,
		"\nno longer starts: \"argocd\\u001b[31m\" in Cursor, later in Cursor\nno longer called with its header: docs in Cursor") {
		t.Errorf("unexpose of both says %q", got)
	}

	// Nothing reads a store with nobody at a terminal once nothing is exposed.
	if got := usedBy(runList, person(nil)); got["a-token"] != "prod" || got["vault"] != "" {
		t.Errorf("kv list with nothing exposed: used by %v", got)
	}
}
