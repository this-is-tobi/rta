package kv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"filippo.io/age"
	"golang.org/x/term"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/passkey"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The store on disk: one encrypted file, loaded whole and saved atomically
// under a lock, and every way a passphrase or identity reaches the unlock.

// kinds are what a stored value can be. They are a label for humans and a
// filter for kv.list, never a change in how the value is handled.
var kinds = []string{"string", "json", "certificate", "private-key", "public-key", "ssh-key", "file"}

// entry is one stored secret and what we know about it.
type entry struct {
	// Value is []byte, not string: encoding/json base64-encodes a []byte and
	// gets every byte back. A string field does not — encoding/json replaces
	// any byte sequence that is not valid UTF-8 with U+FFFD, which silently
	// destroyed anything binary (a DER certificate, a PKCS#12 bundle, a JKS
	// keystore) the moment it was stored, with no error at set, get, list or
	// show. There is nothing to detect after the fact: the damage happens
	// before encryption, so the original bytes are gone from the store.
	Value       []byte `json:"value"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Filename    string `json:"filename,omitempty"` // set when the value came from disk
	// Origin is how this entry came to exist: "typed", "agent", "piped",
	// "file:<name>", "profile:<name>".
	//
	// Separate from Filename because they answer different questions and only
	// one of them was ever being asked. Filename is an input to detectKind on
	// edit — a ".pem" is a certificate whatever the bytes look like — and it
	// is empty for anything not read off disk, which is most of the store. It
	// was also what the "Source" column printed, so that column was blank for
	// every secret somebody typed or a profile form created, and their real
	// provenance lived in the description or nowhere.
	//
	// It is worth recording rather than inferring because one of its values
	// cannot be inferred later at all: "agent" says an MCP caller wrote this,
	// which is exactly the fact an operator auditing their own store wants and
	// the one nothing else in the entry preserves.
	//
	// Empty on every entry written before this field existed; the surfaces
	// fall back to Filename there rather than claiming to know.
	Origin  string    `json:"origin,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// Previous is what this key held before each write over it, most recent
	// first, capped at maxRevisions (history.go). Inside the same encrypted
	// document as the live value, so keeping a past is no more exposure than
	// keeping a present.
	Previous []revision `json:"previous,omitempty"`
}

// Origin reports where an entry came from, for the surfaces.
//
// The fallback is what keeps an existing store honest: before Origin existed
// the only provenance recorded was a filename, so an entry that has one came
// from a file and an entry that has neither says nothing rather than guessing.
func (e entry) origin() string {
	if e.Origin != "" {
		return e.Origin
	}
	if e.Filename != "" {
		return "file:" + e.Filename
	}
	return ""
}

// store is the plaintext shape, only ever held in memory — on disk it exists
// solely as age-encrypted bytes.
type store struct {
	// Version identifies the on-disk format. Absent means "written before
	// this field existed", which is the one case decodeStore has to work out
	// for itself (legacy.go).
	Version int              `json:"version,omitempty"`
	Entries map[string]entry `json:"entries"`
	// Recipients is the store's own record of who it was last encrypted to —
	// written every time the store is, inside the ciphertext. kv.recipients
	// (crypt.go) holds the same information in plaintext beside the store,
	// because who can read it has to be answerable without unlocking
	// anything — but that also means it is a file with no cryptographic
	// relationship to the store at all, editable by anyone who can write to
	// the data directory without ever holding a key. This copy is what an
	// ordinary write checks kv.recipients against before trusting it:
	// producing THIS value required successfully decrypting the store,
	// which only someone holding a real key can do. Empty on a store that a
	// passphrase locks, and on one of keys written before this field existed,
	// whose list nothing vouches for: kv rekey --only starts its record.
	Recipients []string `json:"recipients,omitempty"`
	// Removed is what `kv rm` set aside: one entry per name, whole, until
	// `kv restore` brings it back or `kv rm --purge` destroys it. Beside
	// Entries rather than a flag on an entry, so that every read of the
	// store keeps treating Entries as the store and nothing has to remember
	// to skip a tombstone.
	Removed map[string]removedEntry `json:"removed,omitempty"`
	// Exposed is which entries each machine's copy holds, by the public key of
	// that copy (exposed.go).
	Exposed map[string]map[string]exposure `json:"exposed,omitempty"`

	// digest is digestOf the file this was read from, "" for a store not on disk.
	digest string
	// lock is lockOf the same bytes, and "" for a store not on disk.
	lock keyMode
	// exposing is the entries this call exposes, which the copy cannot name yet
	// (settleExposed).
	exposing map[string]bool
	// here is exposedHere, for a store made from the copy.
	here map[string]exposure
	// reading says that this is a call that changes nothing, bringing the copy up to
	// date on the way (settleCopy).
	reading bool
}

func storePath() string { return filepath.Join(itemstore.DataDir(), storeFile) }

// lockStore serializes kv's own read-modify-write writes (set, rename,
// remove, rekey) across processes and goroutines, the same way
// internal/grant locks grants.json — via the same internal/filelock
// mechanism grant's own lock was extracted into.
//
// Every one of those writes decrypts the whole store, mutates one thing in
// memory, and re-encrypts and writes the whole thing back, with nothing
// between the load and the save stopping a second writer from doing the
// same and one of them losing its change with no error on either side. The
// MCP bridge dispatches every tools/call in its own goroutine, so two calls
// each doing their own load..save is the ordinary case for an agent
// pipelining requests, not an exotic one — "the window is only
// milliseconds" is not a defense against that.
//
// kv.edit is deliberately not wrapped in this: it holds an external editor
// open for as long as somebody is looking at it, and serializing every
// other write behind that would be a worse regression than the race it
// already narrows for itself by re-reading right before its own save (see
// edit.go) — though that final re-read-and-save step does take this lock
// too, closing the residual window that re-read alone left.
func lockStore() (release func(), verr *view.Error) { return lockStoreWithin(filelock.DefaultTimeout) }

