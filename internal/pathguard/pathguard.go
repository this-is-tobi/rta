// Package pathguard confines caller-supplied filesystem paths to a set of
// roots.
//
// It exists because rta's default MCP surface reads arbitrary paths, and that
// is not a bug in one capability. Measured against the shipping binary over a
// live `rta mcp serve`, with no flag and no grant: `fs_hash` returns the
// sha256 and size of any file on disk, `fs_tree` lists any directory,
// `net_resolver_list` parses any file and reports what it found in it, and
// `cert_inspect` distinguishes "exists and is readable" from "does not
// exist". Every one of those capabilities is `read` and correctly so — they
// mutate nothing — and every one of them is doing exactly its job. The
// question that matters is not whether the caller may run it but whether
// *this* caller may point it there, and until now nothing asked.
//
// So the control is not per-capability and not a safety class. It is a root,
// enforced once at the MCP boundary, in the same place and for the same
// reason grants are: a person at a terminal can already read their
// own files, and an agent with no human behind it cannot be given the same
// reach by default.
//
// An allowlist, not a denylist of secrets. A denylist has to name ~/.ssh,
// ~/.aws, ~/.kube, ~/.gnupg, the browser profiles, the cloud SDK caches and
// whatever the next tool invents — and it still misses the `.env` beside
// somebody's docker-compose.yml, which is where the credentials actually are.
// A root fails closed for everything nobody thought of, which is the only
// property worth having here.
package pathguard

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Guard answers whether a caller-supplied path is in bounds.
//
// The zero Guard allows everything, which is what every non-MCP surface uses.
// Making "no guard" the zero value rather than a nil check at each call site
// keeps the CLI and TUI paths free of a concept that does not apply to them.
type Guard struct {
	roots []string
	// denied is where rta's own was when the guard was made. Where it is when a
	// call looks is denied with it (ownNow).
	denied []string
	// public is the directories under denied that hold public content rta
	// can fetch again, refused by name and left out of what the state is
	// known by by identity (ownState): the plugin index clones.
	public []string
	// seen is what denied held when the guard was made, by identity, for
	// the file of it a caller moves out before a call looks (ownState).
	seen *idSet
}

// New builds a guard rooted at each of roots.
//
// Roots are resolved through symlinks at construction, once: a root given as
// /var/x on macOS is /private/var/x underneath, and comparing a resolved
// candidate against an unresolved root would refuse everything.
//
// paths.Data() is refused even when it sits inside a root. It holds the age
// identity that unlocks the store, and no argument a caller sends should
// ever name it — a `read` capability that hashes it or reports its size is
// answering a question about the key to every secret on the machine. It is
// not covered by the root rule because an operator who starts the server
// from their home directory has, without meaning to, put it back in scope.
//
// rta's configuration is refused with it (configDenied). Plugin confinement
// has denied both to plugins from its first commit (internal/pluginhost's
// tier1) and this gate denied only the first: config.yaml names every
// environment an operator has and the `secrets:` references that point at
// them, remotes.yaml beside it names every server they operate, and the
// refusal that keeps an agent from learning a profile name by being refused
// (internal/mcp's ungranted) was one `fs_tree ~/.config` away from being
// undone.
func New(roots ...string) (*Guard, error) {
	g := &Guard{}
	for _, r := range roots {
		abs, err := resolve(r)
		if err != nil {
			return nil, fmt.Errorf("root %q: %w", r, err)
		}
		g.roots = append(g.roots, abs)
	}
	if len(g.roots) == 0 {
		return nil, fmt.Errorf("a guard needs at least one root")
	}
	g.denied, _ = ownNow()
	g.public = publicNow()
	g.seen = readState(g.denied, g.public)
	return g, nil
}

