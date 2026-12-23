package fs

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// oddNames is a directory holding what a listing used to clean away: a name
// with an escape sequence in it, one with a newline, one with a tab, and an
// ordinary one with a space in it, which stays as it is.
func oddNames(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"esc\x1b[31mred", "line\nbreak", "tab\there", "Annual Report.pdf"} {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func drawn(t *testing.T, v view.View) string {
	t.Helper()
	var out bytes.Buffer
	if err := cli.Render(&out, v, cli.Options{Format: cli.Pretty, NoColor: true, Width: 100}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// The screen's cleaner drops what a terminal would act on, which is right of a
// body and wrong of a name: `esc` ESC `[31mred` was drawn as `escred`, which
// is not the file, a newline in a name split its tree line or table row in
// two, and a tab drew as a gap. A name that does not read as itself is shown
// quoted with the character written out, in the tree and in the table, and
// one that does is left as it is.
func TestAFileNameWithAControlCharacterIsShownEscapedNotCleaned(t *testing.T) {
	root := oddNames(t)
	want := []string{`"esc\u001b[31mred"`, `"line\nbreak"`, `"tab\there"`, "Annual Report.pdf"}

	for name, v := range map[string]view.View{
		"tree":  run(t, runTree, map[string]any{"path": root}),
		"usage": run(t, runUsage, map[string]any{"path": root, "limit": 20, "apparent": true}),
	} {
		screen := drawn(t, v)
		for _, w := range want {
			if !strings.Contains(screen, w) {
				t.Errorf("%s does not show %s:\n%s", name, w, screen)
			}
		}
		for _, bad := range []string{"escred", "linebreak", "tabhere"} {
			if strings.Contains(screen, bad) {
				t.Errorf("%s shows the cleaned name %q:\n%s", name, bad, screen)
			}
		}
		// One line to a name: the escape and the newline did not split any.
		if lines := strings.Count(strings.TrimSpace(screen), "\n") + 1; lines > 12 {
			t.Errorf("%s drew %d lines for four names:\n%s", name, lines, screen)
		}
	}
}

// Every line of every listing opens what it names, from the folder it is a listing of:
// what a key hands over is the path beneath that folder, whatever the line draws of it.
func TestEveryLineOfAListingNamesWhatItOpens(t *testing.T) {
	root := fixture(t, map[string]int{"a.txt": 10, "sub/deep/in.txt": 5, "sub/.hidden": 1, " blanks ": 3, "~": 1, "esc\x1b[31mred": 2})
	if err := os.Symlink("a.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	asked := map[string]any{"path": root, "depth": 4, "limit": 50, "all": true, "detail": true, "apparent": true}
	declared := Plugin()
	for _, c := range []struct {
		id      string
		run     plugin.Handler
		lists   int
		opening []string
	}{
		{"fs.tree", runTree, 2, []string{".", "sub", "sub/deep", "sub/deep/in.txt", "sub/.hidden", "a.txt", "link", " blanks ", "~", "esc\x1b[31mred"}},
		{"fs.usage", runUsage, 2, []string{"sub", "a.txt", "link", " blanks ", "~", "esc\x1b[31mred", "sub/deep/in.txt", "sub/.hidden"}},
		{"fs.show", runShow, 1, []string{"sub", "a.txt", "link", " blanks ", "~", "esc\x1b[31mred"}},
	} {
		opened, lists := map[string]bool{}, 0
		answer := run(t, c.run, asked)
		page, isPage := answer.(view.Sections)
		if !isPage {
			page.Items = []view.Section{{View: answer}}
		}
		for _, it := range page.Items {
			var names []string
			source := plugin.ActionRow
			switch list := it.View.(type) {
			case view.Table:
				for i := range list.Rows {
					names = append(names, list.Values[i][0])
				}
			case view.Tree:
				source = plugin.ActionNode
				names = refsOf(list.Roots)
			default:
				continue
			}
			lists++
			if !slices.ContainsFunc(declared.Capability(c.id).Actions, func(a plugin.Action) bool {
				return a.Key == "enter" && a.Target == "fs.show" && a.Under == "path" && a.Source == source &&
					(a.Section == it.ID || a.Section == "" && source == plugin.ActionNode)
			}) {
				t.Errorf("%s has no key to open the lines of %q", c.id, it.ID)
			}
			for _, name := range names {
				opened[name] = true
				if _, err := os.Lstat(filepath.Join(root, name)); err != nil {
					t.Errorf("a line of %s %q opens %q, which is nothing under it", c.id, it.ID, name)
				}
			}
		}
		if lists != c.lists {
			t.Errorf("%s has %d lists, want %d", c.id, lists, c.lists)
		}
		for _, name := range c.opening {
			if !opened[name] {
				t.Errorf("nothing in %s opens %q: %v", c.id, name, opened)
			}
		}
	}
}

func refsOf(nodes []view.Node) []string {
	var out []string
	for _, n := range nodes {
		if n.Label == view.CutLabel && n.Ref != "" {
			out = append(out, "the line of what was left out opens "+n.Ref)
		}
		if n.Ref != "" {
			out = append(out, n.Ref)
		}
		out = append(out, refsOf(n.Children)...)
	}
	return out
}

// The compact ranking, which is what a tile draws, is one table in no section.
func TestTheRankingOnATileOpensItsEntriesToo(t *testing.T) {
	if _, ok := run(t, runUsage, map[string]any{"path": fixture(t, map[string]int{"a": 1}), "limit": 5}).(view.Table); !ok {
		t.Fatal("the compact ranking is not one table")
	}
	if !slices.ContainsFunc(Plugin().Capability("fs.usage").Actions, func(a plugin.Action) bool { return a.Section == "" }) {
		t.Error("no key opens a line of the ranking where it is the whole answer")
	}
}

// A folder may hold `notes` and `notes ` both, and a pasted path ends in a blank more
// often than either.
func TestAPathIsTheOneNamedBeforeItIsOneWithoutItsBlanks(t *testing.T) {
	root := fixture(t, map[string]int{"notes": 1, "notes ": 2, "other": 3})
	for asked, want := range map[string]string{
		"notes ": "notes ", "notes": "notes", "other \n": "other", " ": "", "": "",
	} {
		t.Chdir(root)
		here, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		got, refused := resolvePath(asked)
		if refused != nil {
			t.Fatal(refused)
		}
		if got != filepath.Join(here, want) {
			t.Errorf("%q is %q, want %q", asked, got, filepath.Join(here, want))
		}
	}
}
