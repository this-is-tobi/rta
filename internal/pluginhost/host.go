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
// environment and standard descriptors, and no message in proto/v1 for a
// plugin to ask for anything different. That absence is deliberate: a plugin
// that could negotiate its own confinement is a plugin that will.
package pluginhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"

	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// Timeouts, both explicit, because both defaults are wrong for a CLI.
//
// go-plugin's StartTimeout defaults to one minute. That is the time rta waits
// for a subprocess to print one line of handshake on a local machine, and it
// is paid on every single invocation by any executable on $PATH that happens
// to match the plugin prefix and is not one. Measured before this constant
// existed: a shell script named rta-plugin-x that merely slept made `rta
// plugins` hang for a full minute, and orphaned the sleep on the way out.
//
// Five seconds is generous for fork, exec and one write. It is deliberately
// not tighter: a binary being scanned by Gatekeeper on its first run after
// download, or read off a cold network filesystem, is slow once and fast
// afterwards, and failing that case would look like a broken plugin rather
// than a slow disk.
//
// Describe needs its own bound because the handshake succeeding says nothing
// about the RPC answering — a plugin can complete the handshake and then
// never reply, and without this that is an indefinite hang with the process
// cache locked behind it.
// Variables rather than constants for one reason, and it is not
// configuration: a race-instrumented build raises them, and so does one built
// with the slowhost tag (see slow.go).
// Nothing else writes to them, and there is no flag or environment variable
// behind them — the values below are what every real invocation uses.
var (
	startTimeout    = 5 * time.Second
	describeTimeout = 5 * time.Second
)

// killTimeout bounds go-plugin's own shutdown before rta stops waiting for it
// and takes the process group instead. Its internal graceful wait is two
// seconds, so this is the smallest value that does not routinely pre-empt a
// shutdown that was about to succeed.
const killTimeout = 3 * time.Second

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

	// mu guards the fields below, which revive replaces in place. The
	// capabilities handed to the registry close over this *Client, so
	// swapping its transport underneath them is what lets a restarted plugin
	// keep serving handlers that were registered against the dead one.
	mu     sync.Mutex
	client *goplugin.Client
	stub   rtav1.PluginServiceClient
	cmd    *exec.Cmd
	// words is what this process said on its stderr (lastWords), for a call
	// that loses it to report.
	words *lastWords
	// sockDir is the directory this process made its socket in (socketDir),
	// removed with the process.
	sockDir string

	// raw is the declaration exactly as it arrived, kept because attach needs
	// the has_prefill/has_suggest flags that do not survive into
	// plugin.Capability, and because it is what gets cached.
	raw *rtav1.Plugin

	// What it takes to launch this again, kept so revive does not have to be
	// handed the world.
	host *Host
	deny DenySet
	args []string
	// recorded is that what it is given is what the trust record says of it, and
	// not what its caller did (OpenAllowing, a declaration read under the full set).
	recorded bool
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

