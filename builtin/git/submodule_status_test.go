package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// checkoutWithSubmodule is a repository whose one submodule is cloned and
// committed at the commit the index records, built by git itself: what go-git
// would write for one is not what the status has to read.
func checkoutWithSubmodule(t *testing.T) (parent, lib string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git to build a submodule with")
	}
	root := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{
			"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "protocol.file.allow=always",
			"-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false", "-c", "maintenance.auto=false",
		}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	origin := filepath.Join(root, "origin")
	parent = filepath.Join(root, "parent")
	for _, dir := range []string{origin, parent} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		run(dir, "init", "-q")
	}
	writeFile(t, origin, "lib.txt", "one\n")
	run(origin, "add", "lib.txt")
	run(origin, "commit", "-qm", "init")
	run(parent, "submodule", "add", "-q", origin, "lib")
	run(parent, "commit", "-qm", "add lib")
	return parent, filepath.Join(parent, "lib")
}

// git lists a submodule with a change inside it as ` M lib`, whether the change
// is an edit, a staged one or a file nothing tracks. go-git compares a
// submodule's HEAD with the index's commit and nothing more, so one edited in
// place read as clean: the status said there was nothing to commit about a
// checkout git reports as modified.
func TestStatusReportsASubmoduleWithAChangeInsideIt(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	if tbl := table(t, runStatus, req(t, parent, nil)); len(tbl.Rows) != 0 {
		t.Fatalf("a clean checkout lists %v", tbl.Rows)
	}

	for name, change := range map[string]func(){
		"an untracked file": func() { writeFile(t, lib, "new.txt", "x\n") },
		"an edited file":    func() { writeFile(t, lib, "lib.txt", "two\n") },
	} {
		change()
		tbl := table(t, runStatus, req(t, parent, nil))
		if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "lib" || tbl.Rows[0][2] != "M" {
			t.Errorf("a submodule with %s in it lists %v, want lib modified in the worktree column", name, tbl.Rows)
		}
		_ = os.Remove(filepath.Join(lib, "new.txt"))
		writeFile(t, lib, "lib.txt", "one\n")
	}

	if tbl := table(t, runStatus, req(t, parent, nil)); len(tbl.Rows) != 0 {
		t.Errorf("a submodule put back lists %v", tbl.Rows)
	}
}

// And git's own switch for leaving a submodule's content out is honoured where
// the config git reads has it.
func TestStatusLeavesOutASubmoduleGitIsToldToIgnore(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	writeFile(t, lib, "new.txt", "x\n")
	cfg := filepath.Join(parent, ".git", "config")
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}

	for ignore, wantRows := range map[string]int{"untracked": 0, "dirty": 0, "all": 0, "none": 1} {
		text := string(body) + "[submodule \"lib\"]\n\tignore = " + ignore + "\n"
		if err := os.WriteFile(cfg, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := len(table(t, runStatus, req(t, parent, nil)).Rows); got != wantRows {
			t.Errorf("ignore = %s lists %d rows, want %d", ignore, got, wantRows)
		}
	}
}

// porcelainRows is how many paths `git status --porcelain` lists, the oracle for a
// setting the status has to read the way git does.
func porcelainRows(t *testing.T, dir string) int {
	t.Helper()
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git status: %v", err)
	}
	return len(strings.Fields(strings.ReplaceAll(string(out), "\n", " "))) / 2
}

