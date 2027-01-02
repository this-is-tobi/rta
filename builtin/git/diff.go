package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"iter"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func diffCapability() plugin.Capability {
	return plugin.Capability{
		ID:           "git.diff",
		Title:        "Diff",
		Summary:      "Line-level changes — uncommitted, of one commit, or between two",
		Safety:       plugin.Read,
		HostSpecific: true,
		Idempotent:   true,
		Description: "Unified diff text. With no `commit`, every uncommitted change, staged and unstaged, " +
			"against HEAD, refused as git.status.timeout past two seconds. " +
			"`commit` diffs that commit against its parent, the root commit and the last one a shallow clone " +
			"holds against the empty tree, a merge against its first parent. " +
			"`range` compares two: `main..feature` the one with the other as they are, `main...feature` feature with the " +
			"commit it left main at, which is refused where a shallow clone ends before it. " +
			"`file` narrows any of these to one file or directory, and names the repository too: the one it is in, " +
			"or itself where it is one, unless `path` names another. " +
			"One diff reads at most 16 MiB and half a million lines of a file, and 64 MiB in all, looks at no more than 10000 files and " +
			"spends two seconds matching lines; the lines after the patch name each file left out, one git reads " +
			"through a filter among them, since none is run, or from an encoding this has no table of, or diffed " +
			"coarsely. A file whose attributes say " +
			"`-diff` or `binary`, or name a driver the config calls binary, is said to differ and its lines are not " +
			"shown, as git has it; a textconv or an external diff is a program too, and is not run. An untracked file under an " +
			"ignore file `git.status` did not apply is named, never shown. Over MCP a link in the working tree " +
			"is diffed only where it names a place under the roots.",
		Agent: "Unified diff text: every uncommitted change, staged and unstaged, against HEAD, or with " +
			"`commit` that commit against its parent (a merge's first, the empty tree for the root), or with " +
			"`range` two commits. Limits: 16 MiB and half a million lines per file, 64 MiB and 10000 files in all, two " +
			"seconds (then refused as git.status.timeout); lines after the patch name each file left out or " +
			"diffed coarsely. A working-tree link is diffed only where it names a place under the roots.",
		Inputs: []plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true,
				Help: "only this file or directory, relative to the working directory; a repository is all of it"},
			{Name: "path", Type: plugin.Path, Positional: true,
				Help: "the repository, when not the one file is in; a remote URL is cloned in memory, not over MCP"},
			{Name: "commit", Type: plugin.String, Suggest: suggestCommits,
				Help: "diff this commit against its own parent, instead of the working tree against HEAD"},
			{Name: "range", Type: plugin.String, Suggest: suggestRanges,
				Help: "main...feature for what feature changed since it left main, or main..feature for the two compared"},
		},
		Run: runDiff,
	}
}

func runDiff(ctx context.Context, req plugin.Request) (view.View, error) {
	var r revRange
	ranged := req.String("range") != ""
	if ranged {
		var verr *view.Error
		if r, verr = rangeOf(req); verr != nil {
			return nil, verr
		}
		if req.String("commit") != "" {
			sf := req.Surface()
			return nil, view.Errorf("git.range.invalid", "a diff is of one commit or of a range, and both were given").
				WithHint("leave out " + sf.InputName("commit") + " or " + sf.InputName("range")).WithInput("range")
		}
	}
	repo, done, only, verr := openNarrowed(ctx, req)
	if verr != nil {
		return nil, orRange(req.Surface(), verr)
	}
	defer done()

	gate := pathGate(req, repo)
	if ranged {
		return diffRange(ctx, req, repo, r, only, gate)
	}
	if commit := req.String("commit"); commit != "" {
		// git.blame's own mark for a commit it stopped at, which is no part of the
		// name: a row of it is copied, and opened, as it is shown.
		if name := strings.TrimPrefix(commit, "^"); name != "" {
			commit = name
		}
		return diffCommit(ctx, req, repo, commit, only, gate)
	}
	v, err := diffWorktree(ctx, repo, only, gate, req)
	if verr := (*view.Error)(nil); errors.As(err, &verr) {
		return nil, orRange(req.Surface(), verr)
	}
	return v, err
}

// interrupted is a diff the caller stopped waiting for, which answers nothing
// rather than the files it had got to: a patch that ends early reads as the
// whole of a smaller change.
func interrupted(what string) *view.Error {
	return view.Errorf("git.diff.cancelled", "the diff of %s was interrupted", what)
}

// pathGate is the host's path gate asked about one file a diff would show, by
// its path in the repository: the refusal, or nil where the caller may read
// it.
//
// **The gate judged the repository, not what is in it.** The root is drawn
// around a directory, and rta's own data and configuration directories are
// refused inside it wherever they sit — which they do inside a checkout, for
// anybody who versions their home directory: a dotfiles repository at ~
// holds ~/.local/share/rta untracked. git.diff then read every changed and
// untracked file whole, and handed an agent the age identity that decrypts
// the secret store, the grants seal key and the store itself, in one ungated
// call, while fs.hash on the same file was refused as rta's own state. The
// files a diff reads are paths this handler derives, so each is put back to
// the host the way repoRoot puts back the repository.
//
// A --commit diff asks too, about the committed content: a store or a config
// committed by mistake is the same secret whether it comes from the disk or
// from the object store, and git.blame, whose file is a path argument, is
// already refused it.
//
// **A repository with no working tree here is asked about too.** A dotfiles
// repository is usually one: cloned bare into ~/.cfg and used with
// --work-tree=$HOME, which nothing in it records, or kept by yadm or vcsh
// with core.worktree naming the home directory. Its paths were given no gate
// at all, so once rta's state had been committed to one, git_diff --commit
// showed the age identity to a caller rooted at the home directory. Its paths
// are placed where git would check them out (checkoutDir) and put to the
// gate there, for the protected-path rule alone (core.mcp.path.protected):
// the content comes from the object store, which the gate admitted when it
// admitted the repository, so a place outside the root is no reason to
// withhold it — a root drawn around a bare repository exactly has its
// work tree's place outside it.
//
// **And a checkout whose core.worktree names another directory is asked
// about there as well.** git checks its files out where core.worktree says,
// whatever directory holds its .git, and this opens the one holding it: a
// dotfiles repository kept in ~/.dotfiles with core.worktree naming the home
// directory had its paths asked about under ~/.dotfiles alone, where nothing
// is rta's, and git_diff --commit showed the identity committed to it. The
// protected-path rule is asked there too, for the reason it alone is asked
// of a bare repository's paths.
//
// A diff may show ten thousand files, so they are judged as the many paths of
// one call are (plugin.Bounds.Each).
func pathGate(req plugin.Request, repo *git.Repository) func(path string) *view.Error {
	judge := req.Bounds().Each
	if judge == nil {
		judge = req.Confine
	}
	protectedAt := func(dir, path string) *view.Error {
		if _, verr := judge("path", filepath.Join(dir, filepath.FromSlash(path))); verr != nil &&
			verr.Code == "core.mcp.path.protected" {
			return verr
		}
		return nil
	}
	if wt, err := worktreeOf(repo); err == nil {
		root := wt.Filesystem.Root()
		elsewhere := configuredWorktree(repo)
		if elsewhere != "" && realPath(elsewhere) == realPath(root) {
			elsewhere = ""
		}
		return func(path string) *view.Error {
			if _, verr := judge("path", filepath.Join(root, filepath.FromSlash(path))); verr != nil {
				return verr
			}
			if elsewhere != "" {
				return protectedAt(elsewhere, path)
			}
			return nil
		}
	}
	dir := checkoutDir(repo)
	if dir == "" {
		return func(string) *view.Error { return nil }
	}
	return func(path string) *view.Error { return protectedAt(dir, path) }
}

// checkoutDir is where the paths of a repository with no working tree here
// would be checked out: the directory core.worktree names
// (configuredWorktree), or else the one holding the repository, where
// ~/.cfg's are. "" for a repository cloned into memory, which has no place on
// this disk at all.
//
// The second is a guess where the config records nothing, and a safe one: it
// is asked about by the protected-path rule alone, so it withholds a path
// only where the repository beside it holds rta's own state under that name,
// which a repository that is not a work tree's is unlikely to by chance.
func checkoutDir(repo *git.Repository) string {
	store, ok := storageOf(repo)
	if !ok {
		return ""
	}
	if dir := configuredWorktree(repo); dir != "" {
		return dir
	}
	return filepath.Dir(store.Filesystem().Root())
}

// configuredWorktree is the directory core.worktree names, taken from the git
// directory as git takes it, "" where it names none or the repository has no
// place on this disk.
func configuredWorktree(repo *git.Repository) string {
	store, ok := storageOf(repo)
	if !ok {
		return ""
	}
	cfg, err := repoConfig(repo)
	if err != nil || cfg.Core.Worktree == "" {
		return ""
	}
	return against(store.Filesystem().Root(), cfg.Core.Worktree)
}

// withheld is a changed file a diff names without showing it, and why.
type withheld struct{ path, why string }

// refusedBy is why a file the path gate refused is not shown.
func refusedBy(verr *view.Error) string { return "the path gate refuses it (" + verr.Code + ")" }

// notDiffed is the tail of a diff naming, in the diff's own shape, what it
// did not show: a file too large to read, and a file it would not or could
// not read, or whose lines it does not match.
func notDiffed(large []string, skipped []withheld) string {
	var b strings.Builder
	sort.Strings(large)
	// A file taken out of the index and kept is two changes under one name, and
	// may be too large, or refused, in both.
	for _, p := range slices.Compact(large) {
		fmt.Fprintf(&b, "%s changed, larger than %d MiB and not diffed\n", p, maxDiffBytes>>20)
	}
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].path < skipped[j].path })
	for _, w := range slices.Compact(skipped) {
		fmt.Fprintf(&b, "%s changed, not diffed: %s\n", w.path, w.why)
	}
	return b.String()
}

