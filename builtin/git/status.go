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
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func statusCapability() plugin.Capability {
	return plugin.Capability{
		ID:           "git.status",
		Title:        "Changes",
		Summary:      "What has changed in the working tree, staged and unstaged",
		Safety:       plugin.Read,
		HostSpecific: true,
		Idempotent:   true,
		Description: "The structured equivalent of `git status --porcelain`: one row per path with a staged " +
			"change, an unstaged change, or neither yet. A path a merge stopped on " +
			"is listed as git lists it (UU, AA, UD, DU). A staged move with the content unchanged is one row, " +
			"`R` with `old -> new` in Path; with an edit it stays a `D` and an `A`. A submodule moved to " +
			"another commit, or with a change inside it, is listed as modified, honouring its ignore setting. " +
			"A file taken out of the index and kept on disk (`git rm --cached`) is the two rows git prints, " +
			"the `D` that is staged and the untracked file. An untracked directory with a repository of its own, a " +
			"clone or a worktree kept inside the checkout, is one row, `name/`, as git lists it, and one that " +
			"cannot be read is named in a warning. " +
			"A file is compared as git stores it: its line endings, its `$Id$` under `ident`, and UTF-16 or UTF-32 " +
			"as UTF-8 under `working-tree-encoding` (.gitattributes, core.attributesFile, core.autocrlf); one git " +
			"reads through a filter first, as git-lfs has it do, is `not compared` where its bytes differ, since a filter " +
			"is a program and none is run, and so is one in any other encoding, or whose text is broken in its own. " +
			"It ignores what git ignores (.gitignore, info/exclude, core.excludesFile) up to 1 MiB and 10000 " +
			"patterns; a pattern file past that, or a .gitignore that is a symbolic link, is skipped with a " +
			"warning. Past two seconds it " +
			"is refused as git.status.timeout, never answered with a cleaner tree.",
		Agent: "One row per staged, unstaged or untracked path. A path a merge stopped on is UU, AA, UD or DU, " +
			"as in git; a staged move with unchanged content is one `R` row, `old -> new`. " +
			"A submodule moved or changed inside is modified; an untracked repository is one row, `name/`. " +
			"`not compared` is a file git reads through a filter, " +
			"never run, or an encoding but UTF-8, 16 or 32. Ignore files apply, up to 1 MiB and 10000 patterns; a " +
			"larger one, or a symlinked .gitignore, is skipped with a warning. Past two seconds it is refused: " +
			"git.status.timeout.",
		Inputs: []plugin.Field{
			pathField("repository path, or a subdirectory of one"),
		},
		Actions: []plugin.Action{openDiff("")},
		Run:     runStatus,
	}
}

// openDiff is enter on a row of the status: the diff of the file it is about.
func openDiff(section string) plugin.Action {
	return plugin.Action{Key: "enter", Label: "diff", Target: "git.diff", Source: plugin.ActionRow, Section: section}
}

// pathCell is a changed path as a row draws it (statusPath), and in the TUI the
// path of the file beside it, for the key that opens its diff.
//
// **A row names its file from the repository's root, and git.diff takes one from
// where rta runs**, as every path is taken and as git takes one. Handed on as
// drawn, the path was another file's, or nobody's, from any directory but the
// root; and a rename's row draws two names, neither of which is a file's. No
// other surface has the key, and what a script or an agent reads stays the path
// alone.
func pathCell(root, path string, s *git.FileStatus, surface plugin.Surface) view.Cell {
	c := view.Plain(statusPath(path, s))
	if file := filepath.Join(root, filepath.FromSlash(path)); surface == plugin.SurfaceTUI && view.ValueOK(view.KindName, file) {
		c.Value = file
	}
	return c
}

// statusLetters mirrors `git status --porcelain`'s own two-column
// vocabulary exactly, so a row here reads the same way to someone who
// already knows the CLI's output. The one state git has no letter for, since
// it never leaves a file in it, is in words, which nobody takes for a letter
// they do not know.
var statusLetters = map[git.StatusCode]string{
	git.Unmodified:         " ",
	git.Untracked:          "?",
	git.Modified:           "M",
	typeChanged:            "T",
	git.Added:              "A",
	git.Deleted:            "D",
	git.Renamed:            "R",
	git.Copied:             "C",
	git.UpdatedButUnmerged: "U",
	notCompared:            "not compared",
}

