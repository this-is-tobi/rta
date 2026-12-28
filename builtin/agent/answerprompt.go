package agent

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// requestNamed is the request an answer is about, which for a person with one
// call parked is no id at all: the question has one possible subject, and
// copying an eight-digit hex string off a notification that has already gone
// is the step that gets skipped, or typed from memory against the wrong call.
// With several parked the answer is a list to choose from, never a guess —
// approving the wrong one of two is not a mistake the next command takes back.
//
// Only the local queue. A remote server's answer is signed over the digest of
// what the operator's own machine read (remoteAnswer), and reading the queue
// to pick the one request would cost the operator key's passphrase twice.
//
// **An approval that nothing shows the call for needs its id.** The one call that
// is parked when the command is typed is not necessarily the one parked when a
// script's `--yes` runs, and with the card skipped nothing ever puts the
// call that was meant beside the call that was answered. So a bare approve is
// for the person at a terminal, who is shown the call and asked, and for a dry
// run; `--yes` and anything that is not a terminal name the request, as
// they always had to. Showing and denying are never a release, so they guess.
//
// target is the capability being answered, for the call the list names, and catalog what
// says of each which of its arguments come first.
func requestNamed(req plugin.Request, target string, catalog func() []plugin.Capability) (string, *view.Error) {
	if id := req.String("id"); id != "" {
		return id, nil
	}
	sf := req.Surface()
	if server := strings.TrimSpace(req.String("server")); server != "" {
		return "", view.Errorf("agent.request.unnamed", "name the request parked on %s", server).
			WithHint(sf.CapabilityName("agent.pending") + " with the server lists them").WithInput("id")
	}
	q, err := consent.Scan()
	if err != nil {
		return "", view.Errorf("agent.pending.unreadable", "%v", err)
	}
	switch len(q.Waiting) {
	case 1:
		only := q.Waiting[0]
		if target == "agent.approve" && !req.DryRun && (req.Yes || !atTerminal(req)) {
			return "", view.Errorf("agent.request.unnamed",
				"%s is waiting, and nothing here would show it to you before it is approved, so name it",
				agentcall.Named(only.Cap, only.Scopes)).
				WithHint("`" + sf.Call(target, plugin.Arg{Name: "id", Value: only.ID, Positional: true}) +
					"` approves it; at a terminal `" + sf.Call(target) + "` alone shows the call and asks").WithInput("id")
		}
		return only.ID, nil
	case 0:
		if len(q.Tampered) > 0 {
			return "", unknownRequest(sf, q.Tampered[0])
		}
		return "", view.Errorf("agent.request.none", "no call is waiting for an answer").
			WithHint("a parked call appears in " + sf.CapabilityName("agent.pending") +
				" and expires on its own, with the agent told")
	}
	waiting := append([]consent.Request(nil), q.Waiting...)
	sort.SliceStable(waiting, func(i, j int) bool { return waiting[i].AskedAt.Before(waiting[j].AskedAt) })
	return "", view.Errorf("agent.request.several", "%d calls are waiting, so say which:\n  %s",
		len(waiting), strings.Join(choices(catalog, waiting, "  "), "\n  ")).
		WithHint("`" + sf.Call(target, plugin.Arg{Name: "id", Value: plugin.Placeholder("id"), Positional: true}) + "`").WithInput("id")
}

// atTerminal reports whether a person can be asked something: the command line,
// with a terminal on standard input. stdio.Real and not os.Stdin, which main
// has pointed at /dev/null by then (stdio.Claim) — the same question kv asks
// before it prompts for a passphrase.
var atTerminal = func(req plugin.Request) bool {
	return req.Surface() == plugin.SurfaceCLI && term.IsTerminal(int(stdio.Real().Fd()))
}

// putQuestion writes what a person at the terminal is shown and reads their
// line back. On standard error, never standard output, for the reason the
// passphrase prompt is: a redirected answer must not carry the question into a
// file. A var so a test can answer without a terminal.
var putQuestion = func(card, prompt string) (string, error) {
	defer shutdown.Prompting()()
	return askLine(stdio.Real(), os.Stderr, card, prompt)
}

