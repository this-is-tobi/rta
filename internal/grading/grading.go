// Package grading reads how well something is off the text a person reads: the word a
// status leads with, and the percentage a usage cell says.
//
// **It is the fallback, and not where a status is decided.** A producer that knows how
// its state stands declares it (view.Grade), and nothing here is asked. This is for the
// text nobody declared anything of: a plugin's `WARN soon · Oct 31`, a line that says
// "unreachable". view.GradeOf is this package's list in the terms of the contract, and
// the one door to it for a plugin.
package grading

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// The words a text is read as: the grades of the contract, spelled as view.Grade spells
// them. That package asks this one, so it is the test of that package that holds the two
// to each other.
const (
	OK      = "ok"
	Warn    = "warn"
	Fail    = "fail"
	Info    = "info"
	Running = "running"
	Plain   = "plain"
)

// Word is how well text says something is, by the word it leads with, and Plain where
// that is no word of the list.
//
// **A word that is not known is Plain, which a renderer draws with no colour at all**,
// and that failed quietly in the worst direction. `sys load` graded itself
// "overloaded"/"busy" and `eol` graded a dead release "EOL": three words this list did
// not know, so the most severe state each function could report was the one drawn
// plainest, right beside an "ok" in green. The words are the right words to show a
// person, so the list learned them rather than the callers learning to say
// "fail overloaded".
//
// A state that the list does not know is declared where it is made (view.Status), and
// is no reason to add a word here: a plugin is another program, whose words this
// package cannot see. sdktest fails a status that is neither known nor declared.
// TestEveryStatusWordTheBuiltinsUseIsColoured holds the words the built-ins write, and
// TestEveryStatusWordThePluginsUseIsColouredAsItsTroubleDeserves those a first-party
// plugin wrote before it could declare one: a NotReady node and an unhealthy container
// were the worst thing their tiles could say and the plainest thing on them.
func Word(text string) string {
	v := initStageOf(strings.ToLower(strings.TrimSpace(text)))
	switch {
	case v == "" || isName(v):
		return Plain
	case isWord(v, "ok") || strings.HasPrefix(v, "valid") ||
		isWord(v, "open") || isWord(v, "up") ||
		strings.HasPrefix(v, "active") || isWord(v, "read") || isWord(v, "ready"):
		return OK
	case strings.HasPrefix(v, "warn") || strings.HasPrefix(v, "write") ||
		strings.HasPrefix(v, "pending") || strings.HasPrefix(v, "busy") ||
		// pkg's one word for a package behind its latest. Amber, not red:
		// nothing is broken, an upgrade is available, and the table is the
		// place somebody looks to decide whether to take it.
		strings.HasPrefix(v, "outdated") ||
		// A plugin found on $PATH and not run. Amber rather than red: nothing
		// is wrong, a decision is outstanding — and rather than neutral,
		// because "installed and doing nothing" is the state a trust gate has
		// to make impossible to miss.
		strings.HasPrefix(v, "untrusted") ||
		// A part of an overview its credential cannot read (the nodes of a
		// namespaced token), said beside the parts it could: the answer is
		// partial and the page still worth reading, so amber and not red.
		strings.HasPrefix(v, "could not be read") ||
		// An overview with no reading of its backend, or of a backend that is up
		// and has not been set up: docker and qdrant already lead with the first,
		// and a Vault that was never initialised is the second.
		strings.HasPrefix(v, "unreadable") || strings.HasPrefix(v, "not initialized") ||
		// Unwell and not yet down, in the words the orchestrators and the container
		// runtime use: a node or a pod nobody can say anything of, one that is
		// being removed, a container the runtime keeps starting again, a
		// certificate with days left, a service running short of what it
		// promised. Amber, because the next thing to read is the reason, and a
		// word that is neither red nor green was drawn plain before.
		strings.HasPrefix(v, "unknown") || strings.HasPrefix(v, "terminating") ||
		strings.HasPrefix(v, "restarting") || strings.HasPrefix(v, "expiring") ||
		strings.HasPrefix(v, "degraded") ||
		// A port that let the connection time out (net.port): a firewall that drops
		// it, or a host that is not there. Neither the "closed" of a host that
		// refused, which is an answer and muted, nor a failure anybody has seen,
		// and the one state of a scan that leaves a question.
		strings.HasPrefix(v, "no answer") ||
		// rta's hooks in an AI CLI that are not what this rta wrote, that did not
		// report a CLI that ran, or whose rules are in a configuration that does
		// not read: the doctor warns of each, and the hook status drew every one
		// but "outdated" plain. Not "silent": a
		// trace says it of a hop that did not answer, where nothing is wrong.
		isWord(v, "edited") || strings.HasPrefix(v, "records elsewhere") ||
		strings.HasPrefix(v, "not reporting") || strings.HasPrefix(v, "rules not read") ||
		// A call in a session's timeline that rta asked the person about
		// before it ran: what they let through after a warning is what a
		// person reading it back comes to find. One that failed grades as a
		// failure (builtin/agent gives it that value).
		isWord(v, "asked") ||
		// A session's page that cannot say whether the three things of the rule of
		// two came together, for what its record does not show: a person has to
		// look where an ok would have let them pass.
		isWord(v, "unclear") ||
		// The agent log's result for a call the boundary did not make, and a
		// session timeline's for one rta's record refused or the person
		// declined; and the log's for a call that handed the agent a stored
		// value. On the record of what agents did those are the rows that
		// matter, and they were drawn as plainly as every call that ran.
		// Amber and not red: a refusal is the gate doing its job, and a reveal
		// was allowed, so neither is a failure, and both are what a person
		// reading the record came to find. A call that ran is no word here
		// and stays plain, which is what lets the two stand out from it.
		isWord(v, "refused") || isWord(v, "declined") || isWord(v, "revealed") ||
		// The same reveal while it waits for an answer, in the word a screen has
		// for a write that hands over a stored value: amber as "write" is.
		isWord(v, "reveal"):
		return Warn
	case strings.HasPrefix(v, "error") || strings.HasPrefix(v, "expired") ||
		strings.HasPrefix(v, "invalid") || strings.HasPrefix(v, "fail") ||
		strings.HasPrefix(v, "denied") || strings.HasPrefix(v, "unreachable") ||
		strings.HasPrefix(v, "destructive") || isWord(v, "down") ||
		strings.HasPrefix(v, "overloaded") || strings.HasPrefix(v, "eol") ||
		strings.HasPrefix(v, "critical") ||
		// A note past its due date, the one grade the note list gives that a
		// person is meant to act on today, and it was the one drawn plainest.
		strings.HasPrefix(v, "overdue") ||
		// How an overview says its backend is not there, in the one line that is
		// its headline: the docker daemon and the kube cluster answer with a
		// key/value page rather than an error, so that the page can still say
		// what the configuration knows. They were drawn plainest, on a dashboard
		// of green ones.
		strings.HasPrefix(v, "did not answer") || strings.HasPrefix(v, "was never contacted") ||
		strings.HasPrefix(v, answeredAndRefused) || strings.HasPrefix(v, answeredAndDidNotAccept) ||
		// A store that is up and answers nothing until somebody opens it: Vault's
		// seal state, the one thing its overview exists to report.
		strings.HasPrefix(v, "sealed") ||
		// What a node, a pod or a container says when it is not serving, as
		// kubectl and the runtimes spell it: not one of these begins with "fail"
		// or "error", and each was drawn plain beside an "ok" in green. Redis's
		// INFO reports a failed save as "err".
		strings.HasPrefix(v, "notready") || strings.HasPrefix(v, "crashloop") ||
		strings.HasPrefix(v, "imagepull") || strings.HasPrefix(v, "errimage") ||
		strings.HasPrefix(v, "oomkilled") || strings.HasPrefix(v, "evicted") ||
		strings.HasPrefix(v, "unhealthy") || isWord(v, "dead") || isWord(v, "err"):
		return Fail
	case strings.HasPrefix(v, "closed") || isWord(v, "info") ||
		isWord(v, "none") || strings.HasPrefix(v, "disabled") ||
		isWord(v, "done") ||
		// What a plugin declares for a thing put away or shut down on purpose, a
		// closed issue or a stopped server, whose own word for it says neither.
		isWord(v, "off") ||
		// A check of a report that could not run, whose row says info (pkg/findings).
		isWord(v, "unchecked") ||
		// A call in a session's timeline that the person cut short: neither
		// its success nor its failure, and drawn plain beside them before.
		// One that ended without its CLI saying how is neither either.
		isWord(v, "stopped") || isWord(v, "ended"):
		return Info
	case isWord(v, "running"):
		return Running
	default:
		return Plain
	}
}

