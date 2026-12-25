// Package recent remembers what an operator supplied, so a completion can
// offer it back, and the runs a person made from a form, so the form can be
// opened again (runs.go).
//
// It exists because the inputs people most want completed are the ones nothing
// can enumerate cheaply or safely: a bucket name, a database, a schema, a
// vault path. Asking the service is the obvious answer and it is the wrong one
// here, for reasons the codebase already established rather than reasons
// invented for this package:
//
//   - **The credential is deliberately not there.** Completion resolves a
//     profile through `profile.Bind`, never `Fill`, because fetching a
//     `secrets:` reference means unlocking an age store — about a second of
//     scrypt, and possibly a passphrase prompt in the middle of a half-typed
//     command line. So a live listing would authenticate with nothing for
//     exactly the operators who use profiles, which is who profiles are for.
//   - **A keystroke is a stricter budget than a dashboard tick, not a looser
//     one.** `plugins/pg` sets NoPreview on every capability so rta never
//     polls a database it was not told it may poll; opening one on tab is the
//     same guess with a shorter fuse. What that costs was measured
//     through a `kubectl port-forward`: PostgreSQL's default `sslmode:
//     prefer` kills the forward on a *clean disconnect*, so a tab press would
//     take the operator's tunnel down.
//   - **No cache could help where it matters.** Every `rta __complete` is a
//     fresh process tree, so a shell — where people actually press tab — pays
//     the full cost every time however clever the caching is.
//
// What is left is what the machine already knows: the values this person
// actually used. That works for every input of every plugin, including ones
// nobody has written yet, with no network, no credential and no plugin change.
//
// **Never written by an agent.** Only the CLI and the TUI record, and the rule
// is enforced on the surface rather than on the caller. An MCP call whose
// values became the operator's suggestions would be an agent choosing what a
// person is offered next, which is a quiet way to be steered. A run is kept by
// the TUI alone, where a person filled a form in.
//
// **And a run is not believed when it is read.** One rule says what may be in
// the file (keepable), for the shortlists and the runs alike, and a run is
// held to it on the way out as well as on the way in, because what it comes
// back as is a form already filled in and not a word somebody has to choose.
package recent

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/headerlist"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

const (
	// perInput is how many values are kept for one input. Enough for the
	// handful of buckets or databases somebody moves between, short enough
	// that the list is still a shortlist rather than a history to read.
	perInput = 8
	// maxInputs bounds the whole file, so a long-lived installation cannot
	// grow one without anybody deciding to. Oldest-touched keys go first.
	maxInputs = 200
	// maxValue is the longest value worth offering. A completion list is one
	// line per entry; a SQL statement or a note body is neither completable
	// nor something to write to disk behind somebody's back.
	maxValue = 128
	// maxFile is the most of the file that is read, several times what the
	// bounds above let rta write. Every command reads it, so its size is not
	// something to leave to whatever else can write there.
	maxFile = 4 << 20
)

// Values is what has been used, keyed by "<profile>|<namespace>.<input>", most
// recent first.
//
// Keyed by namespace rather than by capability, because `s3 object list
// --bucket` and `s3 object get --bucket` name the same bucket — the same
// assumption `Field.Config` already makes when one plugin's capabilities share
// a config key.
//
// **And by the profile the value was typed under**, which is the connection it
// was a value *of*. A bucket named under `staging` is a statement about
// staging's storage, and offered under `prod` it is a suggestion to read the
// wrong bucket one keystroke from accepting it — and, beside a profile that
// fences that input, the shortlist was the one list that did not know about the
// fence. The base configuration, with no profile at all, is a shortlist of its
// own, written `|<namespace>.<input>`; a connection typed on one command line
// is the one called "ad hoc".
type Values map[string][]string

// file is the on-disk shape. A separate type so the format can gain a field
// without every reader having to care.
type file struct {
	// Inputs is the shortlist per key.
	Inputs Values `json:"inputs,omitempty"`
	// Order is the keys by last touch, oldest first — what pruning needs and
	// what a map cannot hold.
	Order []string `json:"order,omitempty"`
	// Runs is the runs kept, newest first, as the file has them. Left undecoded
	// here, so that a command filing a value away writes them back as they
	// were, and one that cannot be read costs nobody a suggestion.
	Runs json.RawMessage `json:"runs,omitempty"`
}

// Path is where the shortlists and the runs are kept.
func Path() string { return filepath.Join(paths.Data(), "recent.json") }

// Load reads the shortlists, or an empty set.
//
// Every failure answers empty. This is a convenience; a data directory that
// cannot be read should cost somebody a suggestion, not a command.
func Load() Values {
	f, err := read()
	if err != nil || f.Inputs == nil {
		return Values{}
	}
	for key := range f.Inputs {
		if !current(key) {
			delete(f.Inputs, key)
		}
	}
	return f.Inputs
}

