package fs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ---- fs.access ----
//
// "Permission denied" names the file, and what denied it is as often a folder five levels
// above it: one the account may not enter. `ls -l` of the file shows nothing wrong,
// `namei -l` shows every mode and leaves it to the reader to say which of the three classes
// counts for the account, and neither says a word of an access list.
//
// So the way to the file is walked as the kernel walks it, links and all, and at each step
// the one rule that counts for the account is applied and named. It is worked out from what
// is written there and nothing is tried: becoming the account to see takes root, and an open
// that is tried is an open that happened.
//
// For the account rta runs as there is a better witness, and it is asked as well: access(2),
// which knows of what no mode shows, a folder macOS keeps from everybody or a Linux
// capability. Where the two differ the kernel is right, and the answer says that they do.

// right is one thing an account does with a file or a folder, as the bit of a mode.
type right uint32

const (
	mayRun   right = 1
	mayWrite right = 2
	mayRead  right = 4
)

// account is who is asked about.
type account struct {
	name string
	uid  int
	gids []int
	// groups are the names of gids, which is what a macOS access list goes by.
	groups []string
	// self is whether rta runs as it.
	self bool
	// unknown is a number no account here has, whose groups nobody can tell.
	unknown bool
}

// step is one thing on the way to a file: a folder, a link, and the file at the end.
type step struct {
	path         string
	mode         fs.FileMode
	uid, gid     int
	owner, group string
	// leadsTo is what a link says, "" for anything else.
	leadsTo string
	// list is its access list, nil for none.
	list accessList
	// kept is why nobody writes it, root included, "" where that is not so.
	kept string
}

// accessList is what a system has beside the three classes of a mode. decided is false where
// it has nothing to say about the account, and the mode decides.
type accessList interface {
	decide(who account, s step, want right) (decided, ok bool, why string)
}

// may is whether who has the right on s itself, and why. The classes are not added up: the
// first that who is in is the only one that counts, so an owner can be refused what
// everybody else is given.
func (s step) may(who account, want right) (ok bool, why string) {
	if who.uid == 0 {
		if want == mayRun && !s.mode.IsDir() && s.mode.Perm()&0o111 == 0 {
			return false, "nobody may, root included"
		}
		return true, "root may"
	}
	if s.list != nil {
		if decided, ok, why := s.list.decide(who, s, want); decided {
			return ok, why
		}
	}
	bits := s.mode.Perm()
	switch {
	case who.uid == s.uid:
		if ok = right(bits>>6)&want != 0; ok {
			return ok, "as its owner"
		}
		return ok, "its owner may not, and nothing else counts for the owner"
	case slices.Contains(who.gids, s.gid):
		if ok = right(bits>>3)&want != 0; ok {
			return ok, "as one of the group " + s.group
		}
		return ok, "the group " + s.group + " may not, and what others may does not count for one of it"
	}
	if ok = right(bits)&want != 0; ok {
		return ok, "as every account"
	}
	return ok, "it is not the owner nor one of the group " + s.group + ", and others may not"
}

// looker is what the answer is read with, so that a test has a filesystem and accounts of its
// own.
type looker struct {
	// root is in front of every path that is read, and of none that is shown.
	root string
	// self is the account rta runs as.
	self account
	// owner and group are the names of numbers.
	owner, group func(id int) string
	// lists fills in the access lists of steps.
	lists func(ctx context.Context, root string, steps []step) error
	// tries asks the kernel for the account rta runs as.
	tries func(path string, want right) error
	// mounted is how the filesystem a path is on was mounted.
	mounted func(path string) (readOnly, noPrograms bool)
}

// readWith is a seam: the accounts and the folders above a test's own are its machine's.
var readWith = thisMachine

func thisMachine() looker {
	return looker{self: self(), owner: ownerName, group: groupName, lists: readLists,
		tries:   func(path string, want right) error { return unix.Access(path, uint32(want)) },
		mounted: mountedHow}
}

func self() account {
	who := account{name: ownerName(os.Geteuid()), uid: os.Geteuid(), gids: []int{os.Getegid()}, self: true}
	// Both, since each lacks some: a process has the groups it was started with, sixteen of
	// them at most on macOS, and an account the ones it would be given now.
	started, _ := os.Getgroups() //nolint:errcheck // the account's own are read next
	who.gids = append(who.gids, started...)
	if u, err := user.LookupId(strconv.Itoa(who.uid)); err == nil {
		who.gids = append(who.gids, groupsOf(u)...)
	}
	return who.named()
}