// The place a repository says most often to leave a submodule out is the
// .gitmodules it commits, under the submodule's name, which is not always its
// path, and a setting in the config files it does not commit beats it.
func TestStatusReadsTheIgnoreTheGitmodulesDeclares(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	writeFile(t, lib, "lib.txt", "two\n")
	modules := filepath.Join(parent, ".gitmodules")
	body, err := os.ReadFile(modules)
	if err != nil {
		t.Fatal(err)
	}
	named := strings.ReplaceAll(string(body), `submodule "lib"`, `submodule "vendored"`)
	cfg := filepath.Join(parent, ".git", "config")
	cfgBody, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct{ modules, config string }{
		"dirty in .gitmodules":                 {named + "\tignore = dirty\n", ""},
		"all in .gitmodules, under a name":     {named + "\tignore = all\n", ""},
		"none in .gitmodules":                  {named + "\tignore = none\n", ""},
		"all beaten by none in the config":     {named + "\tignore = all\n", "[submodule \"vendored\"]\n\tignore = none\n"},
		"none beaten by all in the config":     {named + "\tignore = none\n", "[submodule \"vendored\"]\n\tignore = all\n"},
		"a setting for another name is not it": {named + "\tignore = all\n", "[submodule \"lib\"]\n\tignore = none\n"},
		"in capitals":                          {named + "\tignore = ALL\n", ""},
		"of a path with a slash after it":      {strings.ReplaceAll(named, "path = lib", "path = lib/") + "\tignore = all\n", ""},
		"of a path from the root":              {strings.ReplaceAll(named, "path = lib", "path = ./lib") + "\tignore = all\n", ""},
		"under a name that leads out":          {strings.ReplaceAll(named, `"vendored"`, `"../x"`) + "\tignore = all\n", ""},
		"under one that leads out in it":       {strings.ReplaceAll(named, `"vendored"`, `"x/../y"`) + "\tignore = all\n", ""},
		"under one that ends so":               {strings.ReplaceAll(named, `"vendored"`, `"x\\\\.."`) + "\tignore = all\n", ""},
		"under one with dots":                  {strings.ReplaceAll(named, `"vendored"`, `"x../..y"`) + "\tignore = all\n", ""},
	} {
		if err := os.WriteFile(modules, []byte(c.modules), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfg, []byte(string(cfgBody)+c.config), 0o644); err != nil {
			t.Fatal(err)
		}
		want := porcelainRows(t, parent)
		if got := len(table(t, runStatus, req(t, parent, nil)).Rows); got != want {
			t.Errorf("%s: %d rows, where git lists %d", name, got, want)
		}
	}
}

// One a merge stopped on says nothing of what to leave out until it is settled.
func TestStatusReadsNoGitmodulesAMergeStoppedOn(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	modules := filepath.Join(parent, ".gitmodules")
	body, err := os.ReadFile(modules)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, lib, "lib.txt", "two\n")
	for _, side := range []string{"ours", "theirs"} {
		byGit(t, parent, "checkout", "-q", "-b", side)
		writeFile(t, parent, ".gitmodules", string(body)+"\tignore = all\n\tbranch = "+side+"\n")
		byGit(t, parent, "commit", "-qm", side, ".gitmodules")
		if side == "ours" {
			byGit(t, parent, "checkout", "-q", "-")
		}
	}
	if out, merged := gitSays(t, parent, "merge", "ours"); merged {
		t.Fatalf("the merge went through: %s", out)
	}
	writeFile(t, parent, ".gitmodules", string(body)+"\tignore = all\n")
	for _, gone := range []bool{false, true} {
		if gone {
			if err := os.Remove(modules); err != nil {
				t.Fatal(err)
			}
		}
		if got, want := porcelain(table(t, runStatus, req(t, parent, nil))), changedByGit(t, parent); got != want {
			t.Errorf("with the file gone: %v, the status lists\n%swhere git lists\n%s", gone, got, want)
		}
	}
}

