package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// diffOf runs git.diff with exactly the inputs given, a repository among them
// only where the test names one.
func diffOf(t *testing.T, values map[string]any) (view.Text, error) {
	t.Helper()
	v, err := runDiff(context.Background(), plugin.NewRequest(values, false, false))
	if err != nil {
		return view.Text{}, err
	}
	txt, ok := v.(view.Text)
	if !ok {
		t.Fatalf("want Text, got %s", view.TypeOf(v))
	}
	return txt, nil
}

// filesOf are the files a patch shows, in its order.
func filesOf(body string) []string {
	var out []string
	for line := range strings.Lines(body) {
		if rest, ok := strings.CutPrefix(line, "diff --git a/"); ok {
			name, _, _ := strings.Cut(rest, " b/")
			out = append(out, name)
		}
	}
	return out
}

// A diff can be asked about one file, or one directory, as git takes one: a row
// of git.status names a file, and what is opened from it is that file's diff
// and not the whole tree's, where it was the reader's to find.
func TestADiffIsNarrowedToAFileOrADirectory(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "one\n", "a")
	commitFile(t, repo, dir, "a.txt.orig", "one\n", "a name that begins the same")
	writeFile(t, dir, "a.txt", "two\n")
	hash := commitFile(t, repo, dir, "sub/b.txt", "one\n", "b, and a second line of a")
	writeFile(t, dir, "a.txt", "three\n")
	writeFile(t, dir, "a.txt.orig", "three\n")
	writeFile(t, dir, "sub/b.txt", "three\n")
	writeFile(t, dir, "sub/new.txt", "new\n")
	t.Chdir(filepath.Join(dir, "sub"))

	for name, tc := range map[string]struct {
		in   map[string]any
		want []string
	}{
		"nothing named":                {nil, []string{"a.txt", "a.txt.orig", "sub/b.txt", "sub/new.txt"}},
		"a file from where one stands": {map[string]any{"file": "b.txt"}, []string{"sub/b.txt"}},
		"a file above":                 {map[string]any{"file": "../a.txt"}, []string{"a.txt"}},
		"a file by its whole path":     {map[string]any{"file": filepath.Join(dir, "a.txt")}, []string{"a.txt"}},
		"an untracked file":            {map[string]any{"file": "new.txt"}, []string{"sub/new.txt"}},
		"a directory":                  {map[string]any{"file": "."}, []string{"sub/b.txt", "sub/new.txt"}},
		"the repository itself":        {map[string]any{"file": ".."}, []string{"a.txt", "a.txt.orig", "sub/b.txt", "sub/new.txt"}},
		"a file and the repository":    {map[string]any{"file": filepath.Join(dir, "a.txt"), "path": dir}, []string{"a.txt"}},
		"a file of a commit":           {map[string]any{"file": "b.txt", "commit": hash.String()}, []string{"sub/b.txt"}},
	} {
		txt, err := diffOf(t, tc.in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := filesOf(txt.Body); !slices.Equal(got, tc.want) {
			t.Errorf("%s: shows %v, want %v", name, got, tc.want)
		}
	}
}

// A repository names its own files, and one can be named as a repository over SSH is:
// the diff of it connected there. Nothing listens on the port here.
func TestAFileNamedLikeARemoteIsDiffedAsTheFileItIs(t *testing.T) {
	dir, repo := testRepo(t)
	const name = "git@127.0.0.1:1:x"
	commitFile(t, repo, dir, name, "one\n", "a name")
	writeFile(t, dir, name, "two\n")
	writeFile(t, dir, "other.txt", "new\n")
	t.Chdir(dir)
	patch, err := diffOf(t, map[string]any{"file": name})
	if err != nil {
		t.Fatal(err)
	}
	if files := filesOf(patch.Body); !slices.Equal(files, []string{name}) {
		t.Errorf("the patch shows %q, want %q alone", files, name)
	}
}

