package all

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
)

// The registry takes the built-ins without reading their declarations, at every start
// of rta (RegisterHeld), and what it would have refused is refused here.
func TestEveryBuiltInIsADeclarationTheRegistryTakes(t *testing.T) {
	reg := registry.New()
	catalogue := plugins(reg, nil)
	for _, p := range catalogue {
		if err := reg.Register(p); err != nil {
			t.Error(err)
		}
	}
	if got := len(reg.Plugins()); got != len(catalogue) || got < 20 {
		t.Errorf("%d of %d built-ins are registered", got, len(catalogue))
	}
}

// What holds for the declarations read by the test above holds for the ones of every
// run only while they are the same: no text or default of one is worked out from the
// machine or the environment rta was started in, which no test here could stand for.
func TestABuiltInsDeclarationIsTheSameInEveryRun(t *testing.T) {
	catalogue := func() []plugin.Plugin { return plugins(registry.New(), nil) }
	here := catalogue()
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"HOME", "PATH", "EDITOR", "LANG", "TZ", "KUBECONFIG", "HTTPS_PROXY", "XDG_CONFIG_HOME",
		"XDG_DATA_HOME", "RTA_DATA_DIR", "RTA_CONFIG", "CLAUDE_CONFIG_DIR", "NO_COLOR", "TERM", "USER"} {
		t.Setenv(name, dir)
	}
	for i, there := range catalogue() {
		if !proto.Equal(wire.PluginToProto(here[i]), wire.PluginToProto(there)) {
			t.Errorf("%s declares something else in another environment", there.Name)
		}
	}
}
