package fs

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The accounts of these tests: owner owns every file and is in staff with mate, and other is
// in neither.
const (
	owner, mate, other = 501, 502, 503
	staff, team, guest = 20, 30, 40
)

func who(uid int, gids ...int) account {
	names := map[int]string{staff: "staff", team: "team", guest: "guest"}
	a := account{name: map[int]string{0: "root", owner: "owner", mate: "mate", other: "other"}[uid], uid: uid, gids: gids}
	for _, gid := range gids {
		a.groups = append(a.groups, names[gid])
	}
	return a
}

// rightsOf is what s gives who, as the three letters of a mode.
func rightsOf(s step, who account) string {
	out := []byte("---")
	for i, want := range []right{mayRead, mayWrite, mayRun} {
		if ok, _ := s.may(who, want); ok {
			out[i] = "rwx"[i]
		}
	}
	return string(out)
}

// **One class of a mode counts, and it is not the kindest.** The owner of a file that only
// others may read is refused, and so is one of its group.
func TestOneClassOfAModeCounts(t *testing.T) {
	for _, c := range []struct {
		mode                                   fs.FileMode
		theOwner, theGroup, theOthers, theRoot string
	}{
		{0o750, "rwx", "r-x", "---", "rwx"},
		{0o004, "---", "---", "r--", "rw-"},
		{0o040, "---", "r--", "---", "rw-"},
		{0o467, "r--", "rw-", "rwx", "rwx"},
		{0o600, "rw-", "---", "---", "rw-"},
		{fs.ModeDir | 0o700, "rwx", "---", "---", "rwx"},
		{fs.ModeDir, "---", "---", "---", "rwx"},
	} {
		s := step{mode: c.mode, uid: owner, gid: staff, group: "staff"}
		got := [4]string{rightsOf(s, who(owner, staff)), rightsOf(s, who(mate, staff)), rightsOf(s, who(other, guest)), rightsOf(s, who(0))}
		if want := [4]string{c.theOwner, c.theGroup, c.theOthers, c.theRoot}; got != want {
			t.Errorf("%v: owner, group, others and root may %v, want %v", c.mode, got, want)
		}
	}
}

// posix writes a list as the kernel keeps it, from entries like "u:502:rw-".
func posix(entries ...string) []byte {
	raw := binary.LittleEndian.AppendUint32(nil, 2)
	for _, e := range entries {
		f := strings.Split(e, ":")
		tag := map[string]uint16{"owner": 0x01, "u": aclUser, "group": aclGroupObj, "g": aclGroup, "mask": aclMask, "other": 0x20}[f[0]]
		id := uint32(0xffffffff)
		if f[1] != "" {
			id = map[string]uint32{"mate": mate, "other": other, "staff": staff, "team": team, "guest": guest}[f[1]]
		}
		var rights uint16
		for i, c := range f[2] {
			if c != '-' {
				rights |= 4 >> i
			}
		}
		raw = binary.LittleEndian.AppendUint16(raw, tag)
		raw = binary.LittleEndian.AppendUint16(raw, rights)
		raw = binary.LittleEndian.AppendUint32(raw, id)
	}
	return raw
}

func TestAPosixListDecidesInItsOrder(t *testing.T) {
	list, err := parsePosixList(posix("owner::rw-", "u:mate:r-x", "group::r--", "g:team:-w-", "g:guest:rwx", "mask::rw-", "other::--x"))
	if err != nil {
		t.Fatal(err)
	}
	s := step{mode: 0o661, uid: owner, gid: staff, group: "staff", list: list}
	for _, c := range []struct {
		who  account
		want string
	}{
		{who(owner, staff), "rw-"},
		// Named, so the group that has more is not looked at, and the mask takes the x.
		{who(mate, guest), "r--"},
		{who(other, staff), "r--"},
		{who(other, team), "-w-"},
		// Any group is enough, each for what it gives.
		{who(other, staff, team), "rw-"},
		{who(other, guest), "rw-"},
		// In one of the groups, which do not give it, so the others' x does not count.
		{who(other), "--x"},
	} {
		if got := rightsOf(s, c.who); got != c.want {
			t.Errorf("%s in %v may %s, want %s", c.who.name, c.who.groups, got, c.want)
		}
	}
	for want, words := range map[right]string{
		mayRead:  "an access list names it",
		mayRun:   "an access list names it with that right, and the list's mask takes it away",
		mayWrite: "an access list names it without that right",
	} {
		if _, why := s.may(who(mate), want); why != words {
			t.Errorf("right %d: %q, want %q", want, why, words)
		}
	}
}