func statusLetter(c git.StatusCode) string {
	if s, ok := statusLetters[c]; ok {
		return s
	}
	return "?"
}

func runStatus(ctx context.Context, req plugin.Request) (view.View, error) {
	repo, done, verr := openRepo(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer done()
	wt, err := worktreeOf(repo)
	if err != nil {
		return nil, view.Errorf("git.status.worktree", "no working tree here: %v", err).
			WithHint("a bare repository has no working tree to report on").WithInput("path")
	}
	status, notes, err := worktreeStatus(ctx, statusDeadline(ctx), repo, wt, req)
	if err != nil {
		return nil, stoppedBy(ctx, req, repo, err, statusFailed("git.status.failed", err))
	}
	pairRenames(repo, status)

	var pathKind view.ColumnKind
	if req.Surface() == plugin.SurfaceTUI {
		pathKind = view.KindName
	}
	t := view.Table{Columns: []view.Column{
		{Name: "Path", Kind: pathKind},
		{Name: "Staged"},
		{Name: "Worktree"},
	}, Empty: "nothing to commit, working tree clean"}
	paths := make([]string, 0, len(status))
	for p := range status {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for p, fs := range changesOf(status, paths) {
		t.Add(pathCell(wt.Filesystem.Root(), p, fs, req.Surface()), view.Plain(statusLetter(fs.Staging)),
			view.Plain(statusLetter(fs.Worktree)))
	}
	t.Total = len(t.Rows)
	if n := len(notes.ignores); n > 0 {
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "git.status.ignore",
			Message: notes.ignores.sentence("ignore file", format.Plural(n, "what it ignores", "what they ignore")+" is listed as untracked"),
			Hint:    "`git status` lists what git ignores; git itself applies none of a pattern file past 100 MB",
		})
	}
	if n := len(notes.attributes); n > 0 {
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "git.status.attributes",
			Message: notes.attributes.sentence("attribute file", notes.attributes.asOnDisk()),
			Hint:    "`git status` compares each file as git stores it",
		})
	}
	if len(notes.unlisted) > 0 {
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "git.status.unlisted",
			Message: notes.unlisted.String(),
			Hint: "`git status` passes over " + format.Plural(len(notes.unlisted), "it", "them") + " too: make " +
				format.Plural(len(notes.unlisted), "it", "them") + " readable, or add an ignore rule for what is none of the repository's",
		})
		t.Empty = "nothing to list, and not all of the working tree could be read"
	}
	t.Warnings = append(t.Warnings, notComparedWarnings(notes.through)...)
	if len(notes.lost) > 0 {
		t.Warnings = append(t.Warnings, notes.lost.warning(missingWayOut(ctx, req, repo)))
		t.Empty = "nothing to list, and not all of HEAD could be compared"
	}
	return t, nil
}

// worktreeStatus is wt's status, as go-git's Worktree.Status reads it but
// through noSubmodules, so that reading it writes nothing, with no
// ignore file of go-git's applying (statusFiles), and each untracked path it
// lists put to git's own rules instead (ignoresRead), which read the ignore
// files git applies at the root that go-git does not find
// (rootExcludeSources) and hold every ignore file to what one status
// applies; with a file taken out of the index and kept told as both of its
// changes (markTakenOut); and with a change of kind told apart from a change of content
// (kindChanges). The ignore files it did not apply come with it. req is the
// call, whose path gate a file the config names is put to. Every capability
// that reports the working tree's state asks for it here.
//
// All of it is held to deadline, and to ctx, and refused past either
// (statusBudget): the error is then the refusal, a *view.Error, which the
// caller hands on as it is (statusFailed).
//
// The execute bit is a change where git trusts the one on disk, and nowhere
// else (indexModes).
//
// And each file go-git compared by its bytes is compared as git compares it,
// its line endings as git stores them (conversions), and one git was told not
// to look at is left out (leaveOutMarked).
func worktreeStatus(ctx context.Context, deadline time.Time, repo *git.Repository, wt *git.Worktree,
	req plugin.Request,
) (git.Status, statusNotes, error) {
	return worktreeStatusAt(ctx, deadline, repo, wt, req, 0)
}

// statusNotes is what a status could not settle, for its reader to be told
// beside it: the ignore files and the attribute files it did not apply, what git
// reads each file it left not compared through (notCompared), the directories of
// HEAD that could not be read (takeLost), and those of the working tree that could not be
// listed (unlistedDirs). And checkouts is what each submodule's directory
// holds, for a diff to name.
type statusNotes struct {
	ignores, attributes unapplied
	unlisted            unlistedDirs
	through             map[string]readThrough
	lost                lostDirs
	checkouts           map[string]checkout
}

