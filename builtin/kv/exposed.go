package kv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The exposed copy: the entries a person chose to have open with no passphrase,
// in a file of their own.
//
// A store locked with a passphrase is all or nothing to a program with nobody at
// a terminal — a cron job, a git hook, a server an editor starts. Either nothing
// opens it, or RTA_KV_PASSPHRASE in that program's environment opens every
// secret there is. `kv expose` is the choice in between: the entry stays in the
// store, and its current value is also kept in kv-exposed.age, encrypted to a key
// of its own whose private half sits beside the config with no passphrase.
//
// **It is worth what a file only its owner can read is worth**, and nothing here
// may suggest more: a program running as the person reads both files. What it
// buys is that only the chosen entries are in that state, that a value is still
// changed in one place, and that no program's configuration holds it.
//
// **An entry is in the copy when the store marks it and the copy already names
// it**, or when this very call exposes it (settleExposed). Each half stops what
// the other cannot:
//
//   - The copy is encrypted to a public key, so any program running as the
//     person can write one. The mark is inside the store, which only its key
//     opens, so a name written into the copy by hand is never filled.
//   - Taking an entry out has to work without the passphrase, since that is the
//     direction that must never wait. The mark cannot be reached then, so the
//     name leaving the copy is what counts, and a mark with no name behind it is
//     dropped the next time the store is opened (settleCopy). Were the mark
//     enough on its own, the next `kv set` would bring the value back.
//
// Marks are kept per public key of a copy, so a store synced to another machine,
// or restored on one, exposes nothing there. They say where they were made as
// well (exposure.At), which is what tells the marks of a key that was replaced
// here from another machine's: left in the store, they would have the old copy
// filled again, with the values of now, by whoever puts the old files back.
//
// The key stays once it is made, even with nothing left exposed: two data
// directories can share one config directory, and taking it away for the store
// that has nothing exposed would shut the other one's copy.
const exposedFile = "kv-exposed.age"

// copyVersion is stamped on the copy, for the day its shape changes.
const copyVersion = 1

func exposedPath() string { return filepath.Join(itemstore.DataDir(), exposedFile) }

// exposedIdentity is where the copy's key is, beside the config and away from the
// copy for defaultIdentity's reason: a backup of the data directory stays
// ciphertext and nothing else. "" as defaultIdentity is.
func exposedIdentity() string { return config.Beside(paths.KVExposedKeyFile) }

// exposure is the mark an exposed entry carries inside the store.
type exposure struct {
	// Env is the variable the entry is handed over as, when it is not the one its
	// name gives (envName).
	Env   string    `json:"env,omitempty"`
	Since time.Time `json:"since"`
	// At is where it was made (thisPlace), "" when that could not be told.
	At string `json:"at,omitempty"`
}

// thisPlace names the place of this copy's key: this machine and the path the key
// has on it. A digest, since a store goes to other machines and need not tell them
// what this one is called.
func thisPlace() string {
	machine, key := machineID(), exposedIdentity()
	path, err := filepath.Abs(key)
	if machine == "" || key == "" || err != nil {
		return ""
	}
	return digestOf([]byte(machine + "\x00" + path))[:32]
}

// machineID is what the operating system calls this machine, "" when it does not
// say. A var for the tests, which are to say the same on every machine.
var machineID = readMachineID

// exposedCopy is the plaintext of the copy.
type exposedCopy struct {
	Version int `json:"version"`
	// Store is the digest of the store file the copy was made from. The two files
	// cannot be written as one, and a store can be restored or synced under a copy
	// that stays: a copy whose store is another is refused rather than read, since
	// a value replaced since then is an old password handed out as the current one.
	Store   string                  `json:"store"`
	Entries map[string]exposedEntry `json:"entries"`
}

// exposedEntry is what the copy holds of an entry: the current value and what a
// listing says about it, never the values before it.
type exposedEntry struct {
	Value       []byte    `json:"value"`
	Kind        string    `json:"kind,omitempty"`
	Description string    `json:"description,omitempty"`
	Updated     time.Time `json:"updated"`
	exposure
}

