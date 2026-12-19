package plugin

import "testing"

// A name a stranger chooses is shown, not cleaned: the renderer strips an
// escape sequence from a cell, which turned `esc` ESC `[31mred` into `escred`,
// another and ordinary name. ListedName is what a plugin that lists keys or
// files hands its rows, and it agrees with the built-in listings by being the
// same rule.
func TestListedNameShowsAnOddNameAndLeavesAnOrdinaryOne(t *testing.T) {
	for name, want := range map[string]string{
		"reports/Annual Report.pdf": "reports/Annual Report.pdf",
		"esc\x1b[31mred":            `"esc\u001b[31mred"`,
		"line\nbreak":               `"line\nbreak"`,
		"bad\xffbyte":               `"bad\xffbyte"`,
		" leading":                  `" leading"`,
		"":                          `""`,
	} {
		if got := ListedName(name); got != want {
			t.Errorf("ListedName(%q) = %s, want %s", name, got, want)
		}
	}
}

// ReadListedName is ListedName read back, so a plugin answering a call that
// names something by its drawing can hand over the call on the name: an odd
// name comes back from its quoted cell, an ordinary one from itself, and a
// cell ListedName draws for no name — quotation marks around a name that
// reads as itself — reads as none.
func TestReadListedNameReadsAListedNameBack(t *testing.T) {
	for _, name := range []string{
		"reports/Annual Report.pdf", "esc\x1b[31mred", "line\nbreak", "bad\xffbyte", " leading", "",
		`"opens with a quote`, "zw" + string(rune(0x200b)), "tag" + string(rune(0xe0041)),
	} {
		cell := ListedName(name)
		if back, ok := ReadListedName(cell); !ok || back != name {
			t.Errorf("ReadListedName(%s) = %q, %v, want %q back", cell, back, ok, name)
		}
	}
	for _, cell := range []string{`"plain"`, `"a b"`} {
		if back, ok := ReadListedName(cell); ok {
			t.Errorf("ReadListedName(%s) = %q, a cell no list draws for a name", cell, back)
		}
	}
}
