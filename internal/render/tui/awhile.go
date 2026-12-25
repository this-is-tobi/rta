package tui

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A: approving a call and keeping it allowed.
//
// The key says "approve for a while", and its form was the one of the capability, which asks
// for nothing: with both boxes left empty it approved the call once and said so to nobody,
// while the person who had pressed the capital and not the small letter went on believing that
// the next one would not ask. So the form is A's own. It opens on the time a grant lasts where
// nobody says, it takes a role in place of that time, and it does not go out with neither.
// Once is what `a` does.

// approveAWhile is the word of A.
const approveAWhile = "approve for a while"

// ttlInput and roleInput are the two inputs of agent.approve that make it last.
const (
	ttlInput  = "ttl"
	roleInput = "role"
)

// awhileTTL is the time the form of A opens on: what grant.allow gives where nobody says.
var awhileTTL = plugin.FormatDuration(grant.DefaultTTL)

// approvesAWhile is whether a is the key that A is the capital of.
func (a capAction) approvesAWhile() bool { return a.cap.ID == approveCapability && a.key == "a" }

// forAWhile is a as A runs it.
func (a capAction) forAWhile() capAction {
	a.form, a.awhile, a.bare = true, true, false
	a.as, a.label = "A", approveAWhile
	return a
}

// awhileInputs is the inputs of agent.approve as the form of A asks for them: one of the two
// boxes that make it last, where the declaration speaks of what to add to a yes. On a copy, for
// environmentNotes' reason.
func awhileInputs(inputs []plugin.Field) []plugin.Field {
	out := slices.Clone(inputs)
	for i, f := range out {
		switch f.Name {
		case ttlInput:
			out[i].Help = "approve it and keep allowing it for this long, such as 15m or 2h"
		case roleInput:
			out[i].Help = "or approve it and issue this whole role to the agent, each line for as long as the role says"
		}
	}
	return out
}

// signedInputs is the inputs of an answer to a call that waits on another server: without the
// two of agent.approve, which that answer is refused for, since what lasts there is a grant
// signed on its own. And with the passphrase whether this machine has a guard or not, because there it opens
// the operator key: the box went with the guard, and the form had none for the one thing that
// the answer needs.
func signedInputs(inputs []plugin.Field) []plugin.Field {
	out := slices.DeleteFunc(slices.Clone(inputs), func(f plugin.Field) bool { return f.Name == ttlInput || f.Name == roleInput })
	for i, f := range out {
		if f.Name == guard.PassphraseField.Name {
			out[i].Help = "the passphrase of your operator key, which signs the answer"
		}
	}
	return out
}

// roleOrTime takes the time that the form of A opened on out of its box while a role is given, and
// puts it back once there is none.
//
// A role comes with times of its own, and nobody has to empty a box they never filled. The time
// was left out of what is sent, and stood on the screen beside a role that lasts for longer. One
// that somebody typed stays, the same time among them: it is a second answer, which the
// capability refuses.
func (cf *capForm) roleOrTime() {
	if cf == nil || !cf.awhile || cf.syncs[ttlInput] == nil || cf.syncs[roleInput] == nil {
		return
	}
	role := strings.TrimSpace(cf.syncs[roleInput].Get())
	switch {
	case role != "" && cf.showsDefault(ttlInput):
		cf.gaveWay = true
		cf.fill(ttlInput, "")
	case role == "" && cf.gaveWay:
		cf.gaveWay = false
		if cf.syncs[ttlInput].Get() == "" {
			cf.fill(ttlInput, awhileTTL)
			// The default it was, for the first character typed to replace (showsDefault).
			cf.opened[ttlInput], cf.engaged[ttlInput] = awhileTTL, false
		}
	}
}

// lastsAWhile is what a form sends of what was answered on it, and for A's, which goes out for a
// while or as a role, why it does not go out with neither.
func (cf *capForm) lastsAWhile(answers map[string]any) (map[string]any, *view.Error) {
	if !cf.awhile {
		return answers, nil
	}
	given := func(name string) string {
		text, _ := answers[name].(string)
		return strings.TrimSpace(text)
	}
	if given(ttlInput) == "" && given(roleInput) == "" {
		return answers, view.Errorf("agent.approve.awhile", "say for how long, or as which role").
			WithHint("a on the queue approves this call once").WithInput(ttlInput)
	}
	return answers, nil
}

// givesAccess is whether the receipt of c says what an agent may do from now on. It is never
// cut: until when is at the end of it.
func givesAccess(c plugin.Capability) bool {
	return c.ID == approveCapability || c.ID == allowCapability
}
