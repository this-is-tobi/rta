package pkg

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// madeHost is a machine of the test's own: folders under a temporary one, with macOS's rules
// or Linux's as the test asks.
type madeHost struct {
	pathHost
	t    *testing.T
	root string
}

func newHost(t *testing.T, goos string) *madeHost {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &madeHost{t: t, root: root}
	h.pathHost = pathHost{goos: goos, home: h.at("home"), shell: "zsh", account: "me", uid: os.Geteuid(),
		gobin: h.at("home/go/bin"), etc: h.at("etc"), own: []string{h.at("usr/bin") + "/"},
		nameOf: func(uid int) string { return map[int]string{os.Geteuid(): "somebody"}[uid] }}
	h.folder("etc", 0o755)
	h.mode("", 0o755)
	return h
}

func (h *madeHost) at(name string) string { return filepath.Join(h.root, name) }

// mode sets what the umask of whoever runs the test has no say in.
func (h *madeHost) mode(name string, mode fs.FileMode) {
	h.t.Helper()
	if err := os.Chmod(h.at(name), mode); err != nil {
		h.t.Fatal(err)
	}
}

func (h *madeHost) folder(name string, mode fs.FileMode) string {
	h.t.Helper()
	for i := range name {
		if name[i] == '/' && os.Mkdir(h.at(name[:i]), 0o755) == nil {
			h.mode(name[:i], 0o755)
		}
	}
	if err := os.MkdirAll(h.at(name), 0o755); err != nil {
		h.t.Fatal(err)
	}
	h.mode(name, mode)
	return h.at(name)
}

func (h *madeHost) file(name, body string, mode fs.FileMode) string {
	h.t.Helper()
	h.folder(filepath.Dir(name), 0o755)
	if err := os.WriteFile(h.at(name), []byte(body), 0o600); err != nil {
		h.t.Fatal(err)
	}
	h.mode(name, mode)
	return h.at(name)
}

// program makes files that run in the folder dir.
func (h *madeHost) program(dir string, names ...string) {
	h.t.Helper()
	for _, name := range names {
		h.file(dir+"/"+name, "", 0o755)
	}
}

func (h *madeHost) link(to, name string) {
	h.t.Helper()
	h.folder(filepath.Dir(name), 0o755)
	if err := os.Symlink(to, h.at(name)); err != nil {
		h.t.Fatal(err)
	}
}

// sets puts folders on $PATH: the ones of the machine by their names, an absolute one or one
// that starts with ":" as it is.
func (h *madeHost) sets(dirs ...string) {
	for i, dir := range dirs {
		if as, ok := strings.CutPrefix(dir, ":"); ok {
			dirs[i] = as
		} else {
			dirs[i] = h.at(dir)
		}
	}
	h.path = strings.Join(dirs, ":")
}

// ask runs the capability on the machine.
func (h *madeHost) ask(values map[string]any) (view.View, error) {
	h.t.Helper()
	old := readHost
	h.t.Cleanup(func() { readHost = old })
	readHost = func() pathHost { return h.pathHost }
	c := pathCapability()
	return c.Run(context.Background(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false))
}

func (h *madeHost) page(all bool) map[string]view.View {
	h.t.Helper()
	v, err := h.ask(map[string]any{"all": all})
	if err != nil {
		h.t.Fatal(err)
	}
	out := map[string]view.View{}
	for _, s := range v.(view.Sections).Items {
		out[s.ID] = s.View
	}
	return out
}

