package app

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/pkg/view"
)

// helpSection is the lines of one section of a page of help, and false where the page
// has none of that heading.
func helpSection(help, heading string) (string, bool) {
	_, after, found := strings.Cut(help, "\n  "+heading+"\n")
	section, _, _ := strings.Cut(after, "\n\n")
	return section, found
}

var listedFlag = regexp.MustCompile(`(?m)^    (?:-\w, )?(--[a-z-]+)`)

func flagsListed(section string) []string {
	var names []string
	for _, m := range listedFlag.FindAllStringSubmatch(section, -1) {
		names = append(names, m[1])
	}
	return names
}

// What a command takes of its own is what its help is opened for, and it stood among the
// flags every command has: five of the nine of `rta git log` are about drawing a table,
// and `--columns` was the first of them. The two are apart, the command's own first.
func TestHelpListsTheFlagsOfACommandApartFromTheOnesEveryCommandHas(t *testing.T) {
	drawing := []string{"--columns", "--help", "--no-color", "--no-trunc", "--output", "--wide"}
	root := helpTree(t)
	for _, tc := range []struct {
		path string
		own  []string
	}{
		{"git log", []string{"--file", "--limit"}},
		{"note rm", []string{"--dry-run", "--purge", "--yes"}},
		{"kv", nil},
		{"doctor", []string{"--detail", "--strict"}},
	} {
		cmd, _, err := root.Find(strings.Fields(tc.path))
		if err != nil {
			t.Fatal(err)
		}
		section, found := helpSection(plainHelp(cmd, 100), "FLAGS")
		own := flagsListed(section)
		if found != (tc.own != nil) {
			t.Errorf("`rta %s --help` has a heading for its own flags: %v", tc.path, found)
		}
		if !slices.Equal(own, tc.own) {
			t.Errorf("`rta %s --help` lists %v as its own, want %v", tc.path, own, tc.own)
		}
	}
	walkCommands(root, func(c *cobra.Command) {
		help := plainHelp(c, 100)
		section, _ := helpSection(help, "FLAGS")
		own := flagsListed(section)
		section, found := helpSection(help, "COMMON FLAGS")
		common := flagsListed(section)
		if !found {
			t.Fatalf("`%s --help` does not list what every command has:\n%s", c.CommandPath(), help)
		}
		want := slices.Clone(drawing)
		if slices.Contains(common, "--"+failOnFlag) && !commandWrites(c) && c.Annotations[annotSafety] != "" {
			want = append(want, "--"+failOnFlag)
		}
		if c == root && c.Version != "" {
			want = append(want, "--version")
		}
		slices.Sort(want)
		if !slices.Equal(common, want) {
			t.Errorf("`%s --help` lists %v as what every command has, want %v", c.CommandPath(), common, want)
		}
		for _, name := range own {
			if slices.Contains(common, name) && name != "--version" {
				t.Errorf("`%s --help` lists %s twice", c.CommandPath(), name)
			}
		}
		if first, second := strings.Index(help, "\n  FLAGS\n"), strings.Index(help, "\n  COMMON FLAGS\n"); first > second {
			t.Errorf("`%s --help` lists its own flags after the ones every command has", c.CommandPath())
		}
		if at := strings.Index(help, "\n  DETAILS\n"); at >= 0 && at < strings.Index(help, "\n  COMMON FLAGS\n") {
			t.Errorf("`%s --help` lists flags after its details", c.CommandPath())
		}
	})
}

// A format is named where a command can write it, in its help, in a refusal of another
// one and in what completes, which are one answer. The usage of the flag said "and sarif
// on an audit" of every command there is, `rta kv get` and `rta mcp serve` among them.
func TestSarifIsNamedOnlyWhereACommandCanWriteIt(t *testing.T) {
	audits := 0
	walkCommands(helpTree(t), func(c *cobra.Command) {
		section, _ := helpSection(plainHelp(c, 200), "COMMON FLAGS")
		row := ""
		for _, line := range strings.Split(section, "\n") {
			if strings.Contains(line, "--output") {
				row = line
			}
		}
		can := c.Annotations[annotAudit] != ""
		if can {
			audits++
		}
		if !strings.Contains(row, "pretty|json|yaml|csv|md") || strings.Contains(row, "sarif") != can {
			t.Errorf("`%s --help`, which can write a report: %v, says %q", c.CommandPath(), can, strings.TrimSpace(row))
		}
	})
	if audits == 0 {
		t.Error("premise: no command writes one")
	}
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for line, can := range map[string]bool{"audit deps -o nope": true, "sys cpu -o nope": false, "doctor -o nope": false} {
		_, _, err := run(t, reg, strings.Fields(line)...)
		if ExitCode(err) != 2 {
			t.Errorf("`rta %s` exits %d, want 2", line, ExitCode(err))
		}
		if hint := view.AsError(err, "").Hint; !strings.Contains(hint, "csv") || strings.Contains(hint, "sarif") != can {
			t.Errorf("`rta %s` is refused with the hint %q", line, hint)
		}
	}
}

// An example is one line to copy, and what it is for stands after it as long as both fit.
// Past the edge the terminal broke the line in the middle of the command, so there the
// words go above it, and the command is whole.
func TestAnExampleTooLongForItsLineHasItsWordsAboveIt(t *testing.T) {
	cmd := &cobra.Command{Use: "rta", Example: "  rta codec data '#1  # 2' --to csv   # a JSON array to CSV\n  rta use staging   # short"}
	for width, want := range map[int]string{
		80: "    rta codec data '#1  # 2' --to csv   # a JSON array to CSV\n    rta use staging   # short\n",
		50: "    # a JSON array to CSV\n    rta codec data '#1  # 2' --to csv\n    rta use staging   # short\n",
	} {
		section, _ := helpSection(plainHelp(cmd, width), "EXAMPLES")
		if section+"\n" != want {
			t.Errorf("at %d columns the examples are\n%s\nwant\n%s", width, section, want)
		}
	}
	// What only looks like such words is part of what is copied, and a comment inside a
	// command written over two lines would end it.
	cmd.Example = "  rta codec text --to upper 'a value  # with a hash in it'\n" +
		"  rta profile set staging --plugin pg \\\n      --set host=db.staging.internal   # where it is"
	want := "    rta codec text --to upper 'a value  # with a hash in it'\n" +
		"    rta profile set staging --plugin pg \\\n        --set host=db.staging.internal   # where it is"
	if section, _ := helpSection(plainHelp(cmd, 50), "EXAMPLES"); section != want {
		t.Errorf("the examples are\n%s\nwant\n%s", section, want)
	}
}