// A mode that gives a group r-x is the mask of its list, and the group itself may have less:
// ls shows a folder one of the group enters, and the kernel lets nobody of it in.
func TestTheGroupBitsOfAModeAreTheMasks(t *testing.T) {
	list, err := parsePosixList(posix("owner::rwx", "group::r--", "mask::r-x", "other::rwx"))
	if err != nil {
		t.Fatal(err)
	}
	s := step{mode: fs.ModeDir | 0o757, uid: owner, gid: staff, group: "staff", list: list}
	if got := rightsOf(s, who(mate, staff)); got != "r--" {
		t.Errorf("one of the group may %s, want r--", got)
	}
}

// Found by asking the kernel: nothing written about access lists says it.
func TestAnEmptyMaskSwitchesTheListOff(t *testing.T) {
	list, err := parsePosixList(posix("owner::rwx", "u:mate:---", "group::rwx", "g:team:r--", "mask::---", "other::r-x"))
	if err != nil {
		t.Fatal(err)
	}
	s := step{mode: fs.ModeDir | 0o705, uid: owner, gid: staff, group: "staff", list: list}
	for _, c := range []struct {
		who  account
		want string
	}{{who(mate), "r-x"}, {who(other, team), "r-x"}, {who(other, staff), "---"}} {
		if got := rightsOf(s, c.who); got != c.want {
			t.Errorf("%s in %v may %s, want %s", c.who.name, c.who.groups, got, c.want)
		}
	}
}

func TestAPosixListThatIsNone(t *testing.T) {
	if list, err := parsePosixList(posix("owner::rw-", "group::r--", "other::r--")); list != nil || err != nil {
		t.Errorf("a list that says what the mode does is %v, %v", list, err)
	}
	for _, raw := range [][]byte{nil, {2, 0}, {3, 0, 0, 0}, append(posix(), 1, 2, 3)} {
		if _, err := parsePosixList(raw); err == nil {
			t.Errorf("% x is taken for a list", raw)
		}
	}
}

