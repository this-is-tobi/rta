package grant

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/this-is-tobi/rta/builtin/internal/agentcall"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `grant allow --from 323`: the grant that call 323 of the agent record was refused for
// want of, named by the call's number in place of its capability, record, profile and
// agent.
//
// A call that waits is approved with its grant in one step (`agent approve --ttl`). One
// that was refused is read about later, and the grant it lacked was typed out again
// from the record, or copied off the refusal the agent was handed.
//
// **The number is the person's and everything behind it is the agent's.** Whoever types
// a grant has read what they typed. Here an agent chose the capability, the record and
// the profile, and may have made the call for the grant it would be answered with. So
// nothing is taken from the entry that the entry does not say whole, the grants are the
// ones Answer builds for a parked call and no wider, and whoever can answer is shown
// them before they are issued.
//
// An agent reaches none of it: grant.allow is never a tool (HumanOnly), whichever input
// names the grant.

// ShownInput carries, from the screen that showed what a number would grant to the run
// that grants it, what was shown (Missed.Shown).
//
// Not a declared input, for the reason `detail` is none: nobody types it, and a box or a
// flag for it would be one to leave alone. It can only refuse. A run that holds it
// issues nothing when the record, the connection or the grants say something else than
// they did on the screen, and one without it reads them for the first time.
const ShownInput = "from-shown"

// Missed is a refused call as the grants it was missing: what is left to issue for it,
// and what a person reads before they do.
type Missed struct {
	// Seq is the call's number in the record, and At when it was made.
	Seq int64
	At  time.Time
	// Asked is what the grants name. Its Records are the ones no grant covers now, and
	// its Pin the connection the profile leads to now.
	Asked
	// grants are what Answer builds for it, on the default terms.
	grants []core.Grant
	// leads is where the configuration takes such a call now, which says no place itself:
	// what the profile is, or what the plugin's own section says for a call that named
	// none. led is what the record says of whether that is where the call went, and
	// section the stamp of what the plugin's own section decides, a credential the words
	// keep back among it.
	leads   string
	led     since
	section string
	// every is the input that names a record of the capability, when the call named
	// none and a grant for it is on all of them.
	every string
	// standing are the grants that cover the rest of the call, in words, and covering the
	// same as something to compare: the words tell the time as it is read, and a moment
	// less than two minutes ahead reads otherwise than the same one did before.
	standing []string
	covering []string
	notes    []string
	words    string
	seal     string
	// longest is the most time the team's policy lets a grant stand, 0 where it says none.
	longest time.Duration
}

// SaysMissing reports whether result, which is what a row or a page of the record says of
// what became of a call, or the code the whole of either gives, is that of a refusal for
// want of a grant: for a screen, which holds the words and not the entry, to offer the key
// that issues one.
func SaysMissing(result string) bool { return agentcall.SaysWantedGrant(result) }

// Missing is call seq of the agent record as the grants it was missing, or why there is
// none to issue. record narrows it to one of the records the call named, "" for all.
//
// Of a call refused for how its record is written, Asked comes beside the refusal, with
// the record where there is one to repeat: what a person may go on from by hand, and
// nothing that is issued. It is empty beside every other refusal.
//
// The entry is read once, with the verdict on the record it was read from
// (agentlog.VerifiedCall), and everything that is issued comes from that reading.
func Missing(sf plugin.Surface, catalog func() []plugin.Capability, artifact func(string) (string, bool), refused RefusedBy,
	seq int64, record string) (Missed, *view.Error) {
	e, found, rep, err := agentlog.VerifiedCall(seq)
	if err != nil {
		return Missed{}, view.Errorf("grant.from.unreadable", "the record of agent calls could not be read, so no grant is issued from it: %v", err).
			WithInput("from")
	}
	if !found {
		later, _ := agentlog.ReadAfter(seq, 1)
		verr := agentcall.None(seq, len(later) > 0, sf, "from")
		// A server started with another data directory keeps a record of its own, and
		// its numbers begin at 1 as these did.
		elsewhere := "the numbers are those of " + agentlog.Path()
		if verr.Hint != "" {
			elsewhere = verr.Hint + "; " + elsewhere
		}
		return Missed{}, verr.WithHint(elsewhere)
	}
	if rep.Broken != 0 {
		// What the entry says is not repeated, nor is a command built from it: whatever
		// could write to the record could have written this for somebody to run.
		return Missed{}, view.Errorf("grant.from.unverified",
			"the agent record does not verify, so no grant is issued from what it says: it is broken at entry %d, %s", rep.Broken, rep.Why).
			WithHint(sf.CapabilityWith("agent.log", "detail") + " says where; a grant can still be typed whole, from what you know the agent needs").
			WithInput("from")
	}
	return registryView{catalog, artifact, refused}.missed(sf, e, record)
}

