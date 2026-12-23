package kv

import (
	"context"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Choosing which entries open with no passphrase: kv.expose adds to the choice,
// kv.unexpose takes away from it and kv.exposed shows it. What the choice does,
// and what keeps it from growing by itself, is in exposed.go.
//
// All three are HumanOnly. Adding an entry is a person's decision by definition,
// and the other two would tell an agent which entries are the ones to go after.
//
// **Adding asks for the passphrase every time, and taking away never does.** The
// passphrase is the confirmation, since afterwards nothing asks for one, and a
// person who wants an entry locked again must not be stopped by one they have to
// go and find.

// exposeID is kv.expose's ID.
const exposeID = "kv.expose"

// AsksEachTime reports whether a kv capability is one the TUI's store session
// must not answer for, although what it returns is no value: kv.expose opens an
// entry to every program running as the person from then on, which is more than
// the reveals the session is already kept away from (plugin.Capability.Reveals).
func AsksEachTime(id string) bool { return id == exposeID }

// variableName is what every shell takes for the name of an environment variable.
var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func exposeCapability() plugin.Capability {
	return plugin.Capability{
		ID: exposeID, Summary: "Let programs read an entry with no passphrase",
		Keywords: []string{"secret", "unattended", "cron", "script", "service", "environment"},
		Safety:   plugin.Write, Idempotent: true, HumanOnly: true, Flash: true,
		Description: "For what runs with nobody at a terminal: a cron job, a service, a git hook, a script, a server an " +
			"editor starts. From then on any program running as you can read the entry with no passphrase, and every " +
			"entry not named stays as locked as it was. It is still one entry, changed in one place: `kv.set`, " +
			"`kv.edit`, `kv.rename` and `kv.rm` carry over to what those programs read.\n\n" +
			"What it is worth is what a file only you can read is worth, no more, so expose what a program needs and " +
			"nothing else. An agent is held to its grants for these as for any other entry when it asks through rta, and " +
			"one with a shell of its own is a program running as you.\n\n" +
			"`kv.exposed` lists the choice, `kv.unexpose` takes an entry out of it without asking for anything, and the " +
			"choice is this machine's: a store copied or synced to another exposes nothing there. With no `key`, what " +
			"is exposed is brought up to date with a store that was restored or synced under it.",
		Inputs: unlockFields([]plugin.Field{
			{Name: "key", Type: plugin.StringSlice, Positional: true, Suggest: suggestKeys, Help: "keys to expose"},
			{Name: "env", Type: plugin.String,
				Help: "the variable `kv.env` hands it over as, exactly, when not the one its name gives"},
		}...),
		Prefill: prefillExpose,
		Run:     runExpose,
	}
}

func unexposeCapability() plugin.Capability {
	return plugin.Capability{
		ID: "kv.unexpose", Summary: "Lock an exposed entry again, with no passphrase asked",
		Keywords: []string{"revoke", "lock", "secret"},
		Safety:   plugin.Write, Idempotent: true, HumanOnly: true, Flash: true,
		Description: "The entry stays in the store, and opening it takes the passphrase or the key again. It is out of " +
			"reach of the next program that asks before this returns.\n\n" +
			"What was read is not taken back: a program that has the value keeps it, so an entry that should not have " +
			"been read is one to change with `kv.set`.",
		Inputs: []plugin.Field{
			{Name: "key", Type: plugin.StringSlice, Positional: true, Suggest: suggestExposed, Help: "keys to lock again"},
			{Name: "all", Type: plugin.Bool, Help: "every exposed entry"},
		},
		Run: runUnexpose,
	}
}

func exposedCapability() plugin.Capability {
	return plugin.Capability{
		ID: "kv.exposed", Title: "Exposed secrets", Summary: "The entries programs can read with no passphrase",
		Keywords: []string{"secret"},
		Safety:   plugin.Read, Idempotent: true, HumanOnly: true,
		Description: "What `kv.expose` was given and `kv.unexpose` has not taken back: each entry, the variable `kv.env` " +
			"hands it over as, the environments that read it and when it last changed. Never a value. It asks for " +
			"nothing, so it answers while the store is locked.",
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "kv.show", Source: plugin.ActionRow},
			{Key: "L", Label: "lock again", Target: "kv.unexpose", Source: plugin.ActionRow, Bare: true},
			{Key: "c", Label: "copy", Target: "kv.copy", Source: plugin.ActionRow},
			{Key: "E", Label: "expose", Target: exposeID},
		},
		Run: runExposed,
	}
}