// **The first entry that speaks of a right decides it**, for the owner as well, and after
// that the mode.
func TestAMacListIsReadInItsOrder(t *testing.T) {
	lists, err := parseMacLists(strings.Join([]string{
		"-rw-r-----+  1 owner  staff  0 Dec 31 18:23 /a",
		" 0: user:mate inherited deny write",
		" 1: group:guest allow read,write,execute",
		" 2: group:other allow read,write,execute",
		" 2: ABCDEFAB-CDEF-ABCD-EFAB-CDEF0000000C allow read",
		" 3: group:everyone deny execute",
		"drwx------  2 owner  staff  64 Dec 31 18:23 /b",
		"drwx------+  2 owner  staff  64 Dec 31 18:23 /n? 0: user:other allow read",
		" 0: user:other allow list,search,only_inherit",
		" 1: group:team allow search",
		"",
	}, "\n"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if lists[1] != nil {
		t.Errorf("a folder without a list has %v", lists[1])
	}
	file := step{mode: 0o640, uid: owner, gid: staff, group: "staff", list: lists[0]}
	folder := step{mode: fs.ModeDir | 0o700, uid: owner, gid: staff, group: "staff", list: lists[2]}
	for _, c := range []struct {
		s    step
		who  account
		want string
	}{
		{file, who(owner, staff), "rw-"},
		{file, who(mate, staff, guest), "r-x"},
		{file, who(other, guest), "rwx"},
		{file, who(other), "---"},
		{folder, who(other), "---"},
		{folder, who(other, team), "--x"},
	} {
		if got := rightsOf(c.s, c.who); got != c.want {
			t.Errorf("%v: %s in %v may %s, want %s", c.s.mode, c.who.name, c.who.groups, got, c.want)
		}
	}
	for _, c := range []struct {
		who  account
		want right
		why  string
	}{
		{who(mate), mayWrite, "an access list denies it that"},
		{who(other, guest), mayRead, "an access list allows the group guest"},
		{who(other), mayRun, "an access list denies everyone that"},
	} {
		if _, why := file.may(c.who, c.want); why != c.why {
			t.Errorf("%s: %q, want %q", c.who.name, why, c.why)
		}
	}
	if _, err := parseMacLists("-rw-r--r-- 1 a b 0 /a\n", 2); err == nil {
		t.Error("the lists of one file are taken for those of two")
	}
}

// tree is a filesystem of the test's own, whose "/" is a temporary folder and whose files the
// account owner has.
type tree struct {
	looker
	t *testing.T
}

func newTree(t *testing.T) *tree {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	h := &tree{t: t}
	h.looker = looker{root: root,
		owner: func(int) string { return "owner" }, group: func(int) string { return "staff" },
		lists:   func(context.Context, string, []step) error { return nil },
		tries:   func(string, right) error { return nil },
		mounted: func(string) (bool, bool) { return false, false }}
	h.self = account{name: "me", uid: os.Geteuid(), self: true}
	return h
}

func (h *tree) folder(path string, mode fs.FileMode) {
	h.t.Helper()
	if err := errors.Join(os.MkdirAll(h.root+path, 0o755), os.Chmod(h.root+path, mode)); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = os.Chmod(h.root+path, 0o755) })
}

func (h *tree) file(path string, mode fs.FileMode) {
	h.t.Helper()
	if err := errors.Join(os.WriteFile(h.root+path, nil, 0o600), os.Chmod(h.root+path, mode)); err != nil {
		h.t.Fatal(err)
	}
}

func (h *tree) link(to, path string) {
	h.t.Helper()
	if err := os.Symlink(to, h.root+path); err != nil {
		h.t.Fatal(err)
	}
}

// asks is the page for who and path: its lines, and the paths on the way with their status.
func (h *tree) asks(path string, who account) (lines map[string]string, way []string) {
	h.t.Helper()
	v, err := h.access(context.Background(), path, who)
	if err != nil {
		h.t.Fatal(err)
	}
	lines = map[string]string{}
	items := v.(view.Sections).Items
	for _, p := range items[0].View.(view.KeyValue).Pairs {
		lines[p.Key] = p.Value
	}
	for _, r := range items[1].View.(view.Table).Rows {
		way = append(way, strings.TrimSuffix(r[0]+" "+r[4]+" to "+r[5], " to "))
	}
	return lines, way
}

// stranger is an account that owns nothing here and is in no group.
var stranger = account{name: "them", uid: 4_000_000}

const (
	noOther = "it is not the owner nor one of the group staff, and others may not"
	atEnd   = " what is asked about"
)