// rows is a table as text, the machine's own folder left out.
func (h *madeHost) rows(v view.View) []string {
	h.t.Helper()
	var out []string
	for _, r := range v.(view.Table).Rows {
		var cells []string
		for _, c := range r {
			cells = append(cells, strings.ReplaceAll(c, h.root, ""))
		}
		out = append(out, strings.Join(cells, " | "))
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func verdict(v view.View) string {
	p := v.(view.KeyValue).Pairs[0]
	return p.Value
}

const (
	shims  = "home/.local/share/mise/shims"
	cellar = "opt/homebrew/Cellar"
)

// **The page lists what somebody has twice, and counts what everybody has.** Two managers' go
// is one upgraded for nothing; Homebrew's git in front of macOS's is why it was installed, and
// thirty rows of those would hide the one that matters.
func TestThePageOfAPath(t *testing.T) {
	h := newHost(t, "darwin")
	h.program(shims, "go", "node")
	h.program(cellar+"/go/1.27.5/bin", "go")
	h.program(cellar+"/git/2.55/bin", "git")
	h.link(h.at(cellar+"/go/1.27.5/bin/go"), "opt/homebrew/bin/go")
	h.link(h.at(cellar+"/git/2.55/bin/git"), "opt/homebrew/bin/git")
	h.program("usr/bin", "git", "ssh", "jq", "awk", "go")
	h.program("home/scripts", "ssh")
	h.program("usr/local/bin", "jq")
	h.file("usr/bin/README", "", 0o644)
	h.link(h.at("usr/bin"), "bin")
	h.file("etc/paths", h.at("usr/bin")+"\n", 0o644)
	h.sets(shims, "opt/homebrew/bin", "home/scripts", "usr/bin", "usr/local/bin", "gone", "usr/bin", "bin")

	page := h.page(false)
	same(t, "installed more than once", h.rows(page["twice"]), []string{
		"jq | macOS | /usr/local/bin | warn — the system's runs, not yours | /usr/bin/jq",
		"go | mise | brew, macOS | installed twice | ~/.local/share/mise/shims/go",
		"ssh | ~/scripts | macOS | hides the system's | ~/scripts/ssh",
	})
	same(t, "folders", h.rows(page["folders"]), []string{
		"1 | ~/.local/share/mise/shims | 2 | ok | ",
		"2 | /opt/homebrew/bin | 2 | ok | ",
		"3 | ~/scripts | 1 | ok | ",
		"4 | /usr/bin | 5 | ok | /etc/paths",
		"5 | /usr/local/bin | 1 | ok | ",
		"6 | /gone |  | not there | ",
		"7 | /usr/bin |  | twice | /etc/paths",
		"8 | /bin |  | the same folder as /usr/bin | ",
	})
	var summary []string
	for _, p := range page["summary"].(view.KeyValue).Pairs {
		summary = append(summary, p.Key+": "+p.Value)
	}
	same(t, "summary", summary, []string{
		"status: warn — 1 command you installed never run, the system's come first",
		"folders: 8, 1 not there, 2 there already",
		"commands: 6",
		"more than once: 3, 1 more in front of the system's own",
	})
	if body := page["clean"].(view.Text).Body; !strings.Contains(body, "typeset -U path\npath=($^path(N-/))") {
		t.Errorf("no lines to clean $PATH with in %q", body)
	}

	if got := h.rows(h.page(true)["twice"]); len(got) != 4 || !strings.HasPrefix(got[3], "git | brew | macOS | hides the system's") {
		t.Errorf("with all, git is not listed last:\n%s", strings.Join(got, "\n"))
	}
}

// A row's name is what the action on it hands over, and what is completed is what is there.
func TestTheNameOfARowIsOneToAskFor(t *testing.T) {
	h := newHost(t, "linux")
	h.program("a", "tool", "other tool")
	h.program("b", "tool", "other tool")
	h.sets("a", "b")
	table := h.page(false)["twice"].(view.Table)
	if table.Columns[0].Name != "Name" || len(table.Rows) != 2 {
		t.Fatalf("columns %v, %d rows", table.Columns, len(table.Rows))
	}
	for i := range table.Rows {
		name := table.Value(i, 0)
		v, err := h.ask(map[string]any{"name": name})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(v.(view.Table).Rows); got != 2 {
			t.Errorf("%q: %d copies, want 2", name, got)
		}
	}
	same(t, "completion", suggestCommands(context.Background(), plugin.Request{}), []string{"other tool", "tool"})
}

// **Whoever can put a program in a folder of $PATH runs it as you.** Each of these is a way
// in, or is none and must not be taken for one: a page that warns of every Debian's own
// groups is a page nobody reads the next time.
func TestWhoElseWritesInAFolder(t *testing.T) {
	gid := func(h *madeHost, name string) string {
		info, err := os.Stat(h.at(name))
		if err != nil {
			h.t.Fatal(err)
		}
		return strconv.Itoa(int(info.Sys().(*syscall.Stat_t).Gid))
	}
	accounts := func(h *madeHost, members, primary string) {
		h.file("etc/group", "# groups\nstaff:x:"+gid(h, "f")+":"+members+"\n", 0o644)
		h.file("etc/passwd", "me:x:1:"+gid(h, "f")+"::/:\nroot:x:0:"+gid(h, "f")+"::/:\n"+primary, 0o644)
	}
	for _, c := range []struct {
		name string
		make func(h *madeHost)
		want string
	}{
		{"its own", func(h *madeHost) { h.folder("f", 0o755) }, "ok"},
		{"every account's", func(h *madeHost) { h.folder("f", 0o777) }, "fail — every account can write in /f"},
		{"every account's, sticky", func(h *madeHost) { h.folder("f", 0o777|fs.ModeSticky) }, "fail — every account can write in /f"},
		{"in one of every account's", func(h *madeHost) { h.folder("up/f", 0o755); h.mode("up", 0o777); h.sets("up/f") },
			"fail — every account can write in /up"},
		{"in a sticky one of every account's", func(h *madeHost) {
			h.folder("up/f", 0o755)
			h.mode("up", 0o777|fs.ModeSticky)
			h.sets("up/f")
		}, "ok"},
		{"not there, for anybody to make", func(h *madeHost) { h.folder("up", 0o777|fs.ModeSticky); h.sets("up/f") },
			"fail — not there, every account can write in /up"},
		{"not there", func(h *madeHost) { h.sets("up/f") }, "not there"},
		{"through a link of anybody's", func(h *madeHost) {
			h.folder("f", 0o755)
			h.link(h.at("f"), "up/link")
			h.mode("up", 0o777)
			h.sets("up/link")
		}, "fail — every account can write in /up"},
		{"to a folder of anybody's", func(h *madeHost) { h.folder("f", 0o777); h.link(h.at("f"), "up/link"); h.sets("up/link") },
			"fail — every account can write in /f"},
		{"a group's with others in it", func(h *madeHost) { h.folder("f", 0o775); accounts(h, "me,them", "") },
			"warn — the group staff can write in /f"},
		{"a group's another account is of", func(h *madeHost) {
			h.folder("f", 0o775)
			accounts(h, "", "them:x:2:"+gid(h, "f")+"::/:\n")
		}, "warn — the group staff can write in /f"},
		{"a group's with nobody else in it", func(h *madeHost) { h.folder("f", 0o775); accounts(h, "me,root", "") }, "ok"},
		{"a group's no file has", func(h *madeHost) { h.folder("f", 0o775) }, "warn — the group %gid can write in /f"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t, "linux")
			h.sets("f")
			c.make(h)
			want := c.want
			if strings.Contains(want, "%gid") {
				if gid(h, "f") == "0" {
					t.Skip("the folders of this account are root's group's")
				}
				want = strings.ReplaceAll(want, "%gid", gid(h, "f"))
			}
			page := h.page(false)
			got := strings.ReplaceAll(page["folders"].(view.Table).Rows[0][3], h.root, "")
			if got != want {
				t.Errorf("the folder is %q, want %q", got, want)
			}
			grade, _, bad := strings.Cut(want, " — ")
			if v := verdict(page["summary"]); bad != strings.HasPrefix(v, grade+" — folder 1: ") || !bad && v != "ok" {
				t.Errorf("the page opens with %q for a folder that is %q", v, want)
			}
		})
	}
}

