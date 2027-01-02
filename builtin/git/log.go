package git

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	defaultLogLimit = 20
	maxLogLimit     = 500
)

func logCapability() plugin.Capability {
	return plugin.Capability{
		ID:           "git.log",
		Title:        "Commits",
		Summary:      "Recent commit history",
		Safety:       plugin.Read,
		HostSpecific: true,
		Idempotent:   true,
		Description: "The most recent commits reaching HEAD, newest first — hash, author, date and " +
			"the message's own first line, each a table row rather than text to parse. `range` names " +
			"another branch, tag or commit to list the history of, or two of them as git takes them: " +
			"`main..feature` is what feature has and main has not, counted, and HEAD stands for a side left " +
			"out. `file` " +
			"narrows any of these to commits that touched one path — a file, or anything beneath a " +
			"directory — the structured equivalent of `git log -- <path>`. In a shallow clone it ends " +
			"where the clone does, and says so. It reads 100000 commits at most, for ten seconds, and says " +
			"where it stopped.",
		Agent: "Commits reaching HEAD, or of `range`, newest first: hash, author, date and the message's first line.",
		Inputs: []plugin.Field{
			pathField("repository path, or a subdirectory of one"),
			{Name: "limit", Type: plugin.Int, Config: "log.limit", Default: defaultLogLimit, Min: 1, Max: maxLogLimit,
				Help: "how many of the most recent commits to show"},
			{Name: "file", Type: plugin.Path, Help: fileHelp("commits touching this file or directory")},
			{Name: "range", Type: plugin.String, Suggest: suggestRanges,
				Help: "a branch, tag or commit in place of HEAD, or main..feature for what feature adds to main"},
		},
		Actions: []plugin.Action{openPatch("", "range")},
		Run:     runLog,
	}
}

func runLog(ctx context.Context, req plugin.Request) (view.View, error) {
	repo, done, verr := openRepo(ctx, req)
	if verr != nil {
		return nil, orRange(req.Surface(), verr)
	}
	defer done()

	t := view.Table{Columns: []view.Column{
		{Name: "Hash", Role: view.RoleID},
		{Name: "Author"},
		{Name: "Date", Kind: view.KindTimestamp},
		{Name: "Message", Role: view.RoleTitle},
	}, Empty: "no commits yet"}
	asked := req.String("range") != ""
	r := revRange{to: "HEAD"}
	if asked {
		if r, verr = rangeOf(req); verr != nil {
			return nil, verr
		}
		if r.dots == "..." {
			return nil, view.Errorf("git.range.invalid", "%s is what either side has and the other has not, and a log lists one side", r).
				WithHint(r.from + ".." + r.to + " lists what " + r.to + " has and " + r.from + " has not").WithInput("range")
		}
	}
	path, narrowed := "", ""
	if file := req.String("file"); file != "" {
		rel, verr := repoFile(repo, file, req.Surface(), req.Surface().InputName("file"))
		if verr != nil {
			return nil, verr.WithInput("file")
		}
		if path = rel; rel != "." {
			narrowed = rel
		}
	}
	commits, err := commitsOf(repo)
	if err != nil {
		return nil, view.Errorf("git.log.failed", "reading where this shallow clone's history ends: %v", err)
	}
	stopped := view.Errorf("git.log.cancelled", "the log was interrupted")
	var tip, without plumbing.Hash
	if asked {
		from, to, verr := r.ends(ctx, req, repo, commits, "git.log.unresolved", stopped)
		if verr != nil {
			return nil, verr
		}
		if tip = to.Hash; from != nil {
			without = from.Hash
		}
	} else {
		// A repository with no commits yet has an empty history, as git.branches
		// answers it has no branches, rather than go-git's "reference not found".
		head, err := repo.Head()
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return t, nil
		}
		if verr := brokenHead(err); verr != nil {
			return nil, verr
		}
		if err != nil {
			return nil, view.Errorf("git.log.failed", "reading log: %v", err)
		}
		tip = head.Hash()
	}
	limit := req.Int("limit")
	list, err := listCommits(ctx, repo, commits, tip, without, path, limit)
	for _, h := range list.commits {
		c, unread := object.GetCommit(commits, h)
		if err = cmp.Or(err, unread); err != nil {
			break
		}
		t.Add(view.Plain(shortHash(c.Hash)), view.Plain(firstLine(c.Author.Name)),
			view.Ago(c.Author.When), view.Plain(firstLine(c.Message)))
	}
	switch {
	case ctx.Err() != nil:
		return nil, stopped
	case err != nil:
		return nil, stoppedBy(ctx, req, repo, err, view.Errorf("git.log.failed", "walking log: %v", unnamed(err)))
	}
	t.Total, t.More, t.Empty = list.total, list.more, r.none(list, narrowed)
	if list.more {
		older := olderCommits(req.Surface(), len(t.Rows), limit, narrowed != "")
		if asked {
			older.Message = r.String() + " continues past its newest " + format.CountOf(len(t.Rows), "commit")
		}
		t.Warnings = append(t.Warnings, older)
	}
	if list.stopped > 0 {
		t.Warnings = append(t.Warnings, stoppedLog(list.stopped))
	}
	switch {
	case list.ended && r.dots != "":
		t.Warnings = append(t.Warnings, shallowRange(r))
	case list.ended:
		t.Warnings = append(t.Warnings, shallowHistory())
	}
	return t, nil
}

