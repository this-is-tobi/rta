package audit

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// What OpenCode's rules are asked about, each thing as the texts it is made of: commands that
// can be any other, command lines that OpenCode cannot read, files that it goes by, and files
// of the kind it asks about by itself.

// oneCommand is any command. What has nothing in it but blanks is none.
var oneCommand = sync.OnceValue(func() textKind {
	return inTurn(maybe(anything, byAny), textKind{{is: notBlank}}, maybe(anything, byAny))
})

// startsAnything are the commands that make rule one for any of them, nil where it is not of
// that kind. OpenCode takes a slash in a rule and a backslash in a command for the same.
func (c openCodeConfig) startsAnything(rule openCodeRule) textKind {
	at := strings.IndexAny(rule.resource, "*?")
	if at < 0 {
		return nil
	}
	whatever := maybe(anything, byAny)
	first := textKind{{is: notBlank, by: byWildcard}}
	if at == 0 && rule.resource[0] == '*' {
		return inTurn(first, whatever)
	}
	front, left := rule.leavesOfCommand()
	var kinds []textKind
	switch {
	case left == reachNamed:
		return nil
	case left == reachAny:
		return inTurn(whatever, first, whatever)
	case at == 0:
		// Nothing that begins like that is about one program, until a word has a letter in it.
		kinds = append(kinds, inTurn(some(notBlank, byWildcard), oneOf(nil, inTurn(text(" "), whatever))))
	}
	dir := front.begun[:strings.LastIndexByte(front.begun, '/')+1]
	if left == reachProgram {
		flags := again(inTurn(text(" -"), maybe(notBlank, byAny)))
		names := programRunners()
		if isRunner(front.begun) {
			names = append(slices.Clip(names), front.begun) // it is not in them where it begins with a g
		}
		kinds = append(kinds, inTurn(oneOfTexts("", dir, "/bin/", "/usr/bin/", "/usr/local/bin/", "/opt/homebrew/bin/"),
			oneOfTexts(names...), aVersion(), flags, text(" "), first, whatever))
		if names := c.finishedAs(rule, at-len(front.begun)); len(names) > 0 {
			kinds = append(kinds, inTurn(aPathTo(), oneOfTexts(names...), aVersion(), text(" "), whatever, first, whatever))
		}
	}
	if dir != "" && front.begun == dir {
		kinds = append(kinds, inTurn(text(dir), maybe(notBlank, byAny), text("../"), textKind{{is: notBlank}}, whatever))
	}
	if len(kinds) == 0 {
		return nil
	}
	return inTurn(text(rule.resource[:at-len(front.begun)]), oneOf(kinds...))
}

// aVersion is what can be behind the name of a program, nothing among it, and aPathTo what can
// be in front, by a rule that has the last slash of it.
func aVersion() textKind { return inTurn(oneOf(nil, text("-")), maybe(ofAVersion, byAny)) }
func aPathTo() textKind {
	return oneOf(nil, inTurn(maybe(notBlank, byAny), textKind{{unit: '/', by: byItself}}))
}

// finishedAs are the programs that the word of rule at that place, which has a wildcard in it,
// stands for, and with whose names there the rule leaves what runs open: `n?m exec *` is one
// for any command, and `n?m test *` is none.
func (c openCodeConfig) finishedAs(rule openCodeRule, at int) []string {
	word, behind, _ := strings.Cut(rule.resource[at:], " ")
	stands := func(names ...string) bool {
		s := search{pattern: globOf(word, false), kind: inTurn(aPathTo(), oneOfTexts(names...), aVersion()), spent: c.tried}
		return s.finds()
	}
	if !stands(programNames()...) {
		return nil
	}
	var out []string
	for _, name := range programNames() {
		as := openCodeRule{resource: rule.resource[:at] + name + " " + behind}
		if _, left := as.leavesOfCommand(); left != reachNamed && stands(name) {
			out = append(out, name)
		}
	}
	return out
}

// leavesOfCommand is what rule has in front of its first wildcard, one behind some of it, and
// what it leaves to who writes the command. Where that is in the name of the program, the rest of
// the name has to be written plainly as well: `?=1 *` is a variable, and any program behind it.
func (rule openCodeRule) leavesOfCommand() (shellFront, reach) {
	at := strings.IndexAny(rule.resource, "*?")
	if at < 0 {
		return shellFront{}, reachNamed
	}
	front := frontOf(rule.resource[:at], true)
	if !front.isPlain() {
		return front, reachAny
	}
	left := front.leaves()
	if at == 0 {
		left = reachProgram // which is what nothing in front of it leaves
	}
	name, _, _ := strings.Cut(rule.resource[at:], " ")
	if left == reachProgram && !namesAProgram(strings.NewReplacer("*", "", "?", "").Replace(name)) {
		left = reachAny
	}
	return front, left
}

