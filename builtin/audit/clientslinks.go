package audit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/credname"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Links that lead out of a project or to a credential, in the places a client reads by itself.
//
// Git keeps a symbolic link with any target, so a repository somebody cloned can have an
// AGENTS.md that is a link to ~/.aws/credentials. A client started there takes it for its
// instructions and sends what it holds to the model, with no call for anybody to allow.
//
// **What a link leads to is never opened.** It is judged by its path, one hop at a time: at
// the end there can be a pipe that holds whoever opens it, or the credential itself.
//
// **What is inside the project is judged for a credential and for nothing else.** A repository
// links its own files to one another all the time, a CLAUDE.md to AGENTS.md. But the .env in
// it is the person's, whom git had leave it out, and the link to it came with the repository.
//
// **The directories above the project are read too**, by the clients that read them
// (aicli.Client.ReadsAbove): the one an archive was unpacked in is as much its author's, and so
// is the repository a submodule is a part of. One that is in a repository is judged by that
// one. One that is in none is the person's own, as their home directory is, where a link to
// their dotfiles is what they put there: there only a credential counts.

// linkBounds is how much of a project is looked at, and how much is said of it.
type linkBounds struct {
	// looks is how many names are read or looked up, and steps how many of those are for
	// following links, a long path counting as several: a repository can have a link that takes
	// as long to follow as all its files. No one directory has more than a quarter of the
	// first, so that one of a million names does not stand in front of the rest, and no one link
	// more than a hundredth of the second.
	looks, steps int
	// depth is how far down a directory is gone into.
	depth int
	// rows is how many links of each grade have a row of their own.
	rows int
}

// linksLookedAt is more than a directory of anybody's checkouts has, the packages of each with it.
var linksLookedAt = linkBounds{looks: 2_000_000, steps: 400_000, depth: 64, rows: 20}

