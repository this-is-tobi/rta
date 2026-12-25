package tunnel

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kubectlOf is a kubectl whose kubeconfig has the cluster at server, and the file it
// writes every call to. It answers a call that reaches a cluster with nothing.
func kubectlOf(t *testing.T, server string) (log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "argv.log")
	fakeKubectl(t, `printf '%s ' "$@" >> `+log+`; printf '\n' >> `+log+`
case "$*" in
  *"config view"*) printf '%s\n' `+server+` ;;
  *"config get-contexts"*) printf 'homelab\n' ;;
esac
`)
	return log
}

// kubectl reads the variables by itself and says nothing of one it drops, so what
// reached the person was a cluster that did not answer, or one that did with no proxy.
func TestNoKubectlIsStartedBehindAProxyThatDoesNotRead(t *testing.T) {
	ctx := context.Background()
	secret := Target{SecretsFrom: "homelab/databases", Secret: "pg-creds", From: map[string]string{"password": "password"}}
	for name, call := range map[string]func() *view.Error{
		"a forward": func() *view.Error {
			tun, verr := Open(ctx, "homelab-pg", Target{Kube: homelab})
			tun.Close()
			return verr
		},
		"a secret":        func() *view.Error { _, verr := Secrets(ctx, "homelab-pg", secret); return verr },
		"namespaces":      func() *view.Error { _, verr := CompleteKube(ctx, "homelab/"); return verr },
		"names":           func() *view.Error { _, verr := CompleteKube(ctx, "homelab/databases/svc/"); return verr },
		"ports":           func() *view.Error { _, verr := CompleteKube(ctx, "homelab/databases/svc/postgres:"); return verr },
		"the secrets":     func() *view.Error { _, verr := CompleteSecretRef(ctx, homelab, ""); return verr },
		"the keys of one": func() *view.Error { _, verr := CompleteSecretRef(ctx, homelab, "pg-creds/"); return verr },
	} {
		t.Run(name, func(t *testing.T) {
			testenv.ProxyVariables(t, map[string]string{"HTTPS_PROXY": "http://user:50%@proxy.corp:3128"})
			log := kubectlOf(t, "https://k8s.example:6443")
			verr := call()
			if verr == nil || verr.Code != "tunnel.proxy.invalid" || verr.Hint != proxyenv.Form ||
				!strings.Contains(verr.Message, "HTTPS_PROXY does not read as the address of a proxy") {
				t.Errorf("%+v, want tunnel.proxy.invalid naming the variable", verr)
			}
			if verr != nil && strings.Contains(verr.Message+verr.Hint, "corp") {
				t.Errorf("%q holds a part of the value", verr.Message)
			}
			if got := strings.TrimSpace(asked(t, log)); !strings.HasPrefix(got, "config view ") || strings.Contains(got, "\n") {
				t.Errorf("kubectl was asked:\n%s\nwant where the cluster is and nothing else", got)
			}

			t.Setenv("NO_PROXY", "k8s.example")
			if verr := call(); verr != nil && verr.Code == "tunnel.proxy.invalid" {
				t.Errorf("a cluster reached without the proxy: %v", verr)
			}
			if got := asked(t, log); !strings.Contains(got, "--context homelab ") {
				t.Errorf("kubectl was asked:\n%s\nwant the call itself", got)
			}
		})
	}
}

// The contexts are in a file of this machine's, whatever the proxy is.
func TestTheContextsAreListedWhateverTheProxyIs(t *testing.T) {
	testenv.ProxyVariables(t, map[string]string{"HTTPS_PROXY": "http://user:50%@proxy.corp:3128"})
	log := kubectlOf(t, "https://k8s.example:6443")
	if c, verr := CompleteKube(context.Background(), "home"); verr != nil || strings.Join(c.Items, " ") != "homelab/" {
		t.Errorf("%v, %v, want the context there is", c.Items, verr)
	}
	if got := strings.TrimSpace(asked(t, log)); got != "config get-contexts -o name" {
		t.Errorf("kubectl was asked:\n%s", got)
	}
}
