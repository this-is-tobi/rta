package git

import (
	"context"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"

	"github.com/this-is-tobi/rta/builtin/internal/gitclone"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// bareRepo builds a real bare repository on the local disk, pushed to from a
// throwaway working checkout — no network access needed, but a real enough
// fixture for both of what this file tests: opening a bare repo directly
// (git.PlainOpen, no working tree, no .git subdirectory to detect), and
// go-git's own "file" transport client, the same code path a genuine
// network clone goes through end to end once the URL differs.
func bareRepo(t *testing.T) string {
	t.Helper()
	src, repo := testRepo(t)
	commitFile(t, repo, src, "a.txt", "v1\n", "initial commit")

	bareDir := t.TempDir() + "/bare.git"
	if _, err := git.PlainInit(bareDir, true); err != nil {
		t.Fatal(err)
	}
	remote, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{bareDir}})
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Push(&git.PushOptions{
		RefSpecs: []config.RefSpec{"refs/heads/master:refs/heads/master"},
	}); err != nil {
		t.Fatal(err)
	}
	return bareDir
}

// A regression test for a real bug found building this plugin: DetectDotGit
// walks upward looking for a .git entry, which a bare repository never has —
// path itself already is the git directory, not a working checkout holding
// one — so PlainOpenWithOptions{DetectDotGit: true} refused a real, valid
// bare repository outright ("repository does not exist"), even though plain
// PlainOpen opens the exact same directory fine. openRepo now falls back to
// it.
func TestOpenRepoOpensABareRepositoryDirectly(t *testing.T) {
	bareDir := bareRepo(t)

	tbl := table(t, runLog, req(t, bareDir, map[string]any{"limit": defaultLogLimit}))
	if len(tbl.Rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(tbl.Rows))
	}
	if !strings.Contains(tbl.Rows[0][3], "initial commit") {
		t.Errorf("message = %q", tbl.Rows[0][3])
	}
}

// gitclone.InMemory is what openRepo hands a remote-looking path to. Exercised here
// against go-git's own "file" transport client (registered the same way
// http/ssh are, just addressed by a local path) rather than a real network
// host, so the test has no external dependency — what it proves is that the
// *git.Repository it hands back is fully usable afterward, the same
// as one PlainOpen would have returned, not merely that Clone did not error.
func TestCloneRepoPopulatesAFullyUsableRepository(t *testing.T) {
	bareDir := bareRepo(t)

	repo, verr := gitclone.InMemory(context.Background(), bareDir, gitclone.Options{})
	if verr != nil {
		t.Fatal(verr)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	if commit.Message != "initial commit" {
		t.Errorf("message = %q, want %q", commit.Message, "initial commit")
	}
}

// The routing decision itself, proven without depending on a real, reachable
// remote: a URL-shaped path must reach the clone, never be misread as a
// bogus local path. Deliberately unreachable (port 1 is never a git server)
// rather than a real network dependency — the point is which function ran,
// not whether the clone succeeds.
func TestOpenRepoRoutesARemoteLookingPathToCloneRatherThanLocalOpen(t *testing.T) {
	_, _, verr := openRepo(context.Background(), req(t, "https://127.0.0.1:1/nonexistent.git", nil))
	if verr == nil {
		t.Fatal("expected a clone failure")
	}
	if verr.Code != "git.clone.failed" {
		t.Errorf("code = %q, want git.clone.failed — a URL-shaped path must be routed to the clone, "+
			"not treated as a bogus local path", verr.Code)
	}
}

// An address that does not parse was taken for a path, and named in full as a directory
// that is not there. It is an address all the same: refused as one, and over MCP too.
func TestAnAddressThatDoesNotParseIsNoPath(t *testing.T) {
	word := "ses" + "ame"
	remote := "https://ana:kx/" + word + "@git.example/x"
	for surface, code := range map[plugin.Surface]string{plugin.SurfaceCLI: "git.clone.failed", plugin.SurfaceMCP: "git.remote.mcp"} {
		_, _, verr := openRepo(context.Background(), req(t, remote, nil).WithSurface(surface))
		if verr == nil || verr.Code != code || strings.Contains(verr.Message+verr.Hint, word) || strings.Contains(verr.Message+verr.Hint, "kx") {
			t.Errorf("%s: %v, want %s with nothing of the password", surface, verr, code)
		}
	}
}

// An address with no scheme, or with a blank before it, is a path to git, and is named
// without its password where it is not there.
func TestAnAddressTakenForAPathIsNamedWithoutItsPassword(t *testing.T) {
	t.Chdir(t.TempDir())
	word := "ses" + "ame"
	for _, address := range []string{"//ana:" + word + "@git.example/x", " //ana:" + word + "@git.example/x", " ana:" + word + "@git.example"} {
		_, _, verr := openRepo(context.Background(), req(t, address, nil).WithSurface(plugin.SurfaceCLI))
		if verr == nil || verr.Code != "git.path.notfound" || strings.Contains(verr.Message, word) || !strings.Contains(verr.Message, "***@git.example") {
			t.Errorf("a repository at one: %v", verr)
		}
		_, _, verr = repositoryOf(req(t, "", nil).WithSurface(plugin.SurfaceCLI), address)
		if verr == nil || verr.Code != "git.path.notfound" || strings.Contains(verr.Message, word) || !strings.Contains(verr.Message, "***@git.example") {
			t.Errorf("a file at one: %v", verr)
		}
	}
}