// missed is Missing for an entry that is already read.
func (r registryView) missed(sf plugin.Surface, e agentlog.Entry, record string) (Missed, *view.Error) {
	if verr := notWanting(sf, e); verr != nil {
		return Missed{}, verr.WithInput("from")
	}
	call := Asked{Cap: e.Cap, Records: e.Records, Profile: e.Profile, Agent: e.Agent}
	if verr := notWhole(sf, e); verr != nil {
		byHand := Missed{}
		if verr.Code == maskedRecord || e.RecordsOmitted() {
			byHand.Asked = Asked{Cap: e.Cap, Profile: e.Profile, Agent: e.Agent}
		}
		return byHand, verr.WithInput("from")
	}
	if record != "" {
		if !slices.Contains(e.Records, record) {
			return Missed{}, differs(sf, e.Seq, "scope", record, textclean.CallRecords(e.Records))
		}
		call.Records = []string{record}
	}
	m := Missed{Seq: e.Seq, At: e.At, Asked: call, words: agentcall.RefusalWords(agentcall.Code(e)), seal: e.Seal}
	verr := r.assess(sf, &m, e)
	if verr != nil {
		// The person gave a number, and what is refused is what it stands for.
		blamed, byHand := *verr, Missed{}
		if verr.Code == folderRecord {
			byHand.Asked = m.Asked
		}
		return byHand, blamed.WithInput("from")
	}
	return m, nil
}

// assess holds the call to the machine as it is now: the capability, the connection,
// the grants that stand, the team's ceiling.
func (r registryView) assess(sf plugin.Surface, m *Missed, e agentlog.Entry) *view.Error {
	if verr := refusedTarget(r.refused, m.Cap); verr != nil {
		return verr
	}
	if verr := answeredTarget(sf, r.catalog, m.Cap); verr != nil {
		return verr
	}
	if verr := grantNeeded(sf, r.catalog, m.Cap, m.Profile); verr != nil {
		return verr
	}
	digest, verr := boundArtifact(sf, r.artifact, m.Cap)
	if verr != nil {
		return verr
	}
	c := r.capability(m.Cap)
	s := r.sectionFor(c)
	var conn config.Connection
	var fenced map[string]any
	if m.Profile != "" {
		var key string
		if key, conn, verr = connectionNamed(m.Cap, m.Profile); verr != nil {
			return verr
		}
		m.Pin, fenced = profiles.ConnStamp(key, conn), conn.Only
		m.leads = r.connectionWords(core.Namespace(m.Cap), key, conn) + r.besideProfile(c, conn, s)
	} else {
		m.leads = r.words(c, s)
	}
	m.section, m.led = ledTo(c, e, conn, m.Pin, s)
	named := len(m.records())
	if verr := m.leaveOutStanding(sf, c, e, digest); verr != nil {
		return verr
	}
	if slices.Contains(m.records(), "") {
		// Only a grant on every record answers such a call, which is the grant it was
		// missing and is as wide as the capability: it is issued, and never on a number
		// alone (warnings).
		m.every = c.Scope
	}
	grants, _, verr := Answer(sf, r.catalog, r.artifact, r.refused, m.Asked, Terms{}, "")
	if verr != nil {
		return verr
	}
	for _, g := range grants {
		if verr := core.CheckCeiling(g.Target, g.Scope, g.Profile); verr != nil {
			return verr
		}
	}
	ceiling, verr := core.Ceiling()
	if verr != nil {
		return verr
	}
	m.grants, m.longest = grants, ceiling.MaxTTL
	m.notes = append(m.notes, r.fromNotes(m, c, e, fenced)...)
	if named > 1 {
		m.notes = append(m.notes, "note: a grant is on a record wherever a call names it, so the same records in another order, or one of them alone, are let through too")
	}
	return nil
}

