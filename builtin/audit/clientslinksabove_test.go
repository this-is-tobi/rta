package audit

import (
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A clone has what git tracks and no more, and the way of a link can go through a directory
// that the first build makes: the kernel follows it from then on, so where it leads is said
// before that. What is there is gone on with as anything else is, links and all.
func TestALinkThroughWhatIsNotThereYetIsFollowed(t *testing.T) {
	_, project := projectWith(t, map[string]string{
		"AGENTS.md":        "node_modules/../docs/a.md",
		"docs/a.md":        "../../../" + awsCredentials,
		".claude":          "build/../tools",
		"tools/commands/x": "../../docs/a.md",
		"GEMINI.md":        "node_modules/../docs/b.md",
	})
	for _, built := range []bool{false, true} {
		if built {
			for _, dir := range []string{"node_modules", "build"} {
				if err := os.Mkdir(filepath.Join(project, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
		}
		wantRows(t, linkRows(t, "~/work/app/"), map[string]string{"AGENTS.md": findings.Fail, "tools/commands/x": findings.Fail})
	}

	// That a step of it is not there is said, whatever is at the end: nobody can read it yet.
	writeClientFile(t, filepath.Join(filepath.Dir(project), "notes.md"), "")
	linked(t, filepath.Join(project, "AGENTS.override.md"), "dist/../../notes.md")
	linked(t, filepath.Join(project, "CLAUDE.local.md"), "docs/../../notes.md")
	for name, gone := range map[string]bool{"AGENTS.override.md": true, "CLAUDE.local.md": false} {
		if row := linkRows(t, "~/work/app/")[name]; row == nil || strings.Contains(row[2], "nothing is there now") != gone {
			t.Errorf("the row of %s is %q, want it to say that nothing is there: %v", name, row, gone)
		}
	}

	// And so is one that goes past a host and back.
	resolved, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	linked(t, filepath.Join(project, "CLAUDE.md"), "/net/.."+filepath.Join(resolved, "docs", "a.md"))
	if row := linkRows(t, "~/work/app/")["CLAUDE.md"]; row == nil || row[1] != findings.Fail {
		t.Errorf("the row of a link by way of /net is %q", row)
	}
}

// A repository can have a link that takes as long to follow as all its files. One like that is
// followed as far as any that is meant, and said to go on, so that a few of them in the first
// places looked at hide nothing behind them. Enough of them end the walk, and then the audit
// does not say that all is well.
func TestLinksThatTakeLongHideNoOther(t *testing.T) {
	chain := func(links map[string]string, hops int) {
		for i := range hops {
			links["d/"+strconv.Itoa(i)] = strings.Repeat("x/../", 190) + strconv.Itoa(i+1)
		}
	}
	first := []string{"AGENTS.md", "AGENT.md", "AGENTS.override.md", "CLAUDE.md", "CLAUDE.local.md", "GEMINI.md", ".cursorrules"}
	for _, real := range first {
		links := map[string]string{}
		chain(links, 250)
		want := map[string]string{real: findings.Fail}
		for _, name := range first {
			if name != real {
				links[name], want[name] = "d/0", findings.Warn
			}
		}
		links[real] = "../../" + awsCredentials
		projectWith(t, links)
		wantRows(t, linkRows(t, "~/work/app/"), want)
	}

	// One of a few hops to a file that is there is followed to it, however it is spelled.
	links := map[string]string{"AGENTS.md": "d/0", "d/5": "." + strings.Repeat("/", 990) + "6"}
	chain(links, 5)
	_, project := projectWith(t, links)
	writeClientFile(t, filepath.Join(project, "d", "6"), "")
	wantRows(t, linkRows(t, "~/work/app/"), nil)

	links = map[string]string{}
	chain(links, 250)
	for i := range 130 {
		links[".claude/commands/"+strconv.Itoa(i)+".md"] = "../../d/0"
	}
	projectWith(t, links)
	row := linkRows(t, "")["links"]
	if row == nil || row[1] != findings.Warn {
		t.Errorf("the row of a walk that was ended is %q", row)
	}
	if overall := agentRows(t, plugin.SurfaceCLI)["overall"]; overall == nil || overall[1] == findings.OK {
		t.Errorf("the overall line is %q", overall)
	}
}

// Some clients read the directories above a repository, so what is there is looked at by the
// names of what they read: the rest of an archive that was unpacked, with the repository in
// it. It is in no repository, and there a person has links of their own to their own notes,
// which say nothing. A credential says as much there as anywhere.
func TestTheDirectoriesAboveAreLookedAtForCredentials(t *testing.T) {
	home, _ := projectWith(t, nil)
	above := filepath.Join(home, "work")
	linked(t, filepath.Join(above, "AGENTS.md"), "../"+awsCredentials)
	linked(t, filepath.Join(above, "CLAUDE.md"), "/elsewhere/house-rules.md")
	linked(t, filepath.Join(above, "AGENTS.override.md"), "../"+awsCredentials)
	linked(t, filepath.Join(above, ".claude", "CLAUDE.local.md"), "../../"+awsCredentials)
	linked(t, filepath.Join(above, ".opencode"), "../dotfiles/opencode")
	linked(t, filepath.Join(home, "dotfiles", "opencode", "commands", "x.md"), "../../../"+netrc)
	linked(t, filepath.Join(above, "other", "AGENTS.md"), "../../"+netrc)
	linked(t, filepath.Join(home, "CLAUDE.local.md"), netrc)
	linked(t, filepath.Join(home, clientNamed(t, "claude").HomeDir, "CLAUDE.md"), "../dotfiles/CLAUDE.md")
	linked(t, filepath.Join(home, clientNamed(t, "claude").HomeDir, "rules", "x.md"), "../../"+sshKey)
	linked(t, filepath.Join(filepath.Dir(home), "CLAUDE.md"), filepath.Join(home, netrc))

	rows := linkRows(t, "")
	wantRows(t, rows, map[string]string{
		"~/work/AGENTS.md": findings.Fail, "~/dotfiles/opencode/commands/x.md": findings.Fail,
		"~/CLAUDE.local.md": findings.Fail, "~/.claude/rules/x.md": findings.Fail,
	})
	const where = ", where credentials are kept, and nothing is there now, in ~/work, a directory above this one — "
	if row := rows["~/work/AGENTS.md"]; row != nil && (!strings.HasPrefix(row[2], "a link to ~/"+awsCredentials+where+"Claude Code, OpenCode and Cursor read this place unasked") ||
		!strings.HasSuffix(row[2], "; remove the link if you did not expect it")) {
		t.Errorf("the row is %q, want one of ~/work for the clients that read it from here", row)
	}
	if row := rows["~/dotfiles/opencode/commands/x.md"]; row != nil && !strings.HasPrefix(row[2], "a link to ~/"+netrc+where) {
		t.Errorf("the row is %q, want the directory it was come to from", row)
	}

	// From the home directory or one of a client's, which are no project, from there on up.
	for in, want := range map[string]map[string]string{
		".":                              {"~/CLAUDE.local.md": findings.Fail, "~/.claude/rules/x.md": findings.Fail},
		clientNamed(t, "claude").HomeDir: {"~/CLAUDE.local.md": findings.Fail, "~/.claude/rules/x.md": findings.Fail},
	} {
		t.Chdir(filepath.Join(home, in))
		wantRows(t, linkRows(t, ""), want)
	}
}

// Out of the home directory the directories above are the machine's, up to the first.
func TestTheDirectoriesAboveEndAtTheHomeDirectoryOrTheRoot(t *testing.T) {
	home, project := projectWith(t, nil)
	aboveOf := func(wd string) (dirs []string) {
		// There can be thousands, so what is looked at in all of them has one end.
		budgets := map[*int]bool{}
		for _, w := range linkWalks(t.Context(), homePlacesOf(machine(home), readAnew), wd, linksLookedAt) {
			if w.above {
				dirs, budgets[w.left] = append(dirs, w.wd), true
			}
		}
		if len(budgets) > 1 {
			t.Errorf("the directories above %s are looked at up to %d ends", wd, len(budgets))
		}
		return dirs
	}
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := aboveOf(filepath.Join(project)), []string{filepath.Join(resolved, "work"), resolved}; !slices.Equal(got, want) {
		t.Errorf("above a project of the home directory are %v, want %v", got, want)
	}
	out, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := aboveOf(out); len(got) != strings.Count(out, "/") || got[0] != filepath.Dir(out) || got[len(got)-1] != "/" {
		t.Errorf("above %s are %v", out, got)
	}
	if got := aboveOf("/"); len(got) != 0 {
		t.Errorf("above the root are %v", got)
	}

	// But for the one that every name in is a host's.
	hosts, onHosts := placeOfHosts(t)
	onHosts()
	src := filepath.Join(hosts, "build", "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := aboveOf(src), []string{filepath.Dir(src), filepath.Dir(hosts)}; len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Errorf("above a project of another host are %v, want them to begin %v", got, want)
	}
}

// A code host shows a finding beside the file it is in, by the path that the repository has for it.
// So a link of the project has that path, wherever in the project the audit is run, and one that
// is in no file of this repository has none: beside a file of the same name it would be a finding
// about that one.
func TestALinkIsAFileOfTheProjectOrOfNone(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md": "/elsewhere/house-rules.md", "app/.claude/commands/x.md": "../../../../../" + awsCredentials,
		"libs/part/CLAUDE.md": "/elsewhere",
	})
	linked(t, filepath.Join(home, "work", "AGENTS.md"), "../"+awsCredentials)
	if err := os.MkdirAll(filepath.Join(project, "libs", "part", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	filesFrom := func(wd string) map[string]string {
		t.Helper()
		t.Chdir(wd)
		rows := linkRows(t, "")
		v, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
		if err != nil {
			v = incomplete(t, err, "audit.clients.incomplete")
		}
		files := filesOf(t, v)
		out := map[string]string{}
		for name := range rows {
			out[name] = files[name]
		}
		return out
	}
	inside := map[string]string{
		"~/work/app/AGENTS.md": "AGENTS.md", "~/work/app/app/.claude/commands/x.md": "app/.claude/commands/x.md",
		"~/work/app/libs/part/CLAUDE.md": "", "~/work/AGENTS.md": "",
	}
	for _, wd := range []string{project, filepath.Join(project, "app")} {
		if got := filesFrom(wd); !maps.Equal(got, inside) {
			t.Errorf("from %s the files are %v, want %v", wd, got, inside)
		}
	}
	// The repository around a submodule is another one than the submodule.
	if got, want := filesFrom(filepath.Join(project, "libs", "part")), (map[string]string{
		"~/work/app/libs/part/CLAUDE.md": "CLAUDE.md", "~/work/app/AGENTS.md": "", "~/work/AGENTS.md": "",
	}); !maps.Equal(got, want) {
		t.Errorf("from a repository inside, the files are %v, want %v", got, want)
	}
	// And where there is no repository, from where the audit is run.
	if err := os.Remove(filepath.Join(project, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := filesFrom(project); !maps.Equal(got, inside) {
		t.Errorf("in no repository the files are %v, want %v", got, inside)
	}
}

// A directory above that is in a repository is that one's, and is judged as one of a project:
// a submodule is run in, and what it is a part of came with it.
func TestTheRepositoryASubmoduleIsInIsJudgedByItself(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md": "docs/agents.md", "CLAUDE.md": "../notes.md", "libs/CLAUDE.md": "../../notes.md", "libs/AGENTS.md": "../.env",
		"GEMINI.md": "../../" + netrc, "other/AGENTS.md": "../../../" + netrc,
	})
	linked(t, filepath.Join(home, "work", "CLAUDE.md"), "/elsewhere")
	part := filepath.Join(project, "libs", "part")
	if err := os.MkdirAll(filepath.Join(project, ".git", "modules", "libs", "part"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeClientFile(t, filepath.Join(part, ".git"), "gitdir: ../../.git/modules/libs/part\n")
	t.Chdir(part)
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{"CLAUDE.md": findings.Warn, "libs/CLAUDE.md": findings.Warn, "libs/AGENTS.md": findings.Fail})
	for name, want := range map[string]string{
		"CLAUDE.md":      "a link to ~/work/notes.md, outside the repository it is in, and nothing is there now, in ~/work/app, a directory above this one — ",
		"libs/AGENTS.md": "a link to ~/work/app/.env, in the repository it is in, where credentials are kept, and nothing is there now, in ~/work/app/libs, a directory above this one — ",
	} {
		if row := rows[name]; row != nil && !strings.HasPrefix(row[2], want) {
			t.Errorf("the row is %q, want it to begin %q", row, want)
		}
	}
}

// Git tracks a .hg as any other name, and every client goes by git: from a directory with one in it,
// which a repository can have anywhere, the clients read on to the first directory of git's. What is
// read of a project is looked at up to there, and what is read above one past it.
func TestAMarkOfAnotherVersionControlEndsNoGitRepository(t *testing.T) {
	for _, mark := range kinDirs[1:] {
		home, project := projectWith(t, map[string]string{
			"GEMINI.md": "../../" + awsCredentials, ".github/copilot-instructions.md": "../../../" + awsCredentials, "CLAUDE.md": "/elsewhere/rules.md",
			"packages/GEMINI.md": "/elsewhere/rules.md", "packages/web/GEMINI.md": "../../docs/a.md", "packages/web/" + mark + "/a/AGENTS.md": "/elsewhere",
			"packages/other/GEMINI.md": "../../../../" + awsCredentials,
		})
		for _, name := range []string{"GEMINI.md", "AGENTS.md"} {
			linked(t, filepath.Join(home, "work", name), "../"+awsCredentials)
		}
		if err := os.MkdirAll(filepath.Join(project, "packages", mark), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(filepath.Join(project, "packages", "web"))
		wantRows(t, linkRows(t, "~/work/"), map[string]string{
			"app/GEMINI.md": findings.Fail, "app/.github/copilot-instructions.md": findings.Fail, "app/CLAUDE.md": findings.Warn,
			// Each by the directory it is in, which another program than git has for its repository.
			"app/packages/GEMINI.md": findings.Warn, "app/packages/web/GEMINI.md": findings.Warn, "app/packages/web/" + mark + "/a/AGENTS.md": findings.Warn,
			"AGENTS.md": findings.Fail,
		})

		// With no git around it, it is where the project ends.
		if err := os.Remove(filepath.Join(project, ".git")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(project, mark), 0o755); err != nil {
			t.Fatal(err)
		}
		wantRows(t, linkRows(t, "~/work/"), map[string]string{
			"app/CLAUDE.md": findings.Warn, "app/packages/web/GEMINI.md": findings.Warn, "AGENTS.md": findings.Fail,
		})
	}
}

// What a .git says is the word of whoever wrote it. Git makes none that is a link, and an
// archive can have any: nothing that one says has a file of somebody else's count as one of
// the project, or leaves one of the project's own places out.
func TestAGitThatLiesHasNothingCountAsInside(t *testing.T) {
	home, project := projectWith(t, map[string]string{
		"AGENTS.md": "../other/notes.md", "CLAUDE.md": "../notes.md", ".claude/commands/x.md": "../../../other/notes.md",
		"GEMINI.md": "docs/of-the-project.md",
	})
	other, tree, dot := filepath.Join(home, "work", "other"), filepath.Join(home, "work", "tree"), filepath.Join(project, ".git")
	gitdir := filepath.Join(other, ".git", "worktrees", "tree")
	writeClientFile(t, filepath.Join(gitdir, "gitdir"), filepath.Join(tree, ".git")+"\n")
	writeClientFile(t, filepath.Join(tree, ".git"), "gitdir: "+gitdir+"\n")
	writeClientFile(t, filepath.Join(other, "notes.md"), "")
	writeClientFile(t, filepath.Join(project, ".claude", "worktrees", "y", "gitdir"), dot+"\n")
	if err := os.MkdirAll(filepath.Join(home, "work", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(home, "work", "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	says := func(gitdir string) func() error {
		return func() error { return os.WriteFile(dot, []byte("gitdir: "+gitdir+"\n"), 0o600) }
	}
	leads := func(to string) func() error { return func() error { return os.Symlink(to, dot) } }
	for name, put := range map[string]func() error{
		"a link to a repository":                     leads("../other/.git"),
		"a link to a worktree's file":                leads("../tree/.git"),
		"a link to nothing":                          leads("nowhere"),
		"a link to itself":                           leads(".git"),
		"a link to a pipe":                           leads(pipe),
		"a link to a device":                         leads("/dev/zero"),
		"a pipe":                                     func() error { return syscall.Mkfifo(dot, 0o600) },
		"a submodule of what is above":               says("../.git/modules/app"),
		"what is above itself":                       says("../.git"),
		"the home directory":                         says(home),
		"the root":                                   says("/"),
		"another repository":                         says("../other/.git"),
		"a worktree of another that is not this":     says(gitdir),
		"the project itself":                         says("."),
		"a directory of the clients":                 says(".claude"),
		"a worktree of a directory of the clients's": says(".claude/worktrees/y"),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.RemoveAll(dot); err != nil {
				t.Fatal(err)
			}
			if err := put(); err != nil {
				t.Fatal(err)
			}
			rows := linkRows(t, "~/work/app/")
			wantRows(t, rows, map[string]string{
				"AGENTS.md": findings.Warn, "CLAUDE.md": findings.Warn, ".claude/commands/x.md": findings.Warn,
			})
			for at, row := range rows {
				if !strings.Contains(row[2], ", outside this project") {
					t.Errorf("%s is said to be something else than outside: %q", at, row[2])
				}
			}
		})
	}
}

// Another program for version control than git has a repository from the same directory on.
func TestARepositoryOfAnotherVersionControlIsOne(t *testing.T) {
	home := fakeHome(t, nil)
	for _, dir := range []string{".hg", ".jj", ".sl"} {
		root := filepath.Join(home, "work", dir[1:])
		linked(t, filepath.Join(root, "packages", "a", "AGENTS.md"), "../../AGENTS.md")
		linked(t, filepath.Join(root, "CLAUDE.md"), dir+"/store")
		linked(t, filepath.Join(root, "GEMINI.md"), "../notes.md")
		linked(t, filepath.Join(root, dir, "store", "AGENTS.md"), "/elsewhere")
		// Only git has a file for a directory of its own, so one of this name is a file of theirs.
		writeClientFile(t, filepath.Join(root, "packages", dir), "")
		t.Chdir(filepath.Join(root, "packages", "a"))
		wantRows(t, linkRows(t, "~/work/"+dir[1:]+"/"), map[string]string{"CLAUDE.md": findings.Warn, "GEMINI.md": findings.Warn})

		// Git tracks a directory of that name as any other.
		if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		wantRows(t, linkRows(t, "~/work/"+dir[1:]+"/"), map[string]string{
			"CLAUDE.md": findings.Warn, "GEMINI.md": findings.Warn, dir + "/store/AGENTS.md": findings.Warn,
		})
	}
}

// Linux has a link to the directory of whoever follows it. Followed by rta it can lead into the
// project, and by the client to anywhere, so it is not followed, and is outside.
func TestALinkThatLeadsEachProgramElsewhereIsOutside(t *testing.T) {
	for path, want := range map[string]bool{
		"/proc/self": true, "/proc/thread-self": true, "/proc/4242": true, "/dev/fd": true, "/DEV/FD": true,
		"/proc": false, "/proc/cpuinfo": false, "/proc/42x": false, "/proc/self2": false, "/dev": false, "/dev/fdx": false, "/dev/null": false,
		"/home/ada/proc/self": false,
	} {
		if got := isApart(path); got != want {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}

	home, project := projectWith(t, map[string]string{
		"AGENTS.md": "/proc/self/cwd/docs/a.md", "CLAUDE.md": "docs/fd", "docs/fd": "/dev/fd/3", "GEMINI.md": "/proc/4242/environ",
		".cursorrules": "/proc/self/cwd/." + "env",
	})
	w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, linksLookedAt)
	w.readlink = func(at string) (string, error) {
		switch at {
		case "/proc/self":
			return "4242", nil
		case "/proc/4242/cwd":
			return w.root, nil
		}
		return os.Readlink(at)
	}
	w.walk()
	var found []string
	for _, l := range w.found() {
		found = append(found, filepath.Base(l.at)+" "+l.status()+" "+l.to)
		if !strings.Contains(w.says(l), ", which leads somewhere else for each program that follows it") {
			t.Errorf("the row is %q", w.says(l))
		}
	}
	if want := []string{".cursorrules fail /proc/self/cwd/." + "env", "GEMINI.md fail /proc/4242/environ",
		"AGENTS.md warn /proc/self/cwd/docs/a.md", "CLAUDE.md warn /dev/fd/3"}; !slices.Equal(found, want) {
		t.Errorf("the links are %q, want %q", found, want)
	}
}

// A directory can let whoever has the name of a file in it read that, and list none. The names
// that every client looks for are looked up there, and of the others the report says that it
// does not have them.
func TestADirectoryThatIsNotListedIsSaidToBe(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists every directory")
	}
	_, project := projectWith(t, map[string]string{
		".claude/skills/x/SKILL.md": "../../../../../" + awsCredentials, "pkg/CLAUDE.md": "../../../" + awsCredentials, "none/CLAUDE.md": "/elsewhere",
	})
	for dir, mode := range map[string]os.FileMode{".claude/skills/x": 0o311, "pkg": 0o311, "none": 0} {
		at := filepath.Join(project, dir)
		if err := os.Chmod(at, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(at, 0o755) })
	}
	rows := linkRows(t, "~/work/app/")
	wantRows(t, rows, map[string]string{"pkg/CLAUDE.md": findings.Fail, "links": findings.Warn})
	if row, want := rows["links"], "~/work/app/.claude/skills/x and ~/work/app/pkg can be gone into and not listed, so what is there was not looked at for links — "; row != nil && !strings.HasPrefix(row[2], want) {
		t.Errorf("the row is %q, want it to begin %q", row, want)
	}
	_, err := runClients(t.Context(), req(map[string]any{}), testCatalog)
	incomplete(t, err, "audit.clients.incomplete")
}

// Trees of links nobody would write, against what the file system says of each: every place
// that a client goes into by itself, with the links in it followed, is named or is behind one
// that is, where it is out of the project, and is not where it is in it.
func TestWhatIsNamedIsWhatTheFileSystemLeadsOutTo(t *testing.T) {
	const rounds = 80
	rnd := rand.New(rand.NewSource(20))
	home, err := filepath.EvalSymlinks(fakeHome(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	out := 0
	for round := range rounds {
		work := filepath.Join(home, strconv.Itoa(round))
		project := filepath.Join(work, "app")
		treeOfLinks(t, rnd, work, project)
		want := leadOut(project)
		out += len(want)
		w := newLinkWalk(t.Context(), homePlacesOf(machine(home), readAnew), project, linksLookedAt)
		w.walk()
		var got []string
		for _, l := range w.found() {
			got = append(got, l.at)
			if to, err := filepath.EvalSymlinks(l.at); err == nil && isUnder(project, to) {
				t.Errorf("round %d: %s is named and leads to %s", round, l.at, to)
			}
		}
		for _, at := range want {
			if !isNamed(project, at, got) {
				t.Errorf("round %d: %s leads out and is not named; %v are", round, at, got)
			}
		}
	}
	if out < rounds {
		t.Errorf("%d links lead out of %d trees, which is no test", out, rounds)
	}
}

// treeOfLinks makes a project in work, with a directory beside it for its links to lead to.
func treeOfLinks(t *testing.T, rnd *rand.Rand, work, project string) {
	t.Helper()
	names := []string{".claude", ".agents", "skills", "commands", "AGENTS.md", "CLAUDE.md", "a", "b", "tools"}
	pick := func() string { return names[rnd.Intn(len(names))] }
	writeClientFile(t, filepath.Join(work, "else", "CLAUDE.md"), "")
	writeClientFile(t, filepath.Join(work, "else", "a", "x"), "")
	linked(t, filepath.Join(work, "else", "back"), "../app/tools")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	dirs := []string{project}
	for range 30 + rnd.Intn(30) {
		// A name that is taken is left as it is.
		at := filepath.Join(dirs[rnd.Intn(len(dirs))], pick())
		switch rnd.Intn(8) {
		case 0, 1, 2:
			if os.Mkdir(at, 0o755) == nil {
				dirs = append(dirs, at)
			}
		case 3:
			if _, err := os.Lstat(at); err != nil {
				writeClientFile(t, at, "")
			}
		default:
			up := strings.Repeat("../", rnd.Intn(5))
			var target string
			switch rnd.Intn(8) {
			default:
				out := strings.Repeat("../", strings.Count(strings.TrimPrefix(at, project), "/"))
				target = out + "else/" + []string{"CLAUDE.md", "a", "a/x", "back", "back/a", "."}[rnd.Intn(6)]
			case 1:
				target = up + pick()
			case 2:
				target = pick() + "/" + up + pick()
			case 3:
				target, _ = filepath.Rel(filepath.Dir(at), filepath.Join(dirs[rnd.Intn(len(dirs))], []string{"", pick()}[rnd.Intn(2)]))
			case 4:
				target = up + pick() + "/./" + pick() + "/"
			}
			_ = os.Symlink(target, at)
		}
	}
}

// leadOut are the places in project that a client goes to by itself and that are out of it, by
// what the file system says.
func leadOut(project string) (out []string) {
	has := map[string]bool{}
	lookAt := func(at string) (real string, dir bool) {
		real, err := filepath.EvalSymlinks(at)
		if err != nil {
			return "", false
		}
		if !isUnder(project, real) {
			if !has[at] {
				has[at], out = true, append(out, at)
			}
			return "", false
		}
		info, err := os.Stat(real)
		return real, err == nil && info.IsDir()
	}
	reads := map[string]bool{}
	for _, c := range aicli.Clients() {
		for _, read := range c.Reads {
			reads[read] = true
		}
	}
	var into func(at string, depth int, on map[string]bool)
	into = func(at string, depth int, on map[string]bool) {
		real, dir := lookAt(at)
		if !dir || depth > 6 || on[real] {
			return
		}
		on[real] = true
		entries, _ := os.ReadDir(real)
		for _, entry := range entries {
			into(filepath.Join(real, entry.Name()), depth+1, on)
		}
		delete(on, real)
	}
	_ = filepath.WalkDir(project, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		if !d.IsDir() {
			return nil
		}
		for read := range reads {
			if at := filepath.Join(path, read); strings.HasSuffix(read, "/") {
				into(at, 0, map[string]bool{})
			} else {
				lookAt(at)
			}
		}
		return nil
	})
	return out
}

// isNamed reports whether at, or a link on the way to it, is one of named.
func isNamed(project, at string, named []string) bool {
	for p := at; isUnder(project, p); p = filepath.Dir(p) {
		dir, err := filepath.EvalSymlinks(filepath.Dir(p))
		if err == nil && slices.Contains(named, filepath.Join(dir, filepath.Base(p))) || slices.Contains(named, p) {
			return true
		}
	}
	return false
}
