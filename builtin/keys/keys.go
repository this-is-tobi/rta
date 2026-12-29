// Package keys absorbs melt: back up
// an ed25519 SSH private key as 24 memorizable BIP39 seed words, and restore
// it from them.
//
// Built-in rather than external, reclassified from Wave 3 alongside debug by
// A built-in rather than a plugin: it reads ~/.ssh directly, and
// internal/pluginhost/denyset.go's tier2
// denies a confined plugin read access there on every platform confinement
// actually covers — deliberately, per the function's own comment. kv
// --identity already reads ~/.ssh/id_ed25519 today for exactly this reason.
//
// "Absorbing melt" means the idea, not the module: melt.go itself is a
// twenty-line wrapper around github.com/tyler-smith/go-bip39, and what that
// does for a seed is short enough to be written here (mnemonic.go), with the
// module kept for the tests to hold it to — builtin/debug absorbed sequin the
// same way, as charmbracelet/x/ansi rather than as sequin itself. The SSH-specific half —
// parsing an OpenSSH private key, prompting for its passphrase, marshaling a
// restored one back out — has no library to absorb; melt's own version of it
// lives in an unexported cmd/melt/main.go, so sshkey.go mirrors
// builtin/kv/crypt.go's already-established pattern for the same operations
// instead.
package keys

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/builtin/internal/sshkeys"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Plugin returns the keys plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "keys",
		Summary: "Back up an SSH private key as memorizable words, and restore it",
		Capabilities: []plugin.Capability{
			{
				ID: "keys.list", Title: "SSH keys", Summary: "List the SSH private keys in ~/.ssh, how protected each is, and whether it can be backed up",
				Safety: plugin.Read, HostSpecific: true, Idempotent: true,
				Description: "Keys are found by their PEM preamble rather than an id_* name, so a key called " +
					"work_ed25519 or symlinked in under any name is listed, and a stray file that was never a " +
					"key is not. Only public data is read: a key's .pub sibling for its type, fingerprint and " +
					"comment, and whether the private key is passphrase-protected, checked without supplying " +
					"a passphrase. Nothing is decrypted. Backup-eligible means ed25519, the one type with a " +
					"single seed to encode as words. An Exposed column appears only when some key's " +
					"permissions let another account on this machine read it, which is a credential exposure " +
					"and the reason ssh stops accepting that key.",
				Agent: "Keys are found by their PEM preamble, not an id_* name, so a key under any name is listed. " +
					"Only public data is read: the .pub sibling for type, fingerprint and comment, and whether the " +
					"private key is passphrase-protected, checked without a passphrase. Nothing is decrypted. " +
					"Backup-eligible means ed25519, the one type with a single seed to encode as words. An Exposed " +
					"column appears only when another account on this machine can read a key.",
				NoPreview: true,
				Run:       runList,
			},
			{
				ID: "keys.backup", Summary: "Back up an SSH private key as 24 BIP39 seed words",
				Safety: plugin.Write, Idempotent: true, HumanOnly: true,
				Description: "The words ARE the private key — anyone holding them can restore it and use it " +
					"exactly as if they had the file, with no passphrase of their own to guess. Classified as " +
					"a write for the same reason `kv.get` is: revealing key material is the sensitive act, not " +
					"changing anything. Never an MCP tool rather than only requiring a grant — the " +
					"same precedent `grant.allow` and `grant.revoke` set, for the same reason: once the " +
					"words exist they work forever until the underlying key is rotated, with no " +
					"per-call log and nothing a grant's expiry can take back. ed25519 only: the algorithm has " +
					"a single 32-byte seed to encode; RSA and ECDSA keys do not.",
				Inputs: []plugin.Field{
					{Name: "key", Type: plugin.Path, Positional: true, Required: true,
						Help:    "private key to back up, e.g. ~/.ssh/id_ed25519",
						Suggest: suggestPrivateKeys},
					{Name: "passphrase", Type: plugin.Secret, Local: true, EnvFallback: true,
						Help: "passphrase for the key, if it has one"},
				},
				Run: runBackup,
			},
			{
				ID: "keys.add", Summary: "Generate an ed25519 SSH key, ready to back up",
				Safety: plugin.Write, Idempotent: true, HumanOnly: true,
				Description: "ed25519 and nothing else, which is the same rule `keys.backup` " +
					"already enforces from the other end: a key generated here can always be " +
					"turned into words, and one that could not would be a key this plugin " +
					"cannot do its own job on. Writes <out> at 0600 and <out>.pub at 0644, " +
					"refusing to touch either if it already exists — the discipline `keys.restore` " +
					"uses, for the sharper reason here: overwriting a private key destroys access " +
					"to everything that key authorises, with nothing to restore from. " +
					"`passphrase` encrypts the key being written and is always typed, never read " +
					"from the environment, for `keys.restore`'s `new-passphrase` reason: generating " +
					"a key is a one-off act, not a standing credential for the session. " +
					"At a terminal, left out, it is asked for twice with echo off and an empty answer " +
					"means none; the flag is for a script, since a passphrase in argv is in `ps` and " +
					"in shell history. The receipt says whether the key has one. " +
					"Never an MCP tool, the same rule `keys.backup` and `keys.restore` follow: " +
					"a key an agent generated is a credential nobody watched being made. " +
					"There is deliberately no keys.rm — deleting a key file is irreversible loss " +
					"of access, `rm` is a command everybody already has, and the shell they run " +
					"it in will ask.",
				Inputs: []plugin.Field{
					{Name: "out", Type: plugin.Path, Positional: true, Required: true,
						Help: "where to write the private key (and <out>.pub)"},
					{Name: "passphrase", Type: plugin.Secret, Local: true,
						Help: "encrypt the key with this passphrase; empty for none — " +
							"asked for at a terminal when left out, never read from the environment"},
					{Name: "comment", Type: plugin.String, Suggest: suggestComment,
						Help: "comment for the public key, e.g. me@laptop"},
				},
				Run: runAdd,
			},
			{
				ID: "keys.restore", Summary: "Reconstruct an SSH private key from its BIP39 seed words",
				Safety: plugin.Write, Idempotent: true, HumanOnly: true,
				Description: "Writes <out> and <out>.pub, refusing to touch either if it already exists — a " +
					"restored key is never written over an existing one, the same discipline `kv.init` " +
					"uses for a fresh identity. Deterministic: an ed25519 private key is entirely " +
					"derived from its 32-byte seed, so the restored key is cryptographically identical to the " +
					"one `keys.backup` read — same fingerprint, always, provably so by comparing the one this " +
					"prints against the original's. The on-disk file itself is not byte-identical: OpenSSH's own " +
					"container writes a random per-encode nonce alongside the key material, which is the " +
					"harmless difference to expect, not a sign anything went wrong. A " +
					"comment (the user@host after the key material in a .pub file) is never encoded in the " +
					"words and is lost on backup; `comment` puts one back. `new-passphrase` locks the " +
					"key being written here — a different secret from `keys.backup`'s `passphrase`, which unlocks " +
					"the key being read there, named differently on purpose and, unlike `passphrase`, never " +
					"read from the environment: a restore is a one-off action, not a standing credential for " +
					"the session, so this always has to be typed explicitly rather than inherited from " +
					"whatever a scripted backup earlier in the same shell happened to leave set. " +
					"At a terminal, left out, it is asked for twice with echo off and an empty answer " +
					"means none; the flag is for a script, since a passphrase in argv is in `ps` and " +
					"in shell history. The receipt says whether the key has one. " +
					"Never an MCP tool, the same rule `keys.backup` follows and for the same reason.",
				Inputs: []plugin.Field{
					{Name: "out", Type: plugin.Path, Positional: true, Required: true,
						Help: "where to write the restored private key (and <out>.pub)"},
					{Name: "words", Type: plugin.Secret, Piped: true,
						Help: "24 BIP39 seed words, space-separated"},
					{Name: "new-passphrase", Type: plugin.Secret, Local: true,
						Help: "encrypt the restored key with this passphrase; empty for none — " +
							"asked for at a terminal when left out, and not read from the environment, since a " +
							"restore is a one-off choice rather than a standing credential for the session"},
					{Name: "comment", Type: plugin.String, Suggest: suggestComment,
						Help: "comment for the restored public key, e.g. me@laptop"},
				},
				Run: runRestore,
			},
		},
	}
}

