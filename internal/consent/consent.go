// Package consent parks an agent's call and waits for a person to answer it.
//
// The shape is two files in a directory rather than a daemon or a socket,
// because the two sides are two processes that never meet: `rta mcp serve`
// is a subprocess of somebody's editor, and the operator is at a terminal
// somewhere else. A request file is written by the asking process and read
// by whatever the operator is using; a decision file is written by the
// operator's process and polled for by the asker.
//
// **The request is a display; the digest is the binding.** What the parked
// call waits for is a decision naming the digest of the exact call —
// capability, scopes, profile and arguments, canonically encoded — which
// the asking process computes itself and compares. A local attacker who
// rewrites a request file so it reads `sys.cpu` while a `kv.get` waits
// changes only what the operator is shown: their approval then carries the
// displayed call's digest, no waiting call matches it, and nothing runs.
//
// **That last sentence is a property of the deciding side, not a wish**, and
// it needs one thing to be true: the digest that goes into a decision has to
// be *derived from what was displayed*, never copied out of the file. The
// first version copied it, and so the sentence above was false — rewriting
// `capability` while leaving the digest alone showed the operator `sys.cpu`,
// bound their approval to `kv.get db-password`, and ran the second one. Every
// displayed field worked that way. Request.Honest is the check, applied in
// the one walk every surface reads the queue through (Scan), and it holds
// only because the digest's inputs are exactly the fields a person reads.
// A request that does not agree with itself is kept off the queue and
// counted, because it was written by something that is not rta.
//
// **What a person is not shown is said to be missing, and tells calls apart.** A credential
// in an argument is masked before the call comes here, so the digest is the same for two
// calls that differ in it alone: they shared one question, and the yes to the one that was
// read ran the other. Which text is masked is up to whoever writes it, since anything
// shaped as a credential is, so that was a way to have any text approved. Two calls share a
// question only when they run with the same values (Call.Runs), which are compared in the
// memory of the process that asks and are written nowhere.
//
// **Decisions are sealed; requests are not.** A decision is an
// authorization, and an unsealed one rebuilds exactly the hole the grant seal
// closed for grants — a confined plugin, denied every read of the data
// directory and never denied a write, could drop an approval for itself
// (macOS confines a plugin; Linux does not, and internal/seal
// says what the seal still buys there). A request carries no authority, so
// the worst a forged one achieves is a question the operator did not
// expect, whose answer authorizes nothing.
//
// **One approval releases one call.** Identical calls wait on one question, so
// that an agent's retries are one row on the operator's screen (question), and
// for a while every one of them read the answer and ran: an agent that sent an
// http.post twenty-five times had it run twenty-five times for one yes, under a
// prompt that says "Approve once?". An approval is taken, not read: the newest
// call whose client is still there takes it, by removing the question it answers
// under the queue's lock, and the others are told it is spent. A denial is read by
// all of them, since it is about the call and not about one sending of it.
package consent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/callargs"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/seal"
	"github.com/this-is-tobi/rta/pkg/format"
)

// LookEvery is PollEvery, and shorter in a test loop: a suite that parks a call in dozens of
// its tests spent a quarter of its time between two looks. Exported because what serves the
// calls that wait is tested in its own package. It shapes how soon an answer is seen and never
// what it is, and only in *this* process.
var LookEvery = PollEvery

const (
	dir     = "agent-requests"
	keyFile = "agent-consent.key"
	// PollEvery is how often a parked call looks for its answer. Fast
	// enough that saying yes feels immediate, slow enough to be free.
	PollEvery = 200 * time.Millisecond
	// DefaultWait is how long a parked call waits by default. Under most
	// MCP clients' own timeouts, and long enough to switch windows and read
	// a line.
	DefaultWait = 90 * time.Second
	// MaxWait bounds --consent-wait: past a couple of minutes the agent's
	// own client has usually given up, and a call nobody is waiting for is
	// a lock on the operator's attention with nothing at the other end.
	MaxWait = 10 * time.Minute
	// MaxParked bounds how many questions can be waiting at once.
	//
	// Consent fatigue is *the* attack on any ask-the-human control, and it
	// needs no cleverness to mount: a model that retries a refused call in a
	// loop produces the same flood as one deliberately burying the request
	// that matters. Past a handful, a list of decisions stops being read and
	// starts being cleared, and every answer after that is a reflex. rta
	// would rather refuse the ninth call outright — exactly the refusal that
	// would have happened with no consent at all — than ask a question that
	// will be answered without being read.
	//
	// Of the whole queue and not of a server's part in it: several `rta mcp serve`
	// processes, one per editor, share this directory and the operator has one
	// attention between them.
	MaxParked = 8
	// MaxEach is how many of those places one client may take, which leaves the
	// others for everybody else.
	//
	// **The queue is one, and an agent that filled it answered for all of them.**
	// Eight calls sent at once took every place for as long as they waited, and the
	// call of another agent was refused in that time without anybody being asked.
	// One client is the agent's name with the credential it came with, over every
	// server that runs under that name: both are the operator's words for it and
	// neither is the caller's to choose.
	MaxEach = 6
	// MaxAlike is how many questions may wait about calls that were sent alike, less
	// what is masked.
	//
	// Two calls that differ in what is masked, a token or a password, are two
	// questions (Call.Runs) and one line twice on the screen: there is nothing to
	// tell them apart by, so a third asks a person nothing that they could answer
	// differently. More than one, because a call sent again after what it would do
	// has changed reads the same too, and the question about it as it is now must
	// not be kept out by the one before.
	//
	// **Of what the client sent, and never of what the question shows** (Call.Sent). A
	// question shows what the operator's connection fills in as well, and the client is
	// told whether its call was asked about: counted by that, two calls it had spelled
	// differently came to one or to two by what the connection sets, and by whether there
	// is one of that name, which is not its to know before somebody has said yes. So calls
	// that spell out what another leaves out can read the same to a person, up to MaxEach.
	MaxAlike = 2
)

// ErrTooMany means the queue of unanswered questions is full, ErrTooManyOfOne that this
// client has as many in it as one may, and ErrAlike that as many as may be were sent as
// the one that was to be asked was. Each reads as the reason a call was not put to anybody.
var (
	ErrTooMany      = fmt.Errorf("%d calls are already waiting for an answer, which is as many as may", MaxParked)
	ErrTooManyOfOne = fmt.Errorf("%d calls of this agent are already waiting for an answer, and the other places are kept for other agents", MaxEach)
	ErrAlike        = fmt.Errorf("%d calls sent as this one was, less what is masked, are already waiting for an answer", MaxAlike)
)

// Dir is where requests and decisions live.
func Dir() string { return filepath.Join(paths.Data(), dir) }