// ownNow is what of rta's own a caller may not name, where it is at this moment, and
// each of them by the name it has with no link followed.
//
// Asked again for each call, and not once when the server starts. A server runs for
// days, and any link on the way to a file of rta's can be taken away in that time, on
// rta's own advice for one (config.dropins.place), or be made to lead somewhere else:
// what a call then makes there is what the next command reads. Asked of the functions
// that say what is read, the answer is what would be read next. It costs a call a
// listing of the data directory and of the drop-ins, and a look at some ten names, which a
// call that judges thousands of paths pays once for them all (each).
//
// What is read as a file is nothing when it leads to a directory, and denies its name
// alone: a policy.yaml that is a link to `.`, which anybody who writes in a project can
// make in it, would refuse every caller the project.
//
// The names are for a link that is made anew in the moment between a look at the
// caller's path and this one: as each is written, and in the directory that is by now.
// Not as it is written with a `..` in it, since that is not the name of what it opens
// (paths.AsOpened).
func ownNow() (at, names []string) {
	folders := []string{paths.Data(), paths.OwnConfigDir(), paths.LegacyConfigDir(), paths.ConfigDropIns()}
	dirs := map[string]string{}
	for _, own := range append([]string{paths.Data()}, configDenied()...) {
		if !slices.Contains(strings.Split(own, string(filepath.Separator)), "..") {
			names = append(names, own)
		}
		// Not filepath.Dir, which cleans a path that goes back up.
		dir, name := filepath.Split(own)
		if _, known := dirs[dir]; !known {
			dirs[dir], _ = follow(dir, ofRta)
		}
		name = filepath.Join(dirs[dir], name)
		names = append(names, name)
		d, err := follow(own, ofRta)
		if err != nil || slices.Contains(at, d) {
			continue
		}
		if info, err := os.Stat(d); err == nil && info.IsDir() && !slices.Contains(folders, own) {
			continue
		}
		at = append(at, d)
	}
	return at, names
}

// denies reports whether p is, or is under, the denied path d, which had no link in it
// when it was resolved. One that is a link by now is only its name: what it leads to is
// for ownNow to say, and inside would take it for the same.
func denies(d string, p *place) bool {
	if _, link := readLink(d); link {
		return within(d, p.path)
	}
	return inside(d, p) || unmade(d, p)
}

// publicNow is the directories that Guard.public is, where they are at this moment.
func publicNow() []string {
	d, err := follow(paths.Indexes(), ofRta)
	if err != nil {
		return nil
	}
	return []string{d}
}

// configDenied is what of rta's configuration a caller may never name, and
// the shape follows where the file is.
//
// rta's own directory under the user's config directory is denied whole:
// everything in it is rta's. A file named by RTA_CONFIG can sit anywhere —
// inside a project that is also the root, in the container recipe's data
// directory — so denying its directory could deny the root itself and refuse
// every path; the file and what of rta's is beside it (paths.BesideConfig) are
// denied instead. The ./.rta.yaml fallback gets the same file-level treatment,
// for the same reason: its directory is the working directory.
func configDenied() []string {
	file := paths.ConfigFile()
	denied := append([]string{file}, paths.BesideConfig()...)
	if own := paths.OwnConfigDir(); own != "" && within(own, file) {
		denied = []string{own}
	}
	// What an earlier build left in its old directory is no less private for
	// no longer being read — a kv.identity there still decrypts the store — so
	// it stays denied for as long as it is there (paths.LegacyConfigDir).
	if legacy := paths.LegacyConfigDir(); legacy != "" {
		denied = append(denied, legacy)
	}
	// What of rta's own is elsewhere, file by file (paths.OwnFiles): the
	// store's key, the token file an HTTP server reads, documented in the very
	// directory a server is rooted at by default, and what a link in the
	// directories above leads to, a file of a dotfiles repository that is
	// served. ownNow follows each.
	return append(denied, paths.OwnFiles()...)
}

// Roots reports what this guard allows, for a message that has to say so.
func (g *Guard) Roots() []string {
	if g == nil {
		return nil
	}
	return append([]string(nil), g.roots...)
}

// Check reports whether raw is in bounds, as a *view.Error a surface can
// render.
//
// A nil or zero Guard allows everything: that is the CLI and the TUI, where
// there is a person who can already read their own files and for whom this
// would be an obstacle with no threat behind it.
//
// An empty value is allowed. "not given" is not a path, and refusing it would
// turn every optional path input into a required one.
func (g *Guard) Check(field, raw string) (string, *view.Error) {
	return g.check(field, raw, false, ownNow)
}

