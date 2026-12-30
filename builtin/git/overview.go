package git

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// detailLogLimit bounds the log section of the detailed overview — enough
// recent history to be useful, short enough to stay one screen, the same
// reasoning builtin/sys's detailTopN uses for its own top-processes section.
const detailLogLimit = 10

func overviewCapability() plugin.Capability {
	return plugin.Capability{
		ID:           "git.overview",
		Title:        "Repository",
		Summary:      "Branch, working-tree state and the latest commit, at a glance",
		Safety:       plugin.Read,
		HostSpecific: true,
		Idempotent:   true,
		Detailed:     true,
		Description: "A one-line answer to \"what state is this repository in\": a verdict (warn when a " +
			"merge or rebase is half done, paths are unmerged or the upstream is gone), which repository " +
			"it is, by its path, or by its name alone on a dashboard tile and to an agent, which branch is " +
			"checked out (or that HEAD is detached), with what git is in the middle of doing to it, what it " +
			"tracks as the last fetch left it, with that fetch's age once it is a day old, the command that " +
			"goes on with what is half done, whether the working tree is clean, the stash and the age of " +
			"its newest, and the latest commit. `numbers` carries the counts for a program: `ahead`, " +
			"`behind`, `unmerged`, `staged`, `modified`, `untracked` and `stash`, each left out when it is " +
			"not known. With `detail` it expands into the same status, log and branches views their own " +
			"capabilities return — one shape, not a second implementation of each. The working tree is " +
			"read as `git.status` reads it, and past its two seconds its line says it could not be read, " +
			"with no count, and the verdict warns; the rest is answered.",
		Agent: "A verdict (warn when a merge or rebase is half done, paths are unmerged, the upstream is gone " +
			"or the tree takes over two seconds to read), the repository's name, the branch (or a detached HEAD) " +
			"and what git is doing to it, what it tracks as of the last fetch, with its age once over a day, how " +
			"to go on with what is half done, whether the tree is clean, the stash and the latest commit. " +
			"`numbers` has the known counts. `detail` adds the status, log, branches and remotes.",
		Inputs: []plugin.Field{
			pathField("repository path, or a subdirectory of one"),
		},
		Actions: []plugin.Action{openDiff("status"), openPatch("log"), openLog("branches")},
		Run:     runOverview,
	}
}

// tileKeys are the shorter words a tile calls the keys that are long. The key
// column is as wide as the longest key, and a tile has about thirty-five cells:
// beside "working tree" a value had twenty-one of them, and `1 modified, 2
// untracked` has twenty-three.
var tileKeys = map[string]string{"working tree": "tree", "last commit": "commit"}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.Bool("detail") {
		return detailedOverview(ctx, req)
	}
	return compactOverview(ctx, req, compact.Tile(req))
}

