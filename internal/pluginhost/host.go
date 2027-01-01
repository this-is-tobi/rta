// Package pluginhost launches external plugin processes and makes them
// indistinguishable from built-ins.
//
// What comes back from Open is a plugin.Plugin: the same value builtin/fs
// returns, with the same capabilities carrying the same handler signatures.
// Every surface — CLI, TUI, MCP, JSON — is already written against that type
// and needs no notion of "remote". That is the whole architectural bet, and
// it is why the wire package converts declarations rather than the renderers
// learning a second shape.
//
// The security decisions here are confinement's, and they are decisions this
// package makes alone. There is no per-call launch option beyond argv,
// environment and descriptors, and no message in proto/v1 for a
// plugin to ask for anything different. That absence is deliberate: a plugin
// that could negotiate its own confinement is a plugin that will.
package pluginhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/frames"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// startTimeout is how long a plugin has from its start to its first answer,
// which is what it declares.
//
// It is paid on every single invocation by any executable on $PATH that happens
// to match the plugin prefix and is not one, so it is short: a shell script named
// rta-plugin-x that merely slept made `rta plugins` hang for as long as rta was
// willing to wait, a full minute once.
//
// Five seconds is generous for fork, exec and one answer. It is deliberately
// not tighter: a binary being scanned by Gatekeeper on its first run after
// download, or read off a cold network filesystem, is slow once and fast
// afterwards, and failing that case would look like a broken plugin rather
// than a slow disk.
//
// A variable rather than a constant for one reason, and it is not
// configuration: a race-instrumented build raises it, and so does one built
// with the slowhost tag (see slow.go).
// Nothing else writes to it, and there is no flag or environment variable
// behind it — the value below is what every real invocation uses.
var startTimeout = 5 * time.Second

// Host owns every running plugin process.
//
// Processes are cached by (binary digest, confinement spec hash) and reused:
// the default dashboard is one tile per plugin refreshing on a timer, so a
// spawn per call would mean a process launch every few seconds per plugin. A
// call whose spec hash differs from a running process's gets a new process
// rather than being served by the old one — see specHash for why that rule is
// encoded now despite being unable to fire yet.
//
// There is no LRU, no idle reaper and no process cap. The confinement profile
// is per-plugin and constant, so there is nothing to evict on, and two
// unmeasured constants would recreate exactly the respawn latency the cache
// exists to avoid.
type Host struct {
	mu      sync.Mutex
	running map[string]*Client
	// launches is what is on its way into running, or into a client that is there.
	launches launches
	// asks is a host that goes by no remembered declaration (NewAsking).
	asks bool
	// unregister takes CloseAll off the forced exit's list (New), once
	// CloseAll has done what the exit would. Guarded by mu.
	unregister func()
	// untrusted is what discovery found and refused to launch, in $PATH
	// order. Kept rather than only reported, so `rta plugin list` and `rta
	// doctor` can show an operator the plugin that is installed and silent —
	// which is the whole failure mode a trust gate introduces, and the one it
	// has to answer for.
	untrusted []Untrusted
	// failed is what discovery found, trusted, and could not start, in
	// $PATH order (failed.go).
	failed []Failed
}

// Untrusted is a discovered plugin binary that nothing has approved, and that
// therefore was never executed. Everything here comes from the filesystem: the
// name it is installed under and the hash of its bytes. Nothing it says about
// itself is in here, because saying anything about itself would have required
// running it.
type Untrusted struct {
	// Taken is set when something already answers to this name — a built-in,
	// or a trusted plugin that got there first. Such an artifact is not a
	// missing capability waiting on an approval: approving it would only earn
	// a namespace collision on the next start, so the surfaces that report it
	// must not offer `rta plugin trust` as the fix.
	Taken  bool
	Name   string
	Path   string
	Digest string
}

// Short is the digest as a person quotes it.
func (u Untrusted) Short() string { return registry.ShortDigest(u.Digest) }

// remember records a plugin that was found and not run.
func (h *Host) remember(u Untrusted) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.untrusted = append(h.untrusted, u)
}

// Untrusted lists what discovery refused to launch.
func (h *Host) Untrusted() []Untrusted {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Untrusted(nil), h.untrusted...)
}