// Derived is Check for a path a handler reached from the ones it was given
// rather than received — the repository a walk upward from a directory
// found, the git directory a .git file points at, the directory a
// core.hooksPath names — which is what plugin.Request.Confine asks. The
// bounds are Check's; the refusal is worded for a caller who never sent the
// path. Check's told an agent to "use a path inside" about a git directory it
// had never named, and no argument it could send would have moved that
// directory anywhere: the repository it pointed at was inside the root, and
// what lay outside was where that repository kept itself.
func (g *Guard) Derived(field, path string) (string, *view.Error) {
	return g.check(field, path, true, ownNow)
}

// each is Bounds' Each: Derived for the many paths of one call, own asked for the first of
// them alone.
//
// Every other look at a path is taken for each of them, those that tell whether it is by now
// what own said included (denies).
func (g *Guard) each(own func() (at, names []string)) func(field, path string) (string, *view.Error) {
	own = sync.OnceValues(own)
	return func(field, path string) (string, *view.Error) {
		return g.check(field, path, true, own)
	}
}

// check is Check, and Derived where the path is derived, own being where rta's own is
// (ownNow). It is asked after the path is resolved, for the link that is made anew in between.
func (g *Guard) check(field, raw string, derived bool, own func() (at, names []string)) (string, *view.Error) {
	if g == nil || len(g.roots) == 0 || strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	shown := textclean.Address(raw)
	named := fmt.Sprintf("%q", shown)
	if derived {
		named += ", which this call reached from the path it was given,"
	}
	if remote(raw) {
		return "", view.Errorf("core.mcp.path.remote",
			"%s: %q names a remote endpoint, not a path", field, shown).
			WithHint("under a root, a path input is a local path and nothing else — a capability " +
				"that fetches what a caller names is an outbound request an agent chose the " +
				"destination of, which is the thing a root exists to bound")
	}
	abs, err := resolve(raw)
	at := &place{path: abs}
	if err != nil {
		// A loop comes with where the chain had got to, and one that lies
		// outside the roots is refused as anything there is, below: refused
		// as a loop, a link to a loop outside said what a link to a missing
		// name there did not, which is that something is there. A path of
		// too many names is, too, for a link outside may be what makes it one.
		reached := abs == ""
		for _, r := range g.roots {
			reached = reached || inside(r, at)
		}
		if reached && errors.Is(err, errTooDeep) {
			return "", view.Errorf("core.mcp.path.toolong",
				"%s: the path is longer than %d bytes, or leads more than %d directories down or through more than %d names on its way",
				field, maxBytes, maxDepth, maxNames)
		}
		if reached {
			return "",
				// Unresolvable is refused rather than allowed. The realistic cause is
				// a path so malformed that no handler could use it either, and the
				// alternative is a value that failed the check sailing past it.
				view.Errorf("core.mcp.path.unresolvable",
					"%s: cannot resolve %q", field, shown)
		}
	}
	now, names := own()
	if slices.ContainsFunc(joined(g.denied, now), func(d string) bool { return denies(d, at) }) ||
		slices.ContainsFunc(names, func(d string) bool { return within(d, abs) }) {
		return "", protected(field, named)
	}
	for _, r := range g.roots {
		if inside(r, at) {
			return abs, nil
		}
	}
	instead := "use a path inside, or "
	if derived {
		instead = "no argument names this path, so none can bring it inside; "
	}
	return "", view.Errorf("core.mcp.path.outside",
		"%s: %s is outside what this server may read (%s)",
		field, named, strings.Join(g.roots, ", ")).
		WithHint("an MCP server reads only under its roots, because there is no person here to " +
			"judge the request — " + instead + plugin.AskOperator("mcp serve --root <dir>") +
			" to serve another root")
}

// protected is the refusal of a path in rta's own state or configuration,
// named as the refusal around it names it.
func protected(field, named string) *view.Error {
	return protectedAs(fmt.Sprintf("%s: %s is rta's own state or configuration", field, named))
}