// diffCommit is what one commit changed in the tree of its first parent.
func diffCommit(ctx context.Context, req plugin.Request, repo *git.Repository, spec string, only narrowed,
	gate func(string) *view.Error,
) (view.View, error) {
	commits, err := commitsOf(repo)
	if err != nil {
		return nil, view.Errorf("git.diff.failed", "reading where this shallow clone's history ends: %v", err)
	}
	commit, err := revision(ctx, repo, commits, spec)
	switch {
	case ctx.Err() != nil:
		return nil, interrupted(spec)
	case err != nil:
		return nil, unresolvedRevision(ctx, req, repo, "git.diff.unresolved", "commit", spec, err)
	}
	hash := shortHash(commit.Hash)
	c := compared{to: commit, asked: spec, name: hash, where: hash, command: "git show " + hash,
		// It named a change only in a mode as one of the reasons, and go-git
		// renders that — `old mode`, `new mode` — as `git show` does. What is left
		// is a commit whose tree is its first parent's: an empty one, or a merge
		// that kept that parent's side.
		same: hash + " changed nothing this can show — an empty commit, or a merge that kept its first parent's tree"}
	// The root commit is diffed against the empty tree — a nil one, which
	// DiffTree reads as having nothing in it — so every file it holds is
	// shown added, as `git show` does. It answered a sentence saying it had
	// no parent, which every format carried where the patch goes: `rta git
	// diff --commit <root> > root.patch` wrote prose into the patch.
	if len(commit.ParentHashes) > 0 {
		if c.from, err = parentOf(commits, commit, 0); err != nil {
			return nil, stoppedBy(ctx, req, repo, err, view.Errorf("git.diff.failed", "finding %s's parent: %v", spec, unnamed(err)))
		}
	}
	// **A merge is shown against its first parent, and says so.** That is
	// `git diff <merge>^1 <merge>`: what the merge brought into the branch it
	// was made on. `git show` prints a combined diff of only the files both
	// sides touched instead, which this does not, and a reader told nothing took
	// the patch for everything the merge changed. Only where there is a patch:
	// a merge that kept its first parent's tree is the empty answer, whose
	// sentence already says why.
	if commit.NumParents() > 1 {
		c.notes = fmt.Sprintf("%s is a merge: this is its diff against its first parent %s, as `git diff %s^1 %s` "+
			"shows it, not the combined diff `git show` prints\n", hash, shortHash(c.from.Hash), hash, hash)
	}
	// Said, as a merge's parent is: the patch reads as a commit that wrote every
	// file it holds, which is what git shows of it and not what it did.
	if commits.last[commit.Hash] {
		c.notes += fmt.Sprintf("%s is where this shallow clone's history ends: its parent is not here to compare it with, "+
			"so each file it holds is shown as added, as `git show` shows it\n", hash)
	}
	return diffTrees(ctx, req, repo, commits, c, only, gate)
}

// compared is two commits whose trees are compared, and what the answer calls them.
type compared struct {
	from, to *object.Commit // from is nil where to is compared with nothing
	asked    string         // as the input has it
	name     string         // what was compared
	where    string         // what a file that is in neither is not in
	command  string         // of git's, that shows the same
	same     string         // the answer where nothing is different
	notes    string         // of what was compared with what, a line each, under a patch
}

// diffTrees is the patch from one tree to the other, read through commits.
func diffTrees(ctx context.Context, req plugin.Request, repo *git.Repository, commits *commitStore, c compared, only narrowed,
	gate func(string) *view.Error,
) (view.View, error) {
	deadline := matchDeadline(ctx)
	// Read through a store that holds rename detection to a budget, which
	// the trees carry to it (renameReads): half the call's time, so that the
	// lines of the files it pairs have the other half to be matched in. And
	// beneath it through the store that ends a shallow clone's history where
	// git does, whose last commit is then one with no parent, and diffed as one.
	renames := &renameReads{EncodedObjectStorer: commits, left: maxTotalDiffBytes,
		deadline: earlier(deadline, time.Now().Add(matchTime/2))}
	toTree, err := object.GetTree(renames, c.to.TreeHash)
	if err != nil {
		return nil, stoppedBy(ctx, req, repo, err, treeUnread(c.asked, c.to, err))
	}
	var fromTree *object.Tree
	if c.from != nil {
		if fromTree, err = object.GetTree(renames, c.from.TreeHash); err != nil {
			return nil, stoppedBy(ctx, req, repo, err, treeUnread(c.asked, c.from, err))
		}
	}
	// From here on, and not for the two trees above: without one of them there is
	// nothing to compare, and without a directory in one there is the rest.
	trees := treesOf(repo.Storer, nil)
	commits.EncodedObjectStorer = trees
	for _, t := range []*object.Tree{toTree, fromTree} {
		if t != nil {
			trees.count(t.Hash, t)
			trees.shutIn(t)
		}
	}
	if verr := trees.refusal("diffing " + c.asked); verr != nil {
		return nil, verr
	}
	// The options Commit.Patch uses, rename detection included, so a commit
	// with a parent is diffed exactly as it was before the root one was. The
	// request's context, though, where Commit.Patch uses a background one: a
	// root commit is often a whole codebase imported at once, and a caller
	// that has stopped waiting for it should not leave the diff running.
	changes, err := object.DiffTreeWithOptions(ctx, fromTree, toTree, nil)
	if verr := trees.refusal("diffing " + c.asked); verr != nil {
		return nil, verr
	}
	var byHash string
	var bumps []string
	var lost lostDirs
	if err == nil {
		changes, lost = trees.between(c.from, c.to, changes)
		lost = only.lost(lost)
		bumps = submoduleBumps(only.changes(changes))
		// Before the diff is narrowed: a file that moved is one change of two
		// names only while both are here to be paired.
		changes, byHash = detectRenames(changes)
		changes = only.changes(changes)
	}
	switch {
	case ctx.Err() != nil:
		return nil, interrupted(c.name)
	case err != nil:
		return nil, stoppedBy(ctx, req, repo, err,
			readFailed("git.diff.failed", "diffing "+c.asked, committedWayOut(c.command), err))
	}
	if !only.whole() && len(changes) == 0 && len(lost) == 0 {
		if verr := only.unknown(req, repo, c.where, toTree, fromTree); verr != nil {
			return nil, verr
		}
		return view.Text{Syntax: "diff", Empty: c.name + " changed nothing in " + only.to}, nil
	}
	for _, names := range []iter.Seq[string]{maps.Keys(lost), changeNames(changes)} {
		if name, found := firstControlPath(names); found {
			return nil, controlPathRefusal("diffing "+c.asked, name, committedWayOut(c.command))
		}
	}
	changes, large, refused, cut, unseen := boundChanges(repo, changes, gate)
	shown, unread := shownByAttributes(ctx, req, repo, changes)
	patch := patchBody{most: req.AnswerBudget()}
	coarse, failed := commitPatch(ctx, repo, changes, shown, deadline, &patch)
	if ctx.Err() != nil {
		return nil, interrupted(c.name)
	}
	rest, missing := "", len(lost) > 0
	for path, err := range failed {
		missing = missing || errors.Is(err, plumbing.ErrObjectNotFound)
		refused = append(refused, withheld{path, unreadable(err)})
	}
	// **go-git renders nothing at all for a submodule pointer change.**
	// Measured, not assumed: for a commit that only bumps a submodule, the
	// patch comes back with one FilePatch whose Files() are both nil and
	// whose Chunks() is empty, and String() is the empty string — so a
	// commit that did change something arrived here as "" and textOrEmpty
	// announced "no uncommitted changes", which is wrong twice over on a
	// --commit diff. `git show` prints `sub | 2 +-` for the same commit.
	//
	// The pointers are read off the trees instead, which is where they are.
	if len(bumps) > 0 {
		if patch.written.Len() > 0 {
			rest = "\n"
		}
		rest += strings.Join(bumps, "\n") + "\n"
	}
	if patch.written.Len() > 0 || rest != "" {
		rest += c.notes
	}
	// Named in the diff's own shape, as the worktree diff names what it
	// did not read.
	rest += notDiffed(large, refused) + lost.String() + pastBudget(cut) + notLookedAt(unseen) + matchedCoarsely(coarse) + unread
	if byHash != "" {
		rest += "renames matched by identical content only: matching them by similar content " + byHash + "\n"
	}
	if missing {
		rest += missingWayOut(ctx, req, repo) + "\n"
	}
	body := patch.with(rest, countNamed(large, refused)+cut+unseen)
	// An empty patch is the answer, and the sentence is what a person is
	// told in its place (view.Text.Empty), for the reason a clean working
	// tree's is: as the body, `rta git diff --commit <empty> > x.patch` wrote
	// it into the patch, and -o json handed it to a script as the diff.
	return view.Text{Body: body, Syntax: "diff", Empty: c.same}, nil
}

// treeUnread is the refusal of a diff of the commit spec names where the whole tree of
// c, that commit or its parent, could not be read.
func treeUnread(spec string, c *object.Commit, err error) *view.Error {
	return view.Errorf("git.diff.failed", "reading %s: %v", spec, lostAs(err, "the tree of "+shortHash(c.Hash), c.TreeHash))
}