// copyKey is the key of this machine's copy.
type copyKey struct {
	id  *age.X25519Identity
	pub string
}

// loadCopyKey is the copy's key, nil when there is none, which is every machine
// that exposes nothing.
func loadCopyKey() (*copyKey, error) {
	if exposedIdentity() == "" {
		return nil, nil
	}
	data, err := atomicfile.ReadFile(exposedIdentity())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	id, err := age.ParseX25519Identity(firstMeaningfulLine(string(data)))
	if err != nil {
		return nil, err
	}
	return &copyKey{id: id, pub: id.Recipient().String()}, nil
}

// makeCopyKey is the copy's key, made when there is none.
func makeCopyKey() (*copyKey, *view.Error) {
	key, err := loadCopyKey()
	if err != nil {
		return nil, brokenKey(plugin.SurfaceCLI, err)
	}
	if key != nil {
		return key, nil
	}
	if _, verr := writeIdentity(exposedIdentity(),
		"# age identity for the entries `rta kv expose` keeps in "+exposedFile+". Whoever holds\n"+
			"# this file and that one can read them, and nothing else in the store.\n"+
			"# Not worth a backup: `rta kv expose` makes another.\n"); verr != nil {
		return nil, verr
	}
	if key, err = loadCopyKey(); err != nil || key == nil {
		return nil, view.Errorf("kv.identity.generate", "reading back %s: %v", exposedIdentity(), err)
	}
	return key, nil
}

// brokenKey is the refusal for a copy's key that is there and cannot be read.
func brokenKey(sf plugin.Surface, err error) *view.Error {
	return view.Errorf("kv.exposed.key", "the key of the exposed copy, %s, cannot be read: %v", exposedIdentity(), err).
		WithHint(withoutCopy(sf) + ", and " + sf.CapabilityName(exposeID) + " makes another")
}

// withoutCopy is the way out of a copy nothing can be done with.
func withoutCopy(sf plugin.Surface) string {
	return "`" + sf.Call("kv.unexpose", plugin.Arg{Name: "all", Value: true}) + "` does away with it"
}

