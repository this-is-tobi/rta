package agent

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/usage"
)

// The pages list the CLIs from the registry, so one that is added is in every
// sentence that names them: with the figures it has, or with why it has none.
func TestThePagesNameEveryCLIInTheRegistry(t *testing.T) {
	description, plans, spend := capability(t, "agent.usage").Description, emptyPlans(), emptySpend()
	for _, c := range hook.CLIs() {
		if c.Install == nil {
			continue
		}
		holds := func(page, text, want string) {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %s does not say %q:\n%s", c.Label, page, want, text)
			}
		}
		if c.Plan.Windows != "" {
			holds("the page's description", description, windowsOf(c))
			holds("the page with no plan", plans, c.Label)
		}
		if c.Plan.Stated {
			holds("the page's description", description, allowanceKey(c))
		}
		if slices.Contains(usage.Histories(), c.Name) {
			holds("the page with no history", spend, c.ShortLabel())
		} else {
			holds("the page with no history", spend, c.NoHistory)
		}
	}
}

func TestACLIHereWithNoFiguresSaysWhy(t *testing.T) {
	for _, c := range hook.CLIs() {
		if c.Install == nil {
			continue
		}
		env := hook.Env{Home: t.TempDir(), Getenv: func(string) string { return "" },
			LookPath: func(name string) (string, error) {
				if name == c.Bin {
					return "/bin/" + name, nil
				}
				return "", exec.ErrNotFound
			}}
		rows, err := planWindows(t.TempDir(), env, time.Now())
		if err != nil || len(rows) != 1 || rows[0].CLI != c.Label || rows[0].Note != c.Plan.NoneYet {
			t.Errorf("%s alone on a machine, with no figures: %+v (%v), want %q", c.Label, rows, err, c.Plan.NoneYet)
		}
	}
}