// renameReads is the object store a --commit diff reads the commit and its
// trees through, which holds what rename detection reads of blobs to
// maxTotalDiffBytes, and the time it spends to a deadline; nothing else the
// diff does reads a blob through it.
//
// **go-git finds a renamed file by comparing every deleted file with every
// added one, and it reads the added one again for each.** The cost is the
// deleted files times the added ones times their size, with no limit in the
// options Commit.Patch uses, and it is paid before a single change is held
// to the diff's budget: a commit moving and rewriting a hundred files of
// 256 KiB cost one git_diff 7.7 s of CPU and half a gigabyte, the same files
// read a hundred times over. Every read is counted, each time it is made,
// since each is hashed whole again.
//
// Bytes alone did not hold it: twenty thousand files of a few bytes moved
// and rewritten are four hundred million pairs of reads that add up to
// little, and one git_diff was still running after two minutes. So the clock
// is read at each read too (and renameLimit keeps the pairs to git's own
// number).
type renameReads struct {
	storer.EncodedObjectStorer
	left     int64
	deadline time.Time
}

// errRenameBudget is rename detection reading past what renameReads allows,
// and errRenameTime reading past its deadline.
var (
	errRenameBudget = errors.New("rename detection read past its budget")
	errRenameTime   = errors.New("rename detection ran past its time")
)

func (s *renameReads) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if t == plumbing.BlobObject {
		if time.Now().After(s.deadline) {
			return nil, errRenameTime
		}
		if size, err := s.EncodedObjectSize(h); err == nil {
			if s.left -= size; s.left < 0 {
				return nil, errRenameBudget
			}
		}
	}
	return s.EncodedObjectStorer.EncodedObject(t, h)
}

// renameLimit is the most files added, or deleted, that rename detection
// compares by content, git's own default for a diff (diff.renameLimit): past
// it git looks for identical content only, and says it skipped the rest. It
// keeps the pairs compared to a million, where the time and the reads are
// otherwise all that hold them. A variable so a test can lower it.
var renameLimit uint = 1000

// renameOptions are the options Commit.Patch detects renames with, go-git's
// defaults, held to renameLimit.
func renameOptions() *object.DiffTreeOptions {
	return &object.DiffTreeOptions{
		DetectRenames: true,
		RenameScore:   object.DefaultDiffTreeOptions.RenameScore,
		RenameLimit:   renameLimit,
	}
}

// detectRenames pairs a commit's deletions with its additions as renames: by
// identical content (sameContent), then by similar content (similarContent).
// Past the budget or the time renameReads holds the second to, past
// renameLimit, or where one of them cannot be read, only identical content pairs
// them, which costs no read at all, and byHash says why. The file deleted and
// the file added are then both shown, as they are when nothing was renamed.
func detectRenames(changes object.Changes) (_ object.Changes, byHash string) {
	settled, rest := sameContent(changes)
	found, err := similarContent(rest)
	switch {
	case errors.Is(err, errRenameBudget):
		byHash = fmt.Sprintf("reads more than %d MiB", maxTotalDiffBytes>>20)
	case errors.Is(err, errRenameTime):
		byHash = fmt.Sprintf("takes more than %v", matchTime/2)
	case err != nil:
		byHash = "comes to a file that cannot be read"
	default:
		// go-git skips the comparison past the limit without a word, and the
		// changes it hands back are then exactly the ones it counted.
		if added, deleted := unpaired(found); added > 0 && deleted > 0 && uint(max(added, deleted)) > renameLimit {
			byHash = "is not tried past " + format.CountOf(int(renameLimit), "file") + //nolint:gosec // a limit of a thousand
				" added or deleted, as git does not try it"
		}
	}
	if err != nil {
		found = rest
	}
	found = append(found, settled...)
	sort.Stable(found)
	return found, byHash
}

// sameContent pairs the files a commit added with files it deleted of the very same
// content, as git pairs them before it compares any: each addition, in the order of the
// paths, with the first deletion left that has its name in another directory, or else the
// first one left, of the first hundred. rest is what may still be paired by similar
// content, as git looks for among files alone, not links or submodules; settled is all else.
//
// **go-git's own way of it lost files.** Where two or more of the deleted files had the
// content of an added one, and none a name like it or the mode it has, the addition was
// in none of the changes handed back, and the diff did not name it. Given what is left
// here, go-git has no two of one content to pair.
func sameContent(changes object.Changes) (settled, rest object.Changes) {
	type content struct {
		hash plumbing.Hash
		kind filemode.FileMode
	}
	inOrder := slices.Clone(changes)
	inorder.By(inOrder, func(a, b *object.Change) int {
		return strings.Compare(changePath(a), changePath(b))
	})
	deleted := map[content]object.Changes{}
	for _, c := range inOrder {
		if c.To.Name == "" {
			of := content{c.From.TreeEntry.Hash, kindOf(c.From.TreeEntry.Mode)}
			deleted[of] = append(deleted[of], c)
		}
	}
	paired := map[*object.Change]bool{}
	for _, c := range inOrder {
		if c.From.Name != "" {
			continue
		}
		of := content{c.To.TreeEntry.Hash, kindOf(c.To.TreeEntry.Mode)}
		left := deleted[of]
		if len(left) == 0 {
			continue
		}
		at := max(0, slices.IndexFunc(left[:min(len(left), 100)], func(d *object.Change) bool {
			return pathpkg.Base(d.From.Name) == pathpkg.Base(c.To.Name)
		}))
		settled = append(settled, &object.Change{From: left[at].From, To: c.To})
		paired[c], paired[left[at]] = true, true
		copy(left[1:at+1], left[:at])
		deleted[of] = left[1:]
	}
	for _, c := range inOrder {
		switch {
		case paired[c]:
		case c.From.Name == "" && kindOf(c.To.TreeEntry.Mode) != filemode.Regular,
			c.To.Name == "" && kindOf(c.From.TreeEntry.Mode) != filemode.Regular:
			settled = append(settled, c)
		default:
			rest = append(rest, c)
		}
	}
	return settled, rest
}

// similarContent pairs the files that changes, the rest sameContent leaves, added with
// ones they deleted of similar content, as go-git's default options do.
//
// **go-git compares no file that is run**, only those of the one mode of a file that is
// not: a script moved and edited was one file deleted and another added, and git.blame
// gave each of its lines to the commit that moved it. git compares them all, so each is
// handed over as a file that is not run, and has its own mode in what is handed back.
func similarContent(changes object.Changes) (object.Changes, error) {
	given := make(object.Changes, len(changes))
	was := map[object.ChangeEntry]object.ChangeEntry{}
	for i, c := range changes {
		both := *c
		for _, e := range []*object.ChangeEntry{&both.From, &both.To} {
			if e.Name != "" && e.TreeEntry.Mode != filemode.Regular && kindOf(e.TreeEntry.Mode) == filemode.Regular {
				own := *e
				e.TreeEntry.Mode = filemode.Regular
				was[*e] = own
			}
		}
		given[i] = &both
	}
	found, err := object.DetectRenames(given, renameOptions())
	for _, c := range found {
		for _, e := range []*object.ChangeEntry{&c.From, &c.To} {
			if own, changed := was[*e]; changed {
				*e = own
			}
		}
	}
	return found, err
}

// unpaired counts the changes that add a file and the ones that delete one.
func unpaired(changes object.Changes) (added, deleted int) {
	for _, ch := range changes {
		switch {
		case ch.From.Name == "":
			added++
		case ch.To.Name == "":
			deleted++
		}
	}
	return added, deleted
}

// maxTotalDiffBytes bounds what one diff reads in all, of a commit or of the
// working tree. Each file is held to maxDiffBytes, but a commit can hold a
// hundred thousand files under that, and both sides of every change are read
// whole to line-diff them. A root commit is often a whole codebase imported
// at once, and it is diffed in full since it stopped answering a sentence; on
// an MCP server that is one free call holding the lot in memory.
//
// The working tree had only the per-file bound, as though it could not hold
// as much as a commit, and it holds more: whatever nobody has committed or
// ignored, build output and logs among it. Twenty untracked logs just under
// the per-file bound cost one git_diff three gigabytes. Past the budget the
// rest is counted, not read, in the order the diff lists its files. A
// variable so a test can lower it.
var maxTotalDiffBytes int64 = 64 << 20

// maxDiffFiles is the most changed files one diff looks at, in the order it
// lists them; the rest are counted.
//
// **Bytes held what a diff read, and not how many files it read them from.**
// Each file costs a lookup of its size, a turn at the path gate, which over
// MCP resolves every directory in its path, and a read of each side, whatever
// its size: a commit adding two hundred thousand files of a few bytes, a
// megabyte in all, cost one git_diff 22 s of CPU and a 39 MB answer, and
// git.diff of a working tree holding as many untracked files the same. Ten
// thousand is past any change a person reads file by file, and costs well
// under a second. A variable so a test can lower it.
var maxDiffFiles = 10000

// notLookedAt is the line counting the files a diff did not look at once it
// had looked at maxDiffFiles, or nothing when it looked at them all.
func notLookedAt(unseen int) string {
	if unseen == 0 {
		return ""
	}
	return fmt.Sprintf("%d more %s changed and not looked at: one diff looks at no more than %d files\n",
		unseen, format.PluralOf(unseen, "file"), maxDiffFiles)
}

// pastBudget is the line counting the files a diff left out once it had read
// maxTotalDiffBytes, or nothing when it left none.
func pastBudget(cut int) string {
	if cut == 0 {
		return ""
	}
	return fmt.Sprintf("%d more %s changed and not diffed: one diff reads at most %d MiB\n",
		cut, format.PluralOf(cut, "file"), maxTotalDiffBytes>>20)
}