// notWanting says why e is no call a grant would have answered, or nil for one that is.
//
// Each reason is its own, since each sends the person somewhere else: a lock is lifted,
// a pace is waited out, a malformed call is the agent's to send again. A grant issued
// for any of them would stand, be listed as live, and let nothing through that was
// asked for.
func notWanting(sf plugin.Surface, e agentlog.Entry) *view.Error {
	code := agentcall.Code(e)
	says := "`" + sf.Call("agent.log", plugin.Arg{Name: "seq", Value: e.Seq, Positional: true}) + "` says what became of it"
	no := func(kind, why, hint string) *view.Error {
		return view.Errorf("grant.from."+kind, "call %d %s", e.Seq, why).WithHint(cmp.Or(hint, says))
	}
	switch {
	case e.Auth == agentlog.Operator:
		return no("operator", "was made by an operator over the operator channel, and grants are for agents", "")
	case e.Outcome == agentlog.Ran:
		return no("ran", "ran, so no grant was missing", "")
	case e.Outcome != agentlog.Refused:
		return no("ran", "was let through and failed on its own, so no grant was missing", "")
	case e.Calls > 1:
		return no("several", fmt.Sprintf("counts %d refused calls, and a grant is taken from the row of one", e.Calls),
			sf.CapabilityWith("agent.log", "refused")+" lists the calls that have a row of their own; give the number of one of them, or name the tool to allow")
	case e.Auth == agentlog.Denied || code == "core.consent.declined":
		return no("declined", "was put to you and declined, and a number is not how a no is taken back",
			"to allow it after all: `"+typed(sf, Asked{Cap: e.Cap, Profile: e.Profile, Agent: e.Agent}, recordOrNone(e), Terms{})+"`")
	case agentcall.WantedGrant(e):
		return nil
	case e.Auth != agentlog.Blocked:
		return no("refused", "got past the grants and was refused by the capability itself, so no grant was missing", "")
	case strings.HasPrefix(code, "core.lock."):
		return no("locked", "was refused by a lock, and no grant passes one", sf.CapabilityName("lock.list")+" shows what is locked, and why")
	case code == "core.grant.rate":
		return no("paced", "had a grant, which had let through all it may for a while", sf.CapabilityName("grant.list")+" shows the pace of each grant")
	case code == "core.mcp.badargs":
		return no("malformed", "gave the tool something it does not take, so it never came to asking for a grant", "")
	case code == "core.mcp.unknown":
		return no("unknown", "named a tool rta does not offer, so there is no capability to allow", "")
	case strings.HasPrefix(code, "core.mcp.path."):
		return no("refused", "named a path outside the folders its server reaches, and no grant widens them", "")
	}
	return no("refused", "was not refused for want of a grant: "+cmp.Or(agentcall.RefusalWords(code), "the record does not say why"), "")
}

// maskedRecord is the refusal of a record the log keeps with a credential masked.
const maskedRecord = "grant.from.masked"

// notWhole says why what e names cannot be handed on as it stands in the record, or nil
// where the entry holds the names the call gave.
//
// **The record is written to be read, and a name in it is not always the name.** A
// credential in a URL is masked before it is written, and what is too long for a line is
// cut or left out. A grant on the mask or on the part that was kept covers no call this
// agent made, and is listed as the grant it was issued for; and a call whose records
// were left out reads as one that named none, for which the grant is on every record.
func notWhole(sf plugin.Surface, e agentlog.Entry) *view.Error {
	by := Asked{Cap: e.Cap, Profile: e.Profile, Agent: e.Agent}
	asItWas := "`" + typed(sf, by, plugin.Placeholder("record"), Terms{}) + "` issues it, with the record as the call named it"
	if e.RecordsOmitted() {
		return view.Errorf("grant.from.cut", "call %d named more than the record keeps, and what it named was left out", e.Seq).WithHint(asItWas)
	}
	for _, record := range e.Records {
		if strings.Contains(record, textclean.Masked) || strings.Contains(record, view.Mask) {
			return view.Errorf(maskedRecord, "call %d named %s, which the record keeps with a credential masked: a grant on the masked name covers no call",
				e.Seq, textclean.Record(record)).WithHint(asItWas)
		}
	}
	for _, name := range []struct{ what, kept string }{{"capability", e.Cap}, {"profile", e.Profile}, {"agent", e.Agent}} {
		if strings.HasSuffix(name.kept, "…") {
			return view.Errorf("grant.from.cut", "call %d named a longer %s than the record keeps, and the end of it was cut", e.Seq, name.what).
				WithHint("`" + sf.Call("grant.allow") + "` issues it, named whole")
		}
	}
	if e.Agent == "" {
		return view.Errorf("grant.from.unnamed", "call %d came through a server started without a name, and a grant is for a named agent", e.Seq).
			WithHint("start it with a name (`rta mcp serve --as`), and grant that name what it needs")
	}
	return core.CheckAgent(e.Agent)
}

