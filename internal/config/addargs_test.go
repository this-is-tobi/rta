package config

import (
	"bytes"
	"os/exec"
	"slices"
	"testing"
)

// AddArgs is the way back a receipt or the TUI's footer spells: the whole
// entry, so it can be pasted, with a list-shaped input as one --with per
// element and the inputs in a stable order.
func TestAddArgsSpellsTheWholeEntry(t *testing.T) {
	cases := []struct {
		tile Tile
		want string
	}{
		{Tile{ID: "sys.overview"}, "sys.overview"},
		{Tile{ID: "kube.overview", Profile: "prod/edge"}, "kube.overview --profile prod/edge"},
		{Tile{ID: "sys.overview", Width: 6, With: map[string]any{"cores": true}}, "sys.overview --width 6 --with cores=true"},
		{Tile{ID: "cert.expiry", With: map[string]any{"port": 8443, "host": "a.example"}},
			"cert.expiry --with host=a.example --with port=8443"},
		{Tile{ID: "eol.check", With: map[string]any{"product": []any{"nodejs", "go"}}},
			"eol.check --with product=nodejs --with product=go"},
		{Tile{ID: "http.get", Ask: true, With: map[string]any{"header": "X-Team: core"}}, "http.get --ask --with 'header=X-Team: core'"},
	}
	for _, c := range cases {
		if got := c.tile.AddArgs(); got != c.want {
			t.Errorf("%+v: AddArgs() = %q, want %q", c.tile, got, c.want)
		}
	}
}

// The way back names the view the entry was written to, as one shell word, and
// none for the dashboard: block, which is where the command writes without it.
func TestAddCommandNamesTheViewItWasWrittenTo(t *testing.T) {
	tile := Tile{ID: "pg.overview", Profile: "staging", Section: "databases"}
	for view, want := range map[string]string{
		"":        "rta dashboard add pg.overview --profile staging --section databases",
		"ops":     "rta dashboard add pg.overview --profile staging --section databases --view ops",
		"Big Ops": "rta dashboard add pg.overview --profile staging --section databases --view 'Big Ops'",
	} {
		if got := tile.AddCommand(view); got != want {
			t.Errorf("AddCommand(%q) = %q, want %q", view, got, want)
		}
	}
}

// The way back is pasted into a shell, so each argument is one word of it.
// Joined as they came, a value with a space, a ';' or a '$(' made a line that
// passed a stray argument or ran a second command, and a value holding an
// escape sequence printed as nothing.
func TestAddArgsIsOneShellWordPerArgument(t *testing.T) {
	tile := Tile{ID: "debug.ansi", Profile: "prod", With: map[string]any{
		"input": "a b; $(id)", "ports": "22,80", "raw": "\x1b[31mhi",
	}}
	want := "debug.ansi --profile prod --with 'input=a b; $(id)' --with ports=22,80 --with $'raw=\\033[31mhi'"
	if got := tile.AddArgs(); got != want {
		t.Errorf("AddArgs() = %s, want %s", got, want)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash to read the line back")
	}
	out, err := exec.Command(bash, "-c", "set -- "+tile.AddArgs()+`; printf '%s\0' "$@"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, w := range bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0}) {
		got = append(got, string(w))
	}
	argv := []string{"debug.ansi", "--profile", "prod", "--with", "input=a b; $(id)",
		"--with", "ports=22,80", "--with", "raw=\x1b[31mhi"}
	if !slices.Equal(got, argv) {
		t.Errorf("read back as %q, want %q", got, argv)
	}
}