// git reads the one the index holds where the working tree has none, since one deleted on
// disk, or left out by a sparse checkout, still says what to leave out. One that is there
// and is no file of its own is not passed over for it.
func TestStatusReadsTheStagedGitmodulesWhereNoneIsOnDisk(t *testing.T) {
	parent, lib := checkoutWithSubmodule(t)
	modules := filepath.Join(parent, ".gitmodules")
	body, err := os.ReadFile(modules)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, parent, ".gitmodules", string(body)+"\tignore = all\n")
	byGit(t, parent, "add", ".gitmodules")
	writeFile(t, lib, "lib.txt", "two\n")
	if err := os.Remove(modules); err != nil {
		t.Fatal(err)
	}

	rows := table(t, runStatus, req(t, parent, nil)).Rows
	if want := porcelainRows(t, parent); len(rows) != want || rows[0][0] != ".gitmodules" {
		t.Errorf("lists %v, where git lists %d: .gitmodules", rows, want)
	}
	// Nor does a diff name one whose move is staged, which a status does.
	byGit(t, lib, "commit", "-qam", "two")
	byGit(t, parent, "update-index", "--cacheinfo", "160000,"+strings.TrimSpace(byGit(t, lib, "rev-parse", "HEAD"))+",lib")
	if theirs := byGit(t, parent, "diff", "--name-only", "HEAD"); theirs != ".gitmodules\n" {
		t.Fatalf("git's diff names\n%s", theirs)
	}
	if body := text(t, runDiff, req(t, parent, nil)); strings.Contains(body, "submodule lib") {
		t.Errorf("a diff names the submodule that is to be left out:\n%s", body)
	}

	repo, err := git.PlainOpen(parent)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	staged := indexLookup(idx)(".gitmodules")
	if got, err := readGitmodules(repo, wt.Filesystem, staged); err != nil || got["lib"].ignore != "all" {
		t.Errorf("the staged one says to ignore %q, want all", got)
	}
	writeFile(t, parent, "large", string(body)+strings.Repeat("#", maxConfigBytes))
	large := &index.Entry{Hash: plumbing.NewHash(strings.TrimSpace(byGit(t, parent, "hash-object", "-w", "large")))}
	if got, err := readGitmodules(repo, wt.Filesystem, large); got != nil || err != nil {
		t.Errorf("%v is read of one past what a config may hold", got)
	}
	// Nor is one read that costs more than a config on disk may.
	writeFile(t, parent, "sections", string(body)+strings.Repeat("[a]\nb = c\n", 10_001))
	costly := &index.Entry{Hash: plumbing.NewHash(strings.TrimSpace(byGit(t, parent, "hash-object", "-w", "sections")))}
	if got, err := readGitmodules(repo, wt.Filesystem, costly); got != nil || err != nil {
		t.Errorf("%v is read of one of more sections than a config may have", got)
	}
	if err := os.Symlink("elsewhere", modules); err != nil {
		t.Fatal(err)
	}
	if got, err := readGitmodules(repo, wt.Filesystem, staged); got != nil || err != nil {
		t.Errorf("%v is read past a link, which may lead out of the repository", got)
	}
}

