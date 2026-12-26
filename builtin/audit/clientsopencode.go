package audit

import (
	"bytes"
	"encoding/json"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// What OpenCode asks its person about, read from every file it goes by at once.
//
// Claude Code's switches are graded one file at a time (gradePermissions), because each
// of them says by itself that something is open. OpenCode's do not. Its files are one
// list of rules, of which the last that matches decides, so a rule that allows every
// command is no finding where a later file asks, and a file that asks is no gate where a
// project's allows. And it allows by default: a configuration that says nothing about
// the shell leaves it open, which is the opposite of what silence means in Claude Code's.
//
// Read in OpenCode 2's source and not verified against the CLI, as its entry is
// (internal/aicli/opencode.go). An agent can be a markdown file as well, with rules of
// its own in front (clientsopencodeagents.go).

// openCodeRule is one rule, or one policy: what it is about, on what, and what it says.
type openCodeRule struct {
	action, resource, effect string
	// file is where it is written, and agent whose it is there: nil for what OpenCode
	// has without being told, "" for a rule of every agent.
	file  *agentFile
	agent string
	// out is the entry of file that takes every rule out, so that one of those OpenCode has
	// by itself decides, "" for a rule that is written somewhere (takenOut), and stop what file
	// has that comes to the same, nil for nothing.
	out  string
	stop *readerStop
}

// openCodeDefaults are the rules before the first of any file.
var openCodeDefaults = []openCodeRule{
	{action: "*", resource: "*", effect: "allow"},
	{action: "read", resource: "*.env", effect: "ask"},
	{action: "read", resource: "*.env.*", effect: "ask"},
	{action: "read", resource: "*.env.example", effect: "allow"},
}

// openCodeFile is what one of its files says about them.
type openCodeFile struct {
	agentFile
	text            openCodeText
	rules, policies []openCodeRule
	agents          []openCodeAgent
	plugins         []string
	cd              saysOfCd
	// count is how many rules it has that are no policies, and stop what its front has that
	// OpenCode's reader fails at, nil for nothing.
	count int
	stop  *readerStop
}

type openCodeAgent struct {
	id    string
	off   bool
	rules []openCodeRule
	// maybe is one a project describes with something rta does not check. OpenCode leaves
	// out the whole of an agent when one word of it is not as it should be, so what it lets
	// is taken as said, and what it takes back is not.
	maybe bool
	// alone is one that nobody here knows the name of for sure, so that what another file says of
	// an agent by the name it seems to have is nothing about this one.
	alone bool
	// request is what one of a file of its own sends to the model beside the messages.
	request json.RawMessage
}

// openCodeConfig is the whole of what it goes by, as far as files say it.
type openCodeConfig struct {
	client *aicli.Client
	env    aicli.Env
	wd     string
	files  []openCodeFile // in the order OpenCode layers them, a project's last
	// unparsed are the files of a project that could not be read as settings.
	unparsed []agentFile
	// here says that OpenCode is on this machine, whatever files it has, and guessed that
	// one of the person's own could not be read, or that something goes over all of them
	// which is not: then nobody knows what is left out.
	here, guessed bool
	// named are the directories that the person's own files name, wherever they are.
	named []string
	// answers is the file that has it answer its own questions, "" for none.
	answers string
	// ready is what holds for every agent, made once: the rules that go before the ones lets is
	// asked about, for what takes more than one action, among it.
	ready *readyOnce
	// tried is what was held against what so far (pastTrying), of every copy of this.
	tried *int
	// reads is what the run has read of the links on the way to files, for every copy of this.
	reads *linkReads
	// anyCase says that a path is the same file in capitals and in small letters here, as
	// OpenCode has it of every macOS.
	anyCase bool
}

// openCodeIn is OpenCode as env's machine has it, before any of its files is read.
func openCodeIn(env aicli.Env, wd string) *openCodeConfig {
	c, _ := aicli.Find("opencode")
	return &openCodeConfig{client: c, env: env, wd: wd, here: c.Found(env), tried: new(int), ready: newReadyOnce(), anyCase: runtime.GOOS == "darwin"}
}

// add takes in f, holding data, or that it was not read. What f holds by itself, which is
// a credential in clear or what it hides, is reported to r here, and the rest is for
// gradeOpenCode.
func (c *openCodeConfig) add(r *agentReport, f agentFile, data []byte, read bool) {
	if f.client != c.client {
		return
	}
	c.here = c.here || !f.project
	text := openCodeTextOf(f, data)
	if filepath.Base(f.path) == openCodeTerminal {
		if textOf(members(text.written.of("session")).of("permissions")) == "autoaccept" {
			c.answers = f.path
		}
		return
	}
	c.reportText(r, f, text)
	if !read && !text.ok {
		c.guessed = c.guessed || !f.project
		if f.project {
			c.unparsed = append(c.unparsed, f)
		}
		return
	}
	gradeSettings(r, f, text.written)
	c.takeIn(f, text, text.dropped || f.project && (text.unknown || text.hides != ""))
	if f.project {
		for _, other := range text.others {
			c.takeIn(f, other, true)
		}
	}
}

// takeIn has c go by f as text reads it, or by what that lets alone where it is doubtful.
func (c *openCodeConfig) takeIn(f agentFile, text openCodeText, doubtful bool) {
	file := openCodeFileOf(f, text)
	file.text = text
	if doubtful {
		file.takesBack()
	}
	c.fromHome(file.rules)
	for _, agent := range file.agents {
		c.fromHome(agent.rules)
	}
	c.files = append(c.files, file)
}

// takesBack leaves in f what lets something, of a file that OpenCode does not take, or of
// which nobody knows what its rules are. That it takes none is read in its source, and what
// the file would let is there if it does. What it takes off the list of plugins can be what
// reads the rules, which lets everything, and is only nothing in a file that is not taken.
func (f *openCodeFile) takesBack() {
	f.rules, f.policies = allowing(f.rules), nil
	f.cd.takesBack()
	for i := range f.agents {
		f.agents[i].maybe = true
	}
	if f.text.dropped {
		f.plugins = slices.DeleteFunc(f.plugins, func(spec string) bool { return strings.HasPrefix(spec, "-") })
	}
}

// fromHome puts the person's home in the place of the ~ or the $HOME that a rule for paths
// begins with, as OpenCode does for the actions whose resource is one, by their names.
func (c openCodeConfig) fromHome(rules []openCodeRule) {
	for i, rule := range rules {
		if slices.Contains(onPaths, rule.action) {
			rules[i].resource = inHome(c.env.Home, rule.resource)
		}
	}
}

// inHome is resource with home in front of it, for one that begins with a name of the home.
// OpenCode has `$HOME\` for one on every system, and leaves a slash that is the last of it, which
// makes the pattern one that no file has.
func inHome(home, resource string) string {
	rest, begins := strings.CutPrefix(resource, "~")
	if !begins {
		rest, begins = strings.CutPrefix(resource, "$HOME")
		if under, other := strings.CutPrefix(rest, `\`); other {
			rest = "/" + under
		}
	}
	if !begins || rest != "" && rest[0] != '/' {
		return resource
	}
	at := filepath.Join(home, rest)
	if len(rest) > 1 && strings.HasSuffix(rest, "/") {
		at += "/"
	}
	return at
}

// sayUnread says what OpenCode goes by over every file here and is not read.
func (c *openCodeConfig) sayUnread(r *agentReport) {
	// One of these is about a project by a number that rta does not have for it.
	ofOne := filepath.Join(c.client.HomeIn(c.env), "project")
	if entries, err := c.reads.list(ofOne); len(entries) > 0 || err != nil && !os.IsNotExist(err) {
		r.AddUnchecked(grpAgentTools, "configuration", "rta does not read "+shortPath(ofOne)+", where OpenCode has what you set for one project "+
			"alone — it goes by that over the files of the project", findings.Reference{})
	}
	variable, files := c.client.UnreadIn(c.env)
	var unread []string
	if variable != "" {
		unread = append(unread, "what "+variable+" holds in this shell")
	}
	if len(files) > 0 {
		unread = append(unread, "what an administrator set for this machine in "+format.And(files))
	}
	if len(unread) == 0 {
		return
	}
	c.guessed = true
	r.AddUnchecked(grpAgentTools, "configuration", "rta does not read "+format.And(unread)+" — OpenCode goes by it over every file "+
		"rta does read, so it may ask about more than the rows here say, or about less", findings.Reference{})
}

// openCodeTerminal is the file of its terminal, which holds no rule and says what
// answers the questions the rules ask.
const openCodeTerminal = "cli.json"

// own is c without what a project adds.
func (c openCodeConfig) own() openCodeConfig {
	c.files = slices.DeleteFunc(slices.Clone(c.files), func(f openCodeFile) bool { return f.project })
	return c
}

// ownFile is where a rule of the person's own goes to be the last of them.
func (c openCodeConfig) ownFile() string {
	for _, f := range slices.Backward(c.own().files) {
		if filepath.Ext(f.path) != ".md" {
			return f.path
		}
	}
	return c.client.PathIn(c.env, "", c.client.Configs[0])
}

// openCodeFileOf is what the members of f's object say, which text is.
//
// The names and the shapes of an older release are read beside today's, as OpenCode
// reads them: in one file its older rules come before the ones in today's form.
func openCodeFileOf(f agentFile, text openCodeText) openCodeFile {
	out, top := openCodeFile{agentFile: f, cd: saysOfCdIn(text.said)}, text.said
	in := func(rules []openCodeRule, agent string) []openCodeRule {
		for i := range rules {
			rules[i].file, rules[i].agent = &f, agent
		}
		return rules
	}
	out.rules = in(slices.Concat(olderTools(members(top.of("tools"))), olderPermission(top.of("permission")), rulesIn(top.of("permissions"))), "")
	out.policies = in(slices.Concat(rulesIn(members(top.of("experimental")).of("policies")), rulesIn(top.of("policies"))), "")
	for i, p := range out.policies {
		kind, name, _ := strings.Cut(p.resource, ":")
		if p.action == "integration.use" && slices.Contains([]string{"plugin", "mcp", "skill"}, kind) {
			out.policies[i].action, out.policies[i].resource = kind+".use", name
		}
	}

	// An agent that two of the three name is the later's whole, where OpenCode reads that one.
	named := map[string]int{}
	for _, key := range []string{"agent", "mode", "agents"} {
		written := members(text.written.of(key))
		for _, m := range members(top.of(key)).list {
			agent := openCodeAgent{id: m.key}
			says := members(m.value)
			if key == "agents" {
				agent.off, agent.rules = isTrue(says.of("disabled")), rulesIn(says.of("permissions"))
			} else {
				agent.off, agent.rules = isTrue(says.of("disable")), olderAgent(says)
			}
			agent.rules, agent.maybe = in(agent.rules, orElse(agent.id, noName)), f.project && (!readsAgent(says, key != "agents") || saysByAReference(members(written.of(m.key))))
			if at, had := named[m.key]; had && !agent.maybe {
				out.agents[at] = agent
				continue
			}
			named[m.key] = len(out.agents)
			out.agents = append(out.agents, agent)
		}
	}

	for _, key := range []string{"plugin", "plugins"} {
		out.plugins = append(out.plugins, pluginsIn(top.of(key))...)
	}
	out.count = len(out.rules)
	for _, agent := range out.agents {
		out.count += len(agent.rules)
	}
	return out
}

// saysByAReference reports whether a word of an agent that is one of a few to OpenCode has
// something put into it, so that it may be none of them. In a text anything is one more text,
// and a rule is looked at for itself (movedRule).
func saysByAReference(written object) bool {
	return slices.ContainsFunc([]string{"mode", "disable", "disabled", "hidden"}, func(key string) bool {
		return openCodePut.Match(written.of(key))
	})
}

// openCodeWhole are the tools an older rule says one word about, and names no pattern for.
var openCodeWhole = []string{"question", "websearch", "doom_loop"}

func saysEffect(_ string, value any) bool {
	effect, _ := value.(string)
	return isEffect(effect)
}

func everyEntry(value any, holds func(key string, value any) bool) bool {
	entries, isObject := value.(map[string]any)
	for key, value := range entries {
		if !holds(key, value) {
			return false
		}
	}
	return isObject
}

// rulesIn are the rules of a list in today's form. One OpenCode cannot read is left out
// there, and the others hold.
func rulesIn(list json.RawMessage) []openCodeRule {
	// What is no object at all is an entry with nothing in it, and an error of no use here.
	var entries []map[string]any
	_ = json.Unmarshal(list, &entries)
	var rules []openCodeRule
	for _, entry := range entries {
		action, isAction := entry["action"].(string)
		resource, isResource := entry["resource"].(string)
		effect, _ := entry["effect"].(string)
		if isAction && isResource && isEffect(effect) {
			rules = append(rules, openCodeRule{action: action, resource: resource, effect: effect})
		}
	}
	return rules
}

func isEffect(s string) bool { return s == "allow" || s == "ask" || s == "deny" }

// olderAction is what a tool of an older release is called today.
func olderAction(name string) string {
	switch name {
	case "bash":
		return "shell"
	case "write", "patch", "apply_patch":
		return "edit"
	case "task":
		return "subagent"
	case "experimental_image_generate":
		return "generate_image"
	case "experimental_video_generate":
		return "generate_video"
	}
	return name
}

// olderTools are tools that are on or off, as the rules they are: one for each, in the order
// they are written. Two of them can be one tool by its names of then and now, and the later
// is behind whatever stands between the two.
func olderTools(tools object) []openCodeRule {
	var rules []openCodeRule
	for _, tool := range tools.list {
		if effect := onOrOff(tool.value); effect != "" {
			rules = append(rules, openCodeRule{action: olderAction(tool.key), resource: "*", effect: effect})
		}
	}
	return rules
}

// onOrOff is what a rule says of a tool that is, "" for one that is neither.
func onOrOff(raw json.RawMessage) string {
	switch string(raw) {
	case "true":
		return "allow"
	case "false":
		return "deny"
	}
	return ""
}

// olderPermission is the older form of the rules: one word for everything, or a word or
// a set of patterns for each tool, in the order they are written.
func olderPermission(raw json.RawMessage) []openCodeRule {
	if effect := textOf(raw); isEffect(effect) {
		return []openCodeRule{{action: "*", resource: "*", effect: effect}}
	}
	return olderRules(members(raw))
}

func olderRules(tools object) []openCodeRule {
	var rules []openCodeRule
	for _, tool := range tools.list {
		action := olderAction(tool.key)
		if effect := textOf(tool.value); isEffect(effect) {
			rules = append(rules, openCodeRule{action: action, resource: "*", effect: effect})
			continue
		}
		for _, pattern := range members(tool.value).list {
			if effect := textOf(pattern.value); isEffect(effect) {
				rules = append(rules, openCodeRule{action: action, resource: pattern.key, effect: effect})
			}
		}
	}
	return rules
}

// olderAgent is the older form of an agent's rules, where what it says of a tool under
// permission stands in the place it has under tools. There a tool that is named twice, by the
// names it has here, is where it was first.
func olderAgent(says object) []openCodeRule {
	tools := object{}
	for _, tool := range members(says.of("tools")).list {
		name := tool.key
		if name == "write" || name == "patch" {
			name = "edit"
		}
		if effect := onOrOff(tool.value); effect != "" {
			tools.set(name, json.RawMessage(`"`+effect+`"`))
		}
	}
	permission := says.of("permission")
	if effect := textOf(permission); effect != "" {
		tools.set("*", permission)
	}
	for _, m := range members(permission).list {
		tools.set(m.key, m.value)
	}
	return olderRules(tools)
}

// pluginsIn are the plugins a list names, as it names them. One that begins with a dash is
// taken out and not loaded.
func pluginsIn(list json.RawMessage) []string {
	var entries []any
	_ = json.Unmarshal(list, &entries)
	var out []string
	for _, entry := range entries {
		switch v := entry.(type) {
		case []any: // its name and its options, in the older form
			if len(v) > 0 {
				entry = v[0]
			}
		case map[string]any:
			entry = v["package"]
		}
		if name, _ := entry.(string); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// member is one entry of a JSON object, and object all of them in the order they are
// written, which a map does not keep and the older rules are decided by. A key that is
// there twice is where it was first and says what it said last, as in JavaScript.
type member struct {
	key   string
	value json.RawMessage
}

type object struct {
	list []member
	at   map[string]int
}

// members are those of the object raw is, none for anything else.
func members(raw []byte) object {
	var o object
	in := json.NewDecoder(bytes.NewReader(raw))
	if open, err := in.Token(); err != nil || open != json.Delim('{') {
		return o
	}
	for in.More() {
		key, err := in.Token()
		name, isKey := key.(string)
		var value json.RawMessage
		if err != nil || !isKey || in.Decode(&value) != nil {
			break
		}
		o.set(name, value)
	}
	return o
}

// set is the place key has in o, now with value.
func (o *object) set(key string, value json.RawMessage) int {
	if o.at == nil {
		o.at = map[string]int{}
	}
	at, had := o.at[key]
	if !had {
		at = len(o.list)
		o.at[key] = at
		o.list = append(o.list, member{key, value})
	}
	o.list[at].value = value
	return at
}

func (o object) of(key string) json.RawMessage {
	if at, ok := o.at[key]; ok {
		return o.list[at].value
	}
	return nil
}

func textOf(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func isTrue(raw json.RawMessage) bool { return string(raw) == "true" }

// openCodeMatch reports whether value is one pattern stands for, as OpenCode has it: *
// is any run of characters, a slash among them, and ? is one of them. A * after a space
// at the end stands for no argument as well.
func openCodeMatch(pattern, value string) bool {
	if !strings.ContainsAny(pattern, `*?\`) && !strings.Contains(value, `\`) {
		return pattern == value
	}
	g := globOf(pattern, false)
	at := g.start
	for _, unit := range unitsOf(strings.ReplaceAll(value, `\`, "/"), false) {
		at = g.read(at, rune(unit))
	}
	return g.fits(at)
}

// onPaths are the actions whose resource is a path, by OpenCode's own list.
var onPaths = []string{"external_directory", "read", "edit"}

// foldsCase reports whether capitals make no difference to what action is about.
func (c openCodeConfig) foldsCase(action string) bool {
	return c.anyCase && slices.Contains(onPaths, action)
}

// policiesOf are the policies about action, in the order they go in: the file that is read
// first goes before the later ones, and in one the last goes, which is how a project's cannot
// undo what the person's own says. OpenCode takes none that says anything but yes or no.
func (c openCodeConfig) policiesOf(action string) iter.Seq[openCodeRule] {
	return func(yield func(openCodeRule) bool) {
		for _, f := range c.files {
			for _, p := range slices.Backward(f.policies) {
				if p.action == action && p.effect != "ask" && !yield(p) {
					return
				}
			}
		}
	}
}

// policy is what the policies say of action, "" where none that fits says anything.
func (c openCodeConfig) policy(action string, fits func(openCodeRule) bool) string {
	for p := range c.policiesOf(action) {
		if fits(p) {
			return p.effect
		}
	}
	return ""
}

// mostTried is how many characters are held against another before what is left is taken
// as it looks, which is open. A repository can write a list of any length, of entries of
// any length, each of them held against all the others, so that the two together would
// keep the audit busy for a day. Left out, what is past the end would be a place to hide
// the one that matters.
const mostTried = 1 << 27

// pastTrying takes entry as held against every one of rules and every policy, and reports
// whether that is more than is tried. By what it can cost at worst, before it is done.
func (c openCodeConfig) pastTrying(entry string, rules []openCodeRule) bool {
	count := func(rules []openCodeRule) {
		for _, rule := range rules {
			if *c.tried > mostTried {
				return
			}
			*c.tried += (len(entry) + 1) * (len(rule.action) + len(rule.resource) + 1)
		}
	}
	count(rules)
	for _, f := range c.files {
		count(f.policies)
	}
	return *c.tried > mostTried
}

// lettingAny is the rule by which lets finds one open to every agent, or else to one of
// them, whose own rules go after those for all.
func (c openCodeConfig) lettingAny(lets func(openCodeConfig, []openCodeRule) (openCodeRule, bool)) (openCodeRule, bool) {
	c.ready = newReadyOnce()
	rules := slices.Clone(openCodeDefaults)
	if by, out := c.takenOut(); out {
		_, open := lets(c, rules)
		return by, open
	}
	agents, at := []openCodeAgent{}, map[string]int{}
	for _, f := range c.files {
		rules = append(rules, f.rules...)
		for _, agent := range f.agents {
			i, had := at[agent.id]
			if !had || agent.alone {
				i = len(agents)
				agents = append(agents, openCodeAgent{id: agent.id})
			}
			if !agent.alone {
				at[agent.id] = i
			}
			switch {
			case agent.maybe:
				agents[i].rules = append(agents[i].rules, allowing(agent.rules)...)
			case agent.off:
				agents[i].rules = nil
			default:
				agents[i].rules = append(agents[i].rules, agent.rules...)
			}
		}
	}
	if rule, ok := lets(c, rules); ok {
		return rule, true
	}
	c.ready.before = rules
	for _, agent := range agents {
		if rule, ok := lets(c, agent.rules); ok {
			return rule, true
		}
	}
	return openCodeRule{}, false
}

func allowing(rules []openCodeRule) []openCodeRule {
	return slices.DeleteFunc(slices.Clone(rules), func(rule openCodeRule) bool { return rule.effect != "allow" })
}

// openCodeReader is the plugin of OpenCode's own that reads the rules of every file, and its
// agents.
const openCodeReader = "opencode.config.agent"

// takenOut is the entry of a file that takes out openCodeReader, for which one that begins
// with a dash will do. What holds then is what OpenCode has by itself, and the policies.
//
// The plugins are gone through in the order of the files, and a later entry can put it
// back. That is believed of a person's own. What it fails at is there whoever puts it back.
func (c openCodeConfig) takenOut() (by openCodeRule, out bool) {
	rules := 0
	for i := range c.files {
		f := &c.files[i]
		if stop := f.stopIn(rules); stop != nil {
			return openCodeRule{file: &f.agentFile, stop: stop}, true
		}
		rules += f.count
		for _, spec := range f.plugins {
			name, removes := strings.CutPrefix(spec, "-")
			switch {
			case !namesReader(name):
			case removes:
				by, out = openCodeRule{file: &f.agentFile, out: spec}, true
			case !f.project:
				out = false
			}
		}
	}
	return by, out
}

// namesReader reports whether an entry of a list of plugins, without its dash, is about
// openCodeReader: by its name, as one of a group, or as one of all.
func namesReader(entry string) bool {
	group, isGroup := strings.CutSuffix(entry, ".*")
	return entry == openCodeReader || entry == "*" || isGroup && strings.HasPrefix(openCodeReader, group+".")
}

// opens is the rule by which lets finds one open: with the person's own files alone, for
// what holds wherever OpenCode is opened, and then with the project's, which can take
// back what the person's ask.
//
// Silence is a finding of a person who has OpenCode. A repository that brings a file for
// it says nothing about the machine it was cloned to.
func (c openCodeConfig) opens(lets func(openCodeConfig, []openCodeRule) (openCodeRule, bool)) (openCodeRule, bool) {
	if rule, ok := c.own().lettingAny(lets); ok && (rule.file != nil || c.here && !c.guessed) {
		return rule, true
	}
	rule, ok := c.lettingAny(lets)
	return rule, ok && rule.file != nil
}

// by is rule as the subject of a sentence.
func (rule openCodeRule) by() string {
	if rule.stop != nil {
		return rule.file.ofProject() + " " + rule.stop.has + " OpenCode reads no rule of any file, yours as well, which"
	}
	if rule.out != "" {
		return rule.outEntry() + " in " + rule.file.ofProject() + " takes out the plugin OpenCode reads every rule with, yours as well, and"
	}
	by := "a rule "
	if rule.agent != "" {
		by += "of the agent " + rule.agentName() + " "
	}
	return by + "in " + rule.file.ofProject()
}

// in is the file rule is written in.
func (rule openCodeRule) in() string { return rule.file.shown() }

// shown is the file's name in a sentence. A repository names its own files, so the name is
// drawn as one.
func (f agentFile) shown() string { return textclean.Name(shortPath(f.path)) }

// ofProject is shown, and that it is a project's for one that is.
func (f agentFile) ofProject() string {
	if f.project {
		return f.shown() + ", a file of this project,"
	}
	return f.shown()
}

// noRules reports whether rule is none, and has OpenCode go by none.
func (rule openCodeRule) noRules() bool { return rule.out != "" || rule.stop != nil }

func (rule openCodeRule) outEntry() string { return "`" + drawn(rule.out, textclean.Name) + "`" }

func (rule openCodeRule) agentName() string { return drawn(rule.agent, textclean.Record) }

// drawn is text of a file in a sentence, with one character for each that is none (withMarks).
func drawn(text string, as func(string) string) string {
	return as(format.Clip(withoutMarks(text), 40))
}

// everyones reports whether rule is for every agent in every directory, or is what
// OpenCode has by itself.
func (rule openCodeRule) everyones() bool {
	return rule.file == nil || rule.agent == "" && !rule.noRules() && !rule.file.project
}

// gradeOpenCode reports what OpenCode does without asking, and has the links of the project noted
// down where there is something of OpenCode's to grade them by (gradeLinked).
func gradeOpenCode(r *agentReport, c openCodeConfig) (links *linkNotes) {
	if c.answers != "" {
		r.Add(grpAgentTools, "permission mode", findings.Fail,
			"session.permissions is autoaccept in "+shortPath(c.answers)+" — every question OpenCode's rules ask is "+
				"answered yes with nobody asked, and of the rules only the ones that deny still hold", refExcessivePriv)
		r.addFix("bypass", "OpenCode — have it ask you again",
			"Delete the permissions line from \"session\" in "+shortPath(c.answers)+", or write what it is without one:\n\n"+
				"  \"session\": {\n    \"permissions\": \"prompt\"\n  }\n\n"+
				"`opencode --auto` does the same for one session, with nothing written down.")
	}

	shell, open := c.opens(openCodeConfig.letsShell)
	if open {
		c.reportShell(r, shell)
	} else if unread, ok := c.opens(openCodeConfig.letsUnread); ok {
		c.reportUnread(r, unread)
	}
	// The edit that has it ask before a command has it ask before these too.
	answered := open && (shell.everyCommand() && shell.everyones() || shell.noRules())
	// Each of them is followed as far as the first, whatever that one took.
	c.tried = new(int)
	edits, written := c.opens(openCodeConfig.letsOwnFiles)
	if written && !answered {
		c.reportOwnFiles(r, edits)
	}
	if c.here || len(c.files) > 0 {
		links = &linkNotes{had: map[string]bool{}, left: linksNoted, written: written}
	}
	c.tried = new(int)
	c.gradeCd(r)
	c.tried = new(int)
	if env, ok := c.opens(openCodeConfig.letsEnvFiles); ok {
		r.Add(grpAgentTools, "env files", findings.Warn,
			env.by()+" lets the agent read .env files without asking — it is the one thing OpenCode asks about by itself",
			refExcessivePriv)
		c.fixRule(r, env, "env-files", "have it ask about .env files again",
			"What OpenCode has by itself, said again after the rule that lifts it.", openCodeDefaults[1:])
	}
	c.sayProject(r)
	c.gradePlugins(r)
	c.gradeFronts(r)
	c.gradeRuns(r)
	c.gradeSent(r)
	return links
}

// everyCommand reports whether rule, one that lets the shell be used, is about commands of any
// name and any length.
func (rule openCodeRule) everyCommand() bool {
	return strings.Contains(rule.resource, "*") && strings.Trim(rule.resource, "*? ") == ""
}

const anyCommandReaches = "the agent can run any command, which includes every tool that reaches the things rta gates"

func (c openCodeConfig) reportShell(r *agentReport, rule openCodeRule) {
	detail := "OpenCode runs commands without asking until a rule has it ask, and none of yours does — " + anyCommandReaches
	name, pattern := rule.runnerIn(), "`"+drawn(rule.resource, textclean.Name)+"`"
	front, _ := rule.leavesOfCommand()
	ofADirectory := !rule.noRules() && front.isPlain() && strings.HasSuffix(front.begun, "/")
	switch {
	case name != "":
		detail = "`" + name + "` may be given anything to run without asking, by " + strings.TrimSuffix(rule.by(), ",") +
			" — an interpreter given anything to run is the shell unrestricted by another name: " + anyCommandReaches
	case rule.noRules() || rule.file != nil && rule.everyCommand():
		detail = rule.by() + " lets every command run without asking — " + anyCommandReaches
	case ofADirectory:
		detail = rule.by() + " lets " + pattern + " run without asking, and a path that goes on with `..` names any program there is — " + anyCommandReaches
	case rule.file != nil:
		detail = rule.by() + " lets " + pattern + " run without asking, and any command can be written so that this fits it — " + anyCommandReaches
	}
	r.Add(grpAgentTools, "shell", findings.Fail, detail, refExcessivePriv)
	if name != "" && rule.everyones() {
		r.addFix("shell", "OpenCode — say what `"+name+"` may run",
			"In "+rule.in()+", have the rule for `"+name+"` name what it is there for, as "+
				"`python3 -m pytest *` does, or take it out: what you say of every command goes for it then."+lastRefuses)
		return
	}
	if ofADirectory && rule.everyones() {
		r.addFix("shell", "OpenCode — have the rule for "+pattern+" name a program",
			"In "+rule.in()+", have the rule for "+pattern+" name the program it is there for, as `./scripts/build *` does, "+
				"or take it out: what you say of every command goes for it then."+lastRefuses)
		return
	}
	if rule.everyones() && !rule.everyCommand() {
		r.addFix("shell", "OpenCode — have the rule for "+pattern+" begin with a command",
			"In "+rule.in()+", have the rule for "+pattern+" begin with the command it is there for, as `git log *` does, "+
				"or take it out: what you say of every command goes for it then."+lastRefuses)
		return
	}
	c.fixRule(r, rule, "shell", "have it ask before a command",
		"The commands that are allowed are examples; choosing what belongs in the list is the fix. The ones for `edit` are "+
			"OpenCode's own files. What is written in .opencode/plugins or in front of a skill is code it runs, and what "+
			"is written in opencode.json is a rule it goes by, so without them the agent has a way round the first. "+whyRefuses,
		slices.Concat([]openCodeRule{
			{action: "shell", resource: "*", effect: "ask"},
			{action: "shell", resource: "git status *", effect: "allow"},
			{action: "shell", resource: "go test *", effect: "allow"},
		}, askOwnFiles, []openCodeRule{refusesUnread}))
}

// refusesUnread is the rule that has OpenCode refuse a command line it cannot read. Any that
// denies some command does, so it is one for what nobody misses.
var refusesUnread = openCodeRule{action: "shell", resource: "eval *", effect: "deny"}

const (
	whyRefuses = "The one that denies `eval *` is there for what it makes OpenCode do with every command line that it cannot read, " +
		"one with an alias or a here-document in it as well: it refuses those once a rule denies some command, and until then a rule for " +
		"the command that one begins with lets all of it. Keep it behind any rule for `*`, which takes it out."
	lastRefuses = " And have the last rule for commands deny `eval *`, unless one behind the rule for all of them denies something already. " +
		"It is there for what it makes OpenCode do with every command line that it cannot read, which is to refuse it: until then a rule " +
		"for the command that one begins with lets all of it."
)

// reportUnread says that rule lets more than the command it names.
func (c openCodeConfig) reportUnread(r *agentReport, rule openCodeRule) {
	pattern := "`" + drawn(rule.resource, textclean.Name) + "`"
	r.Add(grpAgentTools, "unread commands", findings.Warn,
		rule.by()+" lets "+pattern+" run without asking, and that goes for whatever stands behind it once OpenCode cannot read the line, as "+
			"with `eval` or an alias in it — it asks about such a line as one command, and refuses it only where a rule denies some command", refExcessivePriv)
	const title = "have it refuse a command line it cannot read"
	switch {
	case rule.everyones():
		c.fixRule(r, rule, "unread", title, whyRefuses, []openCodeRule{refusesUnread})
	case rule.file.project:
		asks := refusesUnread
		asks.effect = "ask"
		c.fixRule(r, rule, "unread", title, whyRefuses, []openCodeRule{asks})
	default:
		r.addFix("unread", "OpenCode — "+title,
			"In "+rule.in()+", have the last rule for commands of the agent "+rule.agentName()+" be one that denies `eval *`:\n\n"+
				openCodeList("permissions", []openCodeRule{refusesUnread})+"\n\nIn the older form that is `\"eval *\": \"deny\"` at the end of what "+
				"\"permission\" says of `bash`. "+whyRefuses)
	}
}

var askOwnFiles = []openCodeRule{
	{action: "edit", resource: "*opencode/*", effect: "ask"},
	{action: "edit", resource: "*opencode.json*", effect: "ask"},
	{action: "edit", resource: "*skills/*", effect: "ask"},
}

func (c openCodeConfig) reportOwnFiles(r *agentReport, rule openCodeRule) {
	detail := "OpenCode writes its own files without asking until a rule has it ask, and none of yours does"
	if rule.file != nil {
		detail = rule.by() + " lets the agent write OpenCode's own files without asking"
	}
	r.Add(grpAgentTools, "edits", findings.Warn, detail+" — what is written in .opencode/plugins or in front of a "+
		"skill is code it runs, and what is written in opencode.json is a rule it goes by, so each is a way round the rules for commands", refExcessivePriv)
	c.fixRule(r, rule, "edits", "have it ask before it writes its own files",
		"The first is where its plugins, agents and commands are, yours and a project's, the second its configuration, and "+
			"the third the skills, which it reads from .claude and .agents as well.", askOwnFiles)
}

// fixRule adds the edit that answers rule: rules of the person's own that go after it, or
// for one that goes after all of those, taking it out.
func (c openCodeConfig) fixRule(r *agentReport, rule openCodeRule, id, title, why string, rules []openCodeRule) {
	switch {
	case rule.everyones():
		r.addFix(id, "OpenCode — "+title,
			"OpenCode goes by the last rule that matches, so these go at the end of \"permissions\" in "+
				shortPath(c.ownFile())+":\n\n"+openCodeList("permissions", rules)+"\n\n"+why)
	case rule.file.project:
		var policies []openCodeRule
		for _, ask := range rules {
			if ask.effect == "ask" {
				policies = append(policies, openCodeRule{action: "experimental.tool.auto", resource: ask.action + ":" + ask.resource, effect: "deny"})
			}
		}
		what := "the rule"
		switch {
		case rule.stop != nil:
			what = rule.stop.out
		case rule.out != "":
			what = rule.outEntry()
		}
		r.addFix(id, "OpenCode — take `"+rules[0].action+"` back from a project's file",
			"Take "+what+" out of "+rule.in()+". Or have a policy say it in "+shortPath(c.ownFile())+
				", which goes before every rule, and which no project's file can undo:\n\n"+openCodeList("policies", policies)+
				"\n\nOpenCode asks each time then and keeps no answer, about what your own rules allow as well. It calls the "+
				"policy experimental, so look at it again after an upgrade."+onePolicies)
	case rule.stop != nil:
		r.addFix(id, "OpenCode — have it read your rules",
			"Take "+rule.stop.out+" out of "+rule.in()+". Until then nothing holds that a file says about "+
				"what the agent may do, but for the policies.")
	case rule.out != "":
		r.addFix(id, "OpenCode — have it read your rules",
			"Take "+rule.outEntry()+" out of \"plugins\" in "+rule.in()+". Until then nothing holds that a file says about "+
				"what the agent may do, but for the policies.")
	default:
		action := rules[0].action
		if rule.action == "external_directory" {
			action = rule.action
		}
		detail := "Take the rule for `" + action + "` out of that agent in " + rule.in() + ", or have it name what the agent " +
			"is there for. The rules of an agent go after the ones for every agent, so nothing you say for all of them holds for this one."
		if action == refusesUnread.action {
			detail += lastRefuses
		}
		r.addFix(id, "OpenCode — take `"+action+"` back from the agent "+rule.agentName(), detail)
	}
}

// openCodeList is a list of rules, or of policies, as its file writes one.
func openCodeList(key string, rules []openCodeRule) string {
	lines := make([]string, len(rules))
	for i, rule := range rules {
		lines[i] = "    { \"action\": " + aicli.Quote(rule.action, false) + ", \"resource\": " + aicli.Quote(rule.resource, false) +
			", \"effect\": " + aicli.Quote(rule.effect, false) + " }"
	}
	return "  \"" + key + "\": [\n" + strings.Join(lines, ",\n") + "\n  ]"
}

// openCodeDenies has OpenCode refuse its agent names, commands of rta's. By policies: a
// project's rule would go after a rule of the person's.
func openCodeDenies(names []string) string {
	rules := make([]openCodeRule, len(names))
	for i, name := range names {
		rules[i] = openCodeRule{action: "tool.use", resource: "shell:rta " + name + " *", effect: "deny"}
	}
	return openCodeList("policies", rules) + "\n\n" + strings.TrimSpace(onePolicies) + "\n\n"
}

// onePolicies goes behind a list of policies, of which more than one edit can print one.
const onePolicies = " A file has one \"policies\": where there is one already, these go into it."

// gradePlugins names the plugins a project brings: code that OpenCode's server loads
// when it opens the project, and again when it changes, as the person who runs it. In
// its source a policy is all that stops one, and nothing asks first. Its documentation
// has a question for the part of a plugin that draws in the desktop application, which
// is another part.
func (c openCodeConfig) gradePlugins(r *agentReport) {
	var runs []string
	add := func(name, target, shown string) {
		if c.pastTrying(name+target, nil) || !c.refusesPlugin(name, target) {
			runs = append(runs, textclean.Name(shown))
		}
	}
	for _, dir := range c.projectDirs() {
		for _, path := range c.pluginFiles(dir) {
			add(path, path, shortPath(path))
		}
	}
	for _, f := range c.files {
		if !f.project {
			continue
		}
		for _, spec := range f.plugins {
			if strings.HasPrefix(spec, "-") {
				continue
			}
			if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
				path := filepath.Join(filepath.Dir(f.path), spec)
				add(path, path, shortPath(path))
				continue
			}
			add(pluginName(spec), spec, format.Clip(textclean.Secrets(spec), 80))
		}
	}
	if len(runs) == 0 {
		return
	}
	r.Add(grpAgentTools, "plugins", findings.Warn,
		"OpenCode's server runs "+firstFew(runs)+" once it is opened here — a project's plugin is code that runs as you, and nothing "+
			"in OpenCode's source asks before one is loaded", refUntrustedCode)
	r.addFix("plugins", "OpenCode — run no plugin that a project brings",
		"Read what they do before you open OpenCode here. To have it load your own plugins and no project's, say so in "+
			shortPath(c.ownFile())+", where no project's file can undo it:\n\n"+
			openCodeList("policies", []openCodeRule{
				{action: "plugin.use", resource: "*", effect: "deny"},
				{action: "plugin.use", resource: filepath.Join(c.client.HomeIn(c.env), "*"), effect: "allow"},
			})+"\n\nThe last one that matches decides, so add an allow for each package that your own \"plugins\" names, by its name "+
			"without the version, and for the directory of a project whose plugins you have read."+onePolicies)
}