// New builds a host whose plugins a forced exit ends with it.
//
// The exit closed the host main attaches to it (internal/app's signal
// handling) and no other, and commands make hosts of their own: install and
// upgrade verify a plugin through one, and plugin manifest, plugin doc and
// plugin dev read one through one. An exit taken while such a host held a
// plugin left it running after rta had gone, in a process group of its own.
// So every host's CloseAll is registered with the exit from the moment it
// exists (shutdown.OnExit), and taken off once CloseAll has run, which makes
// a host one to close once, at the end of what made it. The zero Host works
// and is not registered: New is how a command gets one.
func New() *Host {
	h := &Host{running: map[string]*Client{}}
	h.mu.Lock()
	h.unregister = shutdown.OnExit(h.CloseAll)
	h.mu.Unlock()
	return h
}

// NewAsking is New for a host that has every plugin say what it declares, and goes by
// nothing rta remembers of one.
//
// A build that ran on this machine once was verified for an install by the answer it had
// given then. It is what rta remembers so as not to start a plugin for every command, and
// says nothing of whether it still runs: a build too old for this rta was installed as
// checked, and refused by the first call to it.
func NewAsking() *Host {
	h := New()
	h.asks = true
	return h
}

// Client is one running plugin process.
type Client struct {
	Identity Identity
	// Declared is what the plugin declares and this rta runs.
	Declared plugin.Plugin
	// Refused is the rest of what it declares: the capabilities that say
	// something added to the contract after this rta was built, which it would
	// run without (split). A plugin built on a later SDK is not an error — that
	// is what forward compatibility is for — but what it says is also not
	// nothing.
	Refused []registry.Refused
	// RefusedRuns is the programs that go with them, which only a setting one of
	// them reads names.
	RefusedRuns []plugin.Program

	// mu guards proc, which live replaces in place. The capabilities handed to
	// the registry close over this *Client, so swapping the process underneath
	// them is what lets a restarted plugin keep serving handlers that were
	// registered against the dead one.
	mu sync.Mutex
	// proc is the process there is, dead ones included, and nil until a call
	// needs one.
	proc process

	// raw is the declaration exactly as it arrived, kept because attach needs
	// the has_prefill/has_suggest flags that do not survive into
	// plugin.Capability, and because it is what gets cached and what every
	// later start is held to (changed).
	raw *rtav1.Plugin

	// What it takes to launch this again, kept so revive does not have to be
	// handed the world.
	host *Host
	deny DenySet
	args []string
	// recorded is that what it is given is what the trust record says of it, and
	// not what its caller did (OpenAllowing, a declaration read under the full set).
	recorded bool
	// found is where a load found it.
	found Found
}

// Crowded is what this plugin is not kept from under strict (DenySet.Crowded): a path that was
// named for it can hold a location that the system's directories do not.
func (c *Client) Crowded() []Crowded { return c.policy().Crowded }

// policy is the deny set of the process there is, or of the last one.
func (c *Client) policy() DenySet {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deny
}

// again is the deny set to start this plugin with now, c.mu held.
//
// What the operator gave it is read from the record once more. A process has what it
// was started with for as long as it runs, and one that starts after `rta plugin access
// rm` was started with what had been taken back. None is started that the record no longer
// trusts, nor over a record that does not read, which would start it with nothing it was
// given and keep it so once the record reads again.
func (c *Client) again(id Identity) (DenySet, error) {
	granted, named := c.deny.granted, c.deny.pathsNamed
	if c.recorded {
		trusted := plugintrust.Load()
		if !trusted.Trusts(id.Digest) {
			return DenySet{}, fmt.Errorf("it is not trusted any more, or the record of what is, %s, does not read", plugintrust.Path())
		}
		granted, named = declaredOnly(trusted.Allowed(id.Digest), c.Declared.Needs), trusted.Paths(id.Digest)
	}
	return c.deny.again(id.execPath(), granted, named)
}

