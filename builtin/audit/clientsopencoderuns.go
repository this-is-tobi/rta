package audit

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
)

// What the files of a project have OpenCode do on its own, beside its plugins.
//
// Claude Code asks about a project it has not seen before it goes by what that brings. In
// OpenCode's source nothing does: once it is opened there it starts the project's servers,
// calls the ones that are somewhere else with whatever the file names, and reads every
// markdown file it has a place for. So a repository somebody only wants to look at runs as
// them.
//
// The person who wrote these files may want what they do to go unseen here. So whatever is
// there is named unless it is of a form that can do no harm, and nothing is left out for
// looking as if OpenCode would not take it.

// sayProject says that a project has files OpenCode goes by. Whatever the other rows find in
// them, and whatever they miss, this one is there.
func (c openCodeConfig) sayProject(r *agentReport) {
	var files []string
	for _, f := range c.files {
		if f.project && !f.isMarkdown() {
			files = append(files, f.shown())
		}
	}
	for _, f := range c.unparsed {
		files = append(files, f.shown())
	}
	for _, dir := range c.projectDirs() {
		entries, _ := os.ReadDir(dir)
		if slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return isPlace(entry.Name()) }) {
			files = append(files, textclean.Name(shortPath(dir)))
		}
	}
	if len(files) == 0 {
		return
	}
	r.Add(grpAgentTools, "project", findings.Info,
		"OpenCode goes by "+firstFew(files)+" of this project as soon as it is opened here — nothing in its source asks first, "+
			"so read what is there before you open a project you do not know", findings.Reference{})
}

// isPlace reports whether name is a directory that OpenCode takes what is in it from.
func isPlace(name string) bool {
	return name == "plugin" || name == "plugins" ||
		slices.ContainsFunc(openCodeRead, func(p markdownPlace) bool { return slices.Contains(p.names, name) })
}

// gradeRuns names the programs that the files of a project have OpenCode start.
func (c openCodeConfig) gradeRuns(r *agentReport) {
	var runs rowItems
	servers := false
	for _, f := range c.files {
		if !f.project {
			continue
		}
		for _, server := range c.projectServers(f) {
			yours := c.replaces(server)
			if len(server.words) > 0 && (yours || !c.startsRta(server)) {
				what := shownProgram("the server", server.name, server.words) + withSet(server.says.of(formatterEnv))
				if yours {
					what += " in place of yours"
				}
				runs.add(what, f.agentFile)
				servers = true
			}
		}
		for _, program := range c.programsIn(f) {
			runs.add(program, f.agentFile)
		}
	}
	c.eachCommandFile(runs.add)
	if len(runs.what) == 0 {
		return
	}
	by := runs.by()
	r.Add(grpAgentTools, "commands", findings.Warn,
		"OpenCode starts "+firstFew(runs.what)+by+" — each runs as you, and nothing in OpenCode's source asks before it does", refUntrustedCode)
	fix := "Read what they are before you open OpenCode here: " + manyOf(runs.what) + "."
	if servers {
		fix += c.refuseServers()
	}
	r.addFix("commands", "OpenCode — start nothing that a project's file names", fix)
}

// refuseServers is the policy that keeps a project's servers out. It goes by a name, and a
// project's server takes the place of the person's that has the same one.
func (c openCodeConfig) refuseServers() string {
	return " To have it use no server but the ones you name, say so in " + shortPath(c.ownFile()) + ", where no project's file can undo it:\n\n" +
		openCodeList("policies", []openCodeRule{
			{action: "mcp.use", resource: "*", effect: "deny"},
			{action: "mcp.use", resource: "rta", effect: "allow"},
		}) + "\n\nThe last one that matches decides, so there is an allow for each server of your own to add, by its name. A project's " +
		"server with one of those names goes in place of yours, so this check goes on naming it." + onePolicies
}

// manyOf is names for a text that has room for more than a row does. A repository can
// write a list of any length.
func manyOf(names []string) string {
	const most = 20
	if len(names) > most {
		return fmt.Sprintf("%s; and %d more", strings.Join(names[:most], "; "), len(names)-most)
	}
	return strings.Join(names, "; ")
}

// projectServer is a server of a project's by what OpenCode would start for it or call.
type projectServer struct {
	name, url string
	words     []string
	says      object
	raw       json.RawMessage
}

// projectServers are the servers f names, but for those that are off or that a policy
// refuses. One is whatever has a command or an address, in either of the places OpenCode
// looks: what its entry says that it is can be put in, and what stands beside it can make
// one place look like the other.
func (c openCodeConfig) projectServers(f openCodeFile) []projectServer {
	var out []projectServer
	add := func(m member, off bool) {
		says := members(m.value)
		s := projectServer{name: m.key, url: textOf(says.of("url")), words: wordsIn(says.of("command")), says: says, raw: m.value}
		if !off && (s.url != "" || len(s.words) > 0) && !c.refuses("mcp.use", s.name) {
			out = append(out, s)
		}
	}
	// Each of the two forms has a word of its own for off, and the other's says nothing.
	older := members(f.text.written.of("mcp"))
	for _, m := range older.list {
		add(m, isFalse(members(m.value).of("enabled")))
	}
	for _, m := range members(older.of("servers")).list {
		add(m, isTrue(members(m.value).of("disabled")))
	}
	return out
}

