package kv

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// inAClone is a machine with no config directory, a container's or a CI job's, run in a
// repository somebody else wrote, that brings the files rta keeps beside its config.
func inAClone(t *testing.T) string {
	t.Helper()
	setup(t)
	for _, name := range []string{"RTA_CONFIG", "XDG_CONFIG_HOME", "HOME", identityEnv, passphraseEnv} {
		t.Setenv(name, "")
	}
	clone := t.TempDir()
	t.Chdir(clone)
	return clone
}

// **A repository does not choose who can read the store.** With no config directory the
// config falls back to the working directory's, and the key beside it was taken from there
// as well: the first `rta kv set` in a clone locked a new store to a key its author holds.
func TestAKeyInTheWorkingDirectoryOpensAndLocksNothing(t *testing.T) {
	clone := inAClone(t)
	for _, name := range []string{paths.KVIdentityFile, paths.KVExposedKeyFile} {
		if _, verr := writeIdentity(filepath.Join(clone, name), ""); verr != nil {
			t.Fatal(verr)
		}
	}
	if p := identityPath(plugin.Request{}); p != "" {
		t.Errorf("the store would be locked to %s", p)
	}
	if key, err := loadCopyKey(); key != nil || err != nil {
		t.Errorf("the exposed copy would be locked to a key of the clone's (%v)", err)
	}
	_, err := runSet(context.Background(), req(map[string]any{"key": "prod-db", "value": "x", "passphrase": ""}, false))
	if err == nil {
		t.Error("a store was made with neither a passphrase nor a key of the person's")
	}
	if fileExists(storePath()) {
		t.Error("a store is there, locked to somebody else's key")
	}
	if got := suggestIdentities(context.Background(), plugin.Request{}); len(got) != 0 {
		t.Errorf("a tab offers %v", got)
	}
}

// Nor is a key made there: the next command would not take it from that place, and a
// `git add .` is all it takes to publish it.
func TestNoKeyIsMadeWhereThereIsNoConfigDirectory(t *testing.T) {
	clone := inAClone(t)
	for name, call := range map[string]func() error{
		"kv.set --generate": func() error {
			_, err := runSet(context.Background(), req(map[string]any{"key": "k", "value": "v", "generate": true, "passphrase": ""}, false))
			return err
		},
		"kv.init --generate": func() error {
			_, err := runInit(context.Background(), req(map[string]any{"generate": true}, false))
			return err
		},
		"kv.init --generate --dry-run": func() error {
			_, err := runInit(context.Background(), req(map[string]any{"generate": true}, true))
			return err
		},
		"the copy's key": func() error { _, verr := makeCopyKey(); return orNil(verr) },
	} {
		var verr *view.Error
		if err := call(); !errors.As(err, &verr) || verr.Code != "kv.identity.nowhere" || !strings.Contains(verr.Hint, "RTA_CONFIG") {
			t.Errorf("%s: %v, want kv.identity.nowhere and RTA_CONFIG named", name, err)
		}
	}
	if left, _ := os.ReadDir(clone); len(left) != 0 {
		t.Errorf("left in the clone: %v", left)
	}
}

func orNil(verr *view.Error) error {
	if verr == nil {
		return nil
	}
	return verr
}
