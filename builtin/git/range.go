package git

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// revRange is the `range` input taken apart: one name, or two and the dots between them.
type revRange struct {
	from string // "" where there is one name
	dots string // "", ".." or "..."
	to   string
}

func (r revRange) String() string { return r.from + r.dots + r.to }

// rangeOf is the range req asks for, taken apart as git does it: at the first two dots, with
// HEAD for the side that is left out. No name of git's has two dots in it.
func rangeOf(req plugin.Request) (revRange, *view.Error) {
	from, to, two := strings.Cut(req.String("range"), "..")
	if !two {
		return revRange{to: asShown(from)}, nil
	}
	r := revRange{dots: ".."}
	if rest, third := strings.CutPrefix(to, "."); third {
		r.dots, to = "...", rest
	}
	if from == "" && to == "" {
		return r, view.Errorf("git.range.invalid", "%s names no commit on either side", r).
			WithHint("main..feature is what feature adds to main, and HEAD is what a side left out stands for").WithInput("range")
	}
	const head = "HEAD"
	r.from, r.to = cmp.Or(asShown(from), head), cmp.Or(asShown(to), head)
	return r, nil
}

// asShown is name without the mark that git.blame puts before the hash of a commit it stopped
// at, so that a row's commit can be given as it is shown.
//
// The mark is taken off a hash alone. Before any other name it is git's word for all that the
// name does not reach, and the history of `main` is the opposite of what `^main` asks.
func asShown(name string) string {
	if hash, marked := strings.CutPrefix(name, "^"); marked && len(hash) >= shortestHash && strings.Trim(hash, "0123456789abcdef") == "" {
		return hash
	}
	return name
}

// ends are the two commits of r, from nil where it is one name, or its refusal: by code for a
// name that is no commit, which says what side it is, and stopped where nobody waits for it.
func (r revRange) ends(ctx context.Context, req plugin.Request, repo *git.Repository, commits *commitStore, code string,
	stopped *view.Error,
) (from, to *object.Commit, _ *view.Error) {
	named := func(name, side string) (*object.Commit, *view.Error) {
		c, err := revision(ctx, repo, commits, name)
		switch {
		case ctx.Err() != nil:
			return nil, stopped
		case err == nil:
			return c, nil
		}
		verr := unresolvedRevision(ctx, req, repo, code, "range", name, err)
		if r.dots != "" {
			verr.Message += fmt.Sprintf(" (the %s side of %s)", side, r)
		}
		return nil, verr
	}
	if r.dots != "" {
		var verr *view.Error
		if from, verr = named(r.from, "left"); verr != nil {
			return nil, nil, verr
		}
	}
	to, verr := named(r.to, "right")
	return from, to, verr
}

// none is what a log of r with no commit in it says: where the walk was cut short, that is of
// the commits it read, and not of the range.
func (r revRange) none(l listing, narrowed string) string {
	of := "no commit reaching " + r.to
	switch {
	case l.stopped > 0:
		of = "none of the " + format.CountOf(l.stopped, "commit") + " read"
	case l.ended:
		of = "no commit this shallow clone holds"
	case r.dots != "":
		of = "no commit of " + r.String()
	}
	switch {
	case narrowed != "":
		return of + " touched " + narrowed
	case r.dots == "":
		return of + " changed a file"
	case l.stopped > 0 || l.ended:
		return of + " is known to be of " + r.String()
	}
	return r.from + " has every commit that " + r.to + " has"
}

// shallowRange is shallowHistory for a range, some of whose commits may be of both sides: what
// a side reaches past the last commit here is not known.
func shallowRange(r revRange) view.Error {
	said := shallowHistory()
	said.Message = fmt.Sprintf("this is a shallow clone, whose history ends before %s and %s meet: commits listed here may be in %s too, "+
		"and older ones of %s may be missing", r.from, r.to, r.from, r.to)
	return said
}

// diffRange is what is different in the tree of one commit from that of another: of two dots,
// of the two that are named, and of three, of the second from where it left the first.
func diffRange(ctx context.Context, req plugin.Request, repo *git.Repository, r revRange, only narrowed,
	gate func(string) *view.Error,
) (view.View, error) {
	sf := req.Surface()
	if r.dots == "" {
		other := r.to
		if other == "HEAD" {
			other = "main"
		}
		return nil, view.Errorf("git.range.invalid", "%s is one commit, and a diff of a range compares two", r).
			WithHint(sf.InputName("commit") + " shows what one commit changed, and " + other + "..HEAD in " + sf.InputName("range") +
				" is what is different in HEAD").WithInput("range")
	}
	commits, err := commitsOf(repo)
	if err != nil {
		return nil, view.Errorf("git.diff.failed", "reading where this shallow clone's history ends: %v", err)
	}
	from, to, verr := r.ends(ctx, req, repo, commits, "git.diff.unresolved", interrupted(r.String()))
	if verr != nil {
		return nil, verr
	}
	c := compared{from: from, to: to, asked: r.String(), name: r.String(), where: "either commit of " + r.String(),
		same: r.from + " and " + r.to + " have the same files"}
	if r.dots == "..." {
		bases, err := mergeBases(ctx, repo, from.Hash, to.Hash)
		if err != nil {
			return nil, r.noBase(ctx, req, repo, err, from, to)
		}
		if c.from, err = object.GetCommit(commits, bases[0]); err != nil {
			return nil, r.noBase(ctx, req, repo, err, from, to)
		}
		c.where = r.to + ", nor where it left " + r.from
		c.same = r.to + " changed nothing since it left " + r.from
		// git warns of it: the patch is one of several, and none of them is more right.
		if len(bases) > 1 {
			c.notes = fmt.Sprintf("%s and %s have %d merge bases: this is the diff from %s, as `git diff` takes the newest\n",
				r.from, r.to, len(bases), shortHash(bases[0]))
		}
	}
	c.command = "git diff " + shortHash(c.from.Hash) + " " + shortHash(to.Hash)
	return diffTrees(ctx, req, repo, commits, c, only, gate)
}

