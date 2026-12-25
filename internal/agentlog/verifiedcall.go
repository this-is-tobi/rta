package agentlog

// VerifiedCall is the call numbered seq, whether the record holds one, and the
// verdict on the whole record, reached in one walk of it.
//
// For what acts on the entry rather than shows it: `grant allow --from` issues a
// grant for the values the entry says, and an entry is worth that only out of a
// record that verifies. Read with ReadAfter and judged by Verify beside it, the entry
// acted on is not the one judged: the record can be rewritten between the two.
//
// The verdict is the record's and not the entry's. An entry before a break has a seal
// that checks out, and so has every one of a record cut short, but what did either has
// written to the file, and the numbers of what follows a gap are what the gap left.
//
// A verdict of a whole record says that nothing without the key wrote to it, and no
// more than that (see the package comment).
func VerifiedCall(seq int64) (e Entry, found bool, rep Report, err error) {
	rep, err = verify(func(each Entry) {
		if !found && each.Seq == seq {
			e, found = each, true
		}
	})
	return e, found, rep, err
}

// ArgsOmitted reports whether the call's arguments were too long for its line, which are
// then not in it. What stands in their place names none of them, and how long they are is
// the caller's to choose, so whoever says what a call was made with has to say this of one
// that is silent about it.
func (e Entry) ArgsOmitted() bool {
	_, omitted := e.Args[omittedArg]
	return omitted
}
