package git

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/this-is-tobi/rta/builtin/internal/turn"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// overAt is a context that ends the nth time it is asked whether it has.
type overAt struct {
	context.Context
	left *int
}

func overAfter(n int) overAt { return overAt{context.Background(), &n} }

func (c overAt) Err() error {
	if *c.left--; *c.left <= 0 {
		return context.Canceled
	}
	return nil
}

// whole is a request for the capability id of the repository at dir, which has a commit, an
// upstream and a file that changed: what each of them has to say something of.
func whole(t *testing.T, dir, id string) plugin.Request {
	t.Helper()
	values := map[string]any{"limit": 20}
	if id == "git.blame" {
		values["file"] = filepath.Join(dir, "a.txt")
	}
	return req(t, dir, values)
}

func withAnUpstream(t *testing.T) string {
	t.Helper()
	dir, _ := testRepo(t)
	byGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	commitByGit(t, dir, "a.txt", "a\n")
	commitByGit(t, dir, "b.txt", "b\n")
	byGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD~1")
	byGit(t, dir, "config", "branch.main.remote", "origin")
	byGit(t, dir, "config", "branch.main.merge", "refs/heads/main")
	byGit(t, dir, "config", "remote.origin.url", "https://example.com/a.git")
	byGit(t, dir, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	writeFile(t, dir, "a.txt", "b\n")
	return dir
}

// Several capabilities read on past an object they could not read, and say what they have
// without it. Past the time of the call that is each object there is, and what they would say
// then is a repository with less in it.
func TestNothingIsSaidOfARepositoryPastTheTimeOfAnAgentsCall(t *testing.T) {
	defer func(was time.Duration) { callTime = was }(callTime)
	callTime = 0
	dir := withAnUpstream(t)
	for _, c := range Plugin().Capabilities {
		v, err := c.Run(context.Background(), whole(t, dir, c.ID).WithSurface(plugin.SurfaceMCP))
		if err == nil || v != nil {
			t.Errorf("%s past its time: %v, want a refusal alone", c.ID, v)
			continue
		}
		verr := view.AsError(err, "")
		if verr.Code != "git.repository.timeout" || verr.Input != "path" {
			t.Errorf("%s past its time: %+v, want git.repository.timeout of the path", c.ID, verr)
		}
		if asks := plugin.AskOperator(strings.ReplaceAll(c.ID, ".", " ")); !strings.Contains(verr.Hint, asks) {
			t.Errorf("%s: hint %q, want who can read it", c.ID, verr.Hint)
		}
		if v, err := c.Run(context.Background(), whole(t, dir, c.ID).WithSurface(plugin.SurfaceCLI)); err != nil || v == nil {
			t.Errorf("%s of a person: %v, want an answer, for as long as it takes", c.ID, err)
		}
	}
}

// Nor of one that was given up, whoever by: a tile has its time as well, and the page it is on
// is drawn with what it says.
func TestNothingIsSaidOfARepositoryOnceTheCallIsGivenUp(t *testing.T) {
	dir := withAnUpstream(t)
	gone, leave := context.WithCancel(context.Background())
	leave()
	for _, c := range Plugin().Capabilities {
		for _, surface := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
			v, err := c.Run(gone, whole(t, dir, c.ID).WithSurface(surface))
			if err == nil || v != nil {
				t.Errorf("%s at the %s, given up: %v, want a refusal alone", c.ID, surface, v)
			} else if code := view.AsError(err, "").Code; code != c.ID+".cancelled" {
				t.Errorf("%s at the %s, given up: %v, want that it was", c.ID, surface, err)
			}
		}
	}
}

// What a call reads of a repository is object after object, and each of them, whole or in
// part, in a pack or in none, is read for a call that is still waiting.
func TestNoObjectIsReadForACallThatIsOver(t *testing.T) {
	dir, blobs := packedApart(t)
	gone, leave := context.WithCancel(context.Background())
	leave()
	store := storageAt(gone, gitFiles(hostFilesAt(filepath.Join(dir, ".git"))), nil, nil)
	defer func() { _ = store.Close() }()
	for _, h := range append(blobs[:], named(0)) {
		_, whole := store.EncodedObject(plumbing.AnyObject, h)
		_, size := store.EncodedObjectSize(h)
		_, named := store.HashesWithPrefix(h[:4])
		for what, err := range map[string]error{"read": whole, "measured": size, "looked for": store.HasEncodedObject(h), "named": named} {
			if !errors.Is(err, context.Canceled) {
				t.Errorf("%s was %s: %v, want that the call is over", h, what, err)
			}
		}
	}
}

// One object may be the last of thousands of deltas, each of which writes as much as the most
// that is read of one. It is not damaged for having taken too long.
func TestTheDeltasOfOneObjectEndWithTheCall(t *testing.T) {
	dir, _ := emptyStore(t)
	objects := []inPack{{name: named(0), kind: plumbing.BlobObject, stated: 200, stream: deflated(t, "", 200)}}
	for i := range 20 {
		objects = append(objects, deltaOf(t, named(i+1), named(i), delta(200, 200, copied(200)...)))
	}
	packOf(t, dir, objects...)
	for _, c := range []struct {
		looks int
		want  error
	}{{10, context.Canceled}, {1000, nil}} {
		ctx := overAfter(c.looks)
		store := storageAt(ctx, gitFiles(hostFilesAt(filepath.Join(dir, ".git"))), nil, nil)
		if _, err := store.EncodedObject(plumbing.AnyObject, named(20)); !errors.Is(err, c.want) || errors.Is(err, plumbing.ErrObjectNotFound) {
			t.Errorf("twenty deltas, for a call that ends at the look %d: %v, want %v", c.looks, err, c.want)
		} else if c.want != nil && err != c.want { //nolint:errorlint // as it is, and not as damage
			t.Errorf("a call that ended was told %v", err)
		}
		_ = store.Close()
	}
}