func lockStoreWithin(wait time.Duration) (release func(), verr *view.Error) {
	release, err := filelock.Acquire(lockPath(), filelock.DefaultStale, filelock.DefaultRetry, wait)
	if err != nil {
		verr := filelock.Failed(err, "kv.store.lock", "acquiring the store lock")
		if verr.Code == "kv.store.lock" {
			verr = verr.WithHint("another rta is writing the store — run this again once it is done")
		}
		return nil, verr
	}
	return release, nil
}

func lockPath() string { return filepath.Join(itemstore.DataDir(), "kv.lock") }

// lockToWrite is lockStore for a write that opens the store under it: what a person
// has to type for that is asked for first.
//
// Asked under the lock, it was held for as long as somebody looks for a passphrase,
// and every other write was refused meanwhile, `kv unexpose` among them, which is
// to be at once. The answer is remembered (prompted, keyPassphrases), so the load
// under the lock asks nothing; it is also what checks it.
func lockToWrite(ctx context.Context, req plugin.Request) (release func(), verr *view.Error) {
	if canUnlock(req) {
		if fileExists(storePath()) {
			if _, verr := readKeys(req, storeLock()); verr != nil {
				return nil, verr
			}
		}
	}
	return lockStore()
}

// detectKind reads the value well enough to label it. It looks only at
// structure, never at content: nothing here is logged or shown.
func detectKind(value, filename string) string {
	trimmed := strings.TrimSpace(value)
	switch {
	case strings.Contains(trimmed, "-----BEGIN CERTIFICATE-----"):
		return "certificate"
	case strings.Contains(trimmed, "PRIVATE KEY-----"):
		return "private-key"
	case strings.Contains(trimmed, "PUBLIC KEY-----"):
		return "public-key"
	case strings.HasPrefix(trimmed, "ssh-") || strings.HasPrefix(trimmed, "ecdsa-sha2-"):
		return "ssh-key"
	case (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)):
		return "json"
	// Bytes that are not text are a file whatever carried them in. A value
	// piped through --file /dev/stdin has no filename (valueToStore), and a
	// DER certificate or a keystore sent that way was labelled a string —
	// which kv edit, refusing it as not text, then printed beside the refusal.
	// Not text is what kv edit means by it: not valid UTF-8.
	case filename != "" || !utf8.ValidString(value):
		return "file"
	default:
		return "string"
	}
}

// lookupPassphrase returns a passphrase if one was supplied, without
// prompting or failing — for the places where it is optional.
func lookupPassphrase(req plugin.Request) string {
	if p := req.String("passphrase"); p != "" {
		return p
	}
	return os.Getenv(passphraseEnv)
}

// givenPassphrase is the passphrase the caller supplied itself — a flag, a form's
// box — and "" when there is none or the only one is the environment's. A form's
// box is filled from RTA_KV_PASSPHRASE when it is set (EnvFallback), so the
// environment's own arrives in the request looking like a typed one; what is
// equal to it is taken to be it.
func givenPassphrase(req plugin.Request) string {
	if p := req.String("passphrase"); p != os.Getenv(passphraseEnv) {
		return p
	}
	return ""
}

// passphraseSource says where the passphrase lookupPassphrase found came from.
func passphraseSource(req plugin.Request) string {
	if givenPassphrase(req) != "" {
		return "given"
	}
	return "from the environment"
}

// passphraseHint is how a caller on sf is told to supply the store's passphrase.
//
// Never as an argument on the command line: it lands in the shell's history and
// in `ps`, which is what the variable and the prompt are for. A command line that
// got here had no terminal to ask at, so the answer is one, or the variable.
func passphraseHint(sf plugin.Surface) string {
	switch sf {
	case plugin.SurfaceMCP:
		// Both ways, the key named as the better one. A passphrase in a
		// server's environment is the passphrase written into a client's
		// configuration in the clear, which rta doctor warns about, and was the
		// only way this offered; a store locked to a key is opened by the server
		// from a file kept beside the config, with no passphrase in any file.
		return "ask the operator to set " + passphraseEnv + " in the environment rta mcp serve runs in, " +
			"or, better, to lock the store to a key file this server can read, which keeps no passphrase in its configuration"
	case plugin.SurfaceTUI:
		return fmt.Sprintf("set %s or give %s", passphraseEnv, sf.InputName("passphrase"))
	}
	return "run it at a terminal, or set " + passphraseEnv
}

// promptPassphrase is overridable in tests; it reads from the terminal.
var promptPassphrase = func() (string, error) {
	secret, err := readSecret("Passphrase: ")
	return string(secret), err
}

// newStoreNote is what a person is told before choosing how a store that does
// not exist yet is locked (askWhoReads). The things it says are the ones that
// cannot be taken back afterwards: nothing recovers a forgotten passphrase, an
// MCP server — which inherits an environment and has no terminal — opens a
// passphrase store only from the passphrase in that environment, and the key
// file that is the other lock is read by anything running as the person
// (docs/20-using/50-secrets.md).
func newStoreNote() string {
	return "New store. A passphrase, of at least 8 characters, is typed each time and cannot\n" +
		"be recovered, and agents cannot use a passphrase store unless " + passphraseEnv + "\n" +
		"is set in their server's environment. A key file needs no passphrase: rta opens\n" +
		"the store with it for you and for an agent's server, whose calls still need your\n" +
		"grant, and anything running as you can read it. It would be kept at\n" +
		"  " + defaultIdentity()
}

// newLock is the answer askWhoReads was given, once a process: "" until it asks.
var newLock string

// askWhoReads is whether the store about to be made is to be locked to a key
// file made for it: generate says so, or the person at a terminal, asked.
//
// The first store used to be a passphrase store whatever it was for, with a
// note before the prompt saying what that meant to an agent and another
// command, `kv init --generate`, for the other lock. A store made for an agent
// was then one its server could not open until the passphrase was written into
// the client's configuration in the clear. Asked only when nothing has chosen:
// a passphrase given or in the environment is a choice, and so is a key named,
// which the callers check first. An unanswered question is the passphrase, as
// it was before it was asked.
func askWhoReads(req plugin.Request) bool {
	if req.Bool("generate") {
		return true
	}
	if !canUnlock(req) || req.DryRun || lookupPassphrase(req) != "" || prompted != "" {
		return false
	}
	// Nowhere to keep a key is no choice to put to anybody.
	if defaultIdentity() == "" {
		return false
	}
	if newLock == "" {
		newLock = "passphrase"
		if key, err := promptWhoReads(); err == nil && key {
			newLock = "key"
		}
	}
	return newLock == "key"
}