// questionSize is stdio.QuestionSize, a variable so that a test can say a size.
var questionSize = stdio.QuestionSize

// askLine writes the card and the prompt to out and reads one line from in.
//
// On the rows of the terminal and not as lines for it to wrap (textclean.Rows): the record,
// the arguments and the preview are the agent's, and a line of theirs that the terminal
// wraps goes on where a line of the card begins.
func askLine(in io.Reader, out io.Writer, card, prompt string) (string, error) {
	fmt.Fprint(out, onRows(card+prompt))
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		// A closed input ends no line of its own, and what is written next
		// would run on from the question.
		fmt.Fprintln(out)
	}
	return strings.TrimSpace(line), err
}

// onRows is text as it stands on the terminal a question is put on.
func onRows(text string) string {
	cols, _ := questionSize()
	return textclean.Rows(charset.Shown(os.Getenv, text), cols, charset.ASCIIOnly(os.Getenv))
}

// confirmApprove shows a person at a terminal the call they are about to
// release, and asks.
//
// **The prompt is for the person, not a gate.** Without a terminal, and with
// --yes, the answer is given as it always was, because the one-shot answer
// releases a single call an agent with a shell could have made itself (the
// reasoning at the guard in runApprove) and a prompt only a pty can answer is no
// control against anything that can open one. What it prevents is the other
// kind of mistake: `agent approve 6904368d` copied off a notification approved
// a note removal that was never on screen. The card is the capability, the
// record, the arguments and what the capability's own dry run said it would
// do — the page `agent show` draws, in the few lines a question has room for.
//
// goesOn is which other calls a yes lets on (letsOn), under all the rest: they run at once,
// and are as much what the answer is about as the call it names.
//
// Anything but y or yes is no, a closed input included: the call stays parked,
// and the person is told how to refuse it now or leave it to expire.
func confirmApprove(r consent.Request, role, ttl string, reveals bool, server, goesOn string) bool {
	// Written to the terminal directly, past the renderer that cleans everything
	// else a person reads here, so the card is cleaned on the way out: a record or
	// a preview carrying a cursor movement must not be able to redraw the card
	// above the question it is the subject of.
	card := allowCard(r, reveals, role != "" || ttl != "", server)
	if goesOn != "" {
		card += cardRow("waiting", goesOn) + "\n"
	}
	answer, _ := putQuestion(textclean.Terminal(card), approveQuestion(r, role, ttl)+" [y/N] ")
	switch strings.ToLower(answer) {
	case "y", "yes":
		return true
	}
	return false
}

// approveQuestion is the question, which says what saying yes goes beyond the one
// call: a grant that keeps answering it, or the whole role the call's line
// belongs to. The person who typed --ttl or --role asked for that, and is
// still shown it, because the card above it is the thing they are agreeing to.
//
// **The grant is named, not "it".** What --ttl issues is the capability on the
// records the call names and nothing about its other arguments (Authorize), so
// a net.send to a host on a Redis port with a CONFIG SET for its data, answered
// "keep allowing it", was a grant of net.send to that host on any port and with
// any data: the question has to say that, beside the card that shows only the
// one call.
//
// A grant names an agent, and every credential a server answers is that one agent, so
// where the card names a credential the question says that the yes goes beyond it.
func approveQuestion(r consent.Request, role, ttl string) string {
	switch {
	case role != "":
		whoever := ""
		if r.Credential != "" {
			whoever = ", whichever credential it is called with"
		}
		return "Approve this call, and issue the role " + role + " to " + agentOr(r.Agent) + whoever + "?"
	case ttl != "":
		whoever := ""
		if r.Credential != "" {
			whoever = " and whichever credential " + agentOr(r.Agent) + " is called with"
		}
		return "Approve this call, and keep allowing " + agentcall.Named(r.Cap, r.Scopes) +
			", whatever else it is called with" + whoever + ", for " + ttl + "?"
	}
	return "Approve once?"
}

// agentOr is the agent a question names, or the unnamed server's own words.
func agentOr(agent string) string {
	if agent == "" {
		return "the agent"
	}
	return agent
}