// live returns the process to call, restarting it first if it has died.
//
// The alternative was a lie in a hint. A crashed plugin left every capability
// the registry had already indexed pointing at a dead process, forever, while
// the error told the user "it will be started again on the next call" —
// because nothing was going to. That barely shows on the CLI, where the
// process lives for one command, and it is the whole experience in the TUI,
// where a plugin that crashed once has a dead tile until rta is restarted.
//
// What it deliberately does NOT do is retry the call that failed. A plugin
// that died mid-write may or may not have written; re-sending is how one
// crash becomes two applications of a non-idempotent operation. The failed
// call reports honestly and the *next* one gets a live process, which is what
// the hint always claimed.
func (c *Client) live(ctx context.Context) (process, error) {
	// Never past a forced exit that has begun. The command runs on beside it, and
	// one whose calls failed as its plugins were ended would say so over the exit's
	// own report. So it waits here, for good, and before c.mu: under it, the exit's
	// Close, which takes c.mu, would wait as well. Every call passes here; this is
	// a lock and a counter.
	shutdown.Hold()()

	// Registered before the unlock and therefore run after it: defers are
	// LIFO, so this is how the process being replaced gets torn down outside
	// the lock it was read under. Synchronous rather than a goroutine so the
	// restart is observable — a test can assert the old connection is gone
	// rather than eventually gone — and it is bounded, which is the wait Close
	// already accepts. The launch is over after that, and not before: what the
	// old one leaves on the disk is removed as it ends.
	old, over := process(nil), func() {}
	defer func() {
		if old != nil {
			old.end()
		}
		over()
	}()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.host == nil { // not host-managed (tests build Clients directly)
		return c.proc, nil
	}
	if c.proc != nil && c.proc.alive() {
		return c.proc, nil
	}

	id, deny, err := c.toStart()
	if err != nil {
		return nil, err
	}
	launching, done, err := c.host.launches.begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	over = done
	// For a call, so with what the command line names for it. What comes here is trusted
	// (again), or is what `rta plugin dev` built from the directory it was given.
	fresh, err := c.host.launch(launching, id, deny, c.args, named(os.Args[1:])...)
	if err != nil {
		return nil, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	// What the capabilities of c are registered as, and every grant was decided on, is
	// what the process before this one declared, or the cache.
	if err := changed(id, c.raw, fresh.raw); err != nil {
		fresh.Close()
		return nil, err
	}
	old = c.proc
	c.proc, c.deny = fresh.proc, deny
	return c.proc, nil
}

// toStart is what to start for c now, and under what, c.mu held.
//
// Re-identified from the recorded path. A binary that changed on disk is a
// different artifact, and the declaration rta already published to every
// surface came from the old one — so silently serving the new one would
// mean the catalogue and the process disagree about what exists, which is
// the one thing this package validates against at startup.
func (c *Client) toStart() (Identity, DenySet, error) {
	id, err := Identify(c.Identity.Path)
	if err != nil {
		return Identity{}, DenySet{}, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	if id.Digest != c.Identity.Digest {
		return Identity{}, DenySet{}, fmt.Errorf(
			"the plugin at %s changed on disk (%s → %s); restart rta so its capabilities are re-read",
			c.Identity.Path, c.Identity.Short(), id.Short())
	}
	deny, err := c.again(id)
	if err != nil {
		return Identity{}, DenySet{}, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	return id, deny, nil
}

// Close kills the process and everything it started.
func (c *Client) Close() {
	if c == nil {
		return
	}
	// Read under the lock, because live() replaces it in place — that is what
	// lets a restarted plugin keep serving handlers registered against the dead
	// one. Not held across the end itself, which can take seconds: holding c.mu
	// through them would block every in-flight call's live() on a process that is
	// going away regardless.
	c.mu.Lock()
	p := c.proc
	c.mu.Unlock()
	if p != nil {
		p.end()
	}
}

// Open launches a plugin by command name, or returns the running one.
func (h *Host) Open(ctx context.Context, name string, args ...string) (*Client, error) {
	if err := available(); err != nil {
		return nil, err
	}
	deny, err := Resolve()
	if err != nil {
		return nil, err
	}
	id, err := Identify(name)
	if err != nil {
		return nil, err
	}
	return h.openIdentified(ctx, id, deny, args)
}

// openIdentified is Open for a caller that has already hashed the artifact.
//
// Split out so that LoadInto can check the digest against what the operator
// trusts and then launch *that* digest, rather than hashing once to decide and
// again to run. Two hashes would be two reads of a file that can change
// between them — a window this does not need to open, on the one path whose
// whole purpose is to decide whether a stranger's code may execute.
// OpenIdentified is Open for a caller outside this package that has already
// hashed the artifact and made a decision about that digest.
//
// It exists for the same reason the unexported one does: the decision and the
// launch must name one Identity. Re-resolving by path here would reopen the
// window between them, which is the whole point of the split.
func (h *Host) OpenIdentified(ctx context.Context, id Identity, args ...string) (*Client, error) {
	if err := available(); err != nil {
		return nil, err
	}
	deny, err := Resolve()
	if err != nil {
		return nil, err
	}
	return h.openIdentified(ctx, id, deny, args)
}

// OpenAllowing is Open for a caller that has decided this artifact may read
// the credential locations it declares.
//
// **`rta plugin dev` is the caller, and the reason is the one that already
// exempts it from trust**: compiling from a directory named in the command
// just typed is a stronger act of approval than a digest in a file. Without
// it a plugin author cannot exercise their own declaration at all — the
// temporary binary is rebuilt on every run, so its digest is new every time
// and `rta plugin access add` could never name it. The mechanism would be usable
// by everybody except the people writing for it.
//
// Nothing else calls this. An installed plugin's grant is read from the trust
// record by digest, which is the path that has an operator's decision behind
// it.
func (h *Host) OpenAllowing(ctx context.Context, name string, allowed []plugin.Need, args ...string) (*Client, error) {
	if err := available(); err != nil {
		return nil, err
	}
	deny, err := ResolveAllowing(allowed, nil)
	if err != nil {
		return nil, err
	}
	id, err := Identify(name)
	if err != nil {
		return nil, err
	}
	return h.openIdentified(ctx, id, deny, args)
}

func (h *Host) openIdentified(ctx context.Context, id Identity, deny DenySet, args []string) (*Client, error) {
	if err := holdStored(id); err != nil {
		return nil, err
	}
	// Here and not in buildCmd, so the cache key, the launch and the restart
	// (Client.again) all see the same policy.
	deny, err := deny.Launching(id.execPath())
	if err != nil {
		return nil, err
	}
	key := cacheKey(id, deny, args)

	if c := h.cached(key); c != nil {
		return c, nil
	}

	// Launched outside the lock. Holding it across a fork and an answer would
	// mean one plugin that is slow to start blocks every other plugin's lookup — and,
	// worse, blocks CloseAll, so the ctrl-c that was meant to escape a hanging startup
	// could not clean up after it either. CloseAll knows of it all the same, from here
	// until it is in h.running (launches).
	//
	// Never past a forced exit that has begun, as live says.
	shutdown.Hold()()
	launching, over, err := h.launches.begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("starting plugin %s: %w", id.Path, err)
	}
	defer over()
	c, err := h.describeOnly(launching, id, deny, args)
	if err != nil {
		return nil, err
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running == nil {
		h.running = map[string]*Client{}
	}
	// Checked again: two goroutines can reach the launch above for the same
	// key. The first to arrive here wins and the loser's process is closed,
	// so the cache never holds a process nothing will use.
	if existing := h.running[key]; existing != nil {
		c.Close()
		return existing, nil
	}
	h.running[key] = c
	return c, nil
}

// describeOnly returns a Client that knows what the plugin declares, with a
// live process only if it took one to find out.
//
// The cache hit path launches nothing. Client.live starts the process on the
// first call that needs it, which is the same code path a crashed plugin
// takes to come back — so "not started yet" and "died" are one case rather
// than two that drift.
//
// A miss keeps the process it just paid for rather than killing it and
// starting again on the next call: the common shape of a miss is the first
// run after installing a plugin, and that run is usually about to use it.
func (h *Host) describeOnly(ctx context.Context, id Identity, deny DenySet, args []string) (*Client, error) {
	if raw, ok := readCache(id.Digest); ok && !h.asks {
		c := &Client{Identity: id, host: h, deny: deny, args: args}
		if err := c.adopt(raw); err == nil {
			return c, nil
		}
		// A cached declaration this rta will not accept is not a reason of its own
		// to refuse the plugin: the entry may predate a validation rule. Fall
		// through and ask the process, which is refused for what it says.
	}
	c, err := h.launch(ctx, id, deny, args)
	if err != nil {
		return nil, err
	}
	// What is recorded is never written over, by this rta or by another that asked the
	// same file in the meantime. So the first declaration is the one every later one is
	// held to, and what this rta cannot read of one is the first's too.
	known := writeCache(id.Digest, c.raw)
	if err := changed(id, known, c.raw); err != nil {
		c.Close()
		return nil, err
	}
	c.raw = known
	if len(named(os.Args[1:])) > 0 {
		// Not kept where the command line names a file for the call: this process was
		// started without, before rta knew what it declares or that it is called at
		// all, and the call starts one that has it.
		c.Close()
	}
	return c, nil
}

// cacheKey identifies a process: this binary, under this policy, with these
// arguments.
//
// argv is in the key because argv is one of the three launch levers this
// package exposes, and a lever that changes the process but not
// its cache key hands a caller a process configured for somebody else. It
// cannot fire today — LoadInto passes no arguments — which is exactly why it
// is worth encoding now rather than after `rta plugin dev` starts passing
// some.
func cacheKey(id Identity, deny DenySet, args []string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%d\n", id.Digest, specHash(deny), len(args))
	for _, a := range args {
		fmt.Fprintf(h, "%d:%s\n", len(a), a)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// cached returns the client for key, or nil.
//
// Whether it has a process or not. One that was declared and not started yet is the
// ordinary state once declarations come from the cache, and the next call starts it,
// as it does for one whose process has died (live). Requiring a live process here was
// the first version and it quietly disabled the whole process cache: every Open built a
// fresh Client, so two callers of the same plugin got two processes. And the client
// with a dead one was put out of the map by it, with its commands still registered, so
// that nothing ended what the next call to them started.
func (h *Host) cached(key string) *Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.running[key]
}

// launches is what a host is starting. A process that has not answered yet is in none
// of the host's maps, which is where CloseAll finds what there is to end.
type launches struct {
	// mu is taken last: a restart comes to it with its client's held.
	mu     sync.Mutex
	over   bool
	last   int
	giveUp map[int]context.CancelFunc
	under  sync.WaitGroup
}

// begin is for one launch: the context it has, which ends with ctx and with the host,
// and what says that the launch is over, once its process has ended or is where
// CloseAll finds it.
func (l *launches) begin(ctx context.Context) (context.Context, func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over {
		return nil, nil, errors.New("rta is closing and starts no plugin any more")
	}
	if l.giveUp == nil {
		l.giveUp = map[int]context.CancelFunc{}
	}
	launching, cancel := context.WithCancel(ctx)
	l.last++
	id := l.last
	l.giveUp[id] = cancel
	l.under.Add(1)
	return launching, func() {
		l.mu.Lock()
		delete(l.giveUp, id)
		l.mu.Unlock()
		cancel()
		l.under.Done()
	}, nil
}

// end gives up on what is being started, waits until all of it is over, and lets
// nothing begin after that.
func (l *launches) end() {
	l.mu.Lock()
	l.over = true
	for _, cancel := range l.giveUp {
		cancel()
	}
	l.mu.Unlock()
	l.under.Wait()
}

// CloseAll ends every process this host started, and it starts no other.
//
// **Somebody may still be asking for one.** A dashboard's tiles run on contexts of
// their own, and nobody waits for them when it is left. One that came to its call
// while the plugins were being told to end had its own started, in no map yet or in
// one that had been gone through, and it ran on after rta in a process group of its
// own. So nothing is started from here on, and what is being started is given up on
// before the maps are read. Whoever leaves waits for no plugin to come up either.
//
// All at the same time: each has up to grace for what its calls have to undo, and a
// dashboard has as many plugins at work as it has tiles. One after the other, whoever
// left it waited for the sum.
//
// Lock order is h.mu then c.mu wherever both are held. Nothing takes them the other way
// round: live() holds c.mu and comes to launches alone, whose lock is taken last.
func (h *Host) CloseAll() {
	h.launches.end()
	h.mu.Lock()
	defer h.mu.Unlock()
	var closing sync.WaitGroup
	for _, c := range h.running {
		closing.Go(c.Close)
	}
	closing.Wait()
	clear(h.running)
	// Off the exit's list only now, with nothing left on it to close.
	if h.unregister != nil {
		h.unregister()
		h.unregister = nil
	}
}

// buildCmd assembles the exact command a plugin is launched as.
//
// Separate from launch so the spawn can be inspected without spawning it.
// Everything that makes this command safe — the sandbox wrapper, the
// environment allowlist, the process group — is applied here, and a test that
// asserted about a command it cannot read back would be asserting about its own
// copy of the code rather than about what runs.
//
// With no context: the process outlives one call by design, and binding its
// lifetime to the ctx of whichever call happened to spawn it would kill it the
// moment that call returned.
func buildCmd(id Identity, deny DenySet, args []string) *exec.Cmd {
	// Not a command built from input, whatever a taint analysis makes of a path
	// that came from a file: the name is the executable Identify hashed against the
	// digest the operator trusted (id.execPath is the private copy of that very file
	// for a plugin outside the stores), and the arguments are the host's own.
	name, argv := wrap(deny, id.execPath(), args)
	cmd := exec.Command(name, argv...) //nolint:gosec,noctx // both said above
	cmd.Env = Environ()
	if deny.Kubeconfig != "" {
		cmd.Env = append(cmd.Env, "KUBECONFIG="+deny.Kubeconfig)
	}
	harden(cmd)
	return cmd
}

// launch starts the plugin id and asks it what it declares. It inherits nothing that is
// open in rta but the descriptors kept.
func (h *Host) launch(ctx context.Context, id Identity, deny DenySet, args []string, kept ...int) (*Client, error) {
	// Before a process is paid for, and a stranger's code run, on behalf of
	// nobody: a load whose command was cancelled has the rest of the installed
	// plugins still to start.
	if err := ctx.Err(); err != nil {
		return nil, notWaitedFor(id, err)
	}
	if _, err := stage(id); err != nil {
		return nil, err
	}
	return h.start(ctx, id, deny, args, buildCmd(id, deny, args), kept...)
}

// notWaitedFor is the error of a launch whose caller stopped waiting for it,
// which says nothing about the plugin.
func notWaitedFor(id Identity, err error) error {
	return fmt.Errorf("starting plugin %s: stopped before it answered: %w", id.Path, err)
}

// start starts cmd as the plugin id, the command buildCmd assembled for it
// wherever a plugin is launched, and asks it what it declares. Taken as an
// argument so a test can start a plugin as it is on every platform, outside the
// macOS sandbox wrapper, and read what is said about it beside what is said about
// it wrapped.
//
// ctx is waited for no longer than it lasts: ^C at a command whose plugin hangs on
// its way up ends the plugin there and then, and is said to have (notWaitedFor)
// rather than told of a timeout. A process that has answered is the host's, and
// what cancels a call to it is the call's own context.
func (h *Host) start(ctx context.Context, id Identity, deny DenySet, args []string, cmd *exec.Cmd, kept ...int) (*Client, error) {
	p, err := spawn(id, cmd, deny, kept...)
	if err != nil {
		return nil, err
	}
	c := &Client{Identity: id, proc: p, host: h, deny: deny, args: args}
	raw, err := c.declaration(ctx, startTimeout)
	switch {
	case err != nil && ctx.Err() != nil:
		err = notWaitedFor(id, ctx.Err())
	case err != nil:
		err = p.unanswered(id, err)
	default:
		if err = c.adopt(raw); err == nil {
			return c, nil
		}
		c.Close()
		return nil, err
	}
	// The group first, where Close asks before it: a plugin that never answered
	// has no end of its own worth waiting for.
	p.kill()
	c.Close()
	return nil, err
}

// tooLarge is a declaration over what rta reads of one, before anything of it is
// held.
func tooLarge(id Identity, size int) error {
	return fmt.Errorf("plugin %s declares %s, over the %s rta reads of a declaration",
		id.Path, format.Bytes(size), format.Bytes(mostDeclared))
}

// declaration asks the process what the plugin declares. What comes back has been
// read by nobody yet (adopt).
func (c *Client) declaration(ctx context.Context, within time.Duration) (*rtav1.Plugin, error) {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	resp, err := c.proc.Describe(ctx, &rtav1.DescribeRequest{Protocol: frames.Protocol}, mostDeclared)
	return resp.GetPlugin(), err
}

// adopt turns a declaration into working capabilities: it attaches the handlers
// that call back over the wire, and validates the result exactly as the built-in
// registry validates a built-in.
//
// Validating here rather than trusting the plugin is the point. Everything in
// that declaration is attacker-controlled if the plugin is hostile and
// merely wrong if it is buggy, and both arrive as the same bytes — a summary
// with an OSC escape in it, a field with a type this host does not know, an
// ID that collides with a built-in. plugin.Validate is where rta already
// decides what a legal declaration is, so a remote one goes through the same
// door rather than a second one that will drift.
//
// Apart from asking for it, so that the disk cache and a live process go through
// exactly the same decode, attach and validate — the alternative being two paths
// that agree until one of them is changed.
func (c *Client) adopt(raw *rtav1.Plugin) error {
	if err := counted(raw); err != nil {
		return fmt.Errorf("plugin %s %w", c.Identity.Path, err)
	}
	decl, unknown := wire.PluginFromProto(raw)

	caps := raw.GetCapabilities()
	if len(caps) != len(decl.Capabilities) {
		// Cannot happen through wire.PluginFromProto, which maps one to one.
		// Checked anyway because the two are indexed together below and this
		// is attacker-supplied data: a mismatch would be an index panic in
		// the host, taking down every other plugin with it.
		return fmt.Errorf("plugin %s declared %d capabilities that decoded to %d",
			c.Identity.Path, len(caps), len(decl.Capabilities))
	}
	for i := range decl.Capabilities {
		// Never wired up for one this rta refuses, so that there is no handler to
		// reach whoever asks.
		if len(unknown[decl.Capabilities[i].ID]) == 0 {
			c.attach(&decl.Capabilities[i], caps[i])
		}
	}
	decl, refused, refusedRuns := split(decl, unknown)
	if err := checked(decl, refused, refusedRuns); err != nil {
		return fmt.Errorf("plugin %s declared something rta cannot accept: %w", c.Identity.Path, err)
	}
	c.Declared, c.Refused, c.RefusedRuns = decl, refused, refusedRuns
	c.raw = raw
	return nil
}

// Unread reports whether the plugin declares something this rta has no name for
// that is no reason to refuse any of it (wire.Unread): the plugin was built on a
// later SDK, and what is lost is a heading, a key or a pace.
func (c *Client) Unread() bool { return c.raw != nil && wire.Unread(c.raw) }

// Later is what each capability this rta refuses says that it has no name for, by
// ID (wire.Later), for an upgrade to compare with what another build of it says.
func (c *Client) Later() map[string]map[string][]string {
	later := make(map[string]map[string][]string, len(c.Refused))
	for _, raw := range c.raw.GetCapabilities() {
		if slices.ContainsFunc(c.Refused, func(f registry.Refused) bool { return f.Capability.ID == raw.GetId() }) {
			later[raw.GetId()] = wire.Later(raw)
		}
	}
	return later
}

// attach wires one capability's handlers to the connection.
func (c *Client) attach(dst *plugin.Capability, raw *rtav1.Capability) {
	id, declared := dst.ID, dst.Inputs
	dst.Run = func(ctx context.Context, req plugin.Request) (view.View, error) {
		if verr := c.policy().namedFile(id, declared, req); verr != nil {
			return nil, verr
		}
		if verr := notText(declared, req); verr != nil {
			return nil, verr
		}
		if verr := ownConnection(declared, req); verr != nil {
			return nil, verr
		}
		v, err := c.trusting(ctx, id, declared, req)
		return v, c.policy().deniedOpen(id, c.Identity.execPath(), req, err)
	}
	if raw.GetHasPrefill() {
		dst.Prefill = func(ctx context.Context, req plugin.Request) (map[string]any, error) {
			return c.prefill(ctx, id, withTrust(id, declared, req))
		}
	}
	// Bounds-checked rather than trusted to line up. wire.PluginFromProto
	// maps inputs one to one so it always does, which is exactly what the
	// capability-count guard in adopt says about capabilities — and this loop
	// indexes attacker-supplied data with a length nothing had checked.
	inputs := raw.GetInputs()
	for i := range dst.Inputs {
		if i >= len(inputs) || !inputs[i].GetHasSuggest() {
			continue
		}
		field := dst.Inputs[i].Name
		dst.Inputs[i].Suggest = func(ctx context.Context, req plugin.Request) []string {
			return c.suggest(ctx, id, field, withTrust(id, declared, req))
		}
	}
}
