package kv

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/pkg/view"
)

func handed(t *testing.T, keys ...string) map[string]Handed {
	t.Helper()
	got, verr := HandOver(context.Background(), keys, func(key string) string { return "rta kv exec " + key })
	if verr != nil {
		t.Fatal(verr)
	}
	return got
}

func notHanded(t *testing.T, keys ...string) *view.Error {
	t.Helper()
	got, verr := HandOver(context.Background(), keys, func(key string) string { return "rta kv exec " + key })
	if verr == nil {
		t.Fatalf("handed over %v", got)
	}
	return verr
}

func TestAProgramIsHandedExposedEntriesAndNoOther(t *testing.T) {
	twoSecrets(t)
	got := handed(t, "a-token")
	if e := got["a-token"]; string(e.Value) != "tok-1" || e.Variable != "A_TOKEN" || len(got) != 1 {
		t.Errorf("handed %v, want a-token alone, as A_TOKEN", got)
	}
	verr := notHanded(t, "a-token", "vault")
	if verr.Code != "kv.notexposed" || !strings.Contains(verr.Message, "vault is not exposed") || strings.Contains(verr.Message, "a-token") {
		t.Errorf("refused with %v, want vault named and a-token not", verr)
	}
	if !strings.Contains(verr.Hint, "rta kv expose vault") {
		t.Errorf("the hint does not say how to expose it: %q", verr.Hint)
	}
	// A client starts a server with a short environment, and rta then looks in
	// another directory than the one the person's shell names.
	if !strings.Contains(verr.Hint, exposedPath()) {
		t.Errorf("the hint does not name the file that was looked in: %q", verr.Hint)
	}
}

// A command line that hands a secret over can come from somebody else: a server
// declared by a repository. What it can name is what a person chose, whether the
// store would open here or not.
func TestAStoreThatOpensByItselfHandsOverNoMore(t *testing.T) {
	twoSecrets(t)
	t.Setenv(passphraseEnv, storePass)
	if got := opensWithNothing(t, "vault"); got != "root" {
		t.Fatalf("the store does not open from the environment: %q", got)
	}
	if verr := notHanded(t, "vault"); verr.Code != "kv.notexposed" {
		t.Errorf("refused with %v", verr)
	}
	if got := string(handed(t, "a-token")["a-token"].Value); got != "tok-1" {
		t.Errorf("a-token = %q", got)
	}
}

func TestAPersonAtATerminalHandsOverAnyEntry(t *testing.T) {
	twoSecrets(t)
	asked := stubPrompt(t, storePass)
	got := handed(t, "vault", "a-token")
	if string(got["vault"].Value) != "root" || got["vault"].Variable != "VAULT" || string(got["a-token"].Value) != "tok-1" {
		t.Errorf("handed %v", got)
	}
	if *asked != 1 {
		t.Errorf("asked for the passphrase %d times", *asked)
	}
	if verr := notHanded(t, "vualt"); verr.Code != "kv.notfound" || !strings.Contains(verr.Hint, "did you mean vault?") {
		t.Errorf("a mistyped key is refused with %v", verr)
	}
}

func TestACopyThatCannotAnswerHandsOverNothing(t *testing.T) {
	twoSecrets(t)
	before, err := os.ReadFile(storePath())
	if err != nil {
		t.Fatal(err)
	}
	run(t, runSet, person(map[string]any{"key": "a-token", "value": "tok-2"}))
	if err := os.WriteFile(storePath(), before, 0o600); err != nil {
		t.Fatal(err)
	}
	if verr := notHanded(t, "a-token"); verr.Code != "kv.exposed.stale" {
		t.Errorf("a copy of another version of the store: %v", verr)
	}
	// Nothing will bring it up to date for an entry it does not have.
	if verr := notHanded(t, "vault"); verr.Code != "kv.notexposed" {
		t.Errorf("an entry the old copy does not hold: %v", verr)
	}
	if err := os.WriteFile(exposedPath(), []byte("not one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if verr := notHanded(t, "a-token"); verr.Code != "kv.exposed.unreadable" {
		t.Errorf("a copy nothing can read: %v", verr)
	}
}

func TestTheRefusalSaysWhenThereIsNoStoreWhereItLooked(t *testing.T) {
	setup(t)
	verr := notHanded(t, "a-token")
	if verr.Code != "kv.notexposed" || !strings.Contains(verr.Message, "no store at "+storePath()) {
		t.Errorf("refused with %v", verr)
	}
	if !strings.Contains(verr.Hint, "RTA_DATA_DIR") {
		t.Errorf("the hint does not say what moves the store: %q", verr.Hint)
	}
}

func TestAProgramIsGivenWhatItsLineNamesAndNothingElseOfTheStore(t *testing.T) {
	twoSecrets(t)
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}, "env": "VAULT_TOKEN"}))
	got := Environment([]string{
		"PATH=/usr/bin", passphraseEnv + "=" + storePass, identityEnv + "=/k", "A_TOKEN=loaded by the shell",
		"VAULT_TOKEN=loaded by the shell", "VAULT=mine", "EMPTY=",
	}, map[string][]byte{"A_TOKEN": []byte("tok-1")})
	want := []string{"PATH=/usr/bin", "VAULT=mine", "EMPTY=", "A_TOKEN=tok-1"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheVariableChosenWhenExposingIsTheOneHandedOver(t *testing.T) {
	twoSecrets(t)
	run(t, runExpose, person(map[string]any{"key": []string{"vault"}, "env": "VAULT_TOKEN"}))
	if got := handed(t, "vault")["vault"].Variable; got != "VAULT_TOKEN" {
		t.Errorf("vault is handed over as %q", got)
	}
}

// A name can be anything, and one that begins with a - or has a = in it is read as a
// flag or as a variable where a command line has it. What exposing one prints is a
// line that names it.
func TestTheLineToRunNamesTheEntryWhateverItIsCalled(t *testing.T) {
	setup(t)
	for key, word := range map[string]string{"api-token": "api-token", "a=b": "A_B=a=b", "-x": "_X=-x", "db pass": "'db pass'"} {
		run(t, runSet, person(map[string]any{"key": key, "value": "v"}))
		got := run(t, runExpose, person(map[string]any{"key": []string{key}})).(view.Text).Body
		if want := "rta kv exec " + word + " -- <command>"; !strings.Contains(got, want) {
			t.Errorf("exposing %q says\n%s\nwithout %q", key, got, want)
		}
		if e, ok := handover.ParseEntry(ExecWord(key)); !ok || e.Key != key {
			t.Errorf("%q is read as %+v", ExecWord(key), e)
		}
	}
}
