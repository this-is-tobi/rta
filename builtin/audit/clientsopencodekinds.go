package audit

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// The three things that OpenCode's rules are asked about, each as the texts it is made of:
// commands that can be any other, files that OpenCode goes by, and files of the kind it asks
// about by itself.

// oneCommand is any command. What has nothing in it but blanks is none.
var oneCommand = sync.OnceValue(func() textKind {
	return inTurn(maybe(anything, byAny), textKind{{is: notBlank}}, maybe(anything, byAny))
})

// givenAnything are the commands that make rule one for any of them, nil where it is not of
// that kind: what an interpreter is given, or what stands in front of the words that a
// pattern ends in, which the command then has at its end and need not heed.
func givenAnything(rule openCodeRule) textKind {
	whatever := maybe(anything, byAny)
	first := textKind{{is: notBlank, by: byWildcard}}
	switch {
	case interpreterIn(rule) != "":
		return inTurn(whatever, first, whatever)
	case strings.HasPrefix(rule.resource, "*"):
		return inTurn(first, whatever)
	case strings.HasPrefix(rule.resource, "?"):
		// Nothing that begins like that is about one program, until a word has a letter in it.
		return inTurn(some(notBlank, byWildcard), oneOf(nil, inTurn(text(" "), whatever)))
	}
	return nil
}

// startsAnything is an interpreter that is given anything, for the rules that let one be in a
// pattern no program is named in: `b?sh *` and `/bin/*sh *` do, and so does `p* *`. It can be
// started by its path or behind env, and have words that begin with a dash first. What it is
// given has to stand where the pattern has a wildcard: `python3 -m pytest *` says what runs.
var startsAnything = sync.OnceValue(func() textKind {
	names := slices.DeleteFunc(slices.Clone(anyShellProgram), func(name string) bool { return strings.HasPrefix(name, "python") })
	python := inTurn(text("python"), maybe(ofAVersion, byAny))
	flags := again(inTurn(text(" -"), maybe(notBlank, byAny)))
	return inTurn(oneOfTexts("", "/bin/", "/usr/bin/", "/usr/local/bin/", "/opt/homebrew/bin/", "env ", "/usr/bin/env "),
		oneOf(python, oneOfTexts(names...)), flags, text(" "), textKind{{is: notBlank, by: byWildcard}}, maybe(anything, byAny))
})

// letsShell is the rule by which rules let the agent run any command: one for all of
// them, one for an interpreter that is given anything, or one so wide that a command can
// be written for it.
func (c openCodeConfig) letsShell(rules []openCodeRule) (openCodeRule, bool) {
	r := c.ruling(rules, "shell")
	if rule, ok := r.leaves(oneCommand(), openCodeRule.everyCommand); ok {
		return rule, true
	}
	for i, rule := range r.allows {
		if given := givenAnything(rule); given != nil && (c.pastTrying(rule.resource, rules) || r.isAbout(i, given) && r.leavesOf(i, given)) {
			return rule, true
		}
	}
	return r.leaves(startsAnything(), anyRule)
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

// ownsInHome are all of those.
func (c openCodeConfig) ownsInHome() []*ownInHome {
	var out []*ownInHome
	add := func(dir string, places []openCodePlace) {
		for _, p := range places {
			for _, name := range p.names {
				at := text(dir + "/" + name)
				out = append(out, &ownInHome{edits: inTurn(at, p.here), outside: inTurn(at, text("*"))})
				if p.under != nil {
					out = append(out, &ownInHome{edits: inTurn(at, aPath(), p.under), outside: inTurn(at, aPath(), text("*"))})
				}
			}
		}
	}
	add(c.client.HomeIn(c.env), openCodePlaces())
	add(c.env.Home, openCodeSkillPlaces())
	for _, own := range out {
		own.edits, own.outside = own.edits.folded(c.anyCase), own.outside.folded(c.anyCase)
	}
	return out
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
	edits, outside := c.ruling(rules, "edit"), c.ruling(rules, "external_directory")
	if len(edits.allows) == 0 && len(outside.allows) == 0 {
		return openCodeRule{}, false
	}
	if c.ready.here == nil {
		c.ready.here, c.ready.inHome = inTurn(c.upTheProject(), openCodeOwn()).folded(c.anyCase), c.ownsInHome()
	}
	for i, rule := range edits.allows {
		if edits.isAbout(i, c.ready.here) && edits.leavesOf(i, c.ready.here) {
			return rule, true
		}
	}
	for _, own := range c.ready.inHome {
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
	if root := dirHolding(c.wd, ".git"); root != "" {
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