// promptWhoReads asks the question askWhoReads puts, after newStoreNote, and
// reports a yes. No is the default, the passphrase store a first write has
// always made. Overridable in tests.
var promptWhoReads = func() (key bool, err error) {
	answer, err := readAnswer(newStoreNote() + "\nLock it to a key file instead of a passphrase? [y/N] ")
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, err
	}
	return false, err
}

// readAnswer reads one line typed at the terminal, shown as it is typed. A
// byte at a time, so nothing typed after it is taken from the passphrase prompt
// that follows, which reads the same descriptor (readSecret). The whole line is
// read and its first 64 bytes kept: stopping at the 64th left the rest of a
// longer line for that prompt, which took it as the first answer.
var readAnswer = func(prompt string) (string, error) {
	defer shutdown.Prompting()()
	fmt.Fprint(os.Stderr, charset.Shown(os.Getenv, prompt))
	in, done := answerFrom()
	defer done()
	var line []byte
	one := make([]byte, 1)
	for {
		n, err := in.Read(one)
		if n == 1 && one[0] == '\n' {
			break
		}
		if n == 1 && len(line) < 64 {
			line = append(line, one[0])
		}
		if err != nil {
			return string(line), err
		}
	}
	return string(line), nil
}

// answerFrom is where readAnswer reads, overridable in tests.
var answerFrom = stdio.Terminal

// promptNewPassphrase asks for the passphrase of a store about to be created,
// twice, and after the question that chose it (askWhoReads): a typo in the only
// prompt there was is a store nobody can open, with the first secret already
// inside it. It returns both answers rather than deciding whether they match,
// so that the comparison lives in chooseNewPassphrase and a test can stub the
// terminal and still reach it. Overridable in tests.
var promptNewPassphrase = func() (first, again string, err error) {
	f, err := readSecret("New passphrase: ")
	// Nothing typed is no choice: asking it a second time would have a person
	// who pressed ^D, or enter, confirm an answer they had just withdrawn.
	if err != nil || len(f) == 0 {
		return "", "", err
	}
	// Before the second asking, as the guard's is (passkey.Prompt): a person who
	// has just typed a short one twice has been made to confirm what is about to
	// be refused.
	if verr := passkey.CheckNew(string(f), "kv.passphrase", "the store"); verr != nil {
		return "", "", verr
	}
	a, err := readSecret("Once more: ")
	return string(f), string(a), err
}

// readSecret is the terminal's masked read, a var so a test can answer the
// prompts without one.
var readSecret = stdio.ReadSecret

// promptKeyPassphrase asks for a private key's own passphrase, naming the file
// so it is clear which secret is wanted: the key's, not the store's. Also
// overridable in tests.
var promptKeyPassphrase = func(path string) (string, error) {
	secret, err := stdio.ReadSecret("Passphrase for " + path + ": ")
	return string(secret), err
}

// promptValue asks for the value kv set was given none of, naming the key it
// is for as the gate shows a record (textclean.Record): a key holding a
// control character or white space is spelled out rather than drawn, so the
// person typing a secret sees which entry it goes into. more reports that
// more than the line arrived with it, the rest of a paste that spanned lines
// (stdio.ReadSecretLine). Overridable in tests.
var promptValue = func(key string) (typed []byte, more bool, err error) {
	return stdio.ReadSecretLine("Value for " + textclean.Record(key) + ": ")
}

// canPrompt reports whether this request can reach a person at a terminal.
// Only a CLI request can: MCP has no terminal at the other end, and the TUI
// owns the screen (it asks with a masked form field instead).
var canPrompt = func(req plugin.Request) bool {
	// stdio.Real, not os.Stdin: after main takes fd 0 away from the children
	// os.Stdin is /dev/null, which is not a terminal — so this would answer
	// "no person here" on every CLI run and the passphrase prompt would never
	// appear.
	return req.Surface() == plugin.SurfaceCLI && term.IsTerminal(int(stdio.Real().Fd()))
}

// canUnlock reports whether a person can be asked for what opens or locks the store: at the
// terminal on standard input (canPrompt), or, for a call that took its value from there, at
// the terminal the pipe was typed at.
//
// `… | rta kv set <key> --file /dev/stdin` is how what another command prints is stored
// with nothing in argv, and at a terminal a store with a passphrase refused it and said to
// run it at a terminal. What opens the store is asked for once the value has been read to
// its end, so a command in the pipe with a question of its own has had its answer.
//
// For that call and no other. Standard input that is a pipe is somebody else's in every
// other one, and what is on the terminal may be too (stdio.OwnTerminal).
var canUnlock = func(req plugin.Request) bool {
	return canPrompt(req) ||
		req.Surface() == plugin.SurfaceCLI && throughDescriptor(req.String("file")) && behindPipe()
}

// behindPipe is overridable in tests.
var behindPipe = stdio.OwnTerminal

// prompted caches what the terminal prompt returned. A single command often
// both reads and rewrites the store (kv set, kv rm), and being asked for the
// same passphrase twice in a row reads as a failure. The cache lives as long
// as the process, which for the CLI is exactly one command.
var prompted string

// resolvePassphrase prefers the explicit flag, then the environment
// variable, then a terminal prompt — so the recommended path (env var) never
// reaches a CLI argument, and the interactive path never needs one either.
// Surfaces that cannot prompt get the coded error: a refusal they can act
// on, rather than a process blocked forever on a read nobody will answer.
//
// **No store on disk is what makes the answer a new passphrase**, the same
// test askPassphrase uses to decide between asking and choosing, and it is
// held to passkey's floor on whichever channel it arrived by: the flag, the
// environment, a form's box or the prompt. A store that exists is opened
// with the passphrase it was made with and chosen nothing, so one locked
// under a shorter passphrase before the floor keeps opening and keeps taking
// writes: the floor is on setting a passphrase, never on using one.
func resolvePassphrase(req plugin.Request) (string, *view.Error) {
	p, verr := givenOrAskedPassphrase(req)
	if verr != nil {
		return "", verr
	}
	if !fileExists(storePath()) {
		if verr := checkNewPassphrase(req, p); verr != nil {
			return "", verr
		}
	}
	return p, nil
}

