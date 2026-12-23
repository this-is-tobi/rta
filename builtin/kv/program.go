package kv

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Handed is an entry as a program is handed it: its value, and the variable it
// goes under when the command line names no other.
type Handed struct {
	Value    []byte
	Variable string
}

// HandOver reads the entries a command line hands to a program it starts.
//
// **With nobody at a terminal it reads the exposed copy and nothing else, even
// where the store would open by itself.** Such a command line is written in a
// client's configuration, a crontab or a unit, and one of those can be somebody
// else's: a repository declares the servers its editor starts. Were it to open
// the store with a generated key or RTA_KV_PASSPHRASE, it could name any entry;
// like this it can name what a person chose, and that is the whole of what
// exposing decides.
//
// A person at a terminal is somebody to ask, so for them it is any entry, as
// kv.get is.
//
// retry is the command line with key in place of one the store does not have, for
// a key copied as a list draws it.
func HandOver(ctx context.Context, keys []string, retry func(key string) string) (map[string]Handed, *view.Error) {
	req := plugin.NewRequest(map[string]any{
		"passphrase": hostPassphrase(),
		"identity":   os.Getenv(identityEnv),
	}, false, false).WithSurface(plugin.SurfaceCLI)
	s, verr := entriesFor(ctx, req, keys)
	if verr != nil {
		return nil, verr
	}
	exposed := s.exposedHere()
	out := make(map[string]Handed, len(keys))
	for _, k := range keys {
		e, ok := s.Entries[k]
		if !ok && handover.IsValue(k) {
			return nil, ValueForName()
		}
		if !ok {
			return nil, notFound(req.Surface(), s, k, retry)
		}
		out[k] = Handed{Value: e.Value, Variable: exposed[k].variable("", k)}
	}
	return out, nil
}

func entriesFor(ctx context.Context, req plugin.Request, keys []string) (store, *view.Error) {
	if canPrompt(req) {
		return loadKeys(ctx, req, keys...)
	}
	c, state := currentCopy()
	if state == copyBroken {
		return store{}, brokenCopy(req.Surface())
	}
	lacking := missing(keys, c.names())
	switch {
	case len(lacking) > 0:
		return store{}, notHandedOver(lacking)
	case state == copyStale:
		return store{}, staleCopy(req.Surface())
	}
	return c.asStore(), nil
}

// notHandedOver is the refusal of entries nobody exposed. It names the file it
// looked in: a client starts a program with a few variables of its own, and
// without the ones that move rta's directories this is another file than the
// person's, with nothing in it.
func notHandedOver(keys []string) *view.Error {
	if slices.ContainsFunc(keys, handover.IsValue) {
		return ValueForName()
	}
	const moves = "a program is often started without the RTA_DATA_DIR, RTA_CONFIG or XDG_ variables of your shell, and then looks elsewhere"
	if !fileExists(storePath()) {
		return view.Errorf("kv.notexposed", "%s cannot be read: there is no store at %s", listed(keys), storePath()).
			WithHint(moves)
	}
	sf := plugin.SurfaceCLI
	return view.Errorf("kv.notexposed", "%s %s not exposed, and with nobody at a terminal only exposed entries are read",
		listed(keys), format.Plural(len(keys), "is", "are")).
		WithHint("`" + sf.Call(exposeID, plugin.Arg{Name: "key", Value: keys, Positional: true}) + "`, once at a terminal — looked in " +
			exposedPath() + ": " + moves)
}

// ValueForName is the refusal of a line that has a secret where an entry's name
// goes. It does not say the word: what it is written to is as often a client's log
// as a terminal.
func ValueForName() *view.Error {
	return view.Errorf("kv.exec.name", "a value stands where the name of an entry goes, and is on the command line for anybody to read").
		WithHint("keep it with `" + plugin.SurfaceCLI.Call("kv.set", keyArg(plugin.Placeholder("key"))) +
			"` and write the key here — and have a new one issued, since this one has been on a command line")
}

// NotExposed are the ones of keys that a program started with nobody at a terminal is
// not handed yet, for whoever is about to set such a program up. The refusal is what
// that program would meet whatever it asked for, exposing them or not.
func NotExposed(keys []string) ([]string, *view.Error) {
	sf := plugin.SurfaceCLI
	switch c, state := currentCopy(); {
	case slices.ContainsFunc(keys, handover.IsValue):
		return nil, ValueForName()
	case !fileExists(storePath()):
		return nil, view.Errorf("kv.notfound", "no key %s: there is no store yet", textclean.Record(keys[0])).
			WithHint("`" + sf.Call("kv.set", keyArg(keys[0]), plugin.Arg{Name: "expose", Value: true}) +
				"` creates one, and asks for the value and how to lock it")
	case state == copyBroken:
		return nil, brokenCopy(sf)
	case state == copyStale:
		return nil, staleCopy(sf)
	default:
		return missing(keys, c.names()), nil
	}
}

// Expose is kv.expose for a command that sets a program up to be handed keys. It asks
// for what opens the store as kv.expose does, and is for one that has a person at a
// terminal to answer: the rules an AI client is given stop `rta kv`, and with nobody
// to ask, this would be the way round them.
func Expose(ctx context.Context, keys []string) *view.Error {
	_, err := runExpose(ctx, plugin.NewRequest(map[string]any{
		"key":        keys,
		"passphrase": hostPassphrase(),
		"identity":   os.Getenv(identityEnv),
	}, false, false).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		return view.AsError(err, exposeID+".failed")
	}
	return nil
}

// VariableOf is the variable key is handed over in by a line that names none.
func VariableOf(key string) string {
	c, _ := lookAtCopy()
	return c.Entries[key].variable("", key)
}

// ExecWord is the word that names key to `rta kv exec`: the key, or for one the
// command line would read as something else, a flag or a variable and a key, the
// variable it goes in as well.
func ExecWord(key string) string {
	if e, ok := handover.ParseEntry(key); ok && e.Variable == "" && !strings.HasPrefix(key, "-") {
		return key
	}
	return VariableOf(key) + "=" + key
}

// Environment is environ for a program handed the variables in given.
//
// It is given nothing else of the store: not what opens it, which would be every
// entry at once, and not an exposed entry the command line does not name. A shell
// that loaded those (`eval "$(rta kv env …)"`) passes them to whatever it starts,
// and the line that says what this program gets would then be wrong.
func Environment(environ []string, given map[string][]byte) []string {
	dropped := map[string]bool{passphraseEnv: true, identityEnv: true}
	c, _ := lookAtCopy()
	for name, e := range c.Entries {
		dropped[e.variable("", name)] = true
	}
	out := make([]string, 0, len(environ)+len(given))
	for _, line := range environ {
		name, _, _ := strings.Cut(line, "=")
		if _, replaced := given[name]; !replaced && !dropped[name] {
			out = append(out, line)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		out = append(out, name+"="+string(given[name]))
	}
	return out
}

// CompleteKeys is what a shell is offered for a key of a command that is not a
// capability, as kv.get's key is completed.
func CompleteKeys(ctx context.Context) []string {
	return suggestKeys(ctx, plugin.NewRequest(map[string]any{
		"passphrase": hostPassphrase(),
		"identity":   os.Getenv(identityEnv),
	}, false, true).WithSurface(plugin.SurfaceCompletion))
}