// patchBody is the patch of a diff as it is made, the text of one file after the other.
//
// An agent is sent the start of a text and told that the rest was cut, so once there is
// more than most bytes of it, 0 for a person, who is shown it whole, the files left are
// counted and neither read nor matched: each can be as large as maxDiffBytes, and nobody
// would see a line of it.
type patchBody struct {
	written    strings.Builder
	most, left int
}

func (p *patchBody) add(fp diff.FilePatch) { p.written.WriteString(patchText(fp)) }

// full says whether there is no room for one more file, which it then counts.
func (p *patchBody) full() bool {
	if p.most == 0 || p.written.Len() <= p.most {
		return false
	}
	p.left++
	return true
}

// with is the patch and rest after it, which names or counts the others, the files the patch
// was not to have. Where an agent's answer is cut before the end of both, how many files are
// missing from it is said ahead of them.
func (p *patchBody) with(rest string, others int) string {
	if p.left+others == 0 || p.most == 0 || p.written.Len()+len(rest) <= p.most {
		return p.written.String() + rest
	}
	why := "the answer is full before " + format.Plural(p.left, "it", "them")
	switch {
	case p.left == 0:
		why = "the reason is at the end, which may be cut off"
	case others > 0:
		why = fmt.Sprintf("the answer is full before %d of them, and the reason for the %s is at the end, which may be cut off",
			p.left, format.Plural(others, "other", "others"))
	}
	return fmt.Sprintf("%d more %s changed and not diffed: %s\n%s%s",
		p.left+others, format.PluralOf(p.left+others, "file"), why, p.written.String(), rest)
}

// countNamed is how many files notDiffed names, given the same.
func countNamed(large []string, skipped []withheld) int {
	paths := map[string]bool{}
	for _, p := range large {
		paths[p] = true
	}
	for _, w := range skipped {
		paths[w.path] = true
	}
	return len(paths)
}

// matchedCoarsely is the tail naming the files a diff showed before it had
// matched all their lines, once it had spent matchTime: each is a correct
// patch, in which some lines both sides share show as removed and added.
func matchedCoarsely(paths []string) string {
	var b strings.Builder
	sort.Strings(paths)
	for _, p := range paths {
		fmt.Fprintf(&b, "%s changed, diffed coarsely: one diff spends at most %v matching lines, "+
			"so some lines it kept show as removed and added\n", p, matchTime)
	}
	return b.String()
}

// shownByAttributes is how git shows each of the files of changes, as their
// attributes have it, and a line for the attributes it did not read, "" where it
// read them all.
//
// The attributes are those of the working tree, however old the commit is, and
// the index has no say where it has none: git asks what to show of a file now,
// and shows a commit without reading the index. They are read on a time of their own, as they
// are for a diff of the working tree, but the diff is not refused where that
// runs out: a .gitattributes in the way of every commit would be a way to have
// none of them looked at, and the lines of a file are more than was asked for,
// not less.
func shownByAttributes(ctx context.Context, req plugin.Request, repo *git.Repository, changes object.Changes) (
	map[string]shownAs, string,
) {
	configs, cerr := gitConfigs(ctx, req, repo)
	var tree billy.Filesystem
	if wt, err := worktreeOf(repo); err == nil {
		tree = wt.Filesystem
	}
	budget := &statusBudget{ctx: ctx, deadline: statusDeadline(ctx)}
	convert := newConversions(req, repo, tree, indexLookup(nil), configs, cerr, budget)
	shown := map[string]shownAs{}
	for name := range changeNames(changes) {
		if name != "" {
			shown[name] = convert.of(name).shown
		}
	}
	unread := ""
	if n := convert.attributes.unapplied(); len(n) > 0 {
		unread = n.sentence("attribute file", "a file "+format.Plural(len(n), "it calls", "they call")+
			" binary may be shown by its lines") + "\n"
	}
	if budget.past() {
		unread += "the attribute files were not all read in time, so a file they call binary may be shown by its lines\n"
	}
	return shown, unread
}

// commitPatch writes the patch of a commit's changes to patch, and returns the files in it
// it matched coarsely, and the ones that are not in it since they could not be read, or
// have more lines than are matched, and why.
//
// Built here, with the encoder the worktree diff uses, rather than by
// go-git's Changes.PatchContext: that calls utils/diff.Do on every file,
// with a one-hour timeout and no way to pass another, so a --commit diff
// had no bound on the time it spent however few bytes it read. Otherwise it
// is the patch go-git built, file for file (changePatch). The caller's
// context is looked at between files, as PatchContext looked at it.
func commitPatch(ctx context.Context, repo *git.Repository, changes object.Changes, shown map[string]shownAs,
	deadline time.Time, patch *patchBody,
) ([]string, map[string]error) {
	var coarse []string
	failed := map[string]error{}
	for _, ch := range changes {
		if ctx.Err() != nil {
			return nil, nil
		}
		if patch.full() {
			continue
		}
		fp, cut, err := changePatch(repo, ch, shown, deadline)
		if err != nil {
			failed[changePath(ch)] = err
			continue
		}
		if fp == nil {
			continue
		}
		if cut {
			coarse = append(coarse, changePath(ch))
		}
		patch.add(fp)
	}
	return coarse, failed
}

// binarySniff is how much of a file git reads to judge it binary, and go-git
// with it: a NUL in the first eight thousand bytes.
const binarySniff = 8000

// changePatch is one change of a commit, as go-git's patch showed it: nothing
// for a side that is a submodule, which submoduleBumps names instead;
// "Binary files differ" for a side shown says is binary (shownByAttributes), or
// with a NUL where git looks for one and shown says nothing of it; the header
// alone for two sides with no lines at all (an empty file added or removed:
// filePatch.bare); the lines otherwise. cut says the lines were matched coarsely.
//
// Two sides of one content are not read, as git does not: it is no difference to show,
// and may be lost.
func changePatch(repo *git.Repository, ch *object.Change, shown map[string]shownAs, deadline time.Time) (
	diff.FilePatch, bool, error,
) {
	var (
		files    [2]*diffFile
		contents [2]string
		noLines  bool
	)
	same := ch.From.Name != "" && ch.To.Name != "" && ch.From.TreeEntry.Hash == ch.To.TreeEntry.Hash
	for i, e := range []object.ChangeEntry{ch.From, ch.To} {
		if e.Name == "" {
			continue
		}
		if !e.TreeEntry.Mode.IsFile() {
			return nil, false, nil
		}
		files[i] = &diffFile{path: e.Name, hash: e.TreeEntry.Hash, mode: e.TreeEntry.Mode}
		if same {
			continue
		}
		blob, err := repo.BlobObject(e.TreeEntry.Hash)
		if err != nil {
			return nil, false, lostAs(err, "its content "+[]string{"before", "after"}[i], e.TreeEntry.Hash)
		}
		content, err := blobContent(blob)
		if err != nil {
			return nil, false, err
		}
		contents[i] = content
		noLines = noLines || shown[e.Name].binary(files[i], content[:min(len(content), binarySniff)])
	}
	if files[0] == nil && files[1] == nil {
		return nil, false, nil
	}
	// Nor is there one to name where there is no content, as for an empty file added
	// under a name that is binary.
	if noLines && contents[0] != contents[1] {
		return &filePatch{from: files[0], to: files[1], binary: true}, false, nil
	}
	lines, err := matchedLines(contents[0], contents[1], deadline)
	if err != nil {
		return nil, false, err
	}
	chunks := lines.chunks()
	return &filePatch{from: files[0], to: files[1], chunks: chunks, bare: len(chunks) == 0}, lines.cut, nil
}

// blobContent is a blob's content, read whole: boundChanges has held its size
// to maxDiffBytes before anything here reads it.
func blobContent(blob *object.Blob) (string, error) {
	r, err := blob.Reader()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	var b strings.Builder
	b.Grow(int(blob.Size))
	if _, err := io.Copy(&b, r); err != nil {
		return "", err
	}
	return b.String(), nil
}

// boundChanges keeps the changes a --commit diff reads, in order, and names
// the ones it leaves: a file the path gate refuses, a file over maxDiffBytes
// by its path, and whatever no longer fits the commit's budget by count, and
// counts the ones past maxDiffFiles, which it does not look at. Sizes come
// from the object store without reading the content, so deciding costs
// nothing it is meant to save.
//
// Both names of a change go to the gate, since a rename carries the content
// of the one it came from.
func boundChanges(repo *git.Repository, changes object.Changes, gate func(string) *view.Error) (
	kept object.Changes, large []string, refused []withheld, cut, unseen int,
) {
	if len(changes) > maxDiffFiles {
		changes, unseen = changes[:maxDiffFiles], len(changes)-maxDiffFiles
	}
	budget := maxTotalDiffBytes
	for _, ch := range changes {
		if verr := gateEither(gate, ch.From, ch.To); verr != nil {
			refused = append(refused, withheld{changePath(ch), refusedBy(verr)})
			continue
		}
		from, to := blobSize(repo, ch.From), blobSize(repo, ch.To)
		switch {
		case from > maxDiffBytes || to > maxDiffBytes:
			large = append(large, changePath(ch))
		case from+to > budget:
			cut++
		default:
			budget -= from + to
			kept = append(kept, ch)
		}
	}
	return kept, large, refused, cut, unseen
}

