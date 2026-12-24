package audit

import (
	"encoding/json"
	"hash/maphash"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/handover"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The credentials in a client's own settings, beside the servers it starts: the variables
// it hands to what its agent runs, the commands it runs itself, the headers it sends, the
// rules a person approved. Where to look is the client's to say (aicli.Client.Settings),
// and only there: a walk of the whole file by name would take a prompt for one.
//
// OpenCode's are read on their own (clientsopencodeheld.go), since what it lets a person
// name goes down any number of levels.

// ownCredential is one of them.
type ownCredential struct {
	set *aicli.Setting
	// what is how a row lists it, by the keys it is under: "http_headers.X-Api-Key",
	// "--token in PreToolUse.0.hooks.0".
	what string
	// key is the name it has in the file, and variable one that would hold it.
	key, variable string
	// scheme is the word a header has before it, "Bearer".
	scheme string
	// is tells its value from another, and does not hold it.
	is uint64
	// line says that it stands in a line for a shell, and not in a list of words, and sets
	// that the command sets variable to it.
	line, sets bool
	// printed says that the command does no more than print it, for the client to read, and
	// beside is what a command that prints headers has among them that is no credential.
	printed bool
	beside  []plainHeader
}

// of is value as the header that has the credential has it.
func (c ownCredential) of(value string) string { return strings.TrimSpace(c.scheme + " " + value) }

// plainHeader is one that holds no credential, and can be shown.
type plainHeader struct{ name, value string }

var values = maphash.MakeSeed()

// ownRow is what one row of the report is of: the credentials that a file has under one
// name, of the same kind.
type ownRow struct {
	name  string
	set   *aicli.Setting // of the first of them, for what they have in common
	base  string         // what a variable for one begins with
	taken *[]string      // the entries of the store that the rows of the file name
	file  any            // what the file holds
	found ownList
	// misnamed name a variable in a form that is not expanded there.
	misnamed ownList
}

// ownList is the first few of any number, since a file somebody else wrote can have as many
// as fit in it, and a report that lists them all is one nobody reads.
type ownList struct {
	first []ownCredential
	more  int
}

const mostListed = 6

func (l *ownList) add(c ownCredential) {
	if len(l.first) == mostListed {
		l.more++
		return
	}
	l.first = append(l.first, c)
}

func (l *ownList) names(between string) string {
	names := make([]string, len(l.first))
	for i, c := range l.first {
		names[i] = c.what
	}
	list := strings.Join(names, between)
	if l.more > 0 {
		list += " and " + strconv.Itoa(l.more) + " more"
	}
	return list
}

// gradeOwnSettings reports the credentials in f's own settings, doc being what it holds.
func gradeOwnSettings(r *agentReport, f agentFile, doc any) {
	if !f.settings {
		return
	}
	var rows []*ownRow
	var taken []string
	of := map[string]*ownRow{}
	for i := range f.client.Settings {
		set := &f.client.Settings[i]
		placesOf(doc, strings.Split(set.At, "."), nil, func(at []string, value any) {
			found, misnamed := heldAt(set, at, value)
			if len(found.first)+len(misnamed.first) == 0 {
				return
			}
			under := underOf(set)
			which := strings.Join(at[:under], "\x00") + "\x00" + strconv.Itoa(int(kindOf(set)))
			row := of[which]
			if row == nil {
				row = &ownRow{name: at[0], set: set, base: baseOf(at[:under]), taken: &taken, file: doc}
				if set.Each != "" {
					row.name = set.Each + " " + shownKey(at[1])
				}
				of[which], rows = row, append(rows, row)
			}
			row.found.join(found)
			row.misnamed.join(misnamed)
		})
	}
	for _, row := range rows {
		row.report(r, f)
	}
}

func (l *ownList) join(other ownList) {
	for _, c := range other.first {
		l.add(c)
	}
	l.more += other.more
}

// placesOf calls found with every value of node that is at the keys in pattern, * being
// any of them, under those in at.
func placesOf(node any, pattern, at []string, found func(at []string, value any)) {
	if len(pattern) == 0 {
		found(at, node)
		return
	}
	key, rest := pattern[0], pattern[1:] //nolint:gosec // an empty one has returned
	switch v := node.(type) {
	case map[string]any:
		keys := []string{key}
		if key == "*" {
			keys = slices.Sorted(maps.Keys(v))
		}
		for _, key := range keys {
			if child, ok := v[key]; ok {
				placesOf(child, rest, append(at, key), found)
			}
		}
	case []any:
		if key != "*" {
			return
		}
		for i, child := range v {
			placesOf(child, rest, append(at, strconv.Itoa(i)), found)
		}
	}
}

// underOf is how many of the keys down to set a row is named by: the first, or for one of
// several a person names, that name as well.
func underOf(set *aicli.Setting) int {
	if set.Each != "" {
		return 2
	}
	return 1
}

// kindOf is what the text of a row depends on: values, a command, rules.
func kindOf(set *aicli.Setting) aicli.Holds {
	switch set.Holds {
	case aicli.Command, aicli.Program:
		return aicli.Command
	case aicli.Rules:
		return aicli.Rules
	}
	return aicli.Secret
}

// baseOf is what the variables for what is under at begin with.
func baseOf(at []string) string {
	last := at[len(at)-1]
	if textclean.HasToken(last) {
		return "api"
	}
	return strings.Trim(plainName(pathKey(last)), "-")
}

// shownKey is a key as a row has it: one a repository named can turn a line around, and one
// in the wrong place is the credential itself.
func shownKey(key string) string { return textclean.Record(pathKey(textclean.Secrets(key))) }

// shownAt is keys as a row has them, those a person or a repository named among them.
func shownAt(keys []string) string {
	shown := make([]string, len(keys))
	for i, key := range keys {
		shown[i] = shownKey(key)
	}
	return strings.Join(shown, ".")
}

// heldAt are the credentials in value, which stands at the keys in at for set.
func heldAt(set *aicli.Setting, at []string, value any) (found, misnamed ownList) {
	base, rest := baseOf(at[:underOf(set)]), at[underOf(set):]
	in := func(what string) string {
		if len(rest) == 0 {
			return what
		}
		return what + " in " + shownAt(rest)
	}
	entry := func(key string, value any, under []string) {
		text, _ := value.(string)
		how, names := heldAs(set, key, text)
		if how == credReferenced {
			return
		}
		c := ownCredential{set: set, what: shownAt(append(slices.Clip(rest), under...)), key: key, variable: ownVariable(set, base, key),
			scheme: schemeOf(text), is: maphash.String(values, text)}
		if how == credHeld {
			found.add(c)
			return
		}
		if len(names) > 0 {
			c.variable = names[0]
		}
		misnamed.add(c)
	}
	switch set.Holds {
	case aicli.Variables, aicli.Headers, aicli.Parameters:
		entries, _ := value.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			entry(key, entries[key], []string{key})
		}
	case aicli.Secret:
		entry(at[len(at)-1], value, nil)
	case aicli.Address:
		text, _ := value.(string)
		for _, part := range ofPerson.inURL(text) {
			found.add(ownCredential{set: set, what: in(part), key: part, variable: variableFor(base, "Authorization", true)})
		}
	case aicli.Command, aicli.Program:
		words := commandOf(set.Holds, value)
		if set.Prints == aicli.PrintsHeaders {
			if headers := headersPrinted(set, base, words); len(headers) > 0 {
				for _, c := range headers {
					c.what = in(c.what)
					found.add(c)
				}
				break
			}
		}
		for _, held := range heldInCommand(set, base, words) {
			found.add(ownCredential{set: set, what: in(held.what), key: held.what, variable: held.variable, sets: held.sets, line: held.line,
				printed: set.Prints == aicli.PrintsKey && onlyPrints(words)})
		}
	case aicli.Rules:
		rules, _ := value.([]any)
		for i, rule := range rules {
			text, _ := rule.(string)
			if held := ofPerson.words(base, lineWords(asRule(text))); len(held) > 0 {
				found.add(ownCredential{set: set, key: held[0].what, variable: held[0].variable, sets: held[0].sets,
					what: held[0].what + " in " + shownAt(at) + ", entry " + strconv.Itoa(i+1)})
			}
		}
	}
	return found, misnamed
}

