package pkg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ---- pkg.path ----
//
// The other half of having many managers: each puts a folder on $PATH, the first
// folder that holds a name wins, and nothing says that a second copy is there. The
// one upgraded is then not the one that runs, and `which -a` answers for a name at a
// time, for whoever suspects that name already.
//
// **Nothing on $PATH is started.** Which manager put a program there is read off
// where it lies, which names it for all but a handful of two thousand. Asked its
// version, `go` answers for the toolchain the folder it is asked in wants, a shim for
// the tool active there, and two thousand programs would run for a read.
//
// **It says what to change and changes nothing.** A program cannot set the variable
// of the shell that started it, and the files that set it are the person's, written
// by hand and by half a dozen installers. rta editing one of them would be one more.

func pathCapability() plugin.Capability {
	c := host(plugin.Capability{
		ID:         "pkg.path",
		Title:      "PATH",
		Summary:    "Which program runs for a name, which copies of it are hidden, and what is wrong with the folders of $PATH",
		Keywords:   []string{"which", "where"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "With a name, every copy of that command in the order a shell looks for it: the one that " +
			"runs, the ones it hides, a file that is skipped because it cannot be executed, where each comes " +
			"from and, for some managers, the command that removes it.\n\n" +
			"Without one, the commands that are installed more than once, then every folder of $PATH in " +
			"order with what is wrong with it: one that is no absolute path, which runs whatever is in the " +
			"folder you are in; one that another account can put a program in; one that is there twice or " +
			"not at all. A manager's copy in front of the system's own is what most people install it for, " +
			"and is counted and not listed; `all` lists it too.\n\n" +
			"This is the $PATH rta was started with, and a program started from an editor or by the system " +
			"can have another one than your terminal. A shell looks at its aliases and functions before " +
			"$PATH, and rta sees neither. Nothing on $PATH is started for this and nothing is changed: a " +
			"program cannot set the $PATH of the shell that started it, so for zsh the answer ends with the " +
			"lines to put in ~/.zshrc.",
		Inputs: []plugin.Field{
			{Name: "name", Type: plugin.String, Positional: true, Suggest: suggestCommands,
				Help: "only this command, with every copy of it"},
			{Name: "all", Type: plugin.Bool, Help: "list the commands that only hide the system's own as well"},
		},
		Actions: []plugin.Action{
			{Key: "enter", Label: "copies", Target: "pkg.path", Source: plugin.ActionRow, Section: "twice", Bare: true},
		},
		Toggles: []plugin.Toggle{{Key: "A", Label: "all", Input: "all"}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			m := readHost()
			if name := req.String("name"); name != "" {
				return m.copiesOf(name)
			}
			return m.pathPage(req.Bool("all")), nil
		},
	})
	// The answer is of the environment of this process, and a kept one is of another's.
	c.Keep = false
	c.Refresh = 5 * time.Minute
	return c
}

func suggestCommands(context.Context, plugin.Request) []string {
	var names []string
	for _, f := range readHost().folders() {
		names = append(names, f.commands...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// pathHost is what the answer is read from, and all of it: a test makes one of its own.
type pathHost struct {
	goos, home, path, shell, gobin string
	// account is this account's name, uid its number, and nameOf the name of another.
	account string
	uid     int
	nameOf  func(uid int) string
	// etc is where the groups are, and macOS's list of folders for $PATH.
	etc string
	// own is where the system keeps its programs.
	own []string
}

// readHost is a seam: what $PATH holds is the machine's a test runs on.
var readHost = thisMachine

func thisMachine() pathHost {
	m := pathHost{goos: runtime.GOOS, path: os.Getenv("PATH"), shell: filepath.Base(os.Getenv("SHELL")),
		uid: os.Geteuid(), nameOf: accountName, etc: "/etc", own: systemFolders}
	m.home, _ = os.UserHomeDir() //nolint:errcheck // with no home, no folder is taken for one in it
	m.account = accountName(m.uid)
	switch gopath, _, _ := strings.Cut(os.Getenv("GOPATH"), string(filepath.ListSeparator)); {
	case os.Getenv("GOBIN") != "":
		m.gobin = os.Getenv("GOBIN")
	case gopath != "":
		m.gobin = filepath.Join(gopath, "bin")
	case m.home != "":
		m.gobin = filepath.Join(m.home, "go", "bin")
	}
	return m
}

func accountName(uid int) string {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return ""
	}
	return u.Username
}

// pathFolder is one entry of $PATH.
type pathFolder struct {
	// dir is the entry as it is written, "" for an empty one.
	dir      string
	commands []string
	// setIn is the system's own file that puts it there, on macOS.
	setIn string
	// gone is an entry nothing is at, again one that is on $PATH before, written the same,
	// and same one that leads to a folder that is.
	gone, again, same bool
	// note is what there is to know about it, and risk what there is to do something about,
	// as bad as grade.
	note, risk string
	grade      view.Grade
}

func (f pathFolder) status() view.Cell {
	switch {
	case f.risk != "":
		return view.Status(string(f.grade)+" — "+joined(f.note, f.risk), f.grade)
	case f.note != "":
		return view.Status(f.note, view.GradeInfo)
	}
	return view.Status("ok", view.GradeOK)
}

// folders is $PATH in its order. The commands of a folder that is there already are
// that one's, so that no copy is hidden by itself.
func (m pathHost) folders() []pathFolder {
	dirs := filepath.SplitList(m.path)
	out := make([]pathFolder, 0, len(dirs))
	first := map[string]string{}
	setIn := m.setBySystem()
	for _, dir := range dirs {
		f := pathFolder{dir: dir, setIn: setIn[dir]}
		f.risk, f.grade = m.othersWrite(dir)
		target, err := filepath.EvalSymlinks(dir)
		earlier, known := first[target]
		switch {
		case plugin.ExpandHome(dir) != dir:
			f.grade, f.risk = view.GradeWarn, "few shells read ~ here, and the others look for a folder of that name; write $HOME"
		case dir == "":
			f.grade, f.risk = view.GradeFail, "an empty entry is the folder you are in, and a program lying there runs"
		case !filepath.IsAbs(dir):
			f.grade, f.risk = view.GradeFail, "it is another folder wherever you are, and a program lying there runs"
		case errors.Is(err, fs.ErrNotExist):
			f.gone, f.note = true, "not there"
		case err != nil:
			f.grade, f.risk = view.GradeWarn, view.CouldNotRead(reason(err))
		case known && earlier == dir:
			f.again, f.note, f.risk = true, "twice", ""
		case known:
			f.same, f.note, f.risk = true, "the same folder as "+plugin.ListedName(earlier), ""
		default:
			first[target] = dir
			entries, err := os.ReadDir(dir)
			if err != nil && f.risk == "" {
				f.grade, f.risk = view.GradeWarn, view.CouldNotRead(reason(err))
			}
			for _, e := range entries {
				if skipped(filepath.Join(dir, e.Name())) == "" {
					f.commands = append(f.commands, e.Name())
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// reason is err without the path in front, which the row has.
func reason(err error) string {
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// skipped is why a shell that looks for a program goes past the file at path, "" where it runs it.
func skipped(path string) string {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "it leads to nothing"
	case err != nil:
		return reason(err)
	case !info.Mode().IsRegular():
		return "it is no file"
	case info.Mode()&0o111 == 0 || unix.Access(path, unix.X_OK) != nil:
		return "it is not executable"
	}
	return ""
}

// othersWrite says who, beside this account and root, can put a program in the folder
// dir, or another folder in its place, and how bad that is.
//
// Its folders are walked up to the root, and those of the one it leads to, as for a trust
// anchor (paths.CheckTrustAnchor): whoever writes one of them can put another folder where
// dir was. Two answers are not the ones given there. A sticky folder lets nobody rename
// what is not theirs, and everybody add a program: it is safe above dir, and not as dir,
// nor as the nearest folder there is where dir is not. And a group is others only where
// others are in it: a Linux account's own group is itself, and macOS's `admin`, which
// Homebrew gives its folders to, can become root already.
func (m pathHost) othersWrite(dir string) (why string, grade view.Grade) {
	if !filepath.IsAbs(dir) {
		return "", ""
	}
	dir = filepath.Clean(dir)
	target, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return m.othersWriteFrom(dir, true)
	}
	if why, grade = m.othersWriteFrom(target, true); why == "" && target != dir {
		why, grade = m.othersWriteFrom(filepath.Dir(dir), false)
	}
	return why, grade
}

// othersWriteFrom is othersWrite of the folder dir and the ones above it, nearest being
// whether a program is looked for in the first of them that there is.
func (m pathHost) othersWriteFrom(dir string, nearest bool) (why string, grade view.Grade) {
	for at, below := dir, ""; at != below; at, below = filepath.Dir(at), at {
		info, err := os.Stat(at)
		if err != nil {
			continue
		}
		if why, grade = m.othersWriteIn(at, info, nearest); why != "" {
			return why, grade
		}
		nearest = false
	}
	return "", ""
}

// othersWriteIn is othersWrite of the folder dir alone, nearest being whether a program is
// looked for in it, and not in a folder further down.
func (m pathHost) othersWriteIn(dir string, info fs.FileInfo, nearest bool) (why string, grade view.Grade) {
	mode, name := info.Mode(), plugin.ListedName(dir)
	st, ok := info.Sys().(*syscall.Stat_t)
	// Where the kernel refuses everybody, the bits are not what decides: a filesystem mounted
	// read-only, and, answered as "not permitted" where a bit is "denied", an immutable folder
	// or one of those macOS keeps from root itself, one of which is written 0777.
	if err := unix.Access(dir, unix.W_OK); !ok || errors.Is(err, unix.EROFS) || errors.Is(err, unix.EPERM) {
		return "", ""
	}
	open := nearest || mode&fs.ModeSticky == 0
	switch {
	case open && mode.Perm()&0o002 != 0:
		return "every account can write in " + name, view.GradeFail
	case int(st.Uid) != m.uid && st.Uid != 0:
		return name + " belongs to " + m.userNamed(int(st.Uid)), view.GradeWarn
	case open && mode.Perm()&0o020 != 0:
		if group := m.othersIn(int(st.Gid)); group != "" {
			return group + " can write in " + name, view.GradeWarn
		}
	}
	return "", ""
}

// accountLines is a file of accounts or groups, a line a slice of its fields.
func (m pathHost) accountLines(file string) [][]string {
	raw, err := os.ReadFile(filepath.Join(m.etc, file))
	if err != nil {
		return nil
	}
	var out [][]string
	for line := range strings.Lines(string(raw)) {
		if f := strings.Split(strings.TrimSpace(line), ":"); len(f) >= 4 && !strings.HasPrefix(line, "#") {
			out = append(out, f)
		}
	}
	return out
}

func (m pathHost) userNamed(uid int) string {
	if name := m.nameOf(uid); name != "" {
		return "the account " + plugin.ListedName(name)
	}
	return fmt.Sprintf("the account %d", uid)
}

// peopleOfMac are the groups below 500 that accounts are in on macOS for being one:
// everyone, staff, authedusers, localaccounts and netaccounts. The others down there are its
// services', like the daemon that /var/run belongs to, and admin's may become root.
var peopleOfMac = []int{12, 20, 50, 61, 62}

// othersIn names the group gid where an account other than this one and root is in it, or
// where that cannot be told: a group a directory service has is in no file.
func (m pathHost) othersIn(gid int) string {
	id := strconv.Itoa(gid)
	groups := m.accountLines("group")
	at := slices.IndexFunc(groups, func(g []string) bool { return g[2] == id })
	name := "the group " + id
	if at >= 0 {
		name = "the group " + plugin.ListedName(groups[at][0])
	}
	if m.goos == "darwin" {
		// Who is in one is in no file here.
		if gid < 500 && !slices.Contains(peopleOfMac, gid) {
			return ""
		}
		return name
	}
	other := func(name string) bool { return name != "" && name != m.account && name != "root" }
	switch {
	case gid == 0:
		return ""
	case at < 0,
		slices.ContainsFunc(strings.Split(groups[at][3], ","), other),
		slices.ContainsFunc(m.accountLines("passwd"), func(u []string) bool { return u[3] == id && other(u[0]) }):
		return name
	}
	return ""
}

// setBySystem is the file that puts each folder on $PATH, for the ones macOS adds itself:
// a login shell is given what /etc/paths and the files of /etc/paths.d list, and somebody
// who looks for one of those in their own files finds nothing.
func (m pathHost) setBySystem() map[string]string {
	if m.goos != "darwin" {
		return nil
	}
	out := map[string]string{}
	more, _ := filepath.Glob(filepath.Join(m.etc, "paths.d", "*")) //nolint:errcheck // the pattern is a good one
	for _, file := range append([]string{filepath.Join(m.etc, "paths")}, more...) {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(raw)) {
			if dir := strings.TrimSpace(line); dir != "" && out[dir] == "" {
				out[dir] = file
			}
		}
	}
	return out
}

// system is what the operating system's own programs are said to come from.
func (m pathHost) system() string {
	if m.goos == "darwin" {
		return "macOS"
	}
	return "the system"
}

// shimsOfMise is where mise keeps a link to itself for each command of its tools.
const shimsOfMise = "/mise/shims/"

// marks are the parts of a path that say which manager keeps a program there, read in this
// order: a tool of mise's own node lies in a node_modules as well, and mise's shims lead to
// wherever mise itself was installed.
var marks = []struct{ in, by string }{
	{shimsOfMise, "mise"},
	{"/mise/installs/", "mise"},
	{"/Cellar/", "brew"},
	{"/Caskroom/", "brew"},
	{"/pipx/venvs/", "pipx"},
	{"/uv/tools/", "uv"},
	{"/lib/node_modules/", "npm"},
	{"/.bun/", "bun"},
	{"/.cargo/bin/", "cargo"},
	{"/.rustup/", "rustup"},
	{"/.krew/", "krew"},
	{"/.asdf/", "asdf"},
	{"/nix/store/", "nix"},
	{"/snap/", "snap"},
	{"/gems/", "gem"},
}

var systemFolders = []string{"/usr/bin/", "/bin/", "/usr/sbin/", "/sbin/", "/usr/lib/", "/usr/libexec/", "/usr/games/",
	"/System/", "/Library/Apple/"}

// from is what put the program at path there, target being the file it leads to, or "" where
// neither says.
func (m pathHost) from(path, target string) string {
	for _, mark := range marks {
		if strings.Contains(path, mark.in) || strings.Contains(target, mark.in) {
			return mark.by
		}
	}
	if m.gobin != "" && filepath.Dir(path) == filepath.Clean(m.gobin) {
		return "go"
	}
	if slices.ContainsFunc(m.own, func(dir string) bool { return strings.HasPrefix(path, dir) || strings.HasPrefix(target, dir) }) {
		return m.system()
	}
	if inside, ok := strings.CutPrefix(target, "/Applications/"); ok {
		app, _, _ := strings.Cut(inside, "/")
		return strings.TrimSuffix(app, ".app")
	}
	return ""
}

// pathCopy is one program a name stands for.
type pathCopy struct {
	path string
	// target is the file it leads to, itself where it is no link.
	target string
	from   string
	// skipped is why a shell goes past it.
	skipped string
}

// copies is what name stands for in dirs, first found first, each program once: a folder
// that links to the program in another holds no copy of it.
func (m pathHost) copies(name string, dirs []string) []pathCopy {
	var out []pathCopy
	for _, dir := range dirs {
		c := pathCopy{path: filepath.Join(dir, name)}
		if _, err := os.Lstat(c.path); err != nil {
			continue
		}
		c.skipped = skipped(c.path)
		var err error
		if c.target, err = filepath.EvalSymlinks(c.path); err != nil {
			c.target = c.path
		}
		// A shim leads to its manager and not to the tool, whichever one that is.
		if strings.Contains(c.path, shimsOfMise) {
			c.target = c.path
		}
		if slices.ContainsFunc(out, func(o pathCopy) bool { return o.target == c.target }) {
			continue
		}
		c.from = m.from(c.path, c.target)
		out = append(out, c)
	}
	return out
}

// standing is how the copies of a command stand to each other, the ones to look at first.
type standing int

const (
	// systemFirst is the system's own in front of one somebody installed, which never runs.
	systemFirst standing = iota
	// installedTwice is two managers' copies, one of them upgraded for nothing.
	installedTwice
	// strangerFirst is a program no manager is known to keep in front of the system's own.
	strangerFirst
	// overSystem is one manager's in front of the system's own, which is why people install
	// one, and no more to be listed than the one copy of anything else.
	overSystem
	// single is one program, or several of one manager's.
	single
)

func (s standing) status() view.Cell {
	switch s {
	case systemFirst:
		return view.Status("warn — the system's runs, not yours", view.GradeWarn)
	case installedTwice:
		return view.Status("installed twice", view.GradeInfo)
	}
	return view.Status("hides the system's", view.GradeInfo)
}

func (m pathHost) stand(copies []pathCopy) standing {
	var from []string
	for _, c := range copies {
		by := c.from
		if by == "" {
			// Two folders no manager is known to keep are two people's work, or one's at two times.
			by = filepath.Dir(c.path)
		}
		if !slices.Contains(from, by) {
			from = append(from, by)
		}
	}
	system := slices.Index(from, m.system())
	switch {
	case len(from) < 2:
		return single
	case system == 0:
		return systemFirst
	case system < 0 || len(from) > 2:
		return installedTwice
	case copies[0].from == "":
		return strangerFirst
	}
	return overSystem
}

// pathPage is the answer without a name.
func (m pathHost) pathPage(all bool) view.View {
	folders := m.folders()
	in := map[string][]string{}
	var gone, again, same int
	var verdict view.Verdict
	table := view.Table{Empty: "$PATH is empty", Columns: []view.Column{
		{Name: "#", Kind: view.KindNumber}, {Name: "Folder", Kind: view.KindName, Role: view.RoleTitle},
		{Name: "Commands", Kind: view.KindNumber}, {Name: "Status", Kind: view.KindStatus}, {Name: "Set In", Priority: 1},
	}}
	for i, f := range folders {
		for _, c := range f.commands {
			in[c] = append(in[c], f.dir)
		}
		commands := view.Count(len(f.commands))
		switch {
		case f.gone:
			gone++
		case f.again:
			again++
		case f.same:
			same++
		}
		if f.gone || f.again || f.same || !filepath.IsAbs(f.dir) {
			commands = view.Plain("")
		}
		if f.risk != "" {
			why := "folder " + strconv.Itoa(i+1) + ": " + f.risk
			if f.grade == view.GradeFail {
				verdict.Fail(why)
			} else {
				verdict.Warn(why)
			}
		}
		table.Add(view.Count(i+1), m.named(f.dir), commands, f.status(), view.Plain(f.setIn))
	}
	table.Total = len(table.Rows)

	found, usual, yours := m.twiceTable(in, all)
	if yours > 0 {
		verdict.Warn(format.CountOf(yours, "command") + " you installed never run, the system's come first")
	}

	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "summary", View: view.KeyValue{Pairs: []view.Pair{verdict.Line(),
			{Key: "folders", Value: joined(strconv.Itoa(len(folders)), counted(gone, "not there"), counted(again+same, "there already"))},
			{Key: "commands", Value: strconv.Itoa(len(in))},
			{Key: "more than once", Value: joined(strconv.Itoa(found.Total), counted(usual, "more in front of the system's own"))},
		}}},
		{ID: "twice", Title: "more than once", View: found},
		{ID: "folders", Title: "folders", View: table},
	}}
	if clean := m.cleaned(gone + again); clean != "" {
		page.Items = append(page.Items, view.Section{ID: "clean", Title: "clean", View: view.Text{Body: clean}})
	}
	return page
}

func counted(n int, what string) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n) + " " + what
}

func joined(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), ", ")
}

