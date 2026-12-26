package audit

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// OpenCode's own files by the names that the links of a project give them.
//
// OpenCode asks about a file by the name the agent has for it, and never looks where that
// leads. Git keeps a link with any target, so in a repository with a `src` that is a link to
// .opencode a rule for `src/*` lets the agent write a plugin, and so it does where
// .opencode/plugins is a link to `src`. The same goes for a .env, which is one by its name.

// linkNotes is what a walk through a project (linkWalk) has of every link in it, whoever reads
// it: those no client does are of no other use there, and there can be a great many of them.
type linkNotes struct {
	root, wd string
	links    []projectLink
	had      map[string]bool
	// left is how many names are looked up for them, beside the ones for the links that a client
	// reads: a project with a great many has every one of those followed all the same.
	left int
	// cut is one that was not followed to where it leads, "" for none.
	cut string
	// written says that OpenCode's own files can be written by their own names, which is worse
	// than anything a link can add.
	written bool
	// homes are the names of the person's home directory.
	homes []string
}

// projectLink is a link and where it leads, each by the names of the directories it is really in.
type projectLink struct {
	at, to string
	// ofHome is the other name that the person's home directory has, which tells nothing.
	ofHome bool
}

// linksNoted is more than a project has that is no package manager's.
const linksNoted = 200_000

func (n *linkNotes) add(l linkOut) {
	if n.had[l.at] {
		return
	}
	n.had[l.at] = true
	if l.endless || l.apart != "" {
		n.cut = l.at
		return
	}
	n.links = append(n.links, projectLink{at: l.at, to: l.to})
}

// note takes down where the link at path leads, which no client reads.
//
// One to another place in the project says that by itself. What is a link on the way there has a
// note of its own, and the two together are followed by their names (named), so that a tree of a
// package manager's, with a link in every directory, takes one look at each. Any other is
// followed as the kernel does.
func (w *linkWalk) note(path string) {
	n := w.notes
	if n == nil || n.had[path] {
		return
	}
	if n.left <= 0 || *w.left <= w.bounds.steps/100 {
		n.cut = path
		return
	}
	n.left--
	if to, err := w.readlink(path); err == nil && !filepath.IsAbs(to) && !goesBack(to) {
		if to = filepath.Join(filepath.Dir(path), to); isUnder(w.root, to) {
			n.add(linkOut{at: path, to: to})
			return
		}
	}
	// What it takes is not taken from what the links a client reads are followed with.
	left, steps := *w.left, *w.steps
	l, _ := w.leads(path)
	n.left -= left - *w.left
	*w.left, *w.steps = left, steps
	n.add(l)
}

// goesBack reports whether path has a `..` behind a name. That is the directory above where the
// name leads, which is not the one that it is in where it is a link.
func goesBack(path string) bool {
	for strings.HasPrefix(path, "../") {
		path = strings.TrimLeft(path[len("../"):], "/")
	}
	return path != ".." && slices.Contains(strings.Split(path, "/"), "..")
}

// ownArea is some of the files that OpenCode goes by or asks about: at, and what can stand
// behind that once read is read of a text of kind.
type ownArea struct {
	at, read string
	kind     int
	// by are the links that give them this name.
	by []int
}

// areaKinds are the kinds that areas are of, and whether a letter is the same as its capital.
type areaKinds struct {
	kinds []textKind
	fold  bool
}

// rest are what a is itself, and what is behind it with a slash in front, nil for neither. A
// name that only begins like the last one of a is another one.
func (of areaKinds) rest(a ownArea) (file, dir textKind) {
	read := of.asked(a.read)
	if _, is := of.kinds[a.kind].after(unitsOf(read, of.fold)); is {
		file = textKind{}
	}
	dir, _ = of.kinds[a.kind].after(unitsOf(read+"/", of.fold))
	return file, dir
}

// mostAreas is how many names are made out of links.
const mostAreas = 256