// checkNewPassphrase holds the passphrase a store is about to be made with to
// the floor. Over MCP the passphrase is the environment's, which is the
// operator's, so the refusal says whose it is to change.
func checkNewPassphrase(req plugin.Request, passphrase string) *view.Error {
	verr := passkey.CheckNew(passphrase, "kv.passphrase", "the store")
	if verr != nil && req.Surface() == plugin.SurfaceMCP {
		verr = verr.WithHint("ask the operator to set a longer " + passphraseEnv +
			" in the environment rta mcp serve runs in")
	}
	return verr
}

// givenOrAskedPassphrase is resolvePassphrase's finding of the passphrase,
// before any judgement of it.
func givenOrAskedPassphrase(req plugin.Request) (string, *view.Error) {
	if p := lookupPassphrase(req); p != "" {
		return p, nil
	}
	if prompted != "" {
		return prompted, nil
	}
	hint := passphraseHint(req.Surface())
	if canUnlock(req) {
		p, verr := askPassphrase()
		if verr != nil {
			return "", verr
		}
		if p != "" {
			prompted = p
			return p, nil
		}
		// A prompt was shown and came back empty, enter or ^D: the hint for a
		// call with no terminal to ask at would send somebody who is at one to
		// where they already are.
		hint = "nothing was typed at the prompt — run it again and type one, or set " + passphraseEnv
	} else if req.Surface() == plugin.SurfaceCLI && behindPipe() {
		// At a terminal already, with something else on standard input.
		hint = "nobody was asked, since standard input is not the terminal here — run it with nothing piped " +
			"or redirected into it, or set " + passphraseEnv
	}
	return "", view.Errorf("kv.passphrase.missing", "no passphrase provided").WithHint(hint).
		WithInput("passphrase")
}

// askPassphrase is the terminal's answer to "what is the passphrase", or "" when
// there was none. No store on disk means the answer is about to create one, so
// it is chosen — told what it commits to and typed twice — rather than offered
// to something that would only fail to open it; the store being absent is the
// whole test, because every other way a passphrase is wanted has a store to
// check it against.
//
// A prompt that ends without an answer (^D, a terminal that closed) is no
// passphrase rather than an error of its own, as it was when the prompt was
// asked in resolvePassphrase: the caller says so as kv.passphrase.missing,
// which names the environment variable that answers it without a terminal.
func askPassphrase() (string, *view.Error) {
	if fileExists(storePath()) {
		p, err := promptPassphrase()
		if err != nil {
			return "", nil //nolint:nilerr // see above: an unanswered prompt is "no passphrase"
		}
		return p, nil
	}
	first, again, err := promptNewPassphrase()
	var refused *view.Error
	switch {
	case errors.As(err, &refused):
		return "", refused
	case err != nil:
		return "", nil //nolint:nilerr // see above: an unanswered prompt is "no passphrase"
	case first != again:
		return "", view.Errorf("kv.passphrase.mismatch", "the two answers differ — nothing was stored").
			WithHint("run it again and type the same passphrase both times")
	}
	return first, nil
}

// lockBeforeValue settles the lock on the store before a person is asked for a
// secret to put in it: the passphrase of one that exists is typed and checked
// by opening it, the passphrase of one about to be made is chosen. The secret
// was asked for first, and a wrong passphrase on an existing store then threw
// away what had just been typed, while a first store was locked with whatever
// was typed after it, once, with nothing to say the typing was the choice.
//
// What is asked here is remembered (prompted, keyPassphrases), so the load and
// save under the store lock that follow ask nothing. Only the passphrase mode
// is settled for a store not yet made: one that will be locked to a key asks
// nothing, and a recipients file with no store behind it is refused by
// writeKeys in its own words once there is a value to refuse.
func lockBeforeValue(ctx context.Context, req plugin.Request) *view.Error {
	if !canPrompt(req) || req.DryRun {
		return nil
	}
	if fileExists(storePath()) {
		_, verr := load(ctx, req)
		return verr
	}
	if mode, _, verr := currentMode(); verr != nil || mode != modePassphrase || identityPath(req) != "" {
		return verr
	}
	if askWhoReads(req) {
		return nil
	}
	_, verr := resolvePassphrase(req)
	return verr
}

// load decrypts the store. A missing file is an empty store — first use
// needs no setup step. A decrypt failure (wrong key or a corrupted file —
// age cannot tell them apart, and neither can we) is one coded error.
func load(ctx context.Context, req plugin.Request) (store, *view.Error) { return open(ctx, req, true) }