// named sorts the groups of who and names them.
func (who account) named() account {
	slices.Sort(who.gids)
	who.gids = slices.Compact(who.gids)
	who.groups = nil
	for _, gid := range who.gids {
		who.groups = append(who.groups, groupName(gid))
	}
	return who
}

func groupsOf(u *user.User) []int {
	ids, _ := u.GroupIds() //nolint:errcheck // the primary group is in u, and the others then are none that can be read
	var out []int
	for _, id := range append(ids, u.Gid) {
		if n, err := strconv.Atoi(id); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func ownerName(uid int) string {
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		return u.Username
	}
	return strconv.Itoa(uid)
}

func groupName(gid int) string {
	if g, err := user.LookupGroupId(strconv.Itoa(gid)); err == nil {
		return g.Name
	}
	return strconv.Itoa(gid)
}

// accountOf is the account asked for: by its name, by its number, or by a number and a
// group's, uid:gid, as a container's `user` is written and which no file here need know.
func accountOf(asked string, me account) (account, *view.Error) {
	uid, gid, both := strings.Cut(asked, ":")
	n, err := strconv.ParseUint(uid, 10, 32)
	if err != nil {
		u, err := user.Lookup(asked)
		var none user.UnknownUserError
		switch {
		case errors.As(err, &none):
			return account{}, view.Errorf("fs.access.user", "no account here is called %q", asked).
				WithHint("a number works too, alone or with a group's, as a container is given one: 999, or 1000:1000").WithInput("user")
		case err != nil:
			return account{}, view.Errorf("fs.access.user", "looking up the account %q: %v", asked, err).WithInput("user")
		}
		return fromUser(u, me), nil
	}
	if !both {
		if u, err := user.LookupId(uid); err == nil {
			return fromUser(u, me), nil
		}
		return account{name: uid, uid: int(n), unknown: true}, nil
	}
	g, err := strconv.ParseUint(gid, 10, 32)
	if err != nil {
		return account{}, view.Errorf("fs.access.user", "%q is no number of a group", gid).
			WithHint("write it as 1000:1000, or give the name of an account").WithInput("user")
	}
	return account{name: asked, uid: int(n), gids: []int{int(g)}}.named(), nil
}

func fromUser(u *user.User, me account) account {
	uid, err := strconv.Atoi(u.Uid)
	if err == nil && uid == me.uid {
		return me
	}
	return account{name: u.Username, uid: uid, gids: groupsOf(u)}.named()
}

// suggestAccounts are the accounts that own a home folder where people's are, and the ones of
// /etc/passwd, which on macOS has only the system's.
func suggestAccounts(context.Context, plugin.Request) []string {
	var names []string
	homes, _ := os.ReadDir("/Users") //nolint:errcheck // Linux has none
	for _, home := range homes {
		if home.IsDir() && home.Name() != "Shared" {
			names = append(names, home.Name())
		}
	}
	raw, _ := os.ReadFile("/etc/passwd") //nolint:errcheck // a suggestion less
	for line := range strings.Lines(string(raw)) {
		if name, _, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(name, "#") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// maxLinks is how many links the way to a file may hold, as many as Linux follows.
const maxLinks = 40

// walk is the way to path as the kernel goes it: every folder that has to be entered, links
// followed where they are met. A folder that is gone through twice is there once. It is as
// long as rta itself could look, and err is why it ends where it does.
func (l looker) walk(path string) (way []step, err error) {
	at, links := "/", 0
	rest := parts(path)
	first, err := l.look("/")
	if err != nil {
		return nil, err
	}
	way = append(way, first)
	for len(rest) > 0 {
		// Of "..", the folder above the one that is reached, wherever a link led.
		s, err := l.look(filepath.Join(at, rest[0]))
		rest = rest[1:]
		if err != nil {
			return way, err
		}
		if s.leadsTo != "" {
			if links++; links > maxLinks {
				return way, &fs.PathError{Op: "open", Path: path, Err: syscall.ELOOP}
			}
			if filepath.IsAbs(s.leadsTo) {
				at = "/"
			}
			rest = append(parts(s.leadsTo), rest...)
			way = append(way, s)
			continue
		}
		at = s.path
		// Again as the last one where it was gone through before: it is the one asked about.
		if i := slices.IndexFunc(way, func(o step) bool { return o.path == s.path && o.leadsTo == "" }); i < 0 || len(rest) == 0 {
			way = append(way, s)
		}
	}
	// A path that ends in a folder on the way to itself, "/" or a link up, ends on it.
	if last := way[len(way)-1]; last.leadsTo != "" || last.path != at {
		s, err := l.look(at)
		if err != nil {
			return way, err
		}
		way = append(way, s)
	}
	return way, nil
}

// parts are the names in a path, "." and doubled slashes left out.
func parts(path string) []string {
	return slices.DeleteFunc(strings.Split(path, "/"), func(s string) bool { return s == "" || s == "." })
}

func (l looker) look(path string) (step, error) {
	info, err := os.Lstat(l.root + path)
	if err != nil {
		return step{}, err
	}
	s := step{path: path, mode: info.Mode(), uid: -1, gid: -1}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		s.uid, s.gid, s.kept = int(st.Uid), int(st.Gid), keptFromAll(st)
	}
	s.owner, s.group = l.owner(s.uid), l.group(s.gid)
	if info.Mode()&fs.ModeSymlink != 0 {
		if s.leadsTo, err = os.Readlink(l.root + path); err != nil {
			return step{}, err
		}
	}
	return s, nil
}

func runAccess(ctx context.Context, req plugin.Request) (view.View, error) {
	path, pathErr := resolvePath(req.String("path"))
	if pathErr != nil {
		return nil, pathErr
	}
	l := readWith()
	who := l.self
	if asked := strings.TrimSpace(req.String("user")); asked != "" {
		var wrong *view.Error
		if who, wrong = accountOf(asked, l.self); wrong != nil {
			return nil, wrong
		}
	}
	return l.access(ctx, path, who)
}

// access is the answer for who and path.
func (l looker) access(ctx context.Context, path string, who account) (view.View, error) {
	way, cut := l.walk(path)
	if cut != nil && !errors.Is(cut, fs.ErrPermission) {
		return nil, pathError("fs.access", path, cut)
	}
	var warnings []view.Error
	if err := l.lists(ctx, l.root, way); err != nil {
		warnings = append(warnings, *view.Errorf("fs.access.lists", "the access lists on the way could not be read: %v", err).
			WithHint("this answer is of the owners, groups and modes alone"))
	}
	if who.unknown {
		warnings = append(warnings, *view.Errorf("fs.access.groups", "no account here has the number %d, so it is taken to be in no group", who.uid).
			WithHint(fmt.Sprintf("give the group with it, %d:<gid>, if it is in one", who.uid)))
	}

	stop, why := blocked(way, who, cut != nil)
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "summary", View: view.KeyValue{Pairs: l.answers(path, way, who, stop, why, cut)}},
		{ID: "way", Title: "way", View: wayTable(way, who, stop, why, cut)},
	}}
	return view.WithWarnings(page, warnings), nil
}