// named are the names that links give to the files of areas, which are taken from where a link leads
// to the link, and from the link to where it leads. No name goes by one link twice: `x/x/y` is
// what `x/y` is for a link to the directory it is in, and there is no end to those.
func (n *linkNotes) named(areas []ownArea, of areaKinds) (out []ownArea, all bool) {
	seen := map[string]bool{}
	key := func(a ownArea) string { return strconv.Itoa(a.kind) + of.asked(a.at) + "\x00" + a.read }
	for _, a := range areas {
		seen[key(a)] = true
	}
	// As they are compared, once: there can be a great many of them, and each is held against
	// every name.
	ways := make([][2]string, len(n.links))
	for i, l := range n.links {
		ways[i] = [2]string{of.asked(l.to), of.asked(l.at)}
	}
	for next := slices.Clone(areas); len(next) > 0; {
		a := next[0]
		next = next[1:]
		at := of.asked(a.at)
		for i, l := range n.links {
			if !isBelow(ways[i][0], at) && !isBelow(ways[i][1], at) && !isBelow(at, ways[i][0]) && !isBelow(at, ways[i][1]) || slices.Contains(a.by, i) {
				continue
			}
			for _, way := range [2][2]string{{l.to, l.at}, {l.at, l.to}} {
				b, ok := of.renamed(a, way[0], way[1])
				if !ok || seen[key(b)] {
					continue
				}
				if len(out) == mostAreas {
					return out, false
				}
				seen[key(b)] = true
				b.by = append(slices.Clone(a.by), i)
				out, next = append(out, b), append(next, b)
			}
		}
	}
	// The home directory by another name is no link of the project's.
	return slices.DeleteFunc(out, func(a ownArea) bool {
		return !slices.ContainsFunc(a.by, func(i int) bool { return !n.links[i].ofHome })
	}), true
}

// renamed is a with what is at one path called by the other.
func (of areaKinds) renamed(a ownArea, one, other string) (ownArea, bool) {
	if behind, ok := of.behind(one, a.at); ok {
		a.at = strings.TrimSuffix(other, "/") + behind
		return a, true
	}
	behind, ok := of.behind(a.at, one)
	if !ok {
		return a, false
	}
	a.at, a.read = other, a.read+behind
	file, dir := of.rest(a)
	return a, file != nil || dir != nil
}

// asked is path as a disk of this machine looks it up.
func (of areaKinds) asked(path string) string {
	if of.fold {
		return foldName(path)
	}
	return path
}

// isBelow is isUnder for two whole paths, which has nothing to clean of them.
func isBelow(dir, path string) bool {
	rest, ok := strings.CutPrefix(path, strings.TrimSuffix(dir, "/"))
	return ok && (rest == "" || rest[0] == '/')
}

// behind is what path has behind dir, with the slash in front, and whether it is in there at all.
func (of areaKinds) behind(dir, path string) (string, bool) {
	if !isBelow(of.asked(dir), of.asked(path)) {
		return "", false
	}
	// By the names, since a letter can be a longer one as it is looked up.
	for range strings.Count(strings.TrimSuffix(dir, "/"), "/") {
		_, rest, more := strings.Cut(path[1:], "/")
		if path = ""; more {
			path = "/" + rest
		}
	}
	return path, true
}

// after is what can stand behind read in a text of kind, nil where none begins with it, and
// whether read is all of one.
func (k textKind) after(read []uint16) (rest textKind, is bool) {
	at := k.reached(nil, 0)
	for _, unit := range read {
		var then []int
		for _, i := range at {
			if i == len(k) || !k[i].takes(rune(unit), k[i].by != byItself) {
				continue
			}
			if !k[i].many {
				i++
			}
			then = k.reached(then, i)
		}
		at = then
	}
	if len(at) == 0 {
		return nil, false
	}
	from := textPart{fork: make([]int, len(at))}
	for i := range at {
		from.fork[i] = at[i] + 1
	}
	return append(textKind{from}, k...), slices.Contains(at, len(k))
}

// reached adds the place at, and those further on that nothing has to be read for.
func (k textKind) reached(to []int, at int) []int {
	if slices.Contains(to, at) {
		return to
	}
	if to = append(to, at); at == len(k) {
		return to
	}
	for _, on := range k[at].fork {
		to = k.reached(to, at+on)
	}
	if k[at].many {
		to = k.reached(to, at+1)
	}
	return to
}

// filesOf are the files of areas as they are asked about: by the name from where OpenCode is opened for
// those in the project, and by the whole path and the directory for the others.
func (n *linkNotes) filesOf(areas []ownArea, of areaKinds) *ownFiles {
	own := &ownFiles{}
	var here []textKind
	for _, a := range areas {
		file, dir := of.rest(a)
		if name := a.at; n.fromHere(name) == name {
			if file != nil {
				own.add(text(name), text(filepath.Dir(name)+"/*"))
			}
			if dir != nil {
				own.add(inTurn(text(name+"/"), dir), inTurn(text(name), oneOf(nil, inTurn(text("/"), some(anything, byAny))), text("/*")))
			}
			continue
		}
		for _, name := range n.namesHere(a.at) {
			if file != nil {
				here = append(here, text(name))
			}
			if dir != nil {
				here = append(here, inTurn(text(strings.TrimPrefix(name+"/", "/")), dir))
			}
		}
	}
	own.here = oneOf(here...)
	return own.folded(of.fold)
}

