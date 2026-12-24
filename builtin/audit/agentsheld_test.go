package audit

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// failedRows is what the audit fails about a server called svc that Cursor's file
// declares as server, and the edits it gives.
func failedRows(t *testing.T, server map[string]any) (rows []string, fix string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"svc": server}})
	if err != nil {
		t.Fatal(err)
	}
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {string(body), 0o600}})
	for _, row := range agentRowList(t) {
		if row[0] == "svc" && row[1] == findings.Fail {
			rows = append(rows, row[2])
		}
	}
	_, fix = fixBodies(t)
	return rows, fix
}

// A credential is as readable in a server's arguments and in its address as in its
// env block, and a server that has one there was given a clean bill.
func TestACredentialIsFoundWhereverADeclarationHoldsIt(t *testing.T) {
	launched := func(args ...string) map[string]any {
		return map[string]any{"command": "/opt/server", "args": args}
	}
	for name, tc := range map[string]struct {
		server map[string]any
		says   string
	}{
		"a flag and its value":                 {launched("--api-key", tokenValue), "launched with --api-key in its arguments"},
		"a flag with =":                        {launched("--apiKey=" + tokenValue), "launched with --apiKey in its arguments"},
		"a password":                           {launched("--db-password", "hunter2"), "launched with --db-password in its"},
		"a container's variable":               {launched("run", "-e", "GITHUB_TOKEN="+tokenValue, "image"), "launched with GITHUB_TOKEN in its"},
		"the same with =":                      {launched("run", "--env=GITHUB_TOKEN="+tokenValue, "image"), "launched with GITHUB_TOKEN in its"},
		"a header":                             {launched("https://h/", "--header", "Authorization: Bearer "+tokenValue), "launched with the header Authorization in its"},
		"a connection string":                  {launched("postgresql://app:hunter2@db/app"), "launched with a password in a URL in its"},
		"a URL's parameter":                    {launched("https://h/mcp?profile=x&api_key=hunter2"), "launched with api_key in a URL in its"},
		"a token with nothing to it":           {launched("ghp_" + strings.Repeat("a1B2", 9)), "launched with a token in its"},
		"a command for a shell":                {launched("-lc", "exec server --token '"+tokenValue+"'"), "launched with --token in its"},
		"a quoted word of one":                 {launched("-c", `docker run -e "GITHUB_TOKEN=hunter2" image`), "launched with GITHUB_TOKEN in its"},
		"a flag whose value says so by itself": {launched("--api-key", "ghp_"+strings.Repeat("a1B2", 9)), "launched with --api-key in its"},
		"a header in the quotes of one":        {launched("-c", `curl -H 'X-Api-Key: hunter2' https://h/`), "launched with the header X-Api-Key in its"},
		"two at once": {launched("--api-key", tokenValue, "-e", "DB_PASS=hunter2"),
			"launched with --api-key, DB_PASS in its"},
		"a variable that is a URL": {map[string]any{"command": "/opt/server",
			"env": map[string]string{"DATABASE_URL": "postgresql://app:hunter2@db/app"}}, "launched with DATABASE_URL in its env block"},
		"a variable that is a list of headers": {map[string]any{"command": "/opt/server",
			"env": map[string]string{"OTEL_EXPORTER_OTLP_HEADERS": "x-team=a,authorization=Bearer " + tokenValue}}, "launched with OTEL_EXPORTER_OTLP_HEADERS in its env block"},
		"a token whatever its variable is called": {map[string]any{"command": "/opt/server",
			"env": map[string]string{"SETTING": "ghp_" + strings.Repeat("a1B2", 9)}}, "launched with SETTING in its env block"},
		"a token whatever its header is called": {map[string]any{"url": "https://mcp.example.com/mcp",
			"headers": map[string]string{"X-Setting": "ghp_" + strings.Repeat("a1B2", 9)}}, "called with X-Setting in its headers"},
		"a parameter of the address": {map[string]any{"url": "https://mcp.example.com/mcp?exaApiKey=" + tokenValue},
			"called with exaApiKey in its url"},
		"a password in the address": {map[string]any{"type": "http", "url": "https://me:hunter2@mcp.example.com/mcp"},
			"called with a password in its url"},
		"a token in its path": {map[string]any{"type": "http", "url": "https://mcp.example.com/ghp_" + strings.Repeat("a1B2", 9) + "/mcp"},
			"called with a token in its url"},
		"a command of one string": {map[string]any{"command": "/opt/server --api-key " + tokenValue}, "launched with --api-key in its"},
	} {
		t.Run(name, func(t *testing.T) {
			rows, fix := failedRows(t, tc.server)
			if len(rows) != 1 || !strings.Contains(rows[0], tc.says) {
				t.Errorf("failed rows %q, want one that says %q", rows, tc.says)
			}
			if !strings.Contains(fix, "Then rotate the value") || !strings.Contains(fix, "${env:") {
				t.Errorf("the edit does not say what to write instead, and to rotate the value:\n%s", fix)
			}
			if all := strings.Join(rows, " ") + fix; strings.Contains(all, tokenValue) || strings.Contains(all, "hunter2") {
				t.Errorf("the value reached the report:\n%s", all)
			}
		})
	}
}