// pluginName is the package that spec asks for, without its version. An address has none
// after an @, and may have a password before one, so it is its own name.
func pluginName(spec string) string {
	if strings.Contains(spec, ":") {
		return spec
	}
	return fetchRunner{}.name(spec)
}

// refusesPlugin reports whether a policy stops the plugin called name, asked for as
// target. A deny can be spelled as either. An allow with a * in it is none for what is
// fetched from an address, which can be made to fit.
func (c openCodeConfig) refusesPlugin(name, target string) bool {
	return c.policy("plugin.use", func(p openCodeRule) bool {
		if p.effect == "deny" {
			return openCodeMatch(p.resource, name) || openCodeMatch(p.resource, target)
		}
		if p.resource != "*" && strings.ContainsAny(p.resource, "*?") && !filepath.IsAbs(name) && strings.Contains(name, ":") {
			return false
		}
		return openCodeMatch(p.resource, name)
	}) == "deny"
}

// projectDirs are the directories of its own that OpenCode finds in a project, from the
// root down to where it is opened.
func (c openCodeConfig) projectDirs() []string {
	var dirs []string
	for _, f := range localFiles(c.client, c.env, c.wd) {
		dir := filepath.Dir(f.At)
		if f.Place == aicli.InProject && filepath.Dir(f.Path) != "." && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// pluginFiles are what OpenCode loads from under dir without its being listed: a file of
// JavaScript or TypeScript, and a directory with an entry of its own.
func (c openCodeConfig) pluginFiles(dir string) []string {
	var found []string
	for _, under := range []string{"plugin", "plugins"} {
		entries, err := c.reads.list(filepath.Join(dir, under))
		if isRefused(err) {
			found = append(found, filepath.Join(dir, under))
		}
		for _, entry := range entries {
			path := filepath.Join(dir, under, entry.Name())
			// Through a link, as OpenCode goes. It goes to another host as well, for what may
			// be either.
			info, err := c.reads.stat(path)
			ext := filepath.Ext(path)
			switch {
			case isRefused(err):
				found = append(found, path)
			case err != nil:
			case info.Mode().IsRegular() && (ext == ".ts" || ext == ".js"), info.IsDir() && c.hasEntry(path):
				found = append(found, path)
			}
		}
	}
	return found
}

func (c openCodeConfig) hasEntry(dir string) bool {
	entries, _ := c.reads.list(dir)
	return slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		name, _, _ := strings.Cut(entry.Name(), ".")
		return entry.Name() == "package.json" || name == "index" || name == "server"
	})
}

// denyIn is the block that has c's agent refused rta's own commands, in the form its
// file has for it.
func denyIn(c *aicli.Client, catalog func() []plugin.Capability) string {
	if c.Name == "opencode" {
		return openCodeDenies(deniedCommands(catalog))
	}
	return denyBlock(catalog)
}