// leaveOutStanding takes out of m the records a grant covers by now, and keeps which that
// is (Missed.standing), or refuses when that is all of them.
//
// Asked as the gate asks it, of the connection and the plugin's build as they are: a
// grant on the connection before an edit, or on the build before an upgrade, covers
// nothing, and the call it was issued for is refused beside it. And of the whole call,
// whichever of its records are asked about: a grant with one use left covers the first of
// two records and not the second (core.Lacking).
func (m *Missed) leaveOutStanding(sf plugin.Surface, c plugin.Capability, e agentlog.Entry, digest string) *view.Error {
	grants, verr := core.Load()
	if verr != nil {
		return verr
	}
	grants = slices.DeleteFunc(grants, func(g core.Grant) bool { return g.Stale(m.Pin) })
	by := core.Caller{Agent: m.Agent, Profile: m.Profile, Pin: m.Pin, Digest: digest}
	missing, held := core.Lacking(c, e.Args, Asked{Records: e.Records}.records(), grants, by)
	var lacking, covered []string
	var covering []core.Grant
	for _, record := range m.records() {
		if slices.Contains(lacking, record) {
			continue
		}
		g := core.Covering(held, m.Cap, record, by)
		// An empty name beside others is no record to the gate, which says nothing of it.
		if g == nil || slices.Contains(missing, record) {
			lacking = append(lacking, record)
			continue
		}
		if said := standsFor(*g); !slices.Contains(covered, said) {
			covered, covering = append(covered, said), append(covering, *g)
		}
	}
	if len(lacking) > 0 {
		left := slices.DeleteFunc(missing, func(record string) bool { return slices.Contains(lacking, record) })
		m.Records = lacking
		for i, g := range covering {
			m.standing = append(m.standing, "note: "+covered[i])
			m.covering = append(m.covering, fmt.Sprint(describe(g), rateSuffix(g), g.Expires.Unix(), g.MaxUses-g.Uses))
		}
		if len(left) > 0 {
			m.notes = append(m.notes, "note: the call also named "+someRecords(left)+", which no grant covers, so the same call is refused until one does")
		}
		return nil
	}
	refusal := view.Errorf("grant.from.standing", "nothing to issue for call %d: %s", m.Seq, strings.Join(covered, "; "))
	if off := cmp.Or(lockedNote(m.Agent, 1), inactiveProfileNote(covering[0])); off != "" {
		// Issued and doing nothing, which another one would do too.
		return refusal.WithHint(strings.TrimPrefix(off, "note: "))
	}
	// Nor does it do anything where another build of the plugin runs, which is where the call may
	// have been refused. That this rta is the one behind is the last said, and comes first.
	if said := IssuedOn(covering...); len(said) > 0 {
		last := said[len(said)-1]
		return refusal.WithHint(last.Message + " — " + last.Hint)
	}
	now := time.Now()
	for _, g := range covering {
		if room, next, limited := g.RateRoom(now); limited && room == 0 && !next.IsZero() {
			return refusal.WithHint("it has let through all it may for now, and the next in " +
				format.Duration(next.Sub(now).Truncate(time.Second)) + "; " + sf.CapabilityName("grant.list") + " shows the pace of each grant")
		}
	}
	return refusal.WithHint("the agent has only to call again; `" + sf.Call("grant.renew", exactArgs(covering[0])...) + "` makes it last longer")
}

// standsFor is what a grant that stands says for itself beside one that is to be issued,
// with what is left of it where it is counted: a grant with one use left covers one call.
func standsFor(g core.Grant) string {
	said := fmt.Sprintf("%s may %s already, until %s", subject(g), describe(g), format.Clock(g.Expires))
	if g.MaxUses > 0 {
		said += ", for " + format.Count(g.MaxUses-g.Uses, "more use", "more uses")
	}
	return said + rateSuffix(g)
}

// someRecords is the first of records, and how many more there are.
func someRecords(records []string) string {
	shown := make([]string, len(records))
	for i, record := range records {
		shown[i] = textclean.Record(record)
	}
	return few(shown)
}

// few is the first of names, and how many more there are.
func few(names []string) string {
	const most = 3
	if len(names) > most {
		names = append(slices.Clone(names[:most]), strconv.Itoa(len(names)-most)+" more")
	}
	return format.And(names)
}

// fromNotes is what a person is told beside the grants themselves: what each would be
// told after it was issued, and what only a call has to say.
func (r registryView) fromNotes(m *Missed, c plugin.Capability, e agentlog.Entry, fenced map[string]any) []string {
	var notes []string
	if unheld := unheldNote(c, e.Args, fenced); unheld != "" {
		notes = append(notes, unheld)
		if e.ArgsOmitted() {
			notes = append(notes, "note: what the call gave was too long for the record to keep")
		}
	}
	if e.Credential != "" {
		notes = append(notes, fmt.Sprintf("note: the call came with the credential %s, and a grant is for every credential %s is called with",
			textclean.Name(e.Credential), m.Agent))
	}
	// What the host knew of the refusal and did not say to the agent: that a grant
	// covered the call and was for the connection the profile led to before.
	if e.Note != "" && agentcall.Code(e) == "core.grant.required" {
		notes = append(notes, "note: when it was refused, "+textclean.Model(e.Note))
	}
	// The agent is in the record, whose call this is, so nobody mistyped it.
	return slices.Concat(notes, r.notesOn(nil, m.grants...), issuedOnNotes(m.grants...))
}