// schemeOf is the word that the value of a header has before its credential, "" for none.
func schemeOf(value string) string {
	if scheme, _, ok := strings.Cut(strings.TrimSpace(value), " "); ok && authSchemes[strings.ToLower(scheme)] {
		return scheme
	}
	return ""
}

// heldAs is how value, under key at a place that is set, holds a credential: credReferenced
// for one that holds none.
func heldAs(set *aicli.Setting, key, value string) (credentialValue, []string) {
	if value == "" {
		return credReferenced, nil
	}
	named := true
	switch set.Holds {
	case aicli.Variables:
		// Those of everything a person runs, and not of one server: AUTH_REGION is among them.
		if ofPerson(key, value, asVariable) || ofPerson.inVariable(key, value) || textclean.HasToken(value) {
			return credHeld, nil
		}
		return credReferenced, nil
	case aicli.Headers:
		named = credentialNamed(key, true)
	case aicli.Parameters:
		named = credname.Param(key)
	}
	if textclean.HasToken(value) {
		return credHeld, nil
	}
	if !named {
		return credReferenced, nil
	}
	how, names := classifyCredential(formsOf(set.Refs), value)
	switch {
	case how == credHeld && (!settingIn(key, value) || standsIn(value)),
		// Nobody has read which forms are expanded there, if any is.
		how == credMisnamed && len(set.Refs) == 0:
		return credReferenced, nil
	}
	return how, names
}