// compactOverview answers "what state is this repository in", verdict first, then
// which repository that is, then the facts a push or a pull depends on: the
// branch, what it tracks, what is half done, what is changed, what is stashed,
// and the last commit.
// A tile is cut from the bottom, and at the end of each line, so there each
// opens with what it is read for, in the words a tile has room for.
//
// tile is told and not read from the request, since the page a tile opens has
// this answer as its first section, and has the width of the screen for it.
func compactOverview(ctx context.Context, req plugin.Request, tile bool) (view.View, error) {
	repo, done, verr := openRepo(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer done()
	p := &overviewPage{tile: tile}
	op := operationOf(repo)
	if op.name != "" {
		// Noted first, since it explains the unmerged paths it left, and both come
		// before an upstream that is gone.
		p.found.Warn(op.name + " in progress")
	}

	// Before anything said of it, since that is only as good as knowing what it is
	// said of: two tiles pinned to two checkouts have the same head and the same
	// rows, and a tile is cut from the bottom.
	p.line("repo", repoLine(req, repo, tile), view.GradePlain)

	head, err := repo.Head()
	if err != nil {
		head = nil
	}
	// A name somebody chose, and "failover" is no failure.
	var broken refOfNothing
	if errors.As(err, &broken) {
		p.line("branch", plumbing.ReferenceName(broken).Short()+" — no commit is written in its file", view.GradeFail)
		p.found.Fail("HEAD is broken")
	} else {
		p.line("branch", branchLine(head, op), view.GradePlain)
	}

	// **Third, because it is the first thing that changes what to do next.**
	// A tile that says "main, clean, last commit an hour ago" and does not say
	// "4 ahead of origin/main" has answered the easy half: the reason to look
	// at a repository's state is almost always to decide whether to push,
	// pull, or carry on.
	upstreamGone := false
	if head != nil {
		if upstreamGone, verr = p.tracking(ctx, req, repo, head); verr != nil {
			return nil, verr
		}
	}
	// And before anything about files, because it changes what a file list
	// even means. An interrupted rebase is invisible in a commit; `git status`
	// puts it first for the same reason, and says the way on as this does.
	//
	// Not on a tile, where the branch above says what is being done to it and the
	// verdict that it is half done: a third row for it is one fewer for the rest,
	// and the way on is a sentence for the page.
	if op.name != "" && !tile {
		p.warn("state", op.name+" in progress: "+op.next)
	}
	if verr := p.workingTree(ctx, req, repo); verr != nil {
		return nil, verr
	}
	if upstreamGone {
		p.found.Warn("upstream gone")
	}

	if kept, err := stashOf(repo); err != nil {
		p.unread("stash", withoutPath(err))
	} else {
		p.count("stash", kept.entries)
		if kept.entries > 0 {
			p.line("stash", kept.String(), view.GradePlain)
		}
	}

	if head != nil {
		if commit, err := repo.CommitObject(head.Hash()); err == nil {
			// A subject somebody wrote, whose words are no state of the repository's.
			p.line("last commit", lastCommit(commit, tile), view.GradePlain)
		}
	}
	return p.answer(), nil
}

// overviewPage is the compact answer while it is put together: its lines, the
// counts they were written from, and the verdict they come to.
type overviewPage struct {
	tile    bool
	pairs   []view.Pair
	numbers map[string]float64
	found   view.Verdict
}

// key is what a line is called where the page is read (tileKeys).
func (p *overviewPage) key(key string) string {
	if short, ok := tileKeys[key]; ok && p.tile {
		return short
	}
	return key
}

// line adds a line graded by status, and by its text where that is "".
func (p *overviewPage) line(key, value string, status view.Grade) {
	p.pairs = append(p.pairs, view.Pair{Key: p.key(key), Value: value, Status: status})
}

// warn adds a line that is what the next command depends on, with the grade
// declared and written both, as the verdict's is (view.StatusLine).
func (p *overviewPage) warn(key, value string) { p.line(key, "warn — "+value, view.GradeWarn) }

// unread adds a line that could not be read, and says so in the verdict where
// nothing that was read is wrong. A tile leaves the reason to the page.
func (p *overviewPage) unread(key, why string) {
	if p.tile {
		why = ""
	}
	p.line(key, view.CouldNotRead(why), "warn")
	p.found.Unread(p.key(key))
}

// count adds a number for a program (view.KeyValue.Numbers). Only what was counted
// has one: 0 is that there is none, and a script that asks whether anything is
// behind takes it for that, so a branch that was compared with nothing and a tree
// that could not be read have no number at all. One whose line ends its figure with
// a "+" (distanceLimit, stashLogLimit) is the least there are.
//
// None is the figure of a line (view.Pair.Figure). A tile draws the trend of one
// beside it, and what is ahead, what is changed and what is stashed go up and down
// as somebody works, which is no news to them.
func (p *overviewPage) count(name string, n int) {
	if p.numbers == nil {
		p.numbers = map[string]float64{}
	}
	p.numbers[name] = float64(n)
}

func (p *overviewPage) answer() view.KeyValue {
	return view.KeyValue{Pairs: slices.Insert(p.pairs, 0, p.found.Line()), Numbers: p.numbers}
}

// tracking adds what the checked-out branch tracks, and reports whether that is
// gone. A detached HEAD is on no branch, and has no line.
func (p *overviewPage) tracking(ctx context.Context, req plugin.Request, repo *git.Repository,
	head *plumbing.Reference,
) (gone bool, _ *view.Error) {
	tracks, err := branchUpstreams(ctx, req, repo)
	if verr := refusedByTheGate(err); verr != nil {
		return false, verr
	}
	if err != nil {
		return false, view.Errorf("git.overview.failed", "reading what the branch tracks: %v", err)
	}
	tracked := trackingOf(repo, tracks, head)
	said := tracked.String()
	if p.tile {
		said = tracked.onTile()
	}
	switch {
	case !head.Name().IsBranch():
	case tracked.gone:
		p.warn("tracking", said)
	case tracked.upstream == "":
		// Said, where it was left out: a row that is not there reads as a
		// repository with nothing to say about it, and "am I about to push
		// to nothing" is what the row is for.
		p.line("tracking", "none — never pushed", "")
	default:
		// Plain, since what it opens with is no status: a remote's name or a
		// branch's, which somebody chose, and "up to date", whose first word
		// is one for a server that is.
		p.line("tracking", said, view.GradePlain)
		if !tracked.cut && known(tracked.ahead, tracked.aheadMore) {
			p.count("ahead", tracked.ahead)
		}
		if !tracked.cut && known(tracked.behind, tracked.behindMore) {
			p.count("behind", tracked.behind)
		}
	}
	return tracked.gone, nil
}

// workingTree adds what is changed, unless there is no working tree to say it of.
func (p *overviewPage) workingTree(ctx context.Context, req plugin.Request, repo *git.Repository) *view.Error {
	wt, err := worktreeOf(repo)
	if err != nil {
		return nil //nolint:nilerr // a bare repository has no working tree, and a line saying so would be about nothing
	}
	status, notes, err := worktreeStatus(ctx, statusDeadline(ctx), repo, wt, req)
	var refused *view.Error
	switch {
	case errors.As(err, &refused) && refused.Code == statusTimeout:
		// **It refused the whole overview, and the reason was the tree's alone.**
		// The part of a tree read by the time the call has for it would summarise as
		// a cleaner one than the one there. None of that part is said: the line has
		// no count on it, and the verdict warns, so nothing here reads as clean. What
		// was refused with it was the branch, what it tracks, what is half done and
		// what is stashed, which cost nothing beside the tree and are what a person
		// with one that size looks for.
		//
		// In fewer words than git.status refuses it in, and without the path in
		// them, which an agent was not given (repoLine).
		p.unread("working tree", fmt.Sprintf("it takes longer than the %v one call spends reading it; "+
			"`git status` reads it at a terminal", statusTime))
		return nil
	case refused != nil && refused.Code == treeTooLarge:
		// The commit's alone, in the same way.
		p.unread("working tree", "HEAD has "+errTreeEntries.Error())
		return nil
	case refused != nil:
		// The path gate's refusal, or a caller who stopped waiting.
		return refused
	case err != nil:
		// Said, where it was left out: a tile with no working-tree line
		// reads as a repository with nothing to report on, which is the
		// answer for a bare one and not for a checkout whose status could
		// not be read.
		p.unread("working tree", statusFailed("git.status.failed", err).Message)
		return nil
	}
	pairRenames(repo, status)
	counts := countTree(status)
	p.count("unmerged", counts.unmerged)
	// A directory of HEAD left not compared may hold one more, and a file left so be
	// one, so 0 is no count of them.
	if known(counts.staged, len(notes.lost) > 0) {
		p.count("staged", counts.staged)
	}
	if known(counts.modified, counts.notCompared > 0) {
		p.count("modified", counts.modified)
	}
	if known(counts.untracked, len(notes.unlisted) > 0) {
		p.count("untracked", counts.untracked)
	}
	counts.notCompared += len(notes.lost)
	said := counts.String()
	switch {
	case p.tile:
		said = counts.onTile()
	default:
		if len(notes.unlisted) > 0 {
			said += ", " + notes.unlisted.count()
		}
		if n := len(notes.ignores); n > 0 {
			said += ", " + format.CountOf(n, "ignore file") + " not applied"
		}
		if n := len(notes.attributes); n > 0 {
			said += ", " + format.CountOf(n, "attribute file") + " not applied"
		}
	}
	if counts.unmerged == 0 {
		p.line("working tree", said, "")
		return nil
	}
	// A warning, where a merge left paths undecided: the next step is to resolve
	// something, not to commit.
	p.warn("working tree", said)
	p.found.Warn(strconv.Itoa(counts.unmerged) + " unmerged")
	return nil
}

// branchLine is the branch the repository is on, nil for one with no commit, with
// what git is in the middle of doing to it: "topic, rebasing 1 of 2".
//
// **A rebase takes HEAD off the branch it moves,** and the line said `detached at
// c7427ef` until it was over: a commit nobody chose, for whoever had to remember
// whose work was half moved. git writes the branch down, and a bisect's too.
func branchLine(head *plumbing.Reference, op operation) string {
	on := op.branch
	switch {
	case on != "":
	case head == nil:
		on = "no commits yet"
	case head.Name().IsBranch():
		on = head.Name().Short()
	default:
		on = "detached at " + shortHash(head.Hash())
	}
	if op.name != "" {
		on += ", " + op.said()
	}
	return on
}

// withoutPath is why a file of the repository could not be read, without the path
// an error of the operating system's opens with: the line it is said on names what
// was read, and the path in full is one an agent was not given (repoLine).
func withoutPath(err error) string {
	var at *iofs.PathError
	if errors.As(err, &at) {
		err = at.Err
	}
	return err.Error()
}

// repoLine names the repository the answer is about: its path, with the home
// directory as ~, and on a tile, which has no room for one, its directory's name.
//
// **An agent is given the name and no path.** It asked about "." or about a path
// it already had, and the path in full says where this machine's home directory
// is, which is the operator's name on most of them. A repository that is the home
// directory itself is ~ on every surface, since there the name is that name.
//
// One cloned into memory has no directory: it is the address it came from, with a
// credential in it masked before anything is cut out of it.
func repoLine(req plugin.Request, repo *git.Repository, tile bool) string {
	root, onDisk := repoDir(repo)
	if !onDisk {
		url := textclean.GoGitAddress(req.String("path"))
		if tile {
			url = strings.TrimRight(url, "/")
			url = strings.TrimSuffix(url[strings.LastIndexAny(url, "/:")+1:], ".git")
		}
		return textclean.Name(url)
	}
	shown := shortHome(root)
	if tile || req.Surface() == plugin.SurfaceMCP {
		shown = filepath.Base(shown)
	}
	return textclean.Name(shown)
}

// shortHome is dir with the home directory as ~, which may be spelled through a
// link where dir, the root go-git opened, never is (realPath): /home/you for a
// home kept in /var/home/you.
func shortHome(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dir
	}
	if shown := plugin.ShortHome(dir, home); shown != dir {
		return shown
	}
	return plugin.ShortHome(dir, realPath(home))
}