// worktreeStatusAt is worktreeStatus for a working tree depth submodules down,
// which is how far the status that reads submodules has followed them
// (submodules).
func worktreeStatusAt(ctx context.Context, deadline time.Time, repo *git.Repository, wt *git.Worktree,
	req plugin.Request, depth int,
) (git.Status, statusNotes, error) {
	notes := statusNotes{lost: lostDirs{}}
	storer := repo.Storer
	store, onDisk := storageOf(repo)
	if onDisk {
		storer = unmarkedIndex{noSubmodules{store}}
	}
	// Not where HEAD's own tree cannot be read: nothing staged could then be told, and
	// go-git's error is the answer.
	head := headFilesOf(repo)
	root := wt.Filesystem.Root()
	budget := &statusBudget{ctx: ctx, deadline: deadline}
	trees := treesOf(storer, budget)
	if head != nil {
		storer = trees
	}
	configs, cerr := gitConfigs(ctx, req, repo)
	files := &repoFiles{req: req}
	defer files.close()
	read := newIgnoresRead(rootExcludeSources(repo, configs, cerr, root, files),
		cerr == nil && ignoreCase(configs), wt.Filesystem, budget)
	idx, err := repo.Storer.Index()
	if err != nil {
		idx = nil
	}
	entryOf := indexLookup(idx)
	disk := wt.Filesystem
	if !trustsFileMode(configs, cerr) {
		disk = indexModes{Filesystem: disk, entryOf: entryOf}
	}
	look := &beneathRoots{req: req}
	defer look.close()
	var opened, whole []string
	unlisted := unlistedDirs{}
	reader, err := git.Open(storer, disk)
	if err != nil {
		return nil, notes, err
	}
	bounded, err := reader.Worktree()
	if err != nil {
		return nil, notes, err
	}
	bounded.Filesystem = standInFiles{statusFiles{Filesystem: disk, budget: budget, opened: &opened, entryOf: entryOf,
		tracks: indexHolds(idx), ignored: read.ignored, nested: nestedRepositories{root: root, look: look}, whole: &whole,
		unlisted: unlisted}}
	bounded.Excludes = []gitignore.Pattern{keepEverything{}}
	status, err := bounded.Status()
	// Looked at before go-git's own error, which a read refused for the
	// budget made, and after a status it answered, where go-git passed over a
	// read refused so: a file it could not open to hash is one it calls
	// modified.
	if verr := budget.refusal(root); verr != nil {
		return nil, notes, verr
	}
	if verr := trees.refusal("the status of the working tree at " + root); verr != nil {
		return nil, notes, verr
	}
	if err != nil {
		return nil, notes, err
	}
	trueNames(status, head, entryOf)
	markTakenOut(repo, status, budget)
	for _, dir := range whole {
		status[dir] = &git.FileStatus{Staging: git.Untracked, Worktree: git.Untracked}
	}
	read.dropIgnored(status)
	var tree boundDir
	if onDisk {
		if tree, err = worktreeDir(req, wt); err != nil {
			return nil, notes, err
		}
	}
	if idx != nil {
		restoreHanded(disk, idx, status, budget)
		markUnmerged(idx, status)
		markIntentToAdd(idx, status)
		if onDisk {
			in := submodules{budget: budget, req: req, files: files, configs: configs, root: root, disk: newWorkingFiles(tree), depth: depth}
			declared, err := readGitmodules(repo, wt.Filesystem, entryOf(gitmodules))
			if err != nil && slices.ContainsFunc(idx.Entries, func(e *index.Entry) bool { return e.Mode == filemode.Submodule }) {
				// git looks into it once there is a submodule, and fails.
				return nil, notes, err
			}
			if notes, err = in.compare(idx, status, declared); err != nil {
				return nil, notes, err
			}
		}
	}
	if onDisk {
		kindChanges(repo, tree, status, budget)
		if idx != nil {
			how := newConversions(req, repo, disk, entryOf, configs, cerr, budget)
			maps.Copy(notes.through, how.settle(status, opened))
			notes.attributes = how.attributes.unapplied()
			leaveOutMarked(store.Storage, idx, status, notes.through, configs)
		}
	}
	if verr := budget.refusal(root); verr != nil {
		return nil, notes, verr
	}
	head.takeLost(status, notes.lost)
	if name, found := firstControlPath(maps.Keys(status)); found {
		return nil, notes, controlPathError{name, status[name]}
	}
	notes.ignores, notes.unlisted = read.unapplied(), unlisted
	return status, notes, nil
}