// ownVariable is a name for the variable that would hold what key does: its own where it is
// one.
func ownVariable(set *aicli.Setting, base, key string) string {
	switch {
	case set.Holds == aicli.Variables && handover.IsVariable(key) && !textclean.HasToken(key):
		return key
	case set.Holds == aicli.Secret, textclean.HasToken(key):
		// Its key says how the client takes it, and not whose it is.
		key = "Authorization"
	}
	return variableFor(base, pathKey(key), true)
}

// commandOf is the words of a command as a setting that holds one has it.
func commandOf(holds aicli.Holds, value any) []word {
	switch v := value.(type) {
	case string:
		words := lineWords(v)
		for i := range words {
			// No shell reads the one string that is a program's name.
			words[i].line = words[i].line && holds == aicli.Command
		}
		return words
	case []any:
		return commandWords(stringsOf(v))
	case map[string]any:
		if args, _ := v["args"].([]any); len(args) > 0 {
			program, _ := v["command"].(string)
			return commandWords(append([]string{program}, stringsOf(args)...))
		}
		return commandOf(holds, v["command"])
	}
	return nil
}

// lineWords is commandWords of a line for a shell.
func lineWords(line string) []word { return commandWords([]string{"-c", line})[1:] }

func heldInCommand(set *aicli.Setting, base string, words []word) []heldArg {
	held := ofPerson.words(base, words)
	if len(held) > 0 || set.Prints != aicli.PrintsKey {
		return held
	}
	for _, w := range printing(words) {
		if aKey(w.text) {
			// Nothing names it, and here nothing has to.
			return []heldArg{{what: "the key it prints", variable: variableFor(base, "Authorization", true), line: w.line}}
		}
	}
	return nil
}

// aKey reports whether text, which a command prints for the client to take for its key, is
// one that is written there.
func aKey(text string) bool {
	text = strings.ReplaceAll(text, fromShell, "")
	return len(text) >= 16 && !strings.ContainsAny(text, " \t\n") && !standsIn(text) &&
		strings.ContainsAny(text, "0123456789") && strings.IndexFunc(text, letter) >= 0
}