// What a change took away is not on the disk, and it is still the file: in the diff
// of the change, and of the commit that made it. A name the repository does not hold
// is the remote.
func TestADeletedFileNamedLikeARemoteIsStillTheFile(t *testing.T) {
	dir, repo := testRepo(t)
	const file, tree, never = "git@127.0.0.1:1:x", "git@127.0.0.1:1:dir", "git@127.0.0.1:1:never"
	commitFile(t, repo, dir, file, "one\n", "a name")
	commitFile(t, repo, dir, tree+"/inside.txt", "one\n", "a directory's")
	t.Chdir(dir)
	for _, name := range []string{file, tree} {
		if err := os.RemoveAll(name); err != nil {
			t.Fatal(err)
		}
	}
	shows := func(when string, values map[string]any, want string) {
		t.Helper()
		patch, err := diffOf(t, values)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if files := filesOf(patch.Body); !slices.Equal(files, []string{want}) {
			t.Errorf("%s: the patch shows %q, want %q alone", when, files, want)
		}
	}
	shows("a file", map[string]any{"file": file}, file)
	shows("a directory", map[string]any{"file": tree}, tree+"/inside.txt")

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.AddWithOptions(&git.AddOptions{All: true}); err != nil {
		t.Fatal(err)
	}
	gone, err := wt.Commit("both go", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, dir, "after.txt", "one\n", "and something after")
	shows("a file its commit deleted", map[string]any{"file": file, "commit": gone.String()}, file)
	shows("a directory its commit deleted", map[string]any{"file": tree, "commit": gone.String()}, tree+"/inside.txt")

	// From a directory below, a name taken from the root, as a status gives it, is not that
	// of a file, and is no host either.
	const fresh = "git@127.0.0.1:1:fresh"
	writeFile(t, dir, fresh, "one\n")
	commitFile(t, repo, dir, "below/"+never, "one\n", "one in a directory below")
	t.Chdir(filepath.Join(dir, "below"))
	if err := os.Remove(never); err != nil {
		t.Fatal(err)
	}
	shows("a file of the directory below", map[string]any{"file": never}, "below/"+never)
	for when, values := range map[string]map[string]any{
		"a file at the root":           {"file": fresh},
		"one a commit deleted there":   {"file": file, "commit": gone.String()},
		"a directory a commit deleted": {"file": tree, "commit": gone.String()},
	} {
		_, err := diffOf(t, values)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "git.path.notfound" {
			t.Errorf("below, %s: %v, want that it is not there", when, err)
		}
	}
	t.Chdir(dir)

	for when, values := range map[string]map[string]any{
		"a name that is nowhere":         {"file": never},
		"one another commit holds":       {"file": file},
		"one of no commit that is there": {"file": file, "commit": strings.Repeat("0", 40)},
		"a URL of the name a file has":   {"file": "ssh://git@127.0.0.1:1/x"},
	} {
		_, err := diffOf(t, values)
		var verr *view.Error
		if !errors.As(err, &verr) || !strings.HasPrefix(verr.Code, "git.clone") {
			t.Errorf("%s: %v, want the remote it names not answering", when, err)
		}
	}
}

