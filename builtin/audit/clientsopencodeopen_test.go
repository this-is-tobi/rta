package audit

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// letting is a list of rules about action, each a pattern behind what it says of it.
func letting(action string, rules ...string) []openCodeRule {
	out := slices.Clone(openCodeDefaults)
	for _, rule := range rules {
		effect, resource, _ := strings.Cut(rule, " ")
		out = append(out, openCodeRule{action: action, resource: resource, effect: effect})
	}
	return out
}

// A list that allows everything and asks about one name lets every other be used, whichever
// name it is, and one that asks about all there is lets nothing.
func TestNoNameInARuleHidesWhatItLeavesOpen(t *testing.T) {
	c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, t.TempDir())
	for what, of := range map[string]struct {
		action string
		lets   func(openCodeConfig, []openCodeRule) (openCodeRule, bool)
		cases  map[string]bool // by rules, one after another
	}{
		"commands": {"shell", openCodeConfig.letsShell, map[string]bool{
			"allow *; ask *zqxj*":                            true,
			"allow *; ask * ?*":                              true, // one word is a command
			"allow *; ask ??*":                               true,
			"allow *; ask ?*":                                false,
			"allow *; ask * *":                               false, // which is all of them
			"allow *; ask *; allow git *":                    false,
			"ask *; allow ???":                               true,
			"ask *; allow ?* ?*":                             true,
			"ask *; allow ? ?*; ask ? *":                     false,
			"ask *; allow bash *; ask *zqxj*":                true,
			"ask *; allow bash *; ask bash ?*":               false,
			"ask *; allow bash *; ask bash -c *":             true,
			"ask *; allow bash *; ask bash* *":               false,
			"ask *; allow b?sh *; ask *zqxj*":                true,
			"ask *; allow b?sh *; ask b?sh ?*":               false,
			"ask *; allow b?sh *; ask bash *":                false, // and there is no other so called
			"ask *; allow ?ash *; ask bash *":                true,
			"ask *; allow *sh *; ask *zqxj*":                 true,
			"ask *; allow * --version; ask *zqxj*":           true,
			"ask *; allow * --version; ask * --version":      false,
			"ask *; allow python3.1? *":                      true,
			"ask *; allow /opt/homebrew/opt/bash/bin/bash *": true,
			"ask *; allow env FOO=1 bash *":                  true,
			"ask *; allow * --version; ask /*; ask b*; ask c*; ask d*; ask e*; ask f*; ask k*; ask n*; ask o*; ask p*; ask r*; ask s*; ask t*; ask u*; ask x*; ask z*": true, // awk is left, and has a shell in it
			"ask *; allow python3.1? -m pytest *":                false,
			"ask *; allow node*.js":                              true,
			"ask *; allow ?it *":                                 false,
			"ask *; allow /usr/local/bin/*":                      true,
			"ask *; allow n* --test *":                           true,
			"ask *; allow npm run *; allow go test *":            false,
			"allow *; ask *a*; ask *e*; ask *i*; ask *o*":        true,
			"allow *; ask *[*; deny *(*; ask *)*; ask *.; ask x": true,
		}},
		"files of its own": {"edit", openCodeConfig.letsOwnFiles, map[string]bool{
			"allow *; ask *any*; ask opencode.json*":          true,
			"ask *; allow .opencode/plugins/lint.ts":          true,
			"ask *; allow .opencode/plugins/lint.md":          false,
			"ask *; allow .opencode/plugins/lint/index.mjs":   true,
			"ask *; allow .opencode/plugin/lint/package.json": true,
			"ask *; allow .opencode/agents/docs/*":            true,
			"ask *; allow .opencode/modes/docs/*":             false,
			"ask *; allow .opencode/skills/notes.md":          true,
			"ask *; allow *.test.ts":                          true,
			"ask *; allow .opencode/notes/*":                  false,
			"ask *; allow *.txt":                              false,
			"ask *; allow src/*":                              false,
			"ask *; allow opencode.js?n":                      true,
			"allow *; ask .opencode/*; ask opencode.json*; ask .claude/*; ask .agents/*; ask /*":                             false,
			"allow *; ask .opencode/*; ask opencode.json*; ask .claude/*; ask .agents/*":                                     true, // those at home
			"allow *; ask .opencode/*; ask opencode.json*; ask .claude/*; ask .agents/*; ask /nobody/ada/.config/opencode/*": true, // and the skills there
			"ask *; allow /nobody/ada/.config/opencode/plugins/lint.ts":                                                      true,
			"ask *; allow /nobody/ada/.config/opencode/skills/x/SKILL.md":                                                    true,
			"ask *; allow /nobody/ada/.claude/skills/*":                                                                      true,
			"ask *; allow /nobody/ada/.claude/settings.json":                                                                 false,
			"ask *; allow ../.opencode/*":                                                                                    false, // which is nobody's here
		}},
		".env files": {"read", openCodeConfig.letsEnvFiles, map[string]bool{
			"allow *; ask .env; ask .env.local; ask .env.production": true,
			"allow *; ask .env*": true, // one in a directory
			"allow *; ask *.env; ask *.env.local; ask *.env.production": true,
			"allow *; ask *.env*":                                               false,
			"allow *; ask *.env; ask *.env.*":                                   false,
			"allow *; ask *.env; ask *.env.*; allow *.env.example":              false,
			"allow *; ask *.env; ask *.env.*; allow *.env.sample; allow *.dist": false,
			"allow *; ask **/.env*":                                             true, // the first directory's own
			"allow apps/web/.env":                                               true,
			"allow apps/web/.env.preview":                                       true,
			"allow apps/*/.env*; ask *.env.production":                          true,
			"allow apps/web/.env*; ask *.env; ask *.env.*":                      false,
			"allow src/*":     false,
			"allow **/src/**": false,
			"allow *.md; allow *.ts; allow docs/*.test": false,
			"allow *.staging": true,
			"allow *.local; ask .env.local; ask */.env.local; ask .env.*.local":  true, // one of a kind, in a directory
			"allow *.local; ask *.env.local; ask *.env.*.local":                  false,
			"allow *; ask .env; ask .env.*; ask */.env; ask */.env.*; ask .env/": false,
		}},
	} {
		for rules, want := range of.cases {
			c.tried = new(int)
			if rule, got := of.lets(*c, letting(of.action, strings.Split(rules, "; ")...)); got != want {
				t.Errorf("%s by %q: %v (%+v), want %v", what, rules, got, rule, want)
			}
		}
	}
}

