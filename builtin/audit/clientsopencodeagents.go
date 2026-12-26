package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/goccy/go-yaml"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
)

// The agents that are markdown files, with their rules in front of what they are told.
//
// The rules of an agent go after the ones for all of them, so a file a project brings can
// have one of its agents run every command, whatever the person's own files ask.

// maxAgentFileBytes is more than anybody has an agent told: all of it goes to the model
// with every message. maxFrontBytes is more than anybody writes in front of that, and
// YAML takes far longer to read than to store. mostAgentFiles is as many files, or
// directories to look for them in, as one place is read for.
const (
	maxAgentFileBytes = 1 << 20
	maxFrontBytes     = 64 << 10
	mostAgentFiles    = 100
)

// readAgentFiles takes in the agents of every directory OpenCode reads, each after the
// configuration files that are in it, and says which it could not read.
func (c *openCodeConfig) readAgentFiles(r *agentReport) {
	var files []openCodeFile
	var unopened, unread []string
	configs := localFiles(c.client, c.env, c.wd)
	for i, config := range configs {
		for _, f := range c.files {
			if f.path == config.At {
				files = append(files, f)
			}
		}
		dir := filepath.Dir(config.At)
		if !hasAgents(config.Config) || i+1 < len(configs) && hasAgents(configs[i+1].Config) && filepath.Dir(configs[i+1].At) == dir {
			continue
		}
		left := mostAgentFiles
		paths, closed, all := c.markdownUnder(dir, openCodeAgentDirs, &left)
		for _, path := range closed {
			unopened = append(unopened, textclean.Name(shortPath(path)))
		}
		if !all {
			unread = append(unread, "what is past the first "+findings.Plural(mostAgentFiles, "file")+" of "+shortPath(dir))
		}
		for _, path := range paths {
			f := agentFile{label: c.client.Label, path: path, client: c.client, project: config.Place == aicli.InProject, reads: c.reads}
			data, err := c.reads.read(path, maxAgentFileBytes)
			if err != nil {
				unopened = append(unopened, textclean.Name(shortPath(path)))
				continue
			}
			front := frontIn(data)
			marked, none := withMarks([]byte(front.text), func(int) bool { return true })
			front.text = string(marked)
			says, plain, ok := front.read()
			file := openCodeFile{agentFile: f}
			if !plain {
				file.stop = front.stop()
			}
			switch {
			case none != "":
				f.reportHides(r, none)
				plain = false
			case !ok, config.Place == aicli.InProject && !plain && aboutAnAgent().MatchString(front.text):
				unread = append(unread, textclean.Name(shortPath(path)))
			}
			if ok {
				agent := c.agentOf(f, agentName(dir, path), says, plain)
				gradeSettings(r, f, agent.asSettings())
				file.agents, file.count = []openCodeAgent{agent}, len(agent.rules)
			}
			if ok || file.stop != nil {
				files = append(files, file)
			}
		}
	}
	c.files = files
	const goAfter = ", and those go after the ones for every agent"
	if len(unopened) > 0 {
		r.AddFailed(grpAgentTools, "agents", findings.Warn, "could not be read: "+firstFew(unopened)+
			" — nothing here grades the rules in front of an agent there"+goAfter, findings.Reference{})
	}
	if len(unread) > 0 {
		r.AddUnchecked(grpAgentTools, "agents", "not graded: "+firstFew(unread)+
			" — rta could not make out the rules in front of an agent there"+goAfter, findings.Reference{})
	}
}

// firstFew are names as one row has room for them.
func firstFew(names []string) string {
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + " and others"
	}
	return format.And(names)
}

// hasAgents reports whether config is in a directory that OpenCode looks for agents in,
// which is the person's own and the ones in a project that are named after it.
func hasAgents(config aicli.Config) bool {
	if config.Place == aicli.InProject {
		return filepath.Dir(config.Path) != "."
	}
	return config.Place == aicli.InHome && config.Path != "" && !config.NoServers
}

// openCodeAgentDirs are where the agents of a directory are, the ones it reads first in
// front.
var openCodeAgentDirs = []markdownPlace{{names: []string{"agent", "agents"}, under: true}, {names: []string{"mode", "modes"}}}

// markdownPlace is where OpenCode looks for markdown files, whether it looks in the
// directories under it as well, and whether in any of them or in none of passedOver.
type markdownPlace struct {
	names      []string
	under, any bool
}

// passedOver are directories that OpenCode goes into for no agent and no skill.
var passedOver = []string{"node_modules", ".git", ".venv", "venv", "__pycache__"}