// read is the file as it stands. What could be read of one that is partly
// wrong comes back beside the error, for the half that is right.
func read() (file, error) {
	var f file
	data, err := atomicfile.ReadCapped(Path(), maxFile)
	if err != nil {
		return f, err
	}
	err = json.Unmarshal(data, &f)
	return f, err
}

// Behind reports whether what was used belongs behind the list a field
// declares for itself, which is the one rule both completion surfaces ask.
//
// Behind, not in front: a declared list is authoritative — those are the tags
// that exist — while a shortlist is a convenience, and burying the real answer
// under a habit would be the wrong way round. For the inputs this matters most
// for (a bucket, a database, a vault path) there is no declared list at all
// and the shortlist is the whole of it.
//
// Not behind a field that lists what exists right now (Suggest, not Live): that
// list is the whole answer, and what was used before is by definition not in it
// any more or already is. A note id checked off last week came back as a
// candidate to check off again, and a hostname just removed as one to remove.
// A Live listing is the other way round: it is a connection's contents, which
// the keystroke channels never fetch, so history is what a shell and a box have
// to offer until the deliberate press brings the listing.
func Behind(f plugin.Field) bool { return f.Suggest == nil || f.Live }

// For is what has been used for one input of one capability under one profile,
// "" for none.
//
// Held to what a value has to be to be written (keepableValue), since the file
// is an ordinary one: an entry in it may be older than a rule, or another
// program's. Asked here and not of the whole file as it is read, which every
// command does, most of them to complete nothing.
func (v Values) For(profile, capID, input string) []string {
	return slices.DeleteFunc(slices.Clone(v[Key(profile, capID, input)]), notKeepable)
}