// twiceTable lists the commands that stand for several programs, in holding the folders of
// each. usual is how many were left out as such, and yours how many of somebody's own are
// hidden by the system's.
func (m pathHost) twiceTable(in map[string][]string, all bool) (t view.Table, usual, yours int) {
	t = view.Table{Empty: "every command is one program", Columns: []view.Column{
		{Name: "Name", Kind: view.KindName, Role: view.RoleTitle}, {Name: "Runs"}, {Name: "Hides"},
		{Name: "Status", Kind: view.KindStatus}, {Name: "Path", Kind: view.KindName, Priority: 1},
	}}
	type row struct {
		name     string
		copies   []pathCopy
		standing standing
	}
	var rows []row
	for name, dirs := range in {
		if len(dirs) < 2 {
			continue
		}
		copies := m.copies(name, dirs)
		s := m.stand(copies)
		switch {
		case s == single:
			continue
		case s == overSystem && !all:
			usual++
			continue
		case s == systemFirst:
			yours++
		}
		rows = append(rows, row{name, copies, s})
	}
	inorder.By(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(a.standing, b.standing), cmp.Compare(a.name, b.name))
	})
	for _, r := range rows {
		var hides []string
		for _, c := range r.copies[1:] {
			if by := m.said(c); by != m.said(r.copies[0]) && !slices.Contains(hides, by) {
				hides = append(hides, by)
			}
		}
		t.Add(view.Name(r.name), view.Plain(m.said(r.copies[0])), view.Plain(strings.Join(hides, ", ")), r.standing.status(),
			m.named(r.copies[0].path))
	}
	t.Total = len(t.Rows)
	return t, usual, yours
}

