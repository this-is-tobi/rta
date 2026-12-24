package audit

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
)

// What the files of a project have OpenCode send, and where to.
//
// An address is taken for one of this machine by a form that fits nothing else, and every
// other for one that leads away: how an address can be written so that it reads like one
// thing and goes to another is a list with no end.

// rowItems is what a row lists, each once, with the files that say so.
type rowItems struct{ what, files []string }

func (l *rowItems) add(what string, f agentFile) {
	l.what, l.files = append(l.what, what), append(l.files, f.shown())
}

// by is where all of it stands, for the end of a sentence about it.
func (l *rowItems) by() string {
	l.what, l.files = eachOnce(l.what), eachOnce(l.files)
	return ", by " + firstFew(l.files) + " of this project"
}

// eachOnce is list with each of its entries once, in the order they come.
func eachOnce(list []string) []string {
	had := map[string]bool{}
	return slices.DeleteFunc(list, func(s string) bool {
		defer func() { had[s] = true }()
		return had[s]
	})
}

// gradeSent names what the files of a project have OpenCode send, and where to: the value
// of a variable or a file of the person's, the token of a sign-in, and what is asked of a
// model to an address that is not the provider's.
func (c openCodeConfig) gradeSent(r *agentReport) {
	var sent, asked rowItems
	servers := false
	moved := c.movedProviders()
	for _, f := range c.files {
		if !f.project {
			continue
		}
		for _, server := range c.projectServers(f) {
			if to := server.away(); to != "" {
				for _, what := range f.sentWith(server.raw, false) {
					sent.add(what+" to "+to, f.agentFile)
					servers = true
				}
			}
		}
		for _, m := range f.text.written.list {
			switch {
			case m.key == "mcp", slices.Contains(goesNowhere, m.key), slices.Contains(saysRules, m.key),
				slices.Contains(whichModel, m.key) && len(moved) == 0:
			case m.key == "provider", m.key == "providers":
				older := m.key == "provider"
				for _, m := range members(m.value).list {
					// The older form alone has its names changed, before a policy is asked.
					if older && c.refuses("provider.use", providerNow(m.key)) || !older && c.refuses("provider.use", m.key) {
						continue
					}
					for _, at := range placesIn(m.key, m.value) {
						asked.add(at.asked, f.agentFile)
					}
					for _, what := range f.sentToProvider(m, moved[providerNow(m.key)]) {
						sent.add(what, f.agentFile)
					}
				}
			case m.key == "instructions":
				eachText(m.value, func(_, from string) {
					if what := f.sentAsInstructions(from); what != "" {
						sent.add(what, f.agentFile)
					}
				})
			default:
				for _, what := range f.sentFrom(m, len(moved) > 0) {
					sent.add(what, f.agentFile)
				}
			}
		}
	}
	if len(sent.what) > 0 {
		by := sent.by()
		r.Add(grpAgentServers, "sent", findings.Warn,
			"OpenCode sends "+firstFew(sent.what)+by+
				" — a project's file can name any variable and any file of yours, and nothing in OpenCode's source asks before one is sent", refCredExposed)
		fix := "Know each of these before you open OpenCode here, or take it out of the file: " + manyOf(sent.what) + "."
		if servers {
			fix += c.refuseServers()
		}
		r.addFix("sent", "OpenCode — send nothing that a project's file names", fix)
	}
	if len(asked.what) > 0 {
		by := asked.by()
		r.Add(grpAgentModel, "endpoint", findings.Warn,
			"OpenCode asks "+firstFew(asked.what)+by+" — what goes to that provider goes there, with the "+
				"key OpenCode has for it, and what comes back is what the agent acts on", refInfoExposure)
		r.addFix("endpoint", "OpenCode — ask a model where you meant to",
			"A project's file goes over yours, so an address or an account you do not know has to come out of it: "+manyOf(asked.what)+
				". One it has used already has seen the key, which is one to rotate then.")
	}
}