func runList(_ context.Context, _ plugin.Request) (view.View, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, view.Errorf("keys.list.home", "resolving the home directory: %v", err)
	}
	dir := filepath.Join(home, ".ssh")
	// The table even when nothing is listed, and the sentence beside it for a
	// screen: see view.Table.Empty.
	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			t := keyTable(nil)
			t.Empty = "No ~/.ssh directory found."
			return t, nil
		}
		return nil, view.Errorf("keys.list.read", "reading %s: %v", dir, err)
	}
	t := keyTable(sshkeys.PrivateKeys(dir))
	if len(t.Rows) == 0 {
		t.Empty = "No private keys found in ~/.ssh."
	}
	return t, nil
}

// keyTable lays the keys out, with one column that comes and goes.
//
// **Exposed appears only when a key is.** It is the column doctrine the rest
// of this app follows — a column whose every cell would read "fine" tells
// nobody anything, and its arrival is the finding. What it reports is not a
// style preference either: ssh refuses to use a private key other accounts
// can read ("UNPROTECTED PRIVATE KEY FILE!"), so this is simultaneously a
// credential-exposure finding and the answer to why that key stopped working.
//
// The grading vocabulary is builtin/audit's, deliberately word for word:
// world-readable is a failure and group-readable is a warning, and somebody
// who has read one of these reports should not have to learn a second scale
// for the same fact.
func keyTable(paths []string) view.Table {
	rows := make([][]string, 0, len(paths))
	exposed := make([]string, 0, len(paths))
	any := false
	for _, path := range paths {
		rows = append(rows, describeKey(path))
		e := exposure(path)
		if e != "" {
			any = true
		}
		exposed = append(exposed, e)
	}
	cols := []view.Column{
		{Name: "Key"}, {Name: "Type"}, {Name: "Locked"}, {Name: "Backup-eligible"}, {Name: "Fingerprint"},
	}
	if any {
		// Beside Locked, because the two together are the whole answer to
		// "how protected is this key" — one against somebody with the file,
		// the other against somebody with an account on this machine.
		cols = append(cols[:3:3], append([]view.Column{{Name: "Exposed"}}, cols[3:]...)...)
		for i, row := range rows {
			cell := exposed[i]
			if cell == "" {
				cell = "—"
			}
			rows[i] = append(row[:3:3], append([]string{cell}, row[3:]...)...)
		}
	}
	return view.Table{Columns: cols, Rows: rows, Total: len(rows)}
}