// allowCard is what the question is about, in lines. granting says that a yes
// issues a grant as well, and server is the one that parked the call, "" for this
// machine, whose catalogue and whose shell speak only for a call of its own.
//
// How many identical calls wait is the last of them, right above the question: the
// arguments and the preview are the agent's to make long, and what they scroll off
// a short terminal is the top.
func allowCard(r consent.Request, reveals, granting bool, server string) string {
	return cardWith(r, reveals, granting, server, showCall(r, server))
}

// cardWith is allowCard where show, and not a command of its own, is what has the whole of a
// call that the card cuts.
func cardWith(r consent.Request, reveals, granting bool, server, show string) string {
	var b strings.Builder
	head := agentcall.Named(r.Cap, r.Scopes)
	if who := r.Who(); who != "" {
		head += " — " + who + " asked " + format.Ago(r.AskedAt)
	}
	fmt.Fprintln(&b, underTheFirst(head))
	row := func(label, value string) { fmt.Fprintln(&b, cardRow(label, value)) }
	if r.Profile != "" {
		row("connection", r.Profile)
	}
	args, cut := argLines(r, show)
	for i, line := range args {
		label := ""
		if i == 0 {
			label = "arguments"
		}
		row(label, line)
	}
	if line := r.Unread(); line != "" {
		row("masked", line)
	}
	if line := revealsRead(reveals, server); line != "" {
		row("reveals", line)
	}
	body := r.Preview
	if body == "" {
		body = notPreviewedBrief(r, cut, reveals, server, show)
	}
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	const most = 12
	for i, line := range lines {
		label := ""
		if i == 0 {
			label = "would do"
		}
		if i == most {
			row(label, "… "+format.Count(len(lines)-most, "more line", "more lines"))
			break
		}
		row(label, line)
	}
	if w := kvWarning(r); w != "" && server == "" {
		row("warning", w)
	}
	switch n := r.Identical(); {
	case n == "":
	case granting:
		row("identical", n+" of this call wait: approving runs one of them, and the grant the others it covers")
	default:
		row("identical", n+" of this call wait, and approving runs one of them")
	}
	return b.String()
}

// cardRow is a line of the card, value beside what it is.
func cardRow(label, value string) string {
	return fmt.Sprintf("  %-10s  %s", label, underTheFirst(value))
}

// underTheFirst is value with every line after its first behind the column that the values of
// a card are in. An agent writes some of them and names others: a line of its own that began
// where the lines of a card do was a second call on it, under the one that is asked about.
func underTheFirst(value string) string {
	return strings.ReplaceAll(value, "\n", "\n"+strings.Repeat(" ", 14))
}

// showCall is the command that has the whole of a call its card cut.
func showCall(r consent.Request, server string) string {
	args := []plugin.Arg{{Name: "id", Value: r.ID, Positional: true}}
	if server != "" {
		args = append(args, plugin.Arg{Name: "server", Value: server})
	}
	return plugin.SurfaceCLI.Call("agent.show", args...)
}

// wideArg is how many characters of one argument the card shows, and mostArgs
// how many arguments: a question has room for a few lines, and the detail page
// has the whole of them.
const (
	wideArg  = 72
	mostArgs = 8
)

// argLines is a parked call's arguments as the card shows them: a row each, in
// name order, each as the detail page shows a value but cut at wideArg
// characters with a tail that says how much is left and where it is. cut says
// whether anything was left out, because a card that cuts must not claim to be
// the whole of the call.
//
// One row each, where they were joined on a line cut at sixty characters: the
// first long value took the line, and the arguments after it, port and data
// among them, were not on the card at all. They were what the question was
// about.
func argLines(r consent.Request, show string) (rows []string, cut bool) {
	keys := make([]string, 0, len(r.Args))
	for k := range r.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		if i == mostArgs {
			rows = append(rows, "… "+format.Count(len(keys)-mostArgs, "more argument", "more arguments")+
				" — "+show)
			return rows, true
		}
		line := k + "=" + argValue(r.Args[k])
		if n := utf8.RuneCountInString(line); n > wideArg {
			line = string([]rune(line)[:wideArg-1]) + "… (" +
				format.Count(n-(wideArg-1), "more character", "more characters") + " — " + show + ")"
			cut = true
		}
		rows = append(rows, line)
	}
	return rows, cut
}