// **What stops an account is as often a folder above the file**, and the file then looks as
// open as any.
func TestWhatStopsAnAccount(t *testing.T) {
	h := newTree(t)
	h.folder("/srv/app/conf", 0o755)
	h.file("/srv/app/conf/open", 0o644)
	h.file("/srv/app/conf/tool", 0o755)
	h.link("../srv/app/conf", "/srv/current")
	h.link("/srv/current/open", "/latest")
	h.folder("/srv/app", 0o750)

	lines, way := h.asks("/latest", stranger)
	for _, right := range []string{"read", "write"} {
		if want := "no — it does not get past /srv/app: " + noOther; lines[right] != want {
			t.Errorf("%s: %q, want %q", right, lines[right], want)
		}
	}
	if want := "no — it is no program, nobody may"; lines["run"] != want {
		t.Errorf("run: %q, want %q", lines["run"], want)
	}
	if want := []string{
		"/ enters",
		"/latest a link to /srv/current/open",
		"/srv enters",
		"/srv/current a link to ../srv/app/conf",
		"/srv/app stops here — " + noOther,
		"/srv/app/conf not reached",
		"/srv/app/conf/open not reached",
	}; !slices.Equal(way, want) {
		t.Errorf("the way is\n%s\nwant\n%s", strings.Join(way, "\n"), strings.Join(want, "\n"))
	}

	h.folder("/srv/app", 0o755)
	if lines, way = h.asks("/srv/app/conf/tool", stranger); lines["read"] != "yes — as every account" || lines["write"] != "no — "+noOther ||
		lines["run"] != "yes — as every account" || way[len(way)-1] != "/srv/app/conf/tool"+atEnd {
		t.Errorf("a file that can be reached: %v, %v", lines, way)
	}
	if want := "them (4000000), in no group"; lines["account"] != want {
		t.Errorf("account: %q, want %q", lines["account"], want)
	}
	if want := "/srv/app/conf/tool, -rwxr-xr-x owner staff"; lines["path"] != want {
		t.Errorf("path: %q, want %q", lines["path"], want)
	}
}

// A link is followed whatever its own mode, which macOS takes from the umask of whoever made it.
func TestALinkIsNotEntered(t *testing.T) {
	way := []step{{path: "/link", mode: fs.ModeSymlink, leadsTo: "/f"}, {path: "/f"}}
	if at, why := blocked(way, stranger, false); at != -1 {
		t.Errorf("stopped at %s: %s", way[at].path, why)
	}
}

// A folder is answered in a folder's words, and one that is asked about need not be entered.
func TestWhatAnAccountDoesInAFolder(t *testing.T) {
	h := newTree(t)
	h.folder("/shared", 0o777|fs.ModeSticky)
	h.folder("/kept", 0o704)
	lines, _ := h.asks("/shared", stranger)
	if want := "yes — as every account, and remove only what is its own: the folder is sticky"; lines["add and remove"] != want {
		t.Errorf("a sticky folder: %q, want %q", lines["add and remove"], want)
	}
	if lines, _ = h.asks("/shared", account{name: "root"}); lines["add and remove"] != "yes — root may" {
		t.Errorf("a sticky folder and root: %q", lines["add and remove"])
	}
	if lines, _ = h.asks("/kept", stranger); lines["list"] != "yes — as every account" || lines["enter"] != "no — "+noOther {
		t.Errorf("a folder that can be listed and not entered: %v", lines)
	}
	if lines, way := h.asks("/", stranger); lines["enter"] != "yes — as every account" || !slices.Equal(way, []string{"/" + atEnd}) {
		t.Errorf("the top: %v, %v", lines, way)
	}
}

func TestWhereTheWayEnds(t *testing.T) {
	h := newTree(t)
	h.folder("/a/b", 0o755)
	h.file("/a/file", 0o644)
	h.link("..", "/a/b/up")
	h.link("/", "/a/top")
	h.link("one", "/two")
	h.link("two", "/one")
	for path, want := range map[string][]string{
		"/a/b/up":      {"/ enters", "/a enters", "/a/b enters", "/a/b/up a link to ..", "/a" + atEnd},
		"/a/b/up/file": {"/ enters", "/a enters", "/a/b enters", "/a/b/up a link to ..", "/a/file" + atEnd},
		"/a/top":       {"/ enters", "/a enters", "/a/top a link to /", "/" + atEnd},
		"/a/top/a":     {"/ enters", "/a enters", "/a/top a link to /", "/a" + atEnd},
	} {
		if _, way := h.asks(path, stranger); !slices.Equal(way, want) {
			t.Errorf("%s:\n%s\nwant\n%s", path, strings.Join(way, "\n"), strings.Join(want, "\n"))
		}
	}
	for path, code := range map[string]string{"/nothing/here": "fs.access.notfound", "/a/nothing": "fs.access.notfound",
		"/a/file/more": "fs.access.notfound", "/one": "fs.access.failed"} {
		if _, err := h.access(context.Background(), path, stranger); err == nil || view.AsError(err, "").Code != code {
			t.Errorf("%s: %v, want %s", path, err, code)
		}
	}
}