// Request is one parked call, as written for the operator to read.
type Request struct {
	ID string `json:"id"`
	// Digest binds a decision to this exact call. See the package comment:
	// everything else in this struct is display.
	Digest  string   `json:"digest"`
	Cap     string   `json:"capability"`
	Safety  string   `json:"safety"`
	Scopes  []string `json:"scopes,omitempty"`
	Profile string   `json:"profile,omitempty"`
	// Pin fingerprints the connection the profile named when this call was
	// made, carried so that answering with --ttl can issue a grant bound to
	// that connection rather than to the name. A profiled grant with no pin
	// covers nothing (internal/grant: fail-closed), so without this the
	// convenience would silently issue a dead grant.
	Pin string `json:"pin,omitempty"`
	// Agent is the name the server that took this call was launched under.
	// Carried for the same two reasons Pin is: the operator has to see which
	// of their agents is asking before they answer, and answering with --ttl
	// must issue a grant that names that agent — an agent-less grant would
	// authorize the *unnamed* server and not the one that asked.
	Agent string `json:"agent,omitempty"`
	// Credential is the bearer credential the call came with, and empty where a
	// server has one client. A hosted server answers several under one agent name,
	// and the same call from two of them is two questions: without it they were two
	// rows with nothing to tell them apart.
	Credential string        `json:"credential,omitempty"`
	Args       callargs.Args `json:"args,omitempty"`
	// Masked names the arguments that Args does not hold whole, in order.
	Masked []string `json:"masked,omitempty"`
	// Sent is what calls that were sent alike have in common (Call.alike). It is there for
	// the servers that count them in one queue, and is no part of the call: rewritten, it
	// changes what is counted and nothing of what runs.
	Sent string `json:"sent,omitempty"`
	// Preview is what the capability said it would do, from its own
	// --dry-run, so the operator approves an outcome rather than an
	// intention. Display like everything else here: it is the most
	// persuasive thing in the file and it is still not the binding.
	Preview string `json:"preview,omitempty"`
	// Why is the gate's own refusal, so the operator reads what would have
	// happened rather than only what is wanted.
	Why      string    `json:"why,omitempty"`
	AskedAt  time.Time `json:"asked_at"`
	Deadline time.Time `json:"deadline"`
	// Calls is how many identical calls wait on this question, left out while it is
	// the one that asked it. Read it through Identical.
	Calls int `json:"calls,omitempty"`
}

// mostCalls is the largest number of identical calls that is said as itself.
const mostCalls = 99

// Count is how many calls wait on the question, and whether more do than are counted.
func (r Request) Count() (n int, more bool) {
	return min(max(r.Calls, 1), mostCalls), r.Calls > mostCalls
}

// Identical is how many identical calls wait on the question, as a person is told
// it, and nothing when there is one. An answer is to all of them and an approval
// runs one, so it is said wherever the question is.
//
// Short whatever the number, because the number is the agent's: it goes up by one
// each time the call is sent, and it is said beside the call on lines that have to
// keep their room for what the call would do.
func (r Request) Identical() string {
	switch {
	case r.Calls < 2:
		return ""
	case r.Calls > mostCalls:
		return strconv.Itoa(mostCalls) + "+"
	}
	return strconv.Itoa(r.Calls)
}

// Unread says which arguments a person is asked about without being shown the whole of
// them, for every place that puts the call before somebody, and nothing where they see it
// all. Said and not left to the mask to say: the text around it is the agent's, which can
// write three stars as well as rta can.
func (r Request) Unread() string {
	if len(r.Masked) == 0 {
		return ""
	}
	return "a credential, or what reads as one, in " + format.And(r.Masked) + ": the call carries it as it was sent"
}

// Less goes after a sentence that says the arguments are the whole of the call, and takes
// back what Unread says is missing.
func (r Request) Less() string {
	if len(r.Masked) == 0 {
		return ""
	}
	return ", less what is masked"
}

// Who is the client that asked, as a sentence names it: the agent, with the
// credential it came with where there is one.
func (r Request) Who() string {
	switch {
	case r.Credential == "":
		return r.Agent
	case r.Agent == "":
		return r.Credential
	}
	return r.Agent + " (" + r.Credential + ")"
}

// Call is what the asking side knows about the call it wants to make.
type Call struct {
	Cap        string
	Safety     string
	Scopes     []string
	Profile    string
	Pin        string
	Agent      string
	Credential string
	Args       map[string]any
	// Sent is the arguments as the client gave them, masked as Args is, with nothing in them
	// that was filled in for it.
	Sent map[string]any
	// Masked is Request.Masked.
	Masked  []string
	Why     string
	Preview string
	// Runs is what the call was sent and runs with, credentials and all, in any shape that
	// %#v tells apart from another call's. It decides which calls are one question (slot) and is in
	// nothing that is written or sent: whoever reads a request could try passwords against
	// even a digest of it until one fits.
	Runs any
}

// Call reconstructs the call this request displays, so that the digest can be
// recomputed from the fields a person actually reads.
//
// **This is what makes the package comment's claim true**, and for a while it
// was missing. The claim is that rewriting a request changes only what the
// operator is shown, because their approval would then carry the *displayed*
// call's digest and no waiting call would match it. Decide did not derive a
// digest at all — it copied the one out of the file it was handed — so
// rewriting `capability` to `sys.cpu` and leaving the digest alone produced a
// prompt reading `sys.cpu`, an approval binding `kv.get db-password`, and the
// second one running. Every displayed field was rewritable that way, tested
// one at a time in tamper_test.go.
//
// The digest is unkeyed and its inputs are exactly these fields, so
// deriving it here needs no secret and no second mechanism — the check is
// that the file agrees with itself.
func (r Request) Call() Call {
	return Call{
		Cap: r.Cap, Safety: r.Safety, Scopes: r.Scopes,
		Profile: r.Profile, Pin: r.Pin, Agent: r.Agent, Credential: r.Credential, Args: r.Args, Masked: r.Masked,
	}
}

// Honest reports whether this request's display and its digest describe the
// same call.
//
// Calls is no part of the call, which stays the same one however many times it was
// sent, and is not checked either: a rewritten count misleads about how many wait
// and not about what runs, which is one of them.
//
// Why and Preview are not in the digest and so are not checked here, which is
// deliberate and is the reason this is a recomputation rather than a seal:
// both are prose *about* the call written by the asking process, and a
// mechanism that refused a request over its wording would break the queue
// every time a sentence changed. Rewriting them still misleads a reader, and
// that is the bound already stated — what it must not do is change
// what runs, and it cannot, because neither reaches the call.
//
// A request with no digest at all is not honest. That is the shape a blind
// writer produces most cheaply, and treating an absent binding as a passing
// one would make the check opt-out.
func (r Request) Honest() bool {
	return r.Digest != "" && r.Call().Digest() == r.Digest
}