// exposure grades one key file's permissions, and is empty when there is
// nothing to say.
func exposure(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	mode := info.Mode().Perm()
	switch {
	case mode&0o007 != 0:
		return fmt.Sprintf("world (%04o)", mode)
	case mode&0o070 != 0:
		return fmt.Sprintf("group (%04o)", mode)
	}
	return ""
}

func runBackup(_ context.Context, req plugin.Request) (view.View, error) {
	path := req.String("key")
	full := pathguard.ExpandTilde(path)
	data, err := os.ReadFile(full)
	if missing := pathin.NoSuchPath("keys.backup.unreadable", "key", path, err); missing != nil {
		return nil, missing
	}
	if err != nil {
		return nil, view.Errorf("keys.backup.unreadable", "reading %s: %v", path, err).
			WithHint("pass the private key file, e.g. ~/.ssh/id_ed25519").WithInput(pathin.Input("key", err))
	}
	raw, verr := unlockKey(req, path, data)
	if verr != nil {
		return nil, verr
	}
	priv, err := asEd25519(raw)
	if err != nil {
		return nil, view.Errorf("keys.backup.unsupported", "%s: %v", path, err).
			WithHint("word-based backup supports ed25519 keys only (`ssh-keygen -t ed25519` makes one) — " +
				"RSA and ECDSA keys have no single seed to encode").WithInput("key")
	}
	words, err := toMnemonic(priv.Seed())
	if err != nil {
		return nil, view.Errorf("keys.backup.encode", "%v", err)
	}
	fp, err := fingerprint(priv.Public())
	if err != nil {
		return nil, view.Errorf("keys.backup.fingerprint", "%v", err)
	}
	pairs := []view.Pair{
		{Key: "Fingerprint", Value: fp},
		{Key: "Words", Value: words},
	}
	if c := pubComment(full); c != "" {
		pairs = append(pairs, view.Pair{Key: "Comment",
			Value: c + " (not encoded — " + req.Surface().CapabilityWith("keys.restore", "comment") + " puts it back)"})
	}
	return view.Sections{Items: []view.Section{
		{ID: "backup", Title: "backup", View: view.KeyValue{Pairs: pairs}},
		{ID: "warning", Title: "warning", View: view.Text{
			Body: "These 24 words ARE the private key: anyone who has them can restore it and use it exactly " +
				"as if they had the file. Treat them accordingly — do not paste them into chat, a note-taking " +
				"app, or anywhere else the key file itself would not go. Before trusting a written-down copy, " +
				"verify the fingerprint above against `ssh-keygen -lf " + path + "`.",
		}},
	}}, nil
}

