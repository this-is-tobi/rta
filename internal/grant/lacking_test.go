package grant

import (
	"slices"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// What a call lacks is what the gate would refuse it for: the two are asked of the same
// calls and the same grants, one that counts its uses among them.
func TestWhatACallLacksIsWhatTheGateMisses(t *testing.T) {
	list := plugin.Capability{ID: "kv.each", Safety: plugin.Write, Scope: "key"}
	move := plugin.Capability{ID: "kv.rename", Safety: plugin.Write, Scope: "key", ScopeAlso: []string{"to"}}
	bare := plugin.Capability{ID: "kv.env", Safety: plugin.Write}
	by := Caller{Agent: "claude"}
	now := time.Now()
	held := func(target, scope string, uses int) Grant {
		return Grant{Target: target, Scope: scope, Agent: "claude", MaxUses: uses, Issued: now, Expires: now.Add(time.Hour)}
	}
	for name, tc := range map[string]struct {
		c       plugin.Capability
		values  map[string]any
		records []string
		grants  []Grant
		missing []string
		leansOn int
	}{
		"a use for each":          {list, map[string]any{"key": []any{"p/a", "p/b"}}, []string{"p/a", "p/b"}, []Grant{held("kv.each", "p/", 2)}, nil, 1},
		"a use for one of two":    {list, map[string]any{"key": []any{"p/a", "p/b"}}, []string{"p/a", "p/b"}, []Grant{held("kv.each", "p/", 1)}, []string{"p/b"}, 1},
		"and another's for it":    {list, map[string]any{"key": []any{"p/a", "p/b"}}, []string{"p/a", "p/b"}, []Grant{held("kv.each", "p/", 1), held("kv", "", 1)}, nil, 2},
		"both ends of a rename":   {move, map[string]any{"key": "p/a", "to": "p/b"}, []string{"p/a", "p/b"}, []Grant{held("kv.rename", "p/", 1)}, nil, 1},
		"arguments left out":      {move, map[string]any{"…": "17000 bytes of arguments, omitted"}, []string{"p/a", "p/b"}, []Grant{held("kv.rename", "p/", 1)}, []string{"p/b"}, 1},
		"no record at all":        {list, nil, []string{""}, []Grant{held("kv.each", "a", 0)}, []string{""}, 0},
		"a capability with none":  {bare, nil, []string{""}, []Grant{held("kv.env", "", 1)}, nil, 1},
		"one that takes none now": {bare, nil, []string{"db"}, []Grant{held("kv.env", "other", 0)}, []string{"db"}, 0},
		"nothing held":            {list, map[string]any{"key": "a"}, []string{"a"}, nil, []string{"a"}, 0},
	} {
		missing, covering := Lacking(tc.c, tc.values, tc.records, tc.grants, by)
		if !slices.Equal(missing, tc.missing) || len(covering) != tc.leansOn {
			t.Errorf("%s: missing %q beside %d grants, want %q beside %d", name, missing, len(covering), tc.missing, tc.leansOn)
		}
		if refused := checkAgainst(tc.c, tc.values, tc.grants, by) != nil; name != "arguments left out" && name != "one that takes none now" && refused != (len(missing) > 0) {
			t.Errorf("%s: the gate refuses it %v, and it is said to lack %q", name, refused, missing)
		}
	}
}

// A pace that is used up covers the call, which has only to wait, and what is handed back
// still says how it is used up.
func TestAPaceThatIsUsedUpIsNotLacking(t *testing.T) {
	now := time.Now()
	paced := Grant{Target: "kv.each", Agent: "claude", RateMax: 1, RateWindow: "1h", Recent: []time.Time{now}, Issued: now, Expires: now.Add(time.Hour)}
	c := plugin.Capability{ID: "kv.each", Safety: plugin.Write, Scope: "key"}
	held := []Grant{paced}
	missing, covering := Lacking(c, map[string]any{"key": "a"}, []string{"a"}, held, Caller{Agent: "claude"})
	if len(missing) != 0 || len(covering) != 1 || len(covering[0].Recent) != 1 || len(held[0].Recent) != 1 {
		t.Errorf("missing %q beside %+v, held %+v", missing, covering, held)
	}
	// No window has room for two calls where one is all it ever lets through.
	if missing, _ := Lacking(c, map[string]any{"key": []any{"a", "b"}}, []string{"a", "b"}, held, Caller{Agent: "claude"}); !slices.Equal(missing, []string{"b"}) {
		t.Errorf("missing %q, want the record no wait lets through", missing)
	}
}

// Spending a call off grants in hand is what the gate does to the ones it keeps: the same
// ones are leant on, the same uses are gone, and what was handed in is as it was.
func TestSpendingInHandIsWhatTheGateSpends(t *testing.T) {
	c := plugin.Capability{ID: "kv.each", Safety: plugin.Write, Scope: "key"}
	by, now := Caller{Agent: "claude"}, time.Now()
	for name, tc := range map[string]struct {
		grants []Grant
		uses   []int
		ok     bool
	}{
		"one use":          {[]Grant{{Target: "kv.each", Agent: "claude", Scope: "p/", MaxUses: 1}}, []int{1, 1}, true},
		"two uses":         {[]Grant{{Target: "kv.each", Agent: "claude", Scope: "p/", MaxUses: 2}}, []int{1, 2}, true},
		"another agent's":  {[]Grant{{Target: "kv.each", Agent: "copilot"}, {Target: "kv.each", Agent: "claude", MaxUses: 1}}, []int{1, 1}, true},
		"a pace of one":    {[]Grant{{Target: "kv.each", Agent: "claude", RateMax: 1, RateWindow: "1h"}}, []int{1, 1}, true},
		"on another of it": {[]Grant{{Target: "kv.each", Agent: "claude", Scope: "q/"}}, nil, false},
	} {
		grants := slices.Clone(tc.grants)
		for i := range grants {
			grants[i].Issued, grants[i].Expires = now, now.Add(time.Hour)
		}
		left := grants
		for call, uses := range tc.uses {
			after, covering, ok := Spend(c, map[string]any{"key": "p/a"}, []string{"p/a"}, left, by)
			if want := call == 0 || uses > tc.uses[call-1]; ok != want || (ok && len(covering) != 1) {
				t.Fatalf("%s: call %d goes on %v by %+v, want %v", name, call, ok, covering, want)
			}
			total := 0
			for _, g := range after {
				total += g.Uses
			}
			if total != uses {
				t.Errorf("%s: %d uses are gone after call %d, want %d", name, total, call, uses)
			}
			left = after
		}
		if _, _, ok := Spend(c, map[string]any{"key": "p/a"}, []string{"p/a"}, grants, by); ok != tc.ok {
			t.Errorf("%s: goes on %v, want %v", name, ok, tc.ok)
		}
		for i := range grants {
			if grants[i].Uses != 0 || len(grants[i].Recent) != 0 {
				t.Errorf("%s: the grants handed in were spent from: %+v", name, grants[i])
			}
		}
	}
}