// Digest is the binding: a hash over what a person is being asked to
// approve, computed identically on both sides.
//
// Unkeyed on purpose. It is not a secret and it proves nothing about who
// wrote it — it is an equality check the waiting process performs against a
// value it derived itself, which is what makes a rewritten display
// harmless. The authority in this package is the decision's seal.
//
// Why nor Preview are in it, and that is the same rule stated twice: both
// are prose *about* the call rather than part of it, and both are what the
// operator actually reads. A local attacker who rewrites either changes
// what somebody is told and not what they authorize — their approval still
// names the call that is really waiting, and the call that is really
// waiting is the one that runs or does not.
func (c Call) Digest() string {
	// Sorted keys and a fixed separator, so two encodings of the same call
	// cannot differ: Go's map iteration order would otherwise make the
	// digest depend on nothing at all.
	h := sha256.New()
	// Every field with its length, so that no text in one can say where it ends. The
	// first five had none, and the agent "gateway" asking for the record db-password was
	// the same bytes as an agent named "gateway\nscope:11:db-password" asking for no record:
	// a file rewritten from the one to the other hid the record and was still answerable.
	field := func(name, value string) { fmt.Fprintf(h, "%s:%d:%s\n", name, len(value), value) }
	field("cap", c.Cap)
	field("safety", c.Safety)
	field("profile", c.Profile)
	field("pin", c.Pin)
	// Agent is inside the digest because it is part of the call rather than
	// prose about it: rewriting it in the parked file would show the operator
	// one agent's name and bind another's request. That is exactly the rewrite
	// this digest exists to make harmless.
	field("agent", c.Agent)
	// The credential for the same reason, and because an answer is to the client the
	// person was shown: the same call with another credential is another question.
	field("credential", c.Credential)
	// In the order the call names them, which is the one they are shown in: a rename names
	// the record it takes and then the one it makes, so the two swapped are another call.
	for _, s := range c.Scopes {
		field("scope", s)
	}
	keys := make([]string, 0, len(c.Args))
	for k := range c.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, err := json.Marshal(c.Args[k])
		if err != nil {
			v = []byte(fmt.Sprintf("%q", fmt.Sprint(c.Args[k])))
		}
		fmt.Fprintf(h, "arg:%d:%s=%d:%s\n", len(k), k, len(v), v)
	}
	for _, k := range c.Masked {
		field("masked", k)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// decision is the sealed answer.
type decision struct {
	ID     string    `json:"id"`
	Digest string    `json:"digest"`
	Allow  bool      `json:"allow"`
	At     time.Time `json:"at"`
	// By names the surface that answered, for the ledger.
	By   string `json:"by,omitempty"`
	Seal string `json:"seal"`
}

func requestPath(id string) string  { return filepath.Join(Dir(), id+".request.json") }
func decisionPath(id string) string { return filepath.Join(Dir(), id+".decision.json") }

// Parked is one call that waits on a question, and the caller's handle on it.
type Parked struct {
	Request Request
	// Joined is whether the question was parked already, by an identical call:
	// the person has been told of it, and is not told again (internal/mcp).
	Joined bool

	// Gate, where there is one, lets the call through as soon as a grant covers it.
	Gate Gate

	question *question
	// key opens the answer, kept once it has been read. Missing until something
	// on this machine has been answered for the first time.
	key []byte
	// refund gives back the use of a grant that did not let the call through: see giveBack.
	refund func()
}

// Gate is what a parked call was refused by, for it to be asked again while the call waits.
// A person who issues the grant has answered as much as one who says yes, and the call used
// to wait out its time beside that grant and be told that nobody was there.
//
// Whoever parks the call brings it, since that is who knows of grants (internal/mcp). What
// is decided here is when it is asked, and that the answer and the grant do not both let
// one call through: see Parked.pass.
type Gate interface {
	// Moved is whether the gate may say something else than it did last. Each look at a
	// question asks it, so it reads no more than says whether anything changed.
	Moved() bool
	// Open asks the gate, and spends the use that the call makes of a grant. The call goes
	// on waiting where it is not open; refund gives the use back where the call is not let
	// through after all.
	//
	// **It waits for nobody.** The queue is held while it is asked, and whoever answers a call
	// waits for the queue: a denial was refused because the grants were in use. Where it would
	// have to wait it is not open, and is asked again at a later look. refund may wait, and is
	// called once the queue is let go.
	Open() (refund func(), open bool)
}

// question is one request on disk and the calls of this process that wait on it.
//
// **An agent retrying a call while its first attempt is still parked joins that
// question instead of asking it again.** The queue holds eight questions, so five
// identical retries used to be five rows on the operator's screen and three fewer
// slots for everybody else, and the retries never touch the disk.
//
// One process only, on purpose. Two servers parking the same call would need the
// second to wait on a request file the first one removes when its own wait ends,
// and Scan sweeps a decision whose request is gone, so a cross-process join would
// lose its answer in the window between the two. Two servers for one agent is the
// rare shape; one agent retrying inside one server is the flood this closes. Each
// server's question is its own row, and one approval of one of them releases one
// call of that server's.
type question struct {
	request Request
	// slot is where shared holds it.
	slot string
	// open ends with the question, by over: see Parked.Open.
	open context.Context
	over context.CancelFunc
	// callers are the calls waiting, in the order they came. The newest is the one
	// an approval goes to: a client that gave up on its first try and sent the call
	// again reads the last one, and a client that is gone without having said so is
	// told from one that is there by nothing else.
	callers []*Parked
	// said is how many callers the question on disk says there are, and counted is
	// when it was last to be written over to say so.
	said    int
	counted time.Time
	// spent is set once an approval was taken, with who gave it and how many
	// calls waited then, for the ones that did not get it.
	spent bool
	by    string
	among int
	// granted says that what let the call through was a grant, and nobody's answer.
	granted bool
	// gone says that nothing let a call through: the question was not there to be taken.
	gone bool
}

// shared is every question this process waits on, by the call it is about.
// sharedMu guards it and every question in it.
var (
	sharedMu sync.Mutex
	shared   = map[string]*question{}
	// writing is the id of the question that this process is about to put on the disk, by the
	// slot that shared has it in once it is there.
	writing = map[string]string{}
)

// writeRequest is how a question is put on the disk, a var so that a test can look at the queue
// between that and the moment it can be joined.
var writeRequest = atomicfile.Write

// join is a place on the question this process is already waiting on in slot, if
// there is one still inside its deadline.
func join(slot string) *Parked {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	q := shared[slot]
	if q == nil || !time.Now().Before(q.request.Deadline) {
		return nil
	}
	return q.wait(true)
}

func newQuestion(req Request, slot string) *question {
	q := &question{request: req, slot: slot, said: 1}
	q.open, q.over = context.WithCancel(context.Background())
	return q
}

func park(req Request, slot string) *Parked {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	q := newQuestion(req, slot)
	shared[q.slot] = q
	return q.wait(false)
}

// slot is where shared holds the question about c, whose digest is given: one that another
// call has as well only when it reads the same, runs with the same values and was going to do
// the same. A person who reads what a record holds before saying yes to its removal has not
// said it of what the record held by the time the call was sent again.
//
// Scoped to the queue directory: the files a question
// names live under one data directory, and a process that changes it —
// every test does — must not hand back a request from the other one.
//
// The digest already tells two clients of a hosted server apart, by the credential in it,
// and it has to: two of them sending the same call are not one that sent it again. An
// approval goes to one of the calls on a question, and the client of the other could not
// read the result it is told to use instead.
func (c Call) slot(digest string) string {
	told := sha256.Sum256(fmt.Appendf(nil, "%q %#v", c.Preview, c.Runs))
	return Dir() + "\x00" + digest + string(told[:])
}

// alike is the same for two calls that one client sent alike, and says nothing of what the
// operator's configuration or connection makes of them.
//
// What is masked is not told apart in it, so it is no help to whoever would try passwords
// against the file it is written to.
func (c Call) alike() string { return c.asSent().Digest() }

// asSent is c as far as its client made it, with the records it is on, which are among what was
// sent or stand in the configuration, and in which no connection has a say
// (plugin.ProfileFillable).
func (c Call) asSent() Call {
	return Call{Cap: c.Cap, Scopes: c.Scopes, Profile: c.Profile, Agent: c.Agent, Credential: c.Credential, Args: c.Sent}
}

// wait adds a call to the ones waiting on q.
func (q *question) wait(joined bool) *Parked {
	p := &Parked{Request: q.request, Joined: joined, question: q}
	q.callers = append(q.callers, p)
	return p
}

// newest reports whether p is the last call that came of those still waiting.
func (q *question) newest(p *Parked) bool {
	return len(q.callers) > 0 && q.callers[len(q.callers)-1] == p
}

// leave takes p out of the calls waiting on q. The last one out removes the
// files, unless the approval was taken: taking it removed them.
func (q *question) leave(p *Parked) {
	q.callers = slices.DeleteFunc(q.callers, func(c *Parked) bool { return c == p })
	if len(q.callers) > 0 || q.spent {
		return
	}
	q.unshare()
	_ = os.Remove(requestPath(q.request.ID))
	_ = os.Remove(decisionPath(q.request.ID))
}

// unshare ends q: a call that comes from here on does not join it.
func (q *question) unshare() {
	q.over()
	if shared[q.slot] == q {
		delete(shared, q.slot)
	}
}

// Patience is how long a question or an answer waits for a queue that is in use.
const Patience = 3 * time.Second

// ErrBusy is why nothing was asked or answered: the queue stayed in use for as long as it was
// waited for.
var ErrBusy = errors.New("the request queue is busy")

// lockQueue takes the lock every process sharing this queue takes, for as long as
// a question is asked, answered, or settled by the last call that waits on it.
func lockQueue() (release func(), err error) { return lockQueueWithin(Patience) }

// lockQueueWithin is lockQueue with a patience of the caller's own.
func lockQueueWithin(patience time.Duration) (release func(), err error) {
	release, err = filelock.Acquire(Dir()+".lock", 5*time.Second, 5*time.Millisecond, patience)
	if err == nil {
		return release, nil
	}
	if verr := filelock.Unwritable(err); verr != nil {
		return nil, verr
	}
	return nil, fmt.Errorf("%w: %w", ErrBusy, err)
}

// Ask writes the request. The caller must Close it.
func Ask(c Call, wait time.Duration) (*Parked, error) {
	if wait <= 0 {
		wait = DefaultWait
	}
	if wait > MaxWait {
		wait = MaxWait
	}
	digest := c.Digest()
	slot := c.slot(digest)
	if p := join(slot); p != nil {
		return p, nil
	}
	if err := tooBig(c); err != nil {
		return nil, err
	}
	if err := full(c, slot); err != nil {
		return nil, err
	}
	// Nor is the lock taken for what will not fit. Of a question asked now and under an id of its
	// own, so that the answer is the one there would be under the lock: an id is as long as any
	// other, and so is a date of whole seconds.
	id, err := newID()
	if err != nil {
		return nil, err
	}
	early := c.request(id, digest, wait)
	if _, err := fit(&early); err != nil {
		return nil, err
	}
	// Counting and writing happen under one lock, and that is not
	// bookkeeping tidiness. A first version counted first and wrote after,
	// with a comment calling the cap "approximate under a race"; ten
	// pipelined `tools/call` requests then parked all ten, because the
	// go-sdk dispatches each in its own goroutine, all ten read the same
	// empty directory and all ten wrote. A burst is precisely what the cap
	// exists to stop, so a bound that only holds when calls arrive one at a
	// time is not a bound at all — the same lesson grant.Reserve learned
	// against a MaxUses:1 grant, one mechanism along. The lock is shared
	// across processes for the same reason the queue is: several servers,
	// one operator's attention.
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return nil, err
	}
	release, err := lockQueue()
	if err != nil {
		return nil, err
	}
	defer release()

	// Looked for again, now that nothing else can park: identical calls sent
	// together all looked before any of them had parked, found nothing, and each
	// parked its own once it had the lock.
	if p := join(slot); p != nil {
		return p, nil
	}
	// Only requests something is still waiting on: an expired one is litter
	// Pending sweeps, not a question competing for anybody's attention.
	waiting, err := Pending()
	if err != nil {
		return nil, err
	}
	if err := room(waiting, c); err != nil {
		return nil, err
	}
	if id, err = freshID(); err != nil {
		return nil, err
	}
	req := c.request(id, digest, wait)
	body, err := fit(&req)
	if err != nil {
		return nil, err
	}
	// Said before it is on the disk, for an identical call that finds it there before it is
	// parked (full).
	defer willPark(slot, id)()
	if err := writeRequest(requestPath(id), body, 0o600); err != nil {
		return nil, err
	}
	return park(req, slot), nil
}