// A directory with no checkout in it, which is what a clone leaves of a submodule until
// it is initialised, says nothing of the commit the submodule is at: git takes it as the
// index has it, and lists nothing in it. Each was listed as moved, or as deleted, on disk
// as well as for what is staged of it, and the files in it as untracked.
func TestStatusOfASubmoduleWithNoCheckoutIsWhatIsStaged(t *testing.T) {
	for name, c := range map[string]struct {
		undeclared bool
		leave      func(dir string) error
	}{
		"an empty directory": {leave: func(dir string) error { return os.Mkdir(dir, 0o755) }},
		"files in it": {leave: func(dir string) error {
			return errors.Join(os.MkdirAll(filepath.Join(dir, "deep"), 0o755),
				os.WriteFile(filepath.Join(dir, "deep", "in.txt"), []byte("one\n"), 0o600))
		}},
		"no .gitmodules": {undeclared: true, leave: func(dir string) error { return os.Mkdir(dir, 0o755) }},
		"no directory":   {leave: func(string) error { return nil }},
	} {
		t.Run(name, func(t *testing.T) {
			parent, lib := checkoutWithSubmodule(t)
			gitlink := func(at string, paths ...string) {
				for _, p := range paths {
					byGit(t, parent, "update-index", "--add", "--cacheinfo", "160000,"+at+","+p)
				}
			}
			for _, f := range []string{"replaced.txt", "dir/a.txt", "dir/b.txt"} {
				writeFile(t, parent, f, f+"\n")
			}
			byGit(t, parent, "add", ".")
			gitlink(strings.TrimSpace(byGit(t, lib, "rev-parse", "HEAD")), "same", "tofile")
			if c.undeclared {
				byGit(t, parent, "rm", "-qf", "--cached", ".gitmodules")
				if err := os.Remove(filepath.Join(parent, ".gitmodules")); err != nil {
					t.Fatal(err)
				}
			}
			byGit(t, parent, "commit", "-qm", "two")
			byGit(t, parent, "rm", "-rq", "--cached", "dir")
			gitlink(strings.TrimSpace(byGit(t, parent, "rev-parse", "HEAD")), "lib", "added", "replaced.txt", "dir")
			byGit(t, parent, "update-index", "--cacheinfo",
				"100644,"+strings.TrimSpace(byGit(t, parent, "rev-parse", "HEAD:replaced.txt"))+",tofile")
			for _, p := range []string{"lib", "added", "replaced.txt", "dir", "same", "tofile"} {
				if err := errors.Join(os.RemoveAll(filepath.Join(parent, p)), c.leave(filepath.Join(parent, p))); err != nil {
					t.Fatal(err)
				}
			}
			// One file where HEAD has one, whose deletion is staged.
			if name == "files in it" {
				writeFile(t, parent, "dir/a.txt", "one\n")
			}

			if got, want := porcelain(table(t, runStatus, req(t, parent, nil))), changedByGit(t, parent); got != want {
				t.Errorf("the status lists\n%swhere git lists\n%s", got, want)
			}
			// But for the file that is not tracked, which git leaves out of its diff.
			got := unhashed(text(t, runDiff, req(t, parent, nil)))
			if want := asBumps(t, unhashed(byGit(t, parent, "diff", "--no-renames", "HEAD"))); name != "files in it" && got != want {
				t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
			}
		})
	}
}

// nestedRepository is a repository that holds another one with no .gitmodules to name it,
// which is what `git add .` makes of a checkout inside a checkout.
func nestedRepository(t *testing.T) (parent, inner string) {
	t.Helper()
	parent = t.TempDir()
	byGit(t, parent, "init", "-q", ".")
	writeFile(t, parent, "o.txt", "one\n")
	inner = filepath.Join(parent, "inner")
	writeFile(t, inner, "i.txt", "one\n")
	byGit(t, inner, "init", "-q", ".")
	for _, dir := range []string{inner, parent} {
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "one")
	}
	return parent, inner
}