// markdownUnder are the markdown files in places of dir, in the order OpenCode reads them,
// the directories that cannot be looked in, and whether that is all of them. Links are
// followed, as OpenCode follows them, and a repository can have one that leads to the root
// of the machine, so there is an end to what is looked at: left files and directories, of
// which it says how many are left then.
//
// Each place by itself: one can be a link to another where less of it is read.
func (c openCodeConfig) markdownUnder(dir string, places []markdownPlace, left *int) (found, closed []string, all bool) {
	for _, place := range places {
		seen := map[string]bool{}
		var here []string
		// real is where at is, "" for one that is still to be asked.
		type markdownDir struct{ at, real string }
		next := []markdownDir{}
		for _, name := range place.names {
			next = append(next, markdownDir{at: filepath.Join(dir, name)})
		}
		for len(next) > 0 {
			at, real := next[0].at, next[0].real
			next = next[1:]
			if real == "" {
				var err error
				real, err = c.reads.resolved(at, c.named...)
				if isRefused(err) {
					closed = append(closed, at)
				}
				if err != nil {
					continue
				}
			}
			if seen[real] {
				continue
			}
			seen[real] = true
			entries, err := c.reads.list(at, c.named...)
			if errors.Is(err, fs.ErrPermission) {
				closed = append(closed, at)
			}
			for _, entry := range entries {
				path := filepath.Join(at, entry.Name())
				info, err := c.reads.stat(path, c.named...)
				if isRefused(err) {
					closed = append(closed, path)
				}
				if err != nil || !place.any && slices.Contains(passedOver, entry.Name()) ||
					info.IsDir() && !place.under || !info.IsDir() && !c.isMarkdown(path) {
					continue
				}
				if *left <= 0 {
					return append(found, here...), closed, false
				}
				*left--
				if info.IsDir() {
					dir := markdownDir{at: path}
					if entry.Type()&fs.ModeSymlink == 0 {
						dir.real = filepath.Join(real, entry.Name())
					}
					next = append(next, dir)
				} else {
					here = append(here, path)
				}
			}
		}
		slices.Sort(here)
		found = append(found, here...)
	}
	return found, closed, true
}

// isMarkdown reports whether OpenCode takes the file at path for one. Its pattern goes by
// the machine: .MD is one where a name is the same in capitals.
func (c openCodeConfig) isMarkdown(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".md" || c.anyCase && strings.EqualFold(ext, ".md")
}

