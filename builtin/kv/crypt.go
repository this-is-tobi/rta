// Key material: how the store gets locked, and what can unlock it.
//
// Two modes, and the store's own recipients file decides which is in force:
//
//	passphrase  one scrypt-derived key. Zero setup and nothing to lose but
//	            the passphrase. This is the default and stays the default.
//	keys        encrypted to a set of age or SSH public keys. Reading needs
//	            the matching private key — one you already have, already
//	            back up, and probably already carry between machines.
//
// GPG keys are deliberately absent. The age format has no OpenPGP recipient
// type, so supporting them would mean shelling out to the gpg binary on
// every read: a hidden external dependency, a second trust model, and a
// second set of failure modes inside a store whose value is that it has
// almost none. A gpg plugin is the honest home for
// gpg-native workflows; this store speaks age, and age speaks SSH.
package kv

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"golang.org/x/crypto/ssh"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/builtin/internal/sshkeys"
	"github.com/this-is-tobi/rta/builtin/internal/turn"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/waitline"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// recipientsFile records who can decrypt the store. It is plaintext by
// design: it holds only public keys, and it has to be readable *without*
// unlocking the store — otherwise adding a second recipient would require
// already being able to read what you are re-encrypting.
const recipientsFile = "kv.recipients"

func recipientsPath() string { return filepath.Join(itemstore.DataDir(), recipientsFile) }

// loadRecipients returns the configured recipient specs, in file order.
func loadRecipients() ([]string, *view.Error) {
	data, err := atomicfile.ReadFile(recipientsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, view.Errorf("kv.recipients.unreadable", "reading %s: %v", recipientsPath(), err)
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out, nil
}

func saveRecipients(specs []string) *view.Error {
	if dir, err := paths.EnsureData(); err != nil {
		return filelock.Failed(err, "kv.recipients.write", "creating "+dir)
	}
	body := "# Public keys that can decrypt kv.age. Public: safe to read, safe to commit.\n" +
		strings.Join(specs, "\n") + "\n"
	// Atomically, and at exactly 0644 however the file started out: this
	// names the keys that can open the store, and half of it names half of
	// them — a store nothing left alive can decrypt.
	if err := atomicfile.Write(recipientsPath(), []byte(body), 0o644); err != nil {
		return view.Errorf("kv.recipients.write", "writing %s: %v", recipientsPath(), err)
	}
	return nil
}

// parseRecipient accepts what a person actually has to hand: an age
// recipient string, an SSH public key line, or the path to a file holding
// either (~/.ssh/id_ed25519.pub being the overwhelmingly common case). It
// returns the recipient and the canonical spec to record for it.
//
// **A spec that spells a key is that key, and is never looked up as a
// file.** An age recipient is also a perfectly good relative file name, and
// the recipients file that holds them is public by design. Reading the path
// first made a file named after somebody's recipient, in whatever directory
// rta happened to run in — a cloned repository, the project an MCP server
// was started in — stand in for the key it was named after, while the spec
// recorded, and shown by kv.recipients, stayed the one the operator typed.
// Only a spec that is no key at all is tried as a path, and what the file
// holds is parsed as a key and nothing else: a line in a key file is not
// another path to follow.
func parseRecipient(spec string) (age.Recipient, string, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, "", errors.New("empty recipient")
	}
	r, literalErr := parseRecipientLiteral(spec)
	if literalErr == nil {
		return r, spec, nil
	}
	data, err := os.ReadFile(pathguard.ExpandTilde(spec))
	if err != nil {
		return nil, "", literalErr
	}
	line := firstMeaningfulLine(string(data))
	if line == "" {
		return nil, "", fmt.Errorf("%s holds no public key", spec)
	}
	// A private key names a recipient perfectly well — its public half — and
	// pointing at the key you have is the obvious thing to try. Only that
	// half is ever read or recorded.
	if pub, err := publicHalf(spec, line); err != nil || pub != "" {
		if err != nil {
			return nil, "", err
		}
		r, err := parseRecipientLiteral(pub)
		return r, pub, err
	}
	r, err = parseRecipientLiteral(line)
	return r, line, err
}

// parseRecipientLiteral parses spec as the key it spells — an age recipient
// or an SSH public key line — and never touches the filesystem.
//
// It is the only parse a recorded spec gets. Every spec in kv.recipients was
// written there canonical, by parseRecipient, parseIdentities or
// generateIdentity, and every keys-mode write re-encrypts to all of them: a
// recorded spec read as a path is the store handed to whatever file of that
// name sits in the working directory, on a write that names no key at all.
func parseRecipientLiteral(spec string) (age.Recipient, error) {
	if strings.HasPrefix(spec, "age1") {
		return age.ParseX25519Recipient(spec) //nolint:staticcheck // age refuses to mix post-quantum recipients with the X25519 and SSH keys a store is locked to
	}
	r, err := agessh.ParseRecipient(spec) //nolint:staticcheck // SSH keys cannot be mixed with post-quantum ones either
	if err != nil {
		return nil, fmt.Errorf("not an age or SSH public key: %s", redactedSpec(spec))
	}
	return r, nil
}

// redactedSpec is what an error may safely show of a caller-supplied
// recipient spec: the spec itself, truncated, unless it looks like a
// private key — in which case echoing any of it at all would leak secret
// material into an error message that reaches the terminal, shell history,
// or any log capturing command output. Found by review:
// a mistyped `--recipient AGE-SECRET-KEY-1...` — a private identity pasted
// where a public recipient was expected — used to be echoed here verbatim,
// truncated but real, in exactly the class of place parseIdentity's own
// errors (path only, never content) were already careful to avoid.
func redactedSpec(spec string) string {
	if isPrivateKey(spec) {
		return "<a private key, not shown — recipients take the public half>"
	}
	return format.Clip(spec, 32)
}

