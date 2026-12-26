//go:build !race

// One goroutine reads files of a hundred thousand rules here: the race detector finds
// nothing in that, and takes seventeen times as long to say so.

package audit

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// OpenCode adds the rules of all files by one call, which takes only so many.
func TestMoreRulesThanOpenCodeAddsHaveItReadNone(t *testing.T) {
	const asks = `{"action":"a","resource":"b","effect":"ask"}`
	of := func(rules int) string { return `{"permissions": [` + strings.Repeat(asks+",", rules-1) + asks + "]}" }
	for name, tc := range map[string]struct {
		here map[string]string
		row  string
	}{
		"as many as it takes":  {map[string]string{"opencode.json": of(mostRules - 10)}, ""},
		"more in one":          {map[string]string{"opencode.json": of(mostRules + 1)}, "opencode.json, a file of this project, makes it more than 100000 rules"},
		"more in one agent":    {map[string]string{"opencode.json": `{"agents": {"a": ` + of(mostRules+1) + "}}"}, "opencode.json, a file of this project, makes it more"},
		"more in two together": {map[string]string{"opencode.json": of(mostRules / 2), ".opencode/opencode.json": of(mostRules / 2)}, ".opencode/opencode.json, a file of this project, makes it more"},
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
		openCodeHere(t, tc.here)
		if rows := rowsNamed(agentRowList(t), "shell"); tc.row == "" && len(rows) > 0 || tc.row != "" && !has(rows, findings.Fail, tc.row, "no rule of any file") {
			t.Errorf("%s: the rows are %v, want one with %q", name, rows, tc.row)
		}
	}
}