// request is c, whose digest is given, as a question under id that is asked now and waits for as
// long as wait.
func (c Call) request(id, digest string, wait time.Duration) Request {
	now := time.Now()
	return Request{
		ID: id, Digest: digest, Cap: c.Cap, Safety: c.Safety,
		Scopes: c.Scopes, Profile: c.Profile, Pin: c.Pin, Agent: c.Agent, Credential: c.Credential, Args: c.Args, Masked: c.Masked, Why: c.Why,
		Sent: c.alike(), Preview: c.Preview,
		AskedAt: now.UTC().Truncate(time.Second),
		// Truncated too, so the deadline an operator reads and the one this
		// process enforces are the same second.
		Deadline: now.Add(wait).UTC().Truncate(time.Second),
	}
}

// full is why there is no place for c, whose slot is given, as far as the queue can be
// read without its lock, and nil where that is not sure: the look under the lock is the one that
// decides.
//
// **To be told that the queue is full takes nothing that others wait for.** Each caller took the
// lock to be told, and an agent that goes on asking while the queue is full, in a dozen calls at
// once, kept it from whoever was to answer one of the questions, which is what makes room.
//
// It refuses what the look under the lock would have refused at that moment, by the same rules:
// one that is answered, tampered with or past its deadline takes no place. It leaves to the lock
// what this process is about to let join a question of its own (joinable), which needs no place. A
// question that only reads the same is counted as every other: it is another server's, or was left
// by one that is gone, and an agent that sent the call of one was let through to the lock each time.
//
// Nothing is swept nor written: a call that is refused leaves the queue as it was.
func full(c Call, slot string) error {
	q, err := scan(func(...string) {})
	if err != nil || slices.ContainsFunc(q.Waiting, func(r Request) bool { return joinable(r.ID, slot) }) {
		return nil //nolint:nilerr // a queue that cannot be read is for the look under the lock to report
	}
	return room(q.Waiting, c)
}

// willPark says that this process is writing the question id for slot, until done.
func willPark(slot, id string) (done func()) {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	writing[slot] = id
	return func() {
		sharedMu.Lock()
		defer sharedMu.Unlock()
		delete(writing, slot)
	}
}

// joinable reports whether the question id, found on the disk, is one that a call of slot joins:
// this process waits on it, or has written it and is about to.
func joinable(id, slot string) bool {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	q := shared[slot]
	return writing[slot] == id || q != nil && q.request.ID == id
}

// room is why no place of the queue is left for c beside the questions that wait, and nil
// where there is one.
func room(waiting []Request, c Call) error {
	sent := c.alike()
	live, own, alike := 0, 0, 0
	for _, r := range waiting {
		if !time.Now().Before(r.Deadline) {
			continue
		}
		live++
		if r.Agent == c.Agent && r.Credential == c.Credential {
			own++
		}
		if r.Sent == sent {
			alike++
		}
	}
	switch {
	case alike >= MaxAlike:
		return ErrAlike
	case live >= MaxParked:
		return ErrTooMany
	case own >= MaxEach:
		return ErrTooManyOfOne
	}
	return nil
}

// ErrTooBig means the call cannot be described inside one request file.
var ErrTooBig = errors.New("the call is too large to park")

// maxSent is how much of a request file what the client sent may take. The other half is for
// what the operator's connection fills in.
const maxSent = maxRequest / 2