// Which stages an index holds for a path, as bits: the common ancestor's,
// ours, and theirs.
const (
	stageAncestor = 1 << iota
	stageOurs
	stageTheirs
)

// unmergedByStages is the porcelain pair git lists a path under in "Unmerged
// paths", by which of its three stages the index holds. X is what the
// ancestor's side did to the path and Y what the other's did; a pair no other
// state go-git reports is ever one of (a path is never both added and
// deleted, or unmerged, anywhere else).
var unmergedByStages = map[int][2]git.StatusCode{
	stageAncestor | stageOurs | stageTheirs: {git.UpdatedButUnmerged, git.UpdatedButUnmerged},
	stageOurs | stageTheirs:                 {git.Added, git.Added},
	stageAncestor | stageOurs:               {git.UpdatedButUnmerged, git.Deleted},
	stageAncestor | stageTheirs:             {git.Deleted, git.UpdatedButUnmerged},
	stageOurs:                               {git.Added, git.UpdatedButUnmerged},
	stageTheirs:                             {git.UpdatedButUnmerged, git.Added},
	stageAncestor:                           {git.Deleted, git.Deleted},
}

// markUnmerged tells a path a merge left unresolved as git tells it, UU and
// the rest of the seven, where go-git has no such state and reports the path
// as an ordinary change.
//
// **A conflicted merge listed its conflicts as edits.** An index holds one
// entry per path, at stage 0, until a merge cannot decide one: then it holds
// up to three, the common ancestor's (stage 1), ours (2) and theirs (3), and
// which of them exist is what git reads the kind of conflict from. go-git's
// status compares the index to HEAD and to the disk by path, so a path with
// stages and no stage 0 came out as modified on both sides, M and M, and one
// deleted on a side as an add or an edit, none of which says the file still
// needs a decision. `git.status` showed a repository in the middle of a
// failed merge as a few modified files, and nothing in the table separated
// the ones to resolve from the ones the merge brought in cleanly.
func markUnmerged(idx *index.Index, status git.Status) {
	held := map[string]int{}
	for _, e := range idx.Entries {
		switch e.Stage {
		case index.AncestorMode:
			held[e.Name] |= stageAncestor
		case index.OurMode:
			held[e.Name] |= stageOurs
		case index.TheirMode:
			held[e.Name] |= stageTheirs
		}
	}
	for path, stages := range held {
		pair := unmergedByStages[stages]
		status[path] = &git.FileStatus{Staging: pair[0], Worktree: pair[1]}
	}
}

// isUnmerged reports whether s is one of the seven pairs markUnmerged writes.
func isUnmerged(s *git.FileStatus) bool {
	for _, pair := range unmergedByStages {
		if s.Staging == pair[0] && s.Worktree == pair[1] {
			return true
		}
	}
	return false
}

// submoduleIgnore is what the config files git reads, and .gitmodules
// (readGitmodules), say to leave out of a submodule's status: the
// submodule's own setting in a config file over the one .gitmodules gives it,
// and either over diff.ignoreSubmodules, the later of two files over the
// earlier, as git reads them. One that .gitmodules does not declare has no name
// for a setting of its own to be kept under, its path or any other.
//
// Each is all, dirty, untracked or none, in small letters, and any other is passed over:
// git leaves nothing out for it.
func submoduleIgnore(configs []scopedConfig, declared declaredSubmodule) string {
	ignore := ""
	set := func(to string) {
		if to = strings.TrimSpace(to); slices.Contains([]string{"all", "dirty", "untracked", "none"}, to) {
			ignore = to
		}
	}
	for _, f := range configs {
		if opt := f.config.Raw.Section("diff"); opt.HasOption("ignoreSubmodules") {
			set(opt.Option("ignoreSubmodules"))
		}
	}
	set(declared.ignore)
	for _, f := range configs {
		sec := f.config.Raw.Section("submodule")
		if declared.name == "" || !sec.HasSubsection(declared.name) {
			continue
		}
		if sub := sec.Subsection(declared.name); sub.HasOption("ignore") {
			set(sub.Option("ignore"))
		}
	}
	return ignore
}

