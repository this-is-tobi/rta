package sdktest

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A Skip that waives nothing fails the suite, as a WithInputs key that reaches
// nothing does. Its line said on every run that a rule was waived, for a
// capability a rename had left behind, while the one it had become was held
// to the rule.
func TestASkipThatWaivesNothingFails(t *testing.T) {
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{ok()}}
	cfg := noConfig()
	for _, o := range []Option{
		Skip(RuleViews, "demo.greet", "renamed since"),
		Skip(RuleDryRun, "demo", "the plugin is not a capability"),
		Skip(Rule("dryrun"), "demo.item.list", "a rule spelled wrong"),
		Skip(RuleCodes, "demo.item.list", "a code is no capability's"),
		// Each of these waives something, or is not demo's to judge.
		Skip(RuleViews, "demo.item.list", "a real waiver"),
		Skip(RuleSpelling, "demo", "the plugin's own summary"),
		Skip(RuleViews, "other.thing.get", "another plugin's, from options a catalogue shares"),
	} {
		o(&cfg)
	}
	rec := &recorder{}
	checkSkips(rec, p, cfg)
	for _, want := range []string{
		`views: Skip names "demo.greet", which is no capability of demo`,
		`dry-run: Skip names "demo", which is no capability of demo`,
		`Skip names "dryrun" for demo.item.list, which is no rule a Skip waives`,
		`Skip names "codes" for demo.item.list, which is no rule a Skip waives`,
	} {
		if !strings.Contains(rec.errText(), want) {
			t.Errorf("a Skip that waives nothing was accepted, want %q:\n%s", want, rec.errText())
		}
	}
	if len(rec.errs) != 4 {
		t.Errorf("%d failures, want the 4 above alone:\n%s", len(rec.errs), rec.errText())
	}
}

// The reason is what the exemption costs, and what somebody reads on every run
// to know whether it still holds. One left empty is a rule that stopped applying
// with nobody to say why, whichever rule it is, and a Preview is held to the same.
func TestAnExemptionWithNoReasonFails(t *testing.T) {
	quiet := ok()
	quiet.ID, quiet.NoPreview = "demo.overview", true
	p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{ok(), quiet}}
	held := func(o Option) *recorder {
		cfg, rec := noConfig(), &recorder{}
		o(&cfg)
		checkSkips(rec, p, cfg)
		checkPreviews(rec, p, cfg)
		return rec
	}
	for _, rule := range waivable {
		for why, want := range map[string]int{"": 1, " \t": 1, "it reads nothing": 0} {
			rec := held(Skip(rule, "demo.item.list", why))
			if len(rec.errs) != want || want == 1 && !strings.Contains(rec.errText(), "Skip exempts demo.item.list and gives no reason") {
				t.Errorf("Skip(%s) with the reason %q: want %d failures:\n%s", rule, why, want, rec.errText())
			}
		}
	}
	if rec := held(Preview("demo.overview", "")); len(rec.errs) != 1 || !strings.Contains(rec.errText(), "Preview runs demo.overview and gives no reason") {
		t.Errorf("a Preview with no reason was taken:\n%s", rec.errText())
	}
	// Another plugin's is that plugin's to judge.
	if rec := held(Skip(RuleViews, "other.thing.get", "")); len(rec.errs) != 0 {
		t.Errorf("another plugin's exemption was held to demo:\n%s", rec.errText())
	}
}