// said is what c comes from in a list: its manager, or the folder it is in.
func (m pathHost) said(c pathCopy) string {
	if c.from != "" {
		return plugin.ListedName(c.from)
	}
	return plugin.ListedName(m.short(filepath.Dir(c.path)))
}

// named is path as a list says it, with ~ for the home folder, valued as the whole of it.
func (m pathHost) named(path string) view.Cell {
	c := view.Name(path)
	c.Text = plugin.ListedName(m.short(path))
	return c
}

func (m pathHost) short(path string) string {
	if rest, ok := strings.CutPrefix(path, m.home+"/"); ok && m.home != "" {
		return "~/" + rest
	}
	return path
}

// copiesOf is the answer for one name.
func (m pathHost) copiesOf(name string) (view.View, error) {
	if strings.ContainsAny(name, "/\x00") {
		return nil, view.Errorf("pkg.path.name", "%q is a path, and a command is looked for by its name", name).
			WithHint("give the name alone, " + strconv.Quote(filepath.Base(name))).WithInput("name")
	}
	var dirs []string
	for _, f := range m.folders() {
		if filepath.IsAbs(f.dir) && !f.again && !f.same {
			dirs = append(dirs, f.dir)
		}
	}
	copies := m.copies(name, dirs)
	if len(copies) == 0 {
		return nil, view.Errorf("pkg.path.notfound", "no folder of $PATH holds %q", name).
			WithHint("`rta pkg path` lists the folders; an alias or a function of your shell is on none of them").WithInput("name")
	}
	t := view.Table{Columns: []view.Column{
		{Name: "Path", Kind: view.KindName, Role: view.RoleTitle}, {Name: "Status", Kind: view.KindStatus}, {Name: "From"},
		{Name: "Leads To", Kind: view.KindName, Priority: 1}, {Name: "Remove With"},
	}}
	runs := false
	for _, c := range copies {
		status := view.Status("hidden", view.GradeInfo)
		switch {
		case c.skipped != "":
			status = view.Status("skipped — "+c.skipped, view.GradeWarn)
		case !runs && strings.Contains(c.path, shimsOfMise):
			// The one shim that goes on to the next: with no version active in the folder it
			// is started in, mise runs the first other one on $PATH.
			status, runs = view.Status("runs where mise has a version active, the next one elsewhere", view.GradeOK), true
		case !runs:
			status, runs = view.Status("runs", view.GradeOK), true
		}
		from, leads := view.Plain("unknown"), view.Plain("")
		if c.from != "" {
			from = view.Plain(plugin.ListedName(c.from))
		}
		if c.target != c.path {
			leads = m.named(c.target)
		}
		t.Add(m.named(c.path), status, from, leads, view.Plain(removal(c)))
	}
	t.Total = len(t.Rows)
	return t, nil
}

