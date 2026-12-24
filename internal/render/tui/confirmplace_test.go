package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Enter on a confirmation is the consent to what is on the screen, and where it would be
// done is part of that.

// resets is site.reset, which notes where it was run and whether that was a dry run.
func resets(ran *[]string) plugin.Capability {
	return plugin.Capability{
		ID: "site.reset", Summary: "reset", Safety: plugin.Destructive,
		Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			if req.DryRun {
				*ran = append(*ran, "preview "+req.String("host"))
				return view.Text{Body: "would reset " + req.String("host")}, nil
			}
			*ran = append(*ran, "run "+req.String("host"))
			return view.Text{Body: "reset " + req.String("host")}, nil
		},
	}
}

// confirming is the confirmation of c opened with values, with on switched on.
func confirming(t *testing.T, m Model, c plugin.Capability, on string, values map[string]any) Model {
	t.Helper()
	switchTo(t, on)
	m = delivered(t, m, m.startConfirm(c, values))
	if m.mode != modeConfirm {
		t.Fatalf("mode %v, want the confirmation", m.mode)
	}
	return m
}

func enters(t *testing.T, m Model) Model {
	t.Helper()
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return delivered(t, next.(Model), cmd)
}

// The preview of staging was confirmed after `rta use prod` in another terminal, and what
// ran was the call on prod: settled again as it was sent, as every run is.
func TestEnterOnAConfirmationRunsWhereItsPreviewWasMade(t *testing.T) {
	const staging, prod, moved = "staging.internal", "prod.internal", "moved.internal"
	for name, tc := range map[string]struct {
		values map[string]any
		then   func(*testing.T)
		ran    []string // what one enter runs, after the first preview
		again  []string // and what a second one does
		says   string
	}{
		"nothing changed": {nil, func(*testing.T) {}, []string{"run " + staging}, nil, ""},
		"another environment on": {nil, func(t *testing.T) { switchTo(t, "prod") },
			[]string{"preview " + prod}, []string{"run " + prod}, "it would go to prod now"},
		"switched off": {nil, func(t *testing.T) { switchTo(t, "") },
			[]string{"preview localhost"}, []string{"run localhost"}, "it would go to base now"},
		"its connection edited": {nil, func(t *testing.T) { editProfile(t, "staging", moveHost(moved)) },
			[]string{"preview " + moved}, []string{"run " + moved}, "its connection was edited"},
		"one picked past what is on": {picks("prod"), func(t *testing.T) { switchTo(t, "") },
			[]string{"run " + prod}, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			m := confirming(t, siteBoard(t, &siteRuns{}), resets(&ran), "staging", tc.values)
			ran = nil
			tc.then(t)
			m = enters(t, m)
			if !slices.Equal(ran, tc.ran) {
				t.Fatalf("one enter ran %q, want %q", ran, tc.ran)
			}
			if tc.again == nil {
				if m.mode != modeResult || m.result.err != nil {
					t.Errorf("mode %v with %v, want the answer", m.mode, m.result.err)
				}
				return
			}
			if m.mode != modeConfirm {
				t.Fatalf("mode %v, want another confirmation", m.mode)
			}
			if got := plain(m.confirmView()); !strings.Contains(got, tc.says) || !strings.Contains(got, "nothing ran") {
				t.Errorf("the screen does not say %q:\n%s", tc.says, got)
			}
			ran = nil
			if m = enters(t, m); m.mode != modeResult || !slices.Equal(ran, tc.again) {
				t.Errorf("the second enter ran %q on mode %v, want %q", ran, m.mode, tc.again)
			}
		})
	}
}

// A plugin's own dry run is not shown before anybody has said yes, so where the call goes
// is one of the few things its confirmation has to go by, and it said nothing of it.
func TestAPluginsConfirmationSaysWhereItGoesAndHoldsToIt(t *testing.T) {
	var ran []string
	c := resets(&ran)
	m := siteBoard(t, &siteRuns{})
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{c}},
		registry.Origin{Path: "/opt/bin/rta-plugin-site", Digest: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	m.reg = reg
	c, _ = reg.Capability("site.reset")
	switchTo(t, "staging")
	m.startConfirm(c, nil)
	if got := lineOver(m); got != "destructive · from staging" {
		t.Errorf("the line reads %q", got)
	}
	switchTo(t, "prod")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.mode != modeConfirm || cmd != nil || len(ran) != 0 {
		t.Fatalf("enter went on to mode %v and ran %q", m.mode, ran)
	}
	if got := lineOver(m); got != "destructive · from prod" {
		t.Errorf("the line reads %q", got)
	}
}

// The form the first preview was sent from is still what a refusal of the second, or of
// the run, is answered on.
func TestAConfirmationMadeAgainIsStillTheForms(t *testing.T) {
	var ran []string
	c := resets(&ran)
	m := confirming(t, siteBoard(t, &siteRuns{}), c, "staging", nil)
	m.byName, m.submitted = true, &submission{form: &capForm{cap: c}, seq: m.runSeq}
	switchTo(t, "prod")
	if m = enters(t, m); m.mode != modeConfirm {
		t.Fatalf("mode %v, want another confirmation", m.mode)
	}
	if m.submitted == nil || m.submitted.seq != m.runSeq || !m.byName {
		t.Errorf("the form is %+v at run %d, opened by name: %v", m.submitted, m.runSeq, m.byName)
	}
}
