package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// **A pack is read by whatever name git gave it.** go-git keeps only the ones called
// `pack-<hash>.pack`, and `git maintenance run --task=loose-objects`, which `git maintenance
// start` schedules, writes `loose-<hash>.pack`. What is in one was absent and no error: a
// tree that will not load reads as one that was never there, so that a clean checkout had
// hundreds of files staged. It was then refused, with the repack that renames them, until the
// maintenance ran again.
func TestAPackIsReadByWhateverNameItHas(t *testing.T) {
	for name, stem := range map[string]string{
		"as maintenance names it": "loose-", "as git names it": "pack-", "by a name of its own": "kept by hand ",
		"as an old git named it": "pack-" + strings.Repeat("1", 40) + "\x00",
	} {
		t.Run(name, func(t *testing.T) {
			dir, repo := testRepo(t)
			// A subdirectory, whose tree is in the pack where the commit above it is not:
			// with every object in the pack the reader fails outright and says so.
			commitFile(t, repo, dir, "sub/x.txt", "one\n", "initial")
			if err := repo.RepackObjects(&git.RepackConfig{}); err != nil {
				t.Fatal(err)
			}
			dropLooseObjects(t, dir)
			commitFile(t, repo, dir, "top.txt", "two\n", "second")
			renamePacks(t, dir, stem)

			for _, r := range []plugin.Request{
				req(t, dir, nil).WithSurface(plugin.SurfaceCLI), guarded(t, dir, dir).WithSurface(plugin.SurfaceMCP),
			} {
				if tbl := table(t, runStatus, r); len(tbl.Rows) != 0 {
					t.Errorf("%v: a clean checkout has %v changed", r.Surface(), tbl.Rows)
				}
				if tbl := table(t, runLog, r.With(map[string]any{"path": dir, "limit": defaultLogLimit})); len(tbl.Rows) != 2 {
					t.Errorf("%v: the log has %d commits, want 2", r.Surface(), len(tbl.Rows))
				}
			}
			writeFile(t, dir, "sub/x.txt", "changed\n")
			listedAsGit(t, dir)
			if body := text(t, runDiff, req(t, dir, nil)); !strings.Contains(body, "-one\n+changed\n") {
				t.Errorf("the diff is not of what the pack holds:\n%s", body)
			}
		})
	}
}

// Two packs, one of each name, are both read, and so are they from a worktree, whose objects
// are in the repository it is of.
func TestPacksOfEveryNameAreReadTogetherAndFromAWorktree(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "sub/x.txt", "one\n", "initial")
	byGit(t, dir, "repack", "-q", "-d")
	renamePacks(t, dir, "loose-")
	writeFile(t, dir, "sub/y.txt", "two\n")
	byGit(t, dir, "add", ".")
	byGit(t, dir, "commit", "-q", "-m", "second")
	byGit(t, dir, "repack", "-q", "-d")
	other := filepath.Join(t.TempDir(), "other")
	byGit(t, dir, "worktree", "add", "-q", "--detach", other)
	for _, at := range []string{dir, other} {
		if tbl := table(t, runStatus, req(t, at, nil)); len(tbl.Rows) != 0 {
			t.Errorf("%s: a clean checkout has %v changed", at, tbl.Rows)
		}
		if tbl := table(t, runLog, req(t, at, map[string]any{"limit": defaultLogLimit})); len(tbl.Rows) != 2 {
			t.Errorf("%s: the log has %d commits, want 2", at, len(tbl.Rows))
		}
	}
}