// noBase is the refusal of a diff from where two commits part, which for err is not known. A
// patch from any other commit would be of what the other side did too.
func (r revRange) noBase(ctx context.Context, req plugin.Request, repo *git.Repository, err error, from, to *object.Commit) *view.Error {
	asTheyAre := r.from + ".." + r.to + " compares the two as they are"
	switch {
	case ctx.Err() != nil:
		return interrupted(r.String())
	case errors.Is(err, errNoMergeBase):
		return view.Errorf("git.diff.nobase", "%s and %s have no commit in common, so there is none that %s left %s at", r.from, r.to, r.to, r.from).
			WithHint(asTheyAre).WithInput("range")
	case errors.Is(err, errPastShallow):
		return view.Errorf("git.diff.shallow", "this is a shallow clone, whose history ends before %s and %s meet: where %s left %s is not known",
			r.from, r.to, r.to, r.from).WithHint(shallowHistory().Hint + "; " + asTheyAre).WithInput("range")
	case errors.Is(err, errReadEnough):
		return view.Errorf("git.diff.far", "%s and %s do not meet in the %s read to look for where they do",
			r.from, r.to, format.CountOf(maxLogRead, "commit")).
			WithHint(asTheyAre + "; `git merge-base " + shortHash(from.Hash) + " " + shortHash(to.Hash) + "` itself reads on").WithInput("range")
	}
	return stoppedBy(ctx, req, repo, err, view.Errorf("git.diff.failed", "finding where %s left %s: %v", r.to, r.from, unnamed(err)))
}

var errNoMergeBase = errors.New("no commit in common")

// mergeBases are the commits that both reach and that no other such commit reaches, the one
// git compares with first: the newest, and of one second the one met first from one.
//
// It is an answer or an error, and never a guess. A history that ends in what is here before
// it meets the other may meet it at a newer commit than the ones found, where the clone is
// shallow (errPastShallow) and where a commit is lost.
func mergeBases(ctx context.Context, repo *git.Repository, one, two plumbing.Hash) ([]plumbing.Hash, error) {
	left := maxLogRead
	follow := func(tip plumbing.Hash, others ...plumbing.Hash) (*commitWalk, error) {
		w, err := walkFrom(repo, tip, others...)
		if err != nil {
			return nil, err
		}
		left -= len(w.followTo(ctx, left))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return w, nil
	}
	w, err := follow(one, two)
	if err != nil {
		return nil, err
	}
	// One that the other goes through is where they part, whatever is beyond it.
	for _, tip := range []plumbing.Hash{one, two} {
		if w.met[tip].from == both {
			return []plumbing.Hash{tip}, nil
		}
	}
	if w.apart > 0 {
		return nil, errReadEnough
	}
	beneath := map[plumbing.Hash]bool{}
	for h, c := range w.met {
		switch {
		case c.from == both:
			for _, p := range c.parents {
				beneath[p] = true
			}
		case c.absent:
			return nil, lostAs(plumbing.ErrObjectNotFound, "a commit they go back to", h)
		case len(c.beyond) > 0:
			return nil, errPastShallow
		}
	}
	var bases []plumbing.Hash
	for h, c := range w.met {
		if c.from == both && !beneath[h] {
			bases = append(bases, h)
		}
	}
	inorder.By(bases, func(a, b plumbing.Hash) int {
		return cmp.Or(w.met[b].when.Compare(w.met[a].when), cmp.Compare(w.met[a].order, w.met[b].order))
	})
	// One may reach another by way of a commit older than either, which the walk had no reason
	// to come to. Each is walked from beside the others, which ends when that is known.
	all := slices.Clone(bases)
	for _, h := range all {
		if len(all) == 1 {
			break
		}
		w, err := follow(h, slices.DeleteFunc(slices.Clone(all), func(o plumbing.Hash) bool { return o == h })...)
		switch {
		case err != nil:
			return nil, err
		case w.met[h].from == both:
			bases = slices.DeleteFunc(bases, func(o plumbing.Hash) bool { return o == h })
		case w.apart > 0:
			return nil, errReadEnough
		}
	}
	if len(bases) == 0 {
		return nil, errNoMergeBase
	}
	return bases, nil
}

// suggestRanges offers what a range is made of: the branches, and then the recent commits.
func suggestRanges(ctx context.Context, req plugin.Request) []string {
	return offered(ctx, req, func(repo *git.Repository) []string {
		locals, remotes, _, err := branchRefs(repo)
		if err != nil {
			return recentCommits(ctx, repo)
		}
		var out []string
		for _, ref := range locals {
			out = append(out, ref.Name().Short()+"\tbranch")
		}
		for _, ref := range remotes {
			out = append(out, ref.Name().Short()+"\tremote branch")
		}
		return append(out, recentCommits(ctx, repo)...)
	})
}

// orRange is verr, and where it says that a place is not there, that a branch is no place:
// `git log main` is how git is asked for the history of one.
func orRange(sf plugin.Surface, verr *view.Error) *view.Error {
	if verr == nil || verr.Code != "git.path.notfound" {
		return verr
	}
	return verr.WithHint(verr.Hint + "; a branch or a commit goes in " + sf.InputName("range"))
}