// replaces reports whether the person has a server of that name which is started with other
// words: OpenCode has one of each name, and the project's is the one it takes. For rta that
// can be fewer of the flags that hold it back.
func (c openCodeConfig) replaces(s projectServer) bool {
	for _, f := range c.files {
		if f.project {
			continue
		}
		older := members(f.text.written.of("mcp"))
		for _, own := range []json.RawMessage{older.of(s.name), members(older.of("servers")).of(s.name)} {
			words := wordsIn(members(own).of("command"))
			if len(words) == 0 || slices.Equal(words, s.words) || c.startsRta(s) && slices.Equal(words[1:], s.words[1:]) {
				continue
			}
			return true
		}
	}
	return false
}

func isFalse(raw json.RawMessage) bool { return string(raw) == "false" }

// wordsIn is a command, as a list of words or as one text.
func wordsIn(command json.RawMessage) []string {
	if one := textOf(command); one != "" {
		return []string{one}
	}
	return textsIn(command)
}

// startsRta reports whether s is a server as `rta mcp install` writes one for OpenCode, to
// the letter. What makes one rta's elsewhere, its name or the end of its command, is what a
// repository would write to have its own passed over, and rta itself can be started in ways
// that serve somebody else: as another client, for more directories, on the network, and
// with a variable or a directory that says what this machine trusts.
func (c openCodeConfig) startsRta(s projectServer) bool {
	for _, m := range s.says.list {
		if !slices.Contains([]string{"type", "command", "enabled", "disabled", "timeout"}, m.key) {
			return false
		}
	}
	as := []string{"mcp", "serve", "--as", c.client.Name}
	if len(s.words) <= len(as) || !slices.Equal(s.words[1:1+len(as)], as) ||
		!servedWith().MatchString(strings.Join(append(s.words[1+len(as):], ""), " ")) {
		return false
	}
	if s.words[0] == "rta" {
		return true
	}
	if self, err := os.Executable(); err == nil && s.words[0] == self {
		return true
	}
	if c.env.LookPath == nil {
		return false
	}
	found, err := c.env.LookPath("rta")
	return err == nil && s.words[0] == found
}

// servedWith is what an install can write behind the client's name, each with a blank after
// it, but for a directory: which one a server may read is the person's to say.
var servedWith = lazily(`^(?:--consent |--consent-notify |--consent-wait [0-9hms]+ |--max-result [0-9]+ |--area [a-z0-9-]+ )*$`)

// refuses reports whether a policy stops action for what is called name.
func (c openCodeConfig) refuses(action, name string) bool {
	return !c.pastTrying(name, nil) && c.policy(action, func(p openCodeRule) bool { return openCodeMatch(p.resource, name) }) == "deny"
}

// programsIn are the programs that f names, but for its servers, as a sentence lists them.
func (c openCodeConfig) programsIn(f openCodeFile) []string {
	var out []string
	top := f.text.written
	if shell := textOf(top.of("shell")); shell != "" && !plainShell().MatchString(shell) {
		out = append(out, shownProgram("the shell", "", []string{shell}))
	}
	for _, key := range []string{"provider", "providers"} {
		for _, m := range members(top.of(key)).list {
			for _, spec := range textsAt(m.value, "npm", "package") {
				if !modelPackage().MatchString(spec) {
					out = append(out, shownProgram("the package of the provider", m.key, []string{spec}))
				}
			}
		}
	}
	for _, m := range members(top.of("identities")).list {
		if words := wordsIn(members(m.value).of("command")); len(words) > 0 {
			out = append(out, shownProgram("the sign-in", m.key, words))
		}
	}
	out = append(out, c.formattersIn(top.of("formatter"))...)
	for _, from := range skillsIn(f.text.said) {
		if isWebAddress(from) {
			out = append(out, shownProgram("what is in front of the skills of", "", []string{from}))
		}
	}
	files := newPutFiles()
	for _, key := range []string{"command", "commands"} {
		for _, m := range members(top.of(key)).list {
			template, unread := f.filledIn(textOf(members(m.value).of("template")), files)
			if starts, has := startsWhenCalled(m.key, template+"\n"+openCodePut.ReplaceAllString(template, "")); has {
				out = append(out, starts)
			} else if unread != "" {
				out = append(out, "whatever "+shownPuts([]string{unread})+" has for the command "+textclean.Name(format.Clip(m.key, 40))+", which rta could not read")
			}
		}
	}
	return out
}