// protectedAs is that refusal, saying what message says.
func protectedAs(message string) *view.Error {
	return view.Errorf("core.mcp.path.protected", "%s", message).
		WithHint("the data directory holds the key to the secret store and the configuration " +
			"names every environment and server, and a file of theirs kept elsewhere behind a " +
			"link, in a dotfiles repository say, is theirs all the same; nothing reachable from " +
			"an agent may name either, whatever the capability would have done with it")
}

// Bounds is this guard's reach as a request carries it to a handler
// (plugin.Bounds), and a nil guard's is the zero Bounds, which opens by name.
//
// Root judges a path as Derived does — every path a handler opens through it
// was either judged already, at the boundary, or reached from one that was —
// and hands back the root it lies under with the resolved path relative to
// it. Judged again, not trusted from the boundary, because the path a handler
// holds is a name, and the point is that a name can change between two looks
// at it: this look is the one the open follows, from the root, through
// nothing that has changed since.
func (g *Guard) Bounds() plugin.Bounds {
	if g == nil || len(g.roots) == 0 {
		return plugin.Bounds{}
	}
	return plugin.Bounds{Root: g.openRoot, Refuse: g.refuser(), Each: g.each(ownNow)}
}

func (g *Guard) openRoot(path string) (*os.Root, string, error) {
	abs, verr := g.Derived("path", path)
	if verr != nil {
		return nil, "", verr
	}
	// From the deepest root the path lies under, and from the next one out
	// only where that one cannot be opened. A root drawn inside another is the
	// one the operator meant for what is under it, and it may be readable
	// where the one around it is not: os.Root goes down a directory by
	// opening it, so one the server may search but not list (mode --x) fails
	// every path under it, and the first root in --root order that held the
	// path was the one opened — the outer one, whenever it came first.
	type holding struct{ root, rel string }
	var holds []holding
	at := &place{path: abs}
	for _, r := range g.roots {
		if rel, ok := under(r, at); ok {
			holds = append(holds, holding{r, rel})
		}
	}
	inorder.By(holds, func(a, b holding) int { return len(b.root) - len(a.root) })
	var deepest error
	for _, h := range holds {
		root, err := os.OpenRoot(h.root)
		if err == nil {
			return root, h.rel, nil
		}
		if deepest == nil {
			deepest = err
		}
	}
	if deepest != nil {
		return nil, "", deepest
	}
	// Derived allowed it, so it is under a root; a root that has moved since
	// is the one way to get here, and the answer is the refusal.
	return nil, "", view.Errorf("core.mcp.path.outside", "path: %q is outside what this server may read", path)
}

// refuser is Bounds' Refuse: what a walk may not enter or open under a root,
// and what an opener may not have opened there, which is rta's own state and
// configuration, as Check refuses a path naming them.
//
// By name, and by identity as well (ownState): a walk reaches paths through
// real directories only, so the name it holds is where it is, but a
// case-insensitive volume answers to a name in any case, a hard link is a
// name anywhere for the same file, and a file moved onto a judged name is at
// that name. One call's bounds share one reading of the denied paths, taken
// when the call first asks, rather than one at every entry of a walk that
// may reach a million.
//
// Refused by identity, a path is said to be another name for the state
// rather than one reached from the path given, which it may not be — fs.hash
// asked of a hard link is refused of the very path the caller sent — and the
// words are the ones an operator needs: a file of a project refused as rta's
// state is a hard link to one, or one moved there.
func (g *Guard) refuser() func(string, fs.FileInfo) error {
	denied := sync.OnceValue(func() []string {
		now, _ := ownNow()
		return joined(g.denied, now)
	})
	own := &ownState{denied: denied, public: func() []string { return joined(g.public, publicNow()) }, seen: g.seen}
	return func(path string, info fs.FileInfo) error {
		if slices.ContainsFunc(denied(), func(d string) bool { return within(d, path) }) {
			return protected("path", fmt.Sprintf("%q, which this call reached from the path it was given,", path))
		}
		if info != nil && own.holds(info) {
			return protectedAs(fmt.Sprintf("path: %q is another name for rta's own state or configuration", path))
		}
		return nil
	}
}

