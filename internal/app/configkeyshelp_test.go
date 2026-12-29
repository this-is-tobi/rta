package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
)

// The help every refusal of a key sends a reader to lists each key that can be
// completed, with what it takes and what it is when the file does not state it, and
// is read on a terminal of eighty columns.
func TestTheHelpOfConfigSetListsEveryKeyWithWhatItTakes(t *testing.T) {
	reg := configRegistry(t)
	root := NewRoot(reg, "test")
	cmd, _, err := root.Find([]string{"config", "set"})
	if err != nil {
		t.Fatal(err)
	}
	help := drawn(cmd)
	_, keys, found := strings.Cut(help, "KEYS\n")
	if !found {
		t.Fatalf("the help has no list of keys:\n%s", help)
	}
	for _, line := range strings.Split(help, "\n") {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("%d columns wide: %q", ansi.StringWidth(line), line)
		}
	}
	said := " " + strings.Join(strings.Fields(keys), " ") + " "
	listed := 0
	for _, name := range configKeyNames(reg) {
		if strings.HasPrefix(name, "plugins.") {
			continue
		}
		listed++
		k, verr := resolveConfigKey(reg, name)
		if verr != nil {
			t.Fatal(verr)
		}
		takes := k.Takes
		if len(k.Options) > 0 {
			takes = format.Or(k.Options)
		}
		if takes == "" || k.Default == "" {
			t.Errorf("%s says neither what it takes (%q) nor what it is without one (%q)", name, takes, k.Default)
		}
		if want := " " + name + " " + takes + "; left out, " + k.Default + " "; !strings.Contains(said, want) {
			t.Errorf("the help does not list %q:\n%s", want, keys)
		}
	}
	if listed < 20 || !strings.Contains(said, " plugins.<plugin>.<key> ") {
		t.Errorf("%d keys listed, and a plugin's own: %s", listed, keys)
	}
}

// Whoever names a block instead of a key is given the keys to choose from, set or
// got, and a line that sets one.
func TestABlockOfKeysIsRefusedWithTheKeysItHolds(t *testing.T) {
	reg := configRegistry(t)
	for _, c := range []struct {
		block, code string
		keys        []string
	}{
		{"theme", "core.config.set.block", append(theme.Fields(), theme.GradesKey)},
		{"hooks", "core.config.key.block", []string{"keep", "max_mb", "rules.secret", "usage_keep", "plans.copilot"}},
		{"hooks.rules", "core.config.key.block", []string{"rule_of_two", "secret", "destructive", "nudge", "rta_commands"}},
		{"dashboard", "core.config.key.block", []string{"width", "height", "refresh", "hidden", "order"}},
		{"plugins.net", "core.config.set.block", []string{"timeout", "ping.count"}},
	} {
		for _, args := range [][]string{{"config", "set", c.block, "x"}, {"config", "get", c.block}} {
			_, errOut, _, err := configRun(t, reg, "", args...)
			code := c.code
			if args[1] == "get" {
				code = "core.config.unset"
			}
			if err == nil || codeOf(t, errOut) != code {
				t.Errorf("%q: err = %v, want %s\n%s", args, err, code, errOut)
			}
			words := strings.FieldsFunc(errOut, func(r rune) bool { return strings.ContainsRune(" ,:\n\"", r) })
			for _, key := range c.keys {
				if !slices.Contains(words, key) {
					t.Errorf("%q does not name %s:\n%s", args, key, errOut)
				}
			}
			if !strings.Contains(errOut, "rta config set "+c.block+".") {
				t.Errorf("%q shows no line that sets one:\n%s", args, errOut)
			}
		}
	}
}

// What tab says of a key with a closed set of values is said in those values.
func TestAKeysDescriptionNamesNoValueItRefuses(t *testing.T) {
	k, verr := resolveConfigKey(configRegistry(t), "theme."+theme.GradesKey)
	if verr != nil {
		t.Fatal(verr)
	}
	for _, mode := range theme.GradeModes() {
		if !strings.Contains(k.Help, mode) {
			t.Errorf("%q does not name %s", k.Help, mode)
		}
	}
	if strings.Contains(k.Help, "none") {
		t.Errorf("%q offers none, which is refused", k.Help)
	}
}
