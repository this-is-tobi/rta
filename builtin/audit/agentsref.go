package audit

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// A credential named rather than held.
//
// The fix this audit prints for a credential in a server's env or headers
// block is to move the value into the environment that launches the client.
// Most clients read it back from there through a reference written in the
// same field — "Authorization": "Bearer ${RTA_PAYMENTS_TOKEN}" — and the
// audit failed that reference as a credential in plain text, the answer to
// its own advice. A value that only names a variable holds nothing a reader
// of the file can use, so it is no finding, when the client expands that
// form in that file. Each client spells the reference its own way, and one
// written in another's form is not read: it reaches the server as the text it
// is, a server that then refuses it, and the next edit is the token pasted in
// its place. So such a value stays a failure, and the fix names the form the
// client does read.
//
// Which forms a client expands, and what a fix says to one that expands none,
// is in its entry (aicli.MCP.Refs, aicli.MCP.Refer), checked against its own
// documentation for the env and headers of a server, the two blocks graded
// here.
//
// A reference's default is text written in the file, so a default holding a
// value is that value in plain text. And a reference beside other text is
// one only when the rest is an authorization scheme and punctuation:
// "sk-live-${SUFFIX}" holds most of a key.

// gradeCredentials grades the credentials in a server's env and headers blocks, known
// by the name of an entry or by a value that is a token whatever it is called, name
// being how its rows name the server: a value held in the file fails, and so does one
// naming a variable in a form the client does not expand; one naming it in the form
// the client reads is no finding.
func gradeCredentials(r *agentReport, f agentFile, name string, d serverDecl) {
	forms := formsOf(f.client.MCP.Refs)
	for _, block := range []struct {
		entries map[string]string
		header  bool
	}{{d.env, false}, {d.headers, true}} {
		var held, misnamed []string
		named := map[string]string{}
		for k, v := range block.entries {
			if textclean.HasToken(v) || !block.header && ofServer.inVariable(k, v) {
				held = append(held, k)
				continue
			}
			if !credentialNamed(k, block.header) || !credentialIn(k, v) {
				continue
			}
			switch how, vars := classifyCredential(forms, v); how {
			case credHeld:
				held = append(held, k)
			case credMisnamed:
				misnamed = append(misnamed, k)
				if len(vars) > 0 {
					named[k] = vars[0]
				}
			}
		}
		sort.Strings(held)
		sort.Strings(misnamed)
		gradeHeld(r, f, name, d, held, block.header)
		gradeMisnamed(r, f, name, d.name, misnamed, named, block.header)
	}
}

// gradeHeld reports the entries whose value sits in the file.
//
// The names, never the values. This output is read on a terminal, pasted
// into an issue and piped somewhere, and the point of the finding is that the
// value is in a file — putting it on a screen as well would be the tool doing
// the thing it is warning about.
func gradeHeld(r *agentReport, f agentFile, name string, d serverDecl, held []string, header bool) {
	if len(held) == 0 {
		return
	}
	moves := make([]string, len(held))
	for i, k := range held {
		moves[i] = "for " + k + ", " + refer(f.client, k, variableFor(d.name, k, header), header)
	}
	title := name + " — move " + strings.Join(held, ", ") + " out of " + shortPath(f.path)
	if header {
		r.Add(grpAgentServers, name, findings.Fail,
			"called with "+strings.Join(held, ", ")+" in its headers block, in plain text in "+
				shortPath(f.path)+" — a file every process you run can read", refCredExposed)
		r.addFix("credential", title,
			"A header is the whole credential on this transport, and the file holding it is read "+
				"by every process you run. Take it out of the file: "+strings.Join(moves, "; ")+"."+whereRead(f.client)+
				orElse(headersFromStore(f, d, held), " ")+"Then rotate the value that sat in the file: "+
				"it has been readable since it was written, and "+
				"unlike a launch token it is one a remote server already accepts.")
		return
	}
	r.Add(grpAgentServers, name, findings.Fail,
		"launched with "+strings.Join(held, ", ")+" in its "+f.client.MCP.Form.EnvKey()+" block, in plain text in "+
			shortPath(f.path)+" — a file every process you run can read", refCredExposed)
	r.addFix("credential", title,
		"The value belongs where the file cannot carry it. Take it out of the file: "+
			strings.Join(moves, "; ")+"."+whereRead(f.client)+orElse(keepInStore(f, d, held), " ")+
			"Then rotate the value that sat in the file: it has been readable by every process you ran since it was written.")
}

