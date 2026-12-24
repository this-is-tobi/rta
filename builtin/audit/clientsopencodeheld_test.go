package audit

import (
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// heldValue is a key as a service gives one out, in no shape that says so by itself.
func heldValue() string { return "zz" + strings.Repeat("9a", 12) }

// A credential is in clear wherever in the file it is written, and OpenCode takes one in
// more places than what starts a server: a provider's settings, an identity, a server's
// sign-in, the options of a plugin.
func TestACredentialInOpenCodesOwnSettingsIsGraded(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"a provider, older":     {`{"provider": {"anthropic": {"options": {"apiKey": "$SECRET"}}}}`, []string{"provider anthropic ", "holds options.apiKey in plain text in ~/"}},
		"a provider":            {`{"providers": {"anthropic": {"settings": {"apiKey": "$SECRET"}}}}`, []string{"provider anthropic ", "holds settings.apiKey in plain text in ~/"}},
		"a provider of a cloud": {`{"providers": {"bedrock": {"settings": {"secretAccessKey": "$SECRET", "sessionToken": "$SECRET", "region": "eu-west-3"}}}}`, []string{"provider bedrock ", "holds settings.secretAccessKey, settings.sessionToken in"}},
		"its headers":           {`{"providers": {"gateway": {"headers": {"Authorization": "Bearer $SECRET", "X-Title": "$SECRET"}}}}`, []string{"provider gateway ", "holds headers.Authorization in"}},
		"one of its models":     {`{"providers": {"gateway": {"models": {"big": {"headers": {"x-api-key": "$SECRET"}}}}}}`, []string{"provider gateway ", "holds models.big.headers.x-api-key in"}},
		"a variant of a model":  {`{"providers": {"gateway": {"models": {"big": {"variants": [{"id": "x", "settings": {"apiKey": "$SECRET"}}]}}}}}`, []string{"provider gateway ", ".variants.0.settings.apiKey in"}},
		"its address":           {`{"providers": {"gateway": {"settings": {"baseURL": "https://bob:$SECRET@gw.example/v1"}}}}`, []string{"provider gateway ", "holds settings.baseURL in"}},
		"an identity":           {`{"identities": {"corp": {"type": "oidc", "client_id": "x", "client_secret": "$SECRET", "token": "access"}}}`, []string{"identity corp ", "holds client_secret in"}},
		"a server's sign-in":    {`{"mcp": {"servers": {"svc": {"type": "remote", "url": "https://x.example/mcp", "oauth": {"client_id": "x", "client_secret": "$SECRET"}}}}}`, []string{"svc ", "holds oauth.client_secret in"}},
		"the same, older":       {`{"mcp": {"svc": {"type": "remote", "url": "https://x.example/mcp", "oauth": {"clientSecret": "$SECRET"}}}}`, []string{"svc ", "holds oauth.clientSecret in"}},
		"the options of one":    {`{"plugins": [{"package": "@acme/gate@1.0.0", "options": {"token": "$SECRET"}}]}`, []string{"plugin @acme/gate ", "holds options.token in"}},
		"the same as a pair":    {`{"plugin": [["gate", {"password": "$SECRET"}]]}`, []string{"plugin gate ", "holds options.password in"}},
		"what an agent sends":   {`{"agents": {"build": {"request": {"headers": {"Authorization": "$SECRET"}}}}}`, []string{"agent build ", "holds request.headers.Authorization in"}},
		"a formatter's":         {`{"formatter": {"fmt": {"command": ["fmt"], "environment": {"API_TOKEN": "$SECRET", "MODE": "x"}}}}`, []string{"formatter fmt ", "holds environment.API_TOKEN in"}},
		"a reference":           {`{"references": {"docs": "https://bob:$SECRET@git.example/docs.git"}}`, []string{"references ", "holds references.docs in"}},
		"a reference in full":   {`{"references": {"docs": {"repository": "https://bob:$SECRET@git.example/docs.git"}}}`, []string{"references ", "holds references.docs.repository in"}},
		"where skills are":      {`{"skills": ["./mine", "https://bob:$SECRET@skills.example/"]}`, []string{"skills ", "holds skills.1 in"}},
		"the same, older ":      {`{"skills": {"urls": ["https://bob:$SECRET@skills.example/"]}}`, []string{"skills ", "holds skills.urls.0 in"}},
		"a block it does not read": {`{"mcp": {"servers": {"svc": {"type": "local", "command": ["svc"], "env": {"API_TOKEN": "$SECRET"}}}}}`,
			[]string{"svc ", "holds env.API_TOKEN in", "OpenCode hands the server nothing of that block: the one it reads is `environment`"}},
	} {
		t.Run(name, func(t *testing.T) {
			secret := heldValue()
			openCodeAt(t, map[string]string{"opencode.json": strings.ReplaceAll(tc.body, "$SECRET", secret)})
			rows := agentRowList(t)
			if !has(rows, findings.Fail, append(tc.want, "a file every process you run can read")...) {
				t.Errorf("no row for %q in %v", tc.want, rows)
			}
			_, fix := fixBodies(t)
			for _, part := range []string{"{env:", "`opencode service restart`", "hen rotate the value"} {
				if !strings.Contains(fix, part) {
					t.Errorf("no %q in the edit: %s", part, fix)
				}
			}
			if strings.Contains(joined(rows), secret) || strings.Contains(fix, secret) {
				t.Error("the value is repeated")
			}
		})
	}
	// A token says what it is under any name.
	token := "ghp_" + strings.Repeat("a1", 18)
	openCodeAt(t, map[string]string{"opencode.json": `{"providers": {"gateway": {"body": {"note": "` + token + `"}}}}`})
	if rows := agentRowList(t); !has(rows, findings.Fail, "provider gateway ", "holds body.note in") || strings.Contains(joined(rows), token) {
		t.Errorf("the rows are %v", rows)
	}
	// And a project's file is as much a file as the person's own.
	openCodeAt(t, nil)
	openCodeHere(t, map[string]string{"opencode.json": `{"provider": {"anthropic": {"options": {"apiKey": "` + heldValue() + `"}}}}`})
	if rows := agentRowList(t); !has(rows, findings.Fail, "provider anthropic ", "holds options.apiKey in") {
		t.Errorf("the rows are %v", rows)
	}
}