// gateEither is the gate's refusal of the first side of a change it refuses,
// the side of an addition or a deletion that is not there skipped. A side
// that is a symlink is judged by where it sits, as the worktree diff judges
// one (gatedAt): its content is the link's text.
func gateEither(gate func(string) *view.Error, sides ...object.ChangeEntry) *view.Error {
	for _, s := range sides {
		if s.Name == "" {
			continue
		}
		if verr := gate(gatedAt(s.Name, s.TreeEntry.Mode == filemode.Symlink)); verr != nil {
			return verr
		}
	}
	return nil
}

// gatedAt is the path the gate is asked about for a file a diff shows: the
// file's own, and a symlink's directory. A diff shows a link by its text,
// never by what it points at, and the gate resolves every link in what it is
// asked about — a link to a file outside the root would be refused for a
// read that never leaves it.
func gatedAt(name string, symlink bool) string {
	if symlink {
		return pathpkg.Dir(name)
	}
	return name
}

// blobSize is the size of one side of a change, 0 for a side that does not
// exist. A submodule's entry names a commit in another repository, which
// this one does not hold, and it has no content to read here either.
func blobSize(repo *git.Repository, e object.ChangeEntry) int64 {
	if e.TreeEntry.Hash.IsZero() {
		return 0
	}
	size, err := repo.Storer.EncodedObjectSize(e.TreeEntry.Hash)
	if err != nil {
		return 0
	}
	return size
}

func changePath(ch *object.Change) string {
	if ch.To.Name != "" {
		return ch.To.Name
	}
	return ch.From.Name
}

// submoduleBumps names the submodules a commit moved, and where it moved
// them, because the patch encoder emits nothing for a gitlink entry.
//
// One line per submodule in the shape the rest of a diff reads in, rather
// than a second view: the caller asked for a diff, and this is the part of
// it the encoder dropped. Read off the commit's changes before renames are
// paired, which is every entry the trees differ in: the trees were compared
// a second time for it, which for a commit of a million files is a second
// of CPU spent twice.
func submoduleBumps(changes object.Changes) []string {
	var out []string
	for _, ch := range changes {
		if ch.From.TreeEntry.Mode != filemode.Submodule && ch.To.TreeEntry.Mode != filemode.Submodule {
			continue
		}
		var from, to plumbing.Hash
		if ch.From.TreeEntry.Mode == filemode.Submodule {
			from = ch.From.TreeEntry.Hash
		}
		if ch.To.TreeEntry.Mode == filemode.Submodule {
			to = ch.To.TreeEntry.Hash
		}
		out = append(out, submoduleLine(changePath(ch), from, to))
	}
	sort.Strings(out)
	return out
}

// submoduleLine names a submodule a diff moved: the commit it was at and the
// one it is at now, a zero hash for the side that has none.
func submoduleLine(name string, from, to plumbing.Hash) string {
	switch {
	case from.IsZero():
		return "submodule " + name + " added at " + shortHash(to)
	case to.IsZero():
		return "submodule " + name + " removed, was " + shortHash(from)
	}
	return "submodule " + name + " " + shortHash(from) + " -> " + shortHash(to)
}

// gitlinkAt is the commit HEAD records for a submodule at path, and whether
// HEAD or the index records one there at all.
func gitlinkAt(head *headFiles, entryOf func(string) *index.Entry, path string) (plumbing.Hash, bool) {
	var from plumbing.Hash
	link := false
	if e := head.entry(path); e != nil && e.Mode == filemode.Submodule {
		from, link = e.Hash, true
	}
	if e := entryOf(path); e != nil && e.Mode == filemode.Submodule {
		link = true
	}
	return from, link
}

// changeNames is the path each side of each change names, the empty one of a
// side that is not there included.
func changeNames(changes object.Changes) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, c := range changes {
			if !yield(c.From.Name) || !yield(c.To.Name) {
				return
			}
		}
	}
}

// headFiles is HEAD's tree looked up path by path, each directory's tree
// read once for the call.
//
// **A path looked up from the root reads every directory on the way, every
// time.** go-git's Tree.FindEntry, Size and File each walk from the root and
// decode each directory's tree again, and a working tree's diff asked three
// of them per changed file: ten thousand changed files cost 6 s in lookups
// alone. The directories are kept instead, and a file is found in its own.
//
// **Looked up in the entries as the tree stores them, not through go-git's
// lookups.** FindEntry and TreeEntryFile hold a name to what is safe to write
// into a working tree, and refuse one with a `.git` in it, a `git~1`, a `..`:
// a refusal this read as "HEAD has nothing there", so a modified file called
// `git~1`, which git has no objection to, was diffed as a new one, whole.
// Nothing here writes a name anywhere, which is the case go-git's own status
// and tree-diff walks now leave unvalidated (SkipPathValidation), and every
// path looked up is one the status listed already.
type headFiles struct {
	store  storer.EncodedObjectStorer
	root   *object.Tree
	dirs   map[string]*object.Tree
	byName map[*object.Tree]map[string]*object.TreeEntry
	// lost is each directory met that HEAD has and whose tree could not be read,
	// and why. entry finds nothing in one, as where HEAD has no such directory.
	lost lostDirs
}

// headTree is the tree of the commit HEAD names, nil where there is none.
func headTree(repo *git.Repository) *object.Tree {
	head, err := repo.Head()
	if err != nil {
		return nil
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return nil
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil
	}
	return tree
}

// headFilesOf is HEAD's tree, nil where there is no HEAD to read one from —
// an empty repository's — which finds nothing.
func headFilesOf(repo *git.Repository) *headFiles {
	tree := headTree(repo)
	if tree == nil {
		return nil
	}
	return &headFiles{
		store:  repo.Storer,
		root:   tree,
		dirs:   map[string]*object.Tree{},
		byName: map[*object.Tree]map[string]*object.TreeEntry{},
		lost:   lostDirs{},
	}
}

// find is t's entry called name, the first where a malformed tree holds two.
func (h *headFiles) find(t *object.Tree, name string) *object.TreeEntry {
	names, ok := h.byName[t]
	if !ok {
		names = make(map[string]*object.TreeEntry, len(t.Entries))
		for i := range t.Entries {
			if _, taken := names[t.Entries[i].Name]; !taken {
				names[t.Entries[i].Name] = &t.Entries[i]
			}
		}
		h.byName[t] = names
	}
	return names[name]
}

// tree is the tree of dir, a path from the root with no trailing slash, nil
// where HEAD holds no directory there.
func (h *headFiles) tree(dir string) *object.Tree {
	if dir == "" {
		return h.root
	}
	if t, ok := h.dirs[dir]; ok {
		return t
	}
	var t *object.Tree
	if e := h.at(dir); e != nil && e.Mode == filemode.Dir {
		var err error
		if t, err = object.GetTree(h.store, e.Hash); err != nil {
			h.lost[dir] = lostAs(err, "what HEAD has in it", e.Hash)
		}
	}
	h.dirs[dir] = t
	return t
}

// entry is HEAD's entry at path; nil where HEAD holds nothing there, or there
// is no HEAD.
func (h *headFiles) entry(path string) *object.TreeEntry {
	if h == nil {
		return nil
	}
	return h.at(path)
}

// at is the entry at path, by its last name in the directory before it, or by more of them in
// one above: a tree written by hand may have an entry called a/b, which git reads as that path.
func (h *headFiles) at(path string) *object.TreeEntry {
	for i := len(path); i > 0; {
		i = strings.LastIndexByte(path[:i], '/')
		if t := h.tree(path[:max(i, 0)]); t != nil {
			if e := h.find(t, path[i+1:]); e != nil {
				return e
			}
		}
	}
	return nil
}

// contents is what the blob e names holds; what is how it is named where the
// repository has lost it.
func (h *headFiles) contents(what string, e *object.TreeEntry) (string, error) {
	blob, err := object.GetBlob(h.store, e.Hash)
	if err != nil {
		return "", lostAs(err, what, e.Hash)
	}
	r, err := blob.Reader()
	if err != nil {
		return "", err
	}
	defer r.Close()
	body, err := io.ReadAll(r)
	return string(body), err
}

// indexLookup finds a path's entry in idx, nil where it has none, by halving
// the entries git keeps in path order rather than going through them all as
// go-git's Entry does: a diff of ten thousand changed files in a checkout of
// a million went through five thousand million entries. An index whose
// entries are not in order — nothing git writes — is gone through as go-git
// goes through it.
func indexLookup(idx *index.Index) func(path string) *index.Entry {
	if idx == nil {
		return func(string) *index.Entry { return nil }
	}
	entries := idx.Entries
	if !sort.SliceIsSorted(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name }) {
		return func(path string) *index.Entry {
			e, err := idx.Entry(path)
			if err != nil {
				return nil
			}
			return e
		}
	}
	return func(path string) *index.Entry {
		i := sort.Search(len(entries), func(i int) bool { return entries[i].Name >= path })
		if i < len(entries) && entries[i].Name == path {
			return entries[i]
		}
		return nil
	}
}

// indexHolds reports whether idx has a path in the directory it is asked of, found as
// indexLookup finds one.
func indexHolds(idx *index.Index) func(dir string) bool {
	if idx == nil {
		return func(string) bool { return false }
	}
	entries := idx.Entries
	inOrder := slices.IsSortedFunc(entries, func(a, b *index.Entry) int { return strings.Compare(a.Name, b.Name) })
	return func(dir string) bool {
		below := dir + "/"
		if !inOrder {
			return slices.ContainsFunc(entries, func(e *index.Entry) bool { return strings.HasPrefix(e.Name, below) })
		}
		i := sort.Search(len(entries), func(i int) bool { return entries[i].Name >= below })
		return i < len(entries) && strings.HasPrefix(entries[i].Name, below)
	}
}