// scpLike matches git's other address form, `user@host:path`, which has no
// scheme to give it away. Anchored and deliberately narrow: a host part with
// no slash in it, then a colon. A real local file called "notes@work" has no
// colon after it.
var scpLike = regexp.MustCompile(`^[A-Za-z0-9._~-]+@[A-Za-z0-9._-]+:`)

// remote reports whether a caller's "path" is really an address somewhere
// else.
//
// **Under a root, a Path input is a local path and nothing else.** That
// invariant is worth more than the two lines it costs, because without it the
// guard silently does something surprising: `resolve` treats
// "https://host/repo.git" as a relative path, joins it to the working
// directory, and hands the handler "/cwd/https:/host/repo.git" — an address
// turned into a local read of a file that does not exist. builtin/git's path
// input accepts a URL by design (it clones one in memory), so the substitution
// converted a remote clone into "not a git repository" and nobody could tell
// why.
//
// Refusing is the right half of that fix rather than passing the URL through
// unchecked. A capability that fetches whatever a caller names is an outbound
// request whose destination an agent chose — the shape a root exists to
// bound — and it is a `read` capability with no grant in front of it. On the
// CLI and the TUI there is no guard, so the URL still works for the person who
// typed it.
func remote(raw string) bool {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "://"); i > 0 && !strings.Contains(s[:i], "/") {
		return true
	}
	return scpLike.MatchString(s)
}

// maxDepth is how many directories down a path may lie, several times as many as the
// deepest of a real project, maxBytes how long it may be, which is as long as any system
// opens, and maxNames how many names it may go through on its way there, back up and
// through its links.
//
// **Nothing bounded any of them, and the caller chooses all.** Each name is asked of the disk
// by the whole path down to it, so a path costs the square of its length, and one a
// handler takes apart, to find the repository around a directory or the root above a
// file, costs its cube. A megabyte of `/a`, which one request to any capability that takes
// a path has room for, held a processor long after its caller had gone, and so did one
// line of a repository's config.
//
// The names are past what a loop of links goes through before it is told for one, but where
// it is deep.
const (
	maxDepth = 255
	maxNames = 4096
	maxBytes = 4096
)

// errTooDeep is resolve's error for a path past maxDepth, maxNames or maxBytes.
var errTooDeep = errors.New("too long, or too many names")

// limits is how far a path is followed. A loop of links never ends anywhere; the kernel
// refuses to open one past its own limit, and the number here is EvalSymlinks'.
type limits struct{ links, names, depth, bytes int }

var (
	ofCaller = limits{links: 255, names: maxNames, depth: maxDepth, bytes: maxBytes}
	// What rta opens itself is followed as far as the kernel may follow it. A link of its
	// own that leads into the roots is a caller's to lead on from there, and one led
	// through too many names for a caller's path was not taken for rta's any more, while
	// what it led to was read as the policy.
	ofRta = limits{links: 255, names: math.MaxInt, depth: math.MaxInt, bytes: math.MaxInt}
)

// resolve is follow for a path that a caller named.
func resolve(raw string) (string, error) { return follow(raw, ofCaller) }

