package tui

import (
	"strings"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// discloses is whether a kv capability's answer is the value itself — on
// screen, on the clipboard, as shell exports, in an editor. The store session
// (builtin/kv, session.go) never fills their unlock form: the unlock is what
// makes a reveal a deliberate act, which is the whole argument
// kvreveal_test.go makes for keeping `v` a form rather than a value, and a
// warm session must not quietly retire it. Every other kv capability answers
// a question about the store without handing its contents to whoever is at the
// keyboard, and for those the session is exactly the convenience it is meant
// to be.
//
// The declaration says which they are (plugin.Capability.Reveals), and not a
// list here: a list of ids fills in the passphrase of the one somebody adds
// next and forgets to name.
func discloses(c plugin.Capability) bool { return c.Reveals }

// asksForTheUnlock is whether c's unlock form is left alone by the store session:
// what discloses a value, and what has the passphrase for its confirmation
// although it answers none (kv.AsksEachTime).
func asksForTheUnlock(c plugin.Capability) bool { return discloses(c) || kv.AsksEachTime(c.ID) }

// withStoreSession fills the unlock pair of a kv capability from the store
// session, so fieldsAfter no longer has them to ask about.
//
// The passphrase is the real value rather than a marker, and that is safe by
// the discipline every Secret input already lives under: it reaches the run
// as a caller value the way a typed one would, recent.Record refuses Secret
// fields so it never lands in the completion file, and withoutSecrets strips
// it before a prior run's values seed the next form. identity is filled
// empty on purpose — a session exists only for a store a passphrase opened
// (store.go's remember guard), so there is no key file to name, and the box
// asking for one would be the unlock form reappearing under another label.
//
// A copy, never a write into the caller's map: base is sometimes a row's
// identity that the view keeps.
func withStoreSession(c plugin.Capability, base map[string]any) map[string]any {
	if !strings.HasPrefix(c.ID, "kv.") || asksForTheUnlock(c) {
		return base
	}
	if _, given := base["passphrase"]; given {
		return base
	}
	if !hasInput(c, "passphrase") {
		return base
	}
	pass, ok := kv.SessionPassphrase()
	if !ok {
		return base
	}
	out := make(map[string]any, len(base)+2)
	for k, v := range base {
		out[k] = v
	}
	out["passphrase"] = pass
	if hasInput(c, "identity") {
		out["identity"] = ""
	}
	return out
}

// withoutSessionUnlock drops the unlock pair from the fields a form shows
// when withStoreSession has already answered them in base. startForm shows
// every input of a capability typed into the search bar, base included, so
// the pair would otherwise be asked with the session's answer sitting
// unseen behind the boxes.
func withoutSessionUnlock(c plugin.Capability, fields []plugin.Field, base map[string]any) []plugin.Field {
	if _, ok := kv.SessionPassphrase(); !ok || !strings.HasPrefix(c.ID, "kv.") || asksForTheUnlock(c) {
		return fields
	}
	if _, filled := base["passphrase"]; !filled {
		return fields
	}
	out := make([]plugin.Field, 0, len(fields))
	for _, f := range fields {
		if f.Name == "passphrase" || f.Name == "identity" {
			continue
		}
		out = append(out, f)
	}
	return out
}

// storeOpensUnasked is whether a kv capability's passphrase box has nothing to
// ask, because the store opens from what this process already holds: a key
// file that needs no passphrase, or RTA_KV_PASSPHRASE in rta's own
// environment. That is the store the dashboard's tile says `unlocks here  yes`
// about, and the one `rta kv list` opens at a terminal without a question.
//
// kv.Unlockable answers it, and not anything the form holds, because what
// opens such a store is not in any box: the key beside the config and the
// variable are read by the run itself, exactly as the CLI's run reads them. It
// is the question asked in advance, from the files and the environment,
// without a decrypt, and an environment that names a wrong passphrase fails
// the run the way it fails the CLI's. A store that needs something typed — a
// passphrase nobody exported, a key with a passphrase of its own — answers
// no, and its read keeps the form.
//
// **A store that is not there has nothing to ask either.** Its pages asked for
// "the passphrase this store is locked with" on a machine that has none, and
// said so only after the form.
//
// Never for a disclosing capability, for withStoreSession's reason: the unlock
// form in front of a reveal is part of what makes it deliberate.
func storeOpensUnasked(c plugin.Capability, f plugin.Field) bool {
	if !strings.HasPrefix(c.ID, "kv.") || discloses(c) || f.Name != "passphrase" {
		return false
	}
	opens, _ := kv.Unlockable()
	return opens || !kv.HasStore()
}

func hasInput(c plugin.Capability, name string) bool {
	for _, f := range c.Inputs {
		if f.Name == name {
			return true
		}
	}
	return false
}

// storeBadge is the header's word on the store session, or "" when there is
// none. An open store is a fact worth a glance, so it sits beside the
// environment badge, in the warning colour rather than the environment's
// green: not a problem, but a state somebody chose and might want to know
// is still in force. Peeking at the deadline is not a use, so drawing this
// on every render does not keep the store open.
func (m Model) storeBadge() string {
	left, held := kv.SessionLeft()
	if !held {
		return ""
	}
	return theme.WarnText.Render(" ◐ store unlocked · " + format.Left(left))
}

// storeUnlocked is whether the store session is open, which is a look and not a
// use: it moves no deadline.
func storeUnlocked() bool {
	_, open := kv.SessionUntil()
	return open
}

// watchesStoreSession is whether what this tile says depends on the store
// session: the kv tile says whether the store is unlocked in this TUI, as the
// header's badge does, and the two must not disagree for as long as the tile's
// own pace keeps it from being re-run.
func (t tile) watchesStoreSession() bool { return strings.HasPrefix(t.cap.ID, "kv.") }
