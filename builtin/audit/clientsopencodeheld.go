package audit

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
)

// Where OpenCode's file has a credential beside what starts and calls a server, which is
// graded for every client alike (gradeCredentials, gradeArguments, gradeAddress): a
// provider's settings, an identity, a server's sign-in, the options of a plugin, what a
// formatter is started with, and the addresses that skills and references come from.
//
// Only what is under those. A name alone says little in a file of settings, and a walk
// of all of it would read a prompt or a formatter for one.

// holder is one of them: a thing of the file that has a name, and what is under it.
type holder struct {
	group findings.Group
	// row is what it is called, and name what a variable for it begins with.
	row, name string
	// under is the key of it that value is, "" for the whole of it.
	under string
	value any
	// names has no word that says what a value is, so it is one by its shape alone.
	free bool
}

// unreadEnv is the block other clients keep a server's variables in, and formatterEnv the
// one a formatter has.
const (
	unreadEnv    = "env"
	formatterEnv = "environment"
)

// isVariables reports whether what is under key are variables with their values.
func isVariables(key string) bool { return key == unreadEnv || key == formatterEnv }

// holdersIn are those of a file whose members are top.
func holdersIn(top object) []holder {
	var out []holder
	add := func(group findings.Group, what, name, under string, value any) {
		if value != nil {
			out = append(out, holder{group, what + textclean.Record(format.Clip(name, 40)), name, under, value, false})
		}
	}
	entries := func(raw json.RawMessage) (map[string]any, []string) {
		var of map[string]any
		_ = json.Unmarshal(raw, &of)
		return of, slices.Sorted(maps.Keys(of))
	}
	for _, key := range []string{"provider", "providers"} {
		of, names := entries(top.of(key))
		for _, name := range names {
			add(grpAgentModel, "provider ", name, "", of[name])
		}
	}
	of, names := entries(top.of("identities"))
	for _, name := range names {
		add(grpAgentModel, "identity ", name, "", of[name])
	}
	of, names = entries(top.of("agents"))
	for _, name := range names {
		agent, _ := of[name].(map[string]any)
		add(grpAgentTools, "agent ", name, "request", agent["request"])
	}
	of, names = entries(top.of("formatter"))
	for _, name := range names {
		formatter, _ := of[name].(map[string]any)
		add(grpAgentTools, "formatter ", name, formatterEnv, formatter[formatterEnv])
	}
	for _, key := range []string{"references", "skills"} {
		var value any
		if _ = json.Unmarshal(top.of(key), &value); value != nil {
			out = append(out, holder{grpAgentTools, key, key, "", map[string]any{key: value}, true})
		}
	}
	servers := func(of map[string]any, names []string) {
		for _, name := range names {
			server, _ := of[name].(map[string]any)
			add(grpAgentServers, "", name, "oauth", server["oauth"])
			add(grpAgentServers, "", name, unreadEnv, server[unreadEnv])
		}
	}
	older := members(top.of("mcp"))
	of, names = entries(older.of("servers"))
	servers(of, names)
	of, names = entries(top.of("mcp"))
	servers(of, slices.DeleteFunc(names, func(name string) bool { return name == "servers" }))
	for _, key := range []string{"plugin", "plugins"} {
		var list []any
		_ = json.Unmarshal(top.of(key), &list)
		for _, entry := range list {
			var name, options any
			switch v := entry.(type) {
			case []any:
				if len(v) == 2 {
					name, options = v[0], v[1]
				}
			case map[string]any:
				name, options = v["package"], v["options"]
			}
			spec, _ := name.(string)
			add(grpAgentTools, "plugin ", pluginName(textclean.Secrets(spec)), "options", options)
		}
	}
	return out
}

// heldSetting is one value under a holder that is a credential.
type heldSetting struct {
	at, key string
	how     credentialValue
	names   []string // the variables it names in braces (classifyCredential)
}

// settingsHeld are the credentials under value, which is at the keys in at and under key
// in the last of them, by the name of each or by its shape.
//
// The keys as a stack, for the reason collectAt has.
func settingsHeld(value any, key string, at []string, free bool, forms []*regexp.Regexp, out *[]heldSetting) {
	switch v := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			settingsHeld(v[key], key, append(at, pathKey(key)), free, forms, out)
		}
	case []any:
		for i, child := range v {
			settingsHeld(child, "", append(at, strconv.Itoa(i)), free, forms, out)
		}
	case string:
		how, names := credHeld, []string(nil)
		if !textclean.HasToken(v) && len(inURL(v)) == 0 {
			if free || !settingNamed(key, at) {
				return
			}
			how, names = classifyCredential(forms, v)
			if how == credReferenced || how == credHeld && !settingIn(key, v) {
				return
			}
		}
		*out = append(*out, heldSetting{at: shownPlace(at), key: at[len(at)-1], how: how, names: names})
	}
}

// shownPlace is placeOf for the keys of a file that a repository can have written.
func shownPlace(at []string) string {
	shown := slices.Clone(at[max(0, len(at)-nearestKeys-1):])
	for i, key := range shown {
		shown[i] = textclean.Record(key)
	}
	return placeOf(shown)
}

// settingNamed reports whether key, the last of those in at, is what a credential is kept
// under. A header's and a variable's names are read as those of any server's
// (credentialNamed). A setting is one a package named, where promptCacheKey and tokenizer
// have the words of one as well, so there it is the last word that says it.
func settingNamed(key string, at []string) bool {
	if header := len(at) > 1 && at[len(at)-2] == "headers"; header || isVariables(at[0]) {
		return credentialNamed(key, header)
	}
	return secretSetting().MatchString(snake(key))
}