// stoppedLog says that a log read as many commits as one reads, and that there are more.
//
// Not advisory, and the table does not say it has more, as for a shallow clone
// (shallowHistory): a larger limit reads no further.
func stoppedLog(read int) view.Error {
	return view.Error{
		Code:    "git.log.stopped",
		Message: "this stopped after reading " + format.CountOf(read, "commit") + ", and the history goes on past them",
		Hint:    "`git log` itself reads on",
	}
}

// openPatch is enter on a row that names a commit: the patch of that commit, in
// the repository the list was read from. The file is left alone, since the row is
// about the whole commit and holds no file: without the word, the hash was taken
// for one (plugin.NoColumn). So is each of left, an input of the list that the patch
// of one commit has no use for.
func openPatch(section string, left ...string) plugin.Action {
	seed := map[string]string{"commit": "Hash", "file": plugin.NoColumn}
	for _, input := range left {
		seed[input] = plugin.NoColumn
	}
	return plugin.Action{Key: "enter", Label: "patch", Target: "git.diff", Source: plugin.ActionRow, Section: section, Seed: seed}
}

// olderCommits says that the history goes on past the commits shown, in place
// of the total a cut list has no cheap way to give.
//
// **A total equal to the rows sent says the history is whole.** The handshake
// tells every agent that a table's total counts every row there is and that
// more than the rows sent means the list is cut, so a log answering `total: 5`
// with five rows read as a repository of exactly five commits, in a free read,
// at every limit. The walk already holds the answer to the question that
// matters: the callback is handed the commit after the last one shown, or it is
// not, and one commit past the limit is all the cut costs to see. Counting the
// whole history to put a number beside twenty rows would walk every commit a
// large repository has, and with `file` every tree a commit touched, so there
// is no number: the total is absent when the list was cut and exact when the
// walk ran out of commits first.
//
// An advisory warning and no cursor: the commits shown are all there, and no
// input goes on from the last of them. `range` starts at another commit, and what
// that one reaches is not the rest of the list where two branches are in it.
// `limit` reaches five hundred back and `file` follows one path as far as it goes.
//
// A range that leaves commits out is counted all the same, since which those are is
// known once every one was read (listCommits): its total is beside the warning.
//
// The way on is what the call has not already used. A log already narrowed to
// one path, at the most `limit` allows, was told to narrow it by the one input
// it had spent, which is no advice at all: what is left to it is a deeper path.
func olderCommits(sf plugin.Surface, shown, limit int, narrowed bool) view.Error {
	hint := sf.InputName("file") + " narrows it to the commits that touched one path"
	if narrowed {
		hint = "a narrower path in " + sf.InputName("file") + " narrows it further"
	}
	if limit < maxLogLimit {
		hint = sf.InputName("limit") + " shows more, up to " + strconv.Itoa(maxLogLimit) + "; " + hint
	}
	return view.Error{
		Code:     "git.log.older",
		Advisory: true,
		Message:  "the history continues past the newest " + format.CountOf(shown, "commit"),
		Hint:     hint,
	}
}

