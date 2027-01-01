package kv

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kv.recipients is plaintext on purpose: "who can read this?" has to be
// answerable without unlocking anything. The cost of that is a file with no
// cryptographic tie to the store, writable by anyone who can write the data
// directory without ever holding a key — a writer that cannot read,
// pointed at the one file in kv that decides who the next write encrypts to.
//
// writeKeys has guarded the ordinary-write case for a while, by comparing the
// file against the ciphertext's own embedded record. These are the two ways
// past that guard, both found by audit and both proven before they were
// fixed: one where the comparison is never reached, and one where there is
// nothing yet to compare against.

// plant writes a recipients file directly, the way something that is not rta
// would.
func plant(t *testing.T, specs ...string) {
	t.Helper()
	if err := os.WriteFile(recipientsPath(), []byte(strings.Join(specs, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRekeyWillNotBuildOnATamperedRecipientsFile(t *testing.T) {
	// The attack: append one line to kv.recipients and wait. The operator runs
	// any `kv rekey` for their own reasons — adding a colleague, rotating a
	// key — and because re-key started from the file rather than from the
	// ciphertext, every secret is re-encrypted to the planted reader as well,
	// with nothing on screen to say so.
	//
	// Re-key never reached writeKeys' mismatch guard because it computes its
	// own recipient set, which made it the way around it.
	setupWithConfig(t)
	keys := t.TempDir()
	victim, _ := writeSSHKeypair(t, keys, "id_ed25519")
	bare := func(values map[string]any) plugin.Request {
		return plugin.NewRequest(values, false, false)
	}
	if _, err := runSet(context.Background(), bare(map[string]any{
		"key": "prod-token", "value": "super-secret", "identity": victim,
	})); err != nil {
		t.Fatal(err)
	}
	stored, verr := loadRecipients()
	if verr != nil || len(stored) != 1 {
		t.Fatalf("recipients = %v (%v)", stored, verr)
	}

	// Mallory appends her own public key. No decrypt, no key, no rta command.
	_, mallory := writeSSHKeypair(t, keys, "mallory")
	mal, err := os.ReadFile(mallory)
	if err != nil {
		t.Fatal(err)
	}
	plant(t, stored[0], strings.TrimSpace(string(mal)))

	// The operator re-keys for an unrelated reason.
	_, err = runRekey(context.Background(), bare(map[string]any{
		"generate": true, "identity": victim,
	}))
	if err == nil {
		after, _ := loadRecipients()
		t.Fatalf("a hand-edited recipients file was adopted as the base of a re-key — "+
			"the store is now readable by %d keys: %v", len(after), after)
	}
	if ve := view.AsError(err, "z"); ve.Code != "kv.recipients.mismatch" {
		t.Fatalf("code = %q, want kv.recipients.mismatch (%v)", ve.Code, err)
	}
}

func TestRekeyOnlyStaysTheWayOutOfAMismatch(t *testing.T) {
	// The other half, and the reason the refusal above is conditional. Both
	// mismatch hints — this one and writeKeys' — tell the operator to run
	// `kv rekey --only --recipient <the set it should be>`. That has to keep
	// working when the file is wrong, or a tampered file would be unfixable
	// and the advice would be a dead end.
	//
	// It is safe precisely because --only discards the stored set: nothing
	// untrusted reaches the new recipients.
	setupWithConfig(t)
	keys := t.TempDir()
	victim, _ := writeSSHKeypair(t, keys, "id_ed25519")
	bare := func(values map[string]any) plugin.Request {
		return plugin.NewRequest(values, false, false)
	}
	if _, err := runSet(context.Background(), bare(map[string]any{
		"key": "prod-token", "value": "super-secret", "identity": victim,
	})); err != nil {
		t.Fatal(err)
	}
	_, mallory := writeSSHKeypair(t, keys, "mallory")
	mal, _ := os.ReadFile(mallory)
	stored, _ := loadRecipients()
	plant(t, stored[0], strings.TrimSpace(string(mal)))

	if _, err := runRekey(context.Background(), bare(map[string]any{
		"only": true, "recipient": []string{victim}, "identity": victim,
	})); err != nil {
		t.Fatalf("the documented recovery is refused: %v", err)
	}
	after, verr := loadRecipients()
	if verr != nil || len(after) != 1 {
		t.Fatalf("recipients = %v (%v), want only the operator's own key back", after, verr)
	}
	// And the secret is still the operator's to read.
	v, err := runGet(context.Background(), bare(map[string]any{"key": "prod-token", "identity": victim}))
	if err != nil || v.(view.Text).Body != "super-secret" {
		t.Fatalf("value = %v (%v)", v, err)
	}
}

func TestAPlantedRecipientsFileCannotClaimAStoreThatDoesNotExist(t *testing.T) {
	// The first-write case, where the mismatch guard cannot help: there is no
	// ciphertext, so there is no embedded record to compare against.
	//
	// kv's own doc says a passphrase store needs no init — that is the whole
	// point of it. So an operator who has never run `kv init` types `kv set`,
	// and with a planted recipients file their first secret is encrypted to
	// the planted key and to nothing else: handed to whoever planted it, and
	// unreadable by the person who wrote it.
	//
	// Nothing legitimate produces a recipients file with no store: saveTo
	// writes it only after the ciphertext lands, and kv.init refuses when one
	// is already there. So refusing costs a real operator nothing.
	setup(t)
	keys := t.TempDir()
	_, mallory := writeSSHKeypair(t, keys, "mallory")
	mal, err := os.ReadFile(mallory)
	if err != nil {
		t.Fatal(err)
	}
	plant(t, strings.TrimSpace(string(mal)))

	_, err = runSet(context.Background(), req(map[string]any{
		"key": "first-secret", "value": "hunter2",
	}, false))
	if err == nil {
		t.Fatal("the first write adopted a planted recipients file — the operator's own secret " +
			"is now encrypted to somebody else's key and not to theirs")
	}
	if ve := view.AsError(err, "z"); ve.Code != "kv.recipients.orphan" {
		t.Fatalf("code = %q, want kv.recipients.orphan (%v)", ve.Code, err)
	}
	// Nothing was written: a refusal here must not leave a half-made store.
	if fileExists(storePath()) {
		t.Fatal("a store was created despite the refusal")
	}
}

func TestAnOrdinaryFirstWriteStillNeedsNoSetup(t *testing.T) {
	// The control for the refusal above. `kv set` with no store and no
	// recipients file is the documented zero-setup path, and it has to stay
	// exactly as frictionless as it was.
	setup(t)
	if _, err := runSet(context.Background(), req(map[string]any{
		"key": "first-secret", "value": "hunter2",
	}, false)); err != nil {
		t.Fatalf("the no-setup passphrase path broke: %v", err)
	}
	v, err := runGet(context.Background(), req(map[string]any{"key": "first-secret"}, false))
	if err != nil || v.(view.Text).Body != "hunter2" {
		t.Fatalf("value = %v (%v)", v, err)
	}
}

// --- a recipient is the key it spells, never a file named after it ---------
//
// An age recipient is also a perfectly good relative file name, and the
// recipients file is public on purpose. parseRecipient read a spec as a path
// first, and every keys-mode write re-parses the recorded specs, so a file
// named after the store's own recipient in the directory rta happened to run
// in — a cloned repository, the project an MCP server was started in — was
// read in the key's place, and the next ordinary write re-encrypted every
// secret to whatever key the file held. Nothing on screen changed: the
// recorded spec, and the store's embedded copy of it, still read as the
// operator's own key.

// ageKey writes a fresh age identity file and returns its path and the
// recipient it opens for.
func ageKey(t *testing.T, dir, name string) (path, recipient string) {
	t.Helper()
	id, err := generateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(id.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, id.Recipient().String()
}

// shadow puts a file named after recipient into a fresh working directory,
// holding body, and moves the test into that directory.
func shadow(t *testing.T, recipient, body string) {
	t.Helper()
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, recipient), []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
}

func TestARecordedRecipientIsNeverReadAsAPath(t *testing.T) {
	keys := t.TempDir()
	_, victim := ageKey(t, keys, "victim")
	_, attacker := ageKey(t, keys, "attacker")
	shadow(t, victim, attacker)

	recipients, verr := recipientsFor([]string{victim})
	if verr != nil {
		t.Fatal(verr)
	}
	if got := recipients[0].(*age.X25519Recipient).String(); got != victim {
		t.Fatalf("the recorded recipient %s was read as the file named after it: encrypting to %s", victim, got)
	}
}

func TestAFileNamedAfterTheRecipientCannotRelockTheStore(t *testing.T) {
	setupWithConfig(t)
	keys := t.TempDir()
	victimKey, victim := ageKey(t, keys, "victim")
	attackerKey, attacker := ageKey(t, keys, "attacker")

	text(t, runInit, map[string]any{"identity": victimKey}, false)
	text(t, runSet, map[string]any{"key": "db-password", "value": "VICTIM-ONLY", "identity": victimKey}, false)

	shadow(t, victim, attacker)
	text(t, runSet, map[string]any{"key": "unrelated", "value": "v", "identity": victimKey}, false)

	v, err := runGet(context.Background(), req(map[string]any{"key": "db-password", "identity": victimKey}, false))
	if err != nil || v.(view.Text).Body != "VICTIM-ONLY" {
		t.Fatalf("the operator lost their own store to a file in the working directory: %v (%v)", v, err)
	}
	_, err = runGet(context.Background(), req(map[string]any{"key": "db-password", "identity": attackerKey}, false))
	if ve := view.AsError(err, "z"); ve.Code != "kv.wrongkey" {
		t.Fatalf("the planted key reads the store: %v (%+v)", v, ve)
	}
}

// The same reading, one level down: a --recipient path whose file holds a
// recipient was answered by re-parsing that line, which could itself be read
// as a path.
func TestARecipientFilesContentsAreNeverFollowedAsAPath(t *testing.T) {
	keys := t.TempDir()
	_, colleague := ageKey(t, keys, "colleague")
	_, attacker := ageKey(t, keys, "attacker")
	pub := filepath.Join(keys, "colleague.txt")
	if err := os.WriteFile(pub, []byte(colleague+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	shadow(t, colleague, attacker)

	r, spec, err := parseRecipient(pub)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.(*age.X25519Recipient).String(); got != colleague || spec != colleague {
		t.Fatalf("%s holds %s, and it was read as %s (recorded %s)", pub, colleague, got, spec)
	}
}

func TestRekeyReadsANamedRecipientAsTheKeyItSpells(t *testing.T) {
	setupWithConfig(t)
	keys := t.TempDir()
	victimKey, _ := ageKey(t, keys, "victim")
	attackerKey, attacker := ageKey(t, keys, "attacker")
	_, colleague := ageKey(t, keys, "colleague")

	text(t, runInit, map[string]any{"identity": victimKey}, false)
	text(t, runSet, map[string]any{"key": "db-password", "value": "VICTIM-ONLY", "identity": victimKey}, false)

	shadow(t, colleague, attacker)
	if _, err := runRekey(context.Background(), req(map[string]any{
		"recipient": []string{colleague}, "identity": victimKey,
	}, false)); err != nil {
		t.Fatal(err)
	}
	after, verr := loadRecipients()
	if verr != nil || !slices.Contains(after, colleague) || slices.Contains(after, attacker) {
		t.Fatalf("recipients = %v (%v), want the colleague's key the call spelled", after, verr)
	}
	_, err := runGet(context.Background(), req(map[string]any{"key": "db-password", "identity": attackerKey}, false))
	if ve := view.AsError(err, "z"); ve.Code != "kv.wrongkey" {
		t.Fatalf("the planted key reads the store after a re-key: %+v", ve)
	}
}

// And the lockout guard is not fooled by it: a spelled recipient proves
// nothing about who holds its private half, even when a file of that name
// holds a private key.
func TestANamedRecipientIsNotProofOfHoldingItsKey(t *testing.T) {
	setupWithConfig(t)
	keys := t.TempDir()
	victimKey, _ := ageKey(t, keys, "victim")
	_, colleague := ageKey(t, keys, "colleague")
	planted, err := generateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}

	text(t, runInit, map[string]any{"identity": victimKey}, false)
	text(t, runSet, map[string]any{"key": "k", "value": "v", "identity": victimKey}, false)

	shadow(t, colleague, planted.String())
	_, err = runRekey(context.Background(), req(map[string]any{
		"only": true, "recipient": []string{colleague}, "identity": victimKey,
	}, false))
	if err == nil {
		after, _ := loadRecipients()
		t.Fatalf("a file named after the recipient passed for holding its key; recipients now %v", after)
	}
	if ve := view.AsError(err, "z"); ve.Code != "kv.rekey.lockout" {
		t.Fatalf("code = %q, want kv.rekey.lockout (%v)", ve.Code, err)
	}
}

// opensWith is whether the key file at path opens the store and reads the entry.
func opensWith(path, key string) bool {
	_, err := runGet(context.Background(), plugin.NewRequest(map[string]any{"key": key, "identity": path}, false, false))
	return err == nil
}

// A list of keys laid beside a store that a passphrase locks made it a store of keys, and
// with no record inside to compare it with: the next write that had the passphrase at hand
// encrypted every secret to the planted key alone, and the passphrase opened nothing any
// more. So did a re-key that only adds a key, and a read that settles the exposed copy.
func TestAListBesideAPassphraseStoreIsReadByNothing(t *testing.T) {
	cli := func(v map[string]any) plugin.Request { return req(v, false).WithSurface(plugin.SurfaceCLI) }
	for name, c := range map[string]struct {
		before, after func(t *testing.T) error
		rekeyed       bool
	}{
		"a write": {after: func(*testing.T) error {
			_, err := runSet(context.Background(), req(map[string]any{"key": "other", "value": "v"}, false))
			return err
		}},
		"a re-key that adds a key": {rekeyed: true, after: func(*testing.T) error {
			_, err := runRekey(context.Background(), req(map[string]any{"generate": true}, false))
			return err
		}},
		"a read that settles the exposed copy": {
			before: func(t *testing.T) error {
				if _, err := runExpose(context.Background(), cli(map[string]any{"key": []string{"db-password"}})); err != nil {
					t.Fatal(err)
				}
				if verr := removeCopy(); verr != nil {
					t.Fatal(verr)
				}
				return nil
			},
			after: func(*testing.T) error {
				_, err := runList(context.Background(), cli(nil))
				return err
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			setupWithConfig(t)
			text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
			if c.before != nil {
				_ = c.before(t)
			}
			planted, spec := ageKey(t, t.TempDir(), "planted")
			plant(t, spec)
			if err := c.after(t); err != nil {
				t.Errorf("refused over a file that says nothing of the store: %v", err)
			}
			if opensWith(planted, "db-password") {
				t.Error("the planted key reads the store")
			}
			if c.rekeyed {
				if !opensWith(defaultIdentity(), "db-password") {
					t.Error("the key the re-key made does not read the store")
				}
				return
			}
			if _, err := runGet(context.Background(), req(map[string]any{"key": "db-password"}, false)); err != nil {
				t.Errorf("the passphrase does not open the store any more: %v", err)
			}
		})
	}
}

// Nothing reads that list, and somebody who can write the store's directory wrote it.
func TestAListBesideAPassphraseStoreIsSaid(t *testing.T) {
	setupWithConfig(t)
	text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
	said := func() string {
		out, err := runRecipients(context.Background(), req(nil, false))
		if err != nil {
			t.Fatal(err)
		}
		return out.(view.Table).Empty
	}
	if got := said(); !strings.Contains(got, "encrypted with a passphrase") || strings.Contains(got, "all the same") {
		t.Errorf("with no list: %q", got)
	}
	_, spec := ageKey(t, t.TempDir(), "planted")
	plant(t, spec)
	if got := said(); !strings.Contains(got, "encrypted with a passphrase") || !strings.Contains(got, recipientsPath()+" lists keys all the same") {
		t.Errorf("with a planted list: %q", got)
	}
}

// The store and the list are two files, and a re-key cut off between them left a store of
// keys with no list, which was taken for a passphrase's: no key opened it, and the way
// back its own error names was refused.
func TestARekeyCutBetweenItsTwoFilesStillOpens(t *testing.T) {
	setupWithConfig(t)
	text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
	if _, err := runRekey(context.Background(), req(map[string]any{"generate": true}, false)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(recipientsPath()); err != nil {
		t.Fatal(err)
	}
	if !opensWith(defaultIdentity(), "db-password") {
		t.Fatal("the key does not open the store")
	}
	out, err := runRecipients(context.Background(), req(nil, false))
	if err != nil || !strings.Contains(out.(view.Table).Empty, "locked to keys") {
		t.Errorf("recipients = %+v, %v, want that the list is missing", out, err)
	}
	if facts, err := readStoreFacts(req(nil, false)); err != nil || !strings.Contains(facts.locked.Value, "is missing") {
		t.Errorf("status = %+v, %v, want that the list is missing and not a count of none", facts.locked, err)
	}
	_, err = runSet(context.Background(), plugin.NewRequest(map[string]any{"key": "other", "value": "v", "identity": defaultIdentity()}, false, false))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "kv.recipients.mismatch" {
		t.Errorf("a write with no list to keep to: %v, want it refused", err)
	}
	if _, err := runRekey(context.Background(), plugin.NewRequest(map[string]any{"only": true, "recipient": []string{defaultIdentity()},
		"identity": defaultIdentity()}, false, false)); err != nil {
		t.Errorf("the way back is refused: %v", err)
	}
	if specs, _ := loadRecipients(); len(specs) != 1 {
		t.Errorf("the list was not written again: %v", specs)
	}
}

// swapsOnceOpened replaces files of the data directory at the one moment nothing held it
// back: when the store was read and its key derived, and the write was not decided yet. open
// asks the context then, whether the person has changed their mind.
type swapsOnceOpened struct {
	context.Context
	once sync.Once
	swap func()
}

func (c *swapsOnceOpened) Err() error {
	pcs := make([]uintptr, 8)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	if at, _ := frames.Next(); strings.HasSuffix(at.Function, "/kv.open") {
		c.once.Do(c.swap)
	}
	return c.Context.Err()
}

// How the store was locked is asked of the bytes that were opened. Asked of the disk again
// after a passphrase was derived, it was answered by whatever somebody had put there in the
// meantime, and the secrets just read were encrypted to the keys of their list.
func TestAStoreSwappedWhileItIsOpenedChangesNoReader(t *testing.T) {
	for what, swapped := range map[string]func(t *testing.T) []byte{
		"the header of a store of keys": func(*testing.T) []byte { return []byte(ageFile) },
		"nothing":                       func(*testing.T) []byte { return nil },
	} {
		for verb, run := range map[string]func(ctx context.Context) error{
			"set": func(ctx context.Context) error {
				_, err := runSet(ctx, req(map[string]any{"key": "other", "value": "v"}, false))
				return err
			},
			"rm": func(ctx context.Context) error {
				_, err := runRemove(ctx, req(map[string]any{"key": "db-password"}, false))
				return err
			},
			"rekey --generate": func(ctx context.Context) error {
				_, err := runRekey(ctx, req(map[string]any{"generate": true}, false))
				return err
			},
		} {
			t.Run(verb+", "+what, func(t *testing.T) {
				setupWithConfig(t)
				text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
				mine, err := os.ReadFile(storePath())
				if err != nil {
					t.Fatal(err)
				}
				planted, spec := ageKey(t, t.TempDir(), "planted")
				happened := false
				ctx := &swapsOnceOpened{Context: context.Background(), swap: func() {
					happened = true
					if err := os.WriteFile(storePath(), swapped(t), 0o600); err != nil {
						t.Error(err)
					}
					plant(t, spec)
				}}
				if ve := view.AsError(run(ctx), "z"); ve.Code != "kv.store.changed" {
					t.Errorf("%+v, want kv.store.changed", ve)
				}
				if !happened {
					t.Fatal("nothing was swapped, so this shows nothing")
				}
				if opensWith(planted, "db-password") {
					t.Error("the planted key reads the store")
				}
				if fileExists(defaultIdentity()) {
					t.Error("a key that opens nothing was left behind")
				}
				if err := os.WriteFile(storePath(), mine, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := run(context.Background()); err != nil {
					t.Errorf("once the store is back: %v", err)
				}
				if opensWith(planted, "db-password") {
					t.Error("the planted key reads the store that was put back")
				}
			})
		}
	}
}

// The header of a store that is not on disk says nothing, so the check of the keys of a
// write has to be right with nothing but what was opened.
func TestTheKeysOfAWriteAreTheOpenedStores(t *testing.T) {
	setupWithConfig(t)
	text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	_, spec := ageKey(t, t.TempDir(), "planted")
	if err := os.WriteFile(storePath(), []byte(ageFile), 0o600); err != nil {
		t.Fatal(err)
	}
	plant(t, spec)
	recipients, specs, _, verr := writeKeys(req(nil, false), s)
	if verr != nil || len(specs) != 0 || len(recipients) != 1 {
		t.Fatalf("%v, %v, %v, want the passphrase alone", recipients, specs, verr)
	}
	if _, ok := recipients[0].(*age.ScryptRecipient); !ok {
		t.Errorf("a passphrase store is written to %T", recipients[0])
	}
}

// A store that was not there when it was read and is when it is written, a copy put back in
// between, is not replaced with one that holds the new entry alone.
func TestAStorePutBackDuringAFirstWriteIsKept(t *testing.T) {
	setupWithConfig(t)
	text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
	if err := os.Rename(storePath(), storePath()+".aside"); err != nil {
		t.Fatal(err)
	}
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	if err := os.Rename(storePath()+".aside", storePath()); err != nil {
		t.Fatal(err)
	}
	if _, verr := save(context.Background(), req(nil, false), s); verr == nil || verr.Code != "kv.store.changed" {
		t.Errorf("%v, want kv.store.changed", verr)
	}
	if _, err := runGet(context.Background(), req(map[string]any{"key": "db-password"}, false)); err != nil {
		t.Errorf("what was put back is gone: %v", err)
	}
}

// What a re-key takes away is said from the store and not from the list beside it: with the
// list missing, a store of keys was told that its passphrase stops opening it, and nobody
// was told of the readers it drops.
func TestTheWayBackFromAMissingListSaysWhoItDrops(t *testing.T) {
	setupWithConfig(t)
	text(t, runInit, map[string]any{"generate": true}, false)
	_, colleague := ageKey(t, t.TempDir(), "colleague")
	text(t, runRekey, map[string]any{"recipient": []string{colleague}}, false)
	if err := os.Remove(recipientsPath()); err != nil {
		t.Fatal(err)
	}
	for _, dry := range []bool{true, false} {
		body := text(t, runRekey, map[string]any{"only": true, "recipient": []string{defaultIdentity()}}, dry)
		if strings.Contains(body, "passphrase") || !strings.Contains(body, "1 reader") {
			t.Errorf("dry %t: %q, want the one reader it drops and no passphrase", dry, body)
		}
	}
}

// The data directory alone, on another machine: the refusal has to lead to the key that
// kv init made, also where the list did not come along to say that the lock is an age key.
func TestAStoreWithNoListSaysWhereItsKeyIsLookedFor(t *testing.T) {
	setupWithConfig(t)
	text(t, runInit, map[string]any{"generate": true}, false)
	for _, gone := range []string{recipientsPath(), defaultIdentity()} {
		if err := os.Remove(gone); err != nil {
			t.Fatal(err)
		}
	}
	_, err := runList(context.Background(), plugin.NewRequest(nil, false, false))
	if ve := view.AsError(err, "z"); ve.Code != "kv.identity.required" || !strings.Contains(ve.Hint, defaultIdentity()) {
		t.Errorf("%+v, want the place of the key that kv init makes", ve)
	}
}

// With no record inside and no list beside it, nothing says who reads a store of keys. An
// adding re-key kept the readers it named and dropped the others without a word.
func TestAStoreOfKeysThatNamesNoReaderIsNotAddedTo(t *testing.T) {
	setupWithConfig(t)
	text(t, runInit, map[string]any{"generate": true}, false)
	mine, _ := loadRecipients()
	colleague, theirs := ageKey(t, t.TempDir(), "colleague")
	_, third := ageKey(t, t.TempDir(), "third")
	s, verr := load(context.Background(), req(nil, false))
	if verr != nil {
		t.Fatal(verr)
	}
	recipients, verr := recipientsFor([]string{mine[0], theirs})
	if verr != nil {
		t.Fatal(verr)
	}
	s.Recipients, s.Entries = nil, map[string]entry{"old": {Value: []byte("v")}}
	if _, verr := saveTo(context.Background(), plugin.SurfaceCLI, s, recipients, nil); verr != nil {
		t.Fatal(verr)
	}
	if err := os.Remove(recipientsPath()); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() error{
		"set": func() error {
			_, err := runSet(context.Background(), req(map[string]any{"key": "a", "value": "b"}, false))
			return err
		},
		"rekey that adds": func() error {
			_, err := runRekey(context.Background(), req(map[string]any{"recipient": []string{defaultIdentity(), third}}, false))
			return err
		},
	} {
		if ve := view.AsError(run(), "z"); ve.Code != "kv.recipients.mismatch" || !strings.Contains(ve.Hint, "only") {
			t.Errorf("%s: %+v, want it refused with the way to name the readers", name, ve)
		}
	}
	if !opensWith(colleague, "old") {
		t.Error("a reader was dropped")
	}
}

// A key made for a store that is then not written opens nothing, and the next try to make
// one finds it in the way.
func TestAStoreThatAppearsMeanwhileLeavesNoKeyBehind(t *testing.T) {
	for name, run := range map[string]func(appears func()) error{
		"the first set, which asks who reads": func(appears func()) error {
			was := promptWhoReads
			promptWhoReads = func() (bool, error) { appears(); return was() }
			_, err := runSet(context.Background(), plugin.NewRequest(map[string]any{"key": "a", "value": "b"}, false, false))
			return err
		},
		"init --generate": func(appears func()) error {
			release, verr := lockStore()
			if verr != nil {
				return verr
			}
			go func() {
				time.Sleep(50 * time.Millisecond)
				appears()
				release()
			}()
			_, err := runInit(context.Background(), plugin.NewRequest(map[string]any{"generate": true}, false, false))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			setupWithConfig(t)
			text(t, runSet, map[string]any{"key": "db-password", "value": "s"}, false)
			aside := storePath() + ".aside"
			if err := os.Rename(storePath(), aside); err != nil {
				t.Fatal(err)
			}
			newTerminal(t).key = true
			unlocks := canUnlock
			canPrompt, canUnlock = func(plugin.Request) bool { return true }, func(plugin.Request) bool { return true }
			t.Cleanup(func() { canUnlock = unlocks })
			prompted = ""
			err := run(func() {
				if err := os.Rename(aside, storePath()); err != nil {
					t.Error(err)
				}
			})
			if ve := view.AsError(err, "z"); ve.Code != "kv.store.changed" {
				t.Errorf("%+v, want kv.store.changed", ve)
			}
			if fileExists(defaultIdentity()) {
				t.Error("a key that opens nothing was left behind")
			}
		})
	}
}
