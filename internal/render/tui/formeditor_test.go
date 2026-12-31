package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/this-is-tobi/rta/internal/editor"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

var editKey = tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}

// atTheEditor stands in for the person at their editor: it is given what the file holds, and
// what it answers is left in it. where is the file it was given last.
func atTheEditor(t *testing.T, edit func(text string) (string, error)) (where *string) {
	t.Helper()
	was := editor.Start
	t.Cleanup(func() { editor.Start = was })
	where = new(string)
	editor.Start = func(_ []string, path string) error {
		*where = path
		held, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		left, err := edit(string(held))
		if err != nil {
			return err
		}
		return os.WriteFile(path, []byte(left), 0o600)
	}
	return where
}

// edited is m after the editor was opened on the named text and left.
func edited(t *testing.T, m Model, name string) Model {
	t.Helper()
	m.form.focusField(name)
	edit := &textEdit{box: m.form.widgetOf(t, name).(textBox)}
	return pump(t, m, edit.ended(edit.Run()))
}

func (cf *capForm) widgetOf(t *testing.T, name string) any {
	t.Helper()
	for i, f := range cf.fields {
		if f.Name == name {
			return cf.widgets[i]
		}
	}
	t.Fatalf("the form has no box %q", name)
	return nil
}

func TestTheEditorIsGivenTheTextAndGivesItBack(t *testing.T) {
	var got string
	where := atTheEditor(t, func(text string) (string, error) {
		got = text
		return text + "\tgo vet\n", nil
	})
	const body = "all:\n\tgo build\n"
	tm := newTestModel(t, inBody(t, textForm(t, body)), teatest.WithInitialTermSize(100, 30))
	tm.Send(editKey)
	waitFor(t, tm, "go vet")
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	m := tm.FinalModel(t).(Model)
	if got != body {
		t.Errorf("the editor was given %q, want %q", got, body)
	}
	if got, want := *m.form.bindings["body"], body+"\tgo vet\n"; got != want {
		t.Errorf("the box holds %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Dir(*where)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s is still there: %v", filepath.Dir(*where), err)
	}
}

// A text can be a secret, so it is written where nobody else on the machine can read it.
func TestTheFileOfTheEditorIsReadByNobodyElse(t *testing.T) {
	var where *string
	where = atTheEditor(t, func(text string) (string, error) {
		for path, want := range map[string]os.FileMode{*where: 0o600, filepath.Dir(*where): 0o700} {
			if at, err := os.Stat(path); err != nil || at.Mode().Perm() != want {
				t.Errorf("%s: %v, %v, want %v", path, at.Mode().Perm(), err, want)
			}
		}
		return text, nil
	})
	edited(t, textForm(t, "x"), "body")
}

func TestWhatTheEditorLeavesIsWhatTheBoxHolds(t *testing.T) {
	long := strings.Repeat("\tx\n", areaLines+2) + "end"
	for name, tc := range map[string]struct {
		body, left, want string
	}{
		"a tab made spaces":             {"a\tb", "a    b", "a    b"},
		"spaces made a tab":             {"a    b", "a\tb", "a\tb"},
		"the line end an editor adds":   {"a", "ab\n", "ab"},
		"the line end the text had":     {"a\n", "ab\n", "ab\n"},
		"line ends of another system":   {"a", "a\r\nb\r\n", "a\nb"},
		"nothing":                       {"a", "", ""},
		"more lines than the box holds": {"a", long, long},
	} {
		t.Run(name, func(t *testing.T) {
			atTheEditor(t, func(string) (string, error) { return tc.left, nil })
			m := edited(t, textForm(t, tc.body), "body")
			if got := *m.form.bindings["body"]; got != tc.want {
				t.Errorf("the box holds %d bytes, %.40q, want %d, %.40q", len(got), got, len(tc.want), tc.want)
			}
			m = inBody(t, m, nil)
			if got := *m.form.bindings["body"]; got != tc.want {
				t.Errorf("and after a blink %.40q, want %.40q", got, tc.want)
			}
		})
	}
}