// open is load, with whether a key that does not fit ends the store session
// (wrongKey) left to the caller.
//
// Every use of the store ends it, because what was tried was what the session
// holds or might as well have. A question that only asks whether the store can
// be opened from the environment (Lacking, for `rta doctor`) is not a use: the
// passphrase it tried is the environment's, which wins over a session and says
// nothing about it, so a stale export would end an unlock the person typed into
// the TUI a minute ago for having been asked a question about the export.
func open(ctx context.Context, req plugin.Request, endSessionOnWrongKey bool) (store, *view.Error) {
	data, err := atomicfile.ReadFile(storePath())
	if os.IsNotExist(err) {
		return store{Entries: map[string]entry{}}, nil
	}
	if err != nil {
		return store{}, view.Errorf("kv.store.unreadable", "reading %s: %v", storePath(), err)
	}
	locked := lockOf(data)
	identities, verr := readKeys(req, locked)
	if verr != nil {
		return store{}, verr
	}
	r, err := decrypt(ctx, data, identities...)
	// Of one that opened as well. It took up to half a second, which is when a person who
	// changed their mind says so, and what follows prints the value, writes it to a file or
	// opens an editor on it.
	if ctx.Err() != nil {
		return store{}, ended("opened")
	}
	if err != nil {
		return store{}, wrongKey(req, endSessionOnWrongKey)
	}
	plaintext, err := io.ReadAll(r)
	if err != nil {
		return store{}, wrongKey(req, endSessionOnWrongKey)
	}
	s, verr := decodeStore(plaintext)
	if verr != nil {
		return store{}, verr
	}
	if s.Entries == nil {
		s.Entries = map[string]entry{}
	}
	s.digest, s.lock = digestOf(data), locked
	// A passphrase that just opened the store, typed into the TUI's masked
	// form, starts the store session (session.go). Only the TUI, only a
	// passphrase — an identity-mode open is the key file's business — and
	// only after the decrypt above succeeded, so what is remembered is known
	// to be the store's.
	//
	// Not the environment's own passphrase, which resolves into the same input
	// (EnvFallback) and so arrives here looking like a typed one. It is the
	// operator's standing channel, answers every later open by itself
	// (hostPassphrase), and remembering it would only start a session nobody
	// asked for: a header saying the store is unlocked from the first frame, and
	// an idle deadline that every refresh of a tile reading the store moves out
	// again, so that it never relocks.
	if req.Surface() == plugin.SurfaceTUI && identityPath(req) == "" {
		if p := givenPassphrase(req); p != "" {
			rememberSession(p)
		}
	}
	return s, nil
}

// wrongKey names the failure in terms of whatever the caller actually tried.
func wrongKey(req plugin.Request, endSession bool) *view.Error {
	// Whichever request carried the wrong secret, what the session holds is
	// not the store's passphrase any more — or never was. Ending it here,
	// at the one place "this did not open the store" is named, means a
	// stale session is re-asked rather than retried until its deadline.
	if endSession {
		forgetSession()
	}
	if identityPath(req) != "" {
		return view.Errorf("kv.wrongkey", "that key cannot decrypt the store").
			WithHint(req.Surface().CapabilityName("kv.recipients") + " lists the public keys it was encrypted to").
			WithInput("identity")
	}
	return view.Errorf("kv.wrongpass", "could not decrypt the store").
		WithHint("wrong passphrase, or the store file is corrupt").WithInput("passphrase")
}

// save encrypts and writes the store atomically: tmp file + rename, same
// discipline as the plaintext itemstore, so a crash mid-write can never
// leave a half-written store behind. The plan is what became of the exposed
// copy, for the receipt (copyPlan.receipt).
func save(ctx context.Context, req plugin.Request, s store) (copyPlan, *view.Error) {
	recipients, specs, current, verr := writeKeys(req, s)
	if verr != nil {
		return copyPlan{}, verr
	}
	// Keep the embedded record in step with whatever this write actually
	// commits to, so the next write has something trustworthy to check
	// kv.recipients against.
	s.Recipients = current
	return saveTo(ctx, req.Surface(), s, recipients, specs)
}

// saveTo is save with the recipients already decided — the re-key path, where
// the new set is computed rather than derived from the flags of a write.
// specs nil means the recorded set is unchanged. sf is the surface asking,
// for the names a refusal gives what to run next.
//
// Every write goes through here, which is what keeps the exposed copy in step
// with no caller having to remember it: decided before the store is encoded,
// since the marks are in it, and written as soon as the store is on disk, since
// until then its values are the old ones.
func saveTo(ctx context.Context, sf plugin.Surface, s store, recipients []age.Recipient, specs []string) (copyPlan, *view.Error) {
	// Every write stamps the current format, so a store only ever has to be
	// guessed at once — the write that follows the guess settles it. That is
	// also what makes this write the point of no return for a store whose
	// format was inferred, so the original is kept aside first.
	if needsBackup(s.Version) {
		// There is one such backup, so it is of the file that was read and of no other.
		if verr := s.overwritten(sf); verr != nil {
			return copyPlan{}, verr
		}
		backupUnstamped()
	}
	s.Version = storeVersion
	plan := s.settleExposed(sf)
	plaintext, err := json.Marshal(s)
	if err != nil {
		return copyPlan{}, view.Errorf("kv.store.encode", "encoding store: %v", err)
	}
	var buf bytes.Buffer
	w, err := encrypt(ctx, &buf, recipients...)
	if err != nil {
		if ctx.Err() != nil {
			return copyPlan{}, ended("written")
		}
		return copyPlan{}, view.Errorf("kv.store.encrypt", "encrypting store: %v", err)
	}
	if _, err := w.Write(plaintext); err != nil {
		return copyPlan{}, view.Errorf("kv.store.encrypt", "encrypting store: %v", err)
	}
	if err := w.Close(); err != nil {
		return copyPlan{}, view.Errorf("kv.store.encrypt", "finalizing store: %v", err)
	}
	if verr := s.overwritten(sf); verr != nil {
		return copyPlan{}, verr
	}
	if verr := writeAtomic(buf.Bytes()); verr != nil {
		return copyPlan{}, verr
	}
	plan.write(sf, s, digestOf(buf.Bytes()))
	// Only once the store is safely on disk in the new form: otherwise a
	// failed write would leave a recipients file describing a store that
	// nothing can open.
	if specs != nil {
		if verr := saveRecipients(specs); verr != nil {
			// The two writes are not atomic together, only each on its own —
			// so a failure here is not "nothing happened": the ciphertext
			// above already committed to the new recipient set, and only the
			// plaintext record of it failed to update. `rta kv recipients`
			// itself does not detect this (it reads the plaintext file, not
			// the ciphertext's own embedded record), so the hint has to say
			// so explicitly rather than leave an operator trusting a stale
			// answer to "who can decrypt this". Found by review.
			return plan, verr.WithHint("the store WAS re-encrypted to the new key set; only recording that " +
				"failed — " + sf.CapabilityName("kv.recipients") + " may now be stale until the next " +
				"successful write. Retry, or name the set outright — " + rekeyOnly(sf, "the set it should be"))
		}
	}
	return plan, nil
}