// runnerIn is what rule has run anything, as it calls it, "" for a rule of another kind.
func (rule openCodeRule) runnerIn() string {
	front, left := rule.leavesOfCommand()
	if left != reachAny || !front.isPlain() || len(front.words) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.Join(front.words, " ") + " " + front.begun)
}

// letsShell is the rule by which rules let the agent run any command: one for all of
// them, one for a program that runs what it is given and is given anything, or one so wide that
// a command can be written for it.
func (c openCodeConfig) letsShell(rules []openCodeRule) (openCodeRule, bool) {
	r := c.ruling(rules, "shell")
	if rule, ok := r.leaves(oneCommand(), openCodeRule.everyCommand); ok {
		return rule, true
	}
	for i, rule := range r.allows {
		if kind := c.startsAnything(rule); kind != nil && (c.pastTrying(rule.resource, rules) || r.isAbout(i, kind) && r.leavesOf(i, kind)) {
			return rule, true
		}
	}
	return openCodeRule{}, false
}

// aLineWithMore is a command line in which a rule leaves room for another command, `;eval` and
// what that runs. It is not looked for by its words: what OpenCode's reader gives up on can be
// written in more ways than one, and a rule that names one of them takes back that one.
var aLineWithMore = sync.OnceValue(func() textKind {
	kind := maybe(anything, byAny)
	for range len(";eval") {
		kind = append(kind, textPart{is: notBlank, by: byWildcard})
	}
	return append(kind, maybe(anything, byAny)...)
})

// letsUnread is the rule by which rules let the agent run command lines that OpenCode cannot
// read, those with an `eval`, an alias or a here-document in them.
//
// It splits the ones it can read into their commands and asks about each. Of any other it asks
// about the whole as one text, and about every folder, as `*`, so that a rule for `git status *`
// lets whatever stands behind that. Unless a rule can deny a command: then it refuses the line,
// since it cannot tell whether one that is denied is in it. By its own reckoning of whether a
// rule can, for which one that is for every text takes out those before it, and nothing else
// does. And where a policy takes back some command it asks, whichever that is.
func (c openCodeConfig) letsUnread(rules []openCodeRule) (openCodeRule, bool) {
	shell, outside := c.ruling(rules, "shell"), c.ruling(rules, "external_directory")
	if shell.canDeny() || c.asksOfUnread() {
		return openCodeRule{}, false
	}
	theirs := func(r ruling, kind textKind) []int {
		if r.before == nil {
			return nil
		}
		return r.before.about(kind)
	}
	everyFolder, line := text("*"), aLineWithMore()
	if _, let := outside.leavesAny(outside.about(everyFolder), theirs(outside, everyFolder), everyFolder); !let {
		return openCodeRule{}, false
	}
	return shell.leavesAny(shell.about(line), theirs(shell, line), line)
}

// canDeny reports whether one of the rules can still deny something, those before them among them.
func (r ruling) canDeny() bool {
	return r.denies || !r.clears && r.before != nil && r.before.denies
}

// asksOfUnread reports whether a policy has OpenCode ask about every command line that it cannot
// read: the last of a kind that takes back any command, or lets all of them.
func (c openCodeConfig) asksOfUnread() bool {
	for _, kind := range []string{"tool.use", "experimental.tool.auto"} {
		if c.policy(kind, func(p openCodeRule) bool {
			return p.resource == "*" || p.resource == "shell:*" || p.effect == "deny" && strings.HasPrefix(p.resource, "shell:")
		}) == "deny" {
			return true
		}
	}
	return false
}

// aName is the name of a file or of a directory, and aPath one or more directories.
func aName() textKind { return some(notSlash, byAny) }
func aPath() textKind { return inTurn(some(anything, byAny), text("/")) }

// openCodePlace is a directory that OpenCode takes files from: those that are its own in it,
// and in a directory under it, which is asked about by itself where all of them are in none
// of the project's.
type openCodePlace struct {
	names       []string
	here, under textKind
}

func openCodeSettings() openCodePlace {
	return openCodePlace{names: []string{""}, here: oneOfTexts("opencode.json", "opencode.jsonc")}
}