// What names a credential, stands in for one or only sounds like one is none.
func TestWhatIsNoCredentialInOpenCodesSettingsHasNoRow(t *testing.T) {
	for name, settings := range map[string]string{
		"a variable":                `"apiKey": "{env:ANTHROPIC_API_KEY}"`,
		"a file":                    `"apiKey": "{file:~/.config/anthropic}"`,
		"nothing":                   `"apiKey": ""`,
		"what is not asked":         `"apiKey": "not-needed"`,
		"a word for one":            `"token": "ollama"`,
		"a cache's key":             `"promptCacheKey": "$SECRET"`,
		"a tokenizer":               `"tokenizer": "$SECRET"`,
		"an address":                `"baseURL": "https://gw.example/v1", "tokenEndpoint": "https://gw.example/token"`,
		"an address and a variable": `"baseURL": "https://gw.example/v1?api_key={env:GATEWAY_KEY}"`,
		"where one is":              `"credentials": "/etc/gateway/key.json", "tokenFile": "$SECRET"`,
		"a count":                   `"maxTokens": 4096, "budgetTokens": "4096"`,
		"a switch":                  `"setCacheKey": true, "token": "true"`,
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": strings.ReplaceAll(`{"providers": {"gateway": {"env": ["GATEWAY_API_KEY"], "settings": {`+settings+`}}}}`, "$SECRET", heldValue())})
			if rows := rowsNamed(agentRowList(t), "provider gateway"); len(rows) > 0 {
				t.Errorf("it has %v", rows)
			}
		})
	}
	openCodeAt(t, map[string]string{"opencode.json": `{"identities": {"corp": {"type": "oidc", "client_id": "x", "token": "access"}},
	  "mcp": {"timeout": 5, "servers": {"svc": {"type": "local", "command": ["svc"], "env": {"API_TOKEN": "{env:API_TOKEN}", "MODE": "x"}, "oauth": false}}}}`})
	rows := agentRowList(t)
	if len(rowsNamed(rows, "identity corp"))+len(rowsNamed(rows, "svc")) > 0 {
		t.Errorf("the rows are %v", rows)
	}
	// A reference has the name a person gave it, which says nothing of what is behind it.
	openCodeAt(t, map[string]string{"opencode.json": strings.ReplaceAll(`{"references": {"api-token": "$SECRET", "password": {"path": "$SECRET"}},
	  "skills": ["./$SECRET"], "formatter": {"fmt": {"command": ["fmt"], "environment": {"API_TOKEN": "{env:API_TOKEN}"}}}}`, "$SECRET", heldValue())})
	rows = agentRowList(t)
	if len(rowsNamed(rows, "references"))+len(rowsNamed(rows, "skills"))+len(rowsNamed(rows, "formatter fmt")) > 0 {
		t.Errorf("the rows are %v", rows)
	}
}

// A formatter's variable is moved under its own name, as a server's is.
func TestAFormattersVariableKeepsItsName(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": `{"formatter": {"fmt": {"command": ["fmt"], "environment": {"API_TOKEN": "` + heldValue() + `"}}}}`})
	if _, fix := fixBodies(t); !strings.Contains(fix, "for environment.API_TOKEN, reference it from the file as `{env:API_TOKEN}`") {
		t.Errorf("the edit reads %s", fix)
	}
}