// unheldNote says what a grant on c holds a call to and what of it may be anything, or ""
// where an agent gives c nothing beside its record.
//
// **From what c declares, and never from what this call gave.** A grant looks at the record
// and at nothing else a call is made with, and the call is the agent's: an http.post refused
// with no data would be granted under a card that said nothing of any, and the next one has
// some. What the call gave only comes first, since it is what the page this number was read
// on shows, less a value that is c's own default, which nobody chose.
//
// An input no agent gives is not said, nor one the connection holds to a list, which the
// line of the connection says.
func unheldNote(c plugin.Capability, args, fenced map[string]any) string {
	var given, others, held []string
	for _, f := range c.Inputs {
		if plugin.IsScope(c, f) {
			held = append(held, f.Name)
			continue
		}
		if _, listed := fenced[f.Config]; f.Local || listed && plugin.ProfileFillable(c, f) {
			continue
		}
		if value, in := args[f.Name]; in && (f.Default == nil || fmt.Sprint(value) != fmt.Sprint(f.Default)) {
			given = append(given, f.Name)
			continue
		}
		others = append(others, f.Name)
	}
	unheld := append(given, others...)
	if len(unheld) == 0 {
		return ""
	}
	what := "nothing a call gives"
	if len(held) > 0 {
		what = "the " + format.And(held) + " alone"
	}
	return "note: a grant holds " + what + ": " + few(unheld) + " may be anything"
}

// Shown is what a person was shown of m, for the run that issues it to be held to
// (ShownInput, holdTo): the entry by its seal, the connection and the build a grant would
// be bound to, the records it would be on, what it was warned of and every note beside it.
// How long ago the call was made is left out, which every reading says otherwise.
//
// And the longest the team's policy lets a grant stand, which is all of the time, the uses
// and the pace a grant is given that is not the person's own to say: their terms are read
// once, and the policy is a file that a pull rewrites while they read.
//
// It opens with the number, so that a run a person then gave another number is known for
// one that nothing was shown of.
func (m Missed) Shown() string {
	digest := ""
	if len(m.grants) > 0 {
		digest = m.grants[0].Digest
	}
	what, err := json.Marshal([]any{m.seal, m.Cap, m.Records, m.Profile, m.Pin, m.Agent, digest, m.leads, m.section, m.warnings(), m.covering, m.notes, m.longest})
	if err != nil {
		what = nil
	}
	sum := sha256.Sum256(what)
	return strconv.FormatInt(m.Seq, 10) + ":" + hex.EncodeToString(sum[:])
}

// Lines are what a person reads before the grants are issued, but for the terms, which
// are theirs to say: each grant whole, the call that lacked it, the connection, the
// notes.
func (m Missed) Lines() []string {
	lines := make([]string, 0, len(m.grants)+2+len(m.standing)+len(m.notes))
	for _, g := range m.grants {
		lines = append(lines, "would let "+subject(g)+" "+describe(g))
	}
	return append(lines, m.about()...)
}

// about is Lines without the grants.
func (m Missed) about() []string {
	asked := fmt.Sprintf("asked by call %d, %s, and refused: %s", m.Seq, format.Ago(m.At), m.words)
	return append([]string{asked}, m.beside()...)
}

// beside is what is said of the grants whether they are asked about or issued: the
// warnings, where the profile leads, and the notes.
func (m Missed) beside() []string { return slices.Concat(m.warned(), m.standing, m.notes) }

// warned is the warnings as they are read, and where the profile leads.
func (m Missed) warned() []string {
	var lines []string
	for _, w := range m.warnings() {
		lines = append(lines, "warning: "+w)
	}
	if m.Profile != "" && m.led == samePlace {
		lines = append(lines, m.Profile+" is "+m.leads)
	}
	return lines
}