// live returns the stub to call, restarting the process first if it has died.
//
// The alternative was a lie in a hint. A crashed plugin left every capability
// the registry had already indexed pointing at a dead stub, forever, while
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
func (c *Client) live(ctx context.Context) (rtav1.PluginServiceClient, error) {
	// Held off a forced exit, as a first launch is (openIdentified), because
	// this may be one: a process restarted here once the exit had closed the
	// host outlived rta the same way. Taken before c.mu and never under it: a
	// Hold asked for once the exit has begun waits for good, and waiting
	// under c.mu would keep the exit's own Close, which takes c.mu, waiting
	// with it. Every call passes here; a Hold is a lock and a counter.
	defer shutdown.Hold()()

	// Registered before the unlock and therefore run after it: defers are
	// LIFO, so this is how the process being replaced gets torn down outside
	// the lock it was read under. Synchronous rather than a goroutine so the
	// restart is observable — a test can assert the old connection is gone
	// rather than eventually gone — and it is bounded by teardown's own
	// killTimeout, which is the wait Close already accepts.
	var (
		old     *goplugin.Client
		oldCmd  *exec.Cmd
		oldSock string
	)
	defer func() {
		if old != nil {
			teardown(old, oldCmd, oldSock)
		}
	}()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil && !c.client.Exited() {
		return c.stub, nil
	}
	if c.host == nil {
		return c.stub, nil // not host-managed (tests build Clients directly)
	}

	// Re-identify from the recorded path. A binary that changed on disk is a
	// different artifact, and the declaration rta already published to every
	// surface came from the old one — so silently serving the new one would
	// mean the catalogue and the process disagree about what exists, which is
	// the one thing this package validates against at startup.
	id, err := Identify(c.Identity.Path)
	if err != nil {
		return nil, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	if id.Digest != c.Identity.Digest {
		return nil, fmt.Errorf(
			"the plugin at %s changed on disk (%s → %s); restart rta so its capabilities are re-read",
			c.Identity.Path, c.Identity.Short(), id.Short())
	}

	deny, err := c.again(id)
	if err != nil {
		return nil, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	fresh, err := c.host.launch(ctx, id, deny, c.args)
	if err != nil {
		return nil, fmt.Errorf("restarting plugin %s: %w", c.Identity.Path, err)
	}
	// Same bytes, so Describe is the same answer; asserting it costs nothing
	// and turns a wrong assumption into a message instead of a mystery.
	if len(fresh.Declared.Capabilities) != len(c.Declared.Capabilities) {
		fresh.Close()
		return nil, fmt.Errorf("the plugin at %s declared a different catalogue on restart", c.Identity.Path)
	}
	old, oldCmd, oldSock = c.client, c.cmd, c.sockDir
	c.client, c.stub, c.cmd, c.words = fresh.client, fresh.stub, fresh.cmd, fresh.words
	c.sockDir, c.deny = fresh.sockDir, deny
	return c.stub, nil
}

// usable reports whether this client can be handed to a caller: either it has
// no process yet — the ordinary state once declarations come from the cache —
// or the one it has is still alive.
//
// It exists so the two places that ask are not reading c.client while live()
// replaces it. Both held h.mu when they asked, which is a different lock from
// the one that guards the field, and a different lock is no lock.
//
// Lock order is h.mu then c.mu wherever both are held. Nothing takes them the
// other way round: live() holds c.mu and calls launch, which takes neither.
func (c *Client) usable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client == nil || !c.client.Exited()
}

// Close kills the process and everything it started.
func (c *Client) Close() {
	if c == nil {
		return
	}
	// Silence first. Tearing a plugin down means the socket goes away under
	// whatever is still writing to it, and go-plugin's yamux session logs
	// that as an error — "failed to write header: broken pipe". It was on
	// stderr for roughly two invocations in five, which is a defect report
	// printed at a user for something rta did on purpose. Nothing after this
	// point can report a fault worth acting on, because from here the fault
	// is the intended outcome.
	// Snapshotted under the lock, because live() replaces each of these
	// in place — that is what lets a restarted plugin keep serving handlers
	// registered against the dead one — and Close read them without holding
	// it. Concurrent shutdown-while-restarting was therefore an unsynchronised
	// read of exactly the fields being written.
	//
	// Not held across the teardown itself: Kill and reap can take seconds,
	// and holding c.mu through them would block every in-flight call's live()
	// on a process that is going away regardless.
	c.mu.Lock()
	client, cmd, sockDir := c.client, c.cmd, c.sockDir
	c.mu.Unlock()

	teardown(client, cmd, sockDir)
}

// teardown ends one plugin process and everything it started.
//
// Shared by Close and by live, which discards a process every time it
// restarts one. live used to drop it on the floor: the four fields were
// replaced in place and the old *goplugin.Client was never killed, so its
// gRPC ClientConn was never closed. Measured against the example plugin,
// that is four goroutines per restart — grpcsync callback serializers, an
// HTTP/2 client transport and a yamux session, all serving a dead process —
// which on the CLI costs nothing and in `rta mcp serve` accumulates on
// exactly the path live() exists for.
//
// go-plugin's Kill first, so a well-behaved plugin gets its graceful
// shutdown; then the group, which catches whatever it spawned and did not
// clean up. Doing only the first leaves orphans holding the terminal; doing
// only the second denies every plugin a clean exit.
//
// But Kill is bounded, because it can block indefinitely on exactly the case
// the reap exists for. Its deferred clientWaitGroup.Wait() waits on the
// goroutines reading the child's stdout and stderr, and those pipes stay
// open as long as *any* process holds them — including a grandchild
// go-plugin never knew about, since runner.Kill only signals the direct
// child. So a plugin that forks and exits leaves Kill waiting for the
// grandchild's full lifetime, with the reap that would free it sitting on
// the next line, unreachable. Measured: a plugin whose whole body was
// `sleep 300` hung rta for the full five minutes.
//
// The socket directory goes last, whichever way the wait ended: by then the
// process group has been reaped, and the directory is rta's to remove
// (socketDir) whatever the plugin did or did not clean up in it.
func teardown(client *goplugin.Client, cmd *exec.Cmd, sockDir string) {
	defer removeSocketDir(sockDir)
	killed := make(chan struct{})
	go func() {
		defer close(killed)
		if client != nil {
			client.Kill()
		}
	}()
	select {
	case <-killed:
		// Clean shutdown. Still reap: a graceful exit says the plugin
		// stopped, not that everything it started did.
		reap(cmd)
	case <-time.After(killTimeout):
		// Break the pipes Kill is waiting on, which lets it finish.
		reap(cmd)
		select {
		case <-killed:
		case <-time.After(killTimeout):
			// Nothing left to try, and blocking here would trade a leaked
			// goroutine for a hung command. The process group has had a
			// SIGKILL; rta exiting is what collects the rest.
		}
	}
}

// removeSocketDir removes the directory socketDir made, and with it whatever
// socket the plugin left in it. Nothing is said when it cannot: the process
// is gone either way, and what is left is an empty directory at most. A client
// whose declaration came from the cache never launched a process and has no
// directory to remove.
func removeSocketDir(dir string) {
	if dir != "" {
		_ = os.RemoveAll(dir)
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

	// Launched outside the lock. Holding it across a fork, a handshake and an
	// RPC would mean one plugin that is slow to start blocks every other
	// plugin's lookup — and, worse, blocks CloseAll, so the ctrl-c that was
	// meant to escape a hanging startup could not clean up after it either.
	//
	// Held off a forced exit instead (internal/shutdown), until the process is
	// in h.running for CloseAll to find. Outside the lock, the process being
	// started is in no map CloseAll reads until the launch ends: an exit that
	// closed the host meanwhile closed everything but that one, which outlived
	// rta in a process group of its own — measured with a plugin that never
	// answers its handshake, an install's verification launch. Held, the exit
	// waits for the launch to end and then closes what it produced, and a
	// launch asked for once the exit has begun never starts, since its Hold
	// waits for good. The wait is short: a forced exit follows a cancelled
	// context, which ends the launch (start), and one launched for a context
	// nobody cancels is bounded by startTimeout and describeTimeout, the trade
	// shutdown.Settle already makes for a write under way.
	defer shutdown.Hold()()
	c, err := h.describeOnly(ctx, id, deny, args)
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
	if existing, ok := h.running[key]; ok && existing.usable() {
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
	if raw, ok := readCache(id.Digest); ok {
		c := &Client{Identity: id, host: h, deny: deny, args: args}
		if err := c.adopt(raw); err == nil {
			return c, nil
		}
		// A cached declaration this rta will not accept is not a reason to
		// refuse the plugin: the entry may predate a validation rule. Fall
		// through and ask the process, which is also what replaces the entry.
	}
	c, err := h.launch(ctx, id, deny, args)
	if err != nil {
		return nil, err
	}
	writeCache(id.Digest, c.raw)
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

// cached returns a usable client for key, or nil.
//
// A nil client field means "declared, not started yet", which is the ordinary
// state once declarations come from the cache — and it is usable, because the
// first call starts the process. Requiring a live process here was the first
// version and it quietly disabled the whole process cache: every Open built a
// fresh Client, so two callers of the same plugin got two processes.
func (h *Host) cached(key string) *Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c, ok := h.running[key]; ok && c.usable() {
		return c
	}
	return nil
}

// CloseAll kills every process this host started. One still starting is in
// none of its maps yet; a forced exit, the close that can come while one
// starts, waits for it first (openIdentified).
func (h *Host) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key, c := range h.running {
		c.Close()
		delete(h.running, key)
	}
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
// asserted about a ClientConfig it cannot read back would be asserting about
// its own copy of the code rather than about what runs.
func buildCmd(starting context.Context, id Identity, deny DenySet, args []string) *exec.Cmd {
	name, argv := wrap(deny, id.execPath(), args)
	cmd := exec.CommandContext(starting, name, argv...) //nolint:gosec // see below: the path is a plugin whose digest was checked
	// starting is the launch's own context (launch) and never the call's: the
	// process outlives one call by design, and binding its lifetime to the ctx
	// of whichever call happened to spawn it would kill it the moment that call
	// returned. Cancelled, it takes the process group and not the process alone,
	// for the reason harden gives.
	cmd.Cancel = func() error {
		reap(cmd)
		return nil
	}
	// Not a command built from input either, whatever a taint analysis makes of
	// a path that came from a file: the name is the executable Identify hashed
	// against the digest the operator trusted (id.execPath is the private copy
	// of that very file for a plugin outside the stores), and the arguments are
	// the host's own.
	cmd.Env = Environ()
	if deny.Kubeconfig != "" {
		cmd.Env = append(cmd.Env, "KUBECONFIG="+deny.Kubeconfig)
	}
	harden(cmd)
	return cmd
}

func (h *Host) launch(ctx context.Context, id Identity, deny DenySet, args []string) (*Client, error) {
	// Before a process is paid for, and a stranger's code run, on behalf of
	// nobody: a load whose command was cancelled has the rest of the installed
	// plugins still to start.
	if err := ctx.Err(); err != nil {
		return nil, notWaitedFor(id, err)
	}
	if _, err := stage(id); err != nil {
		return nil, err
	}
	starting, giveUp := context.WithCancel(context.Background())
	return h.start(ctx, id, deny, args, buildCmd(starting, id, deny, args), giveUp)
}

// notWaitedFor is the error of a launch whose caller stopped waiting for it,
// which says nothing about the plugin.
func notWaitedFor(id Identity, err error) error {
	return fmt.Errorf("starting plugin %s: stopped before it answered: %w", id.Path, err)
}

// start launches cmd as the plugin id, the command buildCmd assembled for it
// wherever a plugin is launched. Taken as an argument so a test can start a
// plugin as it is on every platform, outside the macOS sandbox wrapper, and
// read what is said about it beside what is said about it wrapped.
//
// giveUp ends the process cmd started, by the context cmd was built with. It is
// called when ctx is cancelled while the handshake is awaited and never after:
// go-plugin waits for a handshake whatever a caller's context says, so ^C at a
// command whose plugin hung on its way up waited for the rest of startTimeout,
// past the grace a signal gives, and was then told of a timeout. A process that
// has answered is the host's, and what cancels a call to it is the call's own
// context.
func (h *Host) start(ctx context.Context, id Identity, deny DenySet, args []string,
	cmd *exec.Cmd, giveUp context.CancelFunc) (*Client, error) {
	sockDir, err := socketDir()
	if err != nil {
		return nil, err
	}
	// Here rather than in buildCmd, which makes nothing: the directory is
	// this launch's, made just now, and a command built to be inspected
	// would leave one behind every time.
	cmd.Env = append(cmd.Env, goplugin.EnvUnixSocketDir+"="+sockDir)
	confineLaunch(cmd, deny, sockDir)

	words := &lastWords{}
	client := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig: sdk.Handshake,
		Plugins:         goplugin.PluginSet{sdk.PluginSetName: noDispense{}},
		Cmd:             cmd,
		AllowedProtocols: []goplugin.Protocol{
			goplugin.ProtocolGRPC, // and only gRPC: net/rpc is not a protocol rta speaks
		},
		// The host's environment is not the plugin's. env.go says which
		// names cross and why each one is there.
		SkipHostEnv: true,
		// mTLS on the loopback socket. This was listed among the things
		// go-plugin gives us for free; it is off by default and dialGRPCConn
		// takes the insecure branch without it.
		AutoMTLS: true,
		// Multiplexed: a broker stream, were rta to open one, rides the
		// connection already made instead of a socket of its own. It was set
		// believing it put the socket in a private 0700 directory, which it
		// does not; socketDir does, and says why the multiplexer is also why
		// the socket used to be left behind.
		GRPCBrokerMultiplex: true,
		// See the constant: the default is a minute, paid on every rta
		// invocation by anything on $PATH that matches the prefix and is not
		// a plugin.
		StartTimeout: startTimeout,
		// Set explicitly, and this is the field that matters rather than the
		// one an implementer reaches for. Stderr is the obvious-looking knob
		// and is not the leak: Logger defaults to an hclog writing to
		// os.Stderr, logStderr passes each plugin stderr line as the log
		// *message*, and hclog writes a message body unquoted — so a plugin's
		// log.Printf put raw OSC 52 on the host's terminal, reproduced
		// against v1.8.0. This one logs nothing (silentLogger), and the
		// plugin's stderr goes to Stderr, which keeps what it said for rta's
		// own word on a failure and writes nowhere (lastWords).
		Logger: silentLogger(),
		Stderr: words,
	})

	// abandon tears down a process that never became usable.
	//
	// The reap comes FIRST here, the opposite order to Close, and the reason
	// is that there is nothing to preserve: a plugin that failed to hand over
	// an address has no graceful shutdown to attempt, and Kill would block on
	// pipes its own children are holding. Taking the group first closes those
	// pipes, so the Kill that follows returns immediately, and the socket
	// directory, which is rta's and not go-plugin's (socketDir), goes after it.
	//
	// What the plugin said goes with the error, with how it exited, and when
	// that is known depends on how far the launch got.
	//
	// **A start that failed has already ended the process** (ended): go-plugin
	// kills the process it started as Start reports the failure, so how it
	// ended is decided — by itself, or by that kill — and no reap can change
	// it. What is not decided yet is go-plugin hearing of it, which waits for
	// the process's stdout and stderr to be read to their end, so before then
	// the status is not there to read and its last lines may not all be in.
	// That was a 200ms wait before the reap, which is a guess at how a
	// machine schedules: a script that had exited with status 1 was said to
	// have, in rta's words, when go-plugin heard of it inside the 200ms, and
	// in go-plugin's guesses when a loaded runner took longer. So the group
	// goes first, which ends whatever else held those pipes open, and the
	// account waits for go-plugin to have collected the process, which its
	// Kill returns after (stopped).
	//
	// One that started and then failed to connect may still be running, and
	// how it exited is its own only if it stops before the reap: it gets a
	// moment to (exitedOnItsOwn), and is read before the reap, so a status
	// rta's kill decided is never reported as the plugin's.
	abandon := func(reason string, err error, ended bool) (*Client, error) {
		if ended {
			reap(cmd)
			stopped(client)
		} else {
			exitedOnItsOwn(client)
		}
		failure := fmt.Errorf("%s %s: %w%s", reason, id.Path, withoutWrapperNotes(cmd, id, err),
			words.told(exitStatus(client, cmd)))
		if said, ok := beforeHandshake(client, cmd, err); ok {
			failure = fmt.Errorf("%s %s%s", id.Path, said, words.wrote(true))
		}
		if !ended {
			reap(cmd)
			stopped(client)
		}
		removeSocketDir(sockDir)
		return nil, failure
	}

	waiting := context.AfterFunc(ctx, giveUp)
	_, err = client.Start()
	if !waiting() {
		// Whatever go-plugin made of a process that was killed under it, and
		// one that answered as it was: this launch is over either way.
		reap(cmd)
		stopped(client)
		removeSocketDir(sockDir)
		return nil, notWaitedFor(id, ctx.Err())
	}
	if err != nil {
		return abandon("starting plugin", err, true)
	}
	proto, err := client.Client()
	if err != nil {
		return abandon("connecting to plugin", err, false)
	}
	grpcClient, ok := proto.(*goplugin.GRPCClient)
	if !ok {
		return abandon("plugin", fmt.Errorf("did not speak gRPC"), false)
	}

	c := &Client{
		Identity: id, client: client, cmd: cmd, words: words, sockDir: sockDir,
		host: h, deny: deny, args: args,
		stub: rtav1.NewPluginServiceClient(grpcClient.Conn),
	}
	if err := c.describe(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// silentLogger is the logger go-plugin is handed: one that logs nothing.
// Not none: handed none, go-plugin makes one that writes everything to
// rta's standard error. And off rather than merely writing nowhere, since
// off is what stops go-plugin parsing a plugin's stderr at all, a parse
// that panics on an entry a plugin shapes (lastWords).
func silentLogger() hclog.Logger {
	return hclog.New(&hclog.LoggerOptions{Output: io.Discard, Level: hclog.Off})
}

// exitStatus is how cmd's process exited, once client says it has, or ""
// while it runs and when it exited cleanly, which is nothing to report.
// Read after Exited, which go-plugin sets only once its Wait on cmd has
// returned, so the state it reads is the one that Wait left.
func exitStatus(client *goplugin.Client, cmd *exec.Cmd) string {
	if client == nil || cmd == nil || !client.Exited() {
		return ""
	}
	if state := cmd.ProcessState; state != nil && !state.Success() {
		return state.String()
	}
	return ""
}

// beforeHandshake is rta's account of a process that gave no handshake on
// its stdout, where go-plugin reads one — how it exited, when it exited
// before one, and the line it printed there instead, if any: a binary that
// stopped at once, one that printed why and gave up, one the macOS sandbox
// wrapper could not run at all — said after the plugin's path.
//
// go-plugin reports that as "Unrecognized remote plugin message:", an empty
// one, then "Failed to read any lines from plugin's stdout", its guesses at
// a cause — the wrong architecture, a missing library, a file mode, the
// handshake — and notes on the file it ran, its path, mode and owner. Every
// one of those is about the file and none about what the process said, and
// on macOS the file it ran is /usr/bin/sandbox-exec: the notes described the
// wrapper as if it were the plugin, root-owned and executable, which sent
// whoever read them looking at the one file that was fine. What the process
// wrote on its way out was dropped unless it was at error, and sandbox-exec's
// own line when it cannot run the plugin has no level.
//
// So this case is said in rta's words: the plugin, where it is, that it
// exited before its handshake, how, and the last lines it wrote. Read off
// go-plugin's error, which has no other shape to read: its two words for a
// stdout that ended with no line on it, one when the stream closes first and
// one when the process's exit is seen first. Pinned to the go-plugin in
// go.mod by the tests that launch such a plugin, so a release that rewords
// either fails them rather than quietly bringing its guesses back.
//
// A process that printed a line of its own where the handshake goes and
// then exited — a binary answering with its usage, one of another tool
// named like a plugin — exited before its handshake just as much, and got
// the same guesses after "Unrecognized remote plugin message:" and its line.
// The line is the clue, so it is said, after the status and bounded as the
// plugin's other words are, in place of the guesses around it.
//
// How it exited only once the process has, and by the state it left.
// go-plugin kills the process as it reports either reading, so one that
// closed its stdout and kept running is reported with the SIGKILL that ended
// it, as the state says — fairly: a process that had closed the stream it
// answers on had nothing more to do, and a SIGKILL is also what the kernel
// sends a binary whose signature macOS refuses.
//
// **A process that printed a line is said to have printed it, however it
// ended.** Once the line is out, go-plugin's kill and the process's own exit
// race, and which lands first says nothing about the plugin: the same binary
// answering with its usage exited of itself on one run and was killed over
// its line on the next, a loaded runner's scheduling deciding between rta's
// account and go-plugin's guesses. So a process that exited of itself is
// said to have, with its status and the line, and any other — killed over
// it, or still running when the launch stops waiting — is said to have
// printed the line, with nothing claimed about its end. go-plugin's guesses
// go either way: a process that printed a line ran, so the architecture, a
// library and the file's mode were never why, and its notes on the file
// describe one that was fine.
func beforeHandshake(client *goplugin.Client, cmd *exec.Cmd, err error) (string, bool) {
	const unrecognized = "Unrecognized remote plugin message: "
	text := err.Error()
	printed := ""
	switch {
	case text == "plugin exited before we could connect":
	case strings.HasPrefix(text, unrecognized):
		// go-plugin trims the line and puts its own words on the lines after
		// it, "Failed to read any lines" first when there was none.
		printed, _, _ = strings.Cut(strings.TrimPrefix(text, unrecognized), "\n")
		printed, _ = format.Head(printed, wordLength)
	default:
		return "", false
	}
	ended := client.Exited() && cmd.ProcessState != nil
	if printed == "" {
		if !ended {
			return "", false
		}
		return "exited before its handshake: " + cmd.ProcessState.String(), true
	}
	// go-plugin kills the process as it reports the line, so a signal here
	// is go-plugin's and not the plugin's way out: only one that exited of
	// itself before the kill landed exited before its handshake.
	if ended && cmd.ProcessState.Exited() {
		return "exited before its handshake: " + cmd.ProcessState.String() +
			"\nit printed in place of its handshake: " + printed, true
	}
	return "printed in place of its handshake: " + printed, true
}

// withoutWrapperNotes is err, go-plugin's, without the notes it adds on the
// file it ran when that file is the sandbox wrapper and not the plugin.
//
// go-plugin describes the file it started — its path, mode, owner and
// architecture — under every handshake it could not read, a line on stdout
// that was not one among them. On macOS that file is /usr/bin/sandbox-exec,
// so a plugin that printed something else was reported beside a root-owned
// system binary's details as if they were its own, which sent whoever read
// them looking at the one file that was fine. Unwrapped, the file is the
// plugin and the notes are true of it, and they stay.
func withoutWrapperNotes(cmd *exec.Cmd, id Identity, err error) error {
	if cmd.Path == id.execPath() {
		return err
	}
	text := err.Error()
	notes := strings.Index(text, "\nAdditional notes about plugin:\n")
	if notes < 0 {
		return err
	}
	return errors.New(strings.TrimRight(text[:notes], "\n"))
}

// exitedOnItsOwn gives a plugin that started and then failed to connect a
// moment to finish exiting, and go-plugin to say how, before the launch reaps
// it: long enough for a process that has closed its output on the way out,
// and nothing a person waits on beside a launch that failed. A courtesy and
// not a guarantee, which is why a start that failed does not use it: nothing
// says a process that answered its handshake is about to stop, so how long
// to wait for one that is can only be a guess (stopped).
func exitedOnItsOwn(client *goplugin.Client) {
	waitForExit(client, exitSettle)
}

// waitForExit returns once go-plugin has heard that client's process exited,
// or after within, whichever is first. What go-plugin hears is that its wait
// on the process returned, which is after the process's output was read to its
// end, so once the client says it exited, the status its command holds is the
// one the process left and the last lines lastWords keeps are all in.
func waitForExit(client *goplugin.Client, within time.Duration) {
	deadline := time.Now().Add(within)
	for !client.Exited() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
}

// exitSettle bounds exitedOnItsOwn.
const exitSettle = 200 * time.Millisecond

// stopped has go-plugin's Kill run for a launch that is over. Kill ends the
// process if it is still running and then returns once go-plugin has collected
// it, which it does when the process's stdout and stderr have been read to
// their end: from then on the status exitStatus reads and the last lines
// lastWords keeps are both there, whatever the machine's scheduling made of
// the time between.
//
// Bounded, by the wait Close already accepts (killTimeout), for the one thing
// the reap cannot end: a descendant that left the plugin's process group
// (setsid) and holds the plugin's output open, which Kill waits on for as long
// as it lives, so an unbounded call kept a launch that had failed from
// reporting it for the descendant's whole life. Given up on, the goroutine
// stays until the descendant lets go, the trade teardown makes for a hung
// command; the account is read without the status it would have had, which is
// go-plugin's guesses and not a wait for what may never come. Anything else
// Kill waits for is gone or going, and how long go-plugin takes to hear so is
// how long a loaded machine takes to schedule it: past 200ms on a busy
// runner, nowhere near this.
func stopped(client *goplugin.Client) {
	killed := make(chan struct{})
	go func() {
		defer close(killed)
		client.Kill()
	}()
	select {
	case <-killed:
	case <-time.After(killTimeout):
	}
}

// describe fetches the declaration and attaches the handlers that call back
// over the wire, then validates the result exactly as the built-in registry
// validates a built-in.
//
// Validating here rather than trusting the plugin is the point. Everything in
// that declaration is attacker-controlled if the plugin is hostile and
// merely wrong if it is buggy, and both arrive as the same bytes — a summary
// with an OSC escape in it, a field with a type this host does not know, an
// ID that collides with a built-in. plugin.Validate is where rta already
// decides what a legal declaration is, so a remote one goes through the same
// door rather than a second one that will drift.
func (c *Client) describe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, describeTimeout)
	defer cancel()
	resp, err := c.stub.Describe(ctx, &rtav1.DescribeRequest{}, unasked())
	if size, over := receivedOver(err); over {
		return fmt.Errorf("plugin %s declares %s, over the %s rta reads of a declaration",
			c.Identity.Path, format.Bytes(size), format.Bytes(mostUnasked))
	}
	if err != nil {
		return fmt.Errorf("describing plugin %s: %w", c.Identity.Path, err)
	}
	return c.adopt(resp.GetPlugin())
}

// adopt turns a declaration into working capabilities.
//
// Split out from describe so that the disk cache and a live Describe go
// through exactly the same decode, attach and validate — the alternative
// being two paths that agree until one of them is changed.
func (c *Client) adopt(raw *rtav1.Plugin) error {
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