// blocked is the first folder of way that who may not enter, and why, or -1. The last of
// them is only gone through where the way is cut, since what is asked about lies in it.
func blocked(way []step, who account, cut bool) (at int, why string) {
	for i, s := range way {
		if s.leadsTo != "" || i == len(way)-1 && !cut {
			continue
		}
		if ok, why := s.may(who, mayRun); !ok {
			return i, why
		}
	}
	return -1, ""
}

// answers are the lines the page opens with: who, what, and the three rights.
func (l looker) answers(path string, way []step, who account, stop int, why string, cut error) []view.Pair {
	pairs := []view.Pair{{Key: "account", Value: who.String(), Status: view.GradePlain}}
	last := way[len(way)-1]
	folder := cut == nil && last.mode.IsDir()
	if cut == nil {
		what := modeOf(last) + " " + plugin.ListedName(last.owner) + " " + plugin.ListedName(last.group)
		pairs = append(pairs, view.Pair{Key: "path", Value: plugin.ListedName(last.path) + ", " + what, Status: view.GradePlain})
	}
	words := map[right]string{mayRead: "read", mayWrite: "write", mayRun: "run"}
	if folder {
		words = map[right]string{mayRead: "list", mayWrite: "add and remove", mayRun: "enter"}
	}
	for _, want := range []right{mayRead, mayWrite, mayRun} {
		pair := view.Pair{Key: words[want], Status: view.GradeFail}
		var ok bool
		switch {
		case stop >= 0:
			pair.Value = "no — it does not get past " + plugin.ListedName(way[stop].path) + ": " + why
		case cut != nil && who.self:
			pair.Value = "no — the system does not let it look inside " + plugin.ListedName(last.path) + ", which no owner, group or mode here says"
		case cut != nil:
			pair.Status = view.GradeWarn
			pair.Value = view.CouldNotRead("this account may not look inside " + plugin.ListedName(last.path) + ", and that one may")
		default:
			ok, pair.Value = l.decide(last, who, want)
		}
		if who.self {
			ok, pair.Value = l.asTheKernelSays(path, want, ok, pair.Value)
		}
		if ok {
			pair.Status = view.GradeOK
		} else if want == mayRun && cut == nil && !folder && last.mode.Perm()&0o111 == 0 {
			pair.Status, pair.Value = view.GradeInfo, "no — it is no program, nobody may"
		}
		pairs = append(pairs, pair)
	}
	return pairs
}