// A repository inside another was read as any directory is where no .gitmodules names it:
// deleted, each of its files untracked, and the diff showed them. One whose repository is
// in its own directory, as older git kept a submodule's, was read as being at the commit
// the index records, wherever it was. git reads the commit checked out in each, and what
// has changed since, and so does this.
func TestARepositoryInAnotherIsComparedAsGitDoes(t *testing.T) {
	kinds := map[string]func(t *testing.T) (string, string){
		"nested": nestedRepository,
		"in its own directory": func(t *testing.T) (string, string) {
			parent, inner := nestedRepository(t)
			writeFile(t, parent, ".gitmodules", "[submodule \"inner\"]\n\tpath = inner\n\turl = https://inner.invalid\n")
			byGit(t, parent, "add", ".gitmodules")
			byGit(t, parent, "commit", "-qm", "two")
			byGit(t, parent, "submodule", "--quiet", "init")
			return parent, inner
		},
		"submodule": checkoutWithSubmodule,
	}
	edit := func(t *testing.T, _, inner string) {
		for _, f := range []string{"i.txt", "lib.txt"} {
			if _, err := os.Stat(filepath.Join(inner, f)); err == nil {
				writeFile(t, inner, f, "two\n")
			}
		}
	}
	add := func(t *testing.T, _, inner string) { writeFile(t, inner, "new.txt", "one\n") }
	move := func(t *testing.T, _, inner string) { byGit(t, inner, "commit", "-q", "--allow-empty", "-m", "two") }
	stage := func(t *testing.T, parent, inner string) { byGit(t, parent, "add", filepath.Base(inner)) }
	remove := func(t *testing.T, _, inner string) {
		if err := os.RemoveAll(inner); err != nil {
			t.Fatal(err)
		}
	}
	set := func(key, value string) func(t *testing.T, parent, inner string) {
		return func(t *testing.T, parent, inner string) {
			byGit(t, parent, "config", strings.ReplaceAll(key, "NAME", filepath.Base(inner)), value)
		}
	}
	type step = func(t *testing.T, parent, inner string)
	for name, steps := range map[string][]step{
		"unchanged":                {},
		"edited":                   {edit},
		"with an untracked file":   {add},
		"moved":                    {move},
		"moved and edited":         {move, edit},
		"moved and staged":         {move, stage},
		"moved, staged and edited": {move, stage, edit},
		"with nothing committed": {func(t *testing.T, _, inner string) {
			byGit(t, inner, "symbolic-ref", "HEAD", "refs/heads/unborn")
		}},
		"gone": {remove},
		"taken out of the index and gone": {func(t *testing.T, parent, inner string) {
			byGit(t, parent, "rm", "-q", "--cached", filepath.Base(inner))
		}, remove},
		"marked unchanged, and moved": {func(t *testing.T, parent, inner string) {
			byGit(t, parent, "update-index", "--assume-unchanged", filepath.Base(inner))
		}, move},
		"holding one with an untracked file":                {deeper},
		"holding one with an untracked file, those ignored": {deeper, set("diff.ignoreSubmodules", "untracked")},
		"holding one moved with an untracked file, those ignored": {deeper, func(t *testing.T, _, inner string) {
			byGit(t, filepath.Join(inner, "deep"), "commit", "-q", "--allow-empty", "-m", "two")
		}, set("diff.ignoreSubmodules", "untracked")},
		// Which git applies to a submodule .gitmodules names, and to no other.
		"ignored whole by name, and edited":             {set("submodule.NAME.ignore", "all"), edit},
		"ignored whole by name, and moved":              {set("submodule.NAME.ignore", "all"), move},
		"ignored whole, and moved":                      {set("diff.ignoreSubmodules", "all"), move},
		"ignored whole, moved and staged":               {set("diff.ignoreSubmodules", "all"), move, stage},
		"ignored whole, and gone":                       {set("diff.ignoreSubmodules", "all"), remove},
		"ignored where dirty, and edited":               {set("diff.ignoreSubmodules", "dirty"), edit},
		"ignored where dirty, and moved":                {set("diff.ignoreSubmodules", "dirty"), move},
		"ignored where untracked, and with a file":      {set("diff.ignoreSubmodules", "untracked"), add},
		"ignored where untracked, with one, and edited": {set("diff.ignoreSubmodules", "untracked"), add, edit},
		"never ignored, with an untracked file":         {set("diff.ignoreSubmodules", "none"), add},
	} {
		for kind, make := range kinds {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				parent, inner := make(t)
				for _, step := range steps {
					step(t, parent, inner)
				}
				want := changedByGit(t, parent)
				if got := porcelain(table(t, runStatus, req(t, parent, nil))); got != want {
					t.Errorf("the status lists\n%swhere git lists\n%s", got, want)
				}
				wantDiff := asBumps(t, unhashed(byGit(t, parent, "diff", "--no-renames", "HEAD")))
				if got := unhashed(text(t, runDiff, req(t, parent, nil))); got != wantDiff {
					t.Errorf("the diff is\n%swhere git's is\n%s", got, wantDiff)
				}
				kv, err := runOverview(context.Background(), req(t, parent, nil))
				if err != nil {
					t.Fatal(err)
				}
				if got := pairValue(t, kv, "working tree"); (got == "clean") != (want == "") || strings.Contains(got, "untracked") {
					t.Errorf("the overview says %q, where git lists\n%s", got, want)
				}
			})
		}
	}
}