// isPrivateKey reports whether a file's first meaningful line begins a private
// key rather than a public one.
func isPrivateKey(line string) bool {
	return strings.HasPrefix(line, "AGE-SECRET-KEY-") ||
		(strings.HasPrefix(line, "-----BEGIN") && strings.Contains(line, "PRIVATE KEY"))
}

// publicHalf turns a path to a private key into the recipient spec for it,
// returning "" when the file is not a private key at all.
//
// An SSH key is answered from its .pub sibling when there is one: it is the
// same key, it carries the comment, and reading it cannot ask anybody for a
// passphrase — which matters, because a recipient is not a thing that should
// ever prompt.
func publicHalf(path, firstLine string) (string, error) {
	if !isPrivateKey(firstLine) {
		return "", nil
	}
	if strings.HasPrefix(firstLine, "AGE-SECRET-KEY-") {
		id, err := age.ParseX25519Identity(firstLine)
		if err != nil {
			return "", fmt.Errorf("%s: %w", path, err)
		}
		return id.Recipient().String(), nil
	}
	data, err := os.ReadFile(pathguard.ExpandTilde(path) + ".pub")
	if err != nil {
		return "", fmt.Errorf("%s is a private key and has no .pub beside it — name the public key instead", path)
	}
	if line := firstMeaningfulLine(string(data)); line != "" {
		return line, nil
	}
	return "", fmt.Errorf("%s.pub holds no public key", path)
}

// identity is a private key plus the public spec naming it, so a write can
// always keep the writer among the readers.
type identity struct {
	age  age.Identity
	spec string
}

// parseIdentities loads the private key(s) at path: every AGE-SECRET-KEY-
// line in an age identity file, or the one key in an SSH private key. An
// encrypted SSH key is unlocked with the same passphrase input the store's
// passphrase mode uses — one field, whichever thing needs unlocking.
//
// Plural because age's own identity-file convention allows several keys in
// one file (age-keygen >> identities.txt is the documented way to
// accumulate them), and a version of this function that read only the
// first line — found by review — silently dropped every key
// after it: a store actually protected by the second key in the file
// reported kv.wrongkey with the correct key sitting right there on disk.
func parseIdentities(req plugin.Request, path string) ([]identity, *view.Error) {
	data, err := os.ReadFile(pathguard.ExpandTilde(path))
	if err != nil {
		return nil, view.Errorf("kv.identity.unreadable", "reading %s: %v", path, err).
			WithHint(identityName(req.Surface()) + " takes a private key file, e.g. ~/.ssh/id_ed25519").
			WithInput(pathin.Input("identity", err))
	}
	// An age identity file: one or more "AGE-SECRET-KEY-1…" lines, comments
	// and blank lines allowed. Checked by the first meaningful line the same
	// way as before — an SSH private key's first line is never this prefix —
	// but every such line in the file is then parsed, not just that one.
	if strings.HasPrefix(firstMeaningfulLine(string(data)), "AGE-SECRET-KEY-") {
		var ids []identity
		for _, line := range meaningfulLines(string(data)) {
			if !strings.HasPrefix(line, "AGE-SECRET-KEY-") {
				continue
			}
			id, err := age.ParseX25519Identity(line)
			if err != nil {
				return nil, view.Errorf("kv.identity.invalid", "parsing %s: %v", path, err).WithInput("identity")
			}
			ids = append(ids, identity{age: id, spec: id.Recipient().String()})
		}
		return ids, nil
	}

	raw, err := ssh.ParseRawPrivateKey(data)
	if isLocked(err) {
		var verr *view.Error
		if raw, verr = unlockSSHKey(req, path, data); verr != nil {
			return nil, verr
		}
		err = nil
	}
	if err != nil {
		return nil, view.Errorf("kv.identity.invalid", "parsing %s: %v", path, err).
			WithHint("supported: age identity files, ssh-ed25519 and ssh-rsa private keys").WithInput("identity")
	}

	ageID, err := ageIdentityFromSSH(raw)
	if err != nil {
		return nil, view.Errorf("kv.identity.invalid", "%s: %v", path, err).
			WithHint("age supports ssh-ed25519 and ssh-rsa keys").WithInput("identity")
	}
	// The authorized-keys line is exactly the spec --recipient accepts, so
	// the key that wrote the store can be recorded as one of its readers.
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return nil, view.Errorf("kv.identity.invalid", "%s: %v", path, err).WithInput("identity")
	}
	spec := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	// The .pub sibling carries the comment ("me@laptop"), which is the only
	// human-readable part of a key and the one thing `kv recipients` can show
	// a person who is trying to work out whose key is whose.
	if data, err := os.ReadFile(pathguard.ExpandTilde(path) + ".pub"); err == nil {
		if line := firstMeaningfulLine(string(data)); sameKey(line, spec) {
			spec = line
		}
	}
	return []identity{{age: ageID, spec: spec}}, nil
}

// isLocked reports whether a key failed to parse only because it is
// passphrase-protected.
func isLocked(err error) bool {
	var locked *ssh.PassphraseMissingError
	return errors.As(err, &locked)
}