// decide is whether who has the right on the file at the end of a way that is open, with what
// is the filesystem's to say.
func (l looker) decide(s step, who account, want right) (ok bool, text string) {
	ok, why := s.may(who, want)
	if !ok {
		return false, "no — " + why
	}
	readOnly, noPrograms := l.mounted(l.root + s.path)
	switch {
	case want == mayWrite && s.kept != "":
		return false, "no — " + s.kept
	case want == mayWrite && readOnly:
		return false, "no — the filesystem it is on is mounted read-only"
	case want == mayRun && noPrograms && s.mode.IsRegular():
		return false, "no — the filesystem it is on is mounted so that nothing on it runs (noexec)"
	}
	if want == mayWrite && s.mode.IsDir() && s.mode&fs.ModeSticky != 0 && who.uid != 0 && who.uid != s.uid {
		why += ", and remove only what is its own: the folder is sticky"
	}
	return true, "yes — " + why
}

// asTheKernelSays is the answer ok, worded as text, held against access(2)'s for this account.
func (l looker) asTheKernelSays(path string, want right, ok bool, text string) (bool, string) {
	err := l.tries(l.root+path, want)
	switch {
	case ok && err != nil:
		return false, "no — the system refuses it, which no owner, group or mode here says: " + err.Error()
	case !ok && err == nil:
		return true, "yes — the system allows it, though the owners, groups and modes here do not"
	}
	return ok, text
}

func (who account) String() string {
	said := plugin.ListedName(who.name)
	if n := strconv.Itoa(who.uid); who.name != n && !strings.HasPrefix(who.name, n+":") {
		said += " (" + n + ")"
	}
	// An account of macOS is in some fifteen, and which one counted is said where it did.
	switch n := len(who.groups); {
	case n == 0:
		return said + ", in no group"
	case n > 5:
		return said + ", in " + format.CountOf(n, "group")
	}
	names := make([]string, 0, len(who.groups))
	for _, g := range who.groups {
		names = append(names, plugin.ListedName(g))
	}
	return said + ", in " + strings.Join(names, ", ")
}

func wayTable(way []step, who account, stop int, why string, cut error) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Path", Kind: view.KindName, Role: view.RoleTitle}, {Name: "Mode"},
		{Name: "Owner"}, {Name: "Group"}, {Name: "Status", Kind: view.KindStatus},
		{Name: "Leads To", Kind: view.KindName, Priority: 1},
	}}
	for i, s := range way {
		status, leads := view.Status("enters", view.GradeOK), view.Plain("")
		if s.leadsTo != "" {
			leads = view.Name(s.leadsTo)
		}
		switch {
		case stop >= 0 && i > stop:
			status = view.Status("not reached", view.GradeInfo)
		case i == stop:
			status = view.Status("stops here — "+why, view.GradeFail)
		case s.leadsTo != "":
			status = view.Status("a link", view.GradeInfo)
		case i == len(way)-1 && cut == nil:
			status = view.Status("what is asked about", view.GradeInfo)
		}
		t.Add(view.Name(s.path), view.Plain(modeOf(s)), view.Plain(plugin.ListedName(s.owner)), view.Plain(plugin.ListedName(s.group)), status, leads)
	}
	t.Total = len(t.Rows)
	return t
}

// modeOf is the mode of s as ls writes it, with ls's + for an access list. Go's own spelling
// has the sticky bit in front, which nobody has read before.
func modeOf(s step) string {
	kind := byte('-')
	switch m := s.mode; {
	case m.IsDir():
		kind = 'd'
	case m&fs.ModeSymlink != 0:
		kind = 'l'
	case m&fs.ModeNamedPipe != 0:
		kind = 'p'
	case m&fs.ModeSocket != 0:
		kind = 's'
	case m&fs.ModeCharDevice != 0:
		kind = 'c'
	case m&fs.ModeDevice != 0:
		kind = 'b'
	}
	out := append([]byte{kind}, s.mode.Perm().String()[1:]...)
	for _, special := range []struct {
		bit fs.FileMode
		at  int
		as  byte
	}{{fs.ModeSetuid, 3, 's'}, {fs.ModeSetgid, 6, 's'}, {fs.ModeSticky, 9, 't'}} {
		if s.mode&special.bit == 0 {
			continue
		}
		if out[special.at] == '-' {
			special.as -= 'a' - 'A'
		}
		out[special.at] = special.as
	}
	if s.list != nil {
		out = append(out, '+')
	}
	return string(out)
}
