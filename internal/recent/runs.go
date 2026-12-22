package recent

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// maxRuns is how many runs are kept, over every capability and profile. A
// list to look down, as a shortlist is, and not a history: what a person ran
// is written nowhere else, and thirty is as much of it as opening one again
// needs.
const maxRuns = 30

// Run is one run a person made from a form, kept so that the form can be
// opened again as it was filled in.
//
// It is what was asked for and never what came back: there is no answer in it,
// no consent and no grant, so opening one again starts a call from its
// beginning. A value that may not be kept is left out, and nothing here says
// that it was: a run that named its missing half would tell whoever reads the
// file which of these calls had a credential worth asking for.
type Run struct {
	Capability string `json:"capability"`
	// Profile is the connection the run went to, as the call named it,
	// instance included, "" for the base configuration.
	Profile string `json:"profile,omitempty"`
	// Values is what the person gave, by input, each in the type its input
	// declares.
	Values map[string]any `json:"values"`
	At     time.Time      `json:"at"`
}

// RecordRun keeps a run at the front of the list, in place of the one that
// asked for the same thing.
//
// values is what the form was answered with, and the caller answers for the
// rest: that the run succeeded, that a person filled the form in, and that the
// form was opened for the capability itself. Only it knows how the form came
// to be on screen.
//
// Silent on every failure, as Record is. A run with nothing left to keep is
// not kept, since opened again it would be the capability's empty form, which
// is what its own entry in the catalogue opens.
//
// **Two runs that differ by a refused value alone are one here**, the later of
// them. Telling them apart would take writing something down of the value that
// was refused, and a digest of a passphrase is a passphrase to be guessed at
// leisure by whoever reads the file.
func RecordRun(surface plugin.Surface, c plugin.Capability, profile string, values map[string]any) {
	if !recordsRuns(surface) {
		return
	}
	held := keptOf(c, values)
	if len(held) == 0 {
		return
	}
	fresh := Run{Capability: c.ID, Profile: profile, Values: held, At: time.Now().UTC()}
	rewrite(func(f *file) bool {
		runs := []Run{fresh}
		for _, r := range decodeRuns(f.Runs) {
			if len(runs) < maxRuns && r.asks() != fresh.asks() {
				runs = append(runs, r)
			}
		}
		data, err := json.Marshal(runs)
		f.Runs = data
		return err == nil
	})
}

// recordsRuns reports whether a surface may keep a run: the one with forms. A
// closed set, as records is and for its reason, and a narrower one: a command
// is in the shell's own history already, whole, and nobody asked for a second.
func recordsRuns(s plugin.Surface) bool { return s == plugin.SurfaceTUI }

// Runs reads the runs kept, newest first. find is how a capability is looked
// up, since what a value may be is what its declaration says today.
//
// **Every rule of writing one is asked again here.** The file is an ordinary
// one that anything running as this person can write, and an entry in it
// becomes a line on a screen and an answer in a box, one key from being sent.
// So an entry is worth what passes: a capability there is not is no run, an
// input there is not, or a value its input would refuse or this file may not
// hold, is left out of one, and a run nothing is left of is dropped. That is
// also what an upgrade leaves behind, when a plugin has renamed an input
// since.
func Runs(find func(id string) (plugin.Capability, bool)) []Run {
	f, _ := read()
	var out []Run
	seen := map[string]bool{}
	for _, r := range decodeRuns(f.Runs) {
		if len(out) == maxRuns {
			break
		}
		c, ok := find(r.Capability)
		if !ok {
			continue
		}
		r.Values = keptOf(c, r.Values)
		if len(r.Values) == 0 || seen[r.asks()] {
			continue
		}
		seen[r.asks()] = true
		out = append(out, r)
	}
	return out
}

// asks is what a run asks for, as text to compare two by. JSON puts a map's
// keys in order and a list's in its own.
func (r Run) asks() string {
	r.At = time.Time{}
	data, _ := json.Marshal(r)
	return string(data)
}

// decodeRuns reads the runs one by one, so that an entry that is no run costs
// itself and not the ones around it. A number stays as it is written, since
// one read as a float64 comes back as another past what that holds.
func decodeRuns(data json.RawMessage) []Run {
	var entries []json.RawMessage
	if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	out := make([]Run, 0, len(entries))
	for _, entry := range entries {
		var r Run
		decoder := json.NewDecoder(bytes.NewReader(entry))
		decoder.UseNumber()
		if decoder.Decode(&r) == nil {
			out = append(out, r)
		}
	}
	return out
}

// keptOf is the part of a run's values that may be kept. By what the
// capability declares and not by what the values hold, so a name that is no
// input of it is never asked about: the picker's answer, the reserved inputs
// every surface sets for itself, and whatever a file says.
func keptOf(c plugin.Capability, values map[string]any) map[string]any {
	out := map[string]any{}
	for _, f := range c.Inputs {
		if v, ok := kept(c, f, values[f.Name]); ok {
			out[f.Name] = v
		}
	}
	return out
}

// kept is one value as a run holds it, in the type its input declares, and
// false when it may not be held.
//
// Whether the input would take it comes first, by the check every call is held
// to (plugin.CheckInputs), and then whether this file may hold it, by the
// question the shortlists ask (keepable). The types are named one by one, so
// that a type declared later is kept by nobody until it is written here.
//
// **A list is kept whole or not at all.** Left with the entries that passed, a
// box would open looking like the one that was filled in, and be sent as
// something else: a request without the header that was refused, a query
// without one of its tags. An empty box is at least a question.
func kept(c plugin.Capability, f plugin.Field, v any) (any, bool) {
	req := plugin.NewRequest(map[string]any{f.Name: v}, false, false).WithSurface(plugin.SurfaceTUI)
	if v == nil || plugin.CheckInputs(c, req) != nil {
		return nil, false
	}
	switch f.Type {
	case plugin.Bool:
		b := req.Bool(f.Name)
		return b, keepable(f, strconv.FormatBool(b))
	case plugin.Int:
		n := req.Int(f.Name)
		return n, keepable(f, strconv.Itoa(n))
	case plugin.Float:
		n := req.Float(f.Name)
		return n, keepable(f, strconv.FormatFloat(n, 'g', -1, 64))
	case plugin.String, plugin.Path, plugin.Duration:
		s, ok := v.(string)
		return s, ok && keepable(f, s)
	case plugin.StringSlice:
		list, ok := texts(v)
		return list, ok && keepableList(f, list)
	}
	return nil, false
}

// texts is a list as the form gave it or as the file holds it, and false for
// one with anything but text in it. Request.StringSlice reads a number or a
// list inside one as the text it prints as, which is a value nobody gave.
func texts(v any) ([]string, bool) {
	switch t := v.(type) {
	case []string:
		return t, true
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// keepableList is keepable for a list: each entry on its own, and the list as
// the one value of the run that it is, held to the length of one. A list
// chosen from a closed set is held to the set instead, which a person picks
// each word of once.
//
// A list of headers needs no putting together first, as it does for a
// shortlist (offerable): the entry that names the header is refused, and the
// half a comma cut off it goes with the rest of the list.
func keepableList(f plugin.Field, list []string) bool {
	if len(list) == 0 {
		return false
	}
	if len(f.Options) > 0 && len(list) > len(f.Options) {
		return false
	}
	if len(f.Options) == 0 && len(strings.Join(list, ",")) > maxValue {
		return false
	}
	return !slices.ContainsFunc(list, func(e string) bool { return !keepable(f, e) })
}