// Another account's folder is that account's to fill, whatever its mode.
func TestAFolderOfAnotherAccount(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root's folders are nobody else's")
	}
	h := newHost(t, "linux")
	h.folder("f", 0o755)
	h.sets("f")
	h.uid++
	if got, want := h.page(false)["folders"].(view.Table).Rows[0][3], "warn — "+h.at("f")+" belongs to the account somebody"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	h.nameOf = func(int) string { return "" }
	if got, want := h.page(false)["folders"].(view.Table).Rows[0][3], fmt.Sprintf(" belongs to the account %d", os.Geteuid()); !strings.HasSuffix(got, want) {
		t.Errorf("got %q, want it to end with %q", got, want)
	}
}

// What cannot be listed can still be run from, so it is said and is not an empty folder.
func TestAFolderThatCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	h := newHost(t, "linux")
	h.program("f", "tool")
	h.mode("f", 0o311)
	t.Cleanup(func() { h.mode("f", 0o755) })
	h.sets("f")
	page := h.page(false)
	if got, want := page["folders"].(view.Table).Rows[0][3], "warn — could not be read — permission denied"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if v := verdict(page["summary"]); v != "warn — folder 1: could not be read — permission denied" {
		t.Errorf("the page opens with %q", v)
	}
}

// On macOS no file says who is in a group, so its number does: accounts are in staff for being
// one, `daemon`, which /var/run belongs to, is the services', and admin's may become root.
func TestTheGroupsOfMacOS(t *testing.T) {
	h := newHost(t, "darwin")
	h.file("etc/group", "wheel:*:0:root\ndaemon:*:1:root\nstaff:*:20:root\nadmin:*:80:root\nteam:*:701:\n", 0o644)
	for gid, want := range map[int]string{0: "", 1: "", 80: "", 20: "the group staff", 701: "the group team", 702: "the group 702"} {
		if got := h.othersIn(gid); got != want {
			t.Errorf("group %d: %q, want %q", gid, got, want)
		}
	}
}