// fromHere is the name of path from where OpenCode is opened, and path for one that is not in
// the project.
func (n *linkNotes) fromHere(path string) string {
	name, err := filepath.Rel(n.wd, path)
	switch {
	case err != nil || !isUnder(n.root, path):
		return path
	case name == ".":
		return ""
	}
	return name
}

// ofMachine is a name that begins like the path of a file on another machine.
var ofMachine = lazily(`(?i)^[a-z][\w-]+:(?:$|[/~\\]|[a-z]:)`)

// namesHere are the names that OpenCode can ask about path by, from where it is opened. One that is
// like another machine's has `./` in front, for some of them only where OpenCode is told of machines.
func (n *linkNotes) namesHere(path string) []string {
	name := n.fromHere(path)
	if name != path && ofMachine().MatchString(name) {
		return []string{name, "./" + name}
	}
	return []string{name}
}

// withHome are n with the links that the person's own directories are, which nothing walks
// through: their settings are often a link to a repository of those.
func (c openCodeConfig) withHome(n linkNotes) linkNotes {
	n.homes, n.links = c.reads.spellings(c.env.Home), slices.Clone(n.links)
	for i, places := range [][]openCodePlace{openCodePlaces(), openCodeSkillPlaces()} {
		of := []string{c.client.HomeIn(c.env), c.env.Home}[i]
		real := c.reads.spellings(of)[0]
		had := []string{}
		add := func(at, to string) {
			if at != to && !slices.Contains(had, at) {
				rel, err := filepath.Rel(c.env.Home, at)
				n.links = append(n.links, projectLink{at: at, to: to, ofHome: err == nil && filepath.Join(n.homes[0], rel) == to})
				had = append(had, at)
			}
		}
		add(of, real)
		for _, p := range places {
			for _, name := range p.names {
				if to := c.reads.spellings(filepath.Join(of, name))[0]; to != filepath.Join(real, name) && to != filepath.Join(of, name) {
					add(filepath.Join(of, name), to)
				}
			}
		}
	}
	return n
}

// gradeLinked reports the links of the project by which the agent can write OpenCode's own
// files, where no rule lets it by their own names, and read a .env.
func (c openCodeConfig) gradeLinked(r *agentReport, notes linkNotes) {
	if notes.root == "" {
		return
	}
	n := c.withHome(notes)
	slash := text("/")
	of := areaKinds{fold: c.anyCase, kinds: []textKind{inTurn(slash, openCodeOwn()).folded(c.anyCase),
		inTurn(slash, filesIn("", openCodePlaces())).folded(c.anyCase), inTurn(slash, filesIn("", openCodeSkillPlaces())).folded(c.anyCase), {}}}
	if !n.written {
		own := []ownArea{{at: c.client.HomeIn(c.env), kind: 1}, {at: c.env.Home, kind: 2}}
		for _, dir := range dirsDown(n.root, n.wd) {
			own = append(own, ownArea{at: dir})
		}
		areas, all := n.named(own, of)
		names, rule := c.linked(&n, "edit", areas, of)
		switch {
		case len(names) > 0:
			r.Add(grpAgentTools, "edits", findings.Warn, n.led(names)+" by the name it is written by, and not by where that leads — "+
				rule.lets("write")+" OpenCode's own files as "+n.shown(names, of)+" without asking; remove the link if you did not expect it", refExcessivePriv)
			c.fixLinked(r, &n, names, of, rule, "edit", "have it ask before it writes its own files by another name")
		case n.cut != "" || !all:
			what := "the links in this project lead to one another more ways than rta follows"
			if n.cut != "" {
				what = n.shownAt(n.cut) + " is a link that rta did not follow to its end"
			}
			r.AddFailed(grpAgentTools, "edits", findings.Warn, what+", so nobody looked whether one is another name for OpenCode's own files", findings.Reference{})
		}
	}
	var env []ownArea
	for _, l := range n.links {
		if isEnvFile(l.to) {
			env = append(env, ownArea{at: l.to, kind: 3})
		}
	}
	areas, _ := n.named(env, of)
	areas = slices.DeleteFunc(areas, func(a ownArea) bool { return isEnvFile(a.at) })
	if names, rule := c.linked(&n, "read", areas, of); len(names) > 0 {
		r.Add(grpAgentTools, "env files", findings.Warn, n.led(names)+" by the name it is read by, and not by where that leads — "+
			rule.lets("read")+" a .env file as "+n.shown(names, of)+" without asking; remove the link if you did not expect it", refExcessivePriv)
		c.fixLinked(r, &n, names, of, rule, "read", "have it ask about a .env file by another name")
	}
}