// repoDir is the directory a repository on this disk is known by: its working
// tree, or its own git directory where it has none.
func repoDir(repo *git.Repository) (dir string, onDisk bool) {
	store, ok := storageOf(repo)
	if !ok {
		return "", false
	}
	if wt, err := worktreeOf(repo); err == nil {
		return wt.Filesystem.Root(), true
	}
	return store.Filesystem().Root(), true
}

// lastCommit is the commit as a row says it: its hash, subject and author, and
// when it was made. On a tile it is when it was made and the subject: the line is
// cut where the tile ends, which was in the subject, before the age that says
// whether anybody has worked here lately. The hash and the author are for whoever
// goes on to do something with the commit, and that is not done on a tile.
func lastCommit(c *object.Commit, tile bool) string {
	subject, made := firstLine(c.Message), format.Ago(c.Author.When)
	switch {
	case !tile:
		return fmt.Sprintf("%s %s by %s, %s", shortHash(c.Hash), subject, c.Author.Name, made)
	case subject == "":
		return made
	}
	return made + " · " + subject
}

func detailedOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	p := plugin.NewPage(ctx, req)
	// The compact answer first, so the page opens with the thing the tile
	// says rather than making somebody reassemble it from three tables. As a
	// terminal is told it: run as the page's other sections are, without its
	// detail and on the TUI, it is the request a tile makes, and the page had
	// the words that were cut to fit a third of the screen.
	summary, serr := compactOverview(ctx, req, false)
	if serr != nil {
		p.Warn(plugin.HandlerFailure(serr, "the summary section", "page.section.failed"))
	} else {
		p.PutAs("summary", "summary", summary)
	}
	p.AddAs("status", "status", statusCapability(), nil)
	p.AddAs("log", "log", logCapability(), map[string]any{"limit": detailLogLimit})
	p.AddAs("branches", "branches", branchesCapability(), nil)
	// Last, because it is the section that changes least often — and present
	// at all because "which server does this reach" is the question a branch
	// name only half answers.
	p.AddAs("remotes", "remotes", remotesCapability(), nil)

	if p.Empty() {
		// What the summary said, when it is why: every section fails for the
		// same reason outside a repository, and "nothing to report" is the
		// one answer that does not name it.
		if serr != nil {
			return nil, serr
		}
		return nil, view.Errorf("git.overview.unavailable", "nothing to report")
	}
	return p.View(), nil
}
