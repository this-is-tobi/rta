package audit

import (
	"regexp"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// What a Content-Security-Policy lets a page do, as CSP Level 3 reads it.

// The directives that decide each thing, the first that is stated deciding it:
// every one of them ends in default-src, and with none of them stated nothing
// is restricted (CSP3, 6.8.3).
var (
	cspScripts  = []string{"script-src-elem", "script-src", "default-src"}
	cspHandlers = []string{"script-src-attr", "script-src", "default-src"}
	cspEval     = []string{"script-src", "default-src"}
	cspObjects  = []string{"object-src", "default-src"}
)

// cspOpenings is what a policy worth having does not allow, in the order a
// report names them. source finds what allows it in a directive's sources, and
// answers "" when nothing does; %s in says is what it found.
var cspOpenings = []struct {
	decidedBy []string
	source    func(sources []string) string
	says      string
}{
	{cspScripts, scriptFrom(anyHostOrWeb), "allows a script from any host (%s)"},
	{cspScripts, scriptFrom(is("data:")), "allows a script from a %s URL"},
	{cspScripts, scriptFrom(is("blob:")), "allows a script from a %s URL"},
	{cspScripts, allowsInline, "allows %s"},
	{cspHandlers, allowsInline, "allows %s"},
	{cspEval, func(sources []string) string { return firstSource(sources, is("'unsafe-eval'")) }, "allows %s"},
	{cspObjects, func(sources []string) string { return firstSource(sources, anyHostOrWeb) },
		"allows an embedded object from any host (%s)"},
}

// gradeCSP checks for the specific weaknesses OWASP's CSP cheat sheet calls
// out — 'unsafe-inline'/'unsafe-eval', a source any host answers to, and the
// absence of object-src/base-uri/frame-ancestors — rather than treating any
// non-empty policy as sufficient. A CSP that allows 'unsafe-inline' provides
// close to no XSS defense at all, and "CSP present" alone would have said it
// did.
//
// **Each is asked of the directive that decides it**, since the same words mean
// different things in different places. `img-src *` serves no script,
// 'unsafe-inline' in style-src runs none, and a policy that says nothing of
// scripts restricts none of them: read as one string, the first two were a
// warning nobody could act on and the third read ok. So the fallback to
// default-src is followed, and the row names the directive to change.
//
// v is every policy the response sent (every), and they are read together: a
// browser enforces each of them, so what is open is what all of them leave
// open, and a directive any of them states is there. That is asked for one
// opening at a time, because a browser does the same: a policy that refuses
// inline scripts and one that refuses other hosts refuse both between them.
func gradeCSP(v string) (string, string) {
	if v == "" {
		return findings.Warn, "missing — no CSP, weaker XSS defense"
	}
	policies := parseCSP(v)
	var weak []string
	add := func(one string) {
		if !slices.Contains(weak, one) {
			weak = append(weak, one)
		}
	}
	for _, o := range cspOpenings {
		directive, source, open := cspOpen(policies, o.decidedBy, o.source)
		switch {
		case !open:
		case directive == "":
			// Named without script-src-elem and script-src-attr, which narrow
			// script-src and are not what a policy without one is missing.
			add("no " + strings.Join(o.decidedBy[len(o.decidedBy)-2:], " or "))
		default:
			add(directive + " " + strings.Replace(o.says, "%s", source, 1))
		}
	}
	// These two fall back to nothing: a default-src leaves both open.
	for _, directive := range []string{"base-uri", "frame-ancestors"} {
		if !slices.ContainsFunc(policies, func(p cspPolicy) bool { _, stated := p[directive]; return stated }) {
			add("no " + directive)
		}
	}
	if len(weak) == 0 {
		return findings.OK, v
	}
	return findings.Warn, "weak: " + strings.Join(weak, ", ")
}

// cspOpen reports whether every policy leaves something open, and the first
// directive that says so with the source that does: both empty when no policy
// states any of the directives that would decide it.
func cspOpen(policies []cspPolicy, decidedBy []string, find func([]string) string) (directive, source string, open bool) {
	for _, p := range policies {
		for _, name := range decidedBy {
			sources, stated := p[name]
			if !stated {
				continue
			}
			found := find(sources)
			if found == "" {
				return "", "", false
			}
			if directive == "" {
				directive, source = name, found
			}
			break
		}
	}
	return directive, source, true
}

// cspPolicy is one policy's directives by name, each with its sources, all in
// the small letters CSP compares them in.
type cspPolicy map[string][]string

// parseCSP reads the policies of a response, joined by commas as every joins
// them. A directive stated twice in one policy is the first of the two, which
// is the one a browser keeps.
func parseCSP(v string) []cspPolicy {
	policies := strings.Split(strings.ToLower(v), ",")
	out := make([]cspPolicy, 0, len(policies))
	for _, policy := range policies {
		p := cspPolicy{}
		for _, directive := range strings.Split(policy, ";") {
			// A policy ending in ";" — which most real ones do — yields a final
			// segment with no fields at all.
			fields := strings.Fields(directive)
			if len(fields) == 0 {
				continue
			}
			if _, stated := p[fields[0]]; !stated {
				p[fields[0]] = fields[1:]
			}
		}
		out = append(out, p)
	}
	return out
}

func firstSource(sources []string, match func(string) bool) string {
	if i := slices.IndexFunc(sources, match); i >= 0 {
		return sources[i]
	}
	return ""
}

func is(want string) func(string) bool { return func(source string) bool { return source == want } }

// scriptFrom finds a source scripts are loaded from. 'strict-dynamic' makes a
// browser ignore every one of them and trust a nonce or a hash alone (CSP3,
// 6.7.1.1), and the policies written for it carry `https:` for the browsers from
// before it.
func scriptFrom(match func(string) bool) func([]string) string {
	return func(sources []string) string {
		if slices.Contains(sources, "'strict-dynamic'") {
			return ""
		}
		return firstSource(sources, match)
	}
}

// cspProof is a nonce or a hash, as CSP writes one.
var cspProof = regexp.MustCompile(`^'(nonce|sha256|sha384|sha512)-[a-z0-9+/_-]+={0,2}'$`)

// allowsInline finds an 'unsafe-inline' that is in effect: a nonce, a hash or
// 'strict-dynamic' beside it makes a browser ignore it (CSP3, 6.7.3.2), and it is
// written there for the browsers that know none of the three.
func allowsInline(sources []string) string {
	if slices.Contains(sources, "'strict-dynamic'") || slices.ContainsFunc(sources, cspProof.MatchString) {
		return ""
	}
	return firstSource(sources, is("'unsafe-inline'"))
}

// anyHostOrWeb reports whether a source, in small letters, is one that any host
// on the web answers to: `*`, a host of `*`, or the web's own schemes alone.
func anyHostOrWeb(source string) bool {
	return source == "https:" || source == "http:" || anyHost(source)
}

// anyHost reports whether a source, in small letters, names every host there
// is, on whichever scheme, port or path.
func anyHost(source string) bool {
	host := source
	if _, after, ok := strings.Cut(source, "://"); ok {
		host = after
	}
	if i := strings.IndexAny(host, ":/"); i >= 0 {
		host = host[:i]
	}
	return host == "*"
}

// schemeSource reports whether a source is a scheme alone, `https:`.
func schemeSource(source string) bool {
	scheme, ok := strings.CutSuffix(source, ":")
	return ok && !strings.ContainsAny(scheme, ":/*.")
}
