package audit

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// An entry is graded by its name, and wrong either way costs: a credential nobody
// is told of, or a failure over an author's name, after which the next one is not
// read.
func TestAnEntryIsGradedWhenItsNameIsACredentials(t *testing.T) {
	for _, block := range []struct {
		what   string
		server func(name string) map[string]any
		names  map[string]bool
	}{
		{"env", func(name string) map[string]any {
			return map[string]any{"command": "/opt/server", "env": map[string]string{name: tokenValue}}
		}, map[string]bool{
			"API_TOKEN": true, "GITHUB_PERSONAL_ACCESS_TOKEN": true, "OPENAI_API_KEY": true, "AWS_SECRET_ACCESS_KEY": true,
			"RTA_KV_PASSPHRASE": true, "DB_PASS": true, "MYSQL_PWD": true, "ENCRYPTION_KEY": true, "DD_APP_KEY": true, "KEY": true,
			"GIT_AUTHOR_NAME": false, "GIT_AUTHOR_EMAIL": false, "GIT_AUTHOR_DATE": false, "SSH_AUTH_SOCK": false,
			"TOKEN_FILE": false, "AUTH_URL": false, "STRIPE_PUBLISHABLE_KEY": false, "SIGNING_PUBLIC_KEY": false,
			"CACHE_KEY_PREFIX": false, "KEYBOARD": false, "SESSION_MODE": false, "PWD": false, "LOG_LEVEL": false,
		}},
		{"headers", func(name string) map[string]any {
			return map[string]any{"type": "http", "url": "https://mcp.example.com/", "headers": map[string]string{name: tokenValue}}
		}, map[string]bool{
			"Authorization": true, "X-Api-Key": true, "PRIVATE-TOKEN": true, "Ocp-Apim-Subscription-Key": true, "Cookie": true,
			"X-Org": false, "Content-Type": false, "User-Agent": false,
		}},
	} {
		for name, want := range block.names {
			t.Run(block.what+" "+name, func(t *testing.T) {
				body, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"svc": block.server(name)}})
				if err != nil {
					t.Fatal(err)
				}
				fakeHome(t, map[string]struct {
					body string
					mode os.FileMode
				}{".cursor/mcp.json": {string(body), 0o600}})
				failed := false
				for _, row := range agentRowList(t) {
					failed = failed || row[0] == "svc" && row[1] == findings.Fail
				}
				if failed != want {
					t.Errorf("graded as a credential: %v, want %v", failed, want)
				}
			})
		}
	}
}