// follow turns a string into the absolute path a handler would actually open.
//
// Symlinks are followed on the deepest part that exists, and the rest is
// joined back on. Doing it lexically would leave the obvious bypass in place:
// a symlink inside a root pointing at /etc passes a string-prefix test and
// then opens /etc. Doing it with EvalSymlinks alone would fail for every path
// that does not exist yet, which is most of the write ones.
func follow(raw string, l limits) (string, error) {
	p := ExpandTilde(strings.TrimSpace(raw))
	if !filepath.IsAbs(p) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		p = cwd + string(filepath.Separator) + p
	}

	// Component by component, resolving each one before the next is applied.
	//
	// The previous version called filepath.Abs and filepath.Clean first, and
	// that was the bug: Clean cancels ".." against the component before it,
	// *lexically*, so a directory symlink was removed from the string before
	// anything asked the filesystem about it. With root/link -> ../secrets,
	// "root/link/id_rsa" was correctly refused and
	// "root/link/../secrets/id_rsa" was allowed — and read the same bytes,
	// because the kernel resolves link first and then applies "..", arriving
	// somewhere the guard never looked. Every real directory level under a
	// root bought one more "..", so the reach was arbitrary: /etc/passwd and
	// rta's own grants.key were both reachable from a root that contained a
	// symlink.
	//
	// Doing it this way makes ".." mean what it means to the kernel — the
	// parent of wherever we actually are — and keeps the property the old
	// code was written for, that a path which does not exist yet still
	// resolves: once a component is missing, the rest accumulates lexically,
	// which is correct because a path that does not exist cannot be a symlink.
	//
	// A link is followed here, one hop at a time, rather than by
	// filepath.EvalSymlinks, because of the links EvalSymlinks cannot follow
	// to the end: one whose target is missing, or behind a directory this
	// process may not search. Those failed EvalSymlinks and were judged as
	// their own path, which is where the link sits — inside the root — while
	// a link whose target was there was judged by the target and refused. So
	// the answer said whether a file outside the roots exists, to a caller
	// who could make a link to any name it wanted to ask about. A hop's target
	// is spliced in as written, relative to the link's directory, and
	// resolved on from there like the rest of the path, so a link is judged
	// by where it points whether or not anything is there.
	//
	// What that leaves is a chain that leaves the roots and comes back: a
	// link inside to a link outside that leads back in is judged where it
	// ends, as the kernel opens it, so the answer turns on whether the outside
	// link is there. Refusing every hop outside would refuse the ordinary
	// case of that shape — a target spelled through /var or /tmp, links on
	// macOS to the resolved roots under /private — and the outside link it
	// would reveal is one pointing into the roots, which only somebody who
	// could already write outside them can make.
	out := string(filepath.Separator)
	// What is left of each path begun, the last begun being the next read: a link's target
	// goes before what follows the link, which is not taken apart, or copied, for each.
	rest := []string{p}
	hops, names, depth := 0, 0, 0
	for len(rest) > 0 {
		seg, more, ok := strings.Cut(rest[len(rest)-1], string(filepath.Separator))
		if rest = rest[:len(rest)-1]; ok {
			rest = append(rest, more)
		}
		if seg == "" || seg == "." {
			continue
		}
		if names++; names > l.names || depth >= l.depth || len(out)+1+len(seg) > l.bytes {
			return out, errTooDeep
		}
		if seg == ".." {
			out, depth = filepath.Dir(out), max(0, depth-1)
			continue
		}
		next := filepath.Join(out, seg)
		target, isLink := readLink(next)
		if !isLink {
			out = next
			depth++
			continue
		}
		// Where the chain had got to comes back with the refusal, for the
		// guard to judge as it judges any path (check).
		if hops++; hops > l.links {
			return out, fmt.Errorf("%s: too many levels of symbolic links", raw)
		}
		if filepath.IsAbs(target) {
			out, depth = string(filepath.Separator), 0
		}
		rest = append(rest, target)
	}
	return out, nil
}

// readLink reports whether path is a symbolic link, and what it holds. A
// path that cannot be looked at is not one: the rest of it is then judged
// lexically, as a path that does not exist is.
func readLink(path string) (string, bool) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", false
	}
	return target, true
}

// place is a path the guard judges, and each directory it lies in as the disk has it,
// itself included: looked at once, when the first of the dozen it is held against needs
// them, and the same for all.
type place struct {
	path   string
	looked bool
	above  []ancestor
}

type ancestor struct {
	path string
	info fs.FileInfo
}

// ancestors is what is there of p and of the directories it lies in, the deepest first.
func (p *place) ancestors() []ancestor {
	if p.looked {
		return p.above
	}
	p.looked = true
	for cur := p.path; ; {
		if info, err := os.Stat(cur); err == nil {
			p.above = append(p.above, ancestor{cur, info})
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p.above
		}
		cur = parent
	}
}