// overwritten refuses a write over a file that is not the one s was read from. Every rta waits
// for the store's lock, so something else put it there: a copy restored, a folder synced, or
// somebody who can write the directory. What it holds would be lost under the write.
func (s store) overwritten(sf plugin.Surface) *view.Error {
	if storeDigest() == s.digest {
		return nil
	}
	return view.Errorf("kv.store.changed",
		"something other than rta wrote %s while this had it open, so nothing was written", storePath()).
		WithHint("look at " + sf.CapabilityName("kv.status") + " and " + sf.CapabilityName("kv.recipients") +
			", and do it again if the store is the one you expect")
}

func writeAtomic(data []byte) *view.Error {
	if dir, err := paths.EnsureData(); err != nil {
		return filelock.Failed(err, "kv.store.mkdir", "creating "+dir)
	}
	// 0600, applied before the file exists under its real name: the
	// ciphertext is age-encrypted, but a store nobody else can open is still
	// a store nobody else needs to copy.
	if err := atomicfile.Write(storePath(), data, 0o600); err != nil {
		return view.Errorf("kv.store.write", "writing store: %v", err)
	}
	return nil
}

// notFound is the refusal for a key the store does not hold, and its hint is the
// next step that works from where the caller stands: with no store at all, how
// one is made; for a key that was removed, how it comes back; for a name that is
// a folder (`kv tree` draws them, a grant can be scoped to one), the keys in it,
// since the name was a reasonable guess at one of them; otherwise the listing. s
// is the store as loaded, for the hint that reads it.
//
// The removed keys are said because the listing does not hold them: "no key tok"
// over a pointer at a list without it is a secret somebody makes again, over one
// that was a command away. kv.list hands them to any caller that asks for the
// removed ones, an agent included, so naming one is no new reach.
//
// retry spells the call that was made, on another key: the not-found answer
// to a call on a key's drawing hands it back on the key (drawnHint).
func notFound(sf plugin.Surface, s store, key string, retry func(key string) string) *view.Error {
	verr := view.Errorf("kv.notfound", "no key %s", textclean.Record(key)).WithInput("key")
	if !fileExists(storePath()) {
		return verr.WithHint("no store yet — " + NoStoreNext(sf, key))
	}
	if hint := removedHint(sf, s, key); hint != "" {
		return verr.WithHint(textclean.Record(key) + hint)
	}
	if hint := drawnHint(s, key, retry); hint != "" {
		return verr.WithHint(hint)
	}
	if hint := folderHint(sf, s, key); hint != "" {
		return verr.WithHint(hint)
	}
	// The nearest name first, as a mistyped command is answered: `kv get
	// prod/db/pasword` was told only that kv.list lists every key. The names
	// are the ones kv.list hands any caller, so naming one is no new reach.
	hint := sf.CapabilityName("kv.list") + " lists every key"
	// Sorted: near.Word keeps the first of equally near names, and a map's order
	// would make the suggestion change between two identical calls.
	if nearest := near.Word(key, slices.Sorted(maps.Keys(s.Entries))); nearest != "" {
		hint = "did you mean " + textclean.Record(nearest) + "? " + hint
	} else if nearest := near.Word(key, slices.Sorted(maps.Keys(s.Removed))); nearest != "" {
		hint = "did you mean " + textclean.Record(nearest) + "? It" + removedHint(sf, s, nearest)
	}
	return verr.WithHint(hint)
}

// removedHint says of a key that it was removed, when, and what brings it back, to
// follow its name; or "" for one that was not.
func removedHint(sf plugin.Surface, s store, key string) string {
	r, removed := s.Removed[key]
	if !removed {
		return ""
	}
	return " was removed " + format.Ago(r.RemovedAt) + " — `" + sf.Call("kv.restore", keyArg(key)) + "` brings it back"
}

// notRemoved is notFound for the restore of a removed key. The names it can give
// are the removed ones: a live key, which is what notFound's guess, folder and
// listing are made of, is one the same call refuses.
func notRemoved(sf plugin.Surface, s store, key string) *view.Error {
	verr := view.Errorf("kv.notfound", "no removed key %s", textclean.Record(key)).WithInput("key")
	if !fileExists(storePath()) {
		return verr.WithHint("no store yet — " + NoStoreNext(sf, key))
	}
	if hint := drawnHint(s, key, restoreRetry(sf, 0)); hint != "" {
		return verr.WithHint(hint)
	}
	hint := "`" + listRemoved(sf) + "` lists what can be restored"
	if nearest := near.Word(key, slices.Sorted(maps.Keys(s.Removed))); nearest != "" {
		hint = "did you mean " + textclean.Record(nearest) + "? " + hint
	}
	return verr.WithHint(hint)
}

// listRemoved is the call that lists what kv.rm set aside.
func listRemoved(sf plugin.Surface) string {
	return sf.Call("kv.list", plugin.Arg{Name: "removed", Value: true})
}

// drawnHint hands over the call on the key that key is the drawing of, or ""
// when it is the drawing of no key the store holds, removed ones included
// (plugin.Drawing says why).
//
// No key is spelled as a drawing (checkKeyName refuses one opening with a
// quotation mark), and the listing hint below answered one by sending the
// agent to the list it had copied the cell from. The near-name guess missed
// it as well: the escapes put a key holding one line break four edits from
// its drawing, past what a guess allows.
func drawnHint(s store, key string, retry func(key string) string) string {
	return plugin.Drawing{What: "key", Retry: retry, Exists: func(name string) bool {
		_, live := s.Entries[name]
		_, removed := s.Removed[name]
		return live || removed
	}}.Hint(key)
}

// callOn is the retry a not-found answer spells (notFound): capability id
// called on a key, with more after it.
func callOn(sf plugin.Surface, id string, more ...plugin.Arg) func(key string) string {
	return func(key string) string { return sf.Call(id, append([]plugin.Arg{keyArg(key)}, more...)...) }
}