// declined is the answer to a question the person said no to, or did not
// answer: nothing was released, and what could be is named.
func declined(sf plugin.Surface, r consent.Request) view.View { return declinedOn(sf, r, "") }

// declinedOn is declined for a call parked on another machine, whose refusal
// has to name the server too: the command without it answers this machine's
// queue, where that call is not.
func declinedOn(sf plugin.Surface, r consent.Request, server string) view.View {
	args := []plugin.Arg{{Name: "id", Value: r.ID, Positional: true}}
	if server != "" {
		args = append(args, plugin.Arg{Name: "server", Value: server})
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "not approved", Value: agentcall.Named(r.Cap, r.Scopes) + " is still waiting"},
		{Key: "to refuse it now", Value: "`" + sf.Call("agent.deny", args...) + "`; left alone it expires and the agent is told"},
	}}
}

// revealsLine is what a person approving a call that reveals is told: the
// answer is the stored value, and it goes where the agent's answers go.
const revealsLine = "the stored value itself, not a masked copy — it becomes part of the agent's context"

// revealsValue reports whether the capability a parked call names reveals a
// stored value, from this machine's own catalogue and never from the request,
// which is a file the agent's server wrote: a request that said it revealed
// nothing would have left the page quiet about the one thing it is for.
func revealsValue(catalog func() []plugin.Capability, id string) bool {
	if catalog == nil {
		return false
	}
	for _, c := range catalog() {
		if c.ID == id {
			return c.Reveals
		}
	}
	return false
}

// revealsCell is revealsLine in a queue's column, beside the call it is about.
const revealsCell = "the stored value"

// revealsRead is what a person answering a call is told of what it hands over: a
// stored value, where this machine's catalogue says so; and of a call that another
// server parked, that the server does not say. Its request has the class every gate
// reads, which is the same for a call that changes something and for one that
// reveals, and where the page of a local one says which, a page that said nothing
// would read as the first. This machine's catalogue is not asked: that server may run
// something else under the name.
func revealsRead(reveals bool, server string) string {
	switch {
	case server != "":
		return server + " does not say — what it hands over may be a stored value, which becomes part of the agent's context"
	case reveals:
		return revealsLine
	}
	return ""
}

// classRead is the safety class of a waiting call as a person reads it: the
// request's own, except for a write that hands over a stored value, which is a
// write so that every gate treats it as the act it is and changes nothing by
// being one. "reveal" is the word the catalogue has for it. A destructive call
// that reveals stays destructive, the worse of the two.
func classRead(r consent.Request, reveals bool) string {
	if reveals && r.Safety == string(plugin.Write) {
		return "reveal"
	}
	return r.Safety
}

// outcomeRead is what a waiting call would do as the queue on a screen says it:
// that it reveals, first, since a call that is only a reveal has no preview and
// the cell of one that has is cut from the end, and then what its dry run said. On
// its own that is said without its "would": the column is headed Would Do, and the
// word took the cell of a narrow queue from the one that says what is done.
//
// known is false of a queue read from another server, whose requests do not say
// which of the two a write is (revealsRead). The cell of one with no preview says
// that it may be a reveal, and in its first words, which are what a narrow queue
// keeps: an empty one beside "write" would read as a call that only writes.
//
// A call that has no preview and names no record either says here what it was called with
// (consent.Request.Given), after "with", so that it does not read as one: two of them were
// the same row twice.
func outcomeRead(r consent.Request, d declared, known bool) string {
	var said []string
	switch {
	case !known && r.Preview == "" && r.Safety == string(plugin.Write):
		said = append(said, "may reveal a stored value")
	case d.reveals:
		said = append(said, "reveals "+revealsCell)
	}
	switch given := r.Given(d.inputs); {
	case given != "":
		said = append(said, "with "+given)
	case r.Preview != "" && len(said) > 0:
		said = append(said, r.Preview)
	case r.Preview != "":
		said = append(said, strings.TrimPrefix(r.Preview, "would "))
	}
	return strings.Join(said, " · ")
}

