package view

import "slices"

// CodeNotText is the warning of an answer that shows U+FFFD in place of bytes that are not
// text, which nothing between a plugin and rta can carry (pkg/sdk/wire): what it shows
// there is not the value.
const CodeNotText = "plugin.view.text"

// WarningsOf is the warnings v carries itself: a page's own and not its
// sections', which a reader walks as it walks the sections. Every kind of
// answer carries them in one field of one name (Table.Warnings); nothing to
// show and an error carry none.
func WarningsOf(v View) []Error {
	switch t := v.(type) {
	case Text:
		return t.Warnings
	case KeyValue:
		return t.Warnings
	case Table:
		return t.Warnings
	case Tree:
		return t.Warnings
	case Chart:
		return t.Warnings
	case Sections:
		return t.Warnings
	case Image:
		return t.Warnings
	}
	return nil
}

// WithWarnings is v carrying ws in place of its own warnings, for code that
// holds an answer of a kind it does not know: a host holding what a plugin
// sent, a helper that warns about whatever it is handed. ws is copied, so the
// answer shares no slice with the caller; adding one to what v already says
// is WithWarnings(v, append(slices.Clone(WarningsOf(v)), w)).
//
// Nothing to show, given a warning, is a Text with no body, which draws as
// nothing and carries it — nothing at all could not, and the warning would be
// lost. Given none, it stays nothing. An error is returned as it is: a warning
// sits beside an answer, and an error is a call that has none.
func WithWarnings(v View, ws []Error) View {
	if len(ws) == 0 {
		ws = nil
	} else {
		ws = slices.Clone(ws)
	}
	switch t := v.(type) {
	case nil:
		if ws == nil {
			return nil
		}
		return Text{Warnings: ws}
	case Text:
		t.Warnings = ws
		return t
	case KeyValue:
		t.Warnings = ws
		return t
	case Table:
		t.Warnings = ws
		return t
	case Tree:
		t.Warnings = ws
		return t
	case Chart:
		t.Warnings = ws
		return t
	case Sections:
		t.Warnings = ws
		return t
	case Image:
		t.Warnings = ws
		return t
	}
	return v
}