// An agent has a file of its own where OpenCode reads one, and puts nothing in the place
// of a reference there.
func TestACredentialInFrontOfAnAgentIsGraded(t *testing.T) {
	secret := heldValue()
	const request = "request:\n  headers:\n    Authorization: "
	for name, front := range map[string]string{
		"in YAML":                "description: Reviews\n" + request + secret + "\n",
		"beside what is no YAML": "description: Reviews: all of it\n" + request + secret + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell, "agents/review.md": "---\n" + front + "---\nText\n"})
			rows := agentRowList(t)
			if !has(rows, findings.Fail, "agent review ", "holds request.headers.Authorization in plain text in", "agents/review.md") {
				t.Errorf("the rows are %v", rows)
			}
			_, fix := fixBodies(t)
			if !strings.Contains(fix, "the whole `request` goes into `opencode.json` first") || strings.Contains(joined(rows)+fix, secret) {
				t.Errorf("the edit reads %s", fix)
			}
		})
	}
	openCodeAt(t, map[string]string{"opencode.json": asksShell, "agents/review.md": "---\n" + request + "\"Bearer {env:REVIEW_TOKEN}\"\n---\nText\n"})
	rows := agentRowList(t)
	if !has(rows, findings.Fail, "agent review ", "names request.headers.Authorization by a reference OpenCode does not expand, in", "agents/review.md") {
		t.Errorf("the rows are %v", rows)
	}
	if _, fix := fixBodies(t); !strings.Contains(fix, "the whole `request` goes into `opencode.json` first") {
		t.Errorf("the edit reads %s", fix)
	}
}

// A reference in another client's form is the text it is, which the service refuses.
func TestAReferenceOpenCodeDoesNotExpandInASettingIsSaid(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": `{"provider": {"anthropic": {"options": {"apiKey": "${MY_KEY}"}, "headers": {"Authorization": "Bearer $ECRET_PASSWORD"}}}}`})
	rows := agentRowList(t)
	if !has(rows, findings.Fail, "provider anthropic ", "names headers.Authorization, options.apiKey by a reference OpenCode does not expand, in ~/") {
		t.Errorf("the rows are %v", rows)
	}
	_, fix := fixBodies(t)
	if !strings.Contains(fix, "for options.apiKey, reference it from the file as `{env:MY_KEY}`") || !strings.Contains(fix, "`{env:ANTHROPIC_TOKEN}`") {
		t.Errorf("the edit reads %s", fix)
	}
	if strings.Contains(joined(rows)+fix, "ECRET") {
		t.Error("what may be a password is repeated")
	}
}

// The edit is one a person can follow to the end: a variable for each value, an entry of
// the store for each variable, and the command that starts OpenCode with them.
func TestTheEditForACredentialOfAProviderLeadsToTheStore(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": strings.ReplaceAll(`{"providers": {"my gateway": {"settings": {"apiKey": "$SECRET"}, "models": {"a": {"settings": {"apiKey": "$SECRET"}}}}}}`, "$SECRET", heldValue())})
	v, _ := fixBodies(t)
	for _, s := range sectionsOf(t, v) {
		if !strings.HasPrefix(s.title, "provider ") {
			continue
		}
		home, _ := os.UserHomeDir()
		if strings.Contains(s.title, home) || !strings.Contains(s.title, "move models.a.settings.apiKey, settings.apiKey out of ~/") {
			t.Errorf("it is called %q", s.title)
		}
		for _, part := range []string{
			"for models.a.settings.apiKey, reference it from the file as `{env:MY_GATEWAY_API_KEY}`",
			"for settings.apiKey, reference it from the file as `{env:MY_GATEWAY_API_KEY_2}`",
			"`rta kv set my-gateway-api-key`", "`rta kv set my-gateway-api-key-2`",
			"rta kv exec MY_GATEWAY_API_KEY=my-gateway-api-key MY_GATEWAY_API_KEY_2=my-gateway-api-key-2 -- opencode service restart",
		} {
			if !strings.Contains(s.body, part) {
				t.Errorf("no %q in %s", part, s.body)
			}
		}
		return
	}
	t.Error("there is no edit")
}

// A name in a repository's file is drawn plainly, and none is so long or so deep that it
// takes the page.
func TestANameInASettingIsDrawnPlainly(t *testing.T) {
	openCodeAt(t, nil)
	deep := strings.Repeat(`{"a": `, 3000) + `{"b` + escaped("0007") + `": {"apiKey": "` + heldValue() + `"}}` + strings.Repeat("}", 3000)
	openCodeHere(t, map[string]string{"opencode.json": `{"providers": {"x` + escaped("001b") + `[2J` + strings.Repeat("y", 500) + `": {"settings": ` + deep + `}}}`})
	rows := agentRowList(t)
	line := joined(rows)
	if !has(rows, findings.Fail, "….a.a.", ".apiKey in") || strings.ContainsAny(line, "\x1b\a") || strings.Contains(line, strings.Repeat("y", 100)) || strings.Contains(line, "a.a.a.a.a") {
		t.Errorf("the rows are %q", rows)
	}
}

// escaped is a character as JSON escapes it.
func escaped(code string) string { return string(rune(92)) + "u" + code }