// tooBig is why c cannot be asked about for the size of what its client sent, and nil where it
// can.
//
// **Measured before anything that was filled in.** The client is told whether its call was
// asked about, so a bound on the whole told one that padded its arguments up to it whether a
// connection of that name fills anything in, and how long it is. What fit refuses past this is
// left to a connection that fills in a hundred kilobytes.
func tooBig(c Call) error {
	body, err := json.MarshalIndent(c.asSent().request("", "", 0), "", "  ")
	if err != nil {
		return err
	}
	if len(body) > maxSent {
		return fmt.Errorf("%w: %d bytes of arguments is more than a person can be shown", ErrTooBig, len(body))
	}
	return nil
}

// fit encodes the request, keeping it inside what the reader will accept.
//
// The reader is bounded (maxRequest) because this directory is writable by
// something other than rta. That bound applies to rta's own files too, so
// without this it could write a request larger than it will read back: a
// parked call that no surface lists and nobody can answer, waiting out its
// deadline for an operator who was never shown it. No attacker needed — a
// preview is a capability's own dry-run output, and nothing caps how much of
// that there is.
//
// **Prose is trimmed and the call is refused**, which is the same split the
// digest already makes. Why and Preview describe the call without being part
// of it, so shortening them costs a reader some words and changes nothing
// about what is authorized — the request still binds exactly what it bound.
// Everything else *is* the call, and a call whose arguments will not fit on
// a screen is not one an operator can meaningfully consent to, so it gets
// ErrTooBig and the caller falls back to the refusal that would have happened
// with no consent at all. Showing a fraction of what is being approved would
// be worse than showing nothing, because it would be believed.
func fit(req *Request) ([]byte, error) {
	body, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(body) <= maxRequest {
		return body, nil
	}
	req.Preview, req.Why = "", ""
	if body, err = json.MarshalIndent(req, "", "  "); err != nil {
		return nil, err
	}
	if len(body) > maxRequest {
		return nil, fmt.Errorf("%w: %d bytes of arguments is more than a person can be shown",
			ErrTooBig, len(body))
	}
	// Said rather than silently dropped: the operator is about to decide with
	// less in front of them than rta had.
	req.Why = "the description of this call was too long to show, so it was left out — " +
		"the capability and its arguments above are the whole of what you are approving" + req.Less()
	if body, err = json.MarshalIndent(req, "", "  "); err != nil {
		return nil, err
	}
	// The placeholder just re-added is itself bytes, and the check two steps
	// up never accounted for them: a body that landed just under maxRequest
	// with Preview/Why stripped can land back over it once this sentence
	// goes back in. Unchecked, that body would still be written — by
	// readRequestFile's own bound, a file rta's own writer produced and
	// could never read back.
	if len(body) > maxRequest {
		return nil, fmt.Errorf("%w: %d bytes of arguments is more than a person can be shown",
			ErrTooBig, len(body))
	}
	return body, nil
}

// Open lasts for as long as the question does, which is not as long as p waits on it: a call
// that joined it may be left when p's client is gone, and one that stays is as much a reason to
// ask the person as p was.
func (p *Parked) Open() context.Context { return p.question.open }

// Close stops waiting, and removes the request and any answer to it once no
// other call waits on them. Always call it: a request left behind is a question
// the operator can still answer, for a call that stopped waiting long ago.
func (p *Parked) Close() {
	if p == nil {
		return
	}
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if slices.Contains(p.question.callers, p) {
		p.question.leave(p)
	}
}

// Answer is the outcome of waiting.
type Answer struct {
	Allowed bool
	// By is the measured origin of the decision, carried into the record
	// so an approval names who gave it rather than only that somebody did.
	By string
	// Answered is false when nobody replied before the deadline — which is
	// not a no from anybody, and the caller reports it as the refusal that
	// would have happened without consent at all.
	Answered bool
	// Spent is an approval that went to another of the identical calls waiting on
	// the question: nobody turned this one down, and nothing is left to run it on.
	Spent bool
	// Gone, with Spent, is a question that something had taken off the queue by the time a
	// call was to go on by it. Nothing says that another call did.
	Gone bool
	// Unused is an approval given while the last client still waiting was going
	// away: the person was told the call was released, and nothing ran.
	Unused bool
	// Granted is a grant that came to cover the call while nobody had answered, which let
	// it through, or with Spent another of the identical calls. By is empty then.
	Granted bool
	// Among is how many identical calls were waiting when the approval was taken.
	Among int
	// Err is an approval that is there and could not be taken: whether another call
	// has it cannot be known then, so nothing runs on it.
	Err error
}

// turn is what a look at a question finds for one of the calls waiting on it.
type turn int

const (
	// unanswered is a question with no answer yet.
	unanswered turn = iota
	// passed is an approval that is not this call's to take: a newer one waits,
	// or this one's client is gone.
	passed
	// ours is an approval this call is the one to take.
	ours
	// settled is an answer for this call: a denial, or an approval another took.
	settled
)

// Wait blocks until the call is answered, the deadline passes, or ctx ends. The call
// is not waiting once it returns, so it is waited on once.
func (p *Parked) Wait(ctx context.Context) Answer {
	if p == nil {
		return Answer{}
	}
	// No key yet means nothing has ever answered on this machine, and the first
	// `rta agent approve` creates it, so it is looked for again on each look.
	if _, err := seal.Key(keyFile, false); err != nil && !errors.Is(err, seal.ErrMissing) {
		return Answer{}
	}
	ticker := time.NewTicker(LookEvery)
	defer ticker.Stop()
	for {
		if a, done := p.collect(ctx); done {
			return a
		}
		if a, done := p.passGate(ctx); done {
			return a
		}
		select {
		case <-ctx.Done():
			return p.giveUp(ctx)
		case <-ticker.C:
			if time.Now().After(p.Request.Deadline) {
				return p.giveUp(ctx)
			}
			p.count()
		}
	}
}

// count brings the question on disk up to how many calls wait on it.
//
// Whichever call looks does it, and not the newest alone: while an agent sends the
// call again faster than a call looks, none is still the newest at its own look, and
// the number was not said for as long as that went on. What keeps every one of them
// from writing is a pace, since how often the number changes is the agent's to choose:
// half the time between two looks, so that one that comes a moment early is not
// skipped. The writes stop at mostCalls and one more, past which nothing that is said
// changes.
//
// Written from what this process holds, and only over a question that still reads as
// the one it parked: one that something else rewrote is reported by every look at the
// queue (Scan), and writing over it would remove what the report is about. A count
// that cannot be written is tried again at a later look, and costs the person the
// number and nothing else.
func (p *Parked) count() {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	q := p.question
	n := min(len(q.callers), mostCalls+1)
	if q.spent || n == q.said || time.Since(q.counted) < LookEvery/2 {
		return
	}
	q.counted = time.Now()
	if r, ok := load(q.request.ID); !ok || !r.Honest() || r.Digest != q.request.Digest {
		return
	}
	r := q.request
	if n > 1 {
		r.Calls = n
	}
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil || len(body) > maxRequest {
		return
	}
	if err := atomicfile.Write(requestPath(r.ID), body, 0o600); err == nil {
		q.said = n
	}
}

// collect is p's answer, if there is one for it by now.
//
// An approval is taken under the queue's lock or not at all (take). A lock that
// cannot be had now may be there at the next look, so the call goes on waiting with
// its approval in front of it. Only the call that has something to take asks for
// the lock: it is a file, and every waiting call looks five times a second.
func (p *Parked) collect(ctx context.Context) (Answer, bool) {
	sharedMu.Lock()
	a, found := p.look(ctx)
	sharedMu.Unlock()
	if found != ours {
		return a, found == settled
	}
	release, err := lockQueue()
	if err != nil {
		return Answer{}, false
	}
	defer release()
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if a, found = p.look(ctx); found != ours {
		return a, found == settled
	}
	return p.take(a.By, false), true
}

