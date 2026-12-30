package pluginhost

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The words are the sandbox's own, by way of a program that knows nothing of rta: what
// ungiven reads in a failure is what this system says of a file that a profile denies.
func TestTheSandboxsRefusalOfALocationIsRecognised(t *testing.T) {
	home := signedInHome(t)
	t.Setenv("KUBECONFIG", "")
	writeFile(t, "held", home, ".kube/config")
	deny, err := ResolveAllowing(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	said, err := confinedCommand(t, deny, "/bin/cat", home+"/.kube/config")
	if err == nil {
		t.Fatalf("the sandbox let it be read: %s", said)
	}
	got := deny.ungiven("kube.pod.list", plugin.SurfaceCLI, []plugin.Need{plugin.NeedKubeconfig}, Confined(), view.Errorf("kube.failed", "%s", said))
	if !strings.Contains(got.Hint, "`rta plugin access add kube` gives it") {
		t.Errorf("%q has the hint %q", said, got.Hint)
	}
}