// The repository is the one the file is in when nobody named another, so a
// checkout elsewhere needs no second word and `rta git diff <checkout>` still
// answers for the whole of it, one with no working tree included.
func TestADiffFindsTheRepositoryOfItsFile(t *testing.T) {
	here, hereRepo := testRepo(t)
	commitFile(t, hereRepo, here, "here.txt", "one\n", "here")
	writeFile(t, here, "here.txt", "two\n")
	there, thereRepo := testRepo(t)
	first := commitFile(t, thereRepo, there, "sub/there.txt", "one\n", "there")
	writeFile(t, there, "sub/there.txt", "two\n")
	writeFile(t, there, "other.txt", "new\n")
	bare := bareRepo(t)
	nested := filepath.Join(here, "nested")
	nestedRepo, err := git.PlainInit(nested, false)
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, nestedRepo, nested, "n.txt", "one\n", "nested")
	writeFile(t, nested, "n.txt", "two\n")
	link := filepath.Join(t.TempDir(), "work")
	if err := os.Symlink(there, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(here)

	for name, tc := range map[string]struct {
		in   map[string]any
		want []string
	}{
		"a file of another checkout":      {map[string]any{"file": filepath.Join(there, "sub", "there.txt")}, []string{"sub/there.txt"}},
		"another checkout":                {map[string]any{"file": there}, []string{"other.txt", "sub/there.txt"}},
		"a link to another checkout":      {map[string]any{"file": link}, []string{"other.txt", "sub/there.txt"}},
		"a commit of another checkout":    {map[string]any{"file": there, "commit": first.String()}, []string{"sub/there.txt"}},
		"a repository with no checkout":   {map[string]any{"file": bare, "commit": "master"}, []string{"a.txt"}},
		"a clone inside this checkout":    {map[string]any{"file": nested}, []string{"n.txt"}},
		"a file of that clone":            {map[string]any{"file": filepath.Join(nested, "n.txt")}, []string{"n.txt"}},
		"the repository rta is run in":    {map[string]any{"file": here}, []string{"here.txt"}},
		"a file of the one rta is run in": {map[string]any{"file": "here.txt"}, []string{"here.txt"}},
	} {
		txt, err := diffOf(t, tc.in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := filesOf(txt.Body); !slices.Equal(got, tc.want) {
			t.Errorf("%s: shows %v, want %v", name, got, tc.want)
		}
	}
}

// A submodule named from the checkout that records it is what that checkout says
// of it, the commit it moved to and that it was edited since, which is what the row git.status lists it by is
// about. Its own changes are one step in, by its own files or by `path`.
func TestASubmoduleIsDiffedAsTheCheckoutAroundItRecordsIt(t *testing.T) {
	was := plumbing.NewHash("1111111111111111111111111111111111111111")
	dir, repo := testRepo(t)
	module, err := git.PlainInit(filepath.Join(dir, "lib"), false)
	if err != nil {
		t.Fatal(err)
	}
	now := commitFile(t, module, filepath.Join(dir, "lib"), "l.txt", "one\n", "in the submodule")
	if err := os.Mkdir(filepath.Join(dir, ".git", "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "lib", ".git"), filepath.Join(dir, ".git", "modules", "lib")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "lib/.git", "gitdir: ../.git/modules/lib\n")
	writeFile(t, dir, "lib/l.txt", "two\n")
	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Submodules["lib"] = &config.Submodule{Name: "lib", Path: "lib", URL: "https://example.invalid/lib.git"}
	if err := repo.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	link := idx.Add("lib")
	link.Mode, link.Hash = filemode.Submodule, was
	if err := repo.Storer.SetIndex(idx); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, dir, ".gitmodules",
		"[submodule \"lib\"]\n\tpath = lib\n\turl = https://example.invalid/lib.git\n", "lib at its first commit")
	t.Chdir(dir)

	txt, err := diffOf(t, map[string]any{"file": filepath.Join(dir, "lib")})
	if err != nil {
		t.Fatal(err)
	}
	if want := "submodule lib 1111111 -> " + shortHash(now) + "-dirty\n"; txt.Body != want {
		t.Errorf("the submodule is %q, want %q", txt.Body, want)
	}
	for name, in := range map[string]map[string]any{
		"a file of it":         {"file": filepath.Join(dir, "lib", "l.txt")},
		"it as the repository": {"path": filepath.Join(dir, "lib")},
	} {
		txt, err := diffOf(t, in)
		if err != nil {
			t.Fatal(err)
		}
		if got := filesOf(txt.Body); !slices.Equal(got, []string{"l.txt"}) {
			t.Errorf("%s: shows %v, want the submodule's own change", name, got)
		}
	}
}

// A file git knows and has nothing to show for is an empty patch that says of
// what, and a name nothing answers to is refused: a mistyped one read as a file
// that has not changed.
func TestADiffOfAFileThatDidNotChangeIsNotOneOfAFileThatIsNotThere(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "kept.txt", "one\n", "kept")
	commitFile(t, repo, dir, "gone.txt", "one\n", "gone, for now")
	hash := commitFile(t, repo, dir, "a.txt", "one\n", "a")
	writeFile(t, dir, "a.txt", "two\n")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	for name, tc := range map[string]struct {
		in    map[string]any
		empty string
	}{
		"a file beside a changed one":       {map[string]any{"file": "kept.txt"}, "no uncommitted changes in kept.txt"},
		"a commit that left it alone":       {map[string]any{"file": "kept.txt", "commit": hash.String()}, shortHash(hash) + " changed nothing in kept.txt"},
		"a file the checkout has no longer": {map[string]any{"file": "gone.txt", "commit": hash.String()}, shortHash(hash) + " changed nothing in gone.txt"},
	} {
		txt, err := diffOf(t, tc.in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if txt.Body != "" || txt.Empty != tc.empty {
			t.Errorf("%s: %q, empty %q, want an empty patch saying %q", name, txt.Body, txt.Empty, tc.empty)
		}
	}
	if txt, err := diffOf(t, map[string]any{"file": "gone.txt"}); err != nil || !slices.Equal(filesOf(txt.Body), []string{"gone.txt"}) {
		t.Errorf("a deleted file is %q, %v, want the diff that deletes it", txt.Body, err)
	}
	writeFile(t, dir, ".gitignore", "*.log\n")
	writeFile(t, dir, "debug.log", "one\n")
	if txt, err := diffOf(t, map[string]any{"file": "debug.log"}); err != nil || txt.Body != "" {
		t.Errorf("a file git ignores is %q, %v, want that there is nothing to show of it", txt.Body, err)
	}
	for name, in := range map[string]map[string]any{
		"a name that is nothing":              {"file": "nope"},
		"a name that is nothing, of a commit": {"file": "nope", "commit": hash.String()},
		"a name below one that is nothing":    {"file": "nope/deeper"},
		"a name below a file":                 {"file": "a.txt/x"},
		"a name in a repository named beside": {"file": "nope", "path": dir},
	} {
		_, err := diffOf(t, in)
		if err == nil {
			t.Errorf("%s: answered", name)
		} else if ve := view.AsError(err, "x"); ve.Code != "git.path.notfound" || ve.Input != "file" {
			t.Errorf("%s: %s for %q, want git.path.notfound for the file: %v", name, ve.Code, ve.Input, err)
		}
	}
}

// Outside any repository the refusal is about the word that was typed: one that
// is there is in no repository, and one that is not is not there.
func TestADiffOfAFileOutsideAnyRepositoryNamesTheFile(t *testing.T) {
	out := t.TempDir()
	writeFile(t, out, "notes.txt", "one\n")
	t.Chdir(out)
	for file, code := range map[string]string{"notes.txt": "git.notarepo", "nope": "git.path.notfound"} {
		_, err := diffOf(t, map[string]any{"file": file})
		if err == nil {
			t.Fatalf("%s: answered", file)
		}
		if ve := view.AsError(err, "x"); ve.Code != code || ve.Input != "file" {
			t.Errorf("%s: %s for %q, want %s for the file: %v", file, ve.Code, ve.Input, code, err)
		}
	}
}

// A commit that moved a file is a change of both its names, and either finds it
// with both sides of it: git.log of the old name lists the commit too.
func TestADiffNarrowedToEitherNameOfAMoveShowsTheMove(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "old.txt", strings.Repeat("a line\n", 20), "old")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Move("old.txt", "new.txt"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "other.txt", "x\n")
	hash := commitFile(t, repo, dir, "other.txt", "x\n", "moved, beside another file")
	t.Chdir(dir)
	for _, name := range []string{"old.txt", "new.txt"} {
		txt, err := diffOf(t, map[string]any{"file": name, "commit": hash.String()})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(txt.Body, "rename from old.txt") || strings.Contains(txt.Body, "other.txt") {
			t.Errorf("%s: want the move alone, got:\n%s", name, txt.Body)
		}
	}
}

// git.blame marks a commit it stopped at with git's own `^`, and the mark is no
// part of the name: what a row shows is what the diff is asked for.
func TestTheMarkOfABoundaryIsNoPartOfTheCommit(t *testing.T) {
	dir, repo := testRepo(t)
	hash := commitFile(t, repo, dir, "a.txt", "one\n", "a")
	txt, err := diffOf(t, map[string]any{"path": dir, "commit": "^" + shortHash(hash)})
	if err != nil {
		t.Fatal(err)
	}
	if got := filesOf(txt.Body); !slices.Equal(got, []string{"a.txt"}) {
		t.Errorf("shows %v, want a.txt", got)
	}
}

// The commits offered for `commit` are the ones of the repository the diff will be
// of, so tab after a file of another checkout offers that one's.
func TestTheCommitsOfferedAreOfTheRepositoryOfTheFile(t *testing.T) {
	here, hereRepo := testRepo(t)
	commitFile(t, hereRepo, here, "here.txt", "one\n", "here")
	there, thereRepo := testRepo(t)
	commitFile(t, thereRepo, there, "there.txt", "one\n", "there")
	t.Chdir(here)
	for name, tc := range map[string]struct {
		in   map[string]any
		want string
	}{
		"nothing named":       {nil, "here"},
		"a file":              {map[string]any{"file": filepath.Join(there, "there.txt")}, "there"},
		"a file that is gone": {map[string]any{"file": filepath.Join(there, "gone.txt")}, "there"},
		"a repository":        {map[string]any{"file": there}, "there"},
		"both":                {map[string]any{"file": filepath.Join(there, "there.txt"), "path": there}, "there"},
	} {
		got := suggestCommits(context.Background(), plugin.NewRequest(tc.in, false, false))
		if len(got) != 1 || !strings.HasSuffix(got[0], "\t"+tc.want) {
			t.Errorf("%s: offers %q, want the commit of %s", name, got, tc.want)
		}
	}
}

// Over MCP a file is held to the roots, and so is the search for its repository.
func TestTheRepositoryOfAFileIsLookedForUnderTheRootsOnly(t *testing.T) {
	outer, inner := nested(t)
	writeFile(t, inner, "f.txt", "one\n")
	_, err := runDiff(context.Background(), guarded(t, inner, "").With(map[string]any{"file": filepath.Join(inner, "f.txt")}))
	if err == nil {
		t.Fatal("answered from the repository above the root")
	}
	if ve := view.AsError(err, "x"); !strings.HasPrefix(ve.Code, "core.mcp.path.") || ve.Input != "file" {
		t.Errorf("refused as %s for %q, want the gate's refusal for the file: %v", ve.Code, ve.Input, err)
	}
	g, verr := pathguard.New(outer)
	if verr != nil {
		t.Fatal(verr)
	}
	in := map[string]any{"file": filepath.Join(inner, "f.txt")}
	v, err := runDiff(context.Background(), plugin.NewRequest(in, false, false).WithConfinement(g.Check))
	if err != nil {
		t.Fatal(err)
	}
	if got := filesOf(v.(view.Text).Body); !slices.Equal(got, []string{"project/sub/f.txt"}) {
		t.Errorf("shows %v, want the one file", got)
	}
}

// A row of git.status names its file from the repository's root, as git's short
// format does, and git.diff takes one from where rta runs. In the TUI, where a
// key hands the one to the other, the row carries the path that is the file
// wherever rta stands. No other surface has a key, and none has it in its answer.
func TestARowOfTheStatusCarriesThePathOfItsFile(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "sub/a.txt", "one\n", "a")
	commitFile(t, repo, dir, "old.txt", "one\n", "old")
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Move("old.txt", "new.txt"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "sub/a.txt", "two\n")
	t.Chdir(filepath.Join(dir, "sub"))

	ask := func(s plugin.Surface) view.Table {
		return table(t, runStatus, plugin.NewRequest(map[string]any{"path": "."}, false, false).WithSurface(s))
	}
	tbl := ask(plugin.SurfaceTUI)
	for i, want := range []struct {
		text, file string
		patch      []string
	}{
		{"old.txt -> new.txt", "new.txt", []string{"new.txt"}},
		{"sub/a.txt", "sub/a.txt", []string{"sub/a.txt"}},
	} {
		if got := tbl.Rows[i][0]; got != want.text {
			t.Errorf("row %d reads %q, want %q", i, got, want.text)
		}
		value := tbl.Value(i, 0)
		if value != filepath.Join(realPath(dir), want.file) {
			t.Errorf("row %d carries %q, want the path of %s", i, value, want.file)
		}
		txt, err := diffOf(t, map[string]any{"file": value})
		if err != nil {
			t.Fatal(err)
		}
		if got := filesOf(txt.Body); !slices.Equal(got, want.patch) {
			t.Errorf("row %d opens %v, want %v", i, got, want.patch)
		}
	}
	for _, s := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		if tbl := ask(s); tbl.Columns[0].Kind != "" || tbl.Value(1, 0) != "" {
			t.Errorf("on %s the row carries %q in a %q column, want the path alone", s, tbl.Value(1, 0), tbl.Columns[0].Kind)
		}
	}
}

