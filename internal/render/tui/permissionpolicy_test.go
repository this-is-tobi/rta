package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/policy"
)

// underPolicy has the test run in a directory of its own whose policy is body, and answers
// the file.
func underPolicy(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	file := filepath.Join(dir, policy.RepoFile)
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// A capability the policy lets nobody issue a grant for was shown as one an agent reaches
// with a grant: the column said `write` and the line above the bar "a grant you issue
// first", of a grant that `rta grant allow` refuses to issue. No agent can call it, so it
// has the word of the others no agent can call. What takes no grant is not the policy's to
// refuse, and one grant that is left is enough to keep the class's own word.
func TestACapabilityThePolicyLeavesNoGrantIsNoAgents(t *testing.T) {
	two := environmentsOver("db", "db2")
	p := two.Profiles["for-db"]
	p.Plugins["db/analytics"] = p.Plugins["db"]
	for name, tc := range map[string]struct {
		policy string
		cfg    config.Config
		want   map[string]string
	}{
		"a capability never granted": {"never: [own.write, own.read]\n", config.Config{},
			map[string]string{"own.write": "write · yours", "own.read": "read", "db.status": "read"}},
		"a plugin never granted": {"never: [db]\n", two,
			map[string]string{"db.status": "read · yours", "db.list": "read · yours", "db2.status": "read by grant", "own.write": "write"}},
		"the only connection never named": {"never-profile: [for-db]\n", two,
			map[string]string{"db.status": "read · yours", "db2.status": "read by grant", "own.write": "write"}},
		"one of its connections never named": {"never-profile: [for-db/analytics]\n", two,
			map[string]string{"db.status": "read by grant"}},
		"a record required of what has none": {"require-scope: [own.write]\n", config.Config{},
			map[string]string{"own.write": "write · yours", "own.read": "read"}},
		"a time and nothing refused": {"max-ttl: 15m\n", two,
			map[string]string{"db.status": "read by grant", "own.write": "write"}},
	} {
		t.Run(name, func(t *testing.T) {
			underPolicy(t, tc.policy)
			m, _ := connectedModel(t, tc.cfg)
			m = press(t, m, "b")
			for id, want := range tc.want {
				if got := permissionShown(t, m, id); got != want {
					t.Errorf("%s is %q, want %q", id, got, want)
				}
			}
		})
	}
}

// The line above the bar says that it is the policy, and which file, and says less where
// there is less room and never a part of a path.
func TestTheLineSaysThePolicyRefusesAndWhichFile(t *testing.T) {
	file := underPolicy(t, "never: [own.write]\n")
	m, _ := connectedModel(t, config.Config{})
	m = selecting(t, press(t, m, "b"), "own.write")
	refuses := "the policy refuses every grant"
	full := "write · " + refuses + " — " + file
	seen := map[string]bool{}
	for width := 46; width <= 90+len(file); width++ {
		sized, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		line := strings.TrimRight(lineAboveTheBar(sized.(Model)), " ")
		_, said, _ := strings.Cut(line, "  ·  ")
		if !slices.Contains([]string{full, strings.TrimPrefix(full, "write · "), refuses, "refused by policy"}, said) {
			t.Fatalf("%d columns: the line ends %q", width, said)
		}
		seen[said] = true
	}
	if len(seen) != 4 {
		t.Errorf("premise: from a narrow terminal to a wide one the line has each of its forms, and it had %v", seen)
	}
}

// The search box ends its rows with the words of the catalogue, under a policy too.
func TestTheSearchSaysWhatThePolicyLeavesAnAgent(t *testing.T) {
	underPolicy(t, "never: [db]\n")
	m, _ := connectedModel(t, environmentsOver("db", "db2"))
	found := searchingFor(t, m, "status")
	for id, want := range map[string]string{"db.status": "read · yours", "db2.status": "read by grant"} {
		line := strings.TrimRight(frameLineWith(t, plain(found.View().Content), " "+id+"  "), " │↓")
		if !strings.HasSuffix(line, "  "+want) {
			t.Errorf("the row of %s is %q, want it to end with %q", id, line, want)
		}
	}
}

// No grant is taken without the policy it has to be under: with one that does not read, the
// gate counts none that stands and `rta grant allow` issues none. So each capability that
// takes a grant is nobody's to give until the file is put right, and the line says so and
// how to see what is wrong. A read that takes none runs as before.
func TestAPolicyThatDoesNotReadLeavesNoGrant(t *testing.T) {
	underPolicy(t, "nevr: [db]\n")
	m, _ := connectedModel(t, environmentsOver("db"))
	if _, verr := grant.Load(); verr == nil {
		t.Fatal("premise: a policy that does not read refuses the grants that stand")
	}
	if verr := grant.CheckCeiling("own.write", "", ""); verr == nil {
		t.Fatal("premise: a policy that does not read refuses the grants asked for")
	}
	m = press(t, m, "b")
	for id, want := range map[string]string{
		"own.read": "read", "db2.status": "read", "own.write": "write · yours", "db.status": "read · yours",
	} {
		if got := permissionShown(t, m, id); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
	line := strings.TrimRight(lineAboveTheBar(selecting(t, m, "own.write")), " ")
	if want := "write · every grant is refused until the policy is put right — rta policy show"; !strings.HasSuffix(line, want) {
		t.Errorf("the line is %q, want it to end with %q", line, want)
	}
}

// A policy written, or taken away, while the catalogue is on the screen is read with the
// profiles, by the same tick.
func TestThePermissionWordsFollowAPolicyWrittenWhileTheCatalogueIsOpen(t *testing.T) {
	file := underPolicy(t, "max-ttl: 15m\n")
	m, _ := connectedModel(t, config.Config{})
	m = press(t, m, "b")
	for _, step := range []struct{ policy, want string }{
		{"max-ttl: 15m\n", "write"}, {"never: [own]\n", "write · yours"}, {"never: [db]\n", "write"},
	} {
		if err := os.WriteFile(file, []byte(step.policy), 0o600); err != nil {
			t.Fatal(err)
		}
		m = ticked(t, m)
		if got := permissionShown(t, m, "own.write"); got != step.want {
			t.Errorf("one tick after the policy says %q, own.write is %q, want %q", step.policy, got, step.want)
		}
	}
}

// The keys' page explains the word a second time where it has a second meaning, and names
// the file whole however narrow the terminal is, since the line above the bar seldom can.
func TestTheCataloguesHelpNamesThePolicyThatRefuses(t *testing.T) {
	legend := func(m Model) string {
		lines, _ := press(t, m, "?").helpList()
		for _, line := range lines {
			if w := ansi.StringWidth(line); w > m.width-4 {
				t.Errorf("%d columns: a line of the overlay is %d cells: %q", m.width, w, ansi.Strip(line))
			}
		}
		return strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, " "))), "")
	}
	for _, width := range []int{44, 60, 80, 120, 200} {
		file := underPolicy(t, "never: [own.write]\n")
		m, _ := connectedModel(t, config.Config{})
		m = press(t, sizedModel(t, m, width, 40), "b")
		if want := strings.ReplaceAll("yours alone or the policy refuses every grant — "+file, " ", ""); !strings.Contains(legend(m), want) {
			t.Errorf("%d columns: the overlay does not say %q:\n%s", width, want, legend(m))
		}
		// A policy that refuses nothing here has nothing to explain.
		if err := os.WriteFile(file, []byte("max-ttl: 15m\nnever: [other]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if said := legend(ticked(t, m)); strings.Contains(said, "policy") {
			t.Errorf("%d columns: the overlay speaks of a policy that refuses nothing here:\n%s", width, said)
		}
	}
}