// namesASubmodule reports whether git takes name for a submodule's
// (check_submodule_name): the directory of its repository is made from it, and one that
// leads out of there is passed over, with what is set under it.
func namesASubmodule(name string) bool {
	return name != "" && !slices.Contains(strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }), "..")
}

// declaredSubmodule is what the working tree's .gitmodules says of one: the
// name its settings are kept under in the config files, and its ignore.
type declaredSubmodule struct{ name, ignore string }

// readGitmodules is the submodules the working tree's .gitmodules declares, by
// path. Read as git reads it for a status, from the working tree, but only if
// it is a regular file of its own. git's status follows one that is a link, which
// git itself never writes, and one that pointed elsewhere would make this read
// what the repository does not hold: what such a one says to leave out is
// listed. Where the working tree has none it is the staged one, the index's
// entry for it, nil where there is none. One a merge stopped on declares nothing,
// on disk or not, as in git. The error is that of a file that is no config.
//
// A path is the submodule's own, to the letter: `lib/` or `./lib` is no name of the one at
// lib, and what is said under it leaves nothing out.
func readGitmodules(repo *git.Repository, tree billy.Filesystem, staged *index.Entry) (map[string]declaredSubmodule, error) {
	if staged != nil && staged.Stage != 0 {
		return nil, nil
	}
	var f io.ReadCloser
	info, err := tree.Lstat(gitmodules)
	switch {
	case err == nil && info.Mode().IsRegular() && info.Size() <= maxConfigBytes:
		f, err = tree.Open(gitmodules)
	case errors.Is(err, os.ErrNotExist) && staged != nil:
		var blob *object.Blob
		if blob, err = repo.BlobObject(staged.Hash); err == nil && blob.Size <= maxConfigBytes {
			f, err = blob.Reader()
		}
	}
	if err != nil || f == nil {
		return nil, nil //nolint:nilerr // one that cannot be read declares nothing, as in git
	}
	defer func() { _ = f.Close() }()
	// The one on disk was held to maxConfigWork when the repository was opened, and the
	// staged one is by nothing yet.
	content, err := io.ReadAll(io.LimitReader(f, maxConfigBytes))
	if err != nil || new(configWork).add(content) != nil {
		return nil, nil //nolint:nilerr // as above
	}
	lines, err := fileLines(content)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", gitmodules, err)
	}
	out := map[string]declaredSubmodule{}
	for _, sub := range rawOf(lines).Section("submodule").Subsections {
		path := strings.TrimSpace(sub.Option("path"))
		if path == "" || !namesASubmodule(sub.Name) {
			continue
		}
		out[path] = declaredSubmodule{name: sub.Name, ignore: sub.Option("ignore")}
	}
	return out, nil
}

// statusFailed is why a status could not be read, as a capability reports it:
// the refusal worktreeStatus made where it made one, and code with go-git's
// reason otherwise.
func statusFailed(code string, err error) *view.Error {
	var verr *view.Error
	if errors.As(err, &verr) {
		return verr
	}
	return readFailed(code, "reading status", trackedWayOut, err)
}

// readFailed is why a read of the repository's files failed, as a capability
// reports it: code, and what was being done, with go-git's reason, or the
// reason in words for the one go-git states as a path it will not read.
//
// **A name git accepts stopped a status, and said so in go-git's words.** Git
// takes any byte but NUL and / in a file name, an escape character included,
// and go-git's tree reader refused a path holding a control character, on the
// ground that checking one out would write it into a terminal or a file name
// as it is. One such file committed anywhere in a repository made git.status
// and git.diff fail whole, with "from: invalid path "a\x1b[31mb": contains
// control character": which side of the comparison "from" was, and what to do
// about it, left for the reader to work out. The path is named, escaped, and
// so is the way out: git lists it and git renames it. The refusal is rta's own
// now (controlPathRefusal), and what go-git still words so is put the same way,
// with wayOut.
func readFailed(code, what, wayOut string, err error) *view.Error {
	var listed controlPathError
	if errors.As(err, &listed) {
		return controlPathRefusal(what, listed.name, listed.wayOut())
	}
	const phrase = "contains control character"
	if msg := err.Error(); strings.Contains(msg, phrase) {
		name := ""
		if _, after, found := strings.Cut(msg, "invalid path "); found {
			if quoted, _, ok := quotedPrefixOf(after); ok {
				name = quoted
			}
		}
		return controlPathRefusal(what, name, wayOut)
	}
	if verr := brokenHead(err); verr != nil {
		return verr
	}
	verr := view.Errorf(code, "%s: %v", what, unnamed(err))
	if errors.Is(err, errIndexNotWhole) {
		verr = verr.WithHint(indexWayOut)
	}
	return verr
}