// warnings are what a grant for the call reaches that its number does not say. With
// one of them nothing is issued until a person has read it: shown and answered, or
// agreed to ahead with --yes.
//
// **The record keeps a profile's name and not where it led.** A grant is about the
// place, so an edit between the call and the grant is consent for somewhere the call
// never asked about, under a name that reads the same. The row says that it was another
// place and not which (agentlog.Entry.Pin), so what is said is that, and where the profile
// leads now for the person to know it by. The same goes for a call that named none, of a
// capability its plugin's own section decides part of (ledTo).
func (m Missed) warnings() []string {
	var out []string
	if m.every != "" {
		out = append(out, fmt.Sprintf("the call named no %s, so a grant for it is on every %s %s reaches", m.every, m.every, m.Cap))
	}
	now := m.leads + " (a server that is open goes by what it read when it started)"
	if m.Profile != "" {
		now = m.Profile + " is " + m.leads + " now"
	}
	switch {
	case m.led == anotherPlace && m.Profile != "":
		out = append(out, m.Profile+" leads somewhere else than when the call was made: "+now)
	case m.led == anotherPlace:
		out = append(out, "the configuration gives the call something else than when it was made: "+now)
	case m.led == unrecorded && m.Profile != "":
		out = append(out, "the record does not hold where "+m.Profile+" led when the call was made: "+now)
	case m.led == unrecorded:
		out = append(out, "the record does not hold what the configuration said of the call when it was made: "+now)
	}
	return out
}

// recordOrNone is the one record e names, for a command that is to name it, or a
// placeholder where there are several or none.
func recordOrNone(e agentlog.Entry) any {
	if len(e.Records) == 1 && !strings.Contains(e.Records[0], textclean.Masked) {
		return e.Records[0]
	}
	if len(e.Records) == 0 && !e.RecordsOmitted() {
		return ""
	}
	return plugin.Placeholder("record")
}

// differs refuses an input given beside the number that says something else than the
// call does.
func differs(sf plugin.Surface, seq int64, input, given, named string) *view.Error {
	if named == "" {
		named = "none"
	}
	box := sf.InputName(input)
	if input == "target" || input == "scope" {
		box = sf.ArgumentName(input)
	}
	return view.Errorf("grant.from.differs", "%s is %s, and call %d names %s", box, textclean.Record(given), seq, named).
		WithHint("leave it out to grant what the call asked for, or leave " + sf.InputName("from") + " out to grant what you name").
		WithInput(input)
}