// agentName is what OpenCode calls the agent of the file at path that does not say so
// itself: where it is under the directory of agents in dir.
func agentName(dir, path string) string {
	under, err := filepath.Rel(dir, path)
	if err != nil {
		return filepath.Base(path)
	}
	_, name, _ := strings.Cut(under, "/")
	return strings.TrimSuffix(strings.ReplaceAll(name, `\`, "/"), ".md")
}

// openCodeToday are the words that only today's form of an agent has. A file with one of
// them is read by today's rules, and an older word beside it says nothing.
var openCodeToday = []string{"permissions", "request", "system", "disabled"}

// agentOf is the agent that says, in front of f, describes. Of a project's plain says that the
// two readers have it in one form alone (readPlain).
func (c openCodeConfig) agentOf(f agentFile, name string, says object, plain bool) openCodeAgent {
	agent := openCodeAgent{id: name}
	if says.of("name") != nil {
		_ = json.Unmarshal(says.of("name"), &agent.id)
	}
	older := !slices.ContainsFunc(openCodeToday, func(key string) bool { return says.of(key) != nil })
	if older {
		agent.off, agent.rules = isTrue(says.of("disable")), olderAgent(says)
	} else {
		agent.off, agent.rules = isTrue(says.of("disabled")), rulesIn(says.of("permissions"))
	}
	for i := range agent.rules {
		agent.rules[i].file, agent.rules[i].agent = &f, orElse(agent.id, noName)
	}
	c.fromHome(agent.rules)
	agent.maybe, agent.request = f.project && (!plain || !readsAgent(says, older)), says.of("request")
	agent.alone = f.project && (!plain || string(says.of("name")) == "null")
	return agent
}

// noName is what an agent is called here that has a name with nothing in it, so that its rules
// are not taken for the ones of every agent.
const noName = "(no name)"

// asSettings is what a of a file of its own sends with its requests, in the form a
// configuration file has it.
func (a openCodeAgent) asSettings() object {
	var top object
	if one, err := json.Marshal(map[string]any{a.id: map[string]any{"request": a.request}}); err == nil && a.request != nil {
		top.set("agents", one)
	}
	return top
}

// languageInFront is the word behind the dashes a markdown file begins with, which says what
// language stands between them and the next ones, and what follows that line. False for a
// file that begins with anything else.
func languageInFront(data []byte) (language, rest string, has bool) {
	const mark = '\ufeff'
	rest = string(data)
	for range 2 { // What reads the file leaves one out, and what reads the front another.
		rest = strings.TrimPrefix(rest, string(mark))
	}
	rest, has = strings.CutPrefix(rest, "---")
	if !has || strings.HasPrefix(rest, "-") {
		return "", "", false
	}
	language, rest, _ = strings.Cut(rest, "\n")
	// JavaScript has it that the mark is a blank as well.
	language = strings.TrimFunc(language, func(r rune) bool { return r == mark || unicode.IsSpace(r) })
	return strings.ToLower(language), rest, true
}

// markdownFront is what stands in front of the text of a markdown file, between two lines of
// dashes, in the language behind the first of them, and has that there is any.
type markdownFront struct {
	language, text string
	has            bool
	// again says that OpenCode reads it once more where it is no YAML, which it does for one
	// between two lines of nothing else.
	again bool
}

func frontIn(data []byte) markdownFront {
	language, rest, has := languageInFront(data)
	text, _, closes := strings.Cut("\n"+rest, "\n---")
	first, _, _ := strings.Cut(strings.TrimPrefix(string(data), "\ufeff"), "\n")
	return markdownFront{language, text, has, closes && strings.TrimSuffix(first, "\r") == "---"}
}

// aboutAnAgent is what says that a front has to do with what an agent may do or with which it
// is, in any way that YAML has to write one: with the letters by their numbers, or with a tag,
// which can stand for anything.
var aboutAnAgent = lazily(`(?im)permission|tool|mode(?:[^l]|$)|name|disable|(?:^|[\s\[{,:])!|\\(?:[xu]|\s*$)`)

// read is front as the object it is, whether it is one that OpenCode has in that form and no
// other, and whether it could be read at all. In YAML, or in JSON where it says so, and
// anything else is read by nobody here.
func (front markdownFront) read() (says object, plain, ok bool) {
	switch {
	case !front.has:
		return object{}, true, true
	case len(front.text) > maxFrontBytes:
		return object{}, false, false
	case front.language == "json":
		ok = json.Valid([]byte(front.text))
		return members([]byte(front.text)), ok, ok
	case !front.isYAML():
		return object{}, false, false
	}
	if says, plain = readPlain(front.text, front.again); plain {
		return says, true, true
	}
	says, ok = inYAML(front.text)
	return says, false, ok
}

func (front markdownFront) isYAML() bool {
	return slices.Contains([]string{"", "yaml", "yml"}, front.language)
}

// inYAML is front as the object it is to a reader of YAML.
func inYAML(front string) (object, bool) {
	// A carriage return by itself ends a line of YAML too.
	front = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(front)
	if says, ok := yamlObject(front); ok {
		return says, true
	}
	if says, ok := yamlObject(withTexts(front)); ok {
		return says, true
	}
	return byKey(front)
}

// yamlKey is a line that begins an entry of the outermost mapping, by its name in quotes or
// by one that needs none, and yamlGoesOn one that can go on with the entry before it
// without a blank in front.
var (
	yamlKey = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile("^(?:\"([^\"\\\\]*)\"|'([^']*)'|([a-zA-Z_][^\\s:]*))\\s*:")
	})
	yamlGoesOn = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^(?:\s|$|#|-\s|[\]}]\s*(?:#.*)?$)`) })
)

// byKey is front read one entry at a time, of which only those that say what an agent may
// do have to be YAML. This parser refuses some of what OpenCode's takes, an anchor in a
// description for one, and the rules of such a file hold all the same.
//
// A line that is no entry and goes on with none is not passed over: `? permission` begins
// one as well.
//
// An entry that decides nothing is there and says nothing, so that a file of a hundred
// thousand of them is not read a hundred thousand times. One that is there twice is a
// file OpenCode refuses.
func byKey(front string) (object, bool) {
	var keys []string
	entries := map[string]string{}
	for line := range strings.Lines(front) {
		if found := yamlKey().FindStringSubmatch(line); found != nil {
			key := orElse(found[1], orElse(found[2], found[3]))
			if _, twice := entries[key]; twice {
				return object{}, false
			}
			keys = append(keys, key)
		} else if len(keys) == 0 {
			if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
				continue
			}
			return object{}, false
		} else if !yamlGoesOn().MatchString(line) {
			return object{}, false
		}
		entries[keys[len(keys)-1]] += line
	}
	var says object
	for _, key := range keys {
		says.set(key, json.RawMessage("null"))
		rules := slices.Contains([]string{"permission", "permissions", "tools"}, key)
		if !rules && !slices.Contains([]string{"name", "disable", "disabled", "request"}, key) {
			continue
		}
		one, ok := yamlObject(entries[key])
		if ok {
			says.set(key, one.of(key))
		} else if rules {
			return object{}, false
		}
	}
	return says, true
}

// yamlObject is the mapping that text is, with nothing in it for text that says nothing.
func yamlObject(text string) (object, bool) {
	var v any
	if err := yamlguard.Unmarshal([]byte(text), &v, yaml.UseOrderedMap()); err != nil {
		return object{}, false
	}
	switch v.(type) {
	case nil:
		return object{}, true
	case yaml.MapSlice:
		return members(asJSON(v)), true
	}
	return object{}, false
}

// asJSON is v, read from YAML, in the form the rules of a configuration file are read
// from, with the entries of a mapping in the order they are written.
func asJSON(v any) json.RawMessage {
	var parts []string
	switch v := v.(type) {
	case yaml.MapSlice:
		for _, entry := range v {
			parts = append(parts, string(asJSON(fmt.Sprint(entry.Key)))+":"+string(asJSON(entry.Value)))
		}
		return json.RawMessage("{" + strings.Join(parts, ",") + "}")
	case []any:
		for _, entry := range v {
			parts = append(parts, string(asJSON(entry)))
		}
		return json.RawMessage("[" + strings.Join(parts, ",") + "]")
	}
	one, err := json.Marshal(v)
	if err != nil {
		// A number JSON has no form for, which no rule is.
		return json.RawMessage("null")
	}
	return one
}
