package policy

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The answer is about every grant there could be, so it is held to each of them in turn: on
// the capability and on its plugin, with a record and without, for each connection. A grant
// with a record is one only where the capability takes one (`rta grant allow` refuses the
// others).
func TestForbidsEveryGrantIsTrueWhereNoneIsLeft(t *testing.T) {
	record := plugin.Capability{ID: "kv.get", Scope: "key"}
	bare := plugin.Capability{ID: "pg.query"}
	prod, both := []string{"prod", "prod/analytics"}, []string{"prod", "staging"}
	for name, tc := range map[string]struct {
		ceiling Ceiling
		c       plugin.Capability
		refs    []string
		want    bool
	}{
		"no policy":                            {Ceiling{}, bare, nil, false},
		"no policy and a connection":           {Ceiling{}, bare, prod, false},
		"the capability is never granted":      {Ceiling{Never: []string{"pg.query"}}, bare, nil, true},
		"its plugin is never granted":          {Ceiling{Never: []string{"pg"}}, bare, both, true},
		"another of the plugin is never":       {Ceiling{Never: []string{"pg.dump"}}, bare, nil, false},
		"its environment is never named":       {Ceiling{NeverProfile: []string{"prod"}}, bare, prod, true},
		"one of two is never named":            {Ceiling{NeverProfile: []string{"prod"}}, bare, both, false},
		"one instance is never named":          {Ceiling{NeverProfile: []string{"prod/analytics"}}, bare, prod, false},
		"each is refused by its own rule":      {Ceiling{NeverProfile: []string{"prod", "staging"}}, bare, both, true},
		"a call that names no connection":      {Ceiling{NeverProfile: []string{"prod"}}, bare, nil, false},
		"a record is required and it has one":  {Ceiling{RequireScope: []string{"kv"}}, record, nil, false},
		"a record is required and it has none": {Ceiling{RequireScope: []string{"pg"}}, bare, nil, true},
		"a longest time refuses none":          {Ceiling{MaxTTL: 1}, bare, prod, false},
	} {
		if got := tc.ceiling.ForbidsEveryGrant(tc.c, tc.refs); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
		refs, left := tc.refs, 0
		if len(refs) == 0 {
			refs = []string{""}
		}
		records := []string{""}
		if tc.c.Scope != "" {
			records = append(records, "a-record")
		}
		for _, target := range []string{tc.c.ID, plugin.Namespace(tc.c.ID)} {
			for _, scope := range records {
				for _, ref := range refs {
					if tc.ceiling.Forbids(target, scope, ref) == "" {
						left++
					}
				}
			}
		}
		if (left == 0) != tc.want {
			t.Errorf("%s: premise: %d grants are left, and the case says %v", name, left, tc.want)
		}
	}
}
