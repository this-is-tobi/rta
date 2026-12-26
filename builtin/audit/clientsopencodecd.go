package audit

import (
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// OpenCode's own files, once the agent can go to another directory.
//
// With the flag `machines` on there is a tool called `cd`, which moves a session. Into any
// directory of the project it asks nothing, and into one outside it asks what it asks of every
// other tool, about that directory. From then on a file of the project, and one below where the
// session is, goes by its name from there: `edit` is asked about `lint.ts` for the plugin that
// is .opencode/plugins/lint.ts where the session began. So a rule that names no file of
// OpenCode's own can be one for all of them, and one that asks about .opencode/* asks about
// nothing that an agent there writes.

const (
	openCodeFlags = "OPENCODE_FLAGS"
	openCodeCd    = "machines"
	// openCodeAll is every flag at once, by a file and by the variable.
	openCodeAll, openCodeAllHere = "all_flags", "all"
)

// saysOfCd is what a file says of the flag: by its name, and as one of all of them.
type saysOfCd struct {
	flag, all string
	// some is that the file has a word on flags at all: OpenCode goes by the last one that has,
	// as if no other had named one.
	some bool
}

func saysOfCdIn(top object) saysOfCd {
	raw := top.of("experimental")
	flags := members(raw)
	yesOrNo := func(key string) string {
		if said := string(flags.of(key)); said == "true" || said == "false" {
			return said
		}
		return ""
	}
	return saysOfCd{flag: yesOrNo(openCodeCd), all: yesOrNo(openCodeAll), some: raw != nil}
}

// cdOn is what has the flag on: file by the entry called key, or no file and a variable.
type cdOn struct {
	file *openCodeFile
	key  string
}

// givesCd is what gives the agent that tool. A file that has it off by its name is believed until
// a later one has a word on any flag, since every one of them can be on by then.
func (c openCodeConfig) givesCd() (by cdOn, on bool) {
	if c.env.Getenv != nil {
		for name := range strings.SplitSeq(c.env.Getenv(openCodeFlags), ",") {
			if name = strings.TrimSpace(name); name == openCodeCd || name == openCodeAllHere {
				return cdOn{key: openCodeFlags}, true
			}
		}
	}
	var flag, all cdOn
	off := false
	for i := range c.files {
		f := &c.files[i]
		switch {
		case f.cd.flag == "true":
			flag = cdOn{f, openCodeCd}
		case f.cd.flag == "false":
			flag, off = cdOn{}, true
		case f.cd.some:
			off = false
		}
		switch f.cd.all {
		case "true":
			all = cdOn{f, openCodeAll}
		case "false":
			all = cdOn{}
		}
	}
	if flag.file == nil && !off {
		flag = all
	}
	return flag, flag.file != nil
}

// deniesAll reports whether the rules deny the action whatever it is about. OpenCode leaves a
// tool out then, and that is all a rule can do about one that asks nothing.
func (r ruling) deniesAll() bool {
	return !r.others && (r.clears || r.before != nil && r.before.deniesAll())
}

// letsOwnFilesFromAnywhere is letsOwnFiles for an agent that can go to another directory first.
func (c openCodeConfig) letsOwnFilesFromAnywhere(rules []openCodeRule) (openCodeRule, bool) {
	if c.ready == nil {
		c.ready = newReadyOnce()
	}
	if c.ruling(rules, "cd").deniesAll() {
		return openCodeRule{}, false
	}
	return c.letsFiles("edit", rules, &c.ready.anywhere, c.ownFilesFromAnywhere)
}

// ownFilesFromAnywhere are the names that OpenCode's own files have from any directory: every
// end of the way to one, behind as many `../` as there are directories to leave.
func (c openCodeConfig) ownFilesFromAnywhere() *ownFiles {
	root := c.reads.dirHolding(c.wd, ".git")
	if root == "" {
		root = c.wd
	}
	above, below := dirsOf(root), []textKind{}
	if rel, err := filepath.Rel(root, c.wd); err == nil && rel != "." {
		below = dirsOf(rel)
	}
	up := text("../")
	own := &ownFiles{here: oneOf(
		inTurn(again(up), oneOf(inTurn(anyRunOf(below), openCodeOwn()), endOfOwn())),
		// And from outside, by the way down to the project.
		inTurn(up, again(up), oneEndOf(above), oneBeginningOf(below), openCodeOwn()),
	).folded(c.anyCase)}
	in := func(dir string, places []openCodePlace) {
		way := dirsOf(dir)
		for i := range len(way) + 1 {
			from := inTurn(append([]textKind{text("/")}, way[:i]...)...)
			own.add(inTurn(append(way[i:], filesIn("", places))...), inTurn(from, text("*")))
		}
		for _, p := range places {
			for _, name := range p.names {
				from := text(dir + "/" + name)
				own.add(p.here, inTurn(from, text("*")))
				if p.under != nil {
					own.add(oneOf(p.under, inTurn(aPath(), p.under)), inTurn(from, oneOf(nil, aPath()), text("*")))
				}
			}
		}
	}
	in(c.client.HomeIn(c.env), openCodePlaces())
	for _, dir := range []string{".claude", ".agents"} {
		in(filepath.Join(c.env.Home, dir), []openCodePlace{openCodeSkillsIn("skills/")})
	}
	return own.folded(c.anyCase)
}

// endOfOwn is what is left of the name of one of them from inside of the directory that
// OpenCode has them in.
func endOfOwn() textKind {
	kinds := []textKind{filesIn("", openCodePlaces())}
	for _, p := range openCodePlaces() {
		kinds = append(kinds, p.here)
		if p.under != nil {
			kinds = append(kinds, p.under, inTurn(aPath(), p.under))
		}
	}
	return oneOf(kinds...)
}

// dirsOf are the directories of path, each with the slash behind it.
func dirsOf(path string) []textKind {
	var out []textKind
	for dir := range strings.SplitSeq(path, "/") {
		if dir != "" {
			out = append(out, text(dir+"/"))
		}
	}
	return out
}

// anyRunOf is some of parts that stand one behind another, or none, oneEndOf the last of them,
// and oneBeginningOf the first.
func anyRunOf(parts []textKind) textKind       { return someInTurn(parts, true, true) }
func oneEndOf(parts []textKind) textKind       { return someInTurn(parts, true, false) }
func oneBeginningOf(parts []textKind) textKind { return someInTurn(parts, false, true) }

func someInTurn(parts []textKind, fromAny, toAny bool) textKind {
	end := 1
	for _, p := range parts {
		end += len(p) + 1
	}
	next := func(at int) textPart {
		if toAny {
			return textPart{fork: []int{1, end - at}}
		}
		return textPart{fork: []int{1}}
	}
	out := textKind{next(0)}
	for i, p := range parts {
		if fromAny && i > 0 {
			out[0].fork = append(out[0].fork, len(out))
		}
		out = append(out, p...)
		out = append(out, next(len(out)))
	}
	return out
}

// gradeCd reports that the agent can write OpenCode's own files from another directory. It has
// a row of its own beside the one for what a rule lets by their own names: a rule for those is
// no answer to this one.
func (c openCodeConfig) gradeCd(r *agentReport) {
	by, on := c.own().givesCd()
	rule, open := openCodeRule{}, false
	if on {
		rule, open = c.own().lettingAny(openCodeConfig.letsOwnFilesFromAnywhere)
		open = open && (rule.file != nil || by.file != nil || c.here && !c.guessed)
	}
	if !open {
		if by, on = c.givesCd(); !on {
			return
		}
		// A project that has the tool on opens what the person's own rules leave to OpenCode.
		if rule, open = c.lettingAny(openCodeConfig.letsOwnFilesFromAnywhere); !open || by.file == nil && rule.file == nil {
			return
		}
	}
	turnsOn, lets, off := "the variable "+openCodeFlags, "and nothing asks before the agent writes", "Take it out of "+openCodeFlags
	if by.file != nil {
		turnsOn = "`" + by.key + "` in " + by.file.ofProject()
		off = "Take `" + by.key + "` out of \"experimental\" in " + by.file.shown()
	}
	if rule.file != nil {
		lets = "and " + rule.by() + " lets the agent write"
	}
	r.Add(grpAgentTools, "cd tool", findings.Warn, strings.TrimSuffix(turnsOn, ",")+" gives the agent a tool that takes it to any directory of the project without asking, "+
		"and from there a rule is about another name — `.opencode/plugins/lint.ts` is `lint.ts` — "+lets+" OpenCode's own files by one of those", refExcessivePriv)
	r.addFix("cd", "OpenCode — keep the agent where it was started",
		off+". Or have a rule deny the tool, which takes it from the agent, at the end of \"permissions\" in "+shortPath(c.ownFile())+":\n\n"+
			openCodeList("permissions", []openCodeRule{{action: "cd", resource: "*", effect: "deny"}})+
			"\n\nA rule that asks about `cd` does nothing, since the tool asks for no permission inside of the project. The rules of a project and "+
			"those of an agent go after yours, so one there that allows `cd`, or everything, gives it back.")
}

// takesBack leaves out what says that the flag is off.
func (s *saysOfCd) takesBack() {
	if s.flag != "true" {
		s.flag = ""
	}
	if s.all != "true" {
		s.all = ""
	}
}