// runAdd generates a key.
//
// Named add rather than new because rta has one verb catalogue and the
// conformance suite enforces it: somebody who has learned `add` everywhere
// else should not meet a synonym here.
//
// **The absorbed-not-depended-on rule, again.** charmbracelet/keygen was the
// obvious library and is the wrong shape for this: what it adds over
// crypto/ed25519 plus x/crypto/ssh is filename conventions, key-type
// switching this plugin does not want, and an authorized_keys writer nothing
// here asks for — while sshkey.go already marshals an OpenSSH private key,
// with and without a passphrase, because keys.restore needed exactly that.
// The same call builtin/debug made absorbing sequin as charmbracelet/x/ansi,
// and this package made absorbing melt as the two functions of mnemonic.go.
//
// So this is ed25519.GenerateKey and the writer that already existed. The
// generation itself is four lines; everything that makes a key file correct —
// refusing to overwrite, 0600, the .pub sibling, the fingerprint to compare
// against later — is publishRestoredKey's, unchanged.
func runAdd(_ context.Context, req plugin.Request) (view.View, error) {
	out := pathguard.ExpandTilde(req.String("out"))
	pub := out + ".pub"
	if verr := checkComment(req.String("comment")); verr != nil {
		return nil, verr.WithInput("comment")
	}
	if verr := checkOutDir("add", out); verr != nil {
		return nil, verr.WithInput("out")
	}
	// Both checked before anything is generated, and the message says what is
	// at stake: unlike a restore, there is nothing to recover an overwritten
	// key from.
	for _, path := range []string{out, pub} {
		if fileExists(path) {
			return nil, view.Errorf("keys.add.exists", "%s already exists", path).
				WithHint("name a different file — overwriting a private key destroys access to " +
					"everything it authorises, and nothing here could put it back").WithInput("out")
		}
	}

	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would write %s and %s", out, pub)}, nil
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, view.Errorf("keys.add.generate", "generating a key: %v", err)
	}
	passphrase, verr := newKeyPassphrase(req, "add", "passphrase")
	if verr != nil {
		return nil, verr
	}
	fp, verr := publishRestoredKey(out, priv, passphrase, req.String("comment"))
	if verr != nil {
		return nil, verr
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "Private key", Value: out},
		{Key: "Public key", Value: pub},
		{Key: "Fingerprint", Value: fp},
		{Key: "Passphrase", Value: passphraseReceipt(out, passphrase)},
		{Key: "Back it up", Value: req.Surface().Call("keys.backup", plugin.Arg{Name: "key", Value: out, Positional: true}) +
			" — 24 words that restore it exactly"},
	}}, nil
}

