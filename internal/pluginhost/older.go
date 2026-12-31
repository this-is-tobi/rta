package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/frames"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// Plugins built before internal/frames, which speak gRPC through go-plugin.
//
// **This file is here for one release.** A plugin is a binary somebody else built,
// and an upgrade of rta that stopped every one installed until its index had a new
// build of it would be an upgrade nobody takes. So a program that refuses the new
// way in go-plugin's words is started again in the old one. It is given nothing by
// that: the same command, the same sandbox and the same environment, and the way
// every plugin was started until now. Once the plugins have been rebuilt, this file
// goes with socketdir.go, and with them go-plugin and gRPC, which nothing else here
// uses.

// errOlder is a launch of a plugin that speaks go-plugin's protocol and no other.
var errOlder = errors.New("built before the connection rta makes now")

// isOlder reports whether a program that ended at once did so because it found in
// frames.Variable another value than the one go-plugin has it look for: by the words
// go-plugin ends it with, which is all that it says.
func isOlder(w *lastWords) bool {
	return strings.Contains(w.wrote(true), "This binary is a plugin. These are not meant to be executed directly.")
}

// olderHandshake is what go-plugin and a plugin's own copy of it say to each other
// first.
var olderHandshake = goplugin.HandshakeConfig{
	ProtocolVersion:  1,
	MagicCookieKey:   frames.Variable,
	MagicCookieValue: "rule-them-all",
}

// describeTimeout bounds the first answer, which the handshake succeeding says
// nothing about: startTimeout is over by then. Raised as that one is (slow.go).
var describeTimeout = 5 * time.Second

// older is a process that speaks gRPC.
type older struct {
	conn    *grpc.ClientConn
	client  *goplugin.Client
	cmd     *exec.Cmd
	words   *lastWords
	sockDir string
}

func (o *older) Describe(ctx context.Context, q *rtav1.DescribeRequest, most int) (*rtav1.DescribeResponse, error) {
	return invoke(ctx, o, "Describe", q, &rtav1.DescribeResponse{}, most)
}

func (o *older) Call(ctx context.Context, q *rtav1.CallRequest, most int) (*rtav1.CallResponse, error) {
	return invoke(ctx, o, "Call", q, &rtav1.CallResponse{}, most)
}

func (o *older) Prefill(ctx context.Context, q *rtav1.PrefillRequest, most int) (*rtav1.PrefillResponse, error) {
	return invoke(ctx, o, "Prefill", q, &rtav1.PrefillResponse{}, most)
}

func (o *older) Suggest(ctx context.Context, q *rtav1.SuggestRequest, most int) (*rtav1.SuggestResponse, error) {
	return invoke(ctx, o, "Suggest", q, &rtav1.SuggestResponse{}, most)
}

// invoke makes one call, and answers what went wrong as frames.Client would where the
// host asks what it was.
//
// go-plugin lifts gRPC's own limit on a message to the largest there is. One given to
// the call is handed to gRPC, which refuses a message over it from the length its
// header declares, before any of it is read.
func invoke[A proto.Message](ctx context.Context, o *older, method string, q proto.Message, a A, most int) (A, error) {
	var none A
	var opts []grpc.CallOption
	if most > 0 {
		opts = append(opts, grpc.MaxCallRecvMsgSize(most))
	}
	err := o.conn.Invoke(ctx, "/rta.v1.PluginService/"+method, q, a, opts...)
	if err == nil {
		return a, nil
	}
	if size, over := receivedOver(err); over {
		return none, &frames.TooLargeError{Size: size, Most: most}
	}
	if status.Code(err) == codes.Unavailable {
		return none, &frames.GoneError{Err: err}
	}
	return none, err
}

// receivedOver reports whether err is gRPC refusing a message for its size, and
// that size, 0 where the message does not say ("received message larger than max
// (104857600 vs. 8388608)").
func receivedOver(err error) (size int, over bool) {
	if status.Code(err) != codes.ResourceExhausted {
		return 0, false
	}
	msg := status.Convert(err).Message()
	if !strings.Contains(msg, "larger than max") {
		return 0, false
	}
	if _, after, found := strings.Cut(msg, "("); found {
		size, _ = strconv.Atoi(strings.SplitN(after, " ", 2)[0])
	}
	return size, true
}