// isEnvFile reports whether path is one that OpenCode asks about by itself.
func isEnvFile(path string) bool {
	name := filepath.Base(path)
	return (name == ".env" || strings.HasPrefix(name, ".env.")) && !slices.ContainsFunc(noValues, func(but string) bool { return openCodeMatch(but, name) })
}

// mostNamed is how many names a row and its edit are about.
const mostNamed = 5

// linked are the ones of areas in which the rules let the action, the first few, and the rule
// that does in the first. They are asked about by halves, since a row is for a handful of a
// great many.
func (c openCodeConfig) linked(n *linkNotes, action string, areas []ownArea, of areaKinds) (names []ownArea, by openCodeRule) {
	c.tried = new(int)
	var look func(areas []ownArea)
	look = func(areas []ownArea) {
		if len(areas) == 0 || len(names) == mostNamed {
			return
		}
		rule, open := c.opens(func(c openCodeConfig, rules []openCodeRule) (openCodeRule, bool) {
			return c.letsFiles(action, rules, &c.ready.linked, func() *ownFiles { return n.filesOf(areas, of) })
		})
		switch half := len(areas) / 2; {
		case !open:
		case half == 0:
			if names = append(names, areas[0]); len(names) == 1 {
				by = rule
			}
		default:
			look(areas[:half])
			look(areas[half:])
		}
	}
	look(areas)
	return names, by
}

func (n *linkNotes) shownAt(path string) string { return "`" + n.drawn(path) + "`" }

func (n *linkNotes) drawn(path string) string {
	if path == n.root {
		return "the project"
	}
	if rel, err := filepath.Rel(n.root, path); err == nil && isUnder(n.root, path) {
		path = rel
	}
	for _, home := range n.homes {
		path = plugin.ShortHome(path, home)
	}
	return textclean.Name(format.Clip(path, 80))
}

// led is what a row says of the links that give the first of names.
func (n *linkNotes) led(names []ownArea) string {
	var links []string
	for _, i := range names[0].by {
		if l := n.links[i]; !l.ofHome && len(links) < 3 {
			links = append(links, n.shownAt(l.at)+" is a link to "+n.shownAt(l.to))
		}
	}
	return format.And(links) + ", and OpenCode asks about a file"
}

// shown are names as the agent has them.
func (n *linkNotes) shown(names []ownArea, of areaKinds) string {
	list := make([]string, len(names))
	for i, a := range names {
		list[i] = "`" + n.drawn(a.at)
		if file, _ := of.rest(a); file == nil {
			list[i] += "/…"
		}
		list[i] += "`"
	}
	return format.And(list)
}

// lets is rule as what lets the agent do something, or that there is none for what OpenCode has
// by itself.
func (rule openCodeRule) lets(do string) string {
	if rule.file == nil {
		return "so nothing asks before the agent can " + do
	}
	return "so " + rule.by() + " lets the agent " + do
}

// fixLinked adds the edit that has OpenCode ask about files by those names as well.
func (c openCodeConfig) fixLinked(r *agentReport, n *linkNotes, names []ownArea, of areaKinds, rule openCodeRule, action, title string) {
	asks := make([]openCodeRule, 0, len(names))
	for _, a := range names {
		for _, name := range n.namesHere(a.at) {
			switch file, dir := of.rest(a); {
			case file != nil && dir != nil: // a plugin can be a directory with the name of a file
				name += "*"
			case dir != nil:
				name = strings.TrimPrefix(name+"/*", "/")
			}
			asks = append(asks, openCodeRule{action: action, resource: name, effect: "ask"})
		}
	}
	c.fixRule(r, rule, action+"-links", title, "OpenCode does not look where a link leads, so it has to be told the name of each. "+
		"Where you did not expect the link, remove it, and there is nothing to ask about.", asks)
}