func TestATextLongerThanABoxIsWholeInTheEditor(t *testing.T) {
	body := strings.Repeat("\tx\n", areaLines+2) + "end"
	same := false
	atTheEditor(t, func(text string) (string, error) { same = text == body; return text, nil })
	if m := edited(t, textForm(t, body), "body"); !same || m.form.touched() {
		t.Errorf("the editor was given the whole text: %v, and left as it was the form is touched: %v", same, m.form.touched())
	}
}

// Every text box of the form took what one of them was edited to.
func TestAnEditorWritesTheTextItWasOpenedOn(t *testing.T) {
	atTheEditor(t, func(string) (string, error) { return "written", nil })
	m := seededForm(t, map[string]any{"up": "one", "down": "two"},
		plugin.Field{Name: "up", Type: plugin.Text}, plugin.Field{Name: "down", Type: plugin.Text})
	m = edited(t, m, "down")
	if up, down := *m.form.bindings["up"], *m.form.bindings["down"]; up != "one" || down != "written" {
		t.Errorf("up holds %q and down %q, want one and written", up, down)
	}
}

// An editor that is not there was the box emptied, or left as it was with no word of why.
func TestAnEditorThatFailsLeavesTheText(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "nosuch --wait")
	for name, tc := range map[string]struct {
		err  error
		says []string
		not  string
	}{
		"not on this machine": {exec.ErrNotFound, []string{"nosuch", "not found", "as it was", "$EDITOR"}, ""},
		"left with a failure": {&exec.ExitError{ProcessState: &os.ProcessState{}}, []string{"nosuch", "exit status", "as it was"}, "$EDITOR"},
	} {
		t.Run(name, func(t *testing.T) {
			where := atTheEditor(t, func(string) (string, error) { return "", tc.err })
			m := edited(t, textForm(t, "a\tb"), "body")
			if got := bodyOf(m); got != "a\tb" {
				t.Errorf("the box holds %q", got)
			}
			for _, want := range tc.says {
				if !strings.Contains(m.flashBad, want) {
					t.Errorf("the footer says %q, without %q", m.flashBad, want)
				}
			}
			if tc.not != "" && strings.Contains(m.flashBad, tc.not) {
				t.Errorf("the footer says %q, and the editor did open", m.flashBad)
			}
			if _, err := os.Stat(filepath.Dir(*where)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s is still there: %v", filepath.Dir(*where), err)
			}
		})
	}
}

// A process asked to stop while the editor is open left the text on the disk.
func TestAnEditorLeavesNothingOfTheTextToAProcessThatStops(t *testing.T) {
	settled := make(chan func())
	var where *string
	where = atTheEditor(t, func(text string) (string, error) {
		dir, asked := filepath.Dir(*where), make(chan struct{})
		go func() {
			close(asked)
			resume := shutdown.Settle()
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the process ends with %s still there: %v", dir, err)
			}
			settled <- resume
		}()
		<-asked
		select {
		case resume := <-settled:
			resume()
			return "", errors.New("the process ended under the editor")
		case <-time.After(20 * time.Millisecond):
		}
		return text + "s", nil
	})
	m := edited(t, textForm(t, "x"), "body")
	if got := bodyOf(m); got != "xs" {
		t.Errorf("the box holds %q", got)
		return
	}
	(<-settled)()
}

func TestNoEditorIsOpenedOnATextOnceRtaWasAskedToStop(t *testing.T) {
	where := atTheEditor(t, func(string) (string, error) { return "changed", nil })
	defer shutdown.Ask()()
	m := edited(t, textForm(t, "as it was"), "body")
	if got := *m.form.bindings["body"]; got != "as it was" || *where != "" {
		t.Errorf("the box holds %q, and the editor was given %q", got, *where)
	}
}