// removeRetry is kv.rm's retry, with --purge when the call had it, which is
// the difference between setting a key aside and destroying it.
func removeRetry(sf plugin.Surface, purge bool) func(key string) string {
	if purge {
		return callOn(sf, "kv.rm", plugin.Arg{Name: "purge", Value: true})
	}
	return callOn(sf, "kv.rm")
}

// restoreRetry is kv.restore's retry, naming the revision when the call did.
func restoreRetry(sf plugin.Surface, revision int) func(key string) string {
	if revision > 0 {
		return callOn(sf, "kv.restore", plugin.Arg{Name: "revision", Value: revision})
	}
	return callOn(sf, "kv.restore")
}

// envRetry is kv.env's retry: the keys the call named, with missing, the one
// not found, given as the key it drew.
func envRetry(sf plugin.Surface, keys []string, missing string) func(key string) string {
	return func(key string) string {
		given := slices.Clone(keys)
		for i, k := range given {
			if k == missing {
				given[i] = key
			}
		}
		return sf.Call("kv.env", plugin.Arg{Name: "key", Value: given, Positional: true})
	}
}

// maxFolderNames is how many of a folder's keys a hint spells out. A folder of
// forty keys is a listing, and the hint then says which listing.
const maxFolderNames = 4

// folderHint says that key names a folder and which keys are in it, or "" when
// it does not. The names are the ones kv.list hands any caller, so naming them
// here is no new reach: it is that listing, narrowed to the one place a person
// who typed a folder's name was looking.
func folderHint(sf plugin.Surface, s store, key string) string {
	folder := strings.TrimSuffix(key, "/") + "/"
	if folder == "/" {
		return ""
	}
	var inside []string
	for k := range s.Entries {
		if strings.HasPrefix(k, folder) {
			inside = append(inside, k)
		}
	}
	if len(inside) == 0 {
		return ""
	}
	sort.Strings(inside)
	shown := make([]string, 0, maxFolderNames)
	for _, k := range inside[:min(len(inside), maxFolderNames)] {
		shown = append(shown, textclean.Record(k))
	}
	named := strings.Join(shown, ", ")
	if len(inside) <= maxFolderNames {
		return textclean.Record(folder) + " is a folder: " + named
	}
	list := sf.Call("kv.list", plugin.Arg{Name: "folder", Value: folder, Positional: true})
	return fmt.Sprintf("%s is a folder of %s: %s and %d more — `%s` lists them", textclean.Record(folder),
		format.CountOf(len(inside), "key"), named, len(inside)-maxFolderNames, list)
}

// LockUnchosen reports whether a store about to be made has nothing choosing
// its lock: no store yet, no key this machine holds for it, and no passphrase
// in the environment. It is the case kv.set asks a person at a terminal about
// (askWhoReads), and the one the TUI asks about before its form, which hands
// the answer over as generate.
func LockUnchosen() bool {
	if fileExists(storePath()) {
		return false
	}
	if mode, _, verr := currentMode(); verr != nil || mode != modePassphrase {
		return false
	}
	none := plugin.NewRequest(nil, false, false)
	return identityPath(none) == "" && lookupPassphrase(none) == ""
}

// NoStoreNext is the next step every surface gives while there is no store, in
// one wording so that `kv status`, a refusal naming a missing key, `kv rekey`
// and `rta doctor` cannot send a person two different ways. The choice of lock
// is put where the store is made (askWhoReads, and the TUI's question before
// the form), not spelled out in every line that points there. An agent is told only that the call it has makes the
// store: which lock it gets is the operator's to choose, and a passphrase store
// is not the agent's to open.
func NoStoreNext(sf plugin.Surface, key any) string {
	if sf == plugin.SurfaceMCP {
		return sf.CapabilityName("kv.set") + " creates it the first time it runs"
	}
	return "`" + sf.Call("kv.set", keyArg(key)) + "` creates one, and asks you to lock it with a passphrase or a key file"
}

// identityName names the identity input for a hint, as the caller on sf
// gives it — and over MCP as the variable the operator sets, since identity
// is Local: no agent's schema has it, and a server unlocks the store from its
// own environment (unlockFields).
func identityName(sf plugin.Surface) string {
	if sf == plugin.SurfaceMCP {
		return "the operator's " + identityEnv
	}
	return sf.InputName("identity")
}

// rekeyOnly says how to name the store's readers outright — kv.rekey with
// only and recipient, naming keys — the recovery for a recorded set nothing
// can trust. Over MCP it is the operator's to run: recipient is Local, so no
// agent's call can carry the keys, and it is a command only a person at the
// terminal can give.
func rekeyOnly(sf plugin.Surface, keys string) string {
	if sf == plugin.SurfaceMCP {
		return plugin.AskOperator("kv rekey --only --recipient <" + keys + ">")
	}
	return sf.CapabilityWith("kv.rekey", "only", "recipient") + ", naming " + keys
}

// operatorsCall is a call that gives a Local input — identity, recipient —
// spelled as sf, the surface asking, makes it, and over MCP as the command
// the operator runs: the input is in no agent's schema, and a tool call
// carrying it had it dropped before kv.init or kv.rekey read it.
func operatorsCall(sf plugin.Surface, id string, args ...plugin.Arg) string {
	if sf == plugin.SurfaceMCP {
		return plugin.AskOperator(strings.TrimPrefix(plugin.SurfaceCLI.Call(id, args...), "rta "))
	}
	return sf.Call(id, args...)
}

// keyArg is a key given to a kv call Surface.Call spells, by its place.
func keyArg(key any) plugin.Arg { return plugin.Arg{Name: "key", Value: key, Positional: true} }

// HasStore reports whether a store has been made on this machine. The one
// fact about it that needs no passphrase, and the one that tells "that entry
// is not in it" from "there is nothing for it to be in".
func HasStore() bool { return fileExists(storePath()) }

