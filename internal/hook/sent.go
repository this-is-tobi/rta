package hook

// This file judges a call on the whole of what its CLI sent, once, when the
// event arrives.
//
// **The record keeps a line of a call, and a line is not what ran.** A
// command is kept masked and cut, one line of it alone, for a person to
// recognise it by. A rule that judged that line took a script for its
// `set -e`, and an agent that put a line before its send was never asked
// about it. So the hook, the one place the whole call passes through, says
// what the call touched while it holds it, and writes that down beside the
// line: a few words from a closed list (activity.Touched…), and nothing of
// the text they were read from. Every later reader — the session's page, the
// state rebuilt from the record, the rule before the next call — reads the
// words (JudgeCall), so none can tell another story than the rule did.

import (
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/textclean"
)

const (
	// patchFilesRead is how many files of a patch are judged, and
	// toolNameRead how much of an MCP tool's name is: more than either holds
	// for real.
	patchFilesRead = 1024
	toolNameRead   = 4 << 10
)

// Sent is a call as its CLI sent it, whole: what is judged, and never
// written down. It is empty for a call no rule judges, a search or a
// subagent's.
type Sent struct {
	kind string
	// text is a shell call's command, or an MCP call's tool as server/tool.
	text string
	// files are the files a read or an edit names, as the CLI named them.
	files []string
	// short says the CLI sent more than is here: a payload too large to read
	// whole, a patch of more files than are read.
	short bool
}

// sentOf is a call of kind to subject, the command, the file or the tool it
// names.
func sentOf(kind, subject string) Sent {
	switch kind {
	case activity.KindShell, activity.KindMCP, activity.KindWeb:
		return Sent{kind: kind, text: subject}
	case activity.KindRead, activity.KindEdit:
		return Sent{kind: kind, files: []string{subject}}
	}
	return Sent{}
}

// judgement is what a call was found to do: what it reached for, what it
// destroys (destructiveOf), and the simple commands of a shell call, which the
// rules on a command's words read. partial says the call was not read to its end,
// or runs a script that is not in it: what was not found may be in the rest.
type judgement struct {
	judged   bool
	reach    Reach
	destroys []string
	commands []shellCommand
	partial  bool
}

// judge is what the call s, made in p, does. A call to rta's own server is
// not judged: rta's record says what it did (JudgeCall).
func (s Sent) judge(p Place) judgement { return s.judging(p, func(judgement) {}) }

// judging is judge, which hands found what it has before it goes on to what costs
// most: to look for a credential in a command that nothing else says touches one.
func (s Sent) judging(p Place, found func(judgement)) judgement {
	j := judgement{judged: true, partial: s.short}
	switch s.kind {
	case activity.KindShell:
		r, reached, erased := readShell(s.text), p.bounded(), p.bounded()
		j.commands, j.reach, j.destroys = r.commands, reached.commandsReach(r.commands), erased.destructiveOf(r.commands)
		j.partial = j.partial || r.partial || reached.paths.short || erased.paths.short
		if j.reach&Secret == 0 {
			found(j)
			written, all := credentialIn(r.commands)
			if written {
				j.reach |= Secret
			}
			j.partial = j.partial || !all
		}
	case activity.KindRead:
		j.reach = p.readReach(s.files)
	case activity.KindEdit:
		j.reach = p.editReach(s.files)
	case activity.KindMCP:
		if CallsRTA(s.kind, s.text) {
			return judgement{}
		}
		j.partial = j.partial || len(s.text) > toolNameRead
		j.reach = Untrusted | mcpReach(s.text[:min(len(s.text), toolNameRead)])
	case activity.KindWeb:
		// Input from outside, whatever its address: nothing of it is left to
		// read.
		return judgement{judged: true, reach: Untrusted}
	default:
		return judgement{}
	}
	return j
}

// judges is something that judges a call, and hands found as much as it has of the
// judgement each time that is more.
type judges func(found func(judgement)) judgement

// judgeIn is what judge answers when it does in the time given, and otherwise
// that the call was read in part, which is true of one nobody finished reading,
// with what it had found by then.
//
// **The record does not wait on the judgement.** What a call costs to judge is
// bounded (shellBytes, shellMade, pathBytes), on a machine with nothing else to
// do; on one that swaps, or where the reader itself failed, a call that took the
// whole of the hook's time to judge would be one that left no trace that it was
// made.
func judgeIn(within time.Duration, judge judges) judgement {
	if within <= 0 {
		return judgement{judged: true, partial: true}
	}
	timer := time.NewTimer(within)
	defer timer.Stop()
	return judgeUntil(timer.C, judge)
}

func judgeUntil(over <-chan time.Time, judge judges) judgement {
	var so atomic.Pointer[judgement]
	unread := func() judgement {
		j := judgement{judged: true}
		if found := so.Load(); found != nil {
			j = *found
		}
		j.partial = true
		return j
	}
	done := make(chan judgement, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- unread()
			}
		}()
		done <- judge(func(j judgement) { so.Store(&j) })
	}()
	select {
	case j := <-done:
		return j
	case <-over:
		return unread()
	}
}

// touchedWords are the words a reach is written down as, in the order the
// record keeps them.
var touchedWords = [...]struct {
	leg  Reach
	word string
}{{Untrusted, activity.TouchedUntrusted}, {Secret, activity.TouchedSecret}, {Outbound, activity.TouchedOutbound}}

// touched is j as the record keeps it (activity.Event.Touched), and "" for a
// call that is not judged.
func (j judgement) touched() string {
	if !j.judged {
		return ""
	}
	var words []string
	for _, t := range touchedWords {
		if j.reach&t.leg != 0 {
			words = append(words, t.word)
		}
	}
	if len(j.destroys) > 0 {
		words = append(words, activity.TouchedDestructive)
	}
	// Nothing is only said of a call that was read whole.
	switch {
	case j.partial:
		words = append(words, activity.TouchedInPart)
	case len(words) == 0:
		words = append(words, activity.TouchedNothing)
	}
	return strings.Join(words, " ")
}

// reachIn is the reach an event's words name, and false for an event that has
// none: one recorded before the hooks wrote them, or of a call no rule judges.
// A word from a later rta is passed over.
func reachIn(touched string) (Reach, bool) {
	words := strings.Fields(touched)
	var r Reach
	for _, t := range touchedWords {
		if slices.Contains(words, t.word) {
			r |= t.leg
		}
	}
	return r, len(words) > 0
}

// mark is what tells a call made in p from another, for words said once a
// session: the whole of it and not the line kept, which two scripts share as
// soon as they start alike. Of a command, or of the files of a patch, that is
// as much as is read of a command: the masking is what costs here, and it reads
// a few megabytes a second.
//
// Masked, although it is only ever kept as a digest (givenKey). The state is
// a file an agent's tools can read, and a digest of a command with the
// credential in it would tell whoever tries values against it when they have
// the right one.
func (s Sent) mark(p Place) string {
	var b strings.Builder
	b.WriteString(s.text[:min(len(s.text), shellBytes)])
	for _, f := range s.files {
		if b.Len() >= shellBytes {
			break
		}
		b.WriteString(p.named(f, p.Cwd))
		b.WriteByte('\n')
	}
	text := b.String()
	return textclean.Secrets(text[:min(len(text), shellBytes)])
}
