package kubeerr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/testenv"
)

// kubectlSaying is a kubectl that answers anything it is asked with answer and ends with
// status, and the file it writes what it was asked to.
func kubectlSaying(t *testing.T, answer, status string) (kubectl, log string) {
	t.Helper()
	dir := t.TempDir()
	kubectl, log = filepath.Join(dir, "kubectl"), filepath.Join(dir, "asked")
	said := filepath.Join(dir, "said")
	if err := os.WriteFile(said, []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s ' \"$@\" >> '" + log + "'\ncat '" + said + "'\nexit " + status + "\n"
	if err := os.WriteFile(kubectl, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return kubectl, log
}

const (
	proxyDropped  = "http://user:50%@proxy.corp:3128"
	proxyMisread  = "http://user:80/ter2@proxy.corp:3128"
	proxyThatIs   = "http://user:pw@proxy.corp:3128"
	clusterServer = "https://k8s.example:6443"
)

// kubectl drops a proxy whose variable does not parse and goes to the cluster without it,
// or takes the name somebody signs in with for the proxy, and says neither.
func TestAProxyThatDoesNotReadIsSaidBeforeKubectlGoesWithoutIt(t *testing.T) {
	type env map[string]string
	for name, tc := range map[string]struct {
		env          env
		answer, want string
	}{
		"a % in the password":          {env{"HTTPS_PROXY": proxyDropped}, clusterServer, "HTTPS_PROXY"},
		"a / in it":                    {env{"HTTPS_PROXY": proxyMisread}, clusterServer, "HTTPS_PROXY"},
		"in small letters":             {env{"https_proxy": proxyDropped}, clusterServer + "\n", "https_proxy"},
		"a cluster on plain HTTP":      {env{"HTTP_PROXY": proxyDropped}, "http://k8s.example:8080\n", "HTTP_PROXY"},
		"a server with no scheme":      {env{"HTTP_PROXY": proxyDropped}, "k8s.example:6443\n", "HTTP_PROXY"},
		"no scheme, the other's":       {env{"HTTPS_PROXY": proxyDropped}, "k8s.example:6443\n", ""},
		"another host taken out":       {env{"HTTPS_PROXY": proxyDropped, "NO_PROXY": "b.example"}, clusterServer, "HTTPS_PROXY"},
		"the cluster taken out":        {env{"HTTPS_PROXY": proxyDropped, "NO_PROXY": ".example"}, clusterServer, ""},
		"out by its network":           {env{"HTTPS_PROXY": proxyMisread, "no_proxy": "10.0.0.0/8"}, "https://10.1.2.3:6443", ""},
		"a cluster on this machine":    {env{"HTTPS_PROXY": proxyDropped}, "https://127.0.0.1:6443", ""},
		"the other scheme's":           {env{"HTTP_PROXY": proxyDropped}, clusterServer, ""},
		"a proxy of the cluster's own": {env{"HTTPS_PROXY": proxyDropped}, clusterServer + "\nsocks5://proxy.example:1080", ""},
		"a cluster with no address":    {env{"HTTPS_PROXY": proxyDropped}, "", ""},
		"an address that is not one":   {env{"HTTPS_PROXY": proxyDropped}, "https://%zz", ""},
	} {
		t.Run(name, func(t *testing.T) {
			testenv.ProxyVariables(t, tc.env)
			kubectl, log := kubectlSaying(t, tc.answer, "0")
			got := ""
			if unread := UnreadProxy(t.Context(), kubectl, "homelab"); unread != nil {
				got = unread.Variable
			}
			if got != tc.want {
				t.Errorf("the variable to correct is %q, want %q", got, tc.want)
			}
			if asked := read(t, log); !strings.HasPrefix(asked, "config view --minify --context=homelab ") {
				t.Errorf("kubectl was asked %q, want the context of the call and nothing that leaves this machine", asked)
			}
		})
	}
}

// Only somebody whose variable does not read waits for a second kubectl.
func TestAProxyThatReadsCostsNoKubectl(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"none":               {},
		"one that reads":     {"HTTPS_PROXY": proxyThatIs, "http_proxy": "proxy.corp:3128"},
		"an exception alone": {"NO_PROXY": "k8s.example"},
		"git's alone":        {"ALL_PROXY": proxyDropped},
	} {
		testenv.ProxyVariables(t, env)
		kubectl, log := kubectlSaying(t, clusterServer, "0")
		if unread := UnreadProxy(t.Context(), kubectl, "homelab"); unread != nil {
			t.Errorf("%s: %v", name, unread)
		}
		if asked := read(t, log); asked != "" {
			t.Errorf("%s: kubectl was asked %q", name, asked)
		}
	}
}

// A context there is none of is what kubectl says best, and it says so without a call.
func TestWhatKubectlCannotAnswerIsLeftToTheCall(t *testing.T) {
	testenv.ProxyVariables(t, map[string]string{"HTTPS_PROXY": proxyDropped})
	kubectl, log := kubectlSaying(t, clusterServer, "1")
	if unread := UnreadProxy(t.Context(), kubectl, ""); unread != nil {
		t.Errorf("%v, of an answer that is an error", unread)
	}
	if asked := read(t, log); strings.Contains(asked, "--context") {
		t.Errorf("asked %q for the context that is current", asked)
	}
	if unread := UnreadProxy(t.Context(), filepath.Join(t.TempDir(), "none"), ""); unread != nil {
		t.Errorf("%v, with no kubectl", unread)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}