// look reads what there is for p, with sharedMu held. The answer names who gave it
// whichever call it is for.
func (p *Parked) look(ctx context.Context) (Answer, turn) {
	q := p.question
	if q.spent {
		return q.told(), settled
	}
	d, ok := p.decision()
	switch {
	case !ok:
		return Answer{}, unanswered
	case !d.Allow:
		return Answer{Answered: true, By: d.By}, settled
	case ctx.Err() != nil || !q.newest(p):
		return Answer{Answered: true, By: d.By}, passed
	}
	return Answer{Answered: true, By: d.By}, ours
}

// decision is the verified answer to the question p waits on.
func (p *Parked) decision() (decision, bool) {
	if p.key == nil {
		key, err := seal.Key(keyFile, false)
		if err != nil {
			return decision{}, false
		}
		p.key = key
	}
	d, ok := readDecision(p.key, p.Request.ID)
	return d, ok && d.Digest == p.Request.Digest
}

// told is what the calls waiting on q hear once it is settled and let none of them through.
func (q *question) told() Answer {
	return Answer{Answered: !q.granted, Spent: true, Gone: q.gone, Granted: q.granted, By: q.by, Among: q.among}
}

// take spends the approval on p, with sharedMu and the queue's lock held, or settles the
// question by the grant that covers p.
//
// **Removing the question is what takes it, and the lock is what makes that exact.**
// The removal alone reads like a claim, since a file can only be removed once, and it
// is not one: on macOS two unlinks of one file at the same moment can both report
// success, and two servers of one data directory would each have run the call. Behind
// the lock the removals come one after the other, and the second finds nothing there.
//
// The question goes first and its answer after it: an answer whose question is gone
// is swept by the next look at the queue (Scan), so a process that dies between the
// two leaves nothing that releases anything.
func (p *Parked) take(by string, granted bool) Answer {
	q := p.question
	err := os.Remove(requestPath(q.request.ID))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Answer{Answered: !granted, By: by, Err: err}
	}
	q.spent, q.gone, q.granted, q.by, q.among = true, err != nil, granted, by, len(q.callers)
	q.unshare()
	if q.gone {
		return q.told()
	}
	_ = os.Remove(decisionPath(q.request.ID))
	return Answer{Allowed: true, Answered: !granted, Granted: granted, By: by, Among: q.among}
}

// passGate is pass, for a call that has something to ask the gate and may be the one to.
//
// Asked at the pace of every look and not told when a grant is issued: whoever issues one
// is another process, and a look at whether a file is another one costs less than the look
// for an answer beside it. Of the calls on one question only the newest asks, so the cost
// grows with the questions, of which there are MaxParked at most, and not with the calls.
func (p *Parked) passGate(ctx context.Context) (Answer, bool) {
	if p.Gate == nil {
		return Answer{}, false
	}
	sharedMu.Lock()
	newest := p.question.newest(p)
	sharedMu.Unlock()
	if !newest || !p.Gate.Moved() {
		return Answer{}, false
	}
	release, err := lockQueue()
	if err != nil {
		return Answer{}, false
	}
	defer p.giveBack()
	defer release()
	return p.pass(ctx)
}

// giveBack gives back what pass spent of a grant for a call that did not go on by it. Once
// the queue is let go, since it waits for the lock of the grants as any call does.
func (p *Parked) giveBack() {
	if p.refund != nil {
		p.refund()
		p.refund = nil
	}
}

// pass lets p through where a grant covers it by now, with the queue's lock held.
//
// **Under the lock an answer is written under, with a look for one first.** So a call goes
// on by the person's answer or by the grant and never by both: an answer that is there is
// the one that counts, a no as much as a yes, and one that comes after finds no question
// left. And a use of the grant is spent by a call that goes on, or left for giveBack.
//
// The newest call alone, as an approval is taken, so that a grant for one more call goes to
// the one whose client is still there to read what it did. The others are told that the
// question is settled, and ask the gate for themselves (internal/mcp).
//
// Without sharedMu while the gate is asked, which reads the grants and writes them: every
// other call of this process would wait with it. Nothing settles a question but under the
// lock that is held here, for as long as it is: it is a lease, and a process that is stopped
// between the two looks finds an answer that somebody was told counts. So there are two.
//
// A question that cannot be taken off the queue ends no wait: it is still there to be answered.
func (p *Parked) pass(ctx context.Context) (Answer, bool) {
	if p.Gate == nil || ctx.Err() != nil {
		return Answer{}, false
	}
	sharedMu.Lock()
	_, found := p.look(ctx)
	newest := p.question.newest(p)
	sharedMu.Unlock()
	if found != unanswered || !newest {
		return Answer{}, false
	}
	refund, open := p.Gate.Open()
	if !open {
		return Answer{}, false
	}
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if _, found := p.look(ctx); found != unanswered {
		p.refund = refund
		return Answer{}, false
	}
	a := p.take("", true)
	if !a.Allowed {
		p.refund = refund
	}
	return a, a.Err == nil
}

// giveUp ends p's wait, its client gone or its time up, with a last look.
//
// The newest call looks under the queue's lock, and it is the only one that has to:
// it is the last one an answer can still be for. Looking and leaving without the
// lock, an answer written between the two was one the person had been told
// released a call, for a question that was gone. Under it, either this finds the
// answer or whoever gives it finds no question. A grant is looked for there as well, for
// the one issued since the look before. Once: where the grants are in use at that moment the
// call ends as one that nobody answered, since its time is up, and the same call sent again
// is let through by the grant.
func (p *Parked) giveUp(ctx context.Context) Answer {
	sharedMu.Lock()
	if !p.question.newest(p) {
		defer sharedMu.Unlock()
		return p.lastLook(ctx, nil)
	}
	sharedMu.Unlock()
	release, err := lockQueue()
	if err == nil {
		defer p.giveBack()
		defer release()
		if a, passed := p.pass(ctx); passed {
			return a
		}
	}
	sharedMu.Lock()
	defer sharedMu.Unlock()
	return p.lastLook(ctx, err)
}

// lastLook is what p is told when it stops waiting. unlocked is why the queue's
// lock could not be had, without which an approval is not taken.
func (p *Parked) lastLook(ctx context.Context, unlocked error) Answer {
	q := p.question
	a, found := p.look(ctx)
	switch found {
	case settled:
		return a
	case ours:
		if unlocked != nil {
			a.Err = unlocked
			return a
		}
		return p.take(a.By, false)
	}
	among := len(q.callers)
	q.leave(p)
	switch {
	case found == unanswered:
		return Answer{}
	case ctx.Err() == nil:
		// Its time ran out with the approval there for a newer call, which has the
		// same deadline and takes it: somebody answered, and not this one.
		return Answer{Answered: true, Spent: true, By: a.By, Among: among}
	case len(q.callers) == 0:
		return Answer{Answered: true, Unused: true, By: a.By}
	}
	return Answer{}
}

