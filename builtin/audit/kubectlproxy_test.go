package audit

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// An audit that kubectl made without the proxy somebody asked for said nothing of it, and
// one it could not make blamed the cluster.
func TestNoAuditAsksAClusterBehindAProxyThatDoesNotRead(t *testing.T) {
	for name, call := range map[string]func(kubeContext string) *view.Error{
		"a list": func(kubeContext string) *view.Error {
			return kubeGetJSON(t.Context(), kubeContext, "", "pods", new(list[limitedNamespace]))
		},
		"a version": func(kubeContext string) *view.Error {
			return kubeVersionJSON(t.Context(), kubeContext, new(map[string]any))
		},
		"a namespace": func(kubeContext string) *view.Error {
			req := plugin.NewRequest(map[string]any{"namespace": "gitea", "context": kubeContext}, false, false)
			_, verr := scopeOf(t.Context(), req)
			return verr
		},
	} {
		for _, kubeContext := range []string{"", "homelab"} {
			t.Run(name+" "+kubeContext, func(t *testing.T) {
				testenv.ProxyVariables(t, map[string]string{"HTTPS_PROXY": "http://user:50%@proxy.corp:3128"})
				log := fakeKubectl(t, map[string]string{"view": "https://k8s.example:6443\n"})
				verr := call(kubeContext)
				if verr == nil || verr.Code != "audit.kube.proxy.invalid" || verr.Hint != proxyenv.Form ||
					!strings.HasPrefix(verr.Message, "HTTPS_PROXY does not read as the address of a proxy") {
					t.Errorf("%+v, want audit.kube.proxy.invalid naming the variable", verr)
				}
				asked := strings.TrimSpace(calls(t, log))
				if !strings.HasPrefix(asked, "config view ") || strings.Contains(asked, "--request-timeout") {
					t.Errorf("kubectl was asked:\n%s\nwant where the cluster is and nothing else", asked)
				}
				if named := strings.Contains(asked, "--context=homelab"); named != (kubeContext != "") {
					t.Errorf("kubectl was asked %q for the context %q", asked, kubeContext)
				}

				t.Setenv("NO_PROXY", "k8s.example")
				if verr := call(kubeContext); verr != nil {
					t.Errorf("a cluster reached without the proxy: %v", verr)
				}
				if asked := calls(t, log); !strings.Contains(asked, "--request-timeout=15s") {
					t.Errorf("kubectl was asked:\n%s\nwant the audit's own question", asked)
				}
			})
		}
	}
}