// maxDiffBytes bounds one file a diff reads whole. Both sides of
// a changed file are held in memory to line-diff them — the committed blob
// and the file on disk — and nothing bounded either, so a generated asset
// or a data file that changed put its whole size into the process twice
// over, on an MCP server as readily as at a terminal. Sixteen megabytes is
// past any file a person reads a diff of; what is over it is named rather
// than diffed, and git.blame, which reads its file whole at every commit
// that touched it, refuses one over it. A variable so a test can lower it.
var maxDiffBytes int64 = 16 << 20

func diffWorktree(ctx context.Context, repo *git.Repository, only narrowed, gate func(string) *view.Error,
	req plugin.Request,
) (view.View, error) {
	deadline := matchDeadline(ctx)
	wt, err := worktreeOf(repo)
	if err != nil {
		return nil, view.Errorf("git.diff.worktree", "no working tree here: %v", err).
			WithHint("a bare repository has no working tree to diff")
	}
	status, notes, err := worktreeStatus(ctx, statusDeadline(ctx), repo, wt, req)
	switch {
	case err != nil && ctx.Err() != nil:
		return nil, interrupted("the working tree")
	case err != nil:
		return nil, stoppedBy(ctx, req, repo, err, statusFailed("git.diff.failed", err))
	}
	paths, unseen := only.paths(changedPaths(status)), 0
	dirs, unlisted := only.lost(notes.lost), unlistedDirs(only.lost(lostDirs(notes.unlisted)))
	if len(paths) == 0 && len(dirs) == 0 && len(unlisted) == 0 {
		if !only.whole() {
			if verr := only.unknown(req, repo, "HEAD", headTree(repo)); verr != nil {
				return nil, verr
			}
		}
		return textOrEmpty("", only), nil
	}

	head := headFilesOf(repo)
	// Where HEAD holds no file, as before the first commit, the content of one that is
	// staged is read through this all the same (diffStaged).
	none := &headFiles{store: repo.Storer, dirs: map[string]*object.Tree{}}
	if head == nil {
		head = none
	}
	tree, err := worktreeDir(req, wt)
	if err != nil {
		return nil, view.Errorf("git.diff.failed", "%v", err)
	}
	configs, cerr := gitConfigs(ctx, req, repo)
	trustMode := trustsFileMode(configs, cerr)
	files := newWorkingFiles(tree)
	patch := patchBody{most: req.AnswerBudget()}
	var large []string
	var skipped []withheld
	var coarse []string
	lost := false
	budget, cut := maxTotalDiffBytes, 0
	// A submodule is named by the commits it moved between, as a commit's
	// diff names one (submoduleBumps) and as git does. Its checkout is a
	// directory, and it was named as "a directory where a file was", where
	// git shows `Subproject commit` and the two hashes.
	idx, _ := repo.Storer.Index()
	entryOf := indexLookup(idx)
	var bumps []string
	// The status came to it first, and failed where it matters that it is no config.
	declared, _ := readGitmodules(repo, wt.Filesystem, entryOf(gitmodules))
	if len(paths) > maxDiffFiles {
		paths, unseen = paths[:maxDiffFiles], len(paths)-maxDiffFiles
	}
	// Decided for every file before any is diffed, on a time of their own: the
	// matching of the lines may use up the call's, and is then coarser, which a
	// file's attributes cannot be.
	attributeTime := &statusBudget{ctx: ctx, deadline: statusDeadline(ctx)}
	convert := newConversions(req, repo, wt.Filesystem, entryOf, configs, cerr, attributeTime)
	how := make(map[string]conversion, len(paths))
	for _, path := range paths {
		if !strings.HasSuffix(path, "/") {
			how[path] = convert.of(path)
		}
	}
	switch verr := attributeTime.refusal(wt.Filesystem.Root()); {
	case ctx.Err() != nil:
		return nil, interrupted("the working tree")
	case verr != nil:
		return nil, verr
	}
	var unread []string
	// **An untracked file an ignore file that was not applied reaches is
	// named, never shown.** It is one the repository may keep out of git on
	// purpose, a .env beside the .gitignore that lists it, and git never
	// shows it: a caller who can pad that .gitignore past what one status
	// reads could otherwise have this diff show them the file whole.
	reach := notes.ignores.reach()
	for path, fs := range changesOf(status, paths) {
		if ctx.Err() != nil {
			return nil, interrupted("the working tree")
		}
		if fs.Worktree == git.Untracked && mayIgnore(reach, path) {
			skipped = append(skipped, withheld{path, "untracked under an ignore file that was not applied, " +
				"which may ignore it"})
			continue
		}
		if strings.HasSuffix(path, "/") {
			skipped = append(skipped, withheld{path, "it is a repository of its own, and not tracked"})
			continue
		}
		if fs.Worktree == notCompared {
			unread = append(unread, path)
			continue
		}
		if dirs.hold(path) {
			continue
		}
		disk, before := files.at(path), head
		linked := disk != nil && disk.Mode()&os.ModeSymlink != 0
		switch {
		case fs.Staging == git.Untracked:
			// HEAD may have a file at its name, which another change deletes.
			before = nil
		case fs.Staging == git.Deleted && fs.Worktree == git.Unmodified:
			// **What is on disk at the path is no part of its deletion**: it is an
			// untracked file, shown as one, or one git ignores, which is not shown
			// for having been tracked once, a file of secrets least of all.
			disk = nil
		}
		// A submodule that only the index records, and that has no directory on
		// disk, is neither side of this diff: the file HEAD has there is, and
		// the one on disk.
		if from, link := gitlinkAt(before, entryOf, path); link && (!from.IsZero() || disk != nil && disk.IsDir()) {
			var to plumbing.Hash
			dirty := ""
			if e := entryOf(path); disk != nil && disk.IsDir() && e != nil && e.Mode == filemode.Submodule {
				to = e.Hash
				if c := notes.checkouts[path]; fs.Worktree != git.Unmodified {
					if !c.at.IsZero() {
						to = c.at
					}
					if c.dirty {
						dirty = "-dirty"
					}
				}
			}
			if (from != to || dirty != "") && submoduleIgnore(configs, declared[path]) != "all" {
				bumps = append(bumps, submoduleLine(path, from, to)+dirty)
			}
			// git shows beside it the file HEAD has where the submodule is now, as
			// deleted, and the one on disk where HEAD has the submodule, as new.
			switch e := before.entry(path); {
			case disk != nil && !disk.IsDir():
				before = none
			case e != nil && e.Mode.IsFile():
				disk = nil
			default:
				continue
			}
		}
		if verr := gate(gatedAt(path, linked)); verr != nil {
			skipped = append(skipped, withheld{path, refusedBy(verr)})
			continue
		}
		if unread := how[path].through; unread != (readThrough{}) && fs.Worktree == git.Modified {
			skipped = append(skipped, withheld{path, unread.why()})
			continue
		}
		// **A file the status calls unmodified since it was staged is diffed as
		// it was staged**, which is what git diffs: what is on disk is that file
		// before git converted it, and only git can run it through a filter.
		var indexed, staged *index.Entry
		if e := entryOf(path); e != nil && kindOf(e.Mode) == filemode.Regular {
			indexed = e
		}
		if fs.Worktree == git.Unmodified {
			staged = indexed
		}
		from, to := sideSizes(repo, before, path, disk)
		if staged != nil {
			to, _ = repo.Storer.EncodedObjectSize(staged.Hash)
		}
		switch {
		case from > maxDiffBytes || to > maxDiffBytes:
			large = append(large, path)
			continue
		case patch.full():
			continue
		case from+to > budget:
			cut++
			continue
		}
		budget -= from + to
		// One file that cannot be read is named, and the rest of the diff is
		// still the answer: it returned on the first, so an untracked link to
		// a directory — bazel-out, a `current` pointing at a release — left
		// the caller with no patch at all, for a file git diffs as one line.
		var fp diff.FilePatch
		var coarsely bool
		var ferr error
		if staged != nil {
			fp, coarsely, ferr = diffStaged(before, path, staged, how[path].shown, deadline)
		} else {
			fp, coarsely, ferr = diffOneFile(tree, before, path, disk, how[path].shown, deadline, req.LinkTarget, trustMode, indexed, func(content string) (string, error) {
				return convert.asStored(path, content, how[path])
			})
		}
		// The gate's refusal at the open is named as the gate's refusal by
		// name above is: rta's own state reached by another name — a hard
		// link, or the file moved onto this one — is refused by the file's
		// identity there (boundDir).
		if verr := refusedByTheGate(ferr); verr != nil {
			skipped = append(skipped, withheld{path, refusedBy(verr)})
			continue
		}
		if ferr != nil {
			lost = lost || errors.Is(ferr, plumbing.ErrObjectNotFound)
			skipped = append(skipped, withheld{path, unreadable(ferr)})
			continue
		}
		if coarsely {
			coarse = append(coarse, path)
		}
		if fp != nil {
			patch.add(fp)
		}
	}
	rest := ""
	if len(bumps) > 0 {
		if patch.written.Len() > 0 {
			rest = "\n"
		}
		rest += strings.Join(bumps, "\n") + "\n"
	}
	// Named in the diff's own shape, the way a submodule bump is: the
	// caller asked what changed, and a file too large to show, or one it may
	// not read, is part of the answer rather than a row quietly missing from
	// it. git.status names the same paths to the same caller.
	rest += notDiffed(large, skipped) + dirs.String() + filesNotCompared(unread, notes.through) + pastBudget(cut) +
		notLookedAt(unseen) + matchedCoarsely(coarse)
	if len(unlisted) > 0 {
		rest += unlisted.String() + "\n"
	}
	if n := len(notes.ignores); n > 0 {
		rest += notes.ignores.sentence("ignore file", "the untracked files "+format.Plural(n, "it reaches", "they reach")+
			" are named rather than diffed") + "\n"
	}
	if unread := convert.attributes.unapplied(); len(unread) > 0 {
		rest += unread.sentence("attribute file", unread.asOnDisk()+", and one "+
			format.Plural(len(unread), "it calls", "they call")+" binary shown by its lines") + "\n"
	}
	if lost || len(dirs) > 0 {
		rest += missingWayOut(ctx, req, repo) + "\n"
	}
	return textOrEmpty(patch.with(rest, countNamed(large, skipped)+cut+unseen), only), nil
}