// controlPathRefusal is the refusal of a repository with a path in it that
// holds a control character, which names the path as Go writes a string and
// says the way out.
//
// **A refusal of rta's own, since go-git stopped making it for it.** Its tree
// reader refused such a name until 5.19.3, whose walks for status and for a
// diff between trees take any name git does, and every path was then shown to
// the reader with the character taken out (textclean.Terminal), so a file
// called `bad<ESC>[31mred.txt` was listed as `badred.txt`, a name no file has.
// Refused when the path is one that would be shown, then, and not for one left
// in HEAD that nothing lists.
//
// The way out is not the same for each: a file git tracks (trackedWayOut), one it
// does not, or not any more (controlPathError.wayOut), and one a commit holds
// (committedWayOut).
func controlPathRefusal(what, name, wayOut string) *view.Error {
	named := ""
	if name != "" {
		named = " " + strconv.Quote(name)
	}
	return view.Errorf("git.path.control", "%s: a path in this repository holds a control character:%s", what, named).
		WithHint("a control character in a name cannot be shown as written, and left out it names another file: " + wayOut)
}

// trackedWayOut is for a file git tracks. HEAD has the old name until the rename
// is committed, and a status lists it until then.
const trackedWayOut = "`git ls-files` shows the path, `git mv` renames it, and this reads once that is committed"

// committedWayOut is for a path of the commit called hash: nothing renames a file
// in a commit that is made, and the rest of it can be read.
func committedWayOut(hash string) string {
	return "`git show " + hash + "` shows the path, and `file` narrows this to what else the commit changed"
}

// firstControlPath is the first of names, in the order strings sort, that
// holds a control character, as go-git's tree reader counts one: a byte under
// 0x20, or DEL.
func firstControlPath(names iter.Seq[string]) (string, bool) {
	first, found := "", false
	for name := range names {
		if !hasControlByte(name) || (found && name >= first) {
			continue
		}
		first, found = name, true
	}
	return first, found
}

// controlPathError is a status that listed a path holding a control character,
// and what it lists of it.
//
// Not a *view.Error on its way out of worktreeStatus: one that is, is a refusal
// of the call, and but for the one of its time (statusTimeout) it fails an overview
// whole, where a status it could not read is a row of it. readFailed makes the
// refusal from it.
type controlPathError struct {
	name string
	is   *git.FileStatus
}

// wayOut is the hint that ends the refusal where it is followed. `git mv`
// refuses to rename a file git does not track, and `git ls-files` does not show
// it; and a name that is only in HEAD by now, after that very `git mv` or a
// `git rm`, is listed until the commit that takes it out is made.
func (e controlPathError) wayOut() string {
	switch {
	case takenOut(e.is):
		return "`git status` shows the path, `mv` renames the file, and this reads once its deletion is committed"
	case e.is.Worktree == git.Untracked:
		return "`git status` shows the path and `mv` renames it, after which this reads"
	case e.is.Staging == git.Deleted:
		return "`git status` shows the path, and this reads once its deletion is committed"
	}
	return trackedWayOut
}

func (e controlPathError) Error() string {
	return "path " + strconv.Quote(e.name) + " holds a control character"
}