// printing is what the first command of words prints where that is written in it, nil for one
// that prints something else.
func printing(words []word) []word {
	words = pastShell(words)
	if len(words) == 0 {
		return nil
	}
	if program := filepath.Base(words[0].text); program != "echo" && program != "printf" {
		return nil
	}
	if at := slices.IndexFunc(words[1:], func(w word) bool { return w.first }); at >= 0 {
		words = words[:at+1]
	}
	return words[1:]
}

// pastShell is words without what gives them to a shell: `sh -c`, `timeout 5 sh -c`.
func pastShell(words []word) []word {
	for i, w := range words {
		if i > 0 && w.first && shellCommand().MatchString(words[i-1].text) {
			return words[i:]
		}
	}
	return words
}

// onlyPrints reports whether words are one command that prints what is written there.
func onlyPrints(words []word) bool {
	words = pastShell(words)
	return len(printing(words)) > 0 && !slices.ContainsFunc(words[1:], func(w word) bool { return w.first })
}

// headersPrinted are the credentials in the headers that a command prints, in JSON, where it
// does no more than that and every one of them can be written for rta to print: what takes
// its place has to have them all.
func headersPrinted(set *aicli.Setting, base string, words []word) []ownCredential {
	if !onlyPrints(words) {
		return nil
	}
	var headers map[string]string
	if json.Unmarshal([]byte(printed(pastShell(words))), &headers) != nil {
		return nil
	}
	var held []ownCredential
	var beside []plainHeader
	names := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		value := headers[name]
		if same := strings.ToLower(name); names[same] || !headerName().MatchString(name) {
			return nil
		} else {
			names[same] = true
		}
		if how, _ := heldAs(&aicli.Setting{Holds: aicli.Headers}, name, value); how == credHeld {
			held = append(held, ownCredential{set: set, what: shownKey(name) + ofJSON, key: name, scheme: schemeOf(value),
				variable: variableFor(base, ownKey(name), true), printed: true})
			continue
		}
		if !plainValue().MatchString(value) || givenOut(value) {
			return nil
		}
		beside = append(beside, plainHeader{name, value})
	}
	for i := range held {
		held[i].beside = beside
	}
	return held
}

// ownKey is the name of a header as a variable for it has it: one in the wrong place is the
// credential itself.
func ownKey(name string) string {
	if textclean.HasToken(name) {
		return "Authorization"
	}
	return pathKey(name)
}

