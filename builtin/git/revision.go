package git

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Why a revision names no commit, as the end of a sentence that begins with it.
var (
	errNoSuchRevision = errors.New("no branch, tag or commit here goes by that name")
	errManyRevisions  = errors.New("more than one commit here has a hash that starts so, and a longer start tells them apart")
	errPastFirst      = errors.New("it counts back past the first commit, or names a parent that commit does not have")
	errPastShallow    = errors.New("it counts back past the last commit this shallow clone holds")
	errNotOfACommit   = errors.New("it names something in a commit, or more than one, and not a commit")
	errNotLookedUp    = errors.New("what @{...} stands for is not looked up here, and the branch or commit it stands for can be given")
	errNoCommitYet    = errors.New("the branch it is on has no commit yet")
	errNoSuchMessage  = errors.New("no commit it reaches has a message with that in it")
)

// revision is the commit spec names, by the rules of `git rev-parse`.
//
// **go-git's own reading gives another commit, and no error.** It takes a name for the start
// of a hash before it looks for a branch of that name, and one letter of it will do: a branch
// called `b` was the first commit it met with a hash in b, and `add` or `cafe` was no safer.
// What it has no rule for it leaves out, so `main@{upstream}` and `main:go.mod` were main.
//
// Read through commits, so a step back ends where the history of a shallow clone does.
func revision(ctx context.Context, repo *git.Repository, commits *commitStore, spec string) (*object.Commit, error) {
	name, steps := spec, ""
	if at := strings.IndexAny(spec, "~^:"); at >= 0 {
		name, steps = spec[:at], spec[at:]
	}
	if strings.Contains(name, "@{") {
		return nil, errNotLookedUp
	}
	c, err := namedCommit(ctx, repo, commits, name)
	for err == nil && steps != "" {
		c, steps, err = stepFrom(ctx, commits, c, steps)
	}
	return c, err
}

// namedCommit is the commit name stands for alone: a whole hash, then a ref, in the order git
// looks for one, then the start of a hash.
func namedCommit(ctx context.Context, repo *git.Repository, commits *commitStore, name string) (*object.Commit, error) {
	if plumbing.IsHash(name) {
		c, err := peeled(ctx, commits, plumbing.NewHash(name))
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			err = errNoSuchRevision
		}
		return c, err
	}
	if name == "@" {
		name = plumbing.HEAD.String()
	}
	for _, rule := range plumbing.RefRevParseRules {
		full := plumbing.ReferenceName(fmt.Sprintf(rule, name))
		ref, err := storer.ResolveReference(repo.Storer, full)
		if broken := refOfNothing(""); errors.As(err, &broken) {
			return nil, err
		}
		if err != nil && full == plumbing.HEAD {
			return nil, errNoCommitYet
		}
		if err != nil {
			continue
		}
		c, err := peeled(ctx, commits, ref.Hash())
		return c, lostAs(err, "the commit of "+full.String(), ref.Hash())
	}
	return abbreviated(ctx, repo, commits, name)
}

// peeled is the commit h is, or the one it is a tag of, a tag of a tag among them.
func peeled(ctx context.Context, commits storer.EncodedObjectStorer, h plumbing.Hash) (*object.Commit, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c, err := object.GetCommit(commits, h)
		if !errors.Is(err, plumbing.ErrObjectNotFound) {
			return c, err
		}
		tag, tagErr := object.GetTag(commits, h)
		if tagErr != nil {
			return nil, err
		}
		h = tag.Target
	}
}

// shortestHash is how many digits of a hash git takes for one, and no fewer.
const shortestHash = 4

// abbreviated is the one commit whose hash starts with name.
func abbreviated(ctx context.Context, repo *git.Repository, commits *commitStore, name string) (*object.Commit, error) {
	start, err := hex.DecodeString(name[:len(name)&^1])
	if err != nil || len(name) < shortestHash {
		return nil, errNoSuchRevision
	}
	var hashes []plumbing.Hash
	if s, ok := storageOf(repo); ok {
		hashes, err = s.HashesWithPrefix(start)
	} else {
		var all storer.EncodedObjectIter
		if all, err = repo.Storer.IterEncodedObjects(plumbing.AnyObject); err == nil {
			err = all.ForEach(func(o plumbing.EncodedObject) error {
				hashes = append(hashes, o.Hash())
				return nil
			})
		}
	}
	if err != nil {
		return nil, err
	}
	var found *object.Commit
	for _, h := range hashes {
		if !strings.HasPrefix(h.String(), strings.ToLower(name)) {
			continue
		}
		c, err := peeled(ctx, commits, h)
		switch {
		case errors.Is(err, plumbing.ErrObjectNotFound):
			continue // A file or a directory, which nobody means here.
		case err != nil:
			return nil, err
		case found != nil && found.Hash != c.Hash:
			return nil, errManyRevisions
		}
		found = c
	}
	if found == nil {
		return nil, errNoSuchRevision
	}
	return found, nil
}