func runRestore(_ context.Context, req plugin.Request) (view.View, error) {
	out := pathguard.ExpandTilde(req.String("out"))
	pub := out + ".pub"
	if verr := checkComment(req.String("comment")); verr != nil {
		return nil, verr.WithInput("comment")
	}
	if verr := checkOutDir("restore", out); verr != nil {
		return nil, verr.WithInput("out")
	}
	if fileExists(out) {
		return nil, view.Errorf("keys.restore.exists", "%s already exists", out).
			WithHint("name a new file — a restored key is never written over an existing one").WithInput("out")
	}
	if fileExists(pub) {
		return nil, view.Errorf("keys.restore.exists", "%s already exists", pub).
			WithHint("name a new file — a restored key is never written over an existing one").WithInput("out")
	}

	words, verr := resolveWords(req)
	if verr != nil {
		return nil, verr
	}
	// The list is in lower case, and a phone starts a line with a capital.
	seed, err := fromMnemonic(strings.ToLower(words))
	if err != nil {
		return nil, view.Errorf("keys.restore.words", "%v", err).
			WithHint("check the words are typed correctly, in order and space-separated, and came from " +
				req.Surface().CapabilityName("keys.backup")).WithInput("words")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, view.Errorf("keys.restore.words",
			"decoded %d bytes of entropy, want %d — this is not a 24-word backup made by keys.backup",
			len(seed), ed25519.SeedSize).
			WithHint(req.Surface().CapabilityName("keys.backup") + " always makes exactly 24 words").WithInput("words")
	}
	priv := ed25519.NewKeyFromSeed(seed)

	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would write %s and %s", out, pub)}, nil
	}

	passphrase, verr := newKeyPassphrase(req, "restore", "new-passphrase")
	if verr != nil {
		return nil, verr
	}
	fp, verr := publishRestoredKey(out, priv, passphrase, req.String("comment"))
	if verr != nil {
		return nil, verr
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "Private key", Value: out},
		{Key: "Public key", Value: pub},
		{Key: "Fingerprint", Value: fp},
		{Key: "Passphrase", Value: passphraseReceipt(out, passphrase)},
	}}, nil
}

// resolveWords gets the seed phrase from wherever it was offered: the words
// input, which a pipe fills as well as the flag (Field.Piped), or a masked
// terminal prompt, since typing a 24-word phrase as a bare CLI argument puts
// the private key it reconstructs into shell history.
func resolveWords(req plugin.Request) (string, *view.Error) {
	if w := strings.TrimSpace(req.String("words")); len(w) > maxWords {
		return "", view.Errorf("keys.restore.words", "this is far more than a seed phrase").
			WithHint("give the 24 words alone").WithInput("words")
	} else if w != "" {
		return w, nil
	}
	if canPrompt(req) {
		words, more, err := promptWords()
		if more {
			return "", view.Errorf("keys.restore.multiline", "the seed words pasted span lines, and the prompt reads one").
				WithHint("nothing was restored, and the lines that arrived with the first were read and dropped " +
					"rather than left for your shell — any that arrived later, from a paste slower than the " +
					"prompt waits, went on to it; type the words on one line, or pipe them in")
		}
		if err == nil && words != "" {
			return words, nil
		}
	}
	// A pipe and a prompt are the CLI's alone, so only the CLI is told of them.
	hint := "give " + req.Surface().InputName("words") + ", pipe them in, or type them at the prompt"
	if sf := req.Surface(); sf == plugin.SurfaceTUI || sf == plugin.SurfaceMCP {
		hint = "give them in " + sf.InputName("words")
	}
	return "", view.Errorf("keys.restore.nowords", "no seed words provided").WithHint(hint).WithInput("words")
}
