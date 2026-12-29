package audit

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// Each policy is graded on what CSP Level 3 lets a page do with it, and the row
// names the directive that allows it.
func TestACSPIsGradedOnWhatItLetsAPageDo(t *testing.T) {
	const rest = "; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"
	for _, tc := range []struct{ policy, weak string }{
		// Nothing decides scripts, so every script runs. object-src and the two
		// others were all it was asked for, and it read ok.
		{"img-src 'self'" + rest, "no script-src or default-src"},
		{"img-src 'self'; base-uri 'none'; frame-ancestors 'none'",
			"no script-src or default-src, no object-src or default-src"},
		// Event handlers and eval do not fall back to script-src-elem.
		{"script-src-elem 'self'" + rest, "no script-src or default-src"},

		{"script-src https:" + rest, "script-src allows a script from any host (https:)"},
		{"script-src http:" + rest, "script-src allows a script from any host (http:)"},
		{"script-src 'self' *" + rest, "script-src allows a script from any host (*)"},
		{"script-src https://*:443/app/" + rest, "script-src allows a script from any host (https://*:443/app/)"},
		{"default-src 'self' data:" + rest, "default-src allows a script from a data: URL"},
		{"Script-Src BLOB:" + rest, "script-src allows a script from a blob: URL"},
		{"script-src 'self'; script-src-elem https:" + rest, "script-src-elem allows a script from any host (https:)"},
		{"script-src 'self' https://*.example.com wss: https://cdn.example.com" + rest, ""},
		// A nonce does nothing about the hosts beside it, and with
		// 'strict-dynamic' they are not read.
		{"script-src 'nonce-abc' https:" + rest, "script-src allows a script from any host (https:)"},
		{"script-src 'nonce-abc' 'strict-dynamic' https: data: 'unsafe-inline'" + rest, ""},
		{"script-src 'sha256-q1+/_-w==' 'strict-dynamic' http:" + rest, ""},
		// Nor with nothing to trust, which starts no script at all.
		{"script-src 'strict-dynamic' https: 'unsafe-inline'" + rest, ""},

		{"script-src 'self' 'unsafe-inline'" + rest, "script-src allows 'unsafe-inline'"},
		{"default-src 'self' 'unsafe-inline'" + rest, "default-src allows 'unsafe-inline'"},
		{"script-src 'self'; script-src-attr 'unsafe-inline'" + rest, "script-src-attr allows 'unsafe-inline'"},
		{"script-src 'nonce-abc' 'unsafe-inline'" + rest, ""},
		{"script-src 'SHA384-abc' 'unsafe-inline'" + rest, ""},
		// Neither is a nonce, so nothing takes 'unsafe-inline' out of effect.
		{"script-src 'nonce-' nonce-abc 'unsafe-inline'" + rest, "script-src allows 'unsafe-inline'"},
		{"script-src 'self'; style-src 'unsafe-inline'; img-src *" + rest, ""},

		{"script-src 'self' 'unsafe-eval'" + rest, "script-src allows 'unsafe-eval'"},
		{"script-src 'self' 'wasm-unsafe-eval'" + rest, ""},

		// default-src answers for object-src, for what it allows as for what it
		// refuses, and for neither of the other two.
		{"default-src 'none'; script-src 'self'; style-src 'unsafe-inline'", "no base-uri, no frame-ancestors"},
		{"default-src https:; script-src 'self'; base-uri 'none'; frame-ancestors 'none'",
			"default-src allows an embedded object from any host (https:)"},
		// Its name in a report's address is not the directive.
		{"default-src 'self'; frame-ancestors 'none'; report-uri /base-uri", "no base-uri"},
		// The first of two is the one a browser keeps.
		{"script-src 'self'; script-src *" + rest, ""},
	} {
		status, detail := gradeCSP(tc.policy)
		if tc.weak == "" {
			if status != findings.OK {
				t.Errorf("%s\n  is %s: %s, want ok", tc.policy, status, detail)
			}
			continue
		}
		if status != findings.Warn || detail != "weak: "+tc.weak {
			t.Errorf("%s\n  is %s: %s\n  want weak: %s", tc.policy, status, detail, tc.weak)
		}
	}
}