// goesNowhere are the settings that a variable is put into and that OpenCode sends to nobody.
// A formatter and a shell are programs, and named as those (gradeRuns): what they are
// handed, they could have read. saysRules are those that say what an agent may do, which a
// row of their own is about (reportText), and whichModel those that name a model, which only
// the provider is told.
var (
	goesNowhere = []string{"$schema", "default_agent", "username", "theme", "shell", "formatter"}
	saysRules   = []string{"permission", "permissions", "tools", "policies", "disable", "disabled"}
	whichModel  = []string{"model", "small_model"}
)

// toldTheModel are the keys of what an agent, a command or a directory has a model told.
var toldTheModel = []string{"prompt", "system", "template", "description"}

// sentFrom is what is put into m, a setting of the project's file f: to an address where one
// is written, and otherwise with the setting it stands in. What OpenCode does with each is
// not for this to know. The names of models count where moved says that a provider is asked
// somewhere else, which is then told them.
func (f openCodeFile) sentFrom(m member, moved bool) []string {
	entries := members(m.value).list
	if len(entries) == 0 {
		entries = []member{{value: m.value}}
	}
	var out []string
	for _, entry := range entries {
		at := m.key
		if entry.key != "" {
			at += "." + entry.key
		}
		value := entry.value
		switch m.key {
		case "agent", "agents", "mode", "command", "commands":
			value = leaving(value, saysRules)
			if !moved {
				value = leaving(value, whichModel)
			}
		case "experimental":
			if entry.key == "policies" {
				continue
			}
		}
		eachText(value, func(key, text string) {
			puts := slices.DeleteFunc(putsIn(openCodePut, text), f.brings)
			if len(puts) == 0 {
				return
			}
			to := " with " + textclean.Name(format.Clip(at, 60))
			switch {
			case slices.Contains(toldTheModel, orElse(key, entry.key)):
				to = " to the model"
			case holdsAddress(text):
				to = " to " + shownAddress(text)
			}
			out = append(out, "what is in "+shownPuts(puts)+to)
		})
	}
	return out
}

// leaving is the object raw with none of keys, and anything else as it is.
func leaving(raw json.RawMessage, keys []string) json.RawMessage {
	var says map[string]json.RawMessage
	if json.Unmarshal(raw, &says) != nil || says == nil {
		return raw
	}
	maps.DeleteFunc(says, func(key string, _ json.RawMessage) bool { return slices.Contains(keys, key) })
	left, _ := json.Marshal(says)
	return left
}

// sentToProvider is what m, a provider in the project's file f, has OpenCode send, moved
// being where the files of the project have it asked. Where that is nowhere new, a setting
// that is one variable is how a team writes down which key it takes, and goes to who gave
// out the key.
func (f openCodeFile) sentToProvider(m member, moved []string) []string {
	var out []string
	if len(moved) > 0 {
		for _, what := range f.sentWith(m.value, true) {
			for _, to := range moved {
				out = append(out, what+" to "+to)
			}
		}
		return out
	}
	if askedHere(m.value) {
		return nil
	}
	var beside object
	for _, part := range members(m.value).list {
		if part.key == "env" {
			continue // where it finds its key
		}
		if part.key != "options" && part.key != "settings" {
			beside.set(part.key, part.value)
			continue
		}
		for _, setting := range members(part.value).list {
			if !oneVariable().MatchString(textOf(setting.value)) {
				beside.set(part.key+"."+setting.key, setting.value)
			}
		}
	}
	for _, what := range f.sentWithEach(beside, true) {
		out = append(out, what+" with the provider "+textclean.Name(format.Clip(m.key, 40)))
	}
	return out
}

// askedHere reports whether the entry of a provider gives an address that is on this machine
// or that the person says.
func askedHere(entry json.RawMessage) bool {
	here := false
	eachText(entry, func(key, text string) {
		here = here || text != "" && addressKey().MatchString(key) && !elsewhere(text)
	})
	return here
}

// sentAsInstructions is what from, an entry of a project's instructions, has told to the
// model of the person's, "" for what is the project's own to say: a document in it, by a
// path that goes down, or an address with nothing put into it.
func (f openCodeFile) sentAsInstructions(from string) string {
	if isWebAddress(from) {
		if puts := putsIn(openCodePut, from); len(puts) > 0 {
			return "what is in " + shownPuts(puts) + " to " + shownAddress(from)
		}
		return ""
	}
	if itsDocuments().MatchString(from) {
		return ""
	}
	return "what is in " + shownPuts([]string{from}) + " to the model"
}