// keyPassphraseTries is how many attempts a person gets at a mistyped
// passphrase before we stop asking, the same count ssh itself allows.
const keyPassphraseTries = 3

// keyPassphrases caches what unlocked a key, by path. A single command often
// both reads and rewrites the store, and being asked for the same passphrase
// twice in a row reads as a failure rather than a step. It is keyed by path
// and kept apart from the store passphrase: they are different secrets, and
// silently trying one as the other would produce a confusing failure.
var keyPassphrases = map[string]string{}

// unlockSSHKey decrypts a passphrase-protected private key, asking for the
// passphrase when there is somebody there to ask.
//
// This is what ssh-agent cannot do for us. An agent signs; it never decrypts,
// and it will not hand out the key material age needs to derive a shared
// secret — age's own README says "ssh-agent is not supported". So having the
// key loaded in your agent does not help here, and the honest response to a
// locked key is the one ssh gives: ask.
//
// Every other surface gets the coded error instead. An MCP server, a pipe and
// a completion keystroke have nobody at the other end, and a process blocked
// forever on a read nobody will answer is worse than a refusal you can act on.
func unlockSSHKey(req plugin.Request, path string, data []byte) (any, *view.Error) {
	try := func(pass string) (any, bool) {
		if pass == "" {
			return nil, false
		}
		raw, err := ssh.ParseRawPrivateKeyWithPassphrase(data, []byte(pass))
		return raw, err == nil
	}
	supplied := lookupPassphrase(req)
	if raw, ok := try(supplied); ok {
		return raw, nil
	}
	if raw, ok := try(keyPassphrases[path]); ok {
		return raw, nil
	}
	// A supplied passphrase that does not fit the key is not the end of it:
	// there is one --passphrase and two things it could be unlocking, and
	// migrating a passphrase store to a key needs both at once. The prompt
	// names the file, so which one is being asked for is never in doubt.
	if canUnlock(req) {
		for range keyPassphraseTries {
			pass, err := promptKeyPassphrase(path)
			if err != nil || pass == "" {
				break
			}
			if raw, ok := try(pass); ok {
				keyPassphrases[path] = pass
				return raw, nil
			}
			waitline.Yield()
			fmt.Fprintln(os.Stderr, "Wrong passphrase.")
		}
		return nil, view.Errorf("kv.identity.locked", "could not unlock %s", path).
			WithHint("that is the key's own passphrase, not the store's — or " + keyThatNeedsNone(req.Surface())).
			WithInput("passphrase")
	}
	if supplied != "" {
		return nil, view.Errorf("kv.identity.locked", "wrong passphrase for %s", path).
			WithHint("this is the passphrase of the key itself, not of the store").WithInput("passphrase")
	}
	return nil, view.Errorf("kv.identity.locked", "%s is passphrase-protected", path).
		WithHint(fmt.Sprintf(
			"ssh-agent cannot unlock it — an agent signs, it does not decrypt. "+
				"Set %s to the key's passphrase, or %s", passphraseEnv, keyThatNeedsNone(req.Surface()))).
		WithInput("passphrase")
}

// keyThatNeedsNone is the way to a key with no passphrase of its own, from
// where the caller stands. A locked key is met both creating a store and
// opening one, and kv.init, which the hint named either way, refuses a store
// that exists with kv.init.exists: there it is kv.rekey that adds a key,
// once the locked one has opened the store a last time.
func keyThatNeedsNone(sf plugin.Surface) string {
	if fileExists(storePath()) {
		return "add a key that needs none: " + sf.CapabilityWith("kv.rekey", "generate") +
			", once this one has opened the store"
	}
	return "use a key that needs none: " + sf.CapabilityWith("kv.init", "generate") + " makes one"
}

// ageIdentityFromSSH mirrors agessh.ParseIdentity's type switch, but over an
// already-decrypted key (ParseRawPrivateKey returns inconsistent types).
func ageIdentityFromSSH(raw any) (age.Identity, error) {
	switch k := raw.(type) {
	case *ed25519.PrivateKey:
		return agessh.NewEd25519Identity(*k)
	case ed25519.PrivateKey:
		return agessh.NewEd25519Identity(k)
	case *rsa.PrivateKey:
		return agessh.NewRSAIdentity(k)
	}
	return nil, fmt.Errorf("unsupported SSH key type %T", raw)
}

// defaultIdentity is where `kv init --generate` puts the key it makes, and
// the last place identityPath looks.
//
// It lives beside the config rather than beside the store, so that a copy of
// the data directory — a backup, a synced folder, a container volume — is
// ciphertext and nothing else. Keeping the key next to what it opens is the
// mistake that makes an encrypted store an encrypted store in name only.
//
// "" where there is no config directory (config.Beside), and then there is no such key:
// neither one to open the store with nor a place to make one (noKeyPlace).
func defaultIdentity() string { return config.Beside(paths.KVIdentityFile) }

// noKeyPlace refuses to make a key where rta has no directory of its own to keep it in.
func noKeyPlace() *view.Error {
	return view.Errorf("kv.identity.nowhere",
		"there is no config directory to keep a key in: neither HOME nor XDG_CONFIG_HOME names one").
		WithHint("set RTA_CONFIG to where your config file is, or is to be, and the key is kept beside it — " +
			"or lock the store to a key you have, which " + identityEnv + " names")
}