// runAllowFrom is runApprove for a grant named by the call that lacked it.
func runAllowFrom(ctx context.Context, req plugin.Request, reg registryView, seq int64) (view.View, error) {
	sf := req.Surface()
	if server := req.String("server"); server != "" {
		return nil, view.Errorf("grant.from.server", "%s reads the record of this machine, and the calls %s refused are in its own",
			sf.InputName("from"), server).
			WithHint("name what to allow there: `" + sf.Call("grant.allow",
				plugin.Arg{Name: "target", Value: plugin.Placeholder("capability"), Positional: true},
				plugin.Arg{Name: "agent", Value: plugin.Placeholder("name")}, plugin.Arg{Name: "server", Value: server}) + "`").
			WithInput("from")
	}
	m, verr := Missing(sf, reg.catalog, reg.artifact, reg.refused, seq, req.String("scope"))
	if verr != nil {
		return nil, verr
	}
	for _, name := range []struct{ input, named string }{{"target", m.Cap}, {"profile", m.Profile}, {"agent", m.Agent}} {
		if given := req.String(name.input); given != "" && given != name.named {
			return nil, differs(sf, seq, name.input, given, name.named)
		}
	}
	shown := req.String(ShownInput)
	if of, _, _ := strings.Cut(shown, ":"); of != strconv.FormatInt(seq, 10) {
		shown = ""
	}
	if verr := m.holdTo(shown); verr != nil {
		return nil, verr
	}
	// A form shows no question before it runs, so a number typed in one stands for
	// something nobody has read. The key on the call opens a form that shows it.
	if sf == plugin.SurfaceTUI && shown == "" && !req.DryRun {
		return nil, view.Errorf("grant.from.unseen", "what call %d asked for has not been shown, so no grant is issued for it", seq).
			WithHint("open the call in " + sf.CapabilityName("agent.log") + " and allow it from there").WithInput("from")
	}
	terms := m.terms(req)
	grants, capped, verr := Answer(sf, reg.catalog, reg.artifact, reg.refused, m.Asked, terms,
		core.Origin(sf, term.IsTerminal(int(stdio.Real().Fd()))))
	if verr != nil {
		return nil, verr
	}
	if verr := guard.RefuseArgv(req); verr != nil {
		return nil, verr
	}
	card := make([]string, 0, len(grants)+1)
	for _, g := range grants {
		card = append(append(card, wouldLet(g, lasts(g))), WouldReplace(g)...)
	}
	if capped != "" {
		card = append(card, capped)
	}
	about := m.about()
	if goesOn := reg.goOn("", grants...); goesOn.said != "" {
		about = append(about, goesOn.said)
	}
	if req.DryRun {
		if guard.Enabled() {
			card = append(card, "the guard will ask for its passphrase")
		}
		return view.Text{Body: strings.Join(append(card, about...), "\n")}, nil
	}
	// Every one is asked about, and not the wide ones alone as when a grant is typed:
	// what was typed is a number, and these lines are the first the person sees of what
	// it stands for. Under a guard that is another machine's the grant is refused below
	// whatever the answer, as it is in runApprove.
	//
	// **And nothing is issued that nobody was shown.** Where there is no terminal to ask
	// on, or the answer is on its way to a program, the number alone is not a yes to what
	// it stands for: somebody else wrote that, and a script holds the number it was given.
	switch {
	case req.Yes || shown != "" || guard.Enabled() && guard.Remote():
	case req.CanConfirm():
		question := strings.Join(append(card, about...), "\n") + "\n\n" + issueQuestion(m.Agent, len(grants))
		// How much there is to read is the agent's to choose, who named the records, and
		// the answer is typed under the last of it.
		if !req.ConfirmFits(question) {
			return nil, view.Errorf("grant.from.long", "no grant was issued — what call %d asked for does not fit in this window, and the lines that scroll off its top would be allowed unread", seq).
				WithHint("run it again with --dry-run to print all of it, and with --yes to issue it once you have read it; a window tall enough for it asks").WithInput("from")
		}
		if !req.Confirm(question) {
			return nil, &view.Error{Code: "core.confirm.required", Message: "not confirmed — no grant was issued",
				Hint: "`" + sf.Call("agent.log", plugin.Arg{Name: "seq", Value: seq, Positional: true}) + "` shows the call"}
		}
	default:
		why := append([]string{fmt.Sprintf("there is nobody to show what call %d asked for", seq)}, m.warnings()...)
		return nil, view.Errorf("core.confirm.required", "no grant was issued — %s", strings.Join(why, "; ")).
			WithHint("--dry-run prints all that it lets through; pass --yes if that is what you mean to allow").WithInput("from")
	}
	// With --yes, or in a script, it stands for what was read when it was given.
	shown = cmp.Or(shown, m.Shown())
	guarded := guard.Enabled()
	var signer guard.Signer
	if guarded {
		var verr *view.Error
		if signer, verr = unlockPrompted(req); verr != nil {
			return nil, verr
		}
	}
	// A question is open for as long as the person takes, and what stands behind it is not:
	// a profile is edited in another terminal, the team's policy is pulled, and a grant that
	// covered half of the call runs out. What they said yes to is what they were shown.
	again, verr := Missing(sf, reg.catalog, reg.artifact, reg.refused, seq, req.String("scope"))
	if verr != nil {
		return nil, verr
	}
	if verr := again.holdTo(shown); verr != nil {
		return nil, verr
	}
	now := time.Now()
	for i := range grants {
		grants[i] = grants[i].StartingAt(now)
		if guarded {
			core.SignWith(signer, &grants[i])
		}
	}
	return m.issue(ctx, sf, grants, capped, terms.TTL, reg.goOn("", grants...))
}

// terms is what req says of the grants for m.
func (m Missed) terms(req plugin.Request) Terms {
	return Terms{TTL: req.String("ttl"), Rate: req.String("rate"), MaxUses: req.Int("max-uses"),
		Note: cmp.Or(req.String("note"), fmt.Sprintf("for call %d of the agent record", m.Seq))}
}

// holdTo refuses m where it is not what was shown (Missed.Shown), "" being nothing.
func (m Missed) holdTo(shown string) *view.Error {
	if shown == "" || shown == m.Shown() {
		return nil
	}
	return view.Errorf("grant.from.changed", "call %d, or what a grant for it would allow, reads differently now than when it was shown — no grant was issued", m.Seq).
		WithHint("look at it again before you allow it").WithInput("from")
}

// issueQuestion is what a yes does: how many grants, which the lines over it may be more
// of than anybody counts, and to whom.
func issueQuestion(agent string, n int) string {
	if n == 1 {
		return "Issue this grant to " + agent + "?"
	}
	return fmt.Sprintf("Issue these %d grants to %s?", n, agent)
}

// lasts is how long g stands, under the ceiling that cut it: its Window is the time
// that was asked for.
func lasts(g core.Grant) time.Duration { return g.Expires.Sub(g.Issued) }