// trustsFileMode reports whether the execute bit of a file on disk is read as
// git reads it: core.fileMode, as the last of configs that sets it has it,
// which git sets off in a repository made on a filesystem that keeps no such
// bit.
func trustsFileMode(configs []scopedConfig, cerr error) bool {
	on := true
	if cerr != nil {
		return on
	}
	for _, f := range configs {
		if core := f.config.Raw.Section("core"); core.HasOption("filemode") {
			on = gitBool(core.Option("filemode"))
		}
	}
	return on
}

// changedPaths is every path the status holds a change for, in the order git
// prints a diff in: byte order of the whole path, the index's own.
//
// A status is a map, and the diff was built in its iteration order, which Go
// randomises: the same working tree gave its files in a different order on
// every call, so two answers to one question never compared equal, and a
// patch saved twice differed in every line.
func changedPaths(status git.Status) []string {
	paths := make([]string, 0, len(status))
	for path, fs := range status {
		if fs.Staging == git.Unmodified && fs.Worktree == git.Unmodified {
			continue
		}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// workingFiles looks up what the working tree holds at a path, the entry
// itself rather than what a symlink there points at — nil for nothing at
// all, which a deleted file and one removed since the status was read both
// are.
//
// The directory go-git reads the working tree from (worktreeDir), read with
// the os package's own calls, through the *os.Root that holds it open over
// MCP, and not through the go-billy filesystem go-git hands back: billy
// follows a symlink wherever it reads one, and rewrites an absolute link's
// text relative to its chroot, where git diffs a link as the text it holds.
//
// **Over MCP, from the directory it is held open by.** Read by name, a
// directory of the working tree swapped for a link out of the roots between
// this look and the read that follows had the diff read what the link led
// to: another link's text, diffed as the text of the one looked at.
//
// Nothing, too, behind a directory that has become a link. git stops at a
// symlink on the way to a path — a tracked notes/a.txt whose notes was
// replaced by a link to other/ is deleted, and notes is a new link — and so
// does go-git's status, which lists it deleted. A lstat of the whole path
// follows every link but the last, so the diff showed other/a.txt's content
// as the change to notes/a.txt, and named a file the gate refused for a link
// leading out of the root, where git has one deleted file to show. Each
// directory on the way is looked at once for the call, where a diff of ten
// thousand files two directories deep looked at the same hundred directories
// twenty thousand times.
type workingFiles struct {
	tree boundDir
	dirs map[string]bool
}

func newWorkingFiles(tree boundDir) *workingFiles {
	return &workingFiles{tree: tree, dirs: map[string]bool{}}
}

func (w *workingFiles) at(path string) os.FileInfo {
	if noFileOf(path) {
		return nil
	}
	return w.look(path)
}

func (w *workingFiles) look(path string) os.FileInfo {
	parts := strings.Split(path, "/")
	dir := ""
	for _, part := range parts[:len(parts)-1] {
		dir = pathpkg.Join(dir, part)
		real, seen := w.dirs[dir]
		if !seen {
			info, err := w.tree.Lstat(dir)
			real = err == nil && info.IsDir()
			w.dirs[dir] = real
		}
		if !real {
			return nil
		}
	}
	info, err := w.tree.Lstat(path)
	if err != nil {
		return nil
	}
	return info
}

// checkedOut reports whether the directory at path, where the index has a submodule,
// holds a checkout of it. One that does not, as a clone leaves it until it is
// initialised, says nothing of the commit the submodule is at, and git takes the one the
// index records.
func (w *workingFiles) checkedOut(path string) bool { return w.look(path+"/.git") != nil }

// sideSizes is the size of each side of a changed path, 0 for a side that is
// not there: the blob's recorded size and a stat of the entry on disk, so
// holding a file to maxDiffBytes and the lot to maxTotalDiffBytes costs no
// read of either.
func sideSizes(repo *git.Repository, head *headFiles, path string, disk os.FileInfo) (from, to int64) {
	if e := head.entry(path); e != nil {
		if size, err := repo.Storer.EncodedObjectSize(e.Hash); err == nil {
			from = size
		}
	}
	if disk != nil {
		to = disk.Size()
	}
	return from, to
}

// diffOneFile builds the patch for a single changed path: HEAD's committed
// content (empty for a file HEAD never had) against what's on disk right
// now (empty for a file the worktree deleted). shown is what its attributes say
// of it (conversion). coarsely says the deadline cut the matching of its lines
// short. tell is what the caller may be told a link holds (readWorktreeEntry),
// indexed the file the index holds at path, nil where it holds none, and stored a
// file's content as git would store it (conversions).
func diffOneFile(tree boundDir, head *headFiles, path string, disk os.FileInfo, shown shownAs, deadline time.Time,
	tell func(dir, target string) string, trustMode bool, indexed *index.Entry, stored func(content string) (string, error),
) (fp diff.FilePatch, coarsely bool, err error) {
	from, oldContent, err := committed(head, path)
	if err != nil {
		return nil, false, err
	}

	var to *diffFile
	newContent := ""
	if disk != nil {
		content, mode, err := readWorktreeEntry(tree, path, disk, tell)
		if err != nil {
			return nil, false, err
		}
		newContent = content
		// The execute bit is the file's own, as git reads it, unless the
		// filesystem is one where git is told not to trust it (core.fileMode
		// off): then it is the one the index holds, where `git update-index
		// --chmod` stages it, and a file the index does not hold has none. A
		// script that gained its bit was a change the diff did not show,
		// beside a status that listed it, and so was one staged by hand while
		// the mode HEAD has stood here.
		if mode == filemode.Regular {
			if newContent, err = stored(content); err != nil {
				return nil, false, err
			}
			switch {
			case trustMode && disk.Mode().Perm()&0o111 != 0:
				mode = filemode.Executable
			case trustMode:
			case indexed != nil:
				mode = indexed.Mode
			}
		}
		to = &diffFile{path: path, hash: plumbing.ZeroHash, mode: mode}
	}
	return patchOf(from, to, oldContent, newContent, shown, deadline)
}

// diffStaged is diffOneFile for a file that is on disk as it was staged,
// against what the index holds of it.
func diffStaged(head *headFiles, path string, staged *index.Entry, shown shownAs, deadline time.Time) (
	diff.FilePatch, bool, error,
) {
	from, oldContent, err := committed(head, path)
	if err != nil {
		return nil, false, err
	}
	newContent, err := head.contents("what was staged of it", &object.TreeEntry{Hash: staged.Hash, Mode: staged.Mode})
	if err != nil {
		return nil, false, err
	}
	return patchOf(from, &diffFile{path: path, hash: staged.Hash, mode: staged.Mode}, oldContent, newContent, shown, deadline)
}

// committed is the side of a patch HEAD has of path and its content, nil and
// empty for a file it never had: a directory's entry is of its tree, and a
// submodule's of a commit in another repository, and neither is one.
func committed(head *headFiles, path string) (*diffFile, string, error) {
	e := head.entry(path)
	if e == nil || e.Mode == filemode.Dir || e.Mode == filemode.Submodule {
		return nil, "", nil
	}
	body, err := head.contents("what HEAD has of it", e)
	if err != nil {
		return nil, "", err
	}
	return &diffFile{path: path, hash: e.Hash, mode: e.Mode}, body, nil
}

// patchOf is the patch between two sides of a file, nil for one with nothing
// to show. shown is what the file's attributes say of it. coarsely says the
// deadline cut the matching of its lines short.
func patchOf(from, to *diffFile, oldContent, newContent string, shown shownAs, deadline time.Time) (
	fp diff.FilePatch, coarsely bool, err error,
) {
	if oldContent == newContent {
		// **The same text is not the same change.** A file made executable,
		// a file added with nothing in it and one emptied and removed all have
		// the text they had, and are changes git shows as headers with no
		// lines: `old mode 100644 / new mode 100755`, `new file mode 100644`.
		// Dropped here, git.status listed the path and git.diff said nothing of
		// it, so a script that gained its execute bit or a file that appeared
		// empty was a change the answer to "what changed in them" left out.
		switch {
		case from == nil && to == nil, from != nil && to != nil && from.mode == to.mode:
			return nil, false, nil
		case from != nil && to != nil:
			// The same content, so the same blob: the encoder then writes the
			// mode lines and nothing else, as git does for a mode-only change.
			to.hash = from.hash
		}
		return &filePatch{from: from, to: to, bare: true}, false, nil
	}
	if shown.binary(from, oldContent) || shown.binary(to, newContent) {
		return &filePatch{from: from, to: to, binary: true}, false, nil
	}
	lines, err := matchedLines(oldContent, newContent, deadline)
	if err != nil {
		return nil, false, err
	}
	return &filePatch{from: from, to: to, chunks: lines.chunks()}, lines.cut, nil
}

// readWorktreeEntry is the content git diffs for what is at path, and the
// mode it records it under. A symlink is its text, as git stores and diffs
// one: read through it instead, a retargeted link showed the new target's
// contents where git shows the new name.
//
// **A link's text is a name, and the caller may not be told every name.**
// Over MCP a link inside the root holding /outside/project told an agent
// confined to the root a name outside it, which fs.tree lists such a link
// without and a path argument's link is refused without. tell is the
// surface's rule for it (plugin.Request.LinkTarget), the one fs.tree asks: a
// target naming only places under the roots is diffed as the text it is,
// and any other link is named, not diffed, by the phrase the surface gives
// in its place, rather than diffed as though that phrase were its text. A
// terminal, and every surface that confines nothing, tells every target.
// The side HEAD records is the repository's content, which git.diff
// --commit and git.blame show whole, and is not asked about.
func readWorktreeEntry(tree boundDir, path string, disk os.FileInfo, tell func(dir, target string) string) (
	string, filemode.FileMode, error,
) {
	full := tree.join(path)
	if disk.Mode()&os.ModeSymlink != 0 {
		target, err := tree.Readlink(path)
		if err != nil {
			return "", 0, err
		}
		if told := tell(filepath.Dir(full), target); told != target {
			return "", 0, notDiffable("a symbolic link to " + told)
		}
		return target, filemode.Symlink, nil
	}
	// **Only a regular file is opened, and never in a way that can wait.**
	// go-git's status lists a named pipe as untracked, and opening one with
	// no writer blocks in open(2) until a writer comes — which no context
	// can interrupt, so git_diff never answered and each call held an OS
	// thread for good. A pipe, a socket or a device is named instead, and git
	// tracks none of them. The open is non-blocking and the file it reached
	// is held to the one the lstat saw, so a regular file swapped for a pipe
	// or a link in between is named as changed rather than waited on or read
	// through.
	if !disk.Mode().IsRegular() {
		return "", 0, notAFile(disk.Mode())
	}
	f, err := tree.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, disk) {
		return "", 0, notDiffable("it changed while it was being read")
	}
	// No further than the size the lstat saw, which is what the budget
	// counted, and what git reads too: a file still being written to is
	// diffed as it was when it was measured, rather than for as long as it
	// keeps growing.
	data, err := io.ReadAll(io.LimitReader(f, disk.Size()))
	if err != nil {
		return "", 0, err
	}
	return string(data), filemode.Regular, nil
}

// notDiffable is a reason a diff does not show a file that is the reason
// whole, rather than one the operating system gave for failing to read it.
type notDiffable string

func (n notDiffable) Error() string { return string(n) }

// notAFile names what is on disk in place of a file, by its kind.
func notAFile(m os.FileMode) notDiffable {
	switch {
	case m&os.ModeNamedPipe != 0:
		return "a named pipe, which git does not track"
	case m&os.ModeSocket != 0:
		return "a socket, which git does not track"
	case m&(os.ModeDevice|os.ModeCharDevice) != 0:
		return "a device, which git does not track"
	case m.IsDir():
		return "a directory where a file was"
	}
	return "not a regular file"
}

// unreadable is why a changed file could not be read, as the diff names it:
// the operating system's reason, without the absolute path it carries, since
// the line already names the file.
func unreadable(err error) string {
	var reason notDiffable
	if errors.As(err, &reason) {
		return string(reason)
	}
	var lost *lostObject
	if errors.As(err, &lost) {
		return lost.Error()
	}
	var pe *iofs.PathError
	if errors.As(err, &pe) {
		return "cannot read it: " + pe.Err.Error()
	}
	return "cannot read it: " + err.Error()
}

// isBinary mirrors git's own heuristic closely enough for this purpose: real
// text has no reason to contain a NUL byte, and diffing one byte-for-byte
// against another as if both were lines of text produces output nobody
// could read anyway.
func isBinary(content string) bool {
	for i := 0; i < len(content); i++ {
		if content[i] == 0 {
			return true
		}
	}
	return false
}

// textOrEmpty is a working tree's patch, which is empty when nothing is
// uncommitted — and empty is the answer, not a sentence about it. The body
// was that sentence, so every format carried it: `rta git diff > x.patch` on
// a clean tree wrote "no uncommitted changes" into the patch, and -o json
// handed it to a script as the diff. The sentence is for a screen alone.
func textOrEmpty(body string, only narrowed) view.View {
	empty := "no uncommitted changes"
	if !only.whole() {
		empty += " in " + only.to
	}
	return view.Text{Body: body, Syntax: "diff", Empty: empty}
}

// The four small types below implement plumbing/format/diff's Patch,
// FilePatch, File and Chunk interfaces for a diff this package computed
// itself — the working tree against HEAD, which go-git has no built-in
// comparison for, and a commit against its parent, whose go-git patch
// matches lines with no bound on the time it takes (commitPatch) — reusing
// the library's own unified-diff encoder rather than hand-formatting
// `diff --git`/`@@` text.

type onePatch struct {
	file diff.FilePatch
}

func (p onePatch) FilePatches() []diff.FilePatch { return []diff.FilePatch{p.file} }
func (p onePatch) Message() string               { return "" }

// patchText encodes one file's patch on its own, which is the same text as encoding it
// among the others (the encoder writes one after another and adds no separator): a patch
// with no lines can be told apart afterwards, and **a diff keeps the text of a file and not
// the changes it was made of**, which for short lines take many times what the text does
// and would be held for every file at once.
func patchText(fp diff.FilePatch) string {
	var out strings.Builder
	_ = diff.NewUnifiedEncoder(&out, diff.DefaultContextLines).Encode(onePatch{fp})
	encoded := out.String()
	if own, ok := fp.(*filePatch); ok {
		encoded = own.abbreviated(encoded)
		if own.bare {
			encoded = withoutPathLines(encoded)
		}
	}
	return encoded
}

// patchHashLen is how much of a content's name the index line of a patch has.
//
// More than the seven characters a commit is shown by: nobody types these, and
// `git apply --3way` looks the content up by them where the text no longer fits, so
// they have to name one object in a repository of any size. Twelve is what the
// largest ones are kept with.
const patchHashLen = 12

// abbreviated is fp's encoded patch with the names of its two contents cut to
// patchHashLen, as git writes them: whole, the line that holds them is 95 cells
// between a header of forty and the lines of the patch, and a terminal broke it in
// three.
//
// **Not of a file it says no more of than that it is binary.** The two names are
// then all there is of the change, and git applies such a patch by looking the new
// content up by its whole name, or refuses it (`without full index line`).
//
// Looked for from the start and after a line break: the header is first, so no line
// of the file is taken for its own, and no name in it holds a break.
func (fp *filePatch) abbreviated(encoded string) string {
	if fp.binary {
		return encoded
	}
	from, to := plumbing.ZeroHash.String(), plumbing.ZeroHash.String()
	if fp.from != nil {
		from = fp.from.hash.String()
	}
	if fp.to != nil {
		to = fp.to.hash.String()
	}
	return strings.Replace(encoded, "\nindex "+from+".."+to,
		"\nindex "+from[:patchHashLen]+".."+to[:patchHashLen], 1)
}

// withoutPathLines is a file patch's header with the `--- a` and `+++ b` lines
// that end it taken off, where they are there.
//
// **A file with no lines has a header and nothing after it.** `git diff` of
// an empty file added or removed prints `diff --git`, the mode and the index
// line, and stops: `--- /dev/null` and `+++ b/x` name the two sides of a hunk
// there is none of. go-git's encoder writes them all the same, and for a patch
// marked binary a `Binary files differ` line instead, which is false of a file
// with no content and which `git apply` refuses (missing binary patch data).
func withoutPathLines(encoded string) string {
	body := strings.TrimSuffix(encoded, "\n")
	rest, plus, _ := cutLastLine(body)
	rest, minus, ok := cutLastLine(rest)
	if !ok || !strings.HasPrefix(plus, "+++ ") || !strings.HasPrefix(minus, "--- ") {
		return encoded
	}
	return rest + "\n"
}

// cutLastLine is s without its last line, and that line.
func cutLastLine(s string) (rest, last string, ok bool) {
	i := strings.LastIndexByte(s, '\n')
	if i < 0 {
		return "", s, false
	}
	return s[:i], s[i+1:], true
}

type filePatch struct {
	from, to *diffFile
	chunks   []diff.Chunk
	binary   bool
	// bare is a patch of two sides with no lines: an empty file added or
	// removed, or a mode change, which is a header and nothing else.
	bare bool
}

func (fp *filePatch) IsBinary() bool { return fp.binary }

func (fp *filePatch) Files() (from, to diff.File) {
	if fp.from != nil {
		from = fp.from
	}
	if fp.to != nil {
		to = fp.to
	}
	return
}

func (fp *filePatch) Chunks() []diff.Chunk { return fp.chunks }

type diffFile struct {
	path string
	hash plumbing.Hash
	mode filemode.FileMode
}

func (f *diffFile) Hash() plumbing.Hash     { return f.hash }
func (f *diffFile) Mode() filemode.FileMode { return f.mode }
func (f *diffFile) Path() string            { return f.path }

// regular reports whether f is a file, and neither a link nor a side that is not
// there: the only kind git asks the attributes of.
func (f *diffFile) regular() bool { return f != nil && kindOf(f.mode) == filemode.Regular }

type textChunk struct {
	content string
	op      diff.Operation
}

func (c *textChunk) Content() string      { return c.content }
func (c *textChunk) Type() diff.Operation { return c.op }