// inside reports whether p is root or under it, by name and then by identity.
//
// The name test alone is wrong on any case-insensitive filesystem, which is
// the default on macOS. Reproduced on this machine: with the data directory
// denied, `…/rta/grants.key` is refused and `…/RTA/grants.key` is allowed — and
// reads the same bytes. That is the seal key for every grant
// (internal/grant/seal.go) named by an agent that changed one letter's case.
//
// Case-folding the strings would be the obvious fix and is the wrong one: a
// path is only case-insensitive if the filesystem holding it says so, and
// that is per-volume, not per-OS. macOS ships case-sensitive APFS volumes and
// Linux mounts case-insensitive ones. So the fallback asks the filesystem
// instead of guessing: walk up the candidate's existing ancestors and compare
// each against root by file identity, which is true whatever the volume does
// with case, and is the same test os.SameFile exists for.
//
// The cheap string test stays first because it answers almost every call
// without a syscall, and it is the only thing that works when neither path
// exists yet — `--out` naming a file to create is the ordinary case.
func inside(root string, p *place) bool {
	_, ok := under(root, p)
	return ok
}

// under is inside, and where under root p lies: the path from root to it,
// "." for root itself. By identity, that is the path from the ancestor that
// is root, which on a case-insensitive volume may be spelled otherwise.
func under(root string, p *place) (string, bool) {
	if rel, ok := relWithin(root, p.path); ok {
		return rel, true
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		// Nothing on disk to compare against. The string test above is all
		// there is, and a root that does not exist protects nothing anyway.
		return "", false
	}
	for _, a := range p.ancestors() {
		if os.SameFile(a.info, rootInfo) {
			rel, err := filepath.Rel(a.path, p.path)
			return rel, err == nil
		}
	}
	return "", false
}

// unmade reports whether p is, or is under, a denied path that is not there
// yet, however its missing names are spelled.
//
// inside asks the filesystem whether two spellings are one file, and here there
// is no file to ask about: on a volume that takes capitals for small letters,
// the POLICY.YAML a call makes beside a config file is the policy.yaml rta
// reads next. The volume cannot say what it takes for what without a file being
// made on it, so the names are compared as loosely as any volume compares them
// (loose). A p that is there already is another file, since the volume has just
// said that denied is not.
func unmade(denied string, p *place) bool {
	at, missing := denied, ""
	for at != string(filepath.Separator) {
		if _, err := os.Lstat(at); err == nil {
			break
		}
		at, missing = filepath.Dir(at), filepath.Join(filepath.Base(at), missing)
	}
	rel, ok := under(at, p)
	if missing == "" || !ok {
		return false
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	if _, err := os.Lstat(filepath.Join(at, first)); err == nil {
		return false
	}
	return within(loose(missing), loose(rel))
}

// joined is a, and what of b is not in it.
func joined(a, b []string) []string {
	out := slices.Clone(a)
	for _, p := range b {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// loose is name with what a volume may not tell apart made one: an accent that
// is a letter of its own or part of the one it is on, a ligature and its
// letters, capitals and small letters. To upper case and back, because one
// capital can have two small letters, as a sigma has; the sharp s is two
// letters to APFS and has no capital in Go.
func loose(name string) string {
	folded := strings.ToLower(strings.ToUpper(norm.NFKD.String(name)))
	return strings.ReplaceAll(folded, "\u00df", "ss")
}

// within reports whether p is root or lives under it, by name alone.
//
// filepath.Rel rather than a string prefix, because "/home/user" is a prefix
// of "/home/username" and a prefix test would hand one user's files to
// another's root.
func within(root, p string) bool {
	_, ok := relWithin(root, p)
	return ok
}

func relWithin(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return "", false
	}
	return rel, rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

// ExpandTilde replaces a leading ~ with the user's home directory.
//
// Only a leading "~" or "~/": "~user" is deliberately not supported, because
// resolving another account's home is not something any input here means, and
// a file literally named "~something" in the current directory should keep
// working.
//
// The rule itself lives in pkg/plugin, exported so a plugin can apply the
// same one to its own Local path inputs; this is the host's name for it.
func ExpandTilde(p string) string { return plugin.ExpandHome(p) }