// One a merge left undecided is listed as that, and diffed at the commit checked out.
func TestAnUnmergedRepositoryInAnotherIsDiffedAsItIsCheckedOut(t *testing.T) {
	parent, inner := nestedRepository(t)
	repo, err := git.PlainOpen(parent)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range slices.Clone(idx.Entries) {
		if e.Name == "inner" {
			e.Stage = index.OurMode
			theirs := *e
			theirs.Stage, theirs.Hash = index.TheirMode, plumbing.NewHash(strings.Repeat("3", 40))
			idx.Entries = append(idx.Entries, &theirs)
		}
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		t.Fatal(err)
	}
	byGit(t, inner, "commit", "-q", "--allow-empty", "-m", "two")
	if got, want := porcelain(table(t, runStatus, req(t, parent, nil))), changedByGit(t, parent); got != want {
		t.Errorf("the status lists\n%swhere git lists\n%s", got, want)
	}
	if got, want := text(t, runDiff, req(t, parent, nil)), asBumps(t, byGit(t, parent, "diff", "HEAD")); got != want || got == "" {
		t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
	}
}

// deeper commits a third repository in the one inside, and leaves a file that is not
// tracked in it.
func deeper(t *testing.T, parent, inner string) {
	t.Helper()
	deep := filepath.Join(inner, "deep")
	writeFile(t, deep, "d.txt", "one\n")
	byGit(t, deep, "init", "-q", ".")
	for _, dir := range []string{deep, inner, parent} {
		byGit(t, dir, "add", ".")
		byGit(t, dir, "commit", "-qm", "deep")
	}
	writeFile(t, deep, "new.txt", "one\n")
}

// Over MCP a repository inside another is opened where the gate allows it: a .git file
// that names one outside the roots, which a caller may write, is not followed, whatever
// is there, and the repository is said not to be compared.
func TestARepositoryInAnotherIsNotFollowedOutOfTheRoots(t *testing.T) {
	outside := secretRepo(t)
	parent, inner := nestedRepository(t)
	if err := os.RemoveAll(filepath.Join(inner, ".git")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, inner, ".git", "gitdir: "+filepath.Join(outside, ".git")+"\n")
	for name, h := range map[string]plugin.Handler{"status": runStatus, "diff": runDiff, "overview": runOverview} {
		v, err := h(context.Background(), guarded(t, parent, parent))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		answered := fmt.Sprintf("%+v", v)
		if !strings.Contains(answered, "not compared") || strings.Contains(answered, outside) ||
			strings.Contains(answered, strings.TrimSpace(byGit(t, outside, "rev-parse", "--short=7", "HEAD"))) {
			t.Errorf("%s does not say that the repository is not compared, or says where it leads: %s", name, answered)
		}
	}
	tbl := table(t, runStatus, guarded(t, parent, parent))
	want := "1 submodule not compared: inner (the path gate refuses it (core.mcp.path.outside))"
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "git.status.submodule" || tbl.Warnings[0].Message != want {
		t.Errorf("the warnings are %+v, want\n%s", tbl.Warnings, want)
	}
}