// gradeMisnamed reports the entries naming a variable in a form the client
// does not expand, which reaches the server as the text it is, named holding
// the variable a braced reference in each names (classifyCredential).
//
// Named by the entry, never by what it holds. A bare $NAME is how a shell
// names a variable, and also how a password can be spelled —
// "$ECRET_PASSWORD", or a token after "Bearer $" — and read as a variable's
// name it was printed, its first character taken off, in the row and in the
// fix. So the row names the entries, as the one for a value held does, and
// the fix suggests the variable a braced reference named, which no
// credential is spelled as, and otherwise one named for the entry.
func gradeMisnamed(r *agentReport, f agentFile, name, server string, misnamed []string,
	named map[string]string, header bool) {
	if len(misnamed) == 0 {
		return
	}
	block, sent, reaches := f.client.MCP.Form.EnvKey(), "launched with ", "the server is launched with that text as written"
	if header {
		block, sent, reaches = "headers", "called with ", "the server is sent that text as written"
	}
	moves := make([]string, len(misnamed))
	for i, k := range misnamed {
		variable := named[k]
		if variable == "" {
			variable = variableFor(server, k, header)
		}
		moves[i] = "for " + k + ", " + refer(f.client, k, variable, header)
	}
	keys := strings.Join(misnamed, ", ")
	r.Add(grpAgentServers, name, findings.Fail,
		sent+keys+" in its "+block+" block as a reference "+f.client.Label+" does not expand, in "+
			shortPath(f.path)+" — "+reaches, findings.Reference{})
	r.addFix("reference", name+" — spell the reference in "+keys+" as "+f.client.Label+" reads it",
		keys+" in "+shortPath(f.path)+" names a variable in a form "+f.client.Label+
			" does not expand, so the server gets the reference itself rather than its value: "+
			strings.Join(moves, "; ")+"."+whereRead(f.client))
}

// gradeEmptied warns about a remote server whose url or headers name a variable
// its client reads as empty there (aicli.MCP.Emptied), as Claude Code does.
//
// Graded as a reference the client expands, such a value was no finding at all,
// and the server was sent an empty credential — "Bearer " and nothing after it
// — and refused every call, usually with a 401, which Claude Code reports only
// as a failed connection. Every header is read and not only a credential-named
// one, since the variable empties wherever it stands. The variables are named,
// which gradeMisnamed does not do: a braced reference to one of these names is
// no spelling of a value.
func gradeEmptied(r *agentReport, f agentFile, name string, d serverDecl) {
	c := f.client
	if d.url == "" || len(c.MCP.Emptied) == 0 {
		return
	}
	ref := formOf(c.MCP.Refs[0])
	var where []string
	named := map[string]bool{}
	scan := func(entry, value string) {
		hit := false
		for _, m := range ref.FindAllStringSubmatch(value, -1) {
			if v := m[ref.SubexpIndex("name")]; slices.Contains(c.MCP.Emptied, v) {
				named[v], hit = true, true
			}
		}
		if hit {
			where = append(where, entry)
		}
	}
	scan("its url", d.url)
	keys := make([]string, 0, len(d.headers))
	for k := range d.headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		scan(k, d.headers[k])
	}
	if len(where) == 0 {
		return
	}
	vars := make([]string, 0, len(named))
	for v := range named {
		vars = append(vars, v)
	}
	sort.Strings(vars)
	list := strings.Join(vars, ", ")
	r.Add(grpAgentServers, name, findings.Warn,
		"called with "+strings.Join(where, ", ")+" naming "+list+", which "+c.Label+" reads as empty "+
			"toward a remote server — the server receives an empty value there", findings.Reference{})
	r.addFix("emptied", name+" — name "+list+" by a variable of your own",
		c.Label+" reads "+list+" as empty in a remote server's url and headers, set or not and "+
			"whatever default follows, so that a file cannot send its own or a cloud provider's "+
			"credential to a server it names. To give "+name+" a credential, set it in a variable of "+
			"your own in the environment that launches "+c.Label+" and reference that in "+
			shortPath(f.path)+" instead, `"+c.MCP.Refs[0].Spell(variableFor(d.name, "Authorization", true))+
			"` for an Authorization header; and if the value is "+c.Label+"'s own key, ask first "+
			"whether "+name+" should hold it at all.")
}

// Each form captures the variable in "name", and a default in "default"
// where the form has one. What it captures in "not" makes of it no reference: a
// dollar before {env:NAME}, which is another client's ${env:NAME} and to the clients
// that read the first a dollar and then the value.
var (
	refBraces     = regexp.MustCompile(`\$\{(?P<name>[A-Za-z_][A-Za-z0-9_]*)(?::-(?P<default>[^}]*))?\}`)
	refBracesOnly = regexp.MustCompile(`\$\{(?P<name>[A-Za-z_][A-Za-z0-9_]*)\}`)
	refEnvColon   = regexp.MustCompile(`\$\{env:(?P<name>[A-Za-z_][A-Za-z0-9_]*)\}`)
	refInput      = regexp.MustCompile(`\$\{input:(?P<name>[A-Za-z0-9_.-]+)\}`)
	refPlainEnv   = regexp.MustCompile(`(?P<not>\$)?\{env:(?P<name>[A-Za-z_][A-Za-z0-9_]*)\}`)
	refPlainFile  = regexp.MustCompile(`(?P<not>\$)?\{file:(?P<name>[^}]+)\}`)
	// A bare $NAME only in the upper case variables are named in: a
	// password that begins with a dollar is plausible, and read as a
	// reference it would lose its failure.
	refBare = regexp.MustCompile(`\$(?P<name>[A-Z_][A-Z0-9_]*)`)
)