// The mode is not the last word where the filesystem or the system has one.
func TestWhatNoModeSays(t *testing.T) {
	h := newTree(t)
	h.file("/tool", 0o777)
	h.mounted = func(string) (bool, bool) { return true, true }
	lines, _ := h.asks("/tool", stranger)
	if lines["read"] != "yes — as every account" || lines["write"] != "no — the filesystem it is on is mounted read-only" ||
		!strings.HasSuffix(lines["run"], "(noexec)") {
		t.Errorf("on a filesystem mounted read-only and noexec: %v", lines)
	}
	ok, text := h.decide(step{path: "/tool", mode: 0o777, kept: "it is kept"}, account{name: "root"}, mayWrite)
	if ok || text != "no — it is kept" {
		t.Errorf("a file that is kept from everybody: %v, %q", ok, text)
	}
}

// **For this account the kernel is asked, and it is right.** It knows of what no mode here
// says, and an answer that contradicts what the next command does is no answer.
func TestTheKernelIsRight(t *testing.T) {
	h := newTree(t)
	h.file("/open", 0o666)
	h.file("/shut", 0o000)
	me := h.self
	me.uid = stranger.uid
	h.tries = func(path string, want right) error {
		if strings.HasSuffix(path, "/open") && want == mayWrite || strings.HasSuffix(path, "/shut") && want != mayRead {
			return unix.EPERM
		}
		return nil
	}
	lines, _ := h.asks("/open", me)
	if want := "no — the system refuses it, which no owner, group or mode here says: operation not permitted"; lines["write"] != want || lines["read"] != "yes — as every account" {
		t.Errorf("read %q and write %q, want the second %q", lines["read"], lines["write"], want)
	}
	lines, _ = h.asks("/shut", me)
	if want := "yes — the system allows it, though the owners, groups and modes here do not"; lines["read"] != want || lines["write"] != "no — "+noOther {
		t.Errorf("write %q and read %q, want the second %q", lines["write"], lines["read"], want)
	}
	// Of another account it knows nothing, and what it says of this one is not its answer.
	if lines, _ = h.asks("/open", stranger); lines["write"] != "yes — as every account" {
		t.Errorf("another account is answered with this one's rights: %q", lines["write"])
	}
}

// Beyond a folder this account may not enter, what another may do is not known, and not "no".
func TestAWayThisAccountCannotLookDown(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root looks everywhere")
	}
	h := newTree(t)
	h.folder("/theirs/in", 0o755)
	h.file("/theirs/in/file", 0o644)
	h.folder("/theirs", 0o005)
	lines, way := h.asks("/theirs/in/file", stranger)
	if want := "could not be read — this account may not look inside /theirs, and that one may"; lines["read"] != want {
		t.Errorf("read: %q, want %q", lines["read"], want)
	}
	if want := []string{"/ enters", "/theirs enters"}; !slices.Equal(way, want) {
		t.Errorf("the way is %v, want %v", way, want)
	}
	h.folder("/theirs", 0o000)
	if lines, _ = h.asks("/theirs/in/file", stranger); lines["read"] != "no — it does not get past /theirs: "+noOther {
		t.Errorf("a folder neither may enter: %q", lines["read"])
	}
	h.tries = func(string, right) error { return unix.EACCES }
	h.folder("/theirs", 0o005)
	if lines, _ = h.asks("/theirs/in/file", h.self); lines["read"] != "no — it does not get past /theirs: its owner may not, and nothing else counts for the owner" {
		t.Errorf("a folder its owner may not enter: %q", lines["read"])
	}
}