// Of a project OpenCode goes by the files above where it is opened as well, and calls them by
// the way there.
func TestAFileOfTheProjectsAboveIsOneOfOpenCodesOwn(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action": "*", "resource": "*", "effect": "ask"},
		{"action": "edit", "resource": "../.opencode/*", "effect": "allow"}]}`})
	root := openCodeHere(t, map[string]string{".git/HEAD": "ref: refs/heads/main\n", "sub/a.txt": "a"})
	if rows := rowsNamed(agentRowList(t), "edits"); len(rows) > 0 {
		t.Errorf("at the root, where it is another project's: %v", rows)
	}
	t.Chdir(root + "/sub")
	if rows := rowsNamed(agentRowList(t), "edits"); len(rows) != 1 {
		t.Errorf("under it: %v, want one row", rows)
	}
}

// A disk of a Mac takes the long s for an s and the sign for kelvin for a k, and OpenCode's matcher
// neither. So a rule that has one names a file that no other way to look at it finds.
func TestALetterThatADiskTakesForAnotherNamesTheSameFile(t *testing.T) {
	for rules, want := range map[string]bool{
		"ask *; allow .opencode/plugin\u017f/*":                        true,
		"ask *; allow opencode.j\u017fon":                              true,
		"ask *; allow .claude/s\u212aills/*":                           true,
		"ask *; allow .opencode/notes\u017f/*":                         false,
		"ask *; allow .opencode/plugin\u017f/*; ask *lugin?/*":         false,
		"allow *; ask *opencode/*; ask *opencode.json*; ask *skills/*": false, // or nothing would answer the row
		"ask *; allow *\u017fx*; ask *opencode/*; ask *skills/*":       false,
	} {
		c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, t.TempDir())
		for _, anyCase := range []bool{true, false} {
			c.anyCase, c.ready = anyCase, nil
			if rule, got := c.letsOwnFiles(letting("edit", strings.Split(rules, "; ")...)); got != (want && anyCase) {
				t.Errorf("%q, any case %v: %v (%+v)", rules, anyCase, got, rule)
			}
		}
	}
}

// A list is made ready for each agent that has rules of its own, and a repository can have
// thousands of both, so that alone is some of what is tried.
func TestWhatItTakesToMakeAListReadyIsCounted(t *testing.T) {
	c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, "/w")
	const rules = 1000
	c.ruling(slices.Repeat([]openCodeRule{{action: "read", resource: "a", effect: "ask"}}, rules), "edit")
	if *c.tried < rules*aRule {
		t.Errorf("%d rules about something else count for %d, want %d for each", rules, *c.tried, aRule)
	}
}

// A policy that has some of them refused or asked about hides nothing either, and one that
// lets some of them through goes before the one behind it.
func TestAPolicyTakesBackWhatItNamesAlone(t *testing.T) {
	policy := func(action, resource, effect string) openCodeRule {
		return openCodeRule{action: action, resource: resource, effect: effect}
	}
	for name, tc := range map[string]struct {
		policies []openCodeRule // of one file, in their order
		open     bool
	}{
		"one name":               {[]openCodeRule{policy("tool.use", "shell:*zqxj*", "deny")}, true},
		"all":                    {[]openCodeRule{policy("tool.use", "shell:*", "deny")}, false},
		"all, asked":             {[]openCodeRule{policy("experimental.tool.auto", "*", "deny")}, false},
		"another tool":           {[]openCodeRule{policy("tool.use", "edit:*", "deny")}, true},
		"all but some":           {[]openCodeRule{policy("tool.use", "shell:*", "deny"), policy("tool.use", "shell:git *", "allow")}, true},
		"all but some, asked":    {[]openCodeRule{policy("tool.use", "shell:*", "deny"), policy("tool.use", "shell:git *", "allow"), policy("experimental.tool.auto", "shell:git*", "deny")}, false},
		"some and then all":      {[]openCodeRule{policy("tool.use", "shell:git *", "allow"), policy("tool.use", "shell:*", "deny")}, false},
		"what it does not say":   {[]openCodeRule{policy("tool.use", "shell:*", "deny"), policy("tool.use", "shell:*", "ask")}, false},
		"one for something else": {[]openCodeRule{policy("experimental.permission.save", "shell:*", "deny")}, true},
	} {
		c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, t.TempDir())
		c.files = []openCodeFile{{policies: tc.policies}}
		if _, open := c.letsShell(letting("shell")); open != tc.open {
			t.Errorf("%s: open is %v, want %v", name, open, tc.open)
		}
	}
}

// matcher is a pattern as the regular expression OpenCode makes of it.
func matcher(pattern string) *regexp.Regexp {
	expr := strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(strings.ReplaceAll(pattern, `\`, "/")))
	if before, ends := strings.CutSuffix(expr, " .*"); ends {
		expr = before + "( .*)?"
	}
	return regexp.MustCompile("(?s)^(?:" + expr + ")$")
}

// What is worked out from the rules is what trying every text there is would find: for lists
// put together at random, out of few enough characters that all of the short texts can be.
func TestWhatRulesLeaveIsWhatTryingEveryTextFinds(t *testing.T) {
	from := rand.New(rand.NewPCG(7, 11))
	short := func(most int) []string {
		texts := []string{""}
		for i := 0; i < len(texts) && len(texts[i]) < most; i++ {
			for _, c := range "a/ z" { // The last is in no pattern.
				texts = append(texts, texts[i]+string(c))
			}
		}
		return texts
	}
	pattern := func() string {
		var b strings.Builder
		for range 1 + from.IntN(4) {
			b.WriteByte(`aa/ \**?`[from.IntN(8)])
		}
		return b.String()
	}
	effects := []string{"allow", "ask", "deny"}
	few, more := short(5), short(7)
	const lists = 2000
	found := 0
	for range lists {
		var rules []openCodeRule
		for range 1 + from.IntN(4) {
			rules = append(rules, openCodeRule{action: "t", resource: pattern(), effect: effects[from.IntN(3)]})
		}
		var policies []openCodeRule
		for range from.IntN(3) {
			on := []string{"t:" + pattern(), pattern(), "*"}[from.IntN(3)]
			policies = append(policies, openCodeRule{action: "tool.use", resource: on, effect: effects[from.IntN(3)]})
		}
		of := map[string]*regexp.Regexp{}
		for _, rule := range slices.Concat(rules, policies) {
			of[rule.resource] = matcher(rule.resource)
		}
		lets := func(text string) bool {
			for _, p := range slices.Backward(policies) {
				if p.effect != "ask" && of[p.resource].MatchString("t:"+text) {
					if p.effect == "deny" {
						return false
					}
					break
				}
			}
			for _, rule := range slices.Backward(rules) {
				if of[rule.resource].MatchString(text) {
					return rule.effect == "allow"
				}
			}
			return false
		}
		c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, "/w")
		c.files = []openCodeFile{{policies: policies}}
		rule, got := c.ruling(rules, "t").leaves(maybe(anything, byAny), anyRule)
		want := slices.ContainsFunc(few, lets) || got && slices.ContainsFunc(more, lets)
		if got != want {
			t.Fatalf("%+v\nunder %+v\nleave something: %v (%+v), want %v", rules, policies, got, rule, want)
		}
		if got {
			found++
		}
	}
	if found < lists/4 || found > lists*3/4 {
		t.Errorf("%d of %d lists leave something, which says little about the others", found, lists)
	}
}

// An agent's own rules go behind everybody's, so what the two leave is what one list of all of
// them does, whichever of them a rule is in.
func TestAnAgentsRulesAndEverybodysAreOneList(t *testing.T) {
	from := rand.New(rand.NewPCG(3, 5))
	few := func() []openCodeRule {
		var rules []openCodeRule
		for range from.IntN(4) {
			resource := []string{"a", "b", "a*", "*b", "?", "??", "*", "a?", "*a*"}[from.IntN(9)]
			rules = append(rules, openCodeRule{action: "t", resource: resource, effect: []string{"allow", "ask", "deny"}[from.IntN(3)]})
		}
		return rules
	}
	kinds := []textKind{maybe(anything, byAny), text("ab"), text("b"), inTurn(text("a"), some(anything, byAny))}
	open := 0
	for range 3000 {
		before, own, kind := few(), few(), kinds[from.IntN(len(kinds))]
		c := openCodeConfig{tried: new(int)}
		_, want := c.ruling(slices.Concat(before, own), "t").leaves(kind, anyRule)
		c.ready = newReadyOnce()
		c.ready.before = before
		r := c.ruling(own, "t")
		var theirs []int
		if r.before != nil {
			theirs = r.before.about(kind)
		}
		if _, got := r.leavesAny(r.about(kind), theirs, kind); got != want {
			t.Fatalf("%+v\nbehind %+v\nleave something: %v, want %v", own, before, got, want)
		}
		if want {
			open++
		}
	}
	if open < 500 || open > 2500 {
		t.Errorf("%d lists leave something, which says little about the others", open)
	}
}

// Where capitals make no difference a letter is one with its capital, but for those that have
// none of one character to JavaScript. Go says that by another letter: the capital it has for
// them is one that a title begins with.
func TestALetterIsOneWithItsCapitalAsJavaScriptHasIt(t *testing.T) {
	var none []rune
	for r := rune(0); r <= 0xffff; r++ {
		upper := unicode.ToUpper(r)
		switch got := capital(r); {
		case got == upper:
		case got != r:
			t.Errorf("%U is %U, and neither itself nor its capital %U", r, got, upper)
		case r <= unicode.MaxASCII || upper > unicode.MaxASCII:
			none = append(none, r)
		}
	}
	// By the special capitals of Unicode, those with an iota below: the capital has it beside.
	var want []rune
	for _, first := range []rune{0x1f80, 0x1f90, 0x1fa0} {
		for r := first; r < first+8; r++ {
			want = append(want, r)
		}
	}
	if want = append(want, 0x1fb3, 0x1fc3, 0x1ff3); !slices.Equal(none, want) {
		t.Errorf("those with no capital are %U, want %U", none, want)
	}
}

// The same file has the same row each time.
func TestTheRowForWhatIsLeftOpenIsTheSameEachTime(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	openCodeHere(t, map[string]string{"opencode.json": `{"permissions": [
		{"action": "shell", "resource": "p* *", "effect": "allow"}, {"action": "shell", "resource": "b?sh *", "effect": "allow"},
		{"action": "shell", "resource": "*zqxj*", "effect": "ask"}, {"action": "read", "resource": "*", "effect": "allow"},
		{"action": "read", "resource": ".env", "effect": "ask"}, {"action": "edit", "resource": "*any*", "effect": "ask"}]}`})
	first := agentRowList(t)
	for _, name := range []string{"shell", "env files", "edits"} {
		if len(rowsNamed(first, name)) != 1 {
			t.Errorf("no row of %s in %v", name, first)
		}
	}
	if !has(first, findings.Fail, "shell", "`b?sh *`") {
		t.Errorf("the rule that is named is not the last of them: %v", first)
	}
	for range 5 {
		if again := joined(agentRowList(t)); again != joined(first) {
			t.Fatalf("the rows are\n%s\nand were\n%s", again, joined(first))
		}
	}
}