func (o *older) alive() bool { return !o.client.Exited() }

func (o *older) gone(within time.Duration) bool {
	waitForExit(o.client, within)
	return o.client.Exited()
}

func (o *older) told() string { return o.words.told(exitStatus(o.client, o.cmd)) }

func (o *older) end() { teardown(o.client, o.cmd, o.sockDir) }

// noDispense satisfies go-plugin's PluginSet without providing a client: rta takes
// the connection off GRPCClient and calls the service itself.
type noDispense struct {
	goplugin.NetRPCUnsupportedPlugin
}

func (noDispense) GRPCServer(*goplugin.GRPCBroker, *grpc.Server) error { return nil }

func (noDispense) GRPCClient(context.Context, *goplugin.GRPCBroker, *grpc.ClientConn) (any, error) {
	return nil, fmt.Errorf("rta calls the service directly and does not dispense")
}

// startOlder is launch for a plugin from before internal/frames.
//
// go-plugin waits for a handshake whatever a caller's context says, so ^C at a
// command whose plugin hung on its way up waited for the rest of startTimeout, past
// the grace a signal gives, and was then told of a timeout. So the command has a
// context of its own, which ends the process and is over when ctx is cancelled while
// the handshake is awaited, and never after.
func (h *Host) startOlder(ctx context.Context, id Identity, deny DenySet, args []string) (*Client, error) {
	sockDir, err := socketDir()
	if err != nil {
		return nil, err
	}
	starting, giveUp := context.WithCancel(context.Background())
	built := buildCmd(id, deny, args)
	cmd := exec.CommandContext(starting, built.Path, built.Args[1:]...) //nolint:gosec // the command buildCmd assembled
	cmd.Env, cmd.SysProcAttr = built.Env, built.SysProcAttr
	cmd.Cancel = func() error {
		reap(cmd)
		return nil
	}
	cmd.Env = append(cmd.Env, goplugin.EnvUnixSocketDir+"="+sockDir)
	confineLaunch(cmd, deny, sockDir)

	words := &lastWords{}
	client := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig: olderHandshake,
		Plugins:         goplugin.PluginSet{"rta": noDispense{}},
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

	// abandon ends a process that never became usable. The group first, where
	// teardown asks before it: there is nothing to preserve, and go-plugin's Kill
	// would wait on pipes the plugin's own children are holding. What it said goes
	// with the error once go-plugin has collected the process (stopped), in
	// go-plugin's words and not in rta's (spawned.unanswered): the program was
	// started a moment before, and said that it is a plugin.
	abandon := func(err error) (*Client, error) {
		reap(cmd)
		stopped(client)
		removeTemp(sockDir)
		return nil, fmt.Errorf("starting plugin %s: %w%s", id.Path, err, words.told(exitStatus(client, cmd)))
	}

	waiting := context.AfterFunc(ctx, giveUp)
	_, err = client.Start()
	if !waiting() {
		// Whatever go-plugin made of a process that was killed under it, and
		// one that answered as it was: this launch is over either way.
		reap(cmd)
		stopped(client)
		removeTemp(sockDir)
		return nil, notWaitedFor(id, ctx.Err())
	}
	if err != nil {
		return abandon(err)
	}
	speaks, err := client.Client()
	if err != nil {
		return abandon(err)
	}
	grpcClient, ok := speaks.(*goplugin.GRPCClient)
	if !ok {
		return abandon(errors.New("it did not speak gRPC"))
	}

	c := &Client{
		Identity: id, host: h, deny: deny, args: args,
		proc: &older{conn: grpcClient.Conn, client: client, cmd: cmd, words: words, sockDir: sockDir},
	}
	raw, err := c.declaration(ctx, describeTimeout)
	var over *frames.TooLargeError
	switch {
	case errors.As(err, &over):
		err = tooLarge(id, over.Size)
	case err != nil:
		err = fmt.Errorf("describing plugin %s: %w", id.Path, err)
	default:
		if err = c.adopt(raw); err == nil {
			return c, nil
		}
	}
	c.Close()
	return nil, err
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

// teardown ends one plugin process and everything it started.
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
	defer removeTemp(sockDir)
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
