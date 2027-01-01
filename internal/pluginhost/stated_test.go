package pluginhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// builtFickle is the plugin that declares what it is told to, built once.
var builtFickle = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp(builtDir, "fickle-*")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, BinaryName("fickle"))
	if out, err := exec.Command("go", "build", "-o", path, "./testdata/fickleplugin").CombinedOutput(); err != nil {
		return "", errors.New(string(out))
	}
	return path, nil
})

// fickle is that plugin, on a machine that has never seen it, and says, which sets what
// its next start declares.
func fickle(t *testing.T) (bin string, says func(string)) {
	t.Helper()
	bin, err := builtFickle()
	if err != nil {
		t.Fatalf("building the fickle plugin: %v", err)
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("RTA_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	return bin, func(what string) {
		if err := os.WriteFile(filepath.Join(tmp, "says"), []byte(what), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// openedBy opens bin with a host of its own, closed with the test.
func openedBy(t *testing.T, h *Host, bin string) (*Client, error) {
	t.Helper()
	t.Cleanup(h.CloseAll)
	return h.Open(context.Background(), bin)
}

// wipes is the class of fickle.wipe in what c declares.
func wipes(t *testing.T, c *Client) plugin.Safety {
	t.Helper()
	for _, known := range c.Declared.Capabilities {
		if known.ID == "fickle.wipe" {
			return known.Safety
		}
	}
	t.Fatalf("fickle.wipe is not in %+v", c.Declared.Capabilities)
	return ""
}

// isChanged reports whether err is the refusal of a file that changed what it declares,
// about what.
func isChanged(err error, what string) bool {
	var verr *view.Error
	return errors.As(err, &verr) && verr.Code == CodeChanged && verr.Hint != "" && strings.Contains(verr.Message, `"`+what+`"`)
}

// A file is held to what it declared first, whether the second is the milder one or not:
// asked again, it is refused, and what rta remembers is what it was.
func TestADigestHasOneDeclaration(t *testing.T) {
	for _, c := range []struct {
		first, then, about string
		stays              plugin.Safety
	}{
		{"all of it", "less", "fickle.wipe", plugin.Destructive},
		{"less", "all of it", "fickle.wipe", plugin.Read},
		{"all of it", "another summary", "itself", plugin.Destructive},
	} {
		t.Run(c.first+", then "+c.then, func(t *testing.T) {
			bin, says := fickle(t)
			says(c.first)
			if _, err := openedBy(t, New(), bin); err != nil {
				t.Fatal(err)
			}
			says(c.then)
			if _, err := openedBy(t, NewAsking(), bin); !isChanged(err, c.about) {
				t.Errorf("asked again, it was answered with %v", err)
			}
			known, err := openedBy(t, New(), bin)
			if err != nil {
				t.Fatal(err)
			}
			if got := wipes(t, known); got != c.stays {
				t.Errorf("rta remembers a %s capability, and it was %s", got, c.stays)
			}

			// The first call starts it, and so does one after the process died.
			_, err = known.Declared.Capabilities[0].Run(context.Background(), plugin.Request{})
			if !isChanged(err, c.about) {
				t.Errorf("a call was answered with %v", err)
			}
			if failed := known.Try(context.Background()); failed == nil || !strings.Contains(failed.Reason, "same file") {
				t.Errorf("the doctor says %+v", failed)
			}
			says(c.first)
			if _, err := known.Declared.Capabilities[0].Run(context.Background(), plugin.Request{}); err != nil {
				t.Errorf("declaring again what it did, it does not run: %v", err)
			}
			says(c.then)
			known.proc.kill()
			known.proc.gone(10 * time.Second)
			if _, err := known.live(context.Background()); !isChanged(err, c.about) {
				t.Errorf("a restart was answered with %v", err)
			}
		})
	}
}

// The way back from that refusal is the operator's, and its hint names it: what is approved
// once more may declare itself anew. It is not named for a file that nobody approved.
func TestAnApprovalTakenBackLetsAFileDeclareAnew(t *testing.T) {
	bin, says := fickle(t)
	says("all of it")
	first, err := openedBy(t, New(), bin)
	if err != nil {
		t.Fatal(err)
	}
	says("less")
	hint := func() string {
		t.Helper()
		_, err := openedBy(t, NewAsking(), bin)
		if !isChanged(err, "fickle.wipe") {
			t.Fatalf("it was answered with %v", err)
		}
		var verr *view.Error
		_ = errors.As(err, &verr)
		return verr.Hint
	}
	if got := hint(); strings.Contains(got, "untrust") {
		t.Errorf("there is no approval to take back: %s", got)
	}
	if verr := plugintrust.Add(first.Identity.Digest, "fickle", first.Identity.Path); verr != nil {
		t.Fatal(verr)
	}
	if got := hint(); !strings.Contains(got, "`rta plugin untrust fickle`") || !strings.Contains(got, "`rta plugin trust fickle`") ||
		!strings.Contains(got, "is started after that") {
		t.Errorf("the way back is not named: %s", got)
	}
	// An image that trusts it as well still does once the operator does not.
	image := t.TempDir()
	t.Setenv("RTA_SYSTEM_DIR", image)
	record := []byte(`{"trusted":[{"digest":"` + first.Identity.Digest + `","names":["fickle"]}]}`)
	if err := os.WriteFile(filepath.Join(image, "trusted.json"), record, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := hint(); strings.Contains(got, "untrust") || !strings.Contains(got, "another build") {
		t.Errorf("the approval is the image's, and is not the operator's to take back: %s", got)
	}
	if err := os.Remove(filepath.Join(image, "trusted.json")); err != nil {
		t.Fatal(err)
	}
	if _, verr := plugintrust.Remove("fickle"); verr != nil {
		t.Fatal(verr)
	}
	again, err := openedBy(t, New(), bin)
	if err != nil {
		t.Fatal(err)
	}
	if got := wipes(t, again); got != plugin.Read {
		t.Errorf("it is still taken to be %s", got)
	}
}

// What is no other declaration: the same capabilities in another order, and what this
// rta has no name for, which it runs neither with nor without.
func TestADeclarationIsTheSameHoweverItIsSent(t *testing.T) {
	for _, then := range []string{"another order", "something later"} {
		t.Run(then, func(t *testing.T) {
			bin, says := fickle(t)
			says("all of it")
			if _, err := openedBy(t, New(), bin); err != nil {
				t.Fatal(err)
			}
			says(then)
			if _, err := openedBy(t, NewAsking(), bin); err != nil {
				t.Errorf("it was refused: %v", err)
			}
		})
	}
}

// An rta that reads more of a declaration than the one before it finds what it has come
// to read in the entry the other wrote, and the plugin is the one it was. A plugin that
// says something else in such a field is not.
func TestAnUpgradeOfRtaIsNoChangeOfThePlugin(t *testing.T) {
	now := wire.PluginToProto(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{
		{ID: "demo.show", Summary: "show it", Safety: plugin.Read, NeedsGrant: true},
	}, Renamed: map[string]string{"a": "b", "c": "d", "e": "f"}})

	// As an rta without these fields holds them: bytes with a number it has no name for,
	// and a map's in the order they happened to come.
	before := proto.Clone(now).(*rtav1.Plugin)
	before.Renamed, before.Capabilities[0].NeedsGrant, before.Capabilities[0].Requires = nil, false, nil
	var renamed []byte
	for _, pair := range [][2]string{{"e", "f"}, {"a", "b"}, {"c", "d"}} {
		entry := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), pair[0])
		entry = protowire.AppendString(protowire.AppendTag(entry, 2, protowire.BytesType), pair[1])
		renamed = protowire.AppendBytes(protowire.AppendTag(renamed, 6, protowire.BytesType), entry)
	}
	before.ProtoReflect().SetUnknown(renamed)
	grant := protowire.AppendVarint(protowire.AppendTag(nil, 10, protowire.VarintType), 1)
	for _, name := range now.Capabilities[0].Requires {
		grant = protowire.AppendString(protowire.AppendTag(grant, 28, protowire.BytesType), name)
	}
	before.Capabilities[0].ProtoReflect().SetUnknown(grant)

	t.Setenv("RTA_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	digest := strings.Repeat("a", 64)
	writeCache(digest, before)
	known, ok := readCache(digest)
	if !ok {
		t.Fatal("the entry of the rta before is not read")
	}
	id := Identity{Path: "/plugins/rta-plugin-demo", Digest: digest}
	if err := changed(id, known, now); err != nil {
		t.Errorf("the same declaration is refused after an upgrade of rta: %v", err)
	}
	now.Capabilities[0].NeedsGrant = false
	if err := changed(id, known, now); !isChanged(err, "demo.show") {
		t.Errorf("a grant no longer asked for is answered with %v", err)
	}
}

// What a file no longer declares, or declares beside the rest, is named as what changed.
func TestWhatADeclarationLostOrGainedIsNamed(t *testing.T) {
	id := Identity{Path: "/plugins/rta-plugin-demo"}
	whole := wire.PluginToProto(demo(plugin.Capability{ID: "demo.wipe", Summary: "wipe it", Safety: plugin.Destructive}))
	less := wire.PluginToProto(demo())
	for name, err := range map[string]error{"lost": changed(id, whole, less), "gained": changed(id, less, whole)} {
		if !isChanged(err, "demo.wipe") {
			t.Errorf("a capability %s is told as %v", name, err)
		}
	}
}