// RefUnreadable reports whether a `secrets:` reference can only fail: it names
// the store, this machine has none, and nothing the environment gives takes its
// place. exported is whether the RTA_PROFILE_<NAME>_<INPUT> variable of the
// credential it fills is set, which beats the reference (profile.Fill) and
// leaves the store unread for it.
//
// Said of the store's absence and no further, because that is the one thing
// about a reference that is knowable without a passphrase. Whether an entry is
// in a store that exists only its owner's passphrase answers, and a listing is
// no place to ask for it.
//
// **One question for every page that grades a profile.** `rta profile list`
// called such a profile ok and `rta use` switched it on while `rta doctor` had
// warned about it the whole time, and the TUI's profile pane graded it from a
// copy of this test of its own that nothing held to the others.
func RefUnreadable(r config.SecretRef, exported bool) bool {
	return readsStore(r, exported) && !HasStore()
}

// readsStore is whether a call reads this reference from the store: it names
// the store, and no exported variable takes its place.
func readsStore(r config.SecretRef, exported bool) bool {
	return r.Scheme == "kv" && !exported
}

// EntriesRead is the store entries that profile name maps a credential onto and
// that a call through it reads, whether or not a store exists: in the order the
// profile states them, each once. What `rta doctor` grades against a store that
// does, and what UnreadableEntries is the missing-store half of.
//
// A credential an exported variable supplies is not counted, and the variable
// exists for the default instance only — a labeled instance reads none at all
// (profile.Bind), so its reference is read whatever is exported.
func EntriesRead(name string, p config.Profile) []string {
	var entries []string
	for _, key := range p.PluginKeys() {
		_, instance, _ := config.SplitKey(key)
		for _, r := range p.Plugins[key].SecretRefs() {
			_, exported := os.LookupEnv(plugin.ProfileEnvVar(name, r.Input))
			if readsStore(r, exported && instance == "") && !slices.Contains(entries, r.Ref) {
				entries = append(entries, r.Ref)
			}
		}
	}
	return entries
}

// UnreadableEntries is the store entries that profile name maps a credential
// onto and that no call through it can read, as RefUnreadable asks: the entries
// it reads (EntriesRead) when there is no store, nil when there is one or
// nothing reads it.
func UnreadableEntries(name string, p config.Profile) []string {
	if HasStore() {
		return nil
	}
	return EntriesRead(name, p)
}

// NoStoreSentence says that credentials come from a store this machine has not
// made, and what makes it: one kv.set, which creates the store and the entry
// together, spelled as the surface asking runs it. subject is what comes from
// it, counted by the caller — "1 profile credential comes", "2 credentials
// come" — and the sentence is the same for doctor, the profile list, the
// profile card and the TUI's pane, so none of them sends a person a different
// way.
func NoStoreSentence(sf plugin.Surface, subject string, entries []string) string {
	return fmt.Sprintf("%s from the store (%s), and there is no store on this machine yet — `%s` creates it",
		subject, strings.Join(entries, ", "), sf.Call("kv.set", keyArg(entries[0])))
}

// NoStoreReason is NoStoreSentence for one profile's own page or row.
func NoStoreReason(sf plugin.Surface, entries []string) string {
	return NoStoreSentence(sf, format.Count(len(entries), "credential comes", "credentials come"), entries)
}

// Unlockable reports whether this environment alone can open the store: no
// flags, no prompt, nothing typed.
//
// It is the question `rta doctor` asks on behalf of AI agents. An MCP server
// inherits the environment it was launched from, so if the answer is yes, the
// agent's reach over the store is bounded by grants alone — and if key
// material is sitting in a file rather than in the environment, by nothing at
// all once the agent can read files.
//
// The TUI asks it for the person at the keyboard: a kv read whose store opens
// this way runs on enter, as the CLI's does, rather than opening on a
// passphrase box nothing needs.
func Unlockable() (bool, string) {
	if !fileExists(storePath()) {
		return false, "no store"
	}
	mode, _, verr := currentMode()
	if verr != nil {
		return false, "unreadable"
	}
	if mode == modeKeys {
		// A passphrase-protected key is not key material an inherited
		// environment can use: nobody is there to type its passphrase, so the
		// honest answer is no — unless the passphrase was inherited too.
		usable := func(p string) bool { return !lockedKey(p) || os.Getenv(passphraseEnv) != "" }
		// A set identityEnv wins unconditionally here, the same way
		// identityPath resolves it for a real decrypt — it is never a
		// fallback-if-usable check, so an existence guard cannot fall
		// through to defaultIdentity() either; a real kv.get with the same
		// environment would fail outright on a bad path, not quietly try
		// another key.
		//
		// The guard itself: lockedKey treats a file it cannot read —
		// missing, permission-denied, a stale path — as "not locked", since
		// its own job is only to distinguish locked from unlocked among
		// files that exist. Without it, a stale or typo'd RTA_KV_IDENTITY
		// read as "usable", which is what `rta doctor` uses this for —
		// telling an operator whether an MCP agent's inherited environment
		// can decrypt the store unattended — even though a real kv.get
		// against the same environment would fail with
		// kv.identity.unreadable. Found by review; mirrors
		// the guard LockedIdentity, two functions below, already had.
		if p := os.Getenv(identityEnv); p != "" {
			if !fileExists(pathguard.ExpandTilde(p)) {
				return false, identityEnv
			}
			return usable(p), identityEnv
		}
		if p := defaultIdentity(); fileExists(p) {
			return usable(p), p
		}
		return false, ""
	}
	if os.Getenv(passphraseEnv) != "" {
		return true, passphraseEnv
	}
	return false, ""
}

// LockedIdentity names a key that would open the store but is itself
// passphrase-protected.
//
// It is the difference between "there is no key here" and "there is a key here
// that nobody unattended can use", which read the same to Unlockable and not
// at all the same to somebody deciding what an agent can reach. A passphrase
// in the environment removes the distinction, because then it can be used.
func LockedIdentity() string {
	if !fileExists(storePath()) || os.Getenv(passphraseEnv) != "" {
		return ""
	}
	if mode, _, verr := currentMode(); verr != nil || mode != modeKeys {
		return ""
	}
	for _, p := range []string{os.Getenv(identityEnv), defaultIdentity()} {
		if p != "" && fileExists(pathguard.ExpandTilde(p)) && lockedKey(p) {
			return p
		}
	}
	return ""
}