// identityPath resolves the private key to unlock with: the flag first, then
// the environment, then the key this machine generated for itself.
//
// The env var is how an MCP server is handed a key-mode store's identity —
// the flag is Local, so it never arrives from a caller. The default file is
// what makes key mode usable without repeating yourself: set it up once,
// then `rta kv get x` needs no flags at all.
func identityPath(req plugin.Request) string {
	if p := req.String("identity"); p != "" {
		return p
	}
	if p := os.Getenv(identityEnv); p != "" {
		return p
	}
	if p := defaultIdentity(); fileExists(p) {
		return p
	}
	return ""
}

// suggestIdentities offers the private keys this machine already has: the one
// `kv init --generate` wrote, then whatever is in ~/.ssh. Filesystem paths
// complete on their own, but the answer is nearly always one of these, and it
// is a name people do not reliably remember.
//
// It reads directory entries and nothing else. Parsing a key would be enough
// to make a tab keystroke ask for a passphrase, which is the one thing a
// completion must never do.
// suggestRecipients completes the public half: who may read the store.
//
// The mirror image of suggestIdentities, and deliberately the same walk — the
// .pub siblings it skips are exactly the files this one wants. `kv rekey`
// decides who keeps access to everything already stored, which makes it the
// worst field in rta to fat-finger, and a public key is not a string anybody
// retypes correctly.
//
// Directory entries only, never a parse: the same rule suggestIdentities
// holds. Reading a key to decide whether to offer it would be work done on
// every keystroke, and being wrong about the contents is not a reason to hide
// a path somebody can see.
func suggestRecipients(_ context.Context, _ plugin.Request) []string {
	var out []string
	if p := defaultIdentity(); fileExists(p) {
		// Its own public half, which is what age derives from it — offered as
		// the identity path because that is what runInit and runRekey accept.
		out = append(out, p+"\tthe key kv.init made for this store")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	for _, p := range sshkeys.PublicKeys(filepath.Join(home, ".ssh")) {
		out = append(out, p+"\tSSH public key")
	}
	return out
}

func suggestIdentities(_ context.Context, _ plugin.Request) []string {
	var out []string
	if p := defaultIdentity(); fileExists(p) {
		out = append(out, p+"\tthe key kv.init made for this store")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	// The private half of a key pair, and not config, known_hosts or an
	// authorized_keys file — decided by the file's own PEM preamble rather
	// than by its name, so a key called anything but id_* is still offered.
	for _, p := range sshkeys.PrivateKeys(filepath.Join(home, ".ssh")) {
		out = append(out, p+"\tSSH private key")
	}
	return out
}

// lockedKey reports whether this key file would need a passphrase before it
// could decrypt anything. It is asked on behalf of somebody who is not here:
// `rta doctor` reporting what an MCP server inherits, and `kv status` saying
// whether this shell can open the store without a question.
func lockedKey(path string) bool {
	data, err := os.ReadFile(pathguard.ExpandTilde(path))
	if err != nil {
		return false // unreadable is a different problem, reported elsewhere
	}
	if strings.HasPrefix(firstMeaningfulLine(string(data)), "AGE-SECRET-KEY-") {
		return false
	}
	_, err = ssh.ParseRawPrivateKey(data)
	return isLocked(err)
}

// identityReadable reports whether the identity file can be opened at all.
//
// lockedKey deliberately answers false for a file it could not read — "is it
// passphrase-protected" is a question about a key it managed to parse — and
// unlockAvailability tested that before anything else, so an unreadable or
// absent identity arrived as "yes, this unlocks the store".
func identityReadable(path string) bool {
	_, err := os.ReadFile(pathguard.ExpandTilde(path))
	return err == nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// generateIdentity writes a fresh age key for this store and returns its path
// and public recipient.
//
// A dedicated key rather than your SSH login key, which is the whole point:
// if id_ed25519 both logs you into production and decrypts your secrets, one
// leaked file costs you both. This one can only ever open this store. sf is
// the surface asking, for the names its refusal gives the other way.
func generateIdentity(sf plugin.Surface, path string) (spec string, verr *view.Error) {
	if fileExists(path) {
		hint := "name that key instead of making another — " + sf.CapabilityWith("kv.init", "identity") +
			" or " + sf.CapabilityWith("kv.rekey", "recipient") + " — or move it aside first"
		if sf == plugin.SurfaceMCP {
			hint = "the operator can name that key instead of making another, or move it aside first"
		}
		return "", view.Errorf("kv.identity.exists", "%s already exists", path).WithHint(hint)
	}
	return writeIdentity(path, "# age identity for rta kv. Whoever holds this file can read the store.\n"+
		"# Back it up: losing it loses every secret in the store.\n")
}

// writeIdentity makes an age key at path under header, which says what it opens,
// and returns its public half.
func writeIdentity(path, header string) (spec string, verr *view.Error) {
	if path == "" {
		return "", noKeyPlace()
	}
	// X25519, not a post-quantum key: age refuses to mix the two in one store,
	// so a generated key could no longer join one locked to SSH or X25519 keys.
	id, err := age.GenerateX25519Identity() //nolint:staticcheck // see above
	if err != nil {
		return "", view.Errorf("kv.identity.generate", "generating a key: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", view.Errorf("kv.identity.generate", "creating %s: %v", filepath.Dir(path), err)
	}
	body := header + id.String() + "\n"
	// O_EXCL: never clobber a key, even in the race between the caller's check
	// and this write. A silently replaced key is a store nobody can open.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", view.Errorf("kv.identity.generate", "writing %s: %v", path, err)
	}
	_, werr := f.WriteString(body)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		return "", view.Errorf("kv.identity.generate", "writing %s: %v", path, firstErr(werr, cerr))
	}
	return id.Recipient().String(), nil
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// ScryptWorkFactor overrides age's default passphrase hardening. Zero keeps
// age's own calibration (~1s per unlock), which is the right cost for a
// secret store and the only value shipped. Tests lower it: they encrypt and
// decrypt hundreds of times, and what they are checking is never the KDF.
//
// Exported, as guard's and operator's are, for the suites outside this package
// that drive a real store: the TUI's and the commands'. They paid the full
// derivation, ten times slower under the race detector, so one TUI test took
// 25 s and the TUI's race pass was CI's longest job. It shapes only what this
// process writes: a store made elsewhere costs what it was made with.
var ScryptWorkFactor = 0

// scryptTurn is how many passphrase derivations this process runs at once:
// one. Each holds about 256 MiB for about a second at age's own work factor,
// and an MCP server answers calls side by side, so sixteen kv reads from one
// agent (kv.list needs no grant) held 4.3 GB at once: a laptop swapping, or a
// pod killed, over calls nobody chose to make. One at a time keeps the peak at
// one derivation's, and a queued call waits only the second it would have
// spent anyway. A store locked to keys derives nothing and never waits.
var scryptTurn = turn.New()

// ended is the refusal for a call that ended before the store was opened, or
// written: while it waited its turn, or in the half second that a passphrase takes.
// Not wrongKey, which ends the store's session over a passphrase that was never wrong.
func ended(what string) *view.Error {
	return view.Errorf("kv.cancelled", "the store was not %s: the call was ended before that", what)
}

// decrypt is age.Decrypt, in scryptTurn when one of the identities is a
// passphrase: the derivation runs as the header is opened. It fails with ctx's
// error, and derives nothing, when ctx ends before the turn comes.
func decrypt(ctx context.Context, ciphertext []byte, identities ...age.Identity) (io.Reader, error) {
	if slices.ContainsFunc(identities, func(id age.Identity) bool {
		_, ok := id.(*age.ScryptIdentity)
		return ok
	}) {
		release, err := scryptTurn.Take(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	return age.Decrypt(bytes.NewReader(ciphertext), identities...)
}

// encrypt is age.Encrypt, in scryptTurn when one of the recipients is a
// passphrase: the derivation runs as the file key is wrapped, before the
// writer is returned. It fails as decrypt does when ctx ends first.
func encrypt(ctx context.Context, dst io.Writer, recipients ...age.Recipient) (io.WriteCloser, error) {
	if slices.ContainsFunc(recipients, func(r age.Recipient) bool {
		_, ok := r.(*age.ScryptRecipient)
		return ok
	}) {
		release, err := scryptTurn.Take(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	return age.Encrypt(dst, recipients...)
}

// keyMode names how the store is currently locked.
type keyMode string

const (
	modePassphrase keyMode = "passphrase"
	modeKeys       keyMode = "keys"
)

// currentMode reports how the store on disk is locked right now, and for one locked to
// keys, the keys kv.recipients lists.
//
// **The store says which, and not the file beside it.** kv.recipients is plaintext that
// anyone who can write the data directory can write without holding a key, and it used
// to decide. So a list laid beside a store that a passphrase locks made it a store of
// keys: the next write with the passphrase at hand encrypted every secret to the keys of
// whoever wrote the list, and locked the owner out. And a re-key cut off between its two
// files left a store of keys with no list, which was taken for a passphrase's and opened
// for nobody. A list beside a passphrase's store is a file rta did not write, and nothing
// reads a key from it.
//
// The list decides only where the store says nothing: there is none yet, and writeKeys
// refuses a list that was there first.
func currentMode() (keyMode, []string, *view.Error) { return modeOf(storeLock()) }

// modeOf is currentMode for a store that is locked as locked says. Whoever has opened the
// store asks it with the lock of the bytes they opened (store.lock): deriving the key of a
// passphrase takes long enough for another file to be put there, and a question to the
// disk afterwards was answered by that one.
func modeOf(locked keyMode) (keyMode, []string, *view.Error) {
	if locked == modePassphrase {
		return modePassphrase, nil, nil
	}
	specs, verr := loadRecipients()
	if verr != nil {
		return "", nil, verr
	}
	if locked == modeKeys || len(specs) > 0 {
		return modeKeys, specs, nil
	}
	return modePassphrase, nil, nil
}

// The first lines of an age file: what it is, and how the first of its readers opens it.
// A passphrase is always the only one.
const (
	ageFile           = "age-encryption.org/v1\n"
	agePassphraseFile = ageFile + "-> scrypt "
)

// storeLock is lockOf the store as it is on disk, "" when there is none.
func storeLock() keyMode {
	f, err := atomicfile.Open(storePath())
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(agePassphraseFile))
	n, _ := io.ReadFull(f, head)
	return lockOf(head[:n])
}

// lockOf is how the header that the bytes of a store begin with says it is locked, "" for
// what is no age file. The header is sealed with the key it wraps, so a changed one opens
// for nobody, and one that was opened said the truth.
func lockOf(data []byte) keyMode {
	switch {
	case bytes.HasPrefix(data, []byte(agePassphraseFile)):
		return modePassphrase
	case bytes.HasPrefix(data, []byte(ageFile)):
		return modeKeys
	}
	return ""
}

// readKeys resolves what can decrypt a store that is locked as locked says.
//
// The store decides (modeOf), not the flags: during a migration to key mode
// the caller supplies both a passphrase and an identity, and the store on
// disk is still the passphrase-encrypted one. Choosing on the presence of
// --identity would try the new key against the old file and fail.
func readKeys(req plugin.Request, locked keyMode) ([]age.Identity, *view.Error) {
	mode, specs, verr := modeOf(locked)
	if verr != nil {
		return nil, verr
	}
	if mode == modeKeys {
		path := identityPath(req)
		if path == "" {
			return nil, identityRequired(req.Surface(), specs)
		}
		// The passphrase is optional here: it only matters if the key file
		// itself is locked, so a missing one is not an error yet.
		ids, verr := parseIdentities(req, path)
		if verr != nil {
			return nil, verr
		}
		out := make([]age.Identity, len(ids))
		for i, id := range ids {
			out[i] = id.age
		}
		return out, nil
	}
	passphrase, verr := resolvePassphrase(req)
	if verr != nil {
		return nil, verr
	}
	id, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, view.Errorf("kv.passphrase.invalid", "%v", err).WithInput("passphrase")
	}
	return []age.Identity{id}, nil
}

// writeKeys resolves what the store should be encrypted to after this write.
//
// The store decides (modeOf), not the flags. An ordinary write re-encrypts to
// exactly the keys already recorded, so `kv set` cannot change who can read
// the store — not even by naming a different identity, which used to quietly
// add that key to the readers. Changing the lock is `kv rekey`, and it is
// destructive for the reason this is not.
//
// The first write is the exception, because there is nothing yet to change:
// naming a key when no store exists is how somebody says "lock it with this",
// and asking them for a passphrase in reply asks for the very thing they were
// avoiding.
//
// s is the store as it was read: how it was locked ("" for the first write) and its own
// record of who it was last encrypted to, both from the ciphertext just decrypted — the
// one thing this function trusts more than the files as they are by now. current is the
// canonical set this write commits to, for the caller to embed back into
// the store it is about to write, so the next write has something to check.
func writeKeys(req plugin.Request, s store) (recipients []age.Recipient, specs, current []string, verr *view.Error) {
	first := s.lock == ""
	mode, stored, verr := modeOf(s.lock)
	if verr != nil {
		return nil, nil, nil, verr
	}
	if mode == modeKeys {
		// **A recipients file with no store behind it is not a lock anybody
		// chose.** Nothing rta does produces that state: saveTo writes the
		// recipients only once the ciphertext is on disk, and kv.init refuses
		// outright when a recipients file is already there. So the pairing
		// exists exactly one way — somebody wrote the file directly.
		//
		// It mattered because the mismatch guard below cannot fire on a first
		// write: there is no ciphertext yet, so it holds no record and there is
		// nothing to compare. An operator who had never run `kv init` — the
		// path kv's own doc calls the one that needs no setup — would have
		// their first `kv set` create a store encrypted to a planted key and
		// to nothing else, locking them out of their own secret while handing
		// it to whoever planted it. Refusing costs a legitimate operator
		// nothing, because no legitimate operator is ever in this state.
		if first {
			return nil, nil, nil, view.Errorf("kv.recipients.orphan",
				"%s lists keys but there is no store for them to unlock", recipientsPath()).
				WithHint("rta never writes that file on its own — it is written with the store, " +
					"never before it. Check whether those keys are yours (" + req.Surface().CapabilityName("kv.recipients") +
					"); if they are not, delete the file and start over with " + req.Surface().CapabilityName("kv.init"))
		}
		// kv.recipients has to be plaintext — the point of it is answering
		// "who can read this?" without unlocking anything — which also means
		// it is a file with no cryptographic tie to the store at all,
		// writable by anyone who can write to the data directory without
		// ever holding a key. The store's own record required a successful
		// decrypt to produce; kv.recipients did not. Trusting the file over the
		// ciphertext's own record is how a plaintext edit — no key, no
		// decrypt, nothing an audit of "who can open this" would catch —
		// turned an ordinary `kv set` into re-encrypting every existing
		// secret to an attacker's key, silently, on a write that named none
		// of them. A store written before there was a record has nothing to
		// check the list against, so there the list is not believed either.
		if !s.vouchesFor(stored) {
			return nil, nil, nil, view.Errorf("kv.recipients.mismatch", "%s", unprovenList(s)).
				WithHint("it may have been edited by hand or by something other than kv.rekey — compare " +
					req.Surface().CapabilityName("kv.recipients") + " against what you expect, and name the set " +
					"outright before writing again — " + rekeyOnly(req.Surface(), "the ones it should be"))
		}
		recipients, verr = recipientsFor(stored)
		return recipients, nil, stored, verr
	}

	identity := identityPath(req)
	if first {
		if verr := notOthersKey(req, identity); verr != nil {
			return nil, nil, nil, verr
		}
	}
	if identity == "" && first && askWhoReads(req) {
		if verr := s.overwritten(req.Surface()); verr != nil {
			return nil, nil, nil, verr
		}
		if _, verr := generateIdentity(req.Surface(), defaultIdentity()); verr != nil {
			return nil, nil, nil, verr
		}
		identity = defaultIdentity()
	}
	if identity == "" || !first {
		passphrase, verr := resolvePassphrase(req)
		if verr != nil {
			return nil, nil, nil, verr
		}
		r, err := age.NewScryptRecipient(passphrase)
		if err != nil {
			return nil, nil, nil, view.Errorf("kv.passphrase.invalid", "%v", err).WithInput("passphrase")
		}
		if ScryptWorkFactor > 0 {
			r.SetWorkFactor(ScryptWorkFactor)
		}
		return []age.Recipient{r}, nil, nil, nil
	}

	// First write, with a key named: lock it to that key, plus anyone else
	// this call names. The identity's own public half is non-negotiable — it
	// is what makes the writer one of the readers.
	var want []string
	for _, spec := range req.StringSlice("recipient") {
		_, canonical, err := parseRecipient(spec)
		if err != nil {
			return nil, nil, nil, view.Errorf("kv.recipient.invalid", "%v", err).
				WithHint(req.Surface().InputName("recipient") + " takes an age recipient, an SSH public key, or a path to one").
				WithInput("recipient")
		}
		want = mergeSpec(want, canonical)
	}
	ids, verr := parseIdentities(req, identity)
	if verr != nil {
		return nil, nil, nil, verr
	}
	// Every key in a multi-key identity file becomes a reader, not just the
	// first — the operator holds all of them, so all of them belong among
	// the keys this write cannot lock itself out from.
	for _, id := range ids {
		want = mergeSpec(want, id.spec)
	}
	recipients, verr = recipientsFor(want)
	return recipients, want, want, verr
}

// vouchesFor is whether stored, the keys of kv.recipients, are the readers that s itself
// says it has. None and none agree for a passphrase's store alone: one of keys that has
// neither a record nor a list has readers that nobody has named.
func (s store) vouchesFor(stored []string) bool {
	return s.lock == modePassphrase || len(s.Recipients) > 0 && slices.Equal(stored, s.Recipients)
}

// unprovenList says why the keys of kv.recipients are not taken for the readers of s.
func unprovenList(s store) string {
	if len(s.Recipients) == 0 {
		return "the store holds no record of who it is encrypted to, so kv.recipients cannot be checked"
	}
	return "kv.recipients does not match who the store is actually encrypted to"
}

// notOthersKey refuses to lock a store not made yet to a key that rta found and other
// accounts can read.
//
// The key beside the config is taken without being named, and RTA_CONFIG can put the config
// in a repository a team shares: a key committed there would be the lock of each member's own
// store, and all of them have it. rta makes the key for the account alone, and git gives a
// file back with the mode of any other. A key somebody named is theirs to choose, and one
// this call made is not looked at: a file system may keep no modes.
func notOthersKey(req plugin.Request, identity string) *view.Error {
	if identity == "" || req.Bool("generate") || req.String("identity") != "" || os.Getenv(identityEnv) != "" {
		return nil
	}
	if info, err := os.Stat(identity); err == nil && info.Mode().Perm()&0o077 != 0 {
		return view.Errorf("kv.identity.shared",
			"%s can be read by other accounts, so a new store is not locked to it without being told to", identity).
			WithHint("if the key is yours alone, `chmod 600 " + plugin.ShellWord(identity) + "` says so — or " +
				identityName(req.Surface()) + " names the key to lock the store to")
	}
	return nil
}

// mergeSpec adds a recipient unless the same key is already in the set.
func mergeSpec(want []string, spec string) []string {
	for _, existing := range want {
		if sameKey(existing, spec) {
			return want
		}
	}
	return append(want, spec)
}

// recipientsFor turns recorded specs into the recipients to encrypt to: as
// the keys they spell, never as paths (parseRecipientLiteral says why).
func recipientsFor(specs []string) ([]age.Recipient, *view.Error) {
	var out []age.Recipient
	for _, spec := range specs {
		r, err := parseRecipientLiteral(spec)
		if err != nil {
			return nil, view.Errorf("kv.recipient.invalid", "recorded recipient %q: %v", redactedSpec(spec), err)
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, view.Errorf("kv.recipient.none", "no recipients to encrypt to")
	}
	return out, nil
}

// refuseSilentIdentity stops a write from quietly ignoring an identity.
//
// On a passphrase store the flag has nothing to unlock, and it used to be
// dropped on the floor: the store stayed passphrase-locked and nothing said
// so. It is checked before the store is read, so nobody types a passphrase to
// be told afterwards that the flag they gave does nothing.
func refuseSilentIdentity(req plugin.Request) *view.Error {
	if req.String("identity") == "" || !fileExists(storePath()) {
		return nil
	}
	mode, _, verr := currentMode()
	if verr != nil || mode == modeKeys {
		return verr
	}
	// The switch is to the key as a reader, recipient. The hint named
	// identity, which never changes the set, and kv.rekey refuses a call
	// naming no reader with kv.rekey.nokey.
	sf := req.Surface()
	refusal := view.Errorf("kv.identity.wrongmode", "this store is locked with a passphrase, not keys")
	// **The identity can be the environment's.** RTA_KV_IDENTITY fills the
	// input of every call that names none (EnvFallback), so somebody who set
	// it for a store locked to keys, and then wrote to this one, was told that
	// --identity could not open it without having typed one, and the TUI opened
	// the form again on an identity box that was empty: the value was never in
	// it, and nothing typed there takes the environment's place. Named for what
	// it is, then, and on no box. Over MCP the identity is always the
	// operator's environment's, and identityName already says so.
	if env := os.Getenv(identityEnv); env != "" && req.String("identity") == env && sf != plugin.SurfaceMCP {
		return refusal.WithHint(identityEnv + " names a key, and a passphrase opens this store: unset it, and leave out " +
			identityName(sf) + ", to write with the passphrase, or to lock the store to that key, " +
			rekeyOnly(sf, "that key"))
	}
	return refusal.WithHint(identityName(sf) + " cannot open it, and writing does not change the lock — leave it out " +
		"to write with the passphrase, or to switch the store to that key, " + rekeyOnly(sf, "that key")).
		WithInput("identity")
}

// identityRequired is the refusal of a store locked to keys that was given no
// key to open it with. specs are the recipients it is locked to.
func identityRequired(sf plugin.Surface, specs []string) *view.Error {
	return view.Errorf("kv.identity.required", "this store is encrypted to keys, not a passphrase").
		WithHint(giveIdentity(sf, specs) + " — " + sf.CapabilityName("kv.recipients") + " lists who can read it").
		WithInput("identity")
}

// giveIdentity says how the caller on sf names the private key that opens a
// store locked to keys: the input, and over MCP the operator's variable, the
// one way an agent's call is ever given a key.
//
// **A store made with `kv init --generate` is locked to an age key, and its
// private half is somewhere other than the one place the hint used to send a
// reader.** `~/.ssh/id_ed25519` is right for a store locked to SSH keys and a
// dead end for this one: the key is the file `kv init --generate` wrote beside
// the config (defaultIdentity), looked for there without being told, and kept
// away from the store on purpose, so that a copy of the data directory is
// ciphertext and nothing else. The person who finds that out from this refusal
// is the one who restored a backup of the data directory onto another machine,
// and the sentence has to say that the key is the other half of the backup.
//
// Said to a person, who has the path in their own config directory, and never
// over MCP: what an agent is told is the operator's variable, and a filesystem
// path in a refusal an agent reads is a path the agent did not have.
func giveIdentity(sf plugin.Surface, specs []string) string {
	return nameIdentity(sf, specs, "give "+sf.InputName("identity"))
}

// hostIdentity is giveIdentity for a read that has no input to give: a profile's
// credential is opened from the environment and the default key file alone.
func hostIdentity(sf plugin.Surface, specs []string) string {
	return nameIdentity(sf, specs, "set "+identityEnv+" to")
}

// nameIdentity is the sentence both are, with how a person hands over the key.
func nameIdentity(sf plugin.Surface, specs []string, how string) string {
	if sf == plugin.SurfaceMCP {
		return "ask the operator to set " + identityEnv + " in the environment rta mcp serve runs in"
	}
	if len(specs) > 0 && !lockedToAgeKey(specs) {
		return how + " your private key, e.g. ~/.ssh/id_ed25519"
	}
	return how + " the private key of one of its recipients — " + generatedKeyNote()
}

// generatedKeyNote is where the key `kv init --generate` makes is looked for,
// and what that means for a copy of the store.
func generatedKeyNote() string {
	if defaultIdentity() == "" {
		return "the key `kv init --generate` made is beside the config file of where it was made, and there is no " +
			"config directory here: set RTA_CONFIG, or name the key"
	}
	return "`kv init --generate` keeps its key at " + defaultIdentity() +
		", where it is looked for without being told, so a backup of the store needs that file too"
}

// lockedToAgeKey reports whether any recipient the store is locked to is an
// age key, which is what a generated key is and an SSH key is not.
func lockedToAgeKey(specs []string) bool {
	for _, spec := range specs {
		if strings.HasPrefix(strings.TrimSpace(spec), "age1") {
			return true
		}
	}
	return false
}

// privateKeyFile reports whether a spec is a path to a private key on this
// machine — the file itself, not a public half of it.
//
// Read as parseRecipient reads it: a spec that spells a key is that key and
// no path, so a private key in a file named after somebody's recipient is
// not proof of holding theirs — the lockout guard takes this as that proof.
func privateKeyFile(spec string) bool {
	spec = strings.TrimSpace(spec)
	if _, err := parseRecipientLiteral(spec); err == nil {
		return false
	}
	data, err := os.ReadFile(pathguard.ExpandTilde(spec))
	return err == nil && isPrivateKey(firstMeaningfulLine(string(data)))
}

// heldHere lists the public halves of the private keys this machine can
// actually use right now.
//
// It is what the lockout guard is checked against: a recipient set is only
// safe to commit to if something in it opens with a key that is here. Naming
// somebody else's key and nothing of your own hands them the store and takes
// it from you in the same keystroke.
func heldHere(req plugin.Request, extra ...string) []string {
	held := append([]string{}, extra...)
	if p := identityPath(req); p != "" {
		// A failure here is not this function's business: it means the key
		// cannot be used, which is exactly what "not held" means.
		if ids, verr := parseIdentities(req, p); verr == nil {
			for _, id := range ids {
				if id.spec != "" {
					held = append(held, id.spec)
				}
			}
		}
	}
	return held
}

// canRead reports whether any key in want is one of the keys held here.
func canRead(want, held []string) bool {
	for _, spec := range want {
		for _, mine := range held {
			if sameKey(spec, mine) {
				return true
			}
		}
	}
	return false
}

// sameKey compares two recipient specs by the key material alone. An
// authorized-keys line carries a trailing comment ("me@laptop") that is
// documentation, not identity: --recipient ~/.ssh/id_ed25519.pub and the
// public half derived from --identity are the same key wearing different
// labels, and recording both would encrypt to one person twice.
func sameKey(a, b string) bool {
	keyOf := func(spec string) string {
		if fields := strings.Fields(spec); len(fields) >= 2 {
			return fields[0] + " " + fields[1]
		}
		return spec
	}
	return keyOf(a) == keyOf(b)
}

func firstMeaningfulLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

// meaningfulLines is firstMeaningfulLine's plural: every non-blank,
// non-comment line, in file order.
func meaningfulLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}
