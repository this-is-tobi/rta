package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// checkoutAt is a repository with a commit in it at dir.
func checkoutAt(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, dir, "a.txt", "v1\n", "initial commit")
	return dir
}

// Two tiles pinned to two checkouts had the same head and the same rows, and
// nothing on either said which was which. The tile has the name, and the page and
// a terminal the path, spelled with ~ as every path a person is shown is.
func TestTheOverviewSaysWhichRepositoryItIsAbout(t *testing.T) {
	home := machineConfig(t, "")
	dir := checkoutAt(t, filepath.Join(home, "dev", "harbour"))
	inside := filepath.Join(dir, "cmd", "tide")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{dir, inside} {
		if got := tileValue(t, from, "repo"); got != "harbour" {
			t.Errorf("tile: repo = %q from %s", got, from)
		}
		if got := overviewValue(t, from, "repo"); got != "~/dev/harbour" {
			t.Errorf("CLI: repo = %q from %s", got, from)
		}
	}
	// A home that is reached through a link is the same home: /home/you on a system
	// that keeps it in /var/home.
	link := filepath.Join(t.TempDir(), "you")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	if got := overviewValue(t, dir, "repo"); got != "~/dev/harbour" {
		t.Errorf("CLI: repo = %q with the home directory behind a link", got)
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
		if got := keysOfOverview(overviewPairsOn(t, dir, sf)); !slices.Equal(got[:3], []string{"status", "repo", "branch"}) {
			t.Errorf("%v: rows = %v, want the repository named before what is said of it", sf, got)
		}
	}
	v, err := runOverview(context.Background(), req(t, dir, map[string]any{"detail": true}).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if got := valueIn(t, v.(view.Sections).Items[0].View.(view.KeyValue).Pairs, "repo"); got != "~/dev/harbour" {
		t.Errorf("page: repo = %q", got)
	}
}

// An agent is given a name and no path: where the operator's home directory is,
// and so what they are called, is nothing it was told by asking about ".".
func TestAnAgentIsToldTheRepositorysNameAndNotWhereItIs(t *testing.T) {
	home := machineConfig(t, "")
	dir := checkoutAt(t, filepath.Join(home, "dev", "harbour"))
	v, err := runOverview(context.Background(), withBounds(t, dir, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := valueIn(t, v.(view.KeyValue).Pairs, "repo"); got != "harbour" {
		t.Errorf("repo = %q over MCP, want the name alone", got)
	}
	if said := fmt.Sprint(v); strings.Contains(said, home) || strings.Contains(said, filepath.Base(home)) {
		t.Errorf("the answer names the home directory: %s", said)
	}

	// A home directory somebody versions is one whose name is theirs.
	checkoutAt(t, home)
	for _, r := range []plugin.Request{withBounds(t, home, home, nil), req(t, home, nil).WithSurface(plugin.SurfaceTUI)} {
		v, err := runOverview(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		if got := valueIn(t, v.(view.KeyValue).Pairs, "repo"); got != "~" {
			t.Errorf("%v: repo = %q for the home directory", r.Surface(), got)
		}
	}
}

// A bare repository has no working tree to be named after.
func TestABareRepositoryIsNamedByItsOwnDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "harbour.git")
	if _, err := git.PlainInit(dir, true); err != nil {
		t.Fatal(err)
	}
	if got := tileValue(t, dir, "repo"); got != "harbour.git" {
		t.Errorf("repo = %q", got)
	}
}

// A directory is called whatever whoever made it liked: a word the theme has a
// colour for is no status, and what a terminal would act on is written out.
func TestARepositorysNameIsShownAsAName(t *testing.T) {
	machineConfig(t, "")
	parent := t.TempDir()
	dir := checkoutAt(t, filepath.Join(parent, "failover"))
	v, err := runOverview(context.Background(), req(t, dir, nil).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	at := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "repo" })
	if got := theme.ClassifyStatus(kv.GradeWord(at)); kv.Pairs[at].Value != "failover" || got != theme.StatusNeutral {
		t.Errorf("%q is drawn as %v", kv.Pairs[at].Value, got)
	}
	odd := checkoutAt(t, filepath.Join(parent, "red\x1b[31m\nstatus"))
	if got := tileValue(t, odd, "repo"); strings.ContainsAny(got, "\x1b\n") || !strings.HasPrefix(got, "\"red") {
		t.Errorf("repo = %q, want what a terminal would act on written out", got)
	}
}

// A repository cloned into memory is where it was cloned from, and a credential
// in that URL is masked as git.remotes masks it, in the name as in the whole.
func TestAClonedRepositoryIsNamedByItsURL(t *testing.T) {
	repo, err := git.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	token := "ghp" + "_" + strings.Repeat("a", 20)
	for _, c := range []struct{ url, tile, full string }{
		{"https://example.com/sea/harbour.git", "harbour", "https://example.com/sea/harbour.git"},
		{"https://example.com/sea/harbour/", "harbour", "https://example.com/sea/harbour/"},
		{"git@example.com:harbour.git", "harbour", "git@example.com:harbour.git"},
		{"https://bob:" + token + "@example.com/harbour", "harbour", "https://***@example.com/harbour"},
		{"https://" + token + "@example.com", "***@example.com", "https://***@example.com"},
		{"bob:" + token + "@example.com:sea/harbour.git", "harbour", "***@example.com:sea/harbour.git"},
		{"git@evil.example:a@example.com/harbour", "harbour", "git@evil.example:a@example.com/harbour"},
	} {
		if got := repoLine(req(t, c.url, nil), repo, true); got != c.tile {
			t.Errorf("tile: repo = %q, want %q", got, c.tile)
		}
		if got := repoLine(req(t, c.url, nil), repo, false); got != c.full {
			t.Errorf("repo = %q, want %q", got, c.full)
		}
	}
}
