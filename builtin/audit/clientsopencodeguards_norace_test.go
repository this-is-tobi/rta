//go:build !race

package audit

import (
	"fmt"
	"strings"
	"testing"
)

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