// packageIn is what follows a manager's folder in a path: the formula of a Cellar, the package
// of a node_modules with the scope in front of its name.
var packageIn = regexp.MustCompile(`^(@[a-z0-9._-]+/)?[A-Za-z0-9][A-Za-z0-9@._+-]*`)

// plainPath is a path a shell reads as it is written.
var plainPath = regexp.MustCompile(`^/[A-Za-z0-9/@._+-]*$`)

// removal is the command that takes a copy away, for the managers whose folders name the
// package, and "" for the others. mise is not among them: what it has installed is what a
// file of the person's asks for, and it comes back until that is changed.
func removal(c pathCopy) string {
	const modules = "/lib/node_modules/"
	for _, r := range []struct{ after, command string }{
		{"/Cellar/", "brew uninstall "}, {"/Caskroom/", "brew uninstall --cask "},
		{"/pipx/venvs/", "pipx uninstall "}, {"/uv/tools/", "uv tool uninstall "},
		{"/.krew/store/", "kubectl krew uninstall "}, {"/.bun/install/global/node_modules/", "bun remove --global "},
		{modules, "npm uninstall --global "},
	} {
		before, rest, ok := strings.Cut(c.target, r.after)
		name := packageIn.FindString(rest)
		if !ok || name == "" {
			continue
		}
		if r.after == modules {
			// Each node has packages of its own, npm among them, which goes with its node.
			if name == "npm" || name == "corepack" || !plainPath.MatchString(before) {
				return ""
			}
			// And mise keeps a tool it installs through npm in a folder like that, for itself.
			if strings.Contains(before, "/mise/") && !strings.Contains(before, "/mise/installs/node/") {
				return ""
			}
			return r.command + "--prefix " + before + " " + name
		}
		return r.command + name
	}
	return ""
}

// cleaned is what to put in the shell's own file for n entries that do nothing to go, or ""
// where none does or the shell has no short way of saying it.
func (m pathHost) cleaned(n int) string {
	if n == 0 || m.shell != "zsh" {
		return ""
	}
	return "At the end of ~/.zshrc, these two lines drop the folders that are not there and the ones that are there already:\n\n" +
		"typeset -U path\npath=($^path(N-/))\n"
}
