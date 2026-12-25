//go:build linux || darwin

package main

import (
	"testing"

	"github.com/this-is-tobi/rta/internal/app"
)

func TestVersionFrom(t *testing.T) {
	cases := []struct {
		name, stamp, module, want string
	}{
		{"stamped release wins", "0.23.0", "v0.23.0", "0.23.0"},
		{"stamped describe wins", "v0.23.0-2-g85eb672", "(devel)", "v0.23.0-2-g85eb672"},
		// Without the v, so it compares equal to what GoReleaser stamps into
		// the archive of the same tag.
		{"go install of a tag", "dev", "v0.23.0", "0.23.0"},
		{"go install of a branch keeps the pseudo-version", "dev", "v0.23.1-0.20260920101010-85eb672c1d2e", "0.23.1-0.20260920101010-85eb672c1d2e"},
		{"checkout build stays dev", "dev", "(devel)", "dev"},
		{"no build info stays dev", "dev", "", "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := versionFrom(c.stamp, c.module); got != c.want {
				t.Errorf("versionFrom(%q, %q) = %q, want %q", c.stamp, c.module, got, c.want)
			}
		})
	}
}

// The binary is started once for one line, and hands it to the tree. A flag in front of
// the same call has every command. Counted here and not by what a start of the binary
// costs: how often one collects moves with the machine, by as much as the two differ.
func TestACommandIsNotStartedWithTheWholeTree(t *testing.T) {
	reg, err := app.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	line := len(commandsFor([]string{"gen", "uuid"}, reg).Commands())
	whole := len(commandsFor([]string{"--yes", "gen", "uuid"}, reg).Commands())
	if line == 0 || line >= whole/2 {
		t.Errorf("`rta gen uuid` is answered over %d commands, and `rta --yes gen uuid`, over the whole tree, over %d", line, whole)
	}
	t.Logf("%d commands for the line, %d for the whole tree", line, whole)
}