func openCodeSkillsIn(names ...string) openCodePlace {
	return openCodePlace{names: names, here: oneOf(text("SKILL.md"), inTurn(aName(), text(".md"))), under: text("SKILL.md")}
}

var (
	// openCodePlaces are those of a directory of its own. What a plugin is loaded from is a
	// file, or a directory by the names a package has for what is run first. An agent is told
	// things, a command is a prompt and so is a skill, and each can have code in front.
	openCodePlaces = sync.OnceValue(func() []openCodePlace {
		return []openCodePlace{
			{names: []string{"plugin/", "plugins/"}, here: inTurn(aName(), oneOfTexts(".ts", ".js")),
				under: oneOf(text("package.json"), inTurn(oneOfTexts("index.", "server."), oneOfTexts("ts", "js", "mts", "mjs", "cts", "cjs", "tsx", "jsx")))},
			{names: []string{"agent/", "agents/", "command/", "commands/"}, here: inTurn(aName(), text(".md")), under: inTurn(aName(), text(".md"))},
			{names: []string{"mode/", "modes/"}, here: inTurn(aName(), text(".md"))},
			openCodeSkillsIn("skill/", "skills/"),
			openCodeSettings(),
		}
	})
	openCodeSkillPlaces = sync.OnceValue(func() []openCodePlace {
		return []openCodePlace{openCodeSkillsIn(".claude/skills/", ".agents/skills/")}
	})
)

// filesIn are the files of places under dir.
func filesIn(dir string, places []openCodePlace) textKind {
	kinds := make([]textKind, len(places))
	for i, p := range places {
		inside := p.here
		if p.under != nil {
			inside = oneOf(p.here, inTurn(aPath(), p.under))
		}
		kinds[i] = inTurn(oneOfTexts(p.names...), inside)
	}
	return inTurn(text(dir), oneOf(kinds...))
}

// openCodeOwn are the files that OpenCode goes by in a directory of a project.
var openCodeOwn = sync.OnceValue(func() textKind {
	return oneOf(filesIn(".opencode/", openCodePlaces()), filesIn("", append([]openCodePlace{openCodeSettings()}, openCodeSkillPlaces()...)))
})

// ownInHome is a place in the home that OpenCode takes files from: those of its own there, and
// what it asks about the directory that they are in.
type ownInHome struct {
	edits, outside textKind
	// editsBy and outsideBy are the rules for every agent that are about them, nil until they
	// are looked for.
	editsBy, outsideBy []int
}

// ownFiles are the files that OpenCode goes by, as they are asked about: those of a project by
// one name, and those of the home.
type ownFiles struct {
	here   textKind
	inHome []*ownInHome
}

func (own *ownFiles) add(edits, outside textKind) {
	own.inHome = append(own.inHome, &ownInHome{edits: edits, outside: outside})
}

func (own *ownFiles) folded(fold bool) *ownFiles {
	own.here = own.here.folded(fold)
	for _, one := range own.inHome {
		one.edits, one.outside = one.edits.folded(fold), one.outside.folded(fold)
	}
	return own
}

// ownFilesFromHere are those of them by the names they have where OpenCode is opened.
func (c openCodeConfig) ownFilesFromHere() *ownFiles {
	own := &ownFiles{here: inTurn(c.upTheProject(), openCodeOwn())}
	in := func(dir string, places []openCodePlace) {
		for _, p := range places {
			for _, name := range p.names {
				at := text(dir + "/" + name)
				own.add(inTurn(at, p.here), inTurn(at, text("*")))
				if p.under != nil {
					own.add(inTurn(at, aPath(), p.under), inTurn(at, aPath(), text("*")))
				}
			}
		}
	}
	in(c.client.HomeIn(c.env), openCodePlaces())
	in(c.env.Home, openCodeSkillPlaces())
	return own.folded(c.anyCase)
}

// letsOwnFiles is the rule by which rules let the agent write a file that OpenCode goes by:
// code it loads, the rules it goes by, or what is told to an agent.
//
// Of a project those are in every directory from the root of the repository down to where it
// is opened, and a rule is about their names from there. One that is not in the project is
// matched by its whole path, and is asked about by the directory it is in as well. For an agent
// both are asked of one list, everybody's rules and its own behind them, so that either of the
// two can be let by the other's.
func (c openCodeConfig) letsOwnFiles(rules []openCodeRule) (openCodeRule, bool) {
	if c.ready == nil {
		c.ready = newReadyOnce()
	}
	return c.letsFiles("edit", rules, &c.ready.own, c.ownFilesFromHere)
}