func hasControlByte(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// quotedPrefixOf is the Go-quoted string s opens with, unquoted, and what
// follows it.
func quotedPrefixOf(s string) (value, rest string, ok bool) {
	prefix, err := strconv.QuotedPrefix(s)
	if err != nil {
		return "", "", false
	}
	value, err = strconv.Unquote(prefix)
	return value, s[len(prefix):], err == nil
}

// statusBudget is the time one call spends reading the working tree's
// status, and what it had read when the time ran out, for the refusal to
// say.
//
// **go-git's status costs what the working tree holds, and nothing bounded
// it.** It lists every directory, hashes every file whose timestamp no longer
// matches the index's, and walks every untracked directory, ignored or not; a
// hundred thousand rewritten files cost one git.status 7 s of CPU, where git
// takes 1.4 s. And matching the untracked files against ignore patterns costs
// the files times the patterns, within the bounds on either: ten thousand of
// each, the patterns heavy with stars, cost 30 s (lastMatch).
//
// So a call reads the working tree for statusTime, or until the caller stops
// waiting, and each read and each step of matching looks at the clock
// (statusFiles, lastMatch, wildmatch). Past it nothing more is read, and the
// call is refused rather than answered from what it had read: a status with
// part of the tree unread is a cleaner tree than the one there, its unread
// changes missing and the files it had not yet matched listed as untracked,
// a secret among them for git.diff to show.
type statusBudget struct {
	ctx      context.Context
	deadline time.Time
	over     error
	steps    int
	// What the status had read when the time ran out: the directories it
	// listed, the files it opened, and, once go-git had walked the tree, the
	// untracked files it had to match and how many it had.
	dirs, files, untracked, matched int
}

// statusTime is how long one call reads the working tree's status for: the
// two seconds a call matches lines in (matchTime) and a blame walks its
// history in, the one budget of time a call here has for work in proportion
// to what a caller can write. It is a clean checkout of some two hundred
// thousand files, twice the Linux kernel's; Chromium's half million is past
// it, and `git status` reads that one. git.diff matches its lines in what the
// status leaves of its own two seconds, as it did before the status was held
// to them. A variable so a test can lower it.
var statusTime = 2 * time.Second

// statusDeadline is when a call stops reading the working tree's status:
// statusTime from now, or the caller's own deadline when that comes first.
func statusDeadline(ctx context.Context) time.Time {
	deadline := time.Now().Add(statusTime)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		return d
	}
	return deadline
}

// statusTimeout is the code of the refusal of a status that ran past its time,
// which an overview tells from every other: its other lines stand without the tree.
const statusTimeout = "git.status.timeout"

// errStatusTime is a read the status's budget no longer allows.
var errStatusTime = errors.New("the status ran past its time")

// past reports whether the call has run past its deadline, or its caller
// stopped waiting for it, and remembers which the first time. A nil budget
// never runs out.
func (b *statusBudget) past() bool {
	if b == nil {
		return false
	}
	if b.over == nil {
		switch {
		case b.ctx.Err() != nil:
			b.over = b.ctx.Err()
		case !time.Now().Before(b.deadline):
			b.over = errStatusTime
		}
	}
	return b.over != nil
}

// tick is past for one step of matching, which costs so much less than
// reading the clock that the clock is read at every 256th.
func (b *statusBudget) tick() bool {
	switch {
	case b == nil:
		return false
	case b.over != nil:
		return true
	}
	if b.steps++; b.steps%256 != 0 {
		return false
	}
	return b.past()
}

// refuse is the error a read the budget no longer allows fails with.
func (b *statusBudget) refuse(op, path string) error {
	return &iofs.PathError{Op: op, Path: path, Err: b.over}
}

// refusal is the call refused for its budget, on the working tree at root,
// saying what it had read by then; nil where the budget has not run out.
func (b *statusBudget) refusal(root string) *view.Error {
	switch {
	case b.over == nil:
		return nil
	case !errors.Is(b.over, errStatusTime):
		return view.Errorf("git.status.cancelled", "the status of the working tree at %s was interrupted", root)
	}
	read := fmt.Sprintf("it had listed %s and opened %s of it by then", format.CountOf(b.dirs, "directory"),
		format.CountOf(b.files, "file"))
	if b.matched < b.untracked {
		read = fmt.Sprintf("it had matched %d of its %s against the ignore patterns by then", b.matched,
			format.CountOf(b.untracked, "untracked file"))
	}
	return view.Errorf(statusTimeout, "the status of the working tree at %s took longer than the %v one "+
		"call spends reading it: %s", root, statusTime, read).
		WithHint("`git status` reads it at a terminal; rta refuses rather than answer with the part it had " +
			"read, which would show a cleaner tree than the one there")
}

// typeChanged is the code git gives a path whose kind changed, which go-git's
// status has no code for.
const typeChanged git.StatusCode = 'T'

