package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A web form marks a required box at its label, and says what a box takes in
// the words of the person filling it in. The form said `(string, required)` as
// the last words of the help, on the third line when the help wrapped, and
// named Go's types: stringSlice, text.

func labelsForm(t *testing.T) *capForm {
	t.Helper()
	c := plugin.Capability{
		ID: "demo.labels", Summary: "s", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		Inputs: []plugin.Field{
			{Name: "url", Type: plugin.String, Required: true, Help: "request URL"},
			{Name: "note", Type: plugin.String, Help: "a word about it"},
			{Name: "header", Type: plugin.StringSlice, Help: "request header as 'Key: Value', repeatable"},
			{Name: "data", Type: plugin.Text, Help: "request body"},
			{Name: "ttl", Type: plugin.String, Required: true, Options: []string{"1h", "12h"}, Help: "how long it lasts"},
			{Name: "kinds", Type: plugin.StringSlice, Options: []string{"table", "view"}, Help: "what to list"},
			{Name: "count", Type: plugin.Int, Help: "how many"},
			{Name: "verbose", Type: plugin.Bool, Help: "say more"},
			{Name: "token", Type: plugin.SecretSlice, Help: "tokens to try"},
			{Name: "bare", Type: plugin.String},
		},
	}
	return tallForm(newCapForm(c, c.Inputs, nil, true, nil))
}

// tallForm is cf started and given the room to show every box at once.
func tallForm(cf *capForm) *capForm {
	cf.form = startedForm(cf).WithWidth(100).WithHeight(120)
	return cf
}

// boxRows is the rendered form with the focus gutter and the padding taken off
// each row, so a row can be compared to the words on it.
func boxRows(cf *capForm) []string {
	var out []string
	for _, l := range strings.Split(plain(cf.form.View()), "\n") {
		out = append(out, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "┃")))
	}
	return out
}

func TestRequiredIsBesideTheNameAndNotAfterTheHelp(t *testing.T) {
	cf := labelsForm(t)
	for _, mono := range []bool{false, true} {
		cf.noColor = mono
		rows := boxRows(cf)
		marked := func(name string) bool {
			row, _ := rowNamed(rows, name)
			return strings.HasPrefix(row, name+requiredMark+" ")
		}
		for _, name := range []string{"url", "ttl"} {
			if !marked(name) {
				t.Errorf("the required %s is not marked beside its name (no colour: %v):\n%s", name, mono, strings.Join(rows, "\n"))
			}
		}
		for _, name := range []string{"note", "header", "data", "kinds", "count", "verbose", "token", "bare"} {
			if marked(name) {
				t.Errorf("the optional %s is marked (no colour: %v):\n%s", name, mono, strings.Join(rows, "\n"))
			}
		}
		if joined := strings.Join(rows, "\n"); strings.Contains(joined, "required") {
			t.Errorf("required is said in a box and not on the border:\n%s", joined)
		}
	}
}

func TestABoxIsDescribedInThePersonsWordsNotGos(t *testing.T) {
	cf := labelsForm(t)
	helps, all := map[string]string{}, ""
	for i, f := range cf.fields {
		if i > 0 && !cf.focusField(f.Name) {
			t.Fatalf("the cursor does not reach %s", f.Name)
		}
		rows := boxRows(cf)
		_, at := rowNamed(rows, f.Name)
		next := len(rows)
		if i+1 < len(cf.fields) {
			_, next = rowNamed(rows, cf.fields[i+1].Name)
		}
		helps[f.Name] = strings.Join(rows[at+1:next], "\n")
		all += strings.Join(rows, "\n") + "\n"
	}
	// A box that says its shape on its own row while it is empty does not say it
	// again under it (TestAnEmptyBoxSaysItsExampleItsShapeOrItsDefault).
	for name, want := range map[string]string{
		"url":     "request URL",
		"ttl":     "how long it lasts",
		"verbose": "say more",
		"header":  "request header as 'Key: Value', repeatable",
		"data":    "request body",
		"kinds":   "what to list",
		"count":   "how many",
		"token":   "tokens to try",
	} {
		if last := helps[name][strings.LastIndex(helps[name], "\n")+1:]; last != want {
			t.Errorf("under %s the form says %q, want %q", name, last, want)
		}
	}
	for _, shape := range []string{"(list, comma-separated)", "(multi-line)", "(whole number)", "(secret list, comma-separated)"} {
		if !strings.Contains(all, "> "+shape) {
			t.Errorf("no empty box says it takes %s", shape)
		}
	}
	for _, jargon := range []string{"(string", "stringSlice", "secretSlice", "(text", "(bool", "(int"} {
		if strings.Contains(all, jargon) {
			t.Errorf("the form still says %q:\n%s", jargon, all)
		}
	}
}

// A string with no help had nothing to say but its type, and now has nothing:
// no empty parentheses, and no word about the keys, which are the footer's.
func TestAStringWithNoHelpHasNoDescriptionRow(t *testing.T) {
	c := plugin.Capability{
		ID: "demo.bare", Summary: "s", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		Inputs: []plugin.Field{{
			Name: "name", Type: plugin.String,
			Suggest: func(context.Context, plugin.Request) []string { return []string{"alpha"} },
		}},
	}
	rows := boxRows(tallForm(newCapForm(c, c.Inputs, nil, true, nil)))
	if joined := strings.Join(rows, "\n"); strings.Contains(joined, "tab") || strings.Contains(joined, "↑↓") {
		t.Errorf("a completing box with no help says how it completes, which the footer does:\n%s", joined)
	}
	for _, r := range rows {
		if strings.HasPrefix(r, "—") || strings.HasPrefix(r, "(") {
			t.Errorf("a row starts with a dangling %q:\n%s", r, strings.Join(rows, "\n"))
		}
	}
}