// readCopy decrypts the copy, nil when there is none.
func readCopy(key *copyKey) (*exposedCopy, error) {
	data, err := atomicfile.ReadFile(exposedPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(bytes.NewReader(data), key.id)
	if err != nil {
		return nil, err
	}
	plaintext, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var c exposedCopy
	if err := json.Unmarshal(plaintext, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func writeCopy(key *copyKey, c exposedCopy) error {
	c.Version = copyVersion
	plaintext, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return sealCopy(key, plaintext)
}

func sealCopy(key *copyKey, plaintext []byte) error {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, key.id.Recipient())
	if err != nil {
		return err
	}
	if _, err := w.Write(plaintext); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if _, err := paths.EnsureData(); err != nil {
		return err
	}
	return atomicfile.Write(exposedPath(), buf.Bytes(), 0o600)
}

// digestOf identifies the bytes of a store file.
func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// storeDigest is digestOf the store as it is on disk, "" when it cannot be read.
func storeDigest() string {
	data, err := atomicfile.ReadFile(storePath())
	if err != nil {
		return ""
	}
	return digestOf(data)
}

// copyState is what this machine's copy is good for.
type copyState int

const (
	copyNone copyState = iota
	copyFresh
	// copyStale is a copy made from another store file than the one there now.
	copyStale
	// copyBroken is a copy, or its key, that is there and cannot be read.
	copyBroken
)

// currentCopy is the copy and what it is good for.
//
// A copy that does not match its store is looked at a second time, since a write
// may be between its two files, and under the store's lock when somebody has it.
// Not otherwise: taking it makes a file, and reading is to work in a directory
// nobody can write, which is how a container mounts one.
func currentCopy() (exposedCopy, copyState) {
	c, state := lookAtCopy()
	if state != copyStale {
		return c, state
	}
	if !fileExists(lockPath()) {
		return lookAtCopy()
	}
	release, verr := lockStore()
	if verr != nil {
		return c, state
	}
	defer release()
	return lookAtCopy()
}

func lookAtCopy() (exposedCopy, copyState) {
	key, err := loadCopyKey()
	if err != nil {
		return exposedCopy{}, copyBroken
	}
	if key == nil {
		if fileExists(exposedPath()) {
			return exposedCopy{}, copyBroken
		}
		return exposedCopy{}, copyNone
	}
	c, err := readCopy(key)
	switch {
	case err != nil || (c != nil && c.Version > copyVersion):
		return exposedCopy{}, copyBroken
	case c == nil:
		return exposedCopy{}, copyNone
	case c.Store != storeDigest():
		return *c, copyStale
	}
	return *c, copyFresh
}

// asStore is the copy as a store holding its entries and no others, for a reader
// that is written against one.
func (c exposedCopy) asStore() store {
	s := store{Version: storeVersion, Entries: make(map[string]entry, len(c.Entries)), here: map[string]exposure{}}
	for name, e := range c.Entries {
		s.Entries[name] = entry{Value: e.Value, Kind: e.Kind, Description: e.Description, Updated: e.Updated}
		s.here[name] = e.exposure
	}
	return s
}

func (c exposedCopy) names() []string { return slices.Sorted(maps.Keys(c.Entries)) }

// exposedHere is the entries of s that are exposed on this machine: marked in the
// store and named by the copy, the two halves of the rule above.
func (s store) exposedHere() map[string]exposure {
	if s.here != nil {
		return s.here
	}
	key, err := loadCopyKey()
	if err != nil || key == nil || len(s.Exposed[key.pub]) == 0 {
		return nil
	}
	c, err := readCopy(key)
	if err != nil || c == nil {
		return nil
	}
	here := maps.Clone(s.Exposed[key.pub])
	maps.DeleteFunc(here, func(name string, _ exposure) bool { _, named := c.Entries[name]; return !named })
	return here
}

// variable is the environment variable entry name is handed over as: the one
// chosen when it was exposed, as it was written, or the one its name gives.
//
// Checked here and not only where it is chosen: what comes from the copy can have
// been written by any program running as the person, and a shell evaluates it.
func (x exposure) variable(prefix, name string) string {
	if handover.IsVariable(x.Env) {
		return x.Env
	}
	return envName(prefix, name)
}

// opensUnasked reports whether the store opens for this request from what is at
// hand: a passphrase given, in the environment or typed a moment ago, or a key
// that needs none.
func opensUnasked(req plugin.Request) bool {
	mode, _, verr := currentMode()
	if verr != nil {
		return false
	}
	given := lookupPassphrase(req) != ""
	if mode == modePassphrase {
		return given || prompted != ""
	}
	switch p := identityPath(req); {
	case p == "":
		return given
	case !identityReadable(p):
		return false
	default:
		return !lockedKey(p) || given || keyPassphrases[p] != ""
	}
}

// loadKeys is load for a call that reads the entries keys names and no others.
//
// **An exposed entry opens with no passphrase wherever rta reads it**, and the
// gate in front of the reader is as it was: an agent still needs its grant. The
// copy answers only when the store would have to ask somebody. The store answers
// whenever it can, because it is the original: a copy can be written by any
// program running as the person, and the store only by one that has opened it.
//
// A copy made from another store is refused where nobody can be asked, saying
// what brings it up to date. At a terminal, and in the TUI's form, the store is
// opened instead, which does. An agent is refused as it is for any entry it cannot
// have, since the other refusal is only ever said of an exposed one.
func loadKeys(ctx context.Context, req plugin.Request, keys ...string) (store, *view.Error) {
	if len(keys) == 0 || opensUnasked(req) {
		return openToRead(ctx, req)
	}
	c, state := currentCopy()
	held := !slices.ContainsFunc(keys, func(k string) bool { _, ok := c.Entries[k]; return !ok })
	switch {
	case held && state == copyFresh:
		return c.asStore(), nil
	case held && state == copyStale && !canPrompt(req) &&
		req.Surface() != plugin.SurfaceTUI && req.Surface() != plugin.SurfaceMCP:
		return store{}, staleCopy(req.Surface())
	}
	s, verr := openToRead(ctx, req)
	if verr != nil && !canPrompt(req) {
		return store{}, orExpose(req.Surface(), verr, keys)
	}
	return s, verr
}

// orExpose adds, to the refusal of a store nobody is there to unlock, the way to
// open these entries and not the rest of it. Only for the two surfaces that have
// nobody: the TUI's caller is looking at the passphrase box.
func orExpose(sf plugin.Surface, verr *view.Error, keys []string) *view.Error {
	switch verr.Code {
	case "kv.passphrase.missing", "kv.identity.locked", "kv.identity.required":
	default:
		return verr
	}
	command := plugin.SurfaceCLI.Call("kv.expose", plugin.Arg{Name: "key", Value: keys, Positional: true})
	which := "this entry"
	if len(keys) > 1 {
		which = "these entries"
	}
	out := *verr
	switch sf {
	case plugin.SurfaceCLI:
		out.Hint += " — or, for " + which + " alone, run `" + command + "` once at a terminal"
	case plugin.SurfaceMCP:
		out.Hint += " — or, for " + which + " alone, to run `" + command + "`"
	default:
		return verr
	}
	return &out
}

// staleCopy is the refusal for a copy that is not of the store there now.
func staleCopy(sf plugin.Surface) *view.Error {
	verr := view.Errorf("kv.exposed.stale", "the exposed copy was made from another version of the store, so it may hold old values")
	if sf == plugin.SurfaceTUI {
		return verr.WithHint("press U to unlock the store, which brings it up to date")
	}
	return verr.WithHint("`" + sf.Call("kv.expose") + "` brings it up to date")
}

// openToRead is load for a call that changes nothing, which is when a copy left
// behind by its store catches up with it (settleCopy).
func openToRead(ctx context.Context, req plugin.Request) (store, *view.Error) {
	s, verr := load(ctx, req)
	if verr == nil {
		settleCopy(ctx, req, s)
	}
	return s, verr
}

// settleCopy brings the copy up to date with s, just opened, when it is not.
//
// Only for a person's call. An agent's read that wrote two files would be a read
// in name only, and the same goes for a dry run and for a completion.
//
// It answers nothing, so it takes nothing away that it would have to answer for. A
// copy that could not be brought up to date is left as it is, and its next reader
// is refused it and told why; so is one that cannot be decrypted, which another
// config directory over the same data may well be reading. Never under the store's
// lock, which it takes.
func settleCopy(ctx context.Context, req plugin.Request, s store) {
	if sf := req.Surface(); (sf != plugin.SurfaceCLI && sf != plugin.SurfaceTUI) || req.DryRun {
		return
	}
	key, err := loadCopyKey()
	if err != nil || s.copyInStep(key) {
		return
	}
	release, verr := lockStore()
	if verr != nil {
		return
	}
	defer release()
	// Somebody else's write since s was read has settled the copy itself.
	if storeDigest() == s.digest {
		s.reading = true
		_, _ = settle(ctx, req, s)
	}
}

// copyInStep reports whether there is nothing for a read to put right: the copy is
// of this very store and holds what the store says of the entries it marks, and no
// mark is left of a key that was replaced. key is nil when there is none.
func (s store) copyInStep(key *copyKey) bool {
	if len(s.replaced(key)) > 0 {
		return false
	}
	if key == nil {
		return true
	}
	marks := s.Exposed[key.pub]
	c, err := readCopy(key)
	switch {
	case err != nil:
		return true
	case c == nil:
		return len(marks) == 0
	case c.Store != s.digest || len(c.Entries) != len(marks):
		return false
	}
	for name := range marks {
		if in, is := c.Entries[name]; !is || !in.equal(s.copied(key, name)) {
			return false
		}
	}
	return true
}

// replaced is the public keys whose marks were made here with another key than the
// one there is now.
func (s store) replaced(key *copyKey) []string {
	if len(s.Exposed) == 0 {
		return nil
	}
	here := thisPlace()
	if here == "" {
		return nil
	}
	var out []string
	for pub, marks := range s.Exposed {
		if key != nil && pub == key.pub {
			continue
		}
		for _, x := range marks {
			if x.At == here {
				out = append(out, pub)
				break
			}
		}
	}
	return out
}

// copied is what the copy is to hold of entry name.
func (s store) copied(key *copyKey, name string) exposedEntry {
	e := s.Entries[name]
	return exposedEntry{Value: e.Value, Kind: e.Kind, Description: e.Description, Updated: e.Updated,
		exposure: s.Exposed[key.pub][name]}
}

func (e exposedEntry) equal(o exposedEntry) bool {
	return bytes.Equal(e.Value, o.Value) && e.Kind == o.Kind && e.Description == o.Description &&
		e.Updated.Equal(o.Updated) && e.Env == o.Env && e.Since.Equal(o.Since)
}

// settle writes the copy for s, the store as it is on disk, and the store too
// when it holds marks of entries locked again since. Under the store's lock.
func settle(ctx context.Context, req plugin.Request, s store) (copyPlan, *view.Error) {
	before := countMarks(s)
	plan := s.settleExposed(req.Surface())
	if countMarks(s) != before {
		// Every mark that is to go is gone already, so this decides the same.
		return save(ctx, req, s)
	}
	plan.write(req.Surface(), s, s.digest)
	return plan, nil
}

func countMarks(s store) int {
	n := 0
	for _, marks := range s.Exposed {
		n += len(marks)
	}
	return n
}

// copyPlan is what a write of the store does to the copy, and afterwards what it
// did, for what a receipt says of it.
type copyPlan struct {
	key *copyKey
	// before is the entries the copy named, and after the ones it holds once the
	// write is done.
	before, after map[string]bool
	// problem is what went wrong with the copy, for the person. The store itself
	// was written.
	problem *view.Error
}

// settleExposed decides which of s's entries belong in the copy — the rule at the
// top of this file — and leaves s holding the marks of those and no others.
//
// A mark goes with its entry, on every machine's list: a name set again after
// `kv rm` is a new secret nobody has exposed.
func (s store) settleExposed(sf plugin.Surface) copyPlan {
	for pub, marks := range s.Exposed {
		maps.DeleteFunc(marks, func(name string, _ exposure) bool { _, live := s.Entries[name]; return !live })
		if len(marks) == 0 {
			delete(s.Exposed, pub)
		}
	}
	plan := copyPlan{before: map[string]bool{}, after: map[string]bool{}}
	key, err := loadCopyKey()
	if err != nil {
		// Whose marks these are is not known without the key, so they stay.
		plan.problem = brokenKey(sf, err)
		return plan
	}
	for _, pub := range s.replaced(key) {
		delete(s.Exposed, pub)
	}
	if key == nil {
		// A data directory shared by two config directories, and the key is
		// beside the other one: the copy is that one's to keep, and refused as
		// stale until it does.
		if fileExists(exposedPath()) {
			missing := "its key is not at " + exposedIdentity()
			if exposedIdentity() == "" {
				missing = "there is no config directory here to find its key in"
			}
			plan.problem = view.Errorf("kv.exposed.key", "the exposed copy was not updated, since %s", missing).
				WithHint("where that key is — another config directory over the same data — " + sf.CapabilityName(exposeID) +
					" brings it up to date; " + withoutCopy(sf))
		}
		return plan
	}
	plan.key = key
	c, err := readCopy(key)
	switch {
	case err != nil:
		plan.problem = view.Errorf("kv.exposed.unreadable", "the exposed copy could not be read, so what it held is locked again: %v", err).
			WithHint(sf.CapabilityName(exposeID) + " exposes an entry again")
	case c != nil:
		for name := range c.Entries {
			plan.before[name] = true
		}
	}
	for name := range s.Exposed[key.pub] {
		if plan.before[name] || s.exposing[name] {
			plan.after[name] = true
		} else {
			delete(s.Exposed[key.pub], name)
		}
	}
	if len(plan.after) == 0 {
		delete(s.Exposed, key.pub)
	}
	return plan
}

// write makes the copy of s's exposed entries, from the store file digest names,
// and with none left takes the copy away.
//
// A copy that cannot be written is removed, since what it still holds may be a
// value that was just replaced or destroyed. Not by a read, which replaced nothing
// and has nobody to tell (settleCopy).
func (p *copyPlan) write(sf plugin.Surface, s store, digest string) {
	if p.key == nil {
		return
	}
	if len(p.after) == 0 {
		if err := removeCopy(); err != nil {
			p.problem = copyLeft(err)
		}
		return
	}
	c := exposedCopy{Store: digest, Entries: make(map[string]exposedEntry, len(p.after))}
	for name := range p.after {
		c.Entries[name] = s.copied(p.key, name)
	}
	if err := writeCopy(p.key, c); err != nil && !s.reading {
		p.after = map[string]bool{}
		p.problem = view.Errorf("kv.exposed.write", "the exposed copy could not be written, so nothing is exposed any more: %v", err).
			WithHint("once that is put right, " + sf.CapabilityName(exposeID) + " exposes the entries again")
		if err := removeCopy(); err != nil {
			p.problem = copyLeft(err)
		}
	}
}

func removeCopy() error {
	if err := os.Remove(exposedPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// receipt is msg, what a write did to key, with what it did to the copy: a line
// of its own at a terminal and a few words in the TUI, whose footer holds one
// line and drops an answer that has two.
//
// What went wrong with the copy is a warning and not a line, so that the TUI
// opens the answer as a page to show it. Nothing over MCP: which entries open
// with no passphrase is no business of an agent's, as which profiles read one is
// not (runList).
func (p copyPlan) receipt(sf plugin.Surface, key, msg string) view.Text {
	if sf == plugin.SurfaceMCP {
		return view.Text{Body: msg}
	}
	if p.problem != nil {
		return view.Text{Body: msg, Warnings: []view.Error{*p.problem}}
	}
	line, short := "", ""
	switch {
	case p.after[key]:
		line, short = "also updated in the exposed copy, which opens with no passphrase", "in the exposed copy too"
	case p.before[key]:
		line, short = "it was exposed, and is not any more", "no longer exposed"
	default:
		return view.Text{Body: msg}
	}
	if sf == plugin.SurfaceTUI {
		return view.Text{Body: msg + " — " + short}
	}
	return view.Text{Body: msg + "\n" + line}
}

// Exposed is the entries a person exposed, sorted, and what keeps programs from
// reading them as they are: nothing, or a copy that is out of date or unreadable.
// Nothing is asked and nothing is written.
func Exposed(sf plugin.Surface) (names []string, problem *view.Error) {
	c, state := lookAtCopy()
	switch state {
	case copyStale:
		problem = staleCopy(sf)
	case copyBroken:
		problem = brokenCopy(sf)
	}
	return c.names(), problem
}

// expose marks key for this machine's copy, and move carries the mark of an entry
// that was exposed to its new name. Both say so in s.exposing, which is what lets
// settleExposed put in the copy a name the copy does not have yet.
func (s *store) expose(pub, key string, x exposure) {
	if s.Exposed == nil {
		s.Exposed = map[string]map[string]exposure{}
	}
	if s.Exposed[pub] == nil {
		s.Exposed[pub] = map[string]exposure{}
	}
	s.Exposed[pub][key] = x
	if s.exposing == nil {
		s.exposing = map[string]bool{}
	}
	s.exposing[key] = true
}

func (s *store) moveExposed(from, to string) {
	x, exposed := s.exposedHere()[from]
	if !exposed {
		return
	}
	if key, err := loadCopyKey(); err == nil && key != nil {
		s.expose(key.pub, to, x)
	}
}

// recordedNames is a list of names for a line of text, bounded.
func recordedNames(names []string) string {
	shown := names[:min(len(names), maxFolderNames)]
	out := make([]string, len(shown))
	for i, n := range shown {
		out[i] = textclean.Record(n)
	}
	line := strings.Join(out, ", ")
	if more := len(names) - len(shown); more > 0 {
		line += " and " + strconv.Itoa(more) + " more"
	}
	return line
}