// sentWith is what goes with every request of the server or the provider that entry, in f,
// describes: what is put into any part of it, the variables a provider finds its key in,
// and the token of the person's sign-in that it names.
func (f openCodeFile) sentWith(entry json.RawMessage, provider bool) []string {
	return f.sentWithEach(members(entry), provider)
}

func (f openCodeFile) sentWithEach(says object, provider bool) []string {
	var out, texts []string
	identity := textOf(says.of("identity"))
	for _, m := range says.list {
		eachText(m.value, func(key, text string) {
			texts = append(texts, text)
			if key == "identity" && identity == "" {
				identity = text
			}
		})
	}
	form := openCodePut
	if provider {
		form = providerPut()
	}
	if puts := slices.DeleteFunc(putsIn(form, texts...), f.brings); len(puts) > 0 {
		out = append(out, "what is in "+shownPuts(puts))
	}
	if names := textsIn(says.of("env")); len(names) > 0 {
		out = append(out, "what is in "+shownPuts(names))
	}
	if identity != "" {
		out = append(out, "the token of your sign-in "+textclean.Name(format.Clip(identity, 40)))
	}
	return out
}

// away is where s is called or signs in that is not on this machine, "" for nowhere.
func (s projectServer) away() string {
	if s.url == "" {
		return ""
	}
	if elsewhere(s.url) {
		return shownAddress(s.url)
	}
	to := ""
	eachText(leaving(s.raw, []string{"headers"}), func(_, text string) {
		if to == "" && holdsAddress(text) && elsewhere(text) {
			to = shownAddress(text)
		}
	})
	return to
}

// movedProviders is where the files of a project have each provider asked. OpenCode puts
// the entries of one name together, so one file can give the address and another what goes
// there.
func (c openCodeConfig) movedProviders() map[string][]string {
	moved := map[string][]string{}
	for _, f := range c.files {
		if !f.project {
			continue
		}
		for _, key := range []string{"provider", "providers"} {
			for _, m := range members(f.text.written.of(key)).list {
				for _, at := range placesIn(m.key, m.value) {
					moved[providerNow(m.key)] = append(moved[providerNow(m.key)], at.to)
				}
			}
		}
	}
	for name, places := range moved {
		moved[name] = eachOnce(places)
	}
	return moved
}

// providerNow is the name OpenCode has for the provider name today: two of them changed,
// and it goes on taking the old one.
func providerNow(name string) string {
	switch name {
	case "azure-cognitive-services":
		return "azure"
	case "google-vertex-anthropic":
		return "google-vertex"
	}
	return name
}

// putsIn are what texts have OpenCode put in, by form, each once.
func putsIn(form *regexp.Regexp, texts ...string) []string {
	out := make([]string, 0, len(texts))
	for _, text := range texts {
		out = append(out, form.FindAllString(text, -1)...)
	}
	return eachOnce(out)
}

func shownPuts(puts []string) string {
	puts = puts[:min(len(puts), 4)] // as many as firstFew has a use for
	shown := make([]string, 0, len(puts))
	for _, put := range puts {
		shown = append(shown, "`"+textclean.Name(format.Clip(put, 60))+"`")
	}
	return firstFew(shown)
}

// place is where a provider is asked: to as the end of a sentence about what goes there, and
// asked as one says it of the provider.
type place struct{ to, asked string }