// git takes no pack that has no index, as one that is still being written has none and one
// that a stopped fetch leaves behind never will, and nor is one read here: what it holds is
// elsewhere, or not to be had. Nor a file git has begun with a dot, which it is about to
// rename.
func TestAPackWithNoIndexIsPassedOver(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "one\n", "initial")
	byGit(t, dir, "repack", "-q", "-d")
	pack := filepath.Join(dir, ".git", "objects", "pack")
	for _, name := range []string{
		"pack-" + strings.Repeat("1", 40) + ".pack", "loose-" + strings.Repeat("2", 40) + ".pack",
		".tmp-1-pack-" + strings.Repeat("3", 40) + ".pack", ".tmp-1-pack-" + strings.Repeat("3", 40) + ".idx",
	} {
		if err := os.WriteFile(filepath.Join(pack, name), []byte("PACK"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := byGit(t, dir, "log", "--format=%s"); got != "initial\n" {
		t.Fatalf("git's log = %q", got)
	}
	if tbl := table(t, runLog, req(t, dir, map[string]any{"limit": defaultLogLimit})); len(tbl.Rows) != 1 {
		t.Errorf("the log has %d commits, want 1", len(tbl.Rows))
	}
	listedAsGit(t, dir)
}

// Every object in one pack, and none loose, is an ordinary repository.
func TestAnOrdinarilyPackedRepositoryIsStillAnswered(t *testing.T) {
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "a.txt", "hello\n", "initial")
	if err := repo.RepackObjects(&git.RepackConfig{}); err != nil {
		t.Fatal(err)
	}
	dropLooseObjects(t, dir)

	tbl := table(t, runStatus, req(t, dir, nil))
	if len(tbl.Rows) != 0 {
		t.Errorf("rows = %v, want none — the checkout is clean and its pack is readable", tbl.Rows)
	}
}

// dropLooseObjects removes every loose object, leaving the packs as the only
// place the repository's history lives — which is the state `git maintenance`
// leaves behind, and the state in which a skipped pack costs real objects.
func dropLooseObjects(t *testing.T, dir string) {
	t.Helper()
	objects := filepath.Join(dir, ".git", "objects")
	entries, err := os.ReadDir(objects)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		// The two-hex fan-out directories, and nothing else: pack/ and info/
		// are not loose objects.
		if !e.IsDir() || len(e.Name()) != 2 {
			continue
		}
		if err := os.RemoveAll(filepath.Join(objects, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
}

// renamePacks gives each pack a name that starts with stem where git's starts with pack-, or
// that is what stem has before a NUL.
func renamePacks(t *testing.T, dir, stem string) {
	t.Helper()
	packDir := filepath.Join(dir, ".git", "objects", "pack")
	entries, err := os.ReadDir(packDir)
	if err != nil {
		t.Fatal(err)
	}
	renamed := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "pack-") {
			continue
		}
		to := stem + strings.TrimPrefix(name, "pack-")
		if whole, _, is := strings.Cut(stem, "\x00"); is {
			to = whole + filepath.Ext(name)
		}
		if err := os.Rename(filepath.Join(packDir, name), filepath.Join(packDir, to)); err != nil {
			t.Fatal(err)
		}
		renamed++
	}
	if renamed == 0 {
		t.Fatal("no pack to rename — the repack did not produce one")
	}
}

// Reading a repository keeps its packfiles open between the objects it reads,
// where go-git's default storage opened the pack again for each, and every
// capability closes them when it returns: a descriptor left open by each call
// is one a long-running server runs out of. Counted across calls with the
// collector off, since a file the collector finds unreachable closes itself
// and would hide the leak this looks for.
func TestEveryCapabilityClosesThePacksItKeptOpen(t *testing.T) {
	descriptors := func() int {
		entries, err := os.ReadDir("/dev/fd")
		if err != nil {
			t.Skipf("no /dev/fd here to count descriptors in: %v", err)
		}
		return len(entries)
	}
	dir, repo := testRepo(t)
	commitFile(t, repo, dir, "sub/a.txt", "one\n", "initial")
	commitFile(t, repo, dir, "sub/a.txt", "one\ntwo\n", "second")
	if err := repo.RepackObjects(&git.RepackConfig{}); err != nil {
		t.Fatal(err)
	}
	dropLooseObjects(t, dir)
	writeFile(t, dir, "sub/a.txt", "one\ntwo\nthree\n")

	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	type call struct {
		name   string
		run    func() error
		values map[string]any
	}
	var calls []call
	for _, c := range Plugin().Capabilities {
		values := map[string]any{"file": filepath.Join(dir, "sub", "a.txt"), "detail": true}
		calls = append(calls, call{name: c.ID, values: values, run: func() error {
			_, err := c.Run(context.Background(), req(t, dir, values))
			return err
		}})
	}
	calls = append(calls,
		call{name: "git.diff --commit", run: func() error {
			_, err := runDiff(context.Background(), req(t, dir, map[string]any{"commit": "HEAD"}))
			return err
		}},
		call{name: "the commits git.diff suggests", run: func() error {
			if len(suggestCommits(context.Background(), req(t, dir, nil))) == 0 {
				return errors.New("no commits suggested")
			}
			return nil
		}})
	for _, c := range calls {
		if err := c.run(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		before := descriptors()
		for range 5 {
			_ = c.run()
		}
		if after := descriptors(); after > before {
			t.Errorf("%s left %d descriptors open over five calls", c.name, after-before)
		}
	}
}

// A partial clone lacks objects on purpose, and git fetches each as it needs
// it; this reader fetches nothing, and failed at the first it lacked. The
// capabilities that read objects refuse one up front, naming the remote git
// fetches from, whether git marked it as `git clone --filter` does now,
// remote.<name>.promisor, true or with no value at all on any line, a later
// false taking nothing away, or by a remote.<name>.partialCloneFilter alone,
// which git makes a promisor of whatever the promisor line says; or as older
// git did, extensions.partialClone, which git reads only where the config
// sets a format version. The ones that read no object answer.
func TestAPartialCloneIsRefusedToTheCapabilitiesThatReadObjects(t *testing.T) {
	machineConfig(t, "")
	const origin = "[remote \"origin\"]\n\turl = https://example.com/r.git\n"
	for config, partial := range map[string]bool{
		origin + "\tpromisor = true\n\tpartialclonefilter = blob:none\n": true,
		origin + "\tpromisor\n":                                                                true,
		origin + "\tpromisor = false\n":                                                        false,
		origin + "\tpartialCloneFilter = blob:none\n":                                          true,
		origin + "\tpromisor = false\n\tpartialclonefilter = tree:0\n":                         true,
		origin + "\tpartialclonefilter =\n":                                                    true,
		origin + "\tpromisor = true\n[remote \"origin\"]\n\tpromisor = false\n":                true,
		origin + "\tpromisor\n\tpromisor = false\n":                                            true,
		"\trepositoryformatversion = 1\n" + origin + "[extensions]\n\tpartialClone = origin\n": true,
		origin + "[extensions]\n\tpartialClone = origin\n":                                     false,
	} {
		dir := withConfig(t, config)
		for name, code := range codes(t, dir) {
			want := ""
			if partial && (name == "git.status" || name == "git.log") {
				want = "git.objects.partial"
			}
			if code != want {
				t.Errorf("with %q, %s = %q, want %q", config, name, code, want)
			}
		}
		if _, err := runStatus(context.Background(), req(t, dir, nil)); partial && (err == nil || !strings.Contains(err.Error(), "from origin")) {
			t.Errorf("the refusal %v does not name the remote", err)
		}
	}
}

// git reads remote.<name>.promisor from every file of config it reads and
// from its environment, as `git -c` sets it: a line in the operator's global
// or system file makes git fetch what a repository lacks from that remote, as
// the repository's own line would. This read the repository's config alone,
// and let such a clone through. It is refused, the hint naming the file; the
// format's extensions.partialClone is read from the repository's config
// alone, as git reads it. A file git reads and this cannot is refused, as git
// runs nothing with it. Where git is on PATH, it is asked whether it fetches.
func TestAPromisorSetInAnyConfigGitReadsMakesAPartialClone(t *testing.T) {
	origin := "[remote \"origin\"]\n\turl = " + filepath.Join(t.TempDir(), "gone") + "\n"
	for what, c := range map[string]struct {
		global, system, parameters string
		want, named                string
	}{
		"global":                   {global: "[remote \"origin\"]\n\tpromisor = true\n", want: "git.objects.partial", named: ".gitconfig"},
		"global, with no value":    {global: "[remote \"origin\"]\n\tpromisor\n", want: "git.objects.partial", named: ".gitconfig"},
		"global, false":            {global: "[remote \"origin\"]\n\tpromisor = false\n"},
		"global filter":            {global: "[remote \"origin\"]\n\tpartialCloneFilter = blob:none\n", want: "git.objects.partial", named: ".gitconfig"},
		"system":                   {system: "[remote \"origin\"]\n\tpromisor = yes\n", want: "git.objects.partial", named: "system"},
		"git -c":                   {parameters: "'remote.origin.promisor'='true'", want: "git.objects.partial", named: "environment"},
		"git -c, with no value":    {parameters: "'remote.origin.promisor'", want: "git.objects.partial", named: "environment"},
		"global partialClone":      {global: "[extensions]\n\tpartialClone = origin\n"},
		"git -c partialClone":      {parameters: "'extensions.partialClone'='origin'"},
		"a global git cannot read": {global: "[remote \"origin\"\n", want: "git.config.unreadable"},
	} {
		home := machineConfig(t, c.global)
		if c.system != "" {
			writeFile(t, home, "system-gitconfig", c.system)
			t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(home, "system-gitconfig"))
		} else {
			t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
		}
		if c.parameters != "" {
			t.Setenv("GIT_CONFIG_PARAMETERS", c.parameters)
		}
		dir := withConfig(t, "\trepositoryformatversion = 1\n"+origin)
		for name, code := range codes(t, dir) {
			want := ""
			switch {
			case name == "git.status" || name == "git.log":
				want = c.want
			case c.want == "git.config.unreadable":
				// git.config, git.hooks and git.remotes read the same
				// files, and fail on it in their own words.
				want = name + ".failed"
			}
			if code != want {
				t.Errorf("%s, %s = %q, want %q", what, name, code, want)
			}
		}
		_, err := runLog(context.Background(), req(t, dir, nil))
		var verr *view.Error
		if c.named != "" && (!errors.As(err, &verr) || !strings.Contains(verr.Message, "from origin") ||
			!strings.Contains(verr.Hint, c.named)) {
			t.Errorf("%s, the refusal %v does not name origin and %s", what, err, c.named)
		}
		if fetches, ok := fetchesByGit(t, dir, "origin"); ok && c.want != "git.config.unreadable" && fetches != (c.want != "") {
			t.Errorf("%s, git fetches what the repository lacks: %v, and this answers %q", what, fetches, c.want)
		}
	}
}

// fetchesByGit is whether the git on PATH, asked for an object dir does not
// hold, fetches it from remote, as git's trace spells the name; ok is false
// where there is no git to ask.
func fetchesByGit(t *testing.T, dir, remote string) (fetches, ok bool) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		return false, false
	}
	cmd := exec.Command("git", "-C", dir, "cat-file", "-e", strings.Repeat("1", 40))
	cmd.Env = append(os.Environ(), "GIT_TRACE=1")
	out, _ := cmd.CombinedOutput()
	return strings.Contains(string(out), "run_command: git") && strings.Contains(string(out), " fetch "+remote+" "), true
}

