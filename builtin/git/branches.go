package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func branchesCapability() plugin.Capability {
	return plugin.Capability{
		ID:           "git.branches",
		Title:        "Branches",
		Summary:      "Local branches, what each tracks, and which one is checked out",
		Safety:       plugin.Read,
		HostSpecific: true,
		Idempotent:   true,
		Description: "Every local branch, alphabetically, with the checked-out one marked, the remote branch " +
			"it tracks, and how far the two have drifted as of the last fetch; nothing here touches " +
			"the network. `gone` in Status means the tracked remote branch no longer exists, what " +
			"`git fetch --prune` leaves behind and the usual sign a merged branch can go. With `all`, " +
			"remote-tracking branches follow as `remotes/<remote>/<name>`. A detached HEAD is its own " +
			"row, and a branch checked out in another worktree is marked `worktree`: git refuses to " +
			"check it out here. What a branch tracks is read from every file of config git reads, " +
			"over MCP from the repository's own, as `git.remotes` reads a remote.",
		Agent: "Every local branch, with the checked-out one marked, the remote branch it " +
			"tracks and how far the two have drifted as of the last fetch. `gone` in Status means the " +
			"tracked remote branch no longer exists, the usual sign a merged branch can go. `all` adds " +
			"remote-tracking branches as `remotes/<remote>/<name>`. A detached HEAD is its own row, and a " +
			"branch checked out in another worktree is marked `worktree`. Tracking is read as `git.remotes` reads a remote.",
		Inputs: []plugin.Field{
			pathField("repository path, or a subdirectory of one"),
			{Name: "all", Type: plugin.Bool, Config: "all", Help: "include remote-tracking branches"},
		},
		Actions: []plugin.Action{openLog("")},
		Run:     runBranches,
	}
}

// openLog is the key on a branch that opens its history, on the list of them and on the
// section of a page that holds the same one. No row says which repository it is a branch
// of, so the page does.
func openLog(section string) plugin.Action {
	return plugin.Action{Key: "enter", Label: "log", Target: "git.log", Source: plugin.ActionRow, Section: section,
		Seed: map[string]string{"path": plugin.FromPage, "range": "Name"}}
}

// branchCell is a branch as its row draws it, and in the TUI what `range` takes for it
// beside that, for the key that opens its history. No other surface has the key, and what
// a script or an agent reads stays the name alone.
func branchCell(drawn, named string, surface plugin.Surface) view.Cell {
	c := view.Plain(drawn)
	if surface == plugin.SurfaceTUI && view.ValueOK(view.KindName, named) {
		c.Value = named
	}
	return c
}

// ownName is the shortest name that ref goes by and no other commit does.
//
// **A branch's name alone can be another commit's.** git looks for a tag before it looks for
// a branch, so with both called `v1` the history of `v1` is the tag's; a word in capitals is
// first a file git keeps of its own, as ORIG_HEAD is; and forty hexadecimal digits are a hash.
func ownName(ref plumbing.ReferenceName, taken map[plumbing.ReferenceName]bool) string {
	short := ref.Short()
	if plumbing.IsHash(short) || strings.Trim(short, "ABCDEFGHIJKLMNOPQRSTUVWXYZ_-") == "" ||
		taken[plumbing.ReferenceName("refs/"+short)] || taken[plumbing.NewTagReferenceName(short)] {
		return ref.String()
	}
	return short
}

