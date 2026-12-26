package plugin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/testenv"
)

// kubectlSaying is a kubectl that answers whatever it is asked with answer and ends with
// status, and what tells the lines it was asked.
func kubectlSaying(t *testing.T, answer string, status int) (kubectl string, asked func() string) {
	t.Helper()
	dir := t.TempDir()
	kubectl, log, said := filepath.Join(dir, "kubectl"), filepath.Join(dir, "asked"), filepath.Join(dir, "said")
	if err := os.WriteFile(said, []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> '%s'\ncat '%s'\nexit %d\n", log, said, status)
	if err := os.WriteFile(kubectl, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return kubectl, func() string {
		t.Helper()
		b, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(b)
	}
}

// A plugin that starts kubectl itself is told of the call that would leave without the proxy
// somebody asked for, which kubectl makes and says nothing of.
func TestAKubectlThatWouldGoPastTheProxyIsRefused(t *testing.T) {
	const cluster = "https://k8s.example:6443\n"
	password := strings.Repeat("9x", 4)
	reads := "http://alice:" + password + "@egress.corp:3128"
	dropped := "http://alice:" + password + "%@egress.corp:3128"
	for name, tc := range map[string]struct {
		env         map[string]string
		kubeContext string
		answer      string
		status      int
		want        string
	}{
		"a variable that does not read": {map[string]string{"HTTPS_PROXY": dropped}, "homelab", cluster, 0, "HTTPS_PROXY"},
		"in small letters":              {map[string]string{"https_proxy": dropped}, "homelab", cluster, 0, "https_proxy"},
		"the current context":           {map[string]string{"HTTPS_PROXY": dropped}, "", cluster, 0, "HTTPS_PROXY"},
		"another host taken out":        {map[string]string{"HTTPS_PROXY": dropped, "NO_PROXY": "b.example"}, "homelab", cluster, 0, "HTTPS_PROXY"},
		"the cluster taken out":         {map[string]string{"HTTPS_PROXY": dropped, "NO_PROXY": "k8s.example"}, "homelab", cluster, 0, ""},
		"a proxy of the cluster's own":  {map[string]string{"HTTPS_PROXY": dropped}, "homelab", cluster + "http://own.example:3128", 0, ""},
		"a kubectl that fails":          {map[string]string{"HTTPS_PROXY": dropped}, "homelab", cluster, 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			testenv.ProxyVariables(t, tc.env)
			kubectl, asked := kubectlSaying(t, tc.answer, tc.status)
			verr := KubectlProxyRefusal(t.Context(), "tf.proxy.invalid", kubectl, tc.kubeContext)
			line := asked()
			if named := strings.Contains(line, " --context=homelab "); !strings.HasPrefix(line, "config view --minify ") || named != (tc.kubeContext != "") {
				t.Errorf("kubectl was asked %q for the context %q, want where its cluster is", line, tc.kubeContext)
			}
			if tc.want == "" {
				if verr != nil {
					t.Errorf("%+v, want the call made", verr)
				}
				return
			}
			if verr == nil {
				t.Fatal("the call was made without the proxy")
			}
			if verr.Code != "tf.proxy.invalid" || verr.Hint != proxyenv.Form ||
				verr.Message != tc.want+" does not read as the address of a proxy, so the cluster was not asked" {
				t.Errorf("%+v, want the plugin's own code, the variable to correct and how one is written", verr)
			}
			for _, part := range []string{"alice", password, "egress"} {
				if strings.Contains(fmt.Sprintf("%+v", *verr), part) {
					t.Errorf("%+v holds %q, a part of the variable", *verr, part)
				}
			}
		})
	}

	t.Run("a variable that reads", func(t *testing.T) {
		testenv.ProxyVariables(t, map[string]string{"HTTPS_PROXY": reads})
		kubectl, asked := kubectlSaying(t, cluster, 0)
		if verr := KubectlProxyRefusal(t.Context(), "tf.proxy.invalid", kubectl, "homelab"); verr != nil {
			t.Errorf("%+v, want the call made", verr)
		}
		if line := asked(); line != "" {
			t.Errorf("kubectl was asked %q, which only a variable that does not read is worth", line)
		}
	})

	// What is wrong with these is for the call itself to say, which fails the same way.
	testenv.ProxyVariables(t, map[string]string{"HTTPS_PROXY": dropped})
	t.Run("no kubectl", func(t *testing.T) {
		if verr := KubectlProxyRefusal(t.Context(), "tf.proxy.invalid", filepath.Join(t.TempDir(), "none"), ""); verr != nil {
			t.Errorf("%+v, want the call to say so", verr)
		}
	})
	t.Run("a call that was cancelled", func(t *testing.T) {
		kubectl, asked := kubectlSaying(t, cluster, 0)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if verr := KubectlProxyRefusal(ctx, "tf.proxy.invalid", kubectl, "homelab"); verr != nil {
			t.Errorf("%+v, want the call to say so", verr)
		}
		if line := asked(); line != "" {
			t.Errorf("kubectl was asked %q after the call was cancelled", line)
		}
	})
}