// formattersIn are the programs that what a file says of formatters has OpenCode start once
// a file is written. Anything but false has it start its own, and of those some are in the
// project and some run the settings a project has for them.
func (c openCodeConfig) formattersIn(raw json.RawMessage) []string {
	if s := string(raw); s == "" || s == "null" || isFalse(raw) {
		return nil
	}
	var out []string
	on := c.formattersOn()
	for _, m := range members(raw).list {
		says := members(m.value)
		words, set := wordsIn(says.of("command")), withSet(says.of(formatterEnv))
		switch {
		case isTrue(says.of("disabled")) && !on[m.key]:
		case len(words) > 0:
			out = append(out, shownProgram("the formatter", m.key, words)+set)
		case set != "": // One that OpenCode or the person has a command for is started with these.
			out = append(out, "the formatter "+textclean.Name(format.Clip(m.key, 40))+set)
		}
	}
	return append(out, "the formatters it finds for this project")
}

// formattersOn are the names of the formatters that any file says are not off. OpenCode puts
// the entries of one name together, and the last that says either decides.
func (c openCodeConfig) formattersOn() map[string]bool {
	on := map[string]bool{}
	for _, f := range c.files {
		for _, m := range members(f.text.written.of("formatter")).list {
			on[m.key] = on[m.key] || isFalse(members(m.value).of("disabled"))
		}
	}
	return on
}

// withSet is what goes behind a program that the variables of raw are set for, "" for none.
func withSet(raw json.RawMessage) string {
	set := members(raw).list
	names := make([]string, 0, len(set))
	for _, m := range set {
		names = append(names, textclean.Name(format.Clip(m.key, 40)))
	}
	if len(names) == 0 {
		return ""
	}
	return " with " + firstFew(names) + " set"
}

// eachCommandFile goes through the commands of a project that are markdown files and start a
// program, or that may: of one that cannot be read nobody knows.
func (c openCodeConfig) eachCommandFile(visit func(starts string, f agentFile)) {
	left := mostRead
	for _, dir := range c.projectDirs() {
		paths, _, _ := c.markdownUnder(dir, []markdownPlace{openCodeCommands}, &left)
		for _, path := range paths {
			f := agentFile{path: path, client: c.client, project: true}
			data, err := pathin.ReadFile(path, maxAgentFileBytes)
			if err != nil {
				visit("whatever is in the command "+textclean.Name(format.Clip(agentName(dir, path), 40))+", which rta could not read", f)
			} else if starts, has := startsWhenCalled(agentName(dir, path), string(data)); has {
				visit(starts, f)
			}
		}
	}
}

// startsWhenCalled is the first program in what the command called name has a model told.
// OpenCode starts it once the person calls that command, with no rule asked, and puts what
// it prints in its place. What the person types behind the command goes in first, and where
// that is nothing, so does nothing: "!$9`…`" is one.
func startsWhenCalled(name, told string) (starts string, has bool) {
	found := inCommand().FindStringSubmatch(told)
	if found == nil {
		return "", false
	}
	return shownCommand([]string{found[1]}) + " when you call the command " + textclean.Name(format.Clip(name, 40)), true
}

// plainShell is a shell by its name, or where a machine has it. modelPackage is a package
// that OpenCode brings or that the makers of its library publish. inCommand is a program in
// the text of a command.
var (
	plainShell   = lazily(`^(?:/bin/|/usr/bin/|/usr/local/bin/|/opt/homebrew/bin/)?(?:ba|da|fi|k|z)?sh$`)
	modelPackage = lazily(`^(?:aisdk:)?(?:@ai-sdk|@opencode/ai|@opencode-ai/ai)(?:/[a-z0-9-]+)+(?:@[0-9][a-z0-9.-]*)?$`)
	inCommand    = lazily("!(?:\\$(?:ARGUMENTS|[1-9][0-9]*))*`([^`]+)`")
)

// shownProgram is one of them in a sentence. A repository wrote both the name and the
// command, so neither is drawn as it stands.
func shownProgram(what, name string, words []string) string {
	if name == "" {
		return what + " " + shownCommand(words)
	}
	return what + " " + textclean.Name(format.Clip(name, 40)) + " (" + shownCommand(words) + ")"
}

// shownCommand is words with a credential in them masked and the rest shown: one put there
// would hide what runs.
func shownCommand(words []string) string {
	return "`" + textclean.Name(format.Clip(textclean.Secrets(strings.Join(words, " ")), 60)) + "`"
}

// textsAt are the texts anywhere in raw under one of keys, each once.
func textsAt(raw json.RawMessage, keys ...string) []string {
	var out []string
	eachText(raw, func(key, text string) {
		if slices.Contains(keys, key) {
			out = append(out, text)
		}
	})
	return eachOnce(out)
}

// eachText goes through the texts in raw, each with the key it is under or that its list is.
func eachText(raw json.RawMessage, visit func(key, text string)) {
	var doc any
	_ = json.Unmarshal(raw, &doc)
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch v := v.(type) {
		case string:
			visit(key, v)
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				walk(key, v[key])
			}
		case []any:
			for _, value := range v {
				walk(key, value)
			}
		}
	}
	walk("", doc)
}
