package fs

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Both systems' access lists are read here and each is fetched in a file of its own system's,
// so that how either is understood is tested wherever the tests run.

// ---- Linux ----

// posixList is a POSIX access list as the kernel keeps it, the named entries only and the
// mask: the owner's and the others' entries are the bits of the mode.
type posixList struct {
	users, groups map[int]right
	// group is what the owning group is given, whose bits in the mode are the mask's.
	group, mask right
}

// The tags of an entry, from linux/posix_acl.h.
const (
	aclUser     = 0x02
	aclGroupObj = 0x04
	aclGroup    = 0x08
	aclMask     = 0x10
)

// parsePosixList reads the attribute system.posix_acl_access: a version, then entries of a
// tag, the rights and an id. nil for a list that says no more than a mode does, which is one
// without a mask: with one and no account or group named, the group's bits in the mode are the
// mask's all the same, and the group may have less.
func parsePosixList(raw []byte) (*posixList, error) {
	const version, entry = 4, 8
	if len(raw) < version || (len(raw)-version)%entry != 0 || binary.LittleEndian.Uint32(raw) != 2 {
		return nil, fmt.Errorf("an access list of %d bytes that is not one of version 2", len(raw))
	}
	list, masked := &posixList{users: map[int]right{}, groups: map[int]right{}}, false
	for e := raw[version:]; len(e) > 0; e = e[entry:] {
		rights, id := right(binary.LittleEndian.Uint16(e[2:]))&7, int(binary.LittleEndian.Uint32(e[4:]))
		switch binary.LittleEndian.Uint16(e) {
		case aclUser:
			list.users[id] = rights
		case aclGroupObj:
			list.group = rights
		case aclGroup:
			list.groups[id] = rights
		case aclMask:
			list.mask, masked = rights, true
		}
	}
	if !masked {
		return nil, nil
	}
	return list, nil
}

// decide goes by the order of acl(5): the owner by the mode, an entry that names the account,
// then the groups the account is in, any one of which is enough, and others only for an
// account in none of them. What the mask leaves out is given to nobody it holds for.
//
// And by what the kernel does, which acl(5) does not say: it looks at a list only where the
// group's bits of the mode, which are the mask's, are not all off. A list whose mask is empty
// takes nothing from anybody, and an account it refuses by name gets what others get.
func (l *posixList) decide(who account, s step, want right) (decided, ok bool, why string) {
	if who.uid == s.uid || l.mask == 0 {
		return false, false, ""
	}
	if rights, named := l.users[who.uid]; named {
		return true, rights&l.mask&want != 0, l.why(rights, want, "an access list names it")
	}
	refused := ""
	for _, gid := range who.gids {
		rights, named := l.groups[gid]
		name := who.groupName(gid)
		if gid == s.gid {
			// The owning group can be named in the list as well, and either is enough.
			rights, named = rights|l.group, true
		}
		if !named {
			continue
		}
		why := l.why(rights, want, "an access list has the group "+name)
		if rights&l.mask&want != 0 {
			return true, true, why
		}
		if refused == "" || rights&want != 0 {
			refused = why
		}
	}
	return refused != "", false, refused
}

func (l *posixList) why(rights, want right, by string) string {
	switch {
	case rights&l.mask&want != 0:
		return by
	case rights&want != 0:
		return by + " with that right, and the list's mask takes it away"
	}
	return by + " without that right"
}

func (who account) groupName(gid int) string {
	if i := slices.Index(who.gids, gid); i >= 0 && i < len(who.groups) {
		return who.groups[i]
	}
	return fmt.Sprint(gid)
}

// ---- macOS ----

// macList is a macOS access list in its order, which is what decides: the first entry for the
// account that speaks of a right gives or takes it, before the mode is looked at and for the
// owner too.
type macList []macEntry

type macEntry struct {
	// group is whether name is a group's.
	group  bool
	name   string
	allow  bool
	rights []string
}

// macRights are the words of an entry for each right, a file's and a folder's.
var macRights = map[right][]string{
	mayRead: {"read", "list"}, mayWrite: {"write", "add_file"}, mayRun: {"execute", "search"},
}

func (l macList) decide(who account, _ step, want right) (decided, ok bool, why string) {
	for _, e := range l {
		// An entry that is there to be handed down says nothing of the folder it is on.
		if slices.Contains(e.rights, "only_inherit") || !slices.ContainsFunc(macRights[want], func(w string) bool { return slices.Contains(e.rights, w) }) {
			continue
		}
		by := "an access list "
		switch {
		case e.group && e.name == "everyone":
			by += "%s everyone"
		case e.group && slices.Contains(who.groups, e.name):
			by += "%s the group " + e.name
		case !e.group && e.name == who.name:
			by += "%s it"
		default:
			continue
		}
		if e.allow {
			return true, true, fmt.Sprintf(by, "allows")
		}
		return true, false, fmt.Sprintf(by, "denies") + " that"
	}
	return false, false, ""
}

// macLine is an entry as `ls -e` writes it, " 0: group:everyone deny delete".
var macLine = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^ \d+: (user|group):(.+?)( inherited)? (allow|deny) ?(\S*)$`)
})

// macNumbered begins every line of an entry, one that names nobody known among them, and no
// line of a file, which begins with what the file is.
var macNumbered = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^ \d+: `) })

// parseMacLists reads what `ls -lde` said of files things, a list for each in their order. A
// name with a line break in it is written with a ? there (-q), so that no name is taken for
// an entry; a number of files that is not the one asked about is refused all the same.
func parseMacLists(out string, files int) ([]macList, error) {
	var lists []macList
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if !macNumbered().MatchString(line) {
			lists = append(lists, nil)
			continue
		}
		m := macLine().FindStringSubmatch(line)
		// One for an account of another machine is named by its identifier, and is nobody's here.
		if m == nil || len(lists) == 0 {
			continue
		}
		at := &lists[len(lists)-1]
		*at = append(*at, macEntry{group: m[1] == "group", name: m[2], allow: m[4] == "allow", rights: strings.Split(m[5], ",")})
	}
	if len(lists) != files {
		return nil, fmt.Errorf("ls told of %d files, asked about %d", len(lists), files)
	}
	return lists, nil
}
