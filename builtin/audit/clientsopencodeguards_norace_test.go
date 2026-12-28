//go:build !race

package audit

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/aicli"
)

// So many ways lead through a pattern with a * and many a ? behind it that nobody can go them
// all. What is asked of such a list is answered in the time there is, by what is worse.
func TestAListNobodyCanFollowToItsEndIsTakenToLeaveSomething(t *testing.T) {
	behind := func(n int) []openCodeRule {
		return []openCodeRule{
			{action: "t", resource: strings.Repeat("*a", 60) + "x", effect: "allow"},
			{action: "t", resource: "*a" + strings.Repeat("?", n) + "b*", effect: "ask"},
			{action: "t", resource: "*aa" + strings.Repeat("?", n) + "c*", effect: "ask"},
			{action: "t", resource: "*x", effect: "ask"},
		}
	}
	for n, want := range map[int]bool{2: false, 40: true} {
		c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, "/w")
		if _, got := c.ruling(behind(n), "t").leaves(maybe(anything, byAny), anyRule); got != want {
			t.Errorf("%d in a row: %v, want %v", n, got, want)
		}
		if *c.tried > mostTried+mostTried/8 {
			t.Errorf("%d in a row: %d characters were held against another, and %d is the most", n, *c.tried, mostTried)
		}
	}
}

// A list no person would write is not held against every rule to its end, nor is it a
// place to hide what it opens: past what is tried, it is taken as it looks.
//
// Not under the race detector, which makes the characters it does hold against each other
// take many times as long, and there is one goroutine here.
func TestWhatIsBehindALongListIsSaid(t *testing.T) {
	list := func(n int, entry func(i int) string) string {
		entries := make([]string, n)
		for i := range entries {
			entries[i] = entry(i)
		}
		return strings.Join(entries, ", ")
	}
	long := strings.Repeat("a", 4000)
	// Read to its end by every one of them, at its length times theirs, and fits none.
	slow := func(n int, action string) string {
		return list(n, func(int) string {
			return fmt.Sprintf(`{"action": %q, "resource": "*%sb", "effect": "deny"}`, action, long[:2000])
		})
	}
	names := func(i int) string { return fmt.Sprintf(`"%s%d"`, long, i) }
	allow := func(flag string, i int) string {
		return fmt.Sprintf(`{"action": "shell", "resource": "node -%s%d*", "effect": "allow"}`, flag, i)
	}
	allows := func(i int) string { return allow(long, i) }
	const asks = `{"action": "shell", "resource": "node*", "effect": "ask"}`
	for name, tc := range map[string]struct {
		project string
		row     string // "" for none
	}{
		"plugins refused":      {`{"plugins": [` + list(100, names) + `]}`, ""},
		"plugins":              {`{"plugins": [` + list(100, names) + `], "policies": [` + slow(200, "plugin.use") + `]}`, "plugins"},
		"interpreters refused": {`{"permissions": [` + list(300, func(i int) string { return allow("x", i) }) + `, ` + asks + `]}`, ""},
		"interpreters":         {`{"permissions": [` + list(100, allows) + `, ` + asks + `, ` + slow(200, "shell") + `]}`, "shell"},
		"interpreters of agents": {`{"agents": {` + list(100, func(i int) string {
			// Little enough each, and too much together.
			return fmt.Sprintf(`"a%d": {"permissions": [%s, %s, %s]}`, i, allow(long[:1000], i), asks, slow(10, "shell"))
		}) + `}}`, "shell"},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": strings.TrimSuffix(asksShell, "}") +
				`, "policies": [{"action": "plugin.use", "resource": "a*", "effect": "deny"}]}`})
			openCodeHere(t, map[string]string{"opencode.json": tc.project})
			rows := agentRowList(t)
			for _, row := range []string{"plugins", "shell"} {
				if got := len(rowsNamed(rows, row)); (got > 0) != (row == tc.row) {
					t.Errorf("%d rows of %s, want one of %q alone", got, row, tc.row)
				}
			}
		})
	}
}