// A submodule whose HEAD could not be read was listed as nothing, which is one that is
// unchanged. What it lacks may be lost, or be with the remote of a partial clone or in
// another repository, where git finds it: it is said not to be compared, and why.
func TestASubmoduleWhoseHEADCannotBeReadIsNotCompared(t *testing.T) {
	elsewhere := filepath.Join(t.TempDir(), "objects")
	for name, c := range map[string]struct {
		lacks string
		is    func(t *testing.T, lib, store string)
		why   string
	}{
		"its commit is lost": {"HEAD", nil, "reading status: an object it needs is missing from this repository"},
		"its tree is lost":   {"HEAD^{tree}", nil, "reading status: an object it needs is missing from this repository"},
		"its commit is with the remote": {"HEAD", func(t *testing.T, lib, _ string) {
			byGit(t, lib, "config", "remote.origin.promisor", "true")
		}, "it is a partial clone"},
		"a directory is with the remote": {"HEAD:sub", func(t *testing.T, lib, _ string) {
			byGit(t, lib, "config", "remote.origin.promisor", "true")
		}, "it is a partial clone"},
		"its tree is borrowed": {"HEAD^{tree}", func(t *testing.T, _, store string) {
			writeFile(t, store, "info/alternates", elsewhere+"\n")
		}, "it keeps part of its objects in another repository"},
		"a directory is borrowed": {"HEAD:sub", func(t *testing.T, _, store string) {
			writeFile(t, store, "info/alternates", elsewhere+"\n")
		}, "it keeps part of its objects in another repository"},
		"a file in it cannot be named": {"", func(t *testing.T, lib, _ string) {
			writeFile(t, lib, "bad\x1b[31mred.txt", "one\n")
		}, `reading status: a path in this repository holds a control character: "bad\x1b[31mred.txt"`},
	} {
		t.Run(name, func(t *testing.T) {
			parent, lib := checkoutWithSubmodule(t)
			store := filepath.Join(parent, ".git", "modules", "lib", "objects")
			writeFile(t, lib, "sub/a.txt", "one\n")
			byGit(t, lib, "add", ".")
			byGit(t, lib, "commit", "-qm", "two")
			byGit(t, parent, "commit", "-qam", "two")
			if c.lacks != "" {
				object := strings.TrimSpace(byGit(t, lib, "rev-parse", c.lacks))
				if err := os.Remove(filepath.Join(store, object[:2], object[2:])); err != nil {
					t.Fatal(err)
				}
			}
			if c.is != nil {
				c.is(t, lib, store)
			}
			tbl := table(t, runStatus, req(t, parent, nil))
			if got := porcelain(tbl); got != " n lib\n" || len(tbl.Warnings) != 1 {
				t.Fatalf("the status lists %q and warns %+v, want lib not compared", got, tbl.Warnings)
			}
			said := tbl.Warnings[0].Message
			if !strings.HasPrefix(said, "1 submodule not compared: lib ("+c.why) || strings.Contains(said, elsewhere) {
				t.Errorf("the warning is %q, want %q and no place on this machine", said, c.why)
			}
			if body := text(t, runDiff, req(t, parent, nil)); !strings.Contains(body, "lib not compared: "+c.why) || strings.Contains(body, elsewhere) {
				t.Errorf("the diff does not say that lib is not compared, %q:\n%s", c.why, body)
			}
		})
	}
}

// Each submodule in another is a status of its own, so they are followed only so far down.
// What is deeper is said not to be compared: read as unchanged, it hid what git lists.
func TestSubmodulesAreFollowedFourDeep(t *testing.T) {
	parent, _ := nestedRepository(t)
	at := []string{parent}
	for range 5 {
		at = append(at, filepath.Join(at[len(at)-1], "inner"))
	}
	for _, dir := range at[2:] {
		writeFile(t, dir, "i.txt", "one\n")
		byGit(t, dir, "init", "-q", ".")
	}
	for i := len(at) - 1; i >= 0; i-- {
		byGit(t, at[i], "add", ".")
		byGit(t, at[i], "commit", "-q", "--allow-empty", "-m", "two")
	}
	for i, want := range map[int]string{5: " n inner\n", 4: " M inner\n"} {
		writeFile(t, at[i], "i.txt", "two\n")
		if got := porcelain(table(t, runStatus, req(t, parent, nil))); got != want {
			t.Errorf("with a change %d deep, the status lists %q, want %q", i, got, want)
		}
		byGit(t, at[i], "checkout", "-q", ".")
	}
	const why = "submodules are followed 4 deep, and one is deeper than that"
	if tbl := table(t, runStatus, req(t, parent, nil)); len(tbl.Warnings) != 1 ||
		tbl.Warnings[0].Message != "1 submodule not compared: inner ("+why+")" {
		t.Errorf("the warnings are %+v, want %q", tbl.Warnings, why)
	}
	if body := text(t, runDiff, req(t, parent, nil)); body != "inner not compared: "+why+"\n" {
		t.Errorf("the diff is\n%s", body)
	}
	byGit(t, parent, "config", "diff.ignoreSubmodules", "dirty")
	if got := porcelain(table(t, runStatus, req(t, parent, nil))); got != "" {
		t.Errorf("where what is in a submodule is left out, the status lists\n%s", got)
	}
}