var (
	headerName = lazily(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	// plainValue is one that is the same to rta, which takes what is in braces for an entry.
	plainValue = lazily(`^[ -z|~]*$`)
)

// asRule is a permission rule as a line for a shell: what is in its brackets, in which the
// value that a * stands for is not written.
func asRule(rule string) string {
	if _, inside, ok := strings.Cut(rule, "("); ok {
		rule = strings.TrimSuffix(strings.TrimSpace(inside), ")")
	}
	if line, ok := strings.CutSuffix(rule, ":*"); ok {
		rule = line + " *"
	}
	return strings.ReplaceAll(rule, "*", fromShell)
}

func (row *ownRow) report(r *agentReport, f agentFile) {
	group := grpAgentTools
	if row.set.Prompts {
		group = grpAgentModel
	}
	if len(row.misnamed.first) > 0 {
		row.reportMisnamed(r, f, group)
	}
	if len(row.found.first) == 0 {
		return
	}
	in, list := shortPath(f.path), row.found.names(", ")
	const readable = " — a file every process you run can read"
	name, move, detail, fix := row.name, "move "+list, "", ""
	switch kindOf(row.set) {
	case aicli.Rules:
		name, list = "permission rules", row.found.names("; ")
		n := len(row.found.first) + row.found.more
		move = "take " + findings.Plural(n, "rule")
		detail = findings.Plural(n, "rule") + format.Plural(n, " holds", " hold") + " a credential in plain text in " + in + " (" + list + ")" + readable
		fix = row.fixForRules(f)
	case aicli.Command:
		detail = "has a command that holds " + list + ", in plain text in " + in + readable
		if row.passedOver(f) == "" {
			detail += ", and `ps` shows it to everyone on the machine"
		}
		fix = row.fixForCommands(f)
	default:
		detail = "holds " + list + " in plain text in " + in + readable
		if row.set.Holds == aicli.Variables {
			detail += ", and " + f.client.Label + " hands that block to every command its agent runs"
		}
		fix = row.fixForValues(f)
	}
	r.Add(group, name, findings.Fail, detail+row.passedOver(f), refCredExposed)
	r.addFix("credential", name+" — "+move+" out of "+in, fix)
}

// passedOver is what a row says of a setting that the client does not take from the file it
// is in: the credential is there all the same, for everybody who has the project.
func (row *ownRow) passedOver(f agentFile) string {
	if !row.set.OwnOnly || !f.project {
		return ""
	}
	return ", and that goes where the project goes: " + f.client.Label + " takes this setting only from your own file"
}

// rotate ends every fix for a credential.
const rotate = "Then rotate the value that sat in the file: it has been readable by every process you ran since it was written"

func (row *ownRow) fixForValues(f agentFile) string {
	c := f.client
	var steps, own, variables []string
	var asked []ownCredential // of a command, in place of the file
	for _, held := range row.found.first {
		if held.set.Stuck != "" {
			steps = append(steps, "for "+held.what+", "+held.set.Stuck)
			continue
		}
		if held.set.Helper != "" && (len(held.set.HelperFor) == 0 || slices.Contains(held.set.HelperFor, held.key)) {
			asked = append(asked, held)
			continue
		}
		variable := unlike(variables, held.variable, "_")
		variables = append(variables, variable)
		if held.set.Holds == aicli.Variables {
			own = append(own, variable)
			continue
		}
		steps = append(steps, "for "+held.what+", "+ownReference(c, held, variable))
	}
	fix := "The value belongs where the file cannot carry it. " + row.inYourOwn(f)
	if len(own) > 0 && row.set.Inherits != nil && !row.set.Inherits(row.file) {
		return fix + row.askedInPart(c, own)
	}
	if len(own) > 0 {
		fix += "Take it out of the file, and set " + format.And(own) + " in the environment that launches " + c.Label + "."
	}
	if len(steps) > 0 {
		fix += "Take it out of the file: " + strings.Join(steps, "; ") + "."
	}
	if len(variables) > 0 {
		keys := entriesFor("", variables)
		if len(own) == 0 {
			for i, variable := range variables {
				keys[i] = row.entry(variable)
			}
		}
		fix += orElse(launchedWith(c, keys, variables, "this starts "), " ")
	}
	if len(own) > 0 {
		fix += "What the agent runs still gets it, since it inherits that environment: what the agent is not to have goes in neither. "
	}
	if len(variables) > 0 && len(asked) > 0 || len(variables) == 0 && len(steps) > 0 {
		fix += "\n\n"
	}
	fix += row.askedOf(f, asked)
	if row.set.Holds == aicli.Variables {
		return fix + rotate + handedOut
	}
	return fix + rotate + "."
}

const handedOut = ", and every command the agent ran has been handed it."

// askedInPart is the way out of variables for a client that gives what its agent runs only a
// part of the environment it was started in: set there, they might not be in it.
func (row *ownRow) askedInPart(c *aicli.Client, variables []string) string {
	keys, lines := entriesFor("", variables), ""
	for _, key := range keys {
		lines += "  " + storeLine("kv", "get", key) + "\n"
	}
	return "Take it out of the file. By the rest of `" + row.name + "`, " + c.Label + " hands what its agent runs a part of its own environment and " +
		"no more, so what needs the value asks rta for it. " + settingThem(keys, true) + " for the value, and " +
		format.Plural(len(keys), "this prints it", "these print them") + ":\n\n" + lines + "\n" + rotate + handedOut
}

// entry is a name in the store for the value of variable, and none that another row has:
// of two values under one name, the second is kept in place of the first.
func (row *ownRow) entry(variable string) string {
	key := unlike(*row.taken, entryFor(row.base, variable), "-")
	*row.taken = append(*row.taken, key)
	return key
}

// unlike is name, or name with a number after between where one of names is that already.
func unlike(names []string, name, between string) string {
	first := name
	for n := 2; slices.Contains(names, name); n++ {
		name = first + between + strconv.Itoa(n)
	}
	return name
}

// ownReference is what a fix says of naming variable in place of held.
func ownReference(c *aicli.Client, held ownCredential, variable string) string {
	if held.set.Refer != nil {
		return held.set.Refer(shownKey(held.key), held.scheme, variable)
	}
	return spelled(c, held.set.Refs[0], variable, held.scheme)
}

// inYourOwn is what a fix begins with for a setting that is passed over where it stands.
func (row *ownRow) inYourOwn(f agentFile) string {
	if row.passedOver(f) == "" {
		return ""
	}
	return f.client.Label + " takes this setting from your own " + ownFile(f.client) + " and not from a project's, so what follows is for that one. "
}

// ownFile is what the first file of a person's own settings of c's is called.
func ownFile(c *aicli.Client) string {
	at := slices.IndexFunc(c.Configs, func(f aicli.Config) bool { return f.Settings && f.Place == aicli.InHome })
	return path.Base(c.Configs[at].Path)
}

// askedOf is the way out of a value that the client asks a command for where it is not in
// the file, "" for none.
func (row *ownRow) askedOf(f agentFile, asked []ownCredential) string {
	if len(asked) == 0 {
		return ""
	}
	set, names := asked[0].set, make([]string, len(asked))
	for i, held := range asked {
		names[i] = held.what
	}
	at := strings.Split(set.At, ".")
	under := ""
	if len(at) > 1 {
		under = " under `" + at[0] + "`"
	}
	lead := "For " + format.And(names) + ", " + f.client.Label + " can ask a command instead, and then it is in no file and in no variable. "
	if set.Holds == aicli.Headers {
		var keys, headers, differ []string
		sent := map[string]uint64{}
		for _, held := range asked {
			name := strings.ToLower(held.key)
			if is, twice := sent[name]; twice {
				if is != held.is && !slices.Contains(differ, shownKey(held.key)) {
					differ = append(differ, shownKey(held.key))
				}
				continue
			}
			sent[name] = held.is
			keys = append(keys, row.entry(held.variable))
			headers = append(headers, held.header("{"+keys[len(keys)-1]+"}"))
		}
		lead += settingThem(keys, true) + " for the value, and with this" + under + " in your own " + ownFile(f.client) +
			" rta prints " + format.Plural(len(keys), "the header", "the headers") + ":\n\n  " + f.setting(set.Helper, HeadersLine(rtaPath(), headers)) + "\n\n"
		placesOf(row.file, []string{at[0], set.Helper}, nil, func([]string, any) { lead += inPlaceOfOne })
		if set.Note != "" {
			lead += set.Note + ". "
		}
		if len(differ) > 0 {
			lead += "The file has more than one value for " + format.And(differ) + ", and there can be one: this is for exporters that take the same. "
		}
		return lead
	}
	key := entryFor("", asked[0].variable)
	return lead + settingThem([]string{key}, true) + " for the value, and with this in your own " + ownFile(f.client) +
		" rta prints it:\n\n  " + f.setting(set.Helper, storeLine("kv", "get", key)) + "\n\n"
}

// storeLine is a line for a shell that has rta do what words say.
func storeLine(words ...string) string {
	return strings.Join(slices.Concat(movedWords(), []string{plugin.ShellWord(rtaPath())}, words), " ")
}

func (row *ownRow) fixForCommands(f agentFile) string {
	fix := "The command can ask rta for the value, and no file has it then. " + row.inYourOwn(f)
	var keys []string
	replaced, inPlace, inFront := "", "", ""
	for i, held := range row.found.first {
		if held.printed {
			// Those of one command are together, and what takes its place is for them all.
			if i == 0 || row.found.first[i-1].set != held.set {
				replaced += row.printedByRta(f, held.set)
			}
			continue
		}
		key := row.entry(held.variable)
		keys = append(keys, key)
		where := ""
		if len(row.found.first) > 1 {
			where = "for " + held.what + ":\n\n"
		}
		if held.line {
			inPlace += where + "  $(" + storeLine("kv", "get", key) + ")\n\n"
		} else {
			inFront += where + "  " + f.quoted(asProgram("kv", "exec", held.variable+"="+key, "--")...) + "\n\n"
		}
	}
	fix += replaced
	if len(keys) > 0 {
		fix += settingThem(keys, true) + " for the value. "
	}
	if inPlace != "" {
		fix += "This in its place has the shell ask rta for it, in double quotes and not in single ones:\n\n" + inPlace +
			"`ps` goes on showing what a program is given as an argument: where it reads the value from a variable, set that one instead. "
	}
	if inFront != "" {
		fix += "These words in front of its own have rta start it with the variable they name, for a program that reads one, by the name that one has there:\n\n" + inFront
	}
	return fix + rotate + "."
}

// printedByRta is what takes the place of the command at set, which does no more than print
// the credentials the row has of it.
func (row *ownRow) printedByRta(f agentFile, set *aicli.Setting) string {
	var keys, headers []string
	var beside []plainHeader
	for _, held := range row.found.first {
		if held.set != set {
			continue
		}
		key := row.entry(held.variable)
		if set.Prints == aicli.PrintsKey {
			key = keyPrinted(f.client, set, key)
		}
		keys, beside = append(keys, key), held.beside
		headers = append(headers, held.header("{"+key+"}"))
	}
	for _, h := range beside {
		headers = append(headers, plugin.ShellWord(h.name+": "+h.value))
	}
	var lines string
	switch {
	case set.Prints == aicli.PrintsHeaders:
		lines = f.setting(lastKey(set), HeadersLine(rtaPath(), headers))
	case set.Holds == aicli.Program:
		words := asProgram("kv", "get", keys[0])
		lines = f.setting("command", words[0]) + f.between() + "\n  " + f.setting("args", words[1:])
	default:
		lines = f.setting(lastKey(set), storeLine("kv", "get", keys[0]))
	}
	return settingThem(keys, true) + " for it, and this prints it:\n\n  " + lines + "\n\n"
}

// header is the header that has the credential, as a word for a shell, with value for it.
func (c ownCredential) header(value string) string {
	return plugin.ShellWord(shownKey(c.key) + ": " + c.of(value))
}

func lastKey(set *aicli.Setting) string { return set.At[strings.LastIndexByte(set.At, '.')+1:] }

// keyPrinted is the entry for what the command at set prints, by the variable it stands in
// for where there is one.
func keyPrinted(c *aicli.Client, set *aicli.Setting, otherwise string) string {
	at := slices.IndexFunc(c.Settings, func(s aicli.Setting) bool { return s.Helper == set.At && len(s.HelperFor) > 0 })
	if at < 0 {
		return otherwise
	}
	return entryFor("", c.Settings[at].HelperFor[0])
}

func (row *ownRow) fixForRules(f agentFile) string {
	var variables []string
	others := false
	for _, held := range row.found.first {
		if !held.sets {
			others = true
		} else if !slices.Contains(variables, held.variable) {
			variables = append(variables, held.variable)
		}
	}
	fix := "Take each of them out of the file. " + row.set.Note + ". "
	if others {
		fix += "Where the value is an argument, or a part of one, a script of yours can ask rta for it (`$(rta kv get <name>)`) and run the command: allow the script. "
	}
	if len(variables) > 0 {
		fix += "Where the command sets a variable to it, allow its command without the value, which it then reads from the environment." +
			launchedWith(f.client, entriesFor("", variables), variables, "this starts ")
	}
	return fix + rotate + "."
}

func (row *ownRow) reportMisnamed(r *agentReport, f agentFile, group findings.Group) {
	c, list, steps := f.client, row.misnamed.names(", "), make([]string, len(row.misnamed.first))
	for i, s := range row.misnamed.first {
		steps[i] = "for " + s.what + ", " + ownReference(c, s, s.variable)
	}
	reportMisnamed(r, f, group, row.name, list, strings.Join(steps, "; "))
}