// There may be thousands of values, so a call that is over shows no more of them.
func TestNoMoreOfAConfigIsShownOnceTheCallIsOver(t *testing.T) {
	cfg := gitconfig.NewConfig()
	under := gitconfig.NewConfig()
	for range 100 {
		cfg.Raw.Section("a").AddOption("b", "c")
		under.Raw.Section("a").Subsection("of").AddOption("b", "c")
	}
	for name, cfg := range map[string]*gitconfig.Config{"a section": cfg, "a subsection": under} {
		var all, some view.Table
		addConfigRows(context.Background(), &all, "local", "", cfg)
		addConfigRows(overAfter(10), &some, "local", "", cfg)
		if len(all.Rows) != 100 || len(some.Rows) >= 10 {
			t.Errorf("%s: %d rows, and %d for a call that ends at the tenth, want all and fewer than that", name, len(all.Rows), len(some.Rows))
		}
	}

	// The same of the addresses of a remote, each of which is asked for.
	dir, _ := testRepo(t)
	urls := strings.Repeat("\turl = https://example.com/a.git\n", 100)
	writeFile(t, dir, ".git/config", "[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n"+urls)
	const looks = 1 << 20
	ctx := overAfter(looks)
	if got := len(table(t, func(_ context.Context, req plugin.Request) (view.View, error) {
		return runRemotes(ctx, req)
	}, req(t, dir, nil)).Rows); got != 100 || looks-*ctx.left < got {
		t.Errorf("%d addresses were shown, and the call looked at %d times, want 100 and once for each", got, looks-*ctx.left)
	}
}

// What one call may hold is held for each of them at once, and an agent may have sent dozens.
// Four read at a time and the others wait, which takes nothing from the time of their own: a
// call that had run out in the queue would be refused for what the ones ahead of it read.
func TestFourCallsOfAgentsReadRepositoriesAtOnce(t *testing.T) {
	const calls, takes = 10, 12 * time.Second
	defer func(was turn.Turn) { agentsReading = was }(agentsReading)
	synctest.Test(t, func(t *testing.T) {
		// Made in here, as what a goroutine waits for has to be.
		agentsReading = turn.Of(cap(agentsReading))
		var agents, people atomic.Int32
		c := inTime(plugin.Capability{ID: "git.log", Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			if req.Surface() == plugin.SurfaceMCP {
				agents.Add(1)
			} else {
				people.Add(1)
			}
			select {
			case <-time.After(takes):
			case <-ctx.Done():
			}
			return view.Text{Body: "log"}, nil
		}})
		call := func(ctx context.Context, surface plugin.Surface, want string) {
			got := ""
			if _, err := c.Run(ctx, plugin.NewRequest(nil, false, false).WithSurface(surface)); err != nil {
				got = view.AsError(err, "").Code
			}
			if got != want {
				t.Errorf("a call at the %s is refused as %q, want %q", surface, got, want)
			}
		}
		var all sync.WaitGroup
		for range calls {
			all.Go(func() { call(t.Context(), plugin.SurfaceMCP, "") })
			all.Go(func() { call(t.Context(), plugin.SurfaceCLI, "") })
		}
		synctest.Wait()
		left, leave := context.WithCancel(t.Context())
		all.Go(func() { call(left, plugin.SurfaceMCP, "git.log.cancelled") })
		synctest.Wait()
		leave()
		for _, want := range []int32{4, 8, calls} {
			synctest.Wait()
			if agents.Load() != want || people.Load() != calls {
				t.Errorf("%d agents and %d people have begun to read, want %d and %d", agents.Load(), people.Load(), want, calls)
			}
			time.Sleep(takes)
		}
		all.Wait()
	})
}

// Behind the dozens one agent sent, another is told within the time a call may take that it has
// to come again, and does not wait for all of them.
func TestACallWaitsNoLongerForItsTurnThanItMayTake(t *testing.T) {
	defer func(was turn.Turn) { agentsReading = was }(agentsReading)
	synctest.Test(t, func(t *testing.T) {
		agentsReading = turn.Of(cap(agentsReading))
		ran := 0
		c := inTime(plugin.Capability{ID: "git.blame", Run: func(context.Context, plugin.Request) (view.View, error) {
			ran++
			return view.Text{Body: "blame"}, nil
		}})
		call := func(surface plugin.Surface) error {
			_, err := c.Run(t.Context(), plugin.NewRequest(nil, false, false).WithSurface(surface))
			return err
		}
		for range cap(agentsReading) {
			agentsReading <- struct{}{}
		}
		sent := time.Now()
		err := call(plugin.SurfaceMCP)
		if waited := time.Since(sent); waited != turnTime || ran != 0 {
			t.Errorf("the call of another agent waited %v and ran %d times, want %v and none", waited, ran, turnTime)
		}
		if verr := view.AsError(err, ""); verr.Code != "git.repository.busy" || !strings.Contains(verr.Message, "`git_blame` tool waited 30s") || verr.Hint == "" {
			t.Errorf("it was refused with %+v", verr)
		}
		if err := call(plugin.SurfaceCLI); err != nil || ran != 1 {
			t.Errorf("a person's, meanwhile: %v", err)
		}
		<-agentsReading
		if err := call(plugin.SurfaceMCP); err != nil || ran != 2 {
			t.Errorf("once one of them is done: %v", err)
		}
	})
}