// readDecision returns a verified decision, or ok=false.
//
// An unverifiable decision is treated as absent rather than as a denial:
// the file is the one thing here an attacker might forge, and "ignore it
// and keep waiting" ends in the same refusal a denial would produce,
// without letting a forged file cut short a question the operator is in the
// middle of answering.
func readDecision(key []byte, id string) (decision, bool) {
	raw, err := atomicfile.ReadCapped(decisionPath(id), maxDecision)
	if err != nil {
		return decision{}, false
	}
	var d decision
	if err := json.Unmarshal(raw, &d); err != nil {
		return decision{}, false
	}
	want, err := sealOf(key, d)
	if err != nil || !seal.Equal(d.Seal, want) {
		return decision{}, false
	}
	if d.ID != id {
		return decision{}, false
	}
	return d, true
}

func sealOf(key []byte, d decision) (string, error) {
	d.Seal = ""
	body, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	return seal.MAC(key, body), nil
}

// Queue is what is waiting, and what was found to be lying about itself.
type Queue struct {
	// Waiting are the requests a person may read and answer, oldest first.
	Waiting []Request
	// Tampered are the ids of requests whose display does not match their
	// digest. They are kept off Waiting and counted here rather than
	// silently dropped: a request that does not agree with itself was
	// written by something other than the process that parked the call, and
	// that is the one event on this queue worth interrupting somebody for.
	Tampered []string
}

// Scan lists the queue and reports what did not survive reading.
func Scan() (Queue, error) {
	return scan(func(litter ...string) {
		for _, path := range litter {
			_ = os.Remove(path)
		}
	})
}

// scan is Scan, and sweep is what becomes of the files that nobody waits for any more.
func scan(sweep func(litter ...string)) (Queue, error) {
	var q Queue
	entries, err := os.ReadDir(Dir())
	if errors.Is(err, os.ErrNotExist) {
		return q, nil
	}
	if err != nil {
		return q, err
	}
	// Which requests exist, before judging anything — the walk below also
	// sweeps decision files whose request is gone, and that pairing has to
	// be read off one directory snapshot.
	requests := map[string]bool{}
	for _, e := range entries {
		if name := e.Name(); strings.HasSuffix(name, ".request.json") {
			requests[strings.TrimSuffix(name, ".request.json")] = true
		}
	}
	now := time.Now()
	// The key, for telling an answered request from a waiting one. Missing
	// means nothing has ever answered on this machine, so nothing is.
	key, keyErr := seal.Key(keyFile, false)
	for _, e := range entries {
		name := e.Name()
		// A decision without its request is an orphan: decide racing
		// Parked.Close can write the answer after the asker stopped waiting
		// and removed the question, and nothing else ever looks at the file
		// again — Close removes by the id it holds, and every other sweep
		// here starts from a request. Left behind, it is also the one input
		// to a stale-approval replay: ids are 32-bit, so a future Ask can
		// mint this id again, and a byte-identical call under it would find
		// an answer nobody gave *this* asking. Ask lists the queue through
		// this walk, under the queue lock, before minting an id — so
		// sweeping here is what makes that reuse meet an empty slot instead.
		if id, ok := strings.CutSuffix(name, ".decision.json"); ok && !requests[id] && orphaned(id) {
			sweep(decisionPath(id))
			continue
		}
		if !strings.HasSuffix(name, ".request.json") {
			continue
		}
		id := strings.TrimSuffix(name, ".request.json")
		r, ok := load(id)
		if !ok {
			// Nothing here will ever become a valid request: load fails only
			// for a parse error, an id that does not match its own filename,
			// or a file bigger than rta's own writer ever produces (all of
			// which land only through this directory's other writer — see
			// Honest's doc comment — since Ask writes atomically and this
			// process's own files always parse) or a file that is simply
			// gone by the time this got to it. A deadline is a property of a
			// request Scan could actually read; there is no reason to wait
			// on one for bytes that were never a request at all, and no
			// sweep elsewhere in this package will ever reach these — the
			// deadline sweep two lines below runs only for entries that
			// parsed.
			sweep(requestPath(id), decisionPath(id))
			continue
		}
		// A minute past the deadline the asker has certainly stopped
		// waiting; before that, leave it — an answer arriving on the last
		// second is still an answer. Ahead of the honesty check, so a
		// doctored request is still swept once it is stale rather than
		// accumulating as permanent litter.
		if now.After(r.Deadline.Add(time.Minute)) {
			sweep(requestPath(id), decisionPath(id))
			continue
		}
		// Filtered here, in the one function every surface reads the queue
		// through, rather than checked again in each of them. `agent
		// pending`, `agent show`, the TUI, tab completion and Decide itself
		// all arrive via this walk, and a rule enforced at the reads instead
		// would hold for exactly as long as nobody adds a sixth.
		if !r.Honest() {
			q.Tampered = append(q.Tampered, id)
			continue
		}
		// Answered is not waiting. The asker removes both files a poll
		// interval after it reads the decision, and until then the request
		// sat in this list looking answerable — a second `agent approve` in
		// that window "succeeded" too. Only a decision that verifies counts:
		// a forged one is ignored here exactly as Wait ignores it, so it
		// cannot hide a question from the person it is aimed at.
		if keyErr == nil {
			if _, answered := readDecision(key, id); answered {
				continue
			}
		}
		// Nor is one whose question went since it was read. The asker takes the
		// question away and then the answer, so to find neither here is a call
		// that is over, and listed on what was read first it came back: a person
		// was asked again about what they had just approved.
		if orphaned(id) {
			continue
		}
		q.Waiting = append(q.Waiting, r)
	}
	sort.Slice(q.Waiting, func(i, j int) bool { return q.Waiting[i].AskedAt.Before(q.Waiting[j].AskedAt) })
	sort.Strings(q.Tampered)
	return q, nil
}

// orphaned reports whether id has no question any more, asked of the question itself:
// one that is being written over as the directory is read (Parked.count) can be
// missing from what the read returns, and an answer swept on that word was the
// person's, to a call that is waiting for it.
func orphaned(id string) bool {
	_, err := os.Lstat(requestPath(id))
	return errors.Is(err, os.ErrNotExist)
}

// maxRequest bounds one request file.
//
// The file is written by rta and read by rta, and in between it sits in a
// directory whose whole threat model is that somebody else can write there.
// An unbounded ReadFile on an attacker-chosen file is a way to take the
// operator's terminal — or the server that walks this queue before every
// parked call — out with a single large write. Generous next to a real
// request, which is a few hundred bytes plus a preview.
const maxRequest = 256 << 10

// maxDecision bounds one decision file, for the reason above and one more:
// a decision is the *authorization*, where a request is only the display of
// one, and it is read on a 200ms poll for as long as a call stays parked —
// so the unbounded read this replaces was the cheaper of the two to trigger
// and the more valuable to hit. Decide writes a couple of hundred bytes;
// 4 KiB is far past anything real and still nothing to load.
const maxDecision = 4 << 10

// load reads and parses one request by id, without judging it.
//
// The honesty check is the caller's, deliberately: the two callers want
// different things from a request that does not agree with itself — Scan
// counts it, Decide refuses it by name — and a loader that dropped it would
// leave both of them unable to tell it apart from an id that expired.
func load(id string) (Request, bool) {
	raw, err := readRequestFile(id)
	if err != nil {
		return Request{}, false
	}
	var r Request
	if err := json.Unmarshal(raw, &r); err != nil || r.ID != id {
		return Request{}, false
	}
	return r, true
}

// readRequestFile reads one request, refusing one too big to be genuine.
func readRequestFile(id string) ([]byte, error) {
	return atomicfile.ReadCapped(requestPath(id), maxRequest)
}