// The edit names a variable a person can tell the server's by, which is made of the
// server's name but for one the declaration names itself.
func TestTheEditSuggestsAVariableForWhatItTakesOut(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--api-key", tokenValue}, "SVC_API_KEY"},
		{[]string{"-e", "GITHUB_TOKEN=" + tokenValue}, "GITHUB_TOKEN"},
		{[]string{"--header", "Authorization: Bearer " + tokenValue}, "SVC_TOKEN"},
		{[]string{"postgresql://app:hunter2@db/app"}, "SVC_URL"},
	} {
		_, fix := failedRows(t, map[string]any{"command": "/opt/server", "args": tc.args})
		if want := "With " + tc.want + " for that name, reference it from the file as `${env:" + tc.want + "}`"; !strings.Contains(fix, want) {
			t.Errorf("%q: the edit does not say %q:\n%s", tc.args[0], want, fix)
		}
	}
}

func TestWhatHoldsNoCredentialIsNotGradedAsOne(t *testing.T) {
	launched := func(args ...string) map[string]any {
		return map[string]any{"command": "/opt/server", "args": args}
	}
	env := func(name, value string) map[string]any {
		return map[string]any{"command": "/opt/server", "env": map[string]string{name: value}}
	}
	for name, server := range map[string]map[string]any{
		"a flag naming a variable":         launched("--api-key", "${env:API_KEY}"),
		"a flag naming one as a shell":     launched("-c", `exec server --api-key "$API_KEY"`),
		"a header naming one":              launched("--header", "Authorization: Bearer ${env:API_KEY}"),
		"a header of another kind":         launched("--header", "X-Org: acme"),
		"a connection string naming one":   launched("postgresql://app:${env:PGPASSWORD}@db/app"),
		"a connection string without one":  launched("postgresql://app@db/app"),
		"a count of tokens":                launched("--max-tokens", "4096"),
		"a switch":                         launched("--auth", "--port", "3000"),
		"a switch with a value":            launched("--auth=false"),
		"a kind of credential":             launched("--auth-mode", "oauth"),
		"a file":                           launched("--token-file", "/run/secrets/token"),
		"a key's file":                     launched("--ssl-key", "~/certs/server.crt"),
		"a container told to pass one on":  launched("run", "-e", "GITHUB_TOKEN", "image"),
		"an ordinary command line":         launched("-y", "@acme/token-tools@1.4.2", "stdio"),
		"a time":                           launched("--at", "12:30"),
		"a variable with a count of them":  env("MAX_TOKENS", "4096"),
		"a variable with a switch":         env("USE_AUTH_TOKEN", "true"),
		"a variable with a path":           env("GOOGLE_APPLICATION_CREDENTIALS", "/home/me/key.json"),
		"a variable with a path from home": env("SSH_KEY", "$HOME/.ssh/id"),
		"a variable with a URL":            env("API_URL", "https://api.example.com/v1?page=2"),
		"a list of headers naming one":     env("OTEL_EXPORTER_OTLP_HEADERS", "x-team=a,authorization=Bearer ${env:API_KEY}"),
		"a list of headers without one":    env("ANTHROPIC_CUSTOM_HEADERS", "X-Team: a\nX-Org: b"),
		"a URL whose parameter names one":  {"url": "https://mcp.example.com/mcp?apiKey=${env:API_KEY}"},
		"a URL with nothing in it":         {"url": "https://mcp.example.com/mcp"},
	} {
		t.Run(name, func(t *testing.T) {
			if rows, _ := failedRows(t, server); len(rows) > 0 {
				t.Errorf("graded as a credential: %q", rows)
			}
		})
	}
}

// A url says nothing by itself, and the files these clients keep are full of them:
// one is a server's address among the servers, and nobody's anywhere else.
func TestAURLIsAServersOnlyAmongTheServers(t *testing.T) {
	entry := `{"svc": {"url": "https://h.example/mcp?api_key=hunter2"}}`
	for key, want := range map[string]int{"mcpServers": 1, "servers": 1, "mcp_servers": 1, "history": 0} {
		fakeHome(t, map[string]struct {
			body string
			mode os.FileMode
		}{".cursor/mcp.json": {`{"` + key + `": ` + entry + `}`, 0o600}})
		failed := 0
		for _, row := range agentRowList(t) {
			if row[0] == "svc" && row[1] == findings.Fail {
				failed++
			}
		}
		if failed != want {
			t.Errorf("under %s: %d failed rows, want %d", key, failed, want)
		}
	}
}

// A key in base64 begins with a slash one time in sixty-four, and is no path.
func TestAKeyThatBeginsWithASlashIsNoPath(t *testing.T) {
	rows, _ := failedRows(t, map[string]any{"command": "/opt/server", "env": map[string]string{"ENCRYPTION_KEY": "/9jkT3Zx+a/Q7mB1u0Yw=="}})
	if len(rows) != 1 {
		t.Errorf("failed rows %q, want the key", rows)
	}
}
