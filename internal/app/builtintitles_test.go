package app

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A built-in's overview is a tile the dashboard shows without being asked, so
// each names what it shows. Titles are also what tells two tiles apart at a
// glance, so no two built-ins share one, and none says again what the ID drawn
// beside it already does, which is the note sdktest gives a plugin author.
//
// So does one that states how often its tile is run again: it is made to be put on a
// dashboard, and a panel of certificates was headed `cert.expiry` between Object storage
// and Volume usage.
func TestEveryBuiltInOverviewNamesWhatItShows(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	overviews := 0
	titled := map[string]string{}
	for _, c := range reg.Capabilities() {
		if strings.HasSuffix(c.ID, ".overview") {
			overviews++
			if c.Title == "" {
				t.Errorf("%s has no title, so its tile is headed by the ID alone", c.ID)
			}
		}
		if c.Title == "" {
			if c.Refresh > 0 && c.Safety == plugin.Read {
				t.Errorf("%s states the pace of its tile and has no title to head it with", c.ID)
			}
			continue
		}
		if other, taken := titled[strings.ToLower(c.Title)]; taken {
			t.Errorf("%s and %s are both titled %q", other, c.ID, c.Title)
		}
		titled[strings.ToLower(c.Title)] = c.ID
		if strings.EqualFold(c.Title, c.ID) || strings.EqualFold(c.Title, plugin.Namespace(c.ID)) {
			t.Errorf("%s is titled %q, which the ID beside it already says", c.ID, c.Title)
		}
	}
	if overviews == 0 {
		t.Fatal("no built-in overview found: the check has nothing to hold")
	}
}
