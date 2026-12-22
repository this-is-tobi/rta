package hook

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// Evidence is what in a recorded call shows that it touched something.
type Evidence struct {
	Leg Reach
	// Shown is the piece of the subject the record keeps that holds every part of
	// it that touched it, as it was written, with an ellipsis at an end where
	// something was left out. "" when that subject does not show it, which is a
	// call the hook judged whole and kept a line of (KeptInPart), or judged
	// against a project that has moved since.
	Shown string
}

// EvidenceOf is what shows each thing a call touched, r being what JudgeCall
// said of it, in the order Reach names them.
//
// A page that says a call reached outward owes the person the words that say
// so: the command is one of six on its line, and the rule that read it is not
// theirs to know. The same rules read the line again here, a command at a time,
// so the part shown is the part that was judged.
//
// **A piece of the line, and never a line put together again.** The words a
// command was read into have lost what tells them apart: a message with a ; in
// it reads as a second command, an escape says another host than the one it
// spells, and a substitution says nothing of what it ran. The line is an
// agent's, and so perhaps somebody else's, and a page a person opens to see
// where a session sent to must not have them read a rewording of it. So one
// piece is shown, from the first part that touched the thing to the last, with
// all that stands between them; it begins earlier where a part depends on what
// came before it, the directory a cd took it to or the value of a variable it
// names; and it says where it left something out.
func EvidenceOf(kind, subject string, r Reach, p Place) []Evidence {
	kept, count := cutCount(subject)
	parts := p.parts(kind, kept)
	var out []Evidence
	for _, leg := range []Reach{Untrusted, Secret, Outbound} {
		if r&leg == 0 {
			continue
		}
		found := Evidence{Leg: leg}
		if at, ok := around(parts, leg); ok {
			found.Shown = pieceOf(kept, at) + count
		}
		out = append(out, found)
	}
	return out
}

// around is the piece of a subject that holds every one of parts that touched
// leg, and whether any did.
func around(parts []part, leg Reach) (span, bool) {
	var at span
	found := false
	for _, t := range parts {
		switch {
		case t.touched&leg == 0:
		case !found:
			at, found = t.at, true
		default:
			at = span{min(at.from, t.at.from), max(at.to, t.at.to)}
		}
	}
	return at, found
}

// pieceOf is the part of a subject that at is, with an ellipsis for what was
// left out before it and after it. An operator, or the end of what holds it, is
// nothing left out.
func pieceOf(subject string, at span) string {
	const joins = " \t\r\n,;&|(){}!<\"'`"
	piece := subject[at.from:at.to]
	if strings.Trim(subject[:at.from], joins) != "" {
		piece = "… " + piece
	}
	if strings.Trim(subject[at.to:], joins) != "" {
		piece += " …"
	}
	return piece
}

// linesAround is the count a subject ends in, of the lines around the one it
// keeps (linesCount).
var linesAround = onFirstUse(` ?\(\+[0-9]+ (?:more lines?|lines? before(?:, [0-9]+ after)?)\)$`)

// cutCount is a subject without that count, and the count.
func cutCount(subject string) (kept, count string) {
	if at := linesAround().FindStringIndex(subject); at != nil {
		return subject[:at[0]], subject[at[0]:]
	}
	return subject, ""
}

// KeptInPart is whether the record holds only a part of a call's subject: one line
// of several, or as much of it as the record keeps.
func KeptInPart(subject string) bool {
	kept, count := cutCount(subject)
	return count != "" || strings.HasSuffix(kept, "…")
}

// part is a piece of a subject that is judged by itself, and what it touched.
type part struct {
	touched Reach
	at      span
}

// parts are the pieces a call's subject is judged by: the files of an edit, the
// simple commands of a shell line, and the whole of anything else.
func (p Place) parts(kind, subject string) []part {
	switch kind {
	case activity.KindEdit:
		files, from := strings.Split(subject, ", "), 0
		out := make([]part, 0, len(files))
		for _, f := range files {
			out = append(out, part{ReachOf(kind, f, p), span{from, from + len(f)}})
			from += len(f) + len(", ")
		}
		return out
	case activity.KindShell:
		return p.shellParts(subject)
	}
	return []part{{ReachOf(kind, subject, p), span{0, len(subject)}}}
}

// shellParts are the simple commands of a line that touched anything, each from
// where what it depends on begins.
func (p Place) shellParts(line string) []part {
	var out []part
	// went is where the piece that took the line to a directory begins, and named
	// the first that holds each name.
	//
	// **The first that names a variable, and not the last that sets it.** That one
	// may have set it in a subshell of its own, or never have run, and shown from
	// there a send names a host it did not go to.
	went, named := map[string]int{}, map[string]int{}
	// since is where the first that names a variable of the text at at begins, or
	// at's own start when nothing before it names one.
	since := func(at span) int {
		from := at.from
		for _, name := range variablesIn(line[at.from:at.to]) {
			if first, ok := named[name]; ok {
				from = min(from, first)
			}
		}
		return from
	}
	p.walk(commands(line), func(c shellCommand, dir *string) {
		before := *dir
		judged := p.judge(c, dir)
		r := judged
		if r&Secret == 0 && masked(textclean.Secrets(writtenIn([]shellCommand{c}))) {
			r |= Secret
		}
		from := since(c.at)
		if first, ok := went[before]; ok {
			// Judged where the session was, it says the same or it is there for the
			// directory the line went to.
			here := p.Cwd
			if p.judge(c, &here) != judged || *dir != before && here != *dir {
				from = min(from, first)
			}
		}
		if *dir != before {
			went[*dir] = from
		}
		for _, name := range names().FindAllString(line[c.at.from:c.at.to], -1) {
			if first, ok := named[name]; !ok || from < first {
				named[name] = from
			}
		}
		if r != 0 {
			out = append(out, part{r, span{from, c.at.to}})
		}
	})
	return out
}