// kindChanges marks T each path of status whose kind changed where go-git
// marked it M: between HEAD and the index for the staged half, between the
// index and what is on disk for the other, as `git status --porcelain` marks
// them.
//
// **A kind is git's, not the filesystem's.** git records a file, a symbolic
// link or a submodule, and it takes anything on disk that is not a link or a
// directory for a file: a named pipe in place of a tracked file is M in git,
// and a pipe in place of a tracked link is T. The pipe is judged by a lstat
// and never opened — open(2) on one with no writer waits for one, which no
// context interrupts (readWorktreeEntry) — and go-git's status did not open
// it either, finding no mode of git's for it.
//
// Only a path already marked M is looked at, so a clean tree costs nothing
// more; the index is read again for one that is not. And what is on disk is
// read a directory at a time, the kind of each entry coming with its name,
// where a lstat of each path doubled the cost of a status of a hundred
// thousand rewritten files, 14 s on top of go-git's 5 s. Each listing is held to the
// call's budget, as the status's own are (statusBudget).
func kindChanges(repo *git.Repository, tree boundDir, status git.Status, budget *statusBudget) {
	var modified []string
	staged := false
	for path, fs := range status {
		if fs.Staging == git.Modified || fs.Worktree == git.Modified {
			modified = append(modified, path)
			staged = staged || fs.Staging == git.Modified
		}
	}
	if len(modified) == 0 {
		return
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return
	}
	entryOf := indexLookup(idx)
	var head *headFiles
	if staged {
		head = headFilesOf(repo)
	}
	kinds := map[string]map[string]os.FileMode{}
	for _, path := range modified {
		entry := entryOf(path)
		if entry == nil {
			continue
		}
		fs := status[path]
		if fs.Staging == git.Modified {
			if was := head.entry(path); was != nil && kindOf(was.Mode) != kindOf(entry.Mode) {
				fs.Staging = typeChanged
			}
		}
		if fs.Worktree == git.Modified {
			if kind, ok := entryKind(kinds, tree, path, budget); ok && !kind.IsDir() && diskKind(kind) != kindOf(entry.Mode) {
				fs.Worktree = typeChanged
			}
		}
	}
}

// entryKind is the kind of what is on disk at path, as its directory's
// listing gives it without a lstat, and whether there is anything there;
// kinds holds each directory's listing, read once. The directories on the way
// are real ones for a path go-git's status marked M, which does not walk
// through a link; over MCP each listing is read from the directory the
// working tree is held open by (worktreeDir), and a directory swapped for a
// link out of it since the status is no listing at all.
func entryKind(kinds map[string]map[string]os.FileMode, tree boundDir, path string, budget *statusBudget) (
	os.FileMode, bool,
) {
	dir, name := pathpkg.Split(path)
	listing, ok := kinds[dir]
	if !ok {
		if budget.past() {
			return 0, false
		}
		budget.dirs++
		listing = map[string]os.FileMode{}
		if entries, err := tree.ReadDir(dir); err == nil {
			for _, e := range entries {
				listing[e.Name()] = e.Type()
			}
		}
		kinds[dir] = listing
	}
	kind, ok := listing[name]
	return kind, ok
}

// kindOf is the kind git records an entry of mode as: a file, executable or
// not, a symbolic link, or a submodule.
func kindOf(mode filemode.FileMode) filemode.FileMode {
	switch mode {
	case filemode.Symlink, filemode.Submodule:
		return mode
	}
	return filemode.Regular
}

// diskKind is the kind git takes what is on disk for, a directory aside: a
// symbolic link, and a file for anything else, a pipe or a device included.
func diskKind(mode os.FileMode) filemode.FileMode {
	if mode&os.ModeSymlink != 0 {
		return filemode.Symlink
	}
	return filemode.Regular
}

// noSubmodules is a repository's storage whose config names no submodule, for the status
// to read.
//
// **go-git's status wrote.** For each submodule the config names it asks
// Submodule.Repository for the submodule's HEAD, and that initialises a
// repository under .git/modules/<name> when it finds none there: a config,
// a HEAD, objects and refs, and a .git file in the submodule's directory. A
// checkout whose submodules were initialised and never cloned, which is what
// `git submodule init` alone leaves, or one whose submodule keeps its own
// repository in its directory as older git did, had git.status, git.diff and
// git.overview each write into it, from capabilities that read. Left out of the
// config the status reads, a submodule is read as being at the commit the index
// records, and nothing is written; what is on disk is compared afterwards
// (submodules). The config is the one openAt hands git.Open, too (decidedFormat),
// since the status opens the repository a second time through it.
type noSubmodules struct{ onDisk }

func (s noSubmodules) Config() (*config.Config, error) {
	cfg, err := decidedFormat{s.Storage}.Config()
	if err != nil {
		return nil, err
	}
	clear(cfg.Submodules)
	return cfg, nil
}
