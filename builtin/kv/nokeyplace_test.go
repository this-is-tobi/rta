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

// **A key others can read is nobody's to lock a new store to unasked.** RTA_CONFIG can name a
// file in a repository a team shares, and a key that was committed beside it is read by all
// who have it. rta makes its own for the account alone, and git gives a file back to
// everybody.
func TestANewStoreIsNotLockedToAKeyOthersCanRead(t *testing.T) {
	inAClone(t)
	shared := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(shared, "rta.yaml"))
	key := filepath.Join(shared, paths.KVIdentityFile)
	if _, verr := writeIdentity(key, ""); verr != nil {
		t.Fatal(verr)
	}
	if err := os.Chmod(key, 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(more map[string]any) error {
		values := map[string]any{"key": "prod-db", "value": "x", "passphrase": ""}
		for k, v := range more {
			values[k] = v
		}
		_, err := runSet(context.Background(), req(values, false))
		return err
	}
	var verr *view.Error
	if err := set(nil); !errors.As(err, &verr) || verr.Code != "kv.identity.shared" || !strings.Contains(verr.Hint, "chmod 600") {
		t.Fatalf("a store locked to a key everybody reads: %v", err)
	}
	if fileExists(storePath()) {
		t.Fatal("the refused call made the store")
	}

	if err := set(map[string]any{"identity": key}); err != nil {
		t.Fatalf("a key somebody names is theirs to choose: %v", err)
	}
	if err := set(map[string]any{"key": "second"}); err != nil {
		t.Errorf("a store that is made opens with it as before: %v", err)
	}
}

func orNil(verr *view.Error) error {
	if verr == nil {
		return nil
	}
	return verr
}