// An entry that is no absolute path is looked for in the folder the shell is in, which is
// whoever's was cloned last.
func TestAnEntryThatIsNoAbsolutePath(t *testing.T) {
	for entry, want := range map[string]string{
		"":                  "fail — an empty entry is the folder you are in, and a program lying there runs",
		".":                 "fail — it is another folder wherever you are, and a program lying there runs",
		"node_modules/.bin": "fail — it is another folder wherever you are, and a program lying there runs",
		"~/bin":             "warn — few shells read ~ here, and the others look for a folder of that name; write $HOME",
	} {
		h := newHost(t, "linux")
		h.program("a", "tool")
		h.sets("a", ":"+entry)
		page := h.page(false)
		row := page["folders"].(view.Table).Rows[1]
		if row[3] != want || row[2] != "" {
			t.Errorf("%q is %q with %q commands, want %q and none", entry, row[3], row[2], want)
		}
		if v := verdict(page["summary"]); !strings.Contains(v, "folder 2: ") {
			t.Errorf("%q: the page opens with %q", entry, v)
		}
	}
}

// A shell goes past what it cannot run, so what lies first is not always what runs.
func TestTheCopiesOfAName(t *testing.T) {
	h := newHost(t, "darwin")
	h.file("a/tool", "", 0o644)
	h.link(h.at("nowhere"), "b/tool")
	h.folder("c/tool", 0o755)
	// A shim is a link to mise, which is not to be removed for the tool.
	h.program(cellar+"/mise/2026.12.1/bin", "mise")
	h.link(h.at(cellar+"/mise/2026.12.1/bin/mise"), shims+"/tool")
	h.program(cellar+"/tool/1.2/bin", "tool")
	h.link(h.at(cellar+"/tool/1.2/bin/tool"), "opt/homebrew/bin/tool")
	h.link(h.at(cellar+"/tool/1.2/bin/tool"), "usr/local/bin/tool")
	h.program("usr/bin", "tool")
	h.sets("a", "b", "c", shims, "opt/homebrew/bin", "usr/local/bin", "opt/homebrew/bin", "usr/bin")

	v, err := h.ask(map[string]any{"name": "tool"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "copies", h.rows(v), []string{
		"/a/tool | skipped — it is not executable | unknown |  | ",
		"/b/tool | skipped — it leads to nothing | unknown |  | ",
		"/c/tool | skipped — it is no file | unknown |  | ",
		"~/.local/share/mise/shims/tool | runs where mise has a version active, the next one elsewhere | mise |  | ",
		"/opt/homebrew/bin/tool | hidden | brew | /opt/homebrew/Cellar/tool/1.2/bin/tool | brew uninstall tool",
		"/usr/bin/tool | hidden | macOS |  | ",
	})

	h.sets("a", "opt/homebrew/bin", "usr/bin")
	if v, err = h.ask(map[string]any{"name": "tool"}); err != nil {
		t.Fatal(err)
	}
	if got := h.rows(v)[1]; !strings.HasPrefix(got, "/opt/homebrew/bin/tool | runs |") {
		t.Errorf("the first that can be run does not: %q", got)
	}
}

func TestANameThatIsNoCommand(t *testing.T) {
	h := newHost(t, "linux")
	h.program("a", "tool")
	h.sets("a")
	for name, code := range map[string]string{"nothing": "pkg.path.notfound", "../a/tool": "pkg.path.name", "/bin/sh": "pkg.path.name"} {
		_, err := h.ask(map[string]any{"name": name})
		if e := view.AsError(err, "test"); err == nil || e.Code != code || e.Input != "name" {
			t.Errorf("%q: %v, want %s about the name", name, err, code)
		}
	}
}

func TestWhatPutAProgramThere(t *testing.T) {
	mac := pathHost{goos: "darwin", home: "/Users/me", gobin: "/Users/me/go/bin", own: systemFolders}
	linux := pathHost{goos: "linux", home: "/home/me", gobin: "/home/me/go/bin", own: systemFolders}
	for _, c := range []struct {
		host               pathHost
		path, target, want string
	}{
		// mise's shims lead to mise, wherever that was installed.
		{mac, "/Users/me/.local/share/mise/shims/jq", "/opt/homebrew/Cellar/mise/2026.12.1/bin/mise", "mise"},
		{mac, "/Users/me/.local/share/mise/installs/node/26/bin/nr", "/Users/me/.local/share/mise/installs/node/26/lib/node_modules/@antfu/ni/bin/nr.mjs", "mise"},
		{mac, "/opt/homebrew/bin/git", "/opt/homebrew/Cellar/git/2.55/bin/git", "brew"},
		{mac, "/opt/homebrew/bin/codium", "/opt/homebrew/Caskroom/vscodium/1.108/codium", "brew"},
		{mac, "/opt/homebrew/bin/nr", "/opt/homebrew/lib/node_modules/@antfu/ni/bin/nr.mjs", "npm"},
		{mac, "/Users/me/.local/bin/black", "/Users/me/.local/pipx/venvs/black/bin/black", "pipx"},
		{mac, "/Users/me/.local/bin/ruff", "/Users/me/.local/share/uv/tools/ruff/bin/ruff", "uv"},
		{mac, "/Users/me/.bun/bin/bunx", "/Users/me/.bun/bin/bun", "bun"},
		{mac, "/Users/me/.cargo/bin/rg", "/Users/me/.cargo/bin/rg", "cargo"},
		{mac, "/Users/me/go/bin/dlv", "/Users/me/go/bin/dlv", "go"},
		{mac, "/usr/local/bin/docker", "/Applications/Docker.app/Contents/Resources/bin/docker", "Docker"},
		{mac, "/usr/bin/git", "/usr/bin/git", "macOS"},
		{mac, "/usr/local/bin/mine", "/usr/local/bin/mine", ""},
		{linux, "/bin/ls", "/usr/bin/ls", "the system"},
		{linux, "/usr/local/bin/mine", "/usr/local/bin/mine", ""},
		{linux, "/snap/bin/hugo", "/usr/bin/snap", "snap"},
		{linux, "/home/me/.nix-profile/bin/jq", "/nix/store/x-jq/bin/jq", "nix"},
	} {
		if got := c.host.from(c.path, c.target); got != c.want {
			t.Errorf("%s: %q, want %q", c.path, got, c.want)
		}
	}
}

// The command is one to paste, so it is given only where the folder names the package and the
// line needs no quoting, and never for a package that something else brought.
func TestTheCommandThatRemovesACopy(t *testing.T) {
	const node = "/Users/me/.local/share/mise/installs/node/26"
	for target, want := range map[string]string{
		"/opt/homebrew/Cellar/go@1.26/1.26.4/bin/go":                                      "brew uninstall go@1.26",
		"/opt/homebrew/Caskroom/vscodium/1.108/codium":                                    "brew uninstall --cask vscodium",
		"/Users/me/.local/pipx/venvs/black/bin/black":                                     "pipx uninstall black",
		"/Users/me/.local/share/uv/tools/ruff/bin/ruff":                                   "uv tool uninstall ruff",
		"/Users/me/.krew/store/neat/v2.0.4/kubectl-neat":                                  "kubectl krew uninstall neat",
		"/Users/me/.bun/install/global/node_modules/@antfu/ni/bin/nr.mjs":                 "bun remove --global @antfu/ni",
		"/opt/homebrew/lib/node_modules/@antfu/ni/bin/nr.mjs":                             "npm uninstall --global --prefix /opt/homebrew @antfu/ni",
		node + "/lib/node_modules/prettier/bin/prettier.cjs":                              "npm uninstall --global --prefix " + node + " prettier",
		node + "/lib/node_modules/npm/bin/npm-cli.js":                                     "",
		node + "/lib/node_modules/corepack/dist/corepack.js":                              "",
		"/Users/me/.local/share/mise/installs/npm-prettier/3/lib/node_modules/prettier/x": "",
		"/Users/me/my tools/lib/node_modules/prettier/bin/prettier.cjs":                   "",
		"/tmp/$(id)/lib/node_modules/prettier/bin/prettier.cjs":                           "",
		"/opt/homebrew/Cellar/;id/1/bin/x":                                                "",
		"/opt/homebrew/Cellar/--force/1/bin/x":                                            "",
		"/Users/me/go/bin/dlv":                                                            "",
		node + "/bin/node":                                                                "",
	} {
		if got := removal(pathCopy{target: target}); got != want {
			t.Errorf("%s: %q, want %q", target, got, want)
		}
	}
}

// The two lines are zsh's, and drop nothing of a folder that is there under two names.
func TestWhatCleansAPath(t *testing.T) {
	for _, c := range []struct {
		shell string
		dirs  []string
		want  bool
	}{
		{"zsh", []string{"a", "gone"}, true},
		{"zsh", []string{"a", "a"}, true},
		{"zsh", []string{"a", "link"}, false},
		{"zsh", []string{"a"}, false},
		{"bash", []string{"a", "gone"}, false},
	} {
		h := newHost(t, "linux")
		h.shell = c.shell
		h.program("a", "tool")
		h.link(h.at("a"), "link")
		h.sets(slices.Clone(c.dirs)...)
		if _, got := h.page(false)["clean"]; got != c.want {
			t.Errorf("%s, %v: lines given is %v, want %v", c.shell, c.dirs, got, c.want)
		}
	}
}

// macOS adds folders to $PATH from files of its own, which is why somebody who looks for them
// in theirs finds nothing.
func TestWhatTheSystemPutsOnThePath(t *testing.T) {
	h := newHost(t, "darwin")
	h.file("etc/paths", "/usr/local/bin\n/usr/bin\n", 0o644)
	h.file("etc/paths.d/10-tool", "/opt/tool/bin\n\n/usr/bin\n", 0o644)
	got := h.setBySystem()
	want := map[string]string{"/usr/local/bin": h.at("etc/paths"), "/usr/bin": h.at("etc/paths"), "/opt/tool/bin": h.at("etc/paths.d/10-tool")}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	h.goos = "linux"
	if got := h.setBySystem(); len(got) != 0 {
		t.Errorf("Linux has no such files, got %v", got)
	}
}