// issue stores the grants, one at a time as every command that issues several does, and
// answers with their receipt, goesOn being what waits for them (GoingOn.After). Should
// one fail after another stood, the refusal names those that stand and the calls that take
// them back, and says which of the calls that waited they let on.
func (m Missed) issue(ctx context.Context, sf plugin.Surface, grants []core.Grant, capped, asked string, goesOn GoingOn) (view.View, error) {
	var lines, back, replaced []string
	for i, g := range grants {
		old, verr := issueGrant(nil, g)
		if verr != nil {
			if len(lines) == 0 {
				return nil, verr
			}
			return nil, view.Errorf("grant.from.partial", "not every grant was issued: %s; these stand: %s%s", verr.Message, strings.Join(lines, "; "), goesOn.ofIssued(ctx, grants[:i])).
				WithHint(format.And(back) + " " + format.Plural(len(back), "takes it back", "take them back"))
		}
		lines = append(lines, nowMay(g, lasts(g)))
		back = append(back, "`"+TakeBack(sf, g)+"`")
		if old != nil {
			replaced = append(replaced, Replaces(*old))
		}
	}
	goesOn, warnings := goesOn.After(ctx)
	// The screen showed the rest before the key was pressed, and its bar holds a line.
	if sf == plugin.SurfaceTUI {
		for _, n := range replaced {
			warnings = append(warnings, view.Error{Code: "grant.note", Message: n, Advisory: true})
		}
		return view.Text{Body: barReceipt(lines, grants, capped != "", asked, goesOn), Warnings: warnings}, nil
	}
	lines = append(lines, replaced...)
	if goesOn.said != "" {
		lines = append(lines, goesOn.said)
	}
	if capped != "" {
		lines = append(lines, capped)
	}
	lines = append(append(lines, m.beside()...), fmt.Sprintf("call %d was refused and stays so: %s has to ask again", m.Seq, m.Agent))
	return view.Text{Body: strings.Join(lines, "\n"), Warnings: warnings}, nil
}

// barHolds is how long a receipt the TUI's footer shows as it is; a longer one is
// "grant.allow done" there, which says neither to whom nor until when.
const barHolds = 120

// barReceipt is lines as one for the footer, or how many grants stand, for whom and until
// when, where the records in them are too long for it. That a window was cut is said here
// alone: the form was filled before anybody could say so. goesOn is what waited for them.
func barReceipt(lines []string, grants []core.Grant, capped bool, asked string, goesOn GoingOn) string {
	cut := ""
	if capped {
		cut = ", capped from the " + asked + " you asked for"
	}
	cut += goesOn.InBar()
	if said := strings.Join(lines, "; ") + cut; len(said) <= barHolds {
		return said
	}
	g := grants[0]
	return fmt.Sprintf("%s issued to %s for %s (until %s)%s", format.CountOf(len(grants), "grant"), g.Agent,
		format.Duration(lasts(g)), format.Clock(g.Expires), cut)
}

// mostOffered is how many refused calls a completion lists, and mostLooked how many of
// the newest calls it looks among: a shell waits for the answer.
const (
	mostOffered = 20
	mostLooked  = 500
)

// suggestRefused completes a call's number from the refusals a grant would answer now,
// the newest first, each with what it asked and how long ago, and the same thing asked
// twice once. An agent or a capability given beside it narrows the list to its calls.
//
// Asked the questions the run asks, all but whether the record verifies, which reads
// the whole of it and which the run asks before it believes a word of the entry.
func (r registryView) suggestRefused(_ context.Context, req plugin.Request) []string {
	entries, err := agentlog.Read(mostLooked)
	if err != nil {
		return nil
	}
	target, agent := req.String("target"), req.String("agent")
	seen := map[string]bool{}
	var out []string
	for _, e := range slices.Backward(entries) {
		if !agentcall.WantedGrant(e) || target != "" && target != e.Cap || agent != "" && agent != e.Agent {
			continue
		}
		same := strings.Join(append([]string{e.Cap, e.Profile, e.Agent}, e.Records...), "\x00")
		if seen[same] {
			continue
		}
		seen[same] = true
		m, verr := r.missed(req.Surface(), e, "")
		if verr != nil {
			continue
		}
		// The records last: a shell cuts the line at its window, and they are as long as
		// the agent made them.
		said := m.Agent + " " + m.Cap
		if m.Profile != "" {
			said += " via profile " + m.Profile
		}
		said += ", " + format.Ago(e.At)
		if m.every != "" {
			said += ": any " + m.every
		} else if named := textclean.CallRecords(m.Records); named != "" {
			said += ": " + named
		}
		if out = append(out, strconv.FormatInt(e.Seq, 10)+"\t"+said); len(out) == mostOffered {
			break
		}
	}
	return out
}