// prefillExpose shows the variable an entry has now, or would be given, so that
// the box is a name to accept or change rather than one to invent.
func prefillExpose(_ context.Context, req plugin.Request) (map[string]any, error) {
	keys := req.StringSlice("key")
	if len(keys) != 1 {
		return map[string]any{}, nil
	}
	c, _ := lookAtCopy()
	return map[string]any{"env": c.Entries[keys[0]].variable("", keys[0])}, nil
}

func runExpose(ctx context.Context, req plugin.Request) (view.View, error) {
	sf := req.Surface()
	var keys []string
	for _, k := range req.StringSlice("key") {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	env := strings.TrimSpace(req.String("env"))
	switch {
	case env != "" && len(keys) != 1:
		return nil, view.Errorf("kv.expose.env", "%s names the variable of one entry, and %s given",
			sf.InputName("env"), format.Count(len(keys), "key is", "keys are")).
			WithHint("expose the ones that need a name of their own one at a time").WithInput("env")
	case env != "" && !variableName.MatchString(env):
		return nil, view.Errorf("kv.expose.env", "%s is not a name a variable can have", textclean.Record(env)).
			WithHint("letters, digits and underscores, with no digit first").WithInput("env")
	}
	if verr := refuseSilentIdentity(req); verr != nil {
		return nil, verr
	}
	if len(keys) == 0 {
		return refreshExposed(ctx, req)
	}

	unlock, verr := lockToWrite(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer unlock()
	s, verr := load(ctx, req)
	if verr != nil {
		return nil, verr
	}
	for _, k := range keys {
		if _, ok := s.Entries[k]; !ok {
			return nil, notFound(sf, s, k, callOn(sf, exposeID))
		}
	}
	if req.DryRun {
		return view.Text{Body: "would expose " + listed(keys) + " — " + anyProgram(keys)}, nil
	}
	if verr := s.exposeHere(time.Now(), env, keys...); verr != nil {
		return nil, verr
	}
	plan, verr := save(ctx, req, s)
	if verr != nil {
		return nil, verr
	}
	if slices.ContainsFunc(keys, func(k string) bool { return !plan.after[k] }) {
		return nil, plan.problem
	}
	return plan.receipt(sf, "", exposedReceipt(sf, keys...)), nil
}

// refreshExposed is kv.expose with no key: the copy brought up to date with the
// store, for whoever was refused a stale one and wants that and nothing more.
func refreshExposed(ctx context.Context, req plugin.Request) (view.View, error) {
	sf := req.Surface()
	c, state := lookAtCopy()
	if state == copyNone {
		return nil, view.Errorf("kv.expose.nokey", "name an entry to expose").
			WithHint("`" + sf.Call(exposeID, keyArg(plugin.Placeholder("key"))) + "` — " +
				sf.CapabilityName("kv.list") + " lists every key").WithInput("key")
	}
	if req.DryRun {
		return view.Text{Body: "would bring what is exposed up to date with the store: " + listed(c.names())}, nil
	}
	unlock, verr := lockToWrite(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer unlock()
	s, verr := load(ctx, req)
	if verr != nil {
		return nil, verr
	}
	plan, verr := settle(ctx, req, s)
	if verr != nil {
		return nil, verr
	}
	kept, _ := Exposed(sf)
	lines := []string{"nothing is exposed any more"}
	if len(kept) > 0 {
		lines = []string{format.Count(len(kept), "exposed entry is", "exposed entries are") + " up to date with the store: " +
			listed(kept)}
	}
	if gone := missing(c.names(), kept); len(gone) > 0 {
		lines = append(lines, "locked again, being removed or no longer exposed in the store: "+listed(gone))
	}
	return plan.receipt(sf, "", strings.Join(lines, "\n")), nil
}

// unexposeWait is how long kv.unexpose waits for a write under way, longer than
// another write would: until it has run, the entry can be read.
var unexposeWait = 10 * time.Second

func runUnexpose(_ context.Context, req plugin.Request) (view.View, error) {
	sf := req.Surface()
	keys, all := req.StringSlice("key"), req.Bool("all")
	switch {
	case all && len(keys) > 0:
		return nil, view.Errorf("kv.unexpose.both", "%s locks every exposed entry, and a key names one", sf.InputName("all")).
			WithHint("give one or the other")
	case !all && len(keys) == 0:
		return nil, view.Errorf("kv.unexpose.nokey", "name an entry to lock again").
			WithHint(sf.CapabilityName("kv.exposed") + " lists them, and " + sf.InputName("all") + " takes every one").
			WithInput("key")
	}
	if !req.DryRun {
		unlock, verr := lockStoreWithin(unexposeWait)
		if verr != nil {
			return nil, verr
		}
		defer unlock()
	}
	if all {
		return unexposeAll(req)
	}

	key, err := loadCopyKey()
	if err != nil {
		return nil, brokenCopy(sf)
	}
	var c *exposedCopy
	if key != nil {
		if c, err = readCopy(key); err != nil {
			return nil, brokenCopy(sf)
		}
	} else if fileExists(exposedPath()) {
		return nil, brokenCopy(sf)
	}
	if c == nil {
		c = &exposedCopy{}
	}
	var locked, absent []string
	for _, k := range keys {
		if _, is := c.Entries[k]; is {
			locked = append(locked, k)
			delete(c.Entries, k)
		} else if !slices.Contains(locked, k) {
			absent = append(absent, k)
		}
	}
	var lines []string
	if len(locked) > 0 {
		if req.DryRun {
			lines = append(lines, "would lock "+listed(locked)+" again")
		} else {
			if verr := rewriteCopy(key, *c); verr != nil {
				return nil, verr
			}
			lines = append(lines, listed(locked)+" "+format.Plural(len(locked), "is", "are")+
				" locked again — a program that has read "+format.Plural(len(locked), "it", "them")+" keeps the value")
		}
	}
	lines = append(lines, stopped(locked)...)
	if len(absent) > 0 {
		lines = append(lines, notExposed(absent, c.names()))
	}
	return view.Text{Body: strings.Join(lines, "\n")}, nil
}

// unexposeAll takes the copy away without reading it, so that it works on one
// nothing can read, and a key that cannot be read with it.
func unexposeAll(req plugin.Request) (view.View, error) {
	c, state := lookAtCopy()
	if state == copyNone {
		return view.Text{Body: "nothing is exposed, so there was nothing to lock"}, nil
	}
	which := "everything that was exposed"
	if names := c.names(); len(names) > 0 {
		which = listed(names)
	}
	stops := stopped(c.names())
	if req.DryRun {
		return view.Text{Body: strings.Join(slices.Concat([]string{"would lock " + which + " again"}, stops), "\n")}, nil
	}
	if err := removeCopy(); err != nil {
		return nil, copyLeft(err)
	}
	if _, err := loadCopyKey(); err != nil {
		if err := os.Remove(exposedIdentity()); err != nil && !os.IsNotExist(err) {
			return nil, view.Errorf("kv.unexpose.remove", "%s is locked again, and the key %s, which cannot be read, could not be removed: %v",
				which, exposedIdentity(), err).WithHint("remove that file yourself before exposing anything")
		}
	}
	return view.Text{Body: strings.Join(slices.Concat(
		[]string{"locked again: " + which + " — a program that has read a value keeps it"}, stops), "\n")}, nil
}

// stopped says which MCP servers an AI client can start or call no more once keys
// are locked again: nothing in the client does, but that the server failed. Nothing
// is said when it is none.
func stopped(keys []string) []string {
	var starts, headers []string
	for _, u := range uses() {
		who := inClient(u)
		switch {
		case !slices.Contains(keys, u.Key):
		case u.Header && !slices.Contains(headers, who):
			headers = append(headers, who)
		case !u.Header && !slices.Contains(starts, who):
			starts = append(starts, who)
		}
	}
	var lines []string
	if len(starts) > 0 {
		lines = append(lines, "no longer starts: "+strings.Join(starts, ", "))
	}
	if len(headers) > 0 {
		lines = append(lines, "no longer called with its header: "+strings.Join(headers, ", "))
	}
	return lines
}

// rewriteCopy writes c, the copy with entries taken out of it, still saying which
// store it is of. One that cannot be written is removed, the entries that were to
// stay with it: what was asked is that the others stop being readable.
func rewriteCopy(key *copyKey, c exposedCopy) *view.Error {
	if len(c.Entries) > 0 {
		if err := writeCopy(key, c); err == nil {
			return nil
		}
	}
	if err := removeCopy(); err != nil {
		return copyLeft(err)
	}
	return nil
}

func copyLeft(err error) *view.Error {
	return view.Errorf("kv.unexpose.remove", "removing %s: %v", exposedPath(), err).
		WithHint("remove that file yourself: until it is gone, what was exposed can still be read")
}

// notExposed says that names were not exposed, and what is: a name mistyped here
// is an entry its owner believes locked.
func notExposed(names, exposed []string) string {
	line := listed(names) + " " + format.Plural(len(names), "is", "are") + " not exposed"
	if len(exposed) == 0 {
		return line + ", and nothing is"
	}
	if len(names) == 1 {
		if nearest := near.Word(names[0], exposed); nearest != "" {
			return line + " — did you mean " + textclean.Record(nearest) + "?"
		}
	}
	return line + " — what is: " + listed(exposed)
}

func runExposed(_ context.Context, req plugin.Request) (view.View, error) {
	sf := req.Surface()
	c, state := currentCopy()
	if state == copyBroken {
		return nil, brokenCopy(sf)
	}
	names := c.names()
	usedBy := readers(len(names) > 0)
	withUsers := slices.ContainsFunc(names, func(k string) bool { return len(usedBy[k]) > 0 })
	t := view.Table{
		Columns: []view.Column{{Name: "Key", Kind: view.KindName}, {Name: "Variable"}},
		Empty: "Nothing is exposed: every entry needs the store unlocked.\n\n`" +
			sf.Call(exposeID, keyArg(plugin.Placeholder("key"))) + "` lets programs read one with no passphrase.",
	}
	if withUsers {
		t.Columns = append(t.Columns, view.Column{Name: "Used By"})
	}
	t.Columns = append(t.Columns, view.Column{Name: "Updated", Kind: view.KindTimestamp})
	for _, k := range names {
		e := c.Entries[k]
		row := []view.Cell{view.Name(k), view.Plain(e.variable("", k))}
		if withUsers {
			row = append(row, view.Plain(strings.Join(usedBy[k], ", ")))
		}
		t.Add(append(row, view.Ago(e.Updated))...)
	}
	t.Total = len(t.Rows)
	if state == copyStale {
		// Every name is here. What is not to be had until it is put right is a
		// value, which this page never shows.
		stale := *staleCopy(sf)
		stale.Advisory = true
		t.Warnings = append(t.Warnings, stale)
	}
	return t, nil
}

// readers are who has rta read each entry, by what is configured on this machine:
// the profiles whose credential it is and, when anything is exposed, the servers.
// Those read nothing else, and finding them opens every client's file.
func readers(exposed bool) map[string][]string {
	by := map[string][]string{}
	if cfg, err := config.Load(); err == nil {
		by = cfg.KVUsers()
	}
	if exposed {
		for key, names := range servers() {
			by[key] = slices.Concat(by[key], names)
		}
	}
	return by
}

// servers are the MCP servers of the AI clients that each entry is handed to by
// `rta kv exec` and `rta kv headers`, named with the client: "argocd in Cursor".
func servers() map[string][]string {
	by := map[string][]string{}
	for _, u := range uses() {
		by[u.Key] = append(by[u.Key], inClient(u))
	}
	return by
}

func uses() []audit.EntryUse {
	wd, _ := os.Getwd()
	return audit.EntryUses(aicli.HostEnv().Home, wd)
}

func inClient(u audit.EntryUse) string { return textclean.Record(u.Server) + " in " + u.Label }

// exposeHere marks keys for this machine's copy, making the copy's key when there
// is none. env is the variable to hand the entry over as, "" for no change: an
// entry exposed already keeps the one it has. The one a name gives by itself is
// not recorded, so that it follows the entry through a rename.
func (s *store) exposeHere(now time.Time, env string, keys ...string) *view.Error {
	key, verr := makeCopyKey()
	if verr != nil {
		return verr
	}
	here := s.exposedHere()
	for _, k := range keys {
		x, already := here[k]
		if !already {
			x = exposure{Since: now}
		}
		x.At = thisPlace()
		switch env {
		case "":
		case envName("", k):
			x.Env = ""
		default:
			x.Env = env
		}
		s.expose(key.pub, k, x)
	}
	return nil
}

// anyProgram is what exposing keys does, in the one wording every surface gives it.
func anyProgram(keys []string) string {
	return "any program running as you can read " + format.Plural(len(keys), "it", "them") + " with no passphrase"
}

// exposedReceipt says what exposing did and, at a terminal, how it is used and
// how it is undone. The TUI has the key for that on the same row, and gets the
// one line it can show on the list.
func exposedReceipt(sf plugin.Surface, keys ...string) string {
	shown := listed(keys)
	if sf == plugin.SurfaceTUI {
		return "exposed " + shown + " — " + anyProgram(keys)
	}
	rest := "the rest of the store is as locked as it was"
	if opens, with := Unlockable(); opens {
		// Said rather than left to be believed: nothing here is locked to a
		// program that has what opens the store.
		rest = "the store itself opens here without asking, with " + with + ", so they could already"
	}
	words := make([]string, len(keys))
	for i, k := range keys {
		words[i] = ExecWord(k)
	}
	return "exposed " + shown + " — " + anyProgram(keys) + "\n" + rest + "\n" + callList(
		[2]string{sf.Call("kv.exec", plugin.Arg{Name: "key", Value: words, Positional: true}) + " -- <command>", "runs a command with " + format.Plural(len(keys), "it", "them")},
		[2]string{`eval "$(` + sf.Call("kv.env", plugin.Arg{Name: "key", Value: keys, Positional: true}) + `)"`, "loads " + format.Plural(len(keys), "it", "them") + " into a shell or a script"},
		[2]string{sf.Call("kv.unexpose", plugin.Arg{Name: "key", Value: keys, Positional: true}), "locks " + format.Plural(len(keys), "it", "them") + " again"})
}

// brokenCopy is the refusal for a copy that is there and cannot be read, its own
// key being what cannot be among the reasons.
func brokenCopy(sf plugin.Surface) *view.Error {
	if _, err := loadCopyKey(); err != nil {
		return brokenKey(sf, err)
	}
	return view.Errorf("kv.exposed.unreadable", "the exposed copy, %s, cannot be read with the key at %s", exposedPath(), exposedIdentity()).
		WithHint(withoutCopy(sf) + ", and " + sf.CapabilityName(exposeID) + " starts another")
}

// exposedPairs is the line of a page about the store that says what is exposed,
// or none: when nothing is, and over MCP (runList says why). It reads the copy
// alone, so a page that opened nothing has it too.
func exposedPairs(req plugin.Request) []view.Pair {
	if req.Surface() == plugin.SurfaceMCP {
		return nil
	}
	c, state := lookAtCopy()
	line := ""
	switch names := c.names(); {
	case state == copyBroken:
		line = view.CouldNotRead(req.Surface().CapabilityName("kv.exposed") + " says why")
	case len(names) == 0:
		return nil
	default:
		line = strconv.Itoa(len(names)) + " — " + recordedNames(names)
		if state == copyStale {
			line += " (out of date until the store is next opened)"
		}
	}
	return []view.Pair{{Key: "exposed", Value: line}}
}

// listed is names as a sentence gives them.
func listed(names []string) string {
	shown := make([]string, len(names))
	for i, name := range names {
		shown[i] = textclean.Record(name)
	}
	return format.And(shown)
}

// missing is what of all is not in kept.
func missing(all, kept []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(name string) bool { return slices.Contains(kept, name) })
}