// letsFiles is the rule by which rules let action, which is to write or to read, be done with one
// of files, which made has the first time that they are asked for.
func (c openCodeConfig) letsFiles(action string, rules []openCodeRule, files **ownFiles, made func() *ownFiles) (openCodeRule, bool) {
	edits, outside := c.ruling(rules, action), c.ruling(rules, "external_directory")
	if len(edits.allows) == 0 && len(outside.allows) == 0 {
		return openCodeRule{}, false
	}
	if *files == nil {
		*files = made()
	}
	for i, rule := range edits.allows {
		if edits.isAbout(i, (*files).here) && edits.leavesOf(i, (*files).here) {
			return rule, true
		}
	}
	for _, own := range (*files).inHome {
		mine, theirs := edits.about(own.edits), outside.about(own.outside)
		if len(mine) == 0 && len(theirs) == 0 {
			continue // and what everybody's rules let by themselves was asked about before
		}
		if edits.before != nil && own.editsBy == nil {
			own.editsBy = edits.before.about(own.edits)
		}
		if outside.before != nil && own.outsideBy == nil {
			own.outsideBy = outside.before.about(own.outside)
		}
		around, let := outside.leavesAny(theirs, own.outsideBy, own.outside)
		if !let {
			continue
		}
		if rule, ok := edits.leavesAny(mine, own.editsBy, own.edits); ok {
			return around.orRather(rule), true
		}
	}
	return openCodeRule{}, false
}

// leavesAny is the last rule that lets a text of kind, of those of r at mine and of the ones
// before all of r at theirs.
func (r ruling) leavesAny(mine, theirs []int, kind textKind) (openCodeRule, bool) {
	for _, i := range mine {
		if r.leavesOf(i, kind) {
			return r.allows[i], true
		}
	}
	if r.before != nil {
		for _, i := range theirs {
			if r.before.leavesOf(i, kind, r.asks) {
				return r.before.allows[i], true
			}
		}
	}
	return openCodeRule{}, false
}

// orRather is the one of two rules that let something together which a row is about: edits, but
// where that is one for everybody, or of the person's own, and the other one is not.
func (rule openCodeRule) orRather(edits openCodeRule) openCodeRule {
	mine := func(rule openCodeRule) bool { return rule.file == nil || !rule.file.project }
	if edits.agent == "" && rule.agent != "" || mine(edits) && !mine(rule) {
		return rule
	}
	return edits
}

// upTheProject is the way from where OpenCode is opened to any directory above that is in the
// same repository, and nothing for that one itself.
func (c openCodeConfig) upTheProject() textKind {
	ways := []string{""}
	if root := c.reads.dirHolding(c.wd, ".git"); root != "" {
		for dir := c.wd; dir != root; dir = filepath.Dir(dir) {
			ways = append(ways, ways[len(ways)-1]+"../")
		}
	}
	return oneOfTexts(ways...)
}

// anEnvFile is a file of the kind OpenCode asks about by itself: .env, or that and the name of
// what it is for.
//
// Not every rule that lets one be read is about them: `src/*` is about a directory and `*.md`
// about documents, and there can be a .env in the one as a .env.md is of the other. A rule
// that is has a wildcard where the directory is, and one where the name is or one that people
// give such a file, or it says what they begin with.
var anEnvFile = sync.OnceValue(func() textKind {
	anywhere := oneOf(nil, inTurn(maybe(anything, byWildcardOrSlash), text("/")))
	dot, e := text("."), text("e")
	dot[0].by, e[0].by = byItself, byItself
	return oneOf(
		inTurn(anywhere, text(".env"), oneOf(nil, inTurn(text("."), oneOf(some(notSlash, byWildcard),
			oneOfTexts("local", "development", "dev", "test", "staging", "production", "prod",
				"development.local", "test.local", "staging.local", "production.local"))))),
		inTurn(oneOf(nil, aPath()), dot, e, text("nv"), oneOf(nil, inTurn(text("."), aName()))),
	)
})

// noValues are the names of the ones that are there to be read, and hold no value.
var noValues = []string{"*.example", "*.sample", "*.template", "*.dist"}

func (c openCodeConfig) letsEnvFiles(rules []openCodeRule) (openCodeRule, bool) {
	r := c.ruling(rules, "read")
	if len(r.allows) == 0 {
		return openCodeRule{}, false
	}
	but := make([]glob, len(noValues))
	for i, name := range noValues {
		but[i] = globOf(name, r.fold)
	}
	return r.leaves(anEnvFile(), anyRule, but...)
}