// within is the filter `git log -- <path>` applies to the paths a commit
// changed: the path itself, or anything beneath it when it names a directory.
//
// **A directory matched nothing.** LogOptions.FileName compares a changed
// path with the name for equality, so `--file deploy` answered "no commit
// reaching HEAD touched deploy" in a repository where most of the commits
// had: a plain falsehood, in the sentence that exists so an empty table is
// not read as a failure. The description promised `git log -- <path>`, and
// git takes a directory there.
func within(rel string) func(string) bool {
	if rel == "." {
		return func(string) bool { return true }
	}
	below := rel + "/"
	return func(changed string) bool { return changed == rel || strings.HasPrefix(changed, below) }
}

// suggestCommitLimit is how far back a completion looks. A commit anybody is
// naming by hand is a recent one; walking further is work done per keystroke
// for answers nobody scrolls to.
const suggestCommitLimit = 20

// suggestCommits offers recent commits of the repository being asked about,
// short hash and the message's own first line.
//
// A revision is the one input in this plugin that nobody retypes correctly,
// and the answer is entirely local: the object store on this machine, no
// network and no process.
func suggestCommits(ctx context.Context, req plugin.Request) []string {
	return offered(ctx, req, func(repo *git.Repository) []string { return recentCommits(ctx, repo) })
}

// offered is what from finds to offer in the repository being asked about.
//
// Deliberately not openRepo, which clones a remote endpoint into memory. That
// is right for a run somebody asked for and wrong on a keystroke — a --path
// naming a URL simply offers nothing rather than fetching a repository because
// somebody pressed tab.
func offered(ctx context.Context, req plugin.Request, from func(*git.Repository) []string) []string {
	path, file := req.String("path"), req.String("file")
	if path == "" {
		path = cmp.Or(file, ".")
	}
	if ep, err := transport.NewEndpoint(path); err == nil && ep.Protocol != "file" {
		return nil
	}
	// Found and opened as a run finds and opens it, which opens no pipe
	// planted in the repository: completion's two-second bound cannot
	// interrupt an open(2) any more than a caller can.
	var root string
	var verr *view.Error
	if path == file {
		root, _, verr = repositoryOf(req, file)
	} else {
		root, verr = repoRoot(req, path)
	}
	if verr != nil {
		return nil
	}
	files := &repoFiles{req: req}
	defer files.close()
	repo, verr := openAt(ctx, req, files, root, path, readsObjects)
	if verr != nil {
		return nil
	}
	defer release(repo)
	return from(repo)
}

// recentCommits are the newest commits HEAD reaches, as completion offers them.
func recentCommits(ctx context.Context, repo *git.Repository) []string {
	head, err := repo.Head()
	if err != nil {
		return nil
	}
	commits, err := commitsOf(repo)
	if err != nil {
		return nil
	}
	list, _ := listCommits(ctx, repo, commits, head.Hash(), plumbing.ZeroHash, "", suggestCommitLimit)
	var out []string
	for _, h := range list.commits {
		if c, err := object.GetCommit(commits, h); err == nil {
			out = append(out, shortHash(c.Hash)+"\t"+firstLine(c.Message))
		}
	}
	return out
}

// firstLine is a commit's own summary line — the part every git tool that
// shows one line per commit already treats as the headline, the rest being
// a body nobody expects in a table cell.
//
// A copy of it, and of no more than maxLine: a part of the message keeps the whole of it,
// and a log is a thousand of them, of a few megabytes each where somebody has made them so.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.Clone(format.Clip(line, maxLine))
}

// maxLine is how much of a commit's summary line is shown, many times what fits a row.
const maxLine = 4096