// Thousands of agents go by the same rules and the same policies, and each is asked about: what
// is the same for all of them is made ready once, and a file of a megabyte is not one that keeps
// the audit busy. In time, with much room, since that is what a repository can take, and in the
// processor's: by the clock, a machine with a build beside the test failed it.
func TestAFileOfAMegabyteIsGradedInTheTimeOfOne(t *testing.T) {
	const own, home = ".opencode/plugins/", "~/.config/opencode/plugins/"
	list := func(n int, entry func(i int) string) string {
		entries := make([]string, n)
		for i := range entries {
			entries[i] = entry(i)
		}
		return strings.Join(entries, ", ")
	}
	rule := func(action, resource, effect string) string {
		return fmt.Sprintf(`{"action":%q,"resource":%q,"effect":%q}`, action, resource, effect)
	}
	rules := func(n int, action, resource, effect string) string {
		return list(n, func(i int) string { return rule(action, strings.ReplaceAll(resource, "#", fmt.Sprint(i)), effect) })
	}
	agents := func(n int, rules string) string {
		return `"agents": {` + list(n, func(i int) string { return fmt.Sprintf(`"a%d": {"permissions": [%s]}`, i, rules) }) + `}`
	}
	asks := rule("*", "*", "ask")
	asksAll := `{"permissions": [` + asks + `]}`
	to := func(n int, name, target string) map[string]string {
		links := map[string]string{}
		for i := range n {
			links[fmt.Sprintf(name, i)] = target
		}
		return links
	}
	few := rules(4000, "edit", "d/l*#*z", "allow")
	fewByAgents := `{"permissions": [` + asks + `, ` + few + `], ` + agents(4000, rule("edit", "d/*y*z", "allow"))
	for name, tc := range map[string]struct {
		project string
		row     string // "" for none
		links   map[string]string
	}{
		"another directory by agents":        {project: fewByAgents + `, "experimental": {"machines": true}}`},
		"links by agents":                    {project: fewByAgents + `}`, row: "edits", links: to(200, "d/l%d", "../.opencode")},
		"links that lead round, by agents":   {project: fewByAgents + `}`, row: "edits", links: to(4, "d/l%d", "..")},
		"a great many links that lead aside": {project: fewByAgents + `}`, links: to(20000, "d/l%d", "../src")},
		"policies by agents":                 {project: `{"permissions": [` + asks + `], "policies": [` + rules(8000, "tool.use", "x#", "deny") + `], ` + agents(8000, "") + `}`},
		"rules for outside by agents":        {project: `{"permissions": [` + asks + `, ` + rules(8000, "external_directory", "x#", "ask") + `], ` + agents(8000, "") + `}`},
		"questions by agents that allow":     {project: `{"permissions": [` + asks + `, ` + rules(4000, "edit", own+"a#*?z", "ask") + `], ` + agents(4000, rule("edit", own+"a*.ts", "allow")+", "+rule("edit", own+"*", "ask")) + `}`},
		"questions about the home by agents that let it": {project: `{"permissions": [` + asks + `, ` + rules(3000, "edit", home+"a#*", "allow") + `, ` + rule("edit", home+"a*", "ask") + `], ` +
			agents(4000, rule("external_directory", home+"*", "allow")) + `}`, row: "edits"},
		"policies that go on by agents that allow": {project: `{"permissions": [` + asks + `], "policies": [` + rules(4000, "tool.use", "edit:"+own+"a#*?z", "deny") + `], ` +
			agents(4000, rule("edit", own+"a*.ts", "allow")+", "+rule("edit", own+"*", "ask")) + `}`},
		"many ways through a pattern": {project: `{"permissions": [` + asks + `, ` + rules(4000, "edit", strings.Repeat("*a", 60)+"x*#", "allow") + `, ` + rule("edit", "*a"+strings.Repeat("?", 40)+"b*", "ask") + `]}`, row: "edits"},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksAll})
			openCodeHere(t, map[string]string{"opencode.json": tc.project})
			linksHere(t, tc.links)
			began := processorTime(t)
			rows := agentRowList(t)
			if took := processorTime(t) - began; took > 8*time.Second {
				t.Errorf("it took the processor %s", took)
			}
			if got := len(rowsNamed(rows, "edits")); (got > 0) != (tc.row == "edits") {
				t.Errorf("%d rows of edits, want one of %q", got, tc.row)
			}
		})
	}
}

// processorTime is what this process has had of the processor so far.
func processorTime(t *testing.T) time.Duration {
	t.Helper()
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &used); err != nil {
		t.Fatal(err)
	}
	return time.Duration(used.Utime.Nano() + used.Stime.Nano())
}
