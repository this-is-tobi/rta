package hook

import (
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/credname"
)

// reachPage is the page that lists the rules a call is judged by, and
// reachSection the part of it that does.
const (
	reachPage    = "../../docs/30-boundary/42-what-your-ai-clis-did.md"
	reachSection = "## What a session touched"
)

// The page on what the AI CLIs did lists every rule a call is judged by,
// since a mark nobody can trace to a rule is a mark nobody believes, and this
// holds the page to the rules: a program, a verb or a place a credential is
// kept, added here and not there, fails it. A list of verbs is held as the
// code spells it, in one span, so that a verb moved from reading to acting
// moves on the page too.
func TestEveryReachRuleIsDocumented(t *testing.T) {
	body, err := os.ReadFile(reachPage)
	if err != nil {
		t.Fatal(err)
	}
	spans := codeSpans(sectionOf(t, string(body), reachSection))
	words := map[string]bool{}
	for span := range spans {
		for _, w := range strings.Fields(span) {
			words[w] = true
		}
	}
	for name := range programRules() {
		if !words[name] {
			t.Errorf("%s never names `%s`, which a shell command is judged by", reachPage, name)
		}
	}
	for what, list := range map[string]string{
		"the verbs an MCP tool's name reads with":         mcpReadVerbs,
		"the verbs an MCP tool's name acts with":          mcpActVerbs,
		"the verbs an MCP tool's name reveals with":       mcpRevealVerbs,
		"the verbs an MCP tool's name makes a token with": mcpMintVerbs,
		"the nouns of a credential in an MCP tool's name": mcpSecretNouns,
		"the verbs a cloud CLI's operation changes with":  cloudVerbs,
	} {
		if !spans[list] {
			t.Errorf("%s does not list %s as the code has them, in one span: `%s`", reachPage, what, list)
		}
	}
	for _, loc := range credname.HomeLocations() {
		if !spans["~/"+loc] {
			t.Errorf("%s never names `~/%s`, where a credential is kept", reachPage, loc)
		}
	}
	for _, file := range signIns() {
		if !spans[file] {
			t.Errorf("%s never names `%s`, where an AI CLI keeps its sign-in", reachPage, file)
		}
	}
}

// tellSection is the part of reachPage on the rules that tell, which lists
// what each tells of.
const tellSection = "## Telling before a call"

// Every command rta_commands tells of is on the page, as `rta <command>`, and
// one told for some keys only is written with them: `rta config set
// hooks.rules.<rule>`.
func TestEveryRtaCommandIsDocumented(t *testing.T) {
	body, err := os.ReadFile(reachPage)
	if err != nil {
		t.Fatal(err)
	}
	spans := codeSpans(sectionOf(t, string(body), tellSection))
	for _, c := range rtaCommands() {
		want := "rta " + c.Path
		if c.Arg != "" {
			want += " " + c.Arg
		}
		if !spans[want] {
			t.Errorf("%s never names `%s`, which rta_commands tells of", reachPage, want)
		}
	}
}

// Every program the nudge names is on the page, with the tools it names.
func TestEveryNudgeIsDocumented(t *testing.T) {
	body, err := os.ReadFile(reachPage)
	if err != nil {
		t.Fatal(err)
	}
	spans := codeSpans(sectionOf(t, string(body), tellSection))
	for program, n := range nudges() {
		if !spans[program] || !spans[n.Area+"_*"] {
			t.Errorf("%s never names `%s` and `%s_*`, which the nudge does", reachPage, program, n.Area)
		}
	}
}

// Every pattern destructive tells of is on the page, as the table writes it.
func TestEveryDestructivePatternIsDocumented(t *testing.T) {
	body, err := os.ReadFile(reachPage)
	if err != nil {
		t.Fatal(err)
	}
	section := sectionOf(t, string(body), tellSection)
	spans := codeSpans(section)
	for program, rules := range destructiveRules() {
		for _, r := range rules {
			if !spans[r.Pattern] {
				t.Errorf("%s never names `%s`, which destructive tells of (%s)", reachPage, r.Pattern, program)
			}
			if !strings.Contains(section, r.Does) {
				t.Errorf("%s never says what `%s` does as the tell says it: %q", reachPage, r.Pattern, r.Does)
			}
		}
	}
}

// sectionOf is the part of a page from the heading to the next heading of
// its level or above.
func sectionOf(t *testing.T, page, heading string) string {
	t.Helper()
	start := strings.Index(page, "\n"+heading+"\n")
	if start < 0 {
		t.Fatalf("%s has no heading %q", reachPage, heading)
	}
	rest := page[start+1:]
	if end := strings.Index(rest[len(heading):], "\n## "); end >= 0 {
		return rest[:len(heading)+end]
	}
	return rest
}

// codeSpans are the inline code spans of a piece of markdown, out of its
// fenced blocks, whose sample output is no list of rules.
func codeSpans(markdown string) map[string]bool {
	spans := map[string]bool{}
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for i, part := range strings.Split(line, "`") {
			if i%2 == 1 {
				spans[part] = true
			}
		}
	}
	return spans
}