func runBranches(ctx context.Context, req plugin.Request) (view.View, error) {
	repo, done, verr := openRepo(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer done()

	head, err := repo.Head()
	detached := false
	var currentBranch string
	switch {
	case err != nil:
		// No commits yet (an empty repository) or no HEAD at all — neither
		// is an error the caller did anything wrong to reach, so this is
		// reported as zero branches rather than a failure.
	case head.Name().IsBranch():
		currentBranch = head.Name().Short()
	default:
		detached = true
	}

	locals, remotes, broken, err := branchRefs(repo)
	if err != nil {
		return nil, view.Errorf("git.branches.failed", "listing branches: %v", err)
	}
	pieces, err := shownConfig(ctx, req, repo)
	if verr := refusedByTheGate(err); verr != nil {
		return nil, verr
	}
	if err == nil {
		err = remoteConfigRefusal(pieces)
	}
	if err != nil {
		return nil, view.Errorf("git.branches.failed", "reading what each branch tracks: %v", err)
	}
	tracks := configuredUpstreams(pieces)
	elsewhere := checkedOutElsewhere(req, repo)
	all := refsOnce(repo)

	t := view.Table{Columns: []view.Column{
		{Name: "Name", Kind: view.KindName},
		{Name: "Current"},
		{Name: "Upstream"},
		{Name: "Status"},
	}, Empty: "no branches yet: a branch is made by its first commit",
		Warnings: unfollowedIncludes("git.branches", "an upstream set there is missing from this table", pieces)}
	taken := map[plumbing.ReferenceName]bool{}
	if req.Surface() == plugin.SurfaceTUI {
		for _, ref := range all() {
			taken[ref.Name()] = true
		}
	}
	if detached {
		t.Add(branchCell("(detached at "+shortHash(head.Hash())+")", head.Hash().String(), req.Surface()),
			view.Plain("yes"), view.Plain(""), view.Plain(""))
	}
	for _, ref := range locals {
		name := ref.Name().Short()
		current := ""
		switch {
		case name == currentBranch:
			current = "yes"
		case elsewhere[name]:
			current = "worktree"
		}
		upstream, status := upstreamStatus(repo, all, tracks, name, ref.Hash())
		t.Add(branchCell(name, ownName(ref.Name(), taken), req.Surface()), view.Plain(current), view.Plain(upstream), view.Plain(status))
	}
	if req.Bool("all") {
		for _, ref := range remotes {
			t.Add(view.Plain("remotes/"+ref.Name().Short()), view.Plain(""), view.Plain(""), view.Plain(""))
		}
	}
	if !req.Bool("all") {
		broken = slices.DeleteFunc(broken, func(ref string) bool { return !plumbing.ReferenceName(ref).IsBranch() })
	}
	if len(broken) > 0 {
		t.Warnings = append(t.Warnings, brokenRefs(broken))
	}
	t.Total = len(t.Rows)
	return t, nil
}

// brokenRefs is the warning for refs, which hold no commit and are not listed.
func brokenRefs(refs []string) view.Error {
	n, more := len(refs), ""
	if n > 5 {
		refs, more = refs[:5], fmt.Sprintf(" and %d more", n-5)
	}
	return view.Error{
		Code: "git.branches.broken",
		Message: fmt.Sprintf("%d %s not listed, since no commit is written in %s: %s%s", n,
			format.Plural(n, "branch is", "branches are"), format.Plural(n, "its file", "their files"), strings.Join(refs, ", "), more),
		Hint: refWayOut(n),
	}
}

// branchRefs returns the local and the remote-tracking branches, each sorted
// by name, and the refs of either that hold no commit (refsOf).
//
// One pass over every reference rather than repo.Branches() plus a second
// walk: the two lists come from the same namespace and the remote-tracking
// side needs a filter Branches() does not offer anyway. `origin/HEAD` is the
// one remote ref skipped — it is a pointer at another branch, not a branch,
// and `git branch -a` shows it only as an arrow.
func branchRefs(repo *git.Repository) (locals, remotes []*plumbing.Reference, broken []string, err error) {
	refs, none, err := refsOf(repo)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, r := range refs {
		switch {
		case r.Name().IsBranch():
			locals = append(locals, r)
		case r.Name().IsRemote() && r.Type() == plumbing.HashReference:
			remotes = append(remotes, r)
		}
	}
	for name := range none {
		if name.IsBranch() || name.IsRemote() {
			broken = append(broken, name.String())
		}
	}
	sort.Strings(broken)
	byName := func(refs []*plumbing.Reference) {
		sort.Slice(refs, func(i, j int) bool { return refs[i].Name() < refs[j].Name() })
	}
	byName(locals)
	byName(remotes)
	return locals, remotes, broken, nil
}

// refsOf is the references of repo, and the names of those whose file holds neither a commit
// nor the name of another one.
//
// **A machine that stopped while git wrote one leaves it empty.** git passes over each with a
// warning, and one of them failed the listing of all the others. Where packed-refs still has
// the name, what it says is where the ref was before, which git does not answer with.
func refsOf(repo *git.Repository) (refs []*plumbing.Reference, none map[plumbing.ReferenceName]bool, err error) {
	none = map[plumbing.ReferenceName]bool{}
	if store, ok := storageOf(repo); ok {
		refsOfNothing(store.Filesystem(), "refs", none)
	}
	all, err := repo.References()
	if err != nil {
		return nil, nil, err
	}
	defer all.Close()
	err = all.ForEach(func(r *plumbing.Reference) error {
		if r.Type() == plumbing.HashReference && r.Hash().IsZero() {
			none[r.Name()] = true
		}
		if !none[r.Name()] {
			refs = append(refs, r)
		}
		return nil
	})
	return refs, none, err
}

// refsOfNothing gives none each ref under dir whose file is shorter than the name of a commit
// and is not the name of another ref. A directory that cannot be listed is go-git's to say.
func refsOfNothing(fs billy.Filesystem, dir string, none map[plumbing.ReferenceName]bool) {
	infos, _ := fs.ReadDir(dir)
	for _, info := range infos {
		name := pathpkg.Join(dir, info.Name())
		switch {
		case info.IsDir():
			refsOfNothing(fs, name, none)
		case holdsNoCommit(fs, name, info):
			none[plumbing.ReferenceName(name)] = true
		}
	}
}

// holdsNoCommit reports whether the file name of a ref, which info is of, is shorter than the
// name of a commit and is not the name of another ref.
func holdsNoCommit(fs billy.Filesystem, name string, info os.FileInfo) bool {
	if info.Size() >= 2*int64(len(plumbing.ZeroHash)) {
		return false
	}
	content, err := readGitDirFile(fs, name)
	held := strings.TrimSpace(string(content))
	return info.Size() == 0 || err == nil && !plumbing.IsHash(held) && !strings.HasPrefix(held, "ref:")
}

// refOfNothing is why a ref whose file holds no commit names none.
type refOfNothing plumbing.ReferenceName

func (r refOfNothing) Error() string { return "no commit is written in the file of " + string(r) }

// brokenHead is the refusal of a call that asks for the commit HEAD is at, where the branch it
// is on has none (refOfNothing), and nil for any other err.
func brokenHead(err error) *view.Error {
	var ref refOfNothing
	if !errors.As(err, &ref) {
		return nil
	}
	return view.Errorf("git.head.broken", "%s, which HEAD is on", ref.Error()).WithHint(refWayOut(1))
}

// refWayOut is what can be done about n such refs.
func refWayOut(n int) string {
	return "git does not read " + format.Plural(n, "it", "them") + " either: once such a file is deleted from the git " +
		"directory, `git branch <name> <commit>` makes the branch again, and the last line of the file of that name under " +
		"logs/ has its commit"
}

// upstreamStatus names what a branch tracks, as tracks holds it
// (configuredUpstreams), and how the two stand.
//
// A configured upstream whose remote-tracking ref is missing is `gone`, and
// that is decided from the branch's own config section rather than through
// upstreamOf: upstreamOf falls back to a same-named remote ref precisely so
// that a never-pushed clone still reports one, and that fallback would turn a
// deleted remote branch into "no upstream" — the one case this column exists
// to make visible. The counts are what `git branch -vv` prints, from the same
// bounded walk the overview tile uses (distanceOf).
func upstreamStatus(repo *git.Repository, all func() []*plumbing.Reference, tracks map[string]upstream, branch string,
	tip plumbing.Hash,
) (upstream, status string) {
	if u := tracks[branch]; u.configured() {
		name, at := u.tracked()
		if name == "" {
			return "", ""
		}
		ref, err := repo.Reference(at, true)
		if err != nil {
			return name, "gone"
		}
		return name, drift(repo, tip, ref.Hash())
	}
	name, at := upstreamOf(all, tracks, branch)
	if name == "" {
		return "", ""
	}
	ref, err := repo.Reference(at, true)
	if err != nil {
		return name, ""
	}
	return name, drift(repo, tip, ref.Hash())
}

func drift(repo *git.Repository, tip, upstream plumbing.Hash) string {
	d := distanceOf(repo, tip, upstream)
	if d.cut {
		return "differs, shallow clone"
	}
	var parts []string
	if d.ahead > 0 {
		parts = append(parts, "ahead "+atLeast(d.ahead, d.aheadMore))
	}
	if d.behind > 0 {
		parts = append(parts, "behind "+atLeast(d.behind, d.behindMore))
	}
	if len(parts) == 0 {
		return "up to date"
	}
	return strings.Join(parts, ", ")
}

// maxHeadBytes is more than a HEAD file holds: "ref: " and a branch name.
const maxHeadBytes = 4096

// checkedOutElsewhere is the branches checked out in a worktree other than
// this one, which `git branch` marks with a "+": git refuses to check one of
// them out here, and a table that showed them as free sent the reader into
// that refusal.
//
// Read from the git directories alone — worktrees/<name>/HEAD under the
// common directory, and the common directory's own HEAD when this is a
// linked worktree — so no worktree's path is read, let alone shown: a
// worktree can sit anywhere, and its path is the thing a root may not
// disclose. The common directory was judged when the repository was opened,
// and is opened here as that judgement left it (openBoundDir), so a link
// swapped in since still cannot lead out of the roots.
//
// An answer that cannot be read is no marker, never an error: nothing here
// is the reason a caller asked, and git.branches without the marker is what
// it was.
func checkedOutElsewhere(req plugin.Request, repo *git.Repository) map[string]bool {
	store, ok := storageOf(repo)
	if !ok {
		return nil
	}
	own := store.Filesystem()
	common := commonGitDir(own)
	judged, verr := req.Confine("path", common)
	if verr != nil {
		return nil
	}
	dir, err := openBoundDir(req, judged)
	if err != nil {
		return nil
	}
	defer dir.Close()

	elsewhere := map[string]bool{}
	note := func(name string) {
		if branch := headFileBranch(dir, name); branch != "" {
			elsewhere[branch] = true
		}
	}
	linked := commonDir(own) != ""
	// A bare repository has no checkout of its own to be on a branch.
	if linked && filepath.Base(common) == gitDirName {
		note("HEAD")
	}
	entries, err := dir.ReadDir("worktrees")
	if err != nil {
		return elsewhere
	}
	for _, e := range entries {
		note(filepath.Join("worktrees", e.Name(), "HEAD"))
	}
	return elsewhere
}

// headFileBranch is the branch the HEAD file at name in dir is on, "" for a
// detached one or one that cannot be read as a HEAD file.
func headFileBranch(dir boundDir, name string) string {
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(f, maxHeadBytes))
	if err != nil {
		return ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: ")
	if !ok {
		return ""
	}
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok {
		return ""
	}
	return branch
}
