package audit

import (
	"encoding/json"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// The code that can stand in front of a markdown file OpenCode reads.
//
// Its reader of what is there takes JavaScript as well as YAML, and evaluates it. No other
// client does, so the person's own files are looked at too: a skill is a thing people fetch.

// openCodeCommands and openCodeRead are the places of a directory of OpenCode's that have
// commands, and all of those whose markdown files it reads. It passes over no directory
// where it looks for commands.
var (
	openCodeCommands = markdownPlace{names: []string{"command", "commands"}, under: true, any: true}
	openCodeSkills   = markdownPlace{names: []string{"skill", "skills"}, under: true}
	openCodeRead     = append(slices.Clone(openCodeAgentDirs), openCodeCommands, openCodeSkills)
)

const (
	// mostRead is as many files and directories as are looked at for this, in all the places
	// together: a repository can name one place any number of times.
	mostRead = 10_000
	// maxLanguageBytes is more than the first line of a file has that says a language.
	maxLanguageBytes = 4 << 10
)

// gradeFronts names the markdown files that have code in front.
func (c openCodeConfig) gradeFronts(r *agentReport) {
	var code, refused []string
	past, left := "", mostRead
	look := func(dir string, places []markdownPlace) {
		paths, closed, all := c.markdownUnder(dir, places, &left)
		if !all && past == "" {
			past = dir
		}
		// What this account cannot list, OpenCode cannot either.
		for _, path := range closed {
			if c.reads.asksAHost(path, c.named...) != nil {
				refused = append(refused, textclean.Name(shortPath(path)))
			}
		}
		for _, path := range paths {
			if c.runsInFront(path) {
				code = append(code, textclean.Name(shortPath(path)))
			}
		}
	}
	for _, dir := range c.readDirs() {
		look(dir, openCodeRead)
	}
	skills, theirs := c.skillDirs()
	c.named = theirs
	for _, dir := range skills {
		look(dir, []markdownPlace{{names: []string{"."}, under: true}})
	}
	if len(refused) > 0 {
		slices.Sort(refused)
		r.AddUnchecked(grpAgentTools, "markdown", "not looked at: "+firstFew(slices.Compact(refused))+", on another host or by a way "+
			"that rta does not follow — OpenCode goes there, and runs the code that a file can have in front", findings.Reference{})
	}
	if past != "" {
		r.AddUnchecked(grpAgentTools, "markdown", "not looked at: what is past the first "+findings.Plural(mostRead, "file")+", from "+
			textclean.Name(shortPath(past))+" on — OpenCode runs the code that one can have in front", findings.Reference{})
	}
	if len(code) == 0 {
		return
	}
	slices.Sort(code)
	code = slices.Compact(code)
	r.Add(grpAgentTools, "markdown", findings.Fail,
		firstFew(code)+" begins with JavaScript, and OpenCode runs that to read the file, as you and with nobody asked — "+
			"no agent, command or skill needs any, and other clients read past it", refUntrustedCode)
	r.addFix("markdown", "OpenCode — take the code out from in front of a markdown file",
		"Do not open OpenCode where it reads "+firstFew(code)+" before you know who wrote that and what it does. What says what an agent, "+
			"a command or a skill is goes between two lines of `---` with no word behind the first, as YAML.")
}

// runsInFront reports whether OpenCode runs what stands in front of the file at path. A
// first line with no end to it is no line anybody wrote.
func (c openCodeConfig) runsInFront(path string) bool {
	f, err := c.reads.open(path, c.named...)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head, err := io.ReadAll(io.LimitReader(f, maxLanguageBytes))
	if err != nil {
		return false
	}
	language, _, has := languageInFront(head)
	return has && (language == "js" || language == "javascript" || len(head) == maxLanguageBytes && !strings.Contains(string(head), "\n"))
}

// readDirs are the directories OpenCode has to itself, the person's own and a project's.
func (c openCodeConfig) readDirs() []string {
	return append([]string{c.client.HomeIn(c.env)}, c.projectDirs()...)
}

// skillDirs are where it reads skills from beside those, each once: the ones of other
// clients, where OpenCode is there to read them, and the ones its files name, named being those
// of the person's own files.
func (c openCodeConfig) skillDirs() (dirs, named []string) {
	had := map[string]bool{}
	add := func(dir string) {
		if !had[dir] {
			had[dir], dirs = true, append(dirs, dir)
		}
	}
	beside := func(dir string) {
		add(filepath.Join(dir, ".claude", "skills"))
		add(filepath.Join(dir, ".agents", "skills"))
	}
	if c.here {
		beside(c.env.Home)
	}
	if c.here || len(c.files) > 0 {
		for _, dir := range c.projectDirs() {
			beside(filepath.Dir(dir))
		}
	}
	for _, f := range c.files {
		for _, from := range skillsIn(f.text.said) {
			rest, inHome := strings.CutPrefix(from, "~/")
			switch {
			case inHome:
				from = filepath.Join(c.env.Home, rest)
			case filepath.IsAbs(from):
				from = filepath.Clean(from)
			default:
				// An address as well: one OpenCode cannot read as one is a directory to it.
				from = filepath.Join(c.wd, from)
			}
			if add(from); !f.project {
				named = append(named, from)
			}
		}
	}
	return dirs, named
}

// skillsIn are the directories and the addresses a file has OpenCode take skills from, in
// today's form or the older one. What is no text there is left out, and the others hold.
func skillsIn(top object) []string {
	list := top.of("skills")
	older := members(list)
	return slices.Concat(textsIn(list), textsIn(older.of("paths")), textsIn(older.of("urls")))
}

// textsIn are the texts of the list raw is, none for anything else.
func textsIn(raw json.RawMessage) []string {
	var entries []any
	_ = json.Unmarshal(raw, &entries)
	var out []string
	for _, entry := range entries {
		if text, ok := entry.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// isWebAddress reports whether OpenCode takes s for an address on the web, by its scheme
// alone. As a browser reads one: a blank in front is nothing, and neither is the end of a
// line anywhere, and what is wrong behind the scheme is put right.
func isWebAddress(s string) bool {
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	s = strings.ToLower(strings.TrimLeftFunc(s, func(r rune) bool { return r <= ' ' }))
	return strings.HasPrefix(s, "http:") || strings.HasPrefix(s, "https:")
}
