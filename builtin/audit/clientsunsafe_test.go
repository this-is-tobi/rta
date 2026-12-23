package audit

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// What the audit would say of a server is known before it is registered.
func TestAServerIsGradedBeforeItIsRegistered(t *testing.T) {
	claude := clientNamed(t, "claude")
	token := "ghp_" + strings.Repeat("aB3d", 9)
	exec := func(command ...string) aicli.Server {
		return aicli.Server{Command: "/usr/local/bin/rta", Args: append([]string{"kv", "exec", "T=token", "--"}, command...)}
	}
	for _, tc := range []struct {
		name string
		s    aicli.Server
		want string
	}{
		{"nothing to say", exec("npx", "-y", "svc-mcp@1.2.3"), ""},
		{"no version", exec("npx", "-y", "svc-mcp"), findings.Warn + " unpinned"},
		{"a token in the arguments", exec("svc-mcp", "--token", token), findings.Fail + " in its arguments"},
		{"a token in a variable", aicli.Server{Command: "svc", Env: []string{"API_TOKEN=" + token}}, findings.Fail + " in its env block"},
		{"a url in a variable", aicli.Server{Command: "svc", Env: []string{"DB=postgres://a:b@c/d?e=f"}}, findings.Fail + " in its env block"},
		{"a header", aicli.Server{URL: "https://x/mcp", Headers: "rta kv headers 'Authorization: Bearer {k}'"}, ""},
		{"a header in clear", aicli.Server{URL: "http://x/mcp", Headers: "rta kv headers 'Authorization: Bearer {k}'"}, findings.Fail + " plain http"},
		{"one beside you", aicli.Server{URL: "http://localhost:1/mcp", Headers: "rta kv headers 'Authorization: Bearer {k}'"}, ""},
		{"a token in the url", aicli.Server{URL: "https://x/mcp?api_key=" + token}, findings.Fail + " in its url"},
	} {
		found := Unsafe(claude, "svc", tc.s)
		if tc.want == "" {
			if len(found) != 0 {
				t.Errorf("%s: %+v", tc.name, found)
			}
			continue
		}
		status, word, _ := strings.Cut(tc.want, " ")
		if status == findings.Warn {
			word = "no version pinned"
		}
		if len(found) != 1 || found[0].Status != status || !strings.Contains(found[0].Detail, word) || strings.Contains(found[0].Detail, token) {
			t.Errorf("%s: %+v, want %s", tc.name, found, tc.want)
		}
	}
}