var secretSetting = lazily(
	`(?:^|_)(?:secret|token|password|passwd|passphrase|credentials?|apikey|(?:api|access|auth|private|secret|service)_key)$`)

// snake is key in small letters, with _ where a word of it begins.
func snake(key string) string {
	return strings.ToLower(strings.ReplaceAll(wordBegins.ReplaceAllString(key, "${1}_${2}"), "-", "_"))
}

var wordBegins = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// settingIn reports whether value can be the credential that key is named for. A model
// server on this machine takes any key, for which people write a word: `ollama`,
// `not-needed`. No service gives out one that is as short and has no digit.
func settingIn(key, value string) bool {
	if !credentialIn(snake(key), value) {
		return false
	}
	aWord := len(value) < 16 && !strings.ContainsAny(value, "0123456789")
	return !aWord || !strings.HasSuffix(snake(key), "key") && !strings.HasSuffix(snake(key), "token")
}

// gradeSettings reports the credentials in f's settings, whose members are top.
func gradeSettings(r *agentReport, f agentFile, top object) {
	forms := formsOf(f.client.MCP.Refs)
	if f.isMarkdown() {
		forms = nil
	}
	for _, h := range holdersIn(top) {
		// What stands where the settings should be is no setting.
		if _, isObject := h.value.(map[string]any); !isObject {
			continue
		}
		var at []string
		if h.under != "" {
			at = []string{h.under}
		}
		var found []heldSetting
		settingsHeld(h.value, h.under, at, h.free, forms, &found)
		misnamed := slices.DeleteFunc(slices.Clone(found), func(s heldSetting) bool { return s.how != credMisnamed })
		held := slices.DeleteFunc(found, func(s heldSetting) bool { return s.how == credMisnamed })
		reportHeldSettings(r, f, h, held)
		if h.under != unreadEnv {
			reportMisnamedSettings(r, f, h, misnamed)
		}
	}
}

func reportHeldSettings(r *agentReport, f agentFile, h holder, held []heldSetting) {
	if len(held) == 0 {
		return
	}
	list, moves, variables := movesFor(f.client, h, held)
	detail, into := "holds "+list+" in plain text in "+shortPath(f.path)+" — a file every process you run can read", ""
	if h.under == unreadEnv {
		block := f.client.MCP.Form.EnvKey()
		detail += ", and " + f.client.Label + " hands the server nothing of that block: the one it reads is `" + block + "`"
		into = " The references go under `" + block + "`, which is the block it reads."
	}
	into += f.outOfMarkdown()
	r.Add(h.group, h.row, findings.Fail, detail, refCredExposed)
	r.addFix("credential", h.row+" — move "+list+" out of "+shortPath(f.path),
		"The value belongs where the file cannot carry it. Take it out of the file: "+moves+"."+into+whereRead(f.client)+
			orElse(startedWith(f.client, entriesFor(h.name, variables), variables), " ")+
			"Then rotate the value that sat in the file: it has been readable by every process you ran since it was written, "+
			"and a remote service accepts it.")
}

func reportMisnamedSettings(r *agentReport, f agentFile, h holder, misnamed []heldSetting) {
	if len(misnamed) == 0 {
		return
	}
	list, moves, _ := movesFor(f.client, h, misnamed)
	reportMisnamed(r, f, h.group, h.row, list, moves)
}

// reportMisnamed reports the settings in list, of the row name, that name a variable in a
// form the client does not expand there, moves being what to do about each.
func reportMisnamed(r *agentReport, f agentFile, group findings.Group, name, list, moves string) {
	r.Add(group, name, findings.Fail,
		"names "+list+" by a reference "+f.client.Label+" does not expand, in "+shortPath(f.path)+" — it goes by that text as written",
		findings.Reference{})
	r.addFix("reference", name+" — spell the reference in "+list+" as "+f.client.Label+" reads it",
		list+" in "+shortPath(f.path)+" names a variable in a form "+f.client.Label+" does not expand, so what is sent is the "+
			"reference itself rather than its value: "+moves+"."+f.outOfMarkdown()+whereRead(f.client))
}

// outOfMarkdown is what the edit of f needs before a reference is any use, "" for a file
// that is no agent's.
func (f agentFile) outOfMarkdown() string {
	if !f.isMarkdown() {
		return ""
	}
	return " " + f.client.Label + " puts nothing in the place of a reference in a markdown file, so the whole `request` goes into " +
		"`opencode.json` first, under `agents` and the name of this one."
}

func (f agentFile) isMarkdown() bool { return filepath.Ext(f.path) == ".md" }

// movesFor are the settings of h as a row lists them, what a fix says to do about each,
// and the variable it gives each, no two alike.
func movesFor(c *aicli.Client, h holder, settings []heldSetting) (list, moves string, variables []string) {
	of := orElse(strings.Trim(plainName(h.name), "-"), c.Name)
	places, steps := make([]string, len(settings)), make([]string, len(settings))
	for i, s := range settings {
		first := s.key
		if !isVariables(h.under) {
			first = variableFor(of, snake(s.key), true)
		}
		if len(s.names) > 0 {
			first = s.names[0]
		}
		variable := first
		for n := 2; slices.Contains(variables, variable); n++ {
			variable = first + "_" + strconv.Itoa(n)
		}
		variables = append(variables, variable)
		places[i], steps[i] = s.at, "for "+s.at+", "+refer(c, s.key, variable, false)
	}
	return strings.Join(places, ", "), strings.Join(steps, "; "), variables
}