// The verdicts that hold a comma of their own, which Word reads as
// phrases and Split must not cut at it.
const (
	answeredAndRefused      = "answered, and refused"
	answeredAndDidNotAccept = "answered, and did not accept"
)

var verdictPhrases = [...]string{answeredAndRefused, answeredAndDidNotAccept}

// verdictEnds are what a status line writes after its verdict word, and
// verdictEndsOpen the characters one of them begins with.
var verdictEnds = [...]string{" — ", " · ", ", ", ": ", " (", "\n"}

const verdictEndsOpen = " ,:\n"

// Split cuts a graded value into the verdict it leads with and the rest
// of what it says, at the first of verdictEnds, so that a renderer colours the
// word that grades and leaves the figures and reasons after it to be read. A
// value with none of them is all verdict. verdict+rest is s.
//
// The search begins after the blank a value opens with, which Word
// trims to find the word, and after the whole of a phrase of verdictPhrases.
//
// It reads s as far as that and no further: a cell is cut phrase by phrase with it,
// and one of a thousand phrases was read to its end for each of them.
//
// The one place the cut is decided, for every renderer.
func Split(s string) (verdict, rest string) {
	from := len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
	for _, phrase := range verdictPhrases {
		if len(s)-from >= len(phrase) && strings.EqualFold(s[from:from+len(phrase)], phrase) {
			from += len(phrase)
			break
		}
	}
	for end := from; ; end++ {
		next := strings.IndexAny(s[end:], verdictEndsOpen)
		if next < 0 {
			return s, ""
		}
		end += next
		for _, sep := range verdictEnds {
			if strings.HasPrefix(s[end:], sep) {
				return s[:end], s[end:]
			}
		}
	}
}