// A .git file that names nothing is one git fails on. The rest of the status is told, and
// this is not called clean, with the reason and not the path of it on this machine.
func TestARepositoryInAnotherThatCannotBeOpenedIsNotCompared(t *testing.T) {
	parent, inner := nestedRepository(t)
	if err := os.RemoveAll(filepath.Join(inner, ".git")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, inner, ".git", "gitdir: ../nowhere\n")
	writeFile(t, parent, "o.txt", "two\n")
	tbl := table(t, runStatus, req(t, parent, nil))
	if row := rowFor(t, tbl, "Path", "inner"); row[2] != "not compared" || len(tbl.Rows) != 2 {
		t.Errorf("the status lists %v, want inner not compared and o.txt", tbl.Rows)
	}
	if len(tbl.Warnings) != 1 || !strings.HasPrefix(tbl.Warnings[0].Message, "1 submodule not compared: inner (it is not a git repository: ") {
		t.Errorf("the warnings are %+v", tbl.Warnings)
	}
	if body := text(t, runDiff, req(t, parent, nil)); !strings.Contains(body, "\ninner not compared: it is not a git repository: ") {
		t.Errorf("the diff does not say why inner is not compared:\n%s", body)
	}
}

// Where a file or a link is on disk in place of a submodule, git shows both: the submodule
// gone and the file new. The diff named the first alone, and of one .gitmodules names the
// status said nothing at all.
func TestAFileInPlaceOfASubmoduleIsShownWithItsRemoval(t *testing.T) {
	for name, c := range map[string]struct {
		make func(t *testing.T) (string, string)
		// stage is what the index is given before the file is put on disk.
		stage func(t *testing.T, parent, name string)
	}{
		"nested":    {make: nestedRepository},
		"submodule": {make: checkoutWithSubmodule},
		"nested, the file staged": {make: nestedRepository, stage: func(t *testing.T, parent, name string) {
			byGit(t, parent, "rm", "-q", "--cached", name)
			writeFile(t, parent, name, "a file now\n")
			byGit(t, parent, "add", name)
		}},
		"nested, another file staged": {make: nestedRepository, stage: func(t *testing.T, parent, name string) {
			byGit(t, parent, "rm", "-q", "--cached", name)
			writeFile(t, parent, name, "another\n")
			byGit(t, parent, "add", name)
		}},
		"nested, and ignored whole": {make: nestedRepository, stage: func(t *testing.T, parent, _ string) {
			byGit(t, parent, "config", "diff.ignoreSubmodules", "all")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			parent, inner := c.make(t)
			if err := os.RemoveAll(inner); err != nil {
				t.Fatal(err)
			}
			if c.stage != nil {
				c.stage(t, parent, filepath.Base(inner))
			}
			writeFile(t, parent, filepath.Base(inner), "a file now\n")
			if got, want := porcelain(table(t, runStatus, req(t, parent, nil))), changedByGit(t, parent); got != want {
				t.Errorf("the status lists\n%swhere git lists\n%s", got, want)
			}
			got := unhashed(text(t, runDiff, req(t, parent, nil)))
			if want := asBumps(t, unhashed(byGit(t, parent, "diff", "--no-renames", "HEAD"))); got != want {
				t.Errorf("the diff is\n%swhere git's is\n%s", got, want)
			}
		})
	}
}