// extensions.partialClone set to nothing names a remote, the one named
// nothing: git reads the repository as a partial clone, and fetches what it
// lacks by running git fetch with the empty name. This read the empty name as
// none. Where the config sets no format version git passes over every
// extension, and it is no partial clone; with no value at all it is one git
// refuses to open (TestARepositorysFormatIsDecidedAsGitDecidesIt).
func TestAPartialCloneExtensionSetToNothingIsAPartialClone(t *testing.T) {
	machineConfig(t, "")
	for config, partial := range map[string]bool{
		"\trepositoryformatversion = 1\n[extensions]\n\tpartialClone =\n": true,
		"\trepositoryformatversion = 0\n[extensions]\n\tpartialClone =\n": true,
		"[extensions]\n\tpartialClone =\n":                                false,
	} {
		dir := withConfig(t, config)
		_, err := runLog(context.Background(), req(t, dir, nil))
		if got := errCode(err) == "git.objects.partial"; got != partial ||
			partial && !strings.Contains(err.Error(), `lacks from "" as`) {
			t.Errorf("with %q, git.log = %v, want it refused as a partial clone: %v", config, err, partial)
		}
		if fetches, ok := fetchesByGit(t, dir, "''"); ok && fetches != partial {
			t.Errorf("with %q, git fetches what the repository lacks: %v", config, fetches)
		}
	}
}