// declared is what this machine's catalogue has to say of a waiting call: whether it hands
// over a stored value (revealsValue), and its inputs, in the order it is asked with them.
type declared struct {
	reveals bool
	inputs  []plugin.Field
}

// declarer is what the catalogue declares for every call of a queue, read once: nil for a nil
// catalogue, which says nothing of any.
func declarer(catalog func() []plugin.Capability) func(string) declared {
	if catalog == nil {
		return nil
	}
	all := map[string]declared{}
	for _, c := range catalog() {
		all[c.ID] = declared{reveals: c.Reveals, inputs: c.Inputs}
	}
	return func(id string) declared { return all[id] }
}

// kvWarning is what a person approving a kv call is told before the agent finds
// out: this shell has nothing that opens the store unattended, and a server
// inherits the environment it was started from — the assumption `rta doctor`
// makes on the agent's behalf (kv.Unlockable). Approving releases the call and
// the call then fails, and the agent reads kv.passphrase.missing a minute after
// the operator said yes, with nothing on the operator's screen to connect the
// two.
//
// Worded as a likelihood: the server may have been started with a passphrase
// this shell does not hold, and a warning that claims the call will fail when
// it will not is one people stop reading. Empty when the store is not there to
// be unlocked, or cannot be read, which say their own thing elsewhere.
func kvWarning(r consent.Request) string {
	if plugin.Namespace(r.Cap) != "kv" {
		return ""
	}
	ok, why := kv.Unlockable()
	if ok || why == "no store" || why == "unreadable" {
		return ""
	}
	return "no passphrase or key here opens the kv store unattended — unless the server has one, " +
		"the agent gets kv.passphrase.missing once you approve"
}

// notPreviewedBrief is notPreviewed for a card, which has a line for it and
// not the paragraph the detail page gives: the same three reasons, in the
// words a question has room for.
func notPreviewedBrief(r consent.Request, cut, reveals bool, server, show string) string {
	what := "a " + r.Safety + " call"
	switch {
	case server != "":
		what = "not a destructive call"
	case reveals:
		what = "it hands over a stored value"
	}
	switch {
	case r.Safety != string(plugin.Destructive) && cut:
		return "no preview — " + what + ", and the arguments above are cut: " + show + " has all of them" + r.Less()
	case r.Safety != string(plugin.Destructive):
		return "no preview — " + what + ", so the capability and arguments above are all of it" + r.Less()
	case r.Profile != "":
		return "no preview — the connection is resolved only after you answer"
	default:
		return "no preview — the plugin's own dry run is not something rta can check, or it did not finish"
	}
}

// lockedWarnings says that locks hold the call just approved, and how to lift each, as how
// words it, and is empty with none. The bridge refuses a frozen agent or credential before
// any other gate, so the answer releases nothing while one stands — said here, because
// "approved" on the operator's screen and "refused" on the agent's is the one disagreement
// between the two that nothing else explains.
//
// A warning and not a row of the receipt, as the grant an answer could not issue is: of a
// receipt the TUI keeps the one line in its footer, and an answer that carries a warning it
// opens as a page.
func lockedWarnings(sf plugin.Surface, locks []lockdown.Lock, how func(lockdown.Lock) string) []view.Error {
	if len(locks) == 0 {
		return nil
	}
	who, lift := make([]string, len(locks)), make([]string, len(locks))
	for i, l := range locks {
		who[i], lift[i] = l.Said(), how(l)
	}
	said := fmt.Sprintf("%s %s locked, so the call is refused anyway until %s",
		format.And(who), format.Plural(len(locks), "is", "are"), format.And(lift))
	if locks[0].Held() {
		said = fmt.Sprintf("the locks rta keeps cannot be read or do not verify, so the call is refused anyway until `%s` "+
			"has been looked at", sf.Call("lock.list"))
	}
	return []view.Error{{Code: "agent.approve.locked", Advisory: true, Message: said}}
}