func TestWhichAccountIsAskedAbout(t *testing.T) {
	me := account{name: "me", uid: 4_100_000, self: true}
	for asked, want := range map[string]string{
		"4000000":         "4000000, in no group",
		"4000000:4000001": "4000000:4000001, in 4000001",
	} {
		a, err := accountOf(asked, me)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.String(); got != want || a.self || a.unknown == strings.Contains(asked, ":") {
			t.Errorf("%s: %q, self %v, unknown %v, want %q", asked, got, a.self, a.unknown, want)
		}
	}
	for _, asked := range []string{"no-such-account", "1:x", "99999999999", "-1"} {
		if _, err := accountOf(asked, me); err == nil || err.Code != "fs.access.user" || err.Input != "user" {
			t.Errorf("%s: %v, want fs.access.user about the user", asked, err)
		}
	}
	h := newTree(t)
	h.file("/f", 0o644)
	unknown, _ := accountOf("4000000", me)
	v, err := h.access(context.Background(), "/f", unknown)
	if err != nil {
		t.Fatal(err)
	}
	if w := v.(view.Sections).Warnings; len(w) != 1 || w[0].Code != "fs.access.groups" {
		t.Errorf("a number nobody has: %v, want a word on its groups", w)
	}
}

func TestAModeIsWrittenAsLsWritesIt(t *testing.T) {
	for _, c := range []struct {
		s    step
		want string
	}{
		{step{mode: 0o640}, "-rw-r-----"},
		{step{mode: fs.ModeDir | fs.ModeSticky | 0o777}, "drwxrwxrwt"},
		{step{mode: fs.ModeDir | fs.ModeSticky | 0o770}, "drwxrwx--T"},
		{step{mode: fs.ModeSetuid | fs.ModeSetgid | 0o755}, "-rwsr-sr-x"},
		{step{mode: fs.ModeSetgid | 0o644}, "-rw-r-Sr--"},
		{step{mode: fs.ModeSymlink | 0o777}, "lrwxrwxrwx"},
		{step{mode: fs.ModeNamedPipe | 0o600}, "prw-------"},
		{step{mode: fs.ModeSocket | 0o600}, "srw-------"},
		{step{mode: fs.ModeDevice | fs.ModeCharDevice | 0o666}, "crw-rw-rw-"},
		{step{mode: fs.ModeDevice | 0o660}, "brw-rw----"},
		{step{mode: 0o600, list: macList{}}, "-rw-------+"},
	} {
		if got := modeOf(c.s); got != c.want {
			t.Errorf("%v: %s, want %s", c.s.mode, got, c.want)
		}
	}
}

// A list that cannot be read leaves an answer of the modes, which says so.
func TestAListThatCannotBeRead(t *testing.T) {
	h := newTree(t)
	h.file("/f", 0o644)
	h.lists = func(context.Context, string, []step) error { return errors.New("no lists today") }
	v, err := h.access(context.Background(), "/f", stranger)
	if err != nil {
		t.Fatal(err)
	}
	if w := v.(view.Sections).Warnings; len(w) != 1 || w[0].Code != "fs.access.lists" {
		t.Errorf("warnings: %v, want one about the lists", w)
	}
}

// The capability asks about the account it is run by when none is named, and of the machine it
// is on: a file of the test's own is this account's to read, and the lists and the kernel are
// the real ones.
func TestAccessOfThisAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mine")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range Plugin().Capabilities {
		if c.ID != "fs.access" {
			continue
		}
		v, err := c.Run(context.Background(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"path": path}}), false, false))
		if err != nil {
			t.Fatal(err)
		}
		page := v.(view.Sections)
		if len(page.Warnings) != 0 {
			t.Errorf("warnings: %v", page.Warnings)
		}
		for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
			if (p.Key == "read" || p.Key == "write") && !strings.HasPrefix(p.Value, "yes — ") {
				t.Errorf("%s: %q, want yes", p.Key, p.Value)
			}
		}
		return
	}
	t.Fatal("fs.access is not there")
}
