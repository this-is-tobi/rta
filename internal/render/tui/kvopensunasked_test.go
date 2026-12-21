package tui

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The unlock pair on a kv read is there for a store that needs something typed
// before it opens, and for no other. A store locked to a key that asks for
// nothing, or one whose passphrase is in rta's own environment, is the one the
// dashboard's tile says `unlocks here  yes` about and the one `rta kv list`
// opens at a terminal without a question; enter on the same read in the TUI
// opened a form ending in a passphrase box the store had no use for.

// keyLockedStore makes the store `rta kv init --generate` leaves: locked to a
// key made for it, kept beside the config, which opens it with nothing typed.
func keyLockedStore(t *testing.T, m Model) {
	t.Helper()
	for _, step := range []struct {
		id     string
		values map[string]any
	}{
		{"kv.init", map[string]any{"generate": true}},
		{"kv.set", map[string]any{"key": "db-password", "value": "hunter2"}},
	} {
		c, ok := m.reg.Capability(step.id)
		if !ok {
			t.Fatalf("%s is not registered", step.id)
		}
		if _, err := c.Run(context.Background(), plugin.NewRequest(step.values, false, false)); err != nil {
			t.Fatalf("%s: %v", step.id, err)
		}
	}
}

func TestAKvReadRunsOnEnterWhenItsKeyOpensTheStoreWithNothingTyped(t *testing.T) {
	for _, id := range []string{"kv.list", "kv.overview"} {
		t.Run(id, func(t *testing.T) {
			m, _ := kvModel(t)
			keyLockedStore(t, m)
			c, ok := m.reg.Capability(id)
			if !ok {
				t.Fatalf("%s is not registered", id)
			}

			opened, cmd := m.open(c)
			got := opened.(Model)
			if got.mode != modeRunning {
				t.Fatalf("enter on %s left the shell in mode %v asking %v, with a key at hand that needs no passphrase",
					id, got.mode, formFields(got))
			}
			var landed *resultMsg
			for _, msg := range messagesOf(cmd) {
				if r, ok := msg.(resultMsg); ok {
					landed = &r
				}
			}
			if landed == nil || landed.err != nil {
				t.Fatalf("the run did not open the store from its key: %+v", landed)
			}
			if id == "kv.list" {
				tbl, ok := landed.view.(view.Table)
				if !ok || len(tbl.Rows) != 1 {
					t.Fatalf("the listing is %s %+v, want the one key the store holds", view.TypeOf(landed.view), landed.view)
				}
			}
		})
	}
}

// RTA_KV_PASSPHRASE is the operator's own standing channel, and it opens the
// store for the TUI's runs as it does for a terminal's.
func TestAKvReadRunsOnEnterWhenRtasEnvironmentHoldsThePassphrase(t *testing.T) {
	m, _ := kvModel(t)
	lockedStore(t, m)
	t.Setenv("RTA_KV_PASSPHRASE", unlockPassphrase)
	list, _ := m.reg.Capability("kv.list")

	opened, _ := m.open(list)
	if got := opened.(Model); got.mode != modeRunning {
		t.Fatalf("enter on kv.list left the shell in mode %v asking %v, with the passphrase in the environment",
			got.mode, formFields(got))
	}
}

// What needs a person still asks one: a passphrase nobody exported, and a key
// that has a passphrase of its own, which nothing unattended can use.
func TestAKvReadStillAsksWhenTheStoreNeedsSomethingTyped(t *testing.T) {
	cases := []struct {
		name  string
		store func(t *testing.T, m Model)
	}{
		{"a passphrase store with none in the environment", lockedStore},
		{"a store whose key has a passphrase of its own", func(t *testing.T, m Model) {
			keyLockedStore(t, m)
			_, priv, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(unlockPassphrase))
			if err != nil {
				t.Fatal(err)
			}
			key := filepath.Join(filepath.Dir(config.Path()), "kv.identity")
			if err := os.WriteFile(key, pem.EncodeToMemory(block), 0o600); err != nil {
				t.Fatal(err)
			}
			if kv.LockedIdentity() != key {
				t.Fatalf("the store's key at %s does not read as passphrase-protected", key)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := kvModel(t)
			tc.store(t, m)
			list, _ := m.reg.Capability("kv.list")

			opened, _ := m.open(list)
			got := opened.(Model)
			if got.mode != modeForm || got.form == nil {
				t.Fatalf("enter on kv.list left the shell in mode %v: a store that needs a passphrase ran without one", got.mode)
			}
			if !formFields(got)["passphrase"] {
				t.Errorf("the form asks %v and not the passphrase", formFields(got))
			}
		})
	}
}