// gradeLinks reports each place that a client reads by itself for a session in wd, in the
// project of it and above, and that is a link out of the repository it is in or to a
// credential.
//
// It has no edit to offer (agentReport.addFix). Removing one takes away a file somebody may
// have meant to share between their projects, and copying what is at its end into the project
// is the harm itself: which of the two it is, the person says.
//
// The walk of the project puts every link of it in notes as well, unless that is nil: whoever
// wants them has no walk of their own.
//
// The error is that of a run that was called off, which has nothing to report.
func gradeLinks(ctx context.Context, r *agentReport, of homePlaces, wd string, notes *linkNotes) error {
	walks := linkWalks(ctx, of, wd, linksLookedAt)
	if len(walks) > 0 && !walks[0].named && notes != nil {
		walks[0].notes, notes.root, notes.wd = notes, walks[0].root, walks[0].wd
	}
	var links []linkOut
	for _, w := range walks {
		w.walk()
		links = append(links, w.found()...)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	inorder.By(links, worstLink)
	had, rest := map[string]int{}, map[string]string{}
	for _, l := range links {
		status := l.status()
		if had[status]++; had[status] <= linksLookedAt.rows {
			r.Add(grpAgentFiles, l.in.shown(l.at), status, l.in.says(l), refLinkFollowing)
			r.InFile(l.file())
		} else {
			rest[status] = cmp.Or(rest[status], l.file())
		}
	}
	for _, of := range []struct{ status, each string }{{findings.Fail, "to where credentials are kept, "}, {findings.Warn, ""}} {
		if more := had[of.status] - linksLookedAt.rows; more > 0 {
			r.Findings = append(r.Findings, findings.Finding{Group: grpAgentFiles, Check: "links", Status: of.status, Ref: refLinkFollowing, Count: more,
				Detail: fmt.Sprintf("and %d more like the ones above, %sfrom a place a client reads; remove the ones you did not expect", more, of.each),
				// The first of them, since a code host takes no result without a file.
				File: rest[of.status]})
		}
	}
	for _, w := range walks {
		w.sayUnseen(r)
	}
	return nil
}

// linkWalks are the walks for a session in wd: of its project, where it is in one, and of the
// directories above that or, without one, from wd up.
func linkWalks(ctx context.Context, of homePlaces, wd string, bounds linkBounds) []*linkWalk {
	wd, err := filepath.EvalSymlinks(wd)
	if err != nil {
		return nil
	}
	project := newLinkWalk(ctx, of, wd, bounds)
	if project == nil {
		return linksAbove(ctx, of, wd, nil, bounds)
	}
	return append([]*linkWalk{project}, linksAbove(ctx, of, filepath.Dir(project.root), project, bounds)...)
}

// linksAbove are walks of dir and of each directory above it, up to the home directory, or to
// the root for one that is not in it: by the names of the places that are read there, and
// nothing else of them. What they look at, they look at together.
//
// A project is as large as git has it to every client, and git tracks a .hg as any other name. So
// up to the first directory of a git repository all that is read of a project is read, whatever
// else has marked the one the session is in, and past it what is read above one.
func linksAbove(ctx context.Context, of homePlaces, dir string, project *linkWalk, bounds linkBounds) []*linkWalk {
	if project != nil && project.root == "/" {
		return nil
	}
	var walks []*linkWalk
	left, steps := bounds.looks, bounds.steps
	session := dir
	if project != nil {
		session = project.root
	}
	ofGit := markedBy(os.Lstat, session, kinDirs[:1])
	for {
		w := linkWalkOf(ctx, of, bounds)
		w.left, w.steps, w.named, w.above = &left, &steps, true, project != nil || len(walks) > 0
		w.places = placesRead(func(c *aicli.Client) []string {
			if w.above && !isUnder(ofGit, dir) {
				return c.ReadsAbove
			}
			return c.Reads
		})
		root := repositoryOf(w.lstat, dir)
		if root == "" || w.isOwn(root) {
			root, w.own = dir, true
		}
		if !namesHosts(dir) {
			w.at(root, dir)
			walks = append(walks, w)
		}
		up := filepath.Dir(dir)
		if up == dir || w.isHome(dir) {
			return walks
		}
		dir = up
	}
}

// linkOut is a link that leads out of the repository it is in, or to a credential.
type linkOut struct {
	in *linkWalk
	at string  // where it is, by the names of the directories it is really in
	by readers // whose reading it is
	// loaded are the ones of by that read it without a skill being called for.
	loaded readers
	to     string // what it leads to, a name on the way where that is where a credential is kept
	// kept says that a credential is kept there, inside that it is a file of the repository,
	// kin that it is git's own and no file, gone that nothing is there, and endless that it was
	// not followed to its end.
	kept, inside, kin, gone, endless bool
	// apart is the directory on the way that has the names behind it say nothing of where it
	// leads (isApart, isVolumeName), "" for none.
	apart string
}

// file is l as its repository names it (findings.Finding.File): the link itself, which is what
// is to be taken away, and not what it leads to. "" for one that is not of the project: in a
// directory above it, or in a repository inside of it, as a submodule is. A path from the root of
// that one, or of none, would be taken for a file of this one, which may have one of that name.
func (l linkOut) file() string {
	root := l.in.root
	if l.in.above || l.in.own || !isUnder(root, l.at) {
		return ""
	}
	if of := repositoryOf(l.in.lstat, filepath.Dir(l.at)); of != root && isUnder(root, of) {
		return ""
	}
	rel, _ := filepath.Rel(root, l.at)
	return filepath.ToSlash(rel)
}

func (l linkOut) status() string {
	if l.kept {
		return findings.Fail
	}
	return findings.Warn
}

// worstLink orders links, the ones to a credential first.
func worstLink(a, b linkOut) int {
	if a.kept != b.kept {
		if a.kept {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.at, b.at)
}

// says is what a row has of l: what it leads to in front, since that is what is left of a row where
// there is little room. That it can go to the model and not that it does: a client may ask before
// it follows one, as Claude Code does for some.
func (w *linkWalk) says(l linkOut) string {
	whose, repository := "this project", "this repository"
	if w.above {
		whose, repository = "the repository it is in", "the repository it is in"
	}
	what := "a link to " + w.shown(l.to)
	switch {
	case l.endless:
		what += ", and on from there by more links than rta follows"
	case isVolumeName(l.apart):
		what += ", which goes by a name that macOS has for the root directory"
	case l.apart != "":
		what += ", which leads somewhere else for each program that follows it"
	case w.own:
	case l.kin:
		what += ", which version control keeps for itself"
	case l.inside && isUnder(w.root, l.to):
		what += ", in " + whose
	case l.inside:
		what += ", in another directory of " + repository
	default:
		what += ", outside " + whose
	}
	if l.kept {
		what += ", where credentials are kept"
	}
	if l.gone {
		what += ", and nothing is there now"
	}
	if w.above {
		what += ", in " + w.shown(w.wd) + ", a directory above this one"
	}
	return what + " — " + l.readers() + "; remove the link if you did not expect it"
}

// readers is who reads l, and when.
func (l linkOut) readers() string {
	var loads, calls []string
	for i, c := range aicli.Clients() {
		switch bit := readers(1) << i; {
		case l.loaded&bit != 0:
			loads = append(loads, c.Label)
		case l.by&bit != 0:
			calls = append(calls, c.Label)
		}
	}
	do := func(labels []string) string {
		if len(labels) == 1 {
			return labels[0] + " reads this"
		}
		return format.And(labels) + " read this"
	}
	const onCall = " when a skill is called for"
	var who string
	switch {
	case len(calls) == 0:
		who = do(loads) + " place unasked"
	case len(loads) == 0:
		who = do(calls) + onCall
	default:
		who = do(loads) + " place unasked, " + format.And(calls) + onCall
	}
	if len(loads)+len(calls) == 1 {
		return who + ", and what it reads can go to the model"
	}
	return who + ", and what they read can go to the model"
}

// shown is path as a row has it: the names in it are the repository's.
func (w *linkWalk) shown(path string) string {
	for _, home := range w.homes {
		if short := plugin.ShortHome(path, home); short != path {
			path = short
			break
		}
	}
	return textclean.Name(format.Clip(path, maxLinkShown))
}

// readers is a set of clients, a bit for each by its place in aicli.Clients.
type readers uint64

// readPlace is one name on the way to the places clients read (aicli.Client.Reads): the names
// that go on from it, and who reads everything under it.
type readPlace struct {
	name  string
	id    int
	next  map[string]*readPlace // by foldName
	under readers
	// any is everybody who reads something at it or further on, which is who a link that has
	// this name is followed by.
	any readers
	// underLoaded and anyLoaded are the ones of both that read it without a skill being called
	// for.
	underLoaded, anyLoaded readers
}

// placesRead is the first name of every place that reads has of a client.
func placesRead(reads func(*aicli.Client) []string) *readPlace {
	top, ids := &readPlace{}, 0
	for i, c := range aicli.Clients() {
		bit := readers(1) << i
		for _, read := range reads(c) {
			var loaded readers
			if !aicli.OnCall(read) {
				loaded = bit
			}
			at, dir := strings.CutSuffix(read, "/")
			p := top
			p.any |= bit
			for name := range strings.SplitSeq(at, "/") {
				next := p.next[foldName(name)]
				if next == nil {
					ids++
					next = &readPlace{name: name, id: ids}
					if p.next == nil {
						p.next = map[string]*readPlace{}
					}
					p.next[foldName(name)] = next
				}
				p = next
				p.any |= bit
				p.anyLoaded |= loaded
			}
			if dir {
				p.under |= bit
				p.underLoaded |= loaded
			}
		}
	}
	return top
}

// foldName is name as a disk that takes capitals for small letters looks it up. macOS's does
// so as Unicode has it, where one letter can stand for two: a repository with one that looks
// like nothing on Linux has the client's own directory on a Mac.
func foldName(name string) string { return strings.ToLower(foldedLetters.Replace(name)) }

var foldedLetters = strings.NewReplacer("\u00df", "ss", "\u1e9e", "ss", "\u017f", "s", "\ufb00", "ff", "\ufb01", "fi", "\ufb02", "fl",
	"\ufb03", "ffi", "\ufb04", "ffl", "\ufb05", "st", "\ufb06", "st")

// linkDir is a directory to look for links in.
type linkDir struct {
	path string
	// on are the places whose names lead here, and under who reads everything in it, loaded
	// being the ones of them that do without a skill being called for. There can be several: a
	// skill has its own .claude, and a link gives a directory a name that it does not have
	// where it is.
	on            []*readPlace
	under, loaded readers
	// alias says that only a link led here, by whose name on and under are, so that what
	// has none of a place's names is not looked at by them. As a directory of the project it
	// comes up by itself, and the places start anew in every one of those.
	alias bool
	// named says that it is looked at for the names of on alone, and not listed.
	named bool
	// vendored says that it is in what a package manager put there.
	vendored bool
	// skill is how far into a directory of skills it is, and tools that it is in what one of
	// them has for its own programs and not for the model: its packages, or the Python it is
	// run with.
	skill int
	tools bool
	depth int
}

const (
	ofSkills = 1 + iota // the directory they are in
	aSkill              // the one of a skill
	inASkill            // one in that, however far down
)

// key tells d from the same directory come to by another place's name.
func (d linkDir) key() string {
	key := fmt.Sprint(d.path, "\x00", d.alias, d.under, d.loaded, d.skill, d.tools)
	for _, p := range d.on {
		key += fmt.Sprint(" ", p.id)
	}
	return key
}

// readBy is everybody who reads something here or further on, and loaded the ones of them that
// do without a skill being called for.
func (d linkDir) readBy() (by, loaded readers) {
	by, loaded = d.under, d.loaded
	for _, p := range d.on {
		by |= p.any
		loaded |= p.anyLoaded
	}
	return by, loaded
}

func (d linkDir) isRead() bool {
	by, _ := d.readBy()
	return by != 0
}

// linkWalk looks through one project, or by name in one directory above it, for links that lead
// out of its repository or to a credential.
type linkWalk struct {
	ctx    context.Context
	bounds linkBounds
	// root is the repository's first directory and wd the one it is looked at from, each with
	// its links resolved.
	root, wd string
	// named says that only the names of places are looked for, and only in wd. above, that wd is
	// above the directory of the session, and own, that it is in no repository, and so the
	// person's.
	named, above, own bool
	// kin are the directories git keeps the things of this checkout and of its repository in,
	// and shared is the second, by which another checkout of it is told; "" for one that only
	// says whose it is.
	kin    []string
	shared string
	homePlaces
	// amid says that the root itself is in one of keeps.
	amid bool
	// known are the directories a path is told by, whatever names it has for them.
	known []knownDir
	// hosts are the ones that the repository and the person's home directory are on, which are
	// called already.
	hosts  []string
	places *readPlace

	// next are the directories left to look in: the ones a client reads, the others, what version
	// control put there, and last what a package manager did.
	next [4][]linkDir
	seen map[string]bool
	out  map[string]*linkOut
	// left and steps are what is left of the ones of bounds.
	left, steps *int
	// now is the directory that is looked in.
	now linkDir
	// stopped is why the walk ended before it had seen everything, passed why it did where all
	// that was left is what a package manager put there, and shut the directories it could not
	// list.
	stopped, passed []string
	shut            []string
	// notes takes down where each link leads, nil where nobody asked for that.
	notes *linkNotes

	readlink func(string) (string, error)
	lstat    func(string) (fs.FileInfo, error)
}

type knownDir struct {
	path string
	info fs.FileInfo
}

// homePlaces are what every walk goes by of the person's machine. A run has as many walks as there
// are directories above its session, and looks these up once for all of them.
type homePlaces struct {
	env aicli.Env
	// reads is what the run has read of the links on the way to files.
	reads *linkReads
	// homes are the names of the person's home directory, and clients the directories in it
	// that are a client's own.
	homes, clients []string
	// signIns are what the clients keep what they are signed in with in, and keeps those and
	// the places in the home directory that other tools keep a credential in: by each of homes
	// and as foldName has them.
	signIns, keeps []string
}

func homePlacesOf(env aicli.Env, reads *linkReads) homePlaces {
	of := homePlaces{env: env, reads: reads, homes: reads.spellings(env.Home), clients: reads.clientDirs(aicli.Env{Home: env.Home})}
	for _, home := range of.homes {
		env := env
		env.Home = home
		for _, file := range aicli.SignIns(env) {
			for _, dir := range reads.spellings(filepath.Dir(file)) {
				of.signIns = append(of.signIns, foldName(filepath.Join(dir, filepath.Base(file))))
			}
		}
		for _, at := range credname.HomeLocations() {
			of.keeps = append(of.keeps, foldName(filepath.Join(home, at)))
		}
	}
	of.keeps = append(of.keeps, of.signIns...)
	return of
}

// newLinkWalk is a walk of the project that wd is in: the repository of it, or wd itself
// outside one; nil when that is no project but the person's own home directory, or a
// client's in it.
func newLinkWalk(ctx context.Context, of homePlaces, wd string, bounds linkBounds) *linkWalk {
	wd, err := filepath.EvalSymlinks(wd)
	if err != nil {
		return nil
	}
	w := linkWalkOf(ctx, of, bounds)
	w.places = placesRead(func(c *aicli.Client) []string { return c.Reads })
	w.clients = of.reads.clientDirs(of.env)
	root := repositoryOf(w.lstat, wd)
	if root == "" || w.isOwn(root) {
		if w.isOwn(wd) || slices.ContainsFunc(w.clients, func(dir string) bool { return isUnder(dir, wd) }) {
			return nil
		}
		root = wd
	}
	// Where a client's variables put its directory is not left out of the walk: one that is
	// in the project has the repository's files in it.
	w.clients = of.clients
	w.at(root, wd)
	return w
}

// linkWalkOf is a walk of nothing yet, with what every one has of this machine.
func linkWalkOf(ctx context.Context, of homePlaces, bounds linkBounds) *linkWalk {
	return &linkWalk{ctx: ctx, bounds: bounds, left: &bounds.looks, steps: &bounds.steps, homePlaces: of,
		seen: map[string]bool{}, out: map[string]*linkOut{}, readlink: of.reads.link, lstat: os.Lstat}
}

// at has w look from wd, in the repository or the directory root.
func (w *linkWalk) at(root, wd string) {
	w.root, w.wd = root, wd
	own, shared := w.reads.gitDirsOf(root)
	w.shared = shared
	for _, dir := range []string{own, shared} {
		if dir != "" && !slices.Contains(w.kin, dir) {
			w.kin = append(w.kin, dir)
		}
	}
	w.amid = w.isCredential(root, true)
	for _, dir := range append([]string{root}, w.homes...) {
		if host := hostOf(dir); host != "" {
			w.hosts = append(w.hosts, host)
		}
	}
	for _, dir := range []string{root, w.homes[0]} {
		if info, err := os.Stat(dir); err == nil {
			w.known = append(w.known, knownDir{dir, info})
		}
	}
}

// clientDirs are clientsDirs, by each spelling.
func (l *linkReads) clientDirs(env aicli.Env) []string {
	own := clientsDirs(env)
	dirs := make([]string, 0, 2*len(own))
	for _, dir := range own {
		dirs = append(dirs, l.spellings(dir)...)
	}
	return dirs
}

// isOwn reports whether dir is the person's own and so no project: the home directory or one
// above it, or a client's.
func (w *linkWalk) isOwn(dir string) bool {
	return slices.Contains(w.clients, dir) || w.isHome(dir) ||
		slices.ContainsFunc(w.homes, func(home string) bool { return isUnder(dir, home) })
}

func (w *linkWalk) isHome(dir string) bool {
	return slices.ContainsFunc(w.homes, func(home string) bool { return dir == home || w.reads.sameFile(dir, home) })
}

// isKin reports whether name is one of kinDirs.
func isKin(name string) bool { return slices.Contains(kinDirs, foldName(name)) }

// gitDirsOf are the directory that git keeps the things of the checkout in dir in, and the
// one it keeps the repository in. Of a checkout whose .git is a file, only what git's own file
// says of it as well counts, which it says of a linked worktree: what is in the first alone can
// be anybody's word. "" for the rest, and for a .git that is a link, which git makes none of.
//
// The first is there without the second for a file that names a directory beside it, as one in
// front of a bare repository does. It has nothing that is outside count as inside.
func (l *linkReads) gitDirsOf(dir string) (own, repository string) {
	dot := filepath.Join(dir, ".git")
	info, err := os.Lstat(dot)
	switch {
	case err != nil || info.Mode()&fs.ModeSymlink != 0:
		return "", ""
	case info.IsDir():
		own = l.spellings(dot)[0]
		return own, own
	}
	if repository = l.worktreeOf(dot); repository != "" {
		return l.spellings(l.gitDirNamed(dot))[0], l.spellings(repository)[0]
	}
	if own = l.gitDirNamed(dot); own == "" || own == dir || !isUnder(dir, own) {
		return "", ""
	}
	return own, ""
}

// walk looks through the project, the directories that wd is in first, by the names they have
// from the first one on.
func (w *linkWalk) walk() {
	if w.named {
		w.enter(linkDir{path: w.wd, on: []*readPlace{w.places}, alias: true, named: true})
	} else {
		dir := linkDir{path: w.root}
		w.enter(dir)
		for _, down := range dirsDown(w.root, w.wd)[1:] {
			dir = w.down(dir, filepath.Base(down))
			w.enter(dir)
		}
	}
	for {
		i := slices.IndexFunc(w.next[:], func(dirs []linkDir) bool { return len(dirs) > 0 })
		if i < 0 {
			return
		}
		w.now, w.next[i] = w.next[i][0], w.next[i][1:]
		if !w.look(0) {
			return
		}
		w.visit(w.now)
	}
}

// Why a walk ended before it had seen everything, as the beginning of a sentence on a directory.
// Each is something of the directory's own, for whoever has it to put right.
const (
	tooManyNames = "more names than rta looks through"
	tooManyInOne = "more names in one directory than rta looks through"
	tooManySteps = "links that take longer to follow than rta gives them"
	tooDeep      = "directories further down than rta goes"
)

// stop has the report say why not everything was seen, vendored being whether what was not is what a
// package manager put there. That is looked at last, so the rest was: an ordinary project can have
// more of it than anybody looks through, and nobody can put that right.
func (w *linkWalk) stop(why string, vendored bool) {
	list := &w.stopped
	if last := len(w.next) - 1; vendored && !slices.ContainsFunc(w.next[:last], func(dirs []linkDir) bool { return len(dirs) > 0 }) {
		list = &w.passed
	}
	if !slices.Contains(*list, why) {
		*list = append(*list, why)
	}
}

// look takes n from what is left to look at, and reports whether there was anything left. A
// run that was called off has nothing left, and is not one that stopped.
func (w *linkWalk) look(n int) bool {
	switch {
	case w.ctx.Err() != nil:
		*w.left = 0
	case *w.steps <= 0:
		// Those, no package manager makes.
		w.stop(tooManySteps, false)
	case *w.left <= 0:
		w.stop(tooManyNames, w.now.vendored)
	default:
		*w.left -= n
		return true
	}
	return false
}

// sayUnseen has r say what w did not see. It is the repository's own content that kept it from
// that, so a report without it would be ok for the one that has the most to hide.
func (w *linkWalk) sayUnseen(r *agentReport) {
	in := " in this project"
	if w.named {
		in = " in what a client reads of " + w.shown(w.wd)
	}
	if len(w.stopped) > 0 {
		r.AddFailed(grpAgentFiles, "links", findings.Warn, format.And(w.stopped)+in+
			", so not all of it was looked at for links out of it or to a credential", findings.Reference{})
	}
	if len(w.passed) > 0 {
		r.Add(grpAgentFiles, "links", findings.Info, format.And(w.passed)+in+", so not everything in its node_modules was looked at for links — "+
			"the rest of it was, before that", findings.Reference{})
	}
	if len(w.shut) > 0 {
		names := make([]string, len(w.shut))
		for i, dir := range w.shut {
			names[i] = w.shown(dir)
		}
		r.AddFailed(grpAgentFiles, "links", findings.Warn, firstFew(names)+" can be gone into and not listed, so what is there was not looked at for links"+
			" — whoever has the name of a file there can read it", findings.Reference{})
	}
}

// found are the links there is something to say of, the ones to a credential first.
func (w *linkWalk) found() []linkOut {
	out := make([]linkOut, 0, len(w.out))
	for _, l := range w.out {
		out = append(out, *l)
	}
	inorder.By(out, worstLink)
	return out
}

// down is the directory called name in d, or a link of that name.
func (w *linkWalk) down(d linkDir, name string) linkDir {
	next := linkDir{path: filepath.Join(d.path, name), under: d.under, loaded: d.loaded, alias: d.alias, depth: d.depth + 1,
		vendored: d.vendored || name == "node_modules", tools: d.tools}
	if d.skill > 0 {
		next.skill = min(d.skill+1, inASkill)
	}
	for _, p := range w.on(d) {
		if at := p.next[foldName(name)]; at != nil {
			next.on = append(next.on, at)
			next.under |= at.under
			next.loaded |= at.underLoaded
			if at.under != at.underLoaded {
				next.skill = max(next.skill, ofSkills)
			}
		}
	}
	next.named = d.named && next.under == 0
	next.tools = next.tools || next.skill == inASkill && name == "node_modules"
	return next
}

// on is d.on, with the first names of every place in a directory of the project.
func (w *linkWalk) on(d linkDir) []*readPlace {
	if d.alias {
		return d.on
	}
	return append([]*readPlace{w.places}, d.on...)
}

// isStore reports whether the directory at path is what version control keeps its own in. Git
// tracks no .git, so none is a stranger's. It tracks a .hg as any other name, so that is one
// where there is no git, and is looked in where there is, in the first directory or above.
func (w *linkWalk) isStore(path string) bool {
	name := foldName(filepath.Base(path))
	if name == kinDirs[0] {
		return true
	}
	return filepath.Dir(path) == w.root && isKin(name) && markedBy(w.lstat, w.root, kinDirs[:1]) == ""
}

// enter has d looked in, unless it is version control's or a client's own, or was.
func (w *linkWalk) enter(d linkDir) {
	// A session in a package has that for its project.
	d.vendored = d.vendored && d.path != w.wd
	if w.isStore(d.path) || !w.own && slices.Contains(w.clients, d.path) || d.alias && !d.isRead() {
		return
	}
	if d.depth > w.bounds.depth {
		w.stop(tooDeep, d.vendored)
		return
	}
	// By its own name a directory is come to once, where the one it is in is listed, but for the ones
	// that the session is in. There can be a million of them, and to have each here is what an audit
	// would take the most memory for.
	if d.alias || isUnder(d.path, w.wd) {
		key := d.key()
		if w.seen[key] {
			return
		}
		w.seen[key] = true
	}
	queue := 1
	switch {
	case isUnder(d.path, w.wd):
		queue = 0
	case d.vendored:
		queue = 3
	case filepath.Dir(d.path) == w.root && isKin(filepath.Base(d.path)):
		queue = 2
	case d.isRead():
		queue = 0
	}
	w.next[queue] = append(w.next[queue], d)
}

// visit looks at what is in d. Then at each name a place would have here and none of the ones
// listed is: because d is not listed, past the end of what is listed of a very large directory,
// or because the disk takes for the same name what foldName does not.
func (w *linkWalk) visit(d linkDir) {
	d.tools = d.tools || d.skill == inASkill && w.isVirtualEnv(d.path)
	missed := map[string]string{}
	named := func() {
		for _, p := range w.on(d) {
			for folded, next := range p.next {
				missed[folded] = next.name
			}
		}
	}
	if d.isRead() || isUnder(d.path, w.wd) {
		named()
	}
	if !d.named && !w.list(d, missed) {
		w.shut = append(w.shut, d.path)
		named()
	}
	for _, name := range slices.Sorted(maps.Values(missed)) {
		if !w.look(1) {
			return
		}
		if info, err := w.lstat(filepath.Join(d.path, name)); err == nil {
			w.meet(d, name, info.Mode().Type())
		}
	}
}

// list meets every name in d and takes it out of missed. It reports false for a directory that
// can be gone into and not listed: a client that has the name of a file there, from another
// file or from what the client itself looks for, reads it. One that can be neither says
// nothing, since there what this account cannot read its clients cannot either.
func (w *linkWalk) list(d linkDir, missed map[string]string) bool {
	// Not by its name alone: a pipe that has taken the place of a directory since it was
	// listed holds an open that does not say it wants a directory.
	dir, err := os.OpenFile(d.path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		_, inside := w.lstat(d.path + "/.")
		return !errors.Is(err, fs.ErrPermission) || inside != nil
	}
	defer func() { _ = dir.Close() }()
	for room := w.bounds.looks / 4; ; {
		entries, err := dir.ReadDir(256)
		for _, entry := range entries {
			w.meet(d, entry.Name(), entry.Type())
			if len(missed) > 0 {
				delete(missed, foldName(entry.Name()))
			}
		}
		if err != nil || !w.look(len(entries)) {
			return true
		}
		if room -= len(entries); room <= 0 {
			w.stop(tooManyInOne, d.vendored)
			return true
		}
	}
}

// meet is one name in d, of which only a directory and a link can lead anywhere.
func (w *linkWalk) meet(d linkDir, name string, kind fs.FileMode) {
	switch kind {
	case fs.ModeDir:
		w.enter(w.down(d, name))
	case fs.ModeSymlink:
		w.follow(w.down(d, name))
	}
}

// follow has the link that link is judged by where it leads, when a client reads it or
// something through it, and a directory of the repository that it leads to looked in by the
// link's name.
func (w *linkWalk) follow(link linkDir) {
	by, loaded := link.readBy()
	if by == 0 {
		w.note(link.path)
		return
	}
	if had := w.out[link.path]; had != nil {
		had.by |= by
		had.loaded |= loaded
		return
	}
	before := *w.left
	l, dir := w.judge(link)
	*w.steps -= before - *w.left
	switch {
	case !w.look(0):
	case !l.kept && (w.own || l.inside):
		if dir {
			link.path, link.alias = l.to, true
			w.enter(link)
		}
	case !l.kept && !l.endless && (isUnder("/nix/store", l.to) || w.isTool(link, l.to, dir)):
	default:
		l.by, l.loaded = by, loaded
		w.out[link.path] = &l
	}
}

// judge is where link leads, whether that is a directory, and what there is to say of it.
func (w *linkWalk) judge(link linkDir) (l linkOut, dir bool) {
	l, way := w.leads(link.path)
	if w.notes != nil {
		w.notes.add(l)
	}
	dir = !l.endless && l.apart == "" && w.isDir(l.to)
	for _, name := range append([]string{l.to}, way...) {
		if w.isCredential(name, dir) || dir && link.under != 0 && w.holdsCredentials(name) {
			l.kept, l.to = true, name
			break
		}
	}
	if !l.endless && l.apart == "" {
		l.inside, l.kin = w.isInside(l.to)
	}
	return l, dir
}

// isAway reports whether looking path up can call a host that is not called already.
func (w *linkWalk) isAway(path string) bool {
	return callsAHost(path) && !slices.Contains(w.hosts, hostOf(path))
}

// isDir reports whether there is a directory at path, where asking calls no host.
func (w *linkWalk) isDir(path string) bool {
	if w.isAway(path) {
		return false
	}
	info, err := w.lstat(path)
	return err == nil && info.IsDir()
}

// isTool reports whether link, which leads out to to, is in what a skill has for its programs, where
// a package manager makes many, or is a virtual environment's to the Python it was made with. What
// is there is for programs and not for the model, but for a SKILL.md, which is one in any directory
// under a client's own.
func (w *linkWalk) isTool(link linkDir, to string, dir bool) bool {
	name := filepath.Base(link.path)
	if _, loaded := link.readBy(); link.tools && loaded == 0 && foldName(name) != "skill.md" {
		return true
	}
	bin := filepath.Dir(link.path)
	return !dir && isPython(name) && isPython(filepath.Base(to)) && filepath.Base(bin) == "bin" && w.isVirtualEnv(filepath.Dir(bin))
}

// isPython reports whether name is that of a Python interpreter: python, python3, python3.13.
func isPython(name string) bool {
	version, is := strings.CutPrefix(name, "python")
	return is && strings.Trim(version, "0123456789.") == ""
}

// isVirtualEnv reports whether dir is a virtual environment of Python's, which has a file that
// says so.
func (w *linkWalk) isVirtualEnv(dir string) bool {
	w.look(1)
	info, err := w.lstat(filepath.Join(dir, "pyvenv.cfg"))
	return err == nil && info.Mode().IsRegular()
}

// leads is where the link at path leads, every link on the way resolved as the kernel does,
// the parent of a link being where it leads and not where it is. What is not there is gone on
// from by its name, so that a link is judged by where it points whether or not anything is
// there yet: a repository's build makes the directory that its links go through.
//
// way are the names it has for that before the last one, since a credential is one by each of
// them: ~/.netrc is where it is a link to a file of dotfiles that nothing else tells.
func (w *linkWalk) leads(path string) (l linkOut, way []string) {
	l.in, l.at = w, path
	at, rest := filepath.Dir(path), []string{filepath.Base(path)}
	been := map[string]bool{}
	before := *w.left
	for len(rest) > 0 && w.look(1) {
		if before-*w.left > w.bounds.steps/100 || len(been) > maxLinkHops {
			l.endless, l.to = true, append(way, path)[0]
			return l, way
		}
		name := rest[0]
		rest = rest[1:]
		if name == "." {
			continue
		}
		if name == ".." {
			at = filepath.Dir(at)
			continue
		}
		next := filepath.Join(at, name)
		if isApart(next) || isVolumeName(next) {
			l.apart, l.to = next, strings.Join(append([]string{next}, rest...), "/")
			return l, way
		}
		if w.isAway(next) {
			at = next
			continue
		}
		target, err := w.readlink(next)
		if err != nil {
			l.gone = l.gone || errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
			at = next
			continue
		}
		here := next
		if filepath.IsAbs(target) {
			at = "/"
		}
		rest = append(strings.FieldsFunc(target, func(r rune) bool { return r == '/' }), rest...)
		spelled := strings.Join(rest, "/")
		way = append(way, filepath.Join(at, spelled))
		state := at + "\x00" + spelled
		w.look(len(state) / 32)
		if been[state] {
			// Round and round, and nowhere else than here.
			at, rest = here, nil
			break
		}
		been[state] = true
		if len(state) > maxLinkPath {
			l.endless, l.to = true, way[0]
			return l, way
		}
	}
	l.to = w.asKnown(at)
	return l, way
}

// isApart reports whether path leads somewhere else for each program that looks it up, which
// says nothing of where it leads a client: what Linux has of the program itself or of one by its
// number, and the files a program has open.
func isApart(path string) bool {
	low := foldName(path)
	if low == "/dev/fd" {
		return true
	}
	of, isProc := strings.CutPrefix(low, "/proc/")
	return isProc && (of == "self" || of == "thread-self" || strings.Trim(of, "0123456789") == "")
}

// asKnown is path by the name this walk has for the directory it is in, the project's or the
// person's home directory, whatever other name leads to it: macOS has every one of them under
// /System/Volumes/Data as well, which no link says, and takes them in capitals.
func (w *linkWalk) asKnown(path string) string {
	if isUnder(w.root, path) || w.isAway(path) {
		return path
	}
	for up := path; w.look(1); up = filepath.Dir(up) {
		if info, err := w.lstat(up); err == nil {
			for _, dir := range w.known {
				if os.SameFile(info, dir.info) {
					return filepath.Join(dir.path, strings.TrimPrefix(path, up))
				}
			}
		}
		if up == "/" {
			break
		}
	}
	return path
}

// isCredential reports whether at is where a credential is kept, as the rest of rta tells one
// by its path (internal/credname), or where a client keeps its own. As foldName has it as well,
// since macOS finds ~/.AWS.
//
// A directory is one by where it is and not by its name, and so is asked for as a file in it
// is: a skill called credentials is about them. And a file of a project that is itself among
// credentials, one in ~/.password-store, is one by its name and not by where the project is.
func (w *linkWalk) isCredential(at string, dir bool) bool {
	low := foldName(fromRoot(at))
	if w.amid && isUnder(w.root, at) {
		low = strings.TrimPrefix(low, foldName(w.root))
	}
	if slices.ContainsFunc(w.signIns, func(file string) bool { return aicli.Within(file, low) }) {
		return true
	}
	names := []string{low}
	for _, home := range w.homes {
		names = append(names, plugin.ShortHome(low, foldName(home)))
	}
	return slices.ContainsFunc(names, func(name string) bool {
		if dir {
			name = path.Join(name, "file")
		}
		return credname.Path(name)
	})
}

// holdsCredentials reports whether the directory at path has a place under it that credentials
// are kept in, for whoever reads all of it: ~/.claude has a sign-in in it, and a project whose
// own .claude is a link there has a client read the commands of it and not that.
func (w *linkWalk) holdsCredentials(path string) bool {
	low := foldName(fromRoot(path))
	return slices.ContainsFunc(w.keeps, func(at string) bool { return isUnder(low, at) })
}

// isInside reports whether what is at path is a file of the repository, and whether it is what
// git keeps for itself, which is none, whatever the directory is called. A repository is one in
// every checkout of it that git made. A submodule is another one.
func (w *linkWalk) isInside(path string) (inside, kin bool) {
	kin = slices.ContainsFunc(w.kin, func(dir string) bool { return isUnder(dir, path) })
	in := w.root
	if !isUnder(in, path) {
		if in = w.checkoutOf(path); in == "" {
			return false, kin
		}
	}
	rel, _ := filepath.Rel(in, path)
	kin = kin || slices.ContainsFunc(strings.Split(rel, "/"), isKin)
	return !kin, kin
}

// checkoutOf is the first directory of the other checkout of this repository that path is in;
// "" for none.
func (w *linkWalk) checkoutOf(path string) string {
	if w.shared == "" || w.isAway(path) || !w.look(1+strings.Count(path, "/")) {
		return ""
	}
	dir := repositoryOf(w.lstat, path)
	if dir == "" || w.isOwn(dir) {
		return ""
	}
	if _, shared := w.reads.gitDirsOf(dir); shared != w.shared {
		return ""
	}
	return dir
}