// anyRef is every form some client expands: a value written only in these is
// a reference, whether or not the client whose file holds it reads it.
var anyRef = []*regexp.Regexp{refBraces, refEnvColon, refInput, refBare, refPlainEnv, refPlainFile}

// envBraced are the forms that name a variable of the environment in braces,
// the only ones a report repeats a name from: no credential is spelled like
// one, where a bare $NAME can be a password (gradeMisnamed), and an input's id
// names no variable at all.
var envBraced = []*regexp.Regexp{refBraces, refEnvColon, refPlainEnv}

// formOf is how r reads in a file.
func formOf(r aicli.Ref) *regexp.Regexp {
	switch r {
	case aicli.RefBracesOnly:
		return refBracesOnly
	case aicli.RefEnv:
		return refEnvColon
	case aicli.RefInput:
		return refInput
	case aicli.RefBare:
		return refBare
	case aicli.RefPlainEnv:
		return refPlainEnv
	case aicli.RefPlainFile:
		return refPlainFile
	}
	return refBraces
}

func formsOf(refs []aicli.Ref) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(refs))
	for i, r := range refs {
		out[i] = formOf(r)
	}
	return out
}

// authSchemes are the words a header puts before its credential.
var authSchemes = map[string]bool{"bearer": true, "basic": true, "token": true}

// onlyReferences reports whether value names its credential only through
// references in forms, and which variables: every reference taken out, what
// is left is at most an authorization scheme and punctuation. A default
// counts as left, since it is written in the file.
func onlyReferences(value string, forms []*regexp.Regexp) ([]string, bool) {
	var names []string
	rest := value
	for _, form := range forms {
		name, def, not := form.SubexpIndex("name"), form.SubexpIndex("default"), form.SubexpIndex("not")
		rest = form.ReplaceAllStringFunc(rest, func(ref string) string {
			m := form.FindStringSubmatch(ref)
			if not > 0 && m[not] != "" {
				return ref
			}
			names = append(names, m[name])
			if def > 0 {
				return " " + m[def] + " "
			}
			return " "
		})
	}
	if len(names) == 0 {
		return nil, false
	}
	rest = strings.TrimSpace(rest)
	if scheme, after, _ := strings.Cut(rest, " "); authSchemes[strings.ToLower(scheme)] {
		rest = after
	}
	return names, !strings.ContainsFunc(rest, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// credentialValue is how one credential-named entry of an env or headers
// block holds its value: named through a reference the client reads, named
// in a form it does not, or held.
type credentialValue int

const (
	credHeld credentialValue = iota
	credReferenced
	credMisnamed
)

// classifyCredential is how value holds its credential, given the forms its
// client expands where it stands, and for one named in a form the client does
// not expand, the variables it names in braces (envBraced), which a report may
// repeat.
func classifyCredential(forms []*regexp.Regexp, value string) (credentialValue, []string) {
	if _, ok := onlyReferences(value, forms); ok {
		return credReferenced, nil
	}
	if _, ok := onlyReferences(value, anyRef); ok {
		braced, _ := onlyReferences(value, envBraced)
		return credMisnamed, braced
	}
	return credHeld, nil
}

// variableFor is a variable name for the fix to suggest: the entry's own
// name for an env block, and for a header one that begins with the server's, since
// a header's name seldom says whose credential it carries.
func variableFor(server, key string, header bool) string {
	if !header {
		return key
	}
	upper := func(s string) string { return strings.ToUpper(strings.ReplaceAll(plainName(s), "-", "_")) }
	if strings.EqualFold(key, "Authorization") {
		key = "token"
	}
	name, of := upper(key), upper(server)
	if !strings.HasPrefix(name, of+"_") {
		name = of + "_" + name
	}
	if strings.IndexFunc(name, unicode.IsDigit) == 0 {
		return "_" + name
	}
	return name
}

// plainName is s in small letters, digits and dashes: what names a variable and an
// entry of the store alike, once written in the case and the separator of each.
func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return '-'
	}, s)
}

// refer is the sentence a fix gives for naming variable from c's file rather
// than holding its value there, for an entry key of an env block or, with
// header, of a headers block: the client's own when its entry has one.
func refer(c *aicli.Client, key, variable string, header bool) string {
	if c.MCP.Refer != nil {
		return c.MCP.Refer(key, variable, header)
	}
	return spelled(c, c.MCP.Refs[0], variable, "")
}

// spelled is the sentence for a client that expands ref, scheme being the word that stands
// before the credential there, "" for none.
func spelled(c *aicli.Client, ref aicli.Ref, variable, scheme string) string {
	return "reference it from the file as `" + strings.TrimSpace(scheme+" "+ref.Spell(variable)) + "`, which " + c.Label +
		" expands from the environment that launches it, and set " + variable + " there"
}

// whereRead is what else a person has to know who names a variable in c's file, "" for
// most clients (aicli.MCP.Environment).
func whereRead(c *aicli.Client) string {
	if c.MCP.Environment == "" {
		return ""
	}
	return " " + c.MCP.Environment + "."
}