// initStageOf is v without the `Init:` kubectl puts in front of the word for a
// pod that is stuck in an init container — `Init:CrashLoopBackOff`,
// `Init:Error` — so the stage does not hide the state from the stems below.
// `Init:0/1`, the ordinary wait, is left a name for isName to refuse, and a
// colon followed by a space is somebody's sentence and is left as it is.
func initStageOf(v string) string {
	rest, ok := strings.CutPrefix(v, "init:")
	if !ok || rest == "" || rest[0] == ' ' {
		return v
	}
	return rest
}

// wordEnds is what ends the word a status leads with: a space, a line break, or the
// punctuation a status line puts after it.
const wordEnds = " \t\r\n,;:()—·"

// isName is whether the text leads with a name rather than a word of the
// vocabulary: a first token with a hyphen, underscore, dot or slash in it is an
// identifier — `open-webui-pg-cluster-2`, `upstream.example.com`, `down/a` — and
// the words above are stems, so reading it by its first letters graded a
// cluster called open-webui green on the page that names it. The token ends at
// a space, at a line break or at the punctuation a status line puts after its
// word, so "ERROR: connection refused" and "ok — 3 pods" still lead with their
// word.
func isName(v string) bool {
	end := strings.IndexAny(v, wordEnds)
	if end < 0 {
		end = len(v)
	}
	return strings.ContainsAny(v[:end], "-_./")
}

// isWord is whether v leads with word as a whole word, for the short stems that
// are also the first letters of names and of ordinary words: "up" is a state and
// "upstream" is not, "ok" is one and "okta" is not, "down" and "downloads".
// The longer stems (warn, fail, error, expire…) stay prefixes, because their
// inflections — warning, failed, errors — are the words the plugins emit.
func isWord(v, word string) bool {
	rest, ok := strings.CutPrefix(v, word)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	c := rest[0]
	return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_'
}

// Percent is the percentage a view.KindUsage cell says, and false for a cell that
// says none: the grade of a cell (view.Table.Grade) and a bar drawn beside the number
// (the renderer's) must agree on which cells hold one.
//
// **From the text, because that is all a view carries.** Views hold
// pre-formatted strings by contract, so a percentage arrives as "88%" or
// "94.2%" depending on which producer wrote it, and neither the number nor
// the capacity behind it survives the crossing. Parsing it back is the only
// thing a renderer can do, and getting it wrong in the quiet direction is the
// safe one: anything that does not read as a number is no percentage, which is no
// colour rather than a wrong one. That is what an unmeasurable cell — a pod
// with no memory limit, a node whose kubelet did not answer — already looks
// like, and it is written as "" or "—" rather than as a number.
func Percent(cell string) (float64, bool) {
	v := strings.TrimSuffix(strings.TrimSpace(cell), "%")
	pct, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	// NaN is a number as far as ParseFloat is concerned — it reads "NaN",
	// "Inf" and "Infinity" case-insensitively and returns a nil error — and
	// every comparison against NaN is false, so it would fall past both bands
	// to the comfortable one and paint "could not measure this" green. That is
	// the precise opposite of what a grade promises, and it is the one
	// wrong answer that matters: a cell rta cannot read must never claim there
	// is room, in a colour or in a bar. Reachable from any plugin that declares
	// KindUsage, since the cell is whatever text it wrote.
	if err != nil || math.IsNaN(pct) || math.IsInf(pct, 0) {
		return 0, false
	}
	return pct, true
}

// Lead is the word a status leads with, in lower case, and "" where it leads with
// anything that is not one: "—", "1/1", a name such as upstream.example.com. What a
// producer that declared no grade is asked for one of, by its test (sdktest).
//
// It ends where Word ends it, and the whole of it has to be a word: cut at the first
// character that is not a letter, n/a would be "n".
func Lead(text string) string {
	v := initStageOf(strings.ToLower(strings.TrimSpace(text)))
	if i := strings.IndexAny(v, wordEnds); i >= 0 {
		v = v[:i]
	}
	if v == "" || strings.ContainsFunc(v, func(r rune) bool { return r < 'a' || r > 'z' }) {
		return ""
	}
	return v
}