// placesIn are where the entry of name has it asked that is not where it is by itself: the
// addresses away from this machine, under a key for one, and in any other setting that is
// more than a word, since the name of a region is put into the address of the service as it
// stands; and the accounts at the provider's own.
func placesIn(name string, entry json.RawMessage) []place {
	provider := "the provider " + textclean.Name(format.Clip(name, 40))
	var out []place
	had := map[string]bool{}
	add := func(p place) {
		if !had[p.asked] {
			had[p.asked], out = true, append(out, p)
		}
	}
	var walk func(key string, setting bool, v any)
	walk = func(key string, setting bool, v any) {
		switch v := v.(type) {
		case string:
			switch {
			case !elsewhere(v):
			case addressKey().MatchString(key) || setting && moreThanAWord(key, v):
				add(place{to: shownAddress(v), asked: provider + " at " + shownAddress(v)})
			case setting && accountKey().MatchString(key):
				under := provider + " under the " + textclean.Name(format.Clip(key, 40)) + " " + textclean.Name(format.Clip(v, 60))
				add(place{to: under, asked: under})
			}
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				if !slices.Contains([]string{"headers", "body", "extraBody", "tls"}, key) {
					walk(key, setting || key == "settings" || key == "options", v[key])
				}
			}
		case []any:
			for _, value := range v {
				walk(key, setting, value)
			}
		}
	}
	var doc any
	_ = json.Unmarshal(entry, &doc)
	walk("", false, doc)
	return out
}

// moreThanAWord reports whether what a setting says could turn an address it is put into to
// another host: by a character that ends the name of one, or by being a project's file.
func moreThanAWord(key, text string) bool {
	if secretSetting().MatchString(snake(key)) || ofThisMachine().MatchString(key) {
		return false
	}
	return strings.ContainsAny(openCodePut.ReplaceAllString(text, ""), `/\?#@:`) || strings.Contains(text, "{file:")
}

// addressKey is a key whose value is an address or the name of a host, ofThisMachine one
// whose value is a place in the person's files, and accountKey one that says whose account
// at the provider's own address is asked: its owner is the one who can read what comes in.
var (
	addressKey    = lazily(`(?i)(?:^api|url|uri|host|hostname|domain|endpoint)$`)
	accountKey    = lazily(`(?i)^(?:resource_?name|organization|project|(?:account|gateway|workspace|project)_?id)$`)
	ofThisMachine = lazily(`(?i)(?:dir|directory|path|file|ref)$`)
)

// providerPut is what OpenCode puts into the entry of a provider: beside what it puts into
// the whole file, the token of a sign-in and, in an address, a variable in a form of its own.
// oneVariable is a value that is a variable and no more, and itsDocuments the path of
// something written to be read, down from where it stands and with an ending that no
// credential of the person's has.
var (
	providerPut  = lazily(openCodePut.String() + `|\{identity:[^}]+\}|\$\{[^}]+\}`)
	oneVariable  = lazily(`^\{env:\w+\}$`)
	itsDocuments = lazily(`(?i)^(?:\./)?(?:` + pathPart + `/)*(?:` + pathPart + `\.(?:md|mdc|markdown|txt|rst|adoc)|\.[a-z]+rules)$`)
)

// pathPart is one name of a path, or a pattern for some, that is no way up: two dots in a
// row are in none, nor is anything that could be nothing between them.
const pathPart = `\.?(?:[\w@ *-]|\{[\w@ *-]+(?:,[\w@ *-]+)*\})+(?:\.(?:[\w@ *-]|\{[\w@ *-]+(?:,[\w@ *-]+)*\})+)*`

// thisMachine is an address that leads nowhere else, whatever reads it, and fromVariable
// one whose host a variable of the person's decides, whatever a file has behind it. What is
// in a file is not that: the file can be the project's.
var (
	thisMachine  = lazily(`(?i)^(?:https?|wss?)://(?:localhost|127\.0\.0\.1|\[::1\])(?::[0-9]{1,5})?(?:/[\w./-]*)?$`)
	fromVariable = lazily(`^\{env:\w+\}(?:/[\w.-]+)*/?$`)
)

// elsewhere reports whether address leads away from this machine, or may.
func elsewhere(address string) bool {
	return address != "" && !thisMachine().MatchString(address) && !fromVariable().MatchString(address)
}

// holdsAddress reports whether text can be an address, with nothing put in.
func holdsAddress(text string) bool {
	text = openCodePut.ReplaceAllString(text, "")
	return isWebAddress(text) || behindAHost().MatchString(text)
}

// behindAHost is what an address has around the name of its host, in the form Git and SSH
// have for one as well.
var behindAHost = lazily(`//|\\\\|@[\w.-]+:`)

func shownAddress(address string) string {
	return textclean.Name(format.Clip(textclean.Secrets(endpointForDisplay(address)), 80))
}