// stepFrom takes the first of steps from c, `~2`, `^`, `^2`, `^{commit}` or `^{/a message}`,
// and gives the rest of them.
func stepFrom(ctx context.Context, commits *commitStore, c *object.Commit, steps string) (*object.Commit, string, error) {
	op, rest := steps[0], steps[1:]
	if op == '^' && strings.HasPrefix(rest, "{") {
		what, rest, closed := strings.Cut(rest[1:], "}")
		text, search := strings.CutPrefix(what, "/")
		switch {
		case closed && search:
			c, err := saying(ctx, commits, c, text)
			return c, rest, err
		case closed && slices.Contains([]string{"", "commit", "object"}, what):
			return c, rest, nil
		}
		return nil, "", errNotOfACommit
	}
	digits, n := len(rest)-len(strings.TrimLeft(rest, "0123456789")), 1
	if digits > 0 {
		var err error
		if n, err = strconv.Atoi(rest[:digits]); err != nil {
			return nil, "", errPastFirst
		}
	}
	rest = rest[digits:]
	switch {
	case op != '~' && op != '^':
		return nil, "", errNotOfACommit
	case n == 0:
		return c, rest, nil
	case op == '^':
		c, err := parentOf(commits, c, n-1)
		return c, rest, err
	}
	for range n {
		var err error
		if c, err = parentOf(commits, c, 0); err != nil {
			return nil, "", err
		}
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
	}
	return c, rest, nil
}

// parentOf is the parent of c at i, from 0.
func parentOf(commits *commitStore, c *object.Commit, i int) (*object.Commit, error) {
	switch {
	case i < len(c.ParentHashes):
		p, err := object.GetCommit(commits, c.ParentHashes[i])
		return p, lostAs(err, "a parent of "+shortHash(c.Hash), c.ParentHashes[i])
	case commits.last[c.Hash]:
		return nil, errPastShallow
	}
	return nil, errPastFirst
}

// saying is the newest commit that c reaches, c among them, whose message matches text.
func saying(ctx context.Context, commits *commitStore, c *object.Commit, text string) (*object.Commit, error) {
	match, err := regexp.Compile(text)
	// git keeps what starts with ! for more than a text.
	if err != nil || strings.HasPrefix(text, "!") {
		return nil, errNoSuchMessage
	}
	w := newLogWalk(ctx, commits, "")
	err = w.enqueue(c.Hash)
	for err == nil && len(w.queue) > 0 {
		c, err = object.GetCommit(commits, w.queue[0].hash)
		if err != nil || match.MatchString(c.Message) {
			return c, err
		}
		err = w.step()
	}
	return nil, cmp.Or(err, errNoSuchMessage)
}

// unresolvedRevision is the refusal of what an input called input gave, which names no
// commit for err: said of it by code, with what can be done about it.
func unresolvedRevision(ctx context.Context, req plugin.Request, repo *git.Repository, code, input, spec string, err error) *view.Error {
	name, _, _ := strings.Cut(spec, "~")
	if name, _, _ = strings.Cut(name, "^"); name == "HEAD" || name == "@" {
		if verr := brokenHead(err); verr != nil {
			return verr
		}
	}
	verr := view.Errorf(code, "%s does not name a commit: %v", spec, err).WithInput(input)
	var broken refOfNothing
	switch {
	case errors.Is(err, plumbing.ErrObjectNotFound):
		return verr.WithHint(missingWayOut(ctx, req, repo))
	case errors.As(err, &broken):
		return verr.WithHint(refWayOut(1))
	case errors.Is(err, errPastShallow):
		return verr.WithHint(shallowHistory().Hint)
	}
	sf := req.Surface()
	return verr.WithHint(sf.CapabilityName("git.log") + " lists the commits and " +
		sf.CapabilityName("git.branches") + " the branches")
}