// A partial clone git made is refused as one.
func TestAPartialCloneGitMadeIsRefusedAsOne(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git to make one with")
	}
	src, repo := testRepo(t)
	commitFile(t, repo, src, "a.txt", "v1\n", "initial")
	clone := filepath.Join(t.TempDir(), "clone")
	cmd := exec.Command("git", "-c", "uploadpack.allowFilter=true", "clone", "-q", "--no-local", "--filter=blob:none",
		"file://"+src, clone)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("git made no partial clone: %v: %s", err, out)
	}
	if _, err := runLog(context.Background(), req(t, clone, nil)); errCode(err) != "git.objects.partial" {
		t.Errorf("git.log of a partial clone = %v, want git.objects.partial", err)
	}
	rowFor(t, table(t, runRemotes, req(t, clone, nil)), "Remote", "origin")
}

// A repository that borrows objects from another one, as `git clone --shared` and
// --reference make it, is said to be that. It answered "object not found", and once it
// had a commit of its own, called what it borrows lost. git makes it whole, and it then
// reads.
func TestARepositoryThatBorrowsObjectsIsRefusedAsOne(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	byGit(t, root, "init", "-q", src)
	for _, f := range []string{"a.txt", "sub/b.txt"} {
		writeFile(t, src, f, "one\n")
	}
	byGit(t, src, "add", ".")
	byGit(t, src, "commit", "-qm", "one")

	for name, clone := range map[string][]string{
		"shared":    {"--shared", src},
		"reference": {"--reference", src, "file://" + src},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(root, name)
			byGit(t, root, append(append([]string{"clone", "-q"}, clone...), dir)...)
			writeFile(t, dir, "a.txt", "two\n")
			byGit(t, dir, "commit", "-qam", "two")
			for capability, h := range map[string]plugin.Handler{"status": runStatus, "log": runLog, "diff": runDiff, "overview": runOverview} {
				for surface, r := range map[string]plugin.Request{"cli": req(t, dir, nil), "mcp": guarded(t, root, dir)} {
					_, err := h(context.Background(), r)
					verr, ok := err.(*view.Error)
					if !ok || verr.Code != "git.objects.borrowed" || strings.Contains(verr.Message+verr.Hint, src) ||
						!strings.Contains(verr.Hint, "`git repack -a -d`") || !strings.Contains(verr.Hint, "objects/info/alternates") {
						t.Errorf("git.%s, %s: %v, want git.objects.borrowed with the way out and not where it borrows from", capability, surface, err)
					}
				}
			}
			for capability, h := range map[string]plugin.Handler{"config": runConfig, "hooks": runHooks, "remotes": runRemotes} {
				if _, err := h(context.Background(), req(t, dir, nil)); err != nil {
					t.Errorf("git.%s reads no object, and is refused: %v", capability, err)
				}
			}

			byGit(t, dir, "repack", "-q", "-a", "-d")
			if err := os.Remove(filepath.Join(dir, ".git", "objects", "info", "alternates")); err != nil {
				t.Fatal(err)
			}
			byGit(t, dir, "fsck", "--strict")
			if got := porcelain(table(t, runStatus, req(t, dir, nil))); got != "" {
				t.Errorf("made whole, the status lists\n%s", got)
			}
			if tbl := table(t, runLog, req(t, dir, map[string]any{"limit": defaultLogLimit})); len(tbl.Rows) != 2 {
				t.Errorf("made whole, the log has %d commits, want 2", len(tbl.Rows))
			}
		})
	}
}

// A file of alternates that names none borrows nothing, and one whose repository holds
// every object borrows all the same, as a partial clone that lacks none is one.
func TestARepositoryBorrowsWhereItsAlternatesNameADirectory(t *testing.T) {
	for alternates, want := range map[string]string{
		"":                              "",
		"\n# none\n\n":                  "",
		"# one\n\n../../more/objects\n": "git.objects.borrowed",
	} {
		dir, repo := testRepo(t)
		commitFile(t, repo, dir, "a.txt", "one\n", "one")
		writeFile(t, dir, ".git/objects/info/alternates", alternates)
		if _, err := runStatus(context.Background(), req(t, dir, nil)); errCode(err) != want {
			t.Errorf("with %q: %v, want %q", alternates, err, want)
		}
	}
}