// enter on a commit opens its patch, enter on a changed file its diff and enter on a branch
// its history, on the lists by themselves and on the same lists inside the page of a
// repository.
func TestTheListsOfGitOpenWhatTheirRowsAre(t *testing.T) {
	type opens struct{ key, target, section string }
	want := map[string][]opens{
		"git.log":      {{"enter", "git.diff", ""}},
		"git.blame":    {{"enter", "git.diff", ""}},
		"git.status":   {{"enter", "git.diff", ""}},
		"git.branches": {{"enter", "git.log", ""}},
		"git.overview": {{"enter", "git.diff", "status"}, {"enter", "git.diff", "log"}, {"enter", "git.log", "branches"}},
	}
	for _, c := range Plugin().Capabilities {
		var got []opens
		for _, a := range c.Actions {
			got = append(got, opens{a.Key, a.Target, a.Section})
			if a.Target == "git.log" {
				if a.Seed["path"] != plugin.FromPage || a.Seed["range"] != "Name" {
					t.Errorf("%s: %s reads %v", c.ID, a.Label, a.Seed)
				}
				continue
			}
			byCommit := c.ID != "git.status" && a.Section != "status"
			if read := a.Seed["commit"]; byCommit != (read == "Hash") {
				t.Errorf("%s: %s reads the commit from %q", c.ID, a.Label, read)
			}
			if left := a.Seed["file"]; byCommit != (left == plugin.NoColumn) {
				t.Errorf("%s: %s reads the file from %q", c.ID, a.Label, left)
			}
			// Of a commit or of a range, and never both.
			if left := a.Seed["range"]; (c.ID == "git.log") != (left == plugin.NoColumn) {
				t.Errorf("%s: %s reads the range from %q", c.ID, a.Label, left)
			}
		}
		if !slices.Equal(got, want[c.ID]) {
			t.Errorf("%s: opens %v, want %v", c.ID, got, want[c.ID])
		}
	}
}