// Used reports whether anything has been remembered for an input under any
// profile: the question the command tree asks while it is built, before there
// is a command line to say which profile it is about.
func (v Values) Used(capID, input string) bool {
	suffix := keySeparator + plugin.Namespace(capID) + "." + input
	for key, list := range v {
		if len(list) > 0 && strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

// Key is the shortlist a capability's input reads and writes under a profile —
// the profile as the call named it, instance included, since two connections of
// one environment are two places a value can be a value of.
//
// The separator is a character no profile reference, namespace or input name
// can contain (they are lowercase letters, digits, dashes and one slash), so
// two shortlists cannot be made to share a key by choosing the names.
func Key(profile, capID, input string) string {
	return profile + keySeparator + plugin.Namespace(capID) + "." + input
}

const keySeparator = "|"

// current reports whether a key is in the shape Key writes. The file this
// replaced held "<namespace>.<input>" and nothing says which environment those
// values were typed under, so they are dropped rather than adopted by whichever
// one asks first: reading them as the base configuration's would offer a value
// typed under staging to every command that names no profile.
func current(key string) bool { return strings.Contains(key, keySeparator) }

// Record files away what a run was given, for the inputs worth offering back,
// under the profile the run went through ("" for the base configuration).
//
// values is what the caller actually supplied, never the resolved request: a
// declared default is not a choice anybody made, and a value the environment
// filled in is already offered by the environment. Only called after a run
// succeeded — a bucket that does not exist is not a suggestion.
//
// Silent on every failure, and a no-op when nothing changed, which is what
// keeps a repeated command from rewriting the file on every invocation.
func Record(surface plugin.Surface, c plugin.Capability, profile string, values map[string]any) {
	if !records(surface) {
		return
	}
	fresh := offerable(c, profile, values)
	if len(fresh) == 0 {
		return
	}
	rewrite(func(f *file) bool {
		if f.Inputs == nil {
			f.Inputs = Values{}
		}
		changed := false
		for _, key := range slices.Sorted(maps.Keys(fresh)) {
			for _, value := range fresh[key] {
				if promote(f.Inputs, key, value) {
					changed = true
					f.Order = touch(f.Order, key)
				}
			}
		}
		return changed
	})
}

// rewrite puts what change makes of the file in its place, and leaves the file
// alone when change says it made nothing of it.
func rewrite(change func(*file) bool) {
	mu.Lock()
	defer mu.Unlock()

	f, _ := read()
	if !change(&f) {
		return
	}
	prune(&f)
	data, err := json.Marshal(f)
	if err != nil {
		return
	}
	if _, err := paths.EnsureData(); err != nil {
		return
	}
	// 0600, like the selection and the grant file. It names the buckets,
	// databases and hosts somebody works with, which is nobody else's
	// business on a shared machine — the same class of thing a shell history
	// holds, and kept the same way.
	_ = atomicfile.Write(Path(), data, 0o600)
}

// mu serialises this process's own writes. Two rta processes finishing at once
// still race for the file and the later one wins the whole of it, which is the
// right trade for a convenience: the alternative is a lock file in the way of
// every command, to protect a shortlist.
var mu sync.Mutex

// records reports whether a surface may write here.
//
// A closed set rather than "not MCP", so a surface added later has to be named
// before it can steer what a person is offered.
func records(s plugin.Surface) bool {
	return s == plugin.SurfaceCLI || s == plugin.SurfaceTUI
}

// offerable is the subset of a run's values worth keeping, keyed for storage.
func offerable(c plugin.Capability, profile string, values map[string]any) map[string][]string {
	out := map[string][]string{}
	for _, f := range c.Inputs {
		v, given := values[f.Name]
		if !given || !worthOffering(f) {
			continue
		}
		raws := entries(v)
		// A header list arrives cut at its commas, and `Accept: text/html,
		// application/json` is two entries that are each wrong to keep: half a
		// header offered back as an input, and, for a credential, the half after
		// the comma that the check below cannot recognise as one — `X-Api-Key:
		// a, b` was refused, and `b` was remembered. By name, as credname.Field
		// is: the list is the shape of the input and nothing else says so.
		if f.Name == "header" {
			raws = headerlist.Join(raws)
		}
		for _, raw := range raws {
			// Refused rather than cleaned, and the difference matters here.
			// These strings come back out onto a completion list, where one
			// keystroke accepts one as an input — so a cleaned version would
			// hand somebody a value that is not the one that worked. Anything
			// that would display as something other than what it is simply
			// does not get remembered.
			s := strings.TrimSpace(raw)
			if !keepable(f, s) {
				continue
			}
			key := Key(profile, c.ID, f.Name)
			out[key] = append(out[key], s)
		}
	}
	return out
}

// keepable reports whether one value of a field may be written to this file at
// all. It is the half of what a list keeps that is about safety, and the only
// half: whether a value is of any use on a completion list is worthOffering's
// question, asked beside this one, so that a list kept for another purpose
// cannot leave this one out with it.
//
// A credential is refused outright (Credential): it must not reach a file rta
// writes for convenience, whatever else is true about it. So is Text, a body
// written in an editor, with anything in it. A toggle and a closed set are kept,
// and of anything else the value is asked last (keepableValue).
func keepable(f plugin.Field, value string) bool {
	switch {
	case value == "" || f.Type == plugin.Text || Credential(f, value):
		return false
	case f.Type == plugin.Bool || len(f.Options) > 0:
		return true
	}
	return keepableValue(value)
}

// Credential reports whether a value given to f is a credential or may be one, which
// is what no file of rta's holds and no title of a page says.
//
// By declared type first. Then a toggle and a closed set are none whatever the input is
// called, since a yes, a no and a word the declaration itself lists give nothing away.
// Any other input named for one is, as a backstop to the type: declared a plain String,
// it is one a plugin got wrong (credname). And last the value (credentialValue).
func Credential(f plugin.Field, value string) bool {
	switch {
	case f.Type.Sensitive():
		return true
	case f.Type == plugin.Bool || len(f.Options) > 0:
		return false
	}
	return credname.Field(f.Name) || credname.Field(f.Config) || credentialValue(value)
}

// credentialValue reports whether a value is a credential in one of the shapes that are
// one on any input: a header and a URL named for one, and then whatever the agent
// record would mask in a command line (textclean.Secrets), a provider's token, a JWT,
// `PASSWORD=…`. The last is a heuristic and is no reason to declare an input anything
// but Secret, but a token pasted into the wrong box is one it knows, and it was
// written down here and offered back on the next form.
//
// An address that no parser reads is asked about by what the record would keep of it
// (textclean.Kept), and any value whatever by whether a password would fit in it
// (roomForPassword).
func credentialValue(value string) bool {
	return credentialHeader(value) || urlCarriesCredential(value) || roomForPassword(value) ||
		textclean.Kept(value) != value || textclean.Secrets(value) != value
}

// roomForPassword reports whether value has a colon before an @, past the scheme it opens
// with, which is what a name and a password look like in every address there is.
//
// **Not the record's rule, which has a host to keep.** https://ana:2024/rest@host is a call to
// ana on port 2024 and is recorded as one, since a person has to read whom a call was for, so
// what may be the rest of a password is in the record with it. Nobody reads that here. A value
// that is left out by mistake costs a suggestion, and one that is kept is offered back for as
// long as the file is there. An image has its content's digest after the @, and no host.
func roomForPassword(value string) bool {
	at := max(strings.LastIndex(value, "@"), strings.LastIndex(value, "%40"))
	if at < 0 || strings.HasPrefix(value[at:], "@sha256:") {
		return false
	}
	before := value[:at]
	if _, rest, schemed := strings.Cut(before, "://"); schemed {
		before = rest
	}
	return strings.Contains(before, ":")
}

// keepableValue is the part of keepable that is about the value and not the
// input it was given to: that it is one short line, that a screen draws it as
// what it is, and that it is no credential whatever it was given to.
func keepableValue(value string) bool {
	return len(value) <= maxValue && !textclean.Deceives(value) && !credentialValue(value)
}

func notKeepable(value string) bool { return !keepableValue(value) }

// worthOffering reports whether a field's values are any use on a completion
// list. Nobody completes a question with two answers, and a closed set is
// already offered in full: three of its members again above the list is noise.
func worthOffering(f plugin.Field) bool {
	return f.Type != plugin.Bool && len(f.Options) == 0
}

// credentialHeader reports whether a value is a header that carries a
// credential, whatever field it arrived on.
//
// The shape that is a credential no matter what the input is called:
// `http -H 'Authorization: Bearer …'` goes on a header list whose name says
// nothing, beside header names that are worth remembering. It began as
// Authorization alone, which left `X-Api-Key: …`, a Cookie and every other
// header an API takes its key in written to recent.json in clear, to come back
// on a completion list; they are named by what the header is *called*, with
// the separators gone so `X-Api-Key`, `x_api_key` and `XApiKey` are one word.
// Not an attempt to recognise a secret by looking at it, which is not a thing
// that works: the value is never read. Wrong in this direction costs a
// suggestion nobody sees.
func credentialHeader(v string) bool {
	name, _, isHeader := strings.Cut(strings.TrimSpace(v), ":")
	if !isHeader || strings.ContainsAny(name, " \t") {
		return false
	}
	return credname.Header(name)
}

// urlCarriesCredential reports whether a value is a URL with a credential in
// it: user information before the host (`https://user:pw@host`,
// `https://TOKEN@host`) or a query parameter named like one (`?api_key=…`,
// `?access_token=…`, `?sig=…`).
//
// `http get https://user:pw@example.com` was written to recent.json whole, and
// offered back for the next --url. The same rule as a header's, and for the same
// reason: the name of the thing says what it is, the value is never read, and
// wrong costs a suggestion nobody sees.
func urlCarriesCredential(v string) bool {
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	if u.User != nil {
		return true
	}
	for param := range u.Query() {
		if credname.Param(param) {
			return true
		}
	}
	return false
}

// entries renders one supplied value as the strings to remember.
func entries(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []string:
		return t
	case nil:
		return nil
	default:
		return []string{fmt.Sprint(t)}
	}
}

// promote moves value to the front of its shortlist and reports whether that
// changed anything — which it does not when it was already there.
func promote(inputs Values, key, value string) bool {
	list := inputs[key]
	if len(list) > 0 && list[0] == value {
		return false
	}
	kept := make([]string, 0, perInput)
	kept = append(kept, value)
	for _, existing := range list {
		if existing == value || len(kept) == perInput {
			continue
		}
		kept = append(kept, existing)
	}
	inputs[key] = kept
	return true
}

// touch moves key to the end of the recency order.
func touch(order []string, key string) []string {
	out := make([]string, 0, len(order)+1)
	for _, k := range order {
		if k != key {
			out = append(out, k)
		}
	}
	return append(out, key)
}

// prune drops the least recently touched keys once the file is too wide.
func prune(f *file) {
	// A key of the shape the file had before it knew about profiles is dropped
	// on the first write that sees one: see current.
	for key := range f.Inputs {
		if !current(key) {
			delete(f.Inputs, key)
		}
	}
	f.Order = slices.DeleteFunc(f.Order, func(key string) bool { return !current(key) })
	// And so is a value that would not be written now, or a token kept before
	// there was a rule against it would stay in the file for as long as nothing
	// newer pushed it out.
	for key, list := range f.Inputs {
		if f.Inputs[key] = slices.DeleteFunc(list, notKeepable); len(f.Inputs[key]) == 0 {
			delete(f.Inputs, key)
		}
	}
	// Anything in the map but not in the order is from a file written before
	// the order existed, or by a writer that lost a race. Ordered first so
	// pruning has something to go on.
	known := map[string]bool{}
	for _, k := range f.Order {
		known[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(f.Inputs)) {
		if !known[k] {
			f.Order = append([]string{k}, f.Order...)
		}
	}
	for len(f.Order) > maxInputs {
		delete(f.Inputs, f.Order[0])
		f.Order = f.Order[1:]
	}
	for k := range f.Inputs {
		if !slices.Contains(f.Order, k) {
			delete(f.Inputs, k)
		}
	}
}