// Pending lists the requests waiting right now, oldest first, sweeping any
// whose deadline has long passed.
//
// The sweep is here rather than on a timer because this is the only code
// that has a reason to look: a request whose asker has gone is litter, and
// litter in a list of things awaiting your decision is how the list stops
// being read.
func Pending() ([]Request, error) {
	q, err := Scan()
	return q.Waiting, err
}

// Find returns one pending request by id.
func Find(id string) (Request, bool) {
	all, err := Pending()
	if err != nil {
		return Request{}, false
	}
	for _, r := range all {
		if r.ID == id {
			return r, true
		}
	}
	return Request{}, false
}

// Decide writes the sealed answer to one request.
//
// by names the surface that answered, for the ledger. Only human surfaces
// ever call this — builtin/agent is HumanOnly, never a tool — and that
// refusal is the mechanism, not this parameter.
func Decide(id string, allow bool, by string) error {
	return decide(id, "", allow, by)
}

// DecideBound is Decide with one more precondition: the request on disk
// must still carry the digest the answerer read. The local flow can live
// without it because display and decision are seconds apart on one
// machine; a remote answer's display crossed a network and a queue that
// something else can write, so the digest of what was shown travels with
// the answer and is compared here, against the same load the decision is
// minted from — checking it any earlier would leave a gap between the
// check and the seal for the file to be swapped in.
func DecideBound(id, digest string, allow bool, by string) error {
	if digest == "" {
		// An empty binding must not degrade into Decide's trust-the-disk
		// behaviour silently: the one caller of this function always has a
		// digest, so an empty one is a bug upstream, not a choice.
		return fmt.Errorf("an answer to request %q arrived with no digest to bind it", id)
	}
	return decide(id, digest, allow, by)
}

// Held is the queue while somebody writes the grants that go with an answer.
//
// `--ttl` and `--role` issue what they issue and then answer the call, and a call that waits
// is let through by a grant too (Gate). Between the two writes it went on by the grant it was
// about to be approved beside: the answer found no question, the record named no person, and
// a grant for one more call was used up by this one. So nothing on the queue is settled from
// the first grant to the answer. For as long as that takes and no longer, since every call
// that is to be parked waits for the same lock: a person is asked nothing under it.
//
// **The lock of the grants is taken before this one, and nobody waits for it under this one.**
// Each of those grants used to wait for it by itself: while another process had the grants, no
// call could be parked, answered or refused for as long as the waits of a whole role add up to.
// So whoever holds this to write grants has theirs by then (grant.Held), and lets that go first.
//
// Two processes cannot wait for each other so. To wait for this one with the grants held is
// what an approval alone does, and whoever has this one never waits for the grants: a call that
// asks its gate is not let through where they are in use (Gate.Open), lets this one go and asks
// again later, and gives a use back only once it has (Parked.giveBack).
//
// **And that wait is a moment, however long the queue is in use.** Everybody else who needs the
// grants gives up on them sooner than on a queue: held for as long as Patience, a counted call
// and a revoke were refused, and the use that a failed call gives back was lost. An agent can
// keep the queue in use by asking. So whoever has the grants says how long it waits here (Hold),
// and lets them go before it tries again.
type Held struct{ release func() }

// Hold holds the queue for an answer to id, or says why id is not there to be answered. A queue
// that is in use is waited for as long as patience, and is ErrBusy after it.
func Hold(id string, patience time.Duration) (*Held, error) {
	release, err := lockQueueWithin(patience)
	if err != nil {
		return nil, err
	}
	if _, _, err := answerable(id, ""); err != nil {
		release()
		return nil, err
	}
	return &Held{release: release}, nil
}

// Release lets the queue go. It does nothing the second time, nor on none.
func (h *Held) Release() {
	if h != nil && h.release != nil {
		h.release()
		h.release = nil
	}
}

// Decide is consent.Decide under the lock h holds, or under one of its own where h is nil.
func (h *Held) Decide(id string, allow bool, by string) error {
	if h == nil {
		return Decide(id, allow, by)
	}
	return answer(id, "", allow, by)
}

func decide(id, digest string, allow bool, by string) error {
	// Under the queue's lock from the read to the write, so that this and the
	// last call that waits cannot cross (Parked.giveUp), and two answers given at
	// once cannot both be the first.
	release, err := lockQueue()
	if err != nil {
		return err
	}
	defer release()
	return answer(id, digest, allow, by)
}

// answerable is the request an answer to id would be to, and the key it is sealed with, with
// the queue's lock held.
func answerable(id, digest string) (Request, []byte, error) {
	// Read directly rather than through Find, and check honesty here.
	//
	// Find filters already, so routing through it would be shorter and would
	// leave this function's guarantee borrowed from a display helper — true
	// only for as long as nobody loosens a queue listing. This is the one
	// place an approval is minted, so it establishes its own precondition:
	// what is sealed below is a digest recomputed from fields this function
	// has itself confirmed match the one on disk.
	req, ok := load(id)
	if !ok {
		return Request{}, nil, fmt.Errorf("no request %q is waiting", id)
	}
	// Two ways to be unanswerable, and they are not the same news. A request
	// that is not there expired or was answered already; one that is there and
	// does not match its digest was rewritten under the operator, and telling
	// them "nothing is waiting" would file an attack on their consent prompt
	// under housekeeping.
	if !req.Honest() {
		return Request{}, nil, fmt.Errorf("request %q does not describe the call it is bound to, so it "+
			"cannot be answered — something rewrote it after rta parked it", id)
	}
	if digest != "" && req.Digest != digest {
		// Honest on its own only proves the file agrees with itself; a swap
		// for a *different* honest request under the same id passes it. The
		// answerer's digest is what pins the file to the call they read.
		return Request{}, nil, fmt.Errorf("request %q no longer describes the call that was read before answering — "+
			"it was replaced after being displayed, and the answer given binds nothing that is waiting", id)
	}
	key, err := seal.Key(keyFile, true)
	if err != nil {
		return Request{}, nil, fmt.Errorf("consent key: %w", err)
	}
	if _, answered := readDecision(key, id); answered {
		return Request{}, nil, fmt.Errorf("request %q was already answered — the caller collects the answer on its next poll", id)
	}
	return req, key, nil
}

// answer writes the answer to id, with the queue's lock held.
func answer(id, digest string, allow bool, by string) error {
	req, key, err := answerable(id, digest)
	if err != nil {
		return err
	}
	d := decision{
		// Derived from what was displayed, never copied from the file. Equal
		// to req.Digest by the check above — and written this way because the
		// version that copied it is the one that shipped the hole: a line
		// reading "trust the file" is the mistake, whether or not it is
		// currently reachable.
		ID: id, Digest: req.Call().Digest(), Allow: allow,
		At: time.Now().UTC().Truncate(time.Second), By: by,
	}
	if d.Seal, err = sealOf(key, d); err != nil {
		return err
	}
	body, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(decisionPath(id), body, 0o600)
}

// newID is short enough to type and wide enough not to collide.
func newID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// freshID mints an id no parked request already holds. 32 bits make a
// collision unlikely, not impossible, and Ask would otherwise overwrite a
// live request in place — the first call's asker left polling a file that
// now describes somebody else's question. The caller holds the queue
// lock, so check-then-write cannot race another Ask; the bound exists
// only so a broken filesystem fails as an error instead of a spin.
func freshID() (string, error) {
	for range 4 {
		id, err := newID()
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(requestPath(id)); errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
	}
	return "", errors.New("could not mint an unused request id")
}
