package pluginhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

var (
	newerOnce sync.Once
	newerPath string
	newerErr  error
)

// newer builds the plugin that speaks a later contract than this one.
func newer(t *testing.T) string {
	t.Helper()
	newerOnce.Do(func() {
		dir, err := os.MkdirTemp(builtDir, "newer-*")
		if err != nil {
			newerErr = err
			return
		}
		newerPath = filepath.Join(dir, BinaryName("newer"))
		if out, err := exec.Command("go", "build", "-o", newerPath, "./testdata/newerplugin").CombinedOutput(); err != nil {
			newerErr = err
			t.Logf("building the newer plugin: %s", out)
		}
	})
	if newerErr != nil {
		t.Fatalf("building the newer plugin: %v", newerErr)
	}
	return newerPath
}

// loadedNewer is a registry the newer plugin was loaded into as an installed
// and approved one is.
func loadedNewer(t *testing.T) (*registry.Registry, *Client) {
	t.Helper()
	bin := newer(t)
	t.Setenv("PATH", filepath.Dir(bin))
	id, err := Identify(bin)
	if err != nil {
		t.Fatal(err)
	}
	if verr := plugintrust.Add(id.Digest, "newer", bin); verr != nil {
		t.Fatal(verr)
	}
	h := New()
	t.Cleanup(h.CloseAll)
	reg := registry.New()
	if problems := h.LoadInto(context.Background(), reg); len(problems) != 0 {
		t.Fatalf("a plugin that declares something newer did not load: %v", problems)
	}
	if len(h.Loaded()) != 1 {
		t.Fatalf("loaded %d plugins, want one", len(h.Loaded()))
	}
	return reg, h.Loaded()[0]
}

// A plugin built on a later SDK is loaded for what this rta can hold it to. The
// capability that declares a restriction this rta does not know is not one of
// them: nothing can call it, and it is there to be named. Read twice, from the
// process and then from the declaration rta kept of it.
func TestACapabilityWithARestrictionThisRtaDoesNotKnowIsRefusedAndTheRestLoads(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	for _, from := range []string{"the process", "the cache"} {
		reg, c := loadedNewer(t)
		var ids []string
		for _, c := range reg.Capabilities() {
			ids = append(ids, c.ID)
		}
		if want := []string{"newer.item.list", "newer.item.map", "newer.item.page"}; !slices.Equal(ids, want) {
			t.Errorf("from %s: the capabilities are %v, want %v", from, ids, want)
		}
		f, ok := reg.RefusedCapability("newer.item.wipe")
		if !ok || !slices.Equal(f.Unknown, []string{`the restriction "two_person"`}) {
			t.Errorf("from %s: the refused capability is %+v (%v)", from, f, ok)
		}
		if f.Capability.Run != nil {
			t.Errorf("from %s: a capability rta refuses to run came with the handler that runs it", from)
		}
		if len(c.Refused) != 1 || c.Refused[0].Capability.Safety != plugin.Destructive {
			t.Errorf("from %s: the client says %+v is refused", from, c.Refused)
		}
		// The listing carries a field added since that restricts nothing, which is
		// passed over and still said.
		if !c.Unread() {
			t.Errorf("from %s: nothing says the declaration holds a field this rta does not read", from)
		}
		// The key that opened it is not offered, and the one beside it is.
		list, _ := reg.Capability("newer.item.list")
		if len(list.Actions) != 1 || list.Actions[0].Target != "newer.item.map" {
			t.Errorf("from %s: the listing offers %+v", from, list.Actions)
		}
		v, err := list.Run(context.Background(), plugin.NewRequest(nil, false, false))
		if text, _ := v.(view.Text); err != nil || text.Body != "newer.item.list ran" {
			t.Errorf("from %s: the listing answered (%#v, %v)", from, v, err)
		}
	}
}

// And an answer in a kind of view added since, over the wire a real plugin
// sends it on.
func TestAnAnswerFromANewerPluginIsTheFailureItIs(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg, _ := loadedNewer(t)
	call := func(id string) (view.View, error) {
		c, ok := reg.Capability(id)
		if !ok {
			t.Fatalf("%s is not there", id)
		}
		return c.Run(context.Background(), plugin.NewRequest(nil, false, false))
	}
	v, err := call("newer.item.map")
	var verr *view.Error
	if v != nil || !errors.As(err, &verr) || verr.Code != "plugin.view.unknown" {
		t.Errorf("the map came back as (%#v, %v)", v, err)
	}
	if verr != nil && strings.Contains(verr.Hint, "empty view") {
		t.Errorf("a plugin that said something newer is told it may have said nothing: %q", verr.Hint)
	}
	v, err = call("newer.item.page")
	page, ok := v.(view.Sections)
	if err != nil || !ok || len(page.Items) != 3 {
		t.Fatalf("the page came back as (%#v, %v)", v, err)
	}
	if verr, ok := page.Items[1].View.(*view.Error); !ok || verr.Code != "plugin.view.unknown" {
		t.Errorf("the section came back as %#v", page.Items[1])
	}
	if text, _ := page.Items[2].View.(view.Text); text.Body != "after it" {
		t.Errorf("the section after it came back as %#v", page.Items[2])
	}
}

// A plugin built on the same SDK as this rta says nothing it does not read.
func TestAPluginOfThisSDKIsReadWhole(t *testing.T) {
	c, err := adopted(demo(), func(*rtav1.Plugin) {})
	if err != nil || c.Unread() {
		t.Errorf("it came back as (%v, unread %v)", err, c.Unread())
	}
}

// adopted is what the host makes of p as change leaves it.
func adopted(p plugin.Plugin, change func(*rtav1.Plugin)) (*Client, error) {
	raw := wire.PluginToProto(p)
	change(raw)
	c := &Client{Identity: Identity{Path: "/plugins/rta-plugin-demo"}}
	return c, c.adopt(raw)
}

func demo(extra ...plugin.Capability) plugin.Plugin {
	return plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: append([]plugin.Capability{
		{ID: "demo.show", Summary: "show it", Safety: plugin.Read},
	}, extra...)}
}

// A safety class and an input's type added since are refused as a restriction
// is, one capability at a time: each is a thing this rta would have to guess at,
// and neither says anything about the capabilities beside it.
func TestAClassOrATypeThisRtaDoesNotKnowRefusesItsCapabilityAlone(t *testing.T) {
	odd := plugin.Capability{ID: "demo.odd", Summary: "an odd one", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "shape", Type: plugin.String, Help: "a shape"}}}
	for want, change := range map[string]func(*rtav1.Capability){
		"a safety class":               func(c *rtav1.Capability) { c.Safety = 99 },
		`a type for its input "shape"`: func(c *rtav1.Capability) { c.Inputs[0].Type = 99 },
	} {
		c, err := adopted(demo(odd), func(p *rtav1.Plugin) { change(p.Capabilities[1]) })
		if err != nil {
			t.Errorf("%s: the plugin was refused whole: %v", want, err)
			continue
		}
		if len(c.Declared.Capabilities) != 1 || len(c.Refused) != 1 || !slices.Equal(c.Refused[0].Unknown, []string{want}) {
			t.Errorf("%s: it declares %+v and is refused %+v", want, c.Declared.Capabilities, c.Refused)
		}
	}
}

// A plugin with nothing left to run is one rta cannot use at all, and the reason
// is this rta's age: said as that, and not as a declaration that is empty.
func TestAPluginWithNothingThisRtaCanRunSaysToUpgrade(t *testing.T) {
	_, err := adopted(demo(), func(p *rtav1.Plugin) { p.Capabilities[0].Requires = []string{"two_person"} })
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != registry.CodeRefused || !strings.Contains(verr.Message, `"two_person"`) ||
		!strings.Contains(verr.Hint, "upgrade rta") {
		t.Errorf("it is refused with %v", err)
	}
}

// What cannot run is still held to what a surface prints and looks up: an ID in
// the grammar, under the plugin's own name, used once, and a summary of one
// clean line. It goes to a terminal like any other.
func TestARefusedCapabilityIsStillAWellFormedOne(t *testing.T) {
	second := plugin.Capability{ID: "demo.wipe", Summary: "wipe it", Safety: plugin.Destructive}
	for name, change := range map[string]func(*rtav1.Capability){
		"another plugin's ID":     func(c *rtav1.Capability) { c.Id = "kv.wipe" },
		"an ID that also runs":    func(c *rtav1.Capability) { c.Id = "demo.show" },
		"an ID outside the rules": func(c *rtav1.Capability) { c.Id = "demo.Wipe It" },
		"a summary with an escape in it": func(c *rtav1.Capability) {
			c.Summary = "\x1b[31mwipe it"
		},
	} {
		_, err := adopted(demo(second), func(p *rtav1.Plugin) {
			p.Capabilities[1].Requires = []string{"two_person"}
			change(p.Capabilities[1])
		})
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// What the rest of the declaration says about a refused capability goes with
// it: a key that opened it, and a program only its setting names.
func TestWhatPointsAtARefusedCapabilityGoesWithIt(t *testing.T) {
	p := demo(plugin.Capability{ID: "demo.wipe", Summary: "wipe it", Safety: plugin.Destructive, Inputs: []plugin.Field{
		{Name: "tool", Type: plugin.String, Help: "the program", Local: true, Config: "tool"},
		{Name: "key", Type: plugin.String, Help: "which"},
	}})
	p.Capabilities[0].Inputs = []plugin.Field{{Name: "pager", Type: plugin.String, Help: "the pager", Local: true, Config: "pager"}}
	p.Capabilities[0].Actions = []plugin.Action{
		{Key: "x", Label: "wipe", Target: "demo.wipe", Source: plugin.ActionRow, Seed: map[string]string{"key": "Name"}},
		{Key: "d", Label: "show", Target: "demo.show"},
	}
	p.Runs = []plugin.Program{{Name: "shred", Setting: "tool"}, {Name: "ls"}, {Name: "less", Setting: "pager"}}
	c, err := adopted(p, func(p *rtav1.Plugin) { p.Capabilities[1].Requires = []string{"two_person"} })
	if err != nil {
		t.Fatalf("the plugin was refused whole: %v", err)
	}
	if got := c.Declared.Capabilities[0].Actions; len(got) != 1 || got[0].Target != "demo.show" {
		t.Errorf("the listing offers %+v", got)
	}
	if got := c.Declared.Runs; len(got) != 2 || got[0].Name != "ls" || got[1].Name != "less" {
		t.Errorf("the plugin runs %+v", got)
	}
	// Kept beside it, for whoever compares what two builds declare.
	if got := c.RefusedRuns; len(got) != 1 || got[0].Name != "shred" {
		t.Errorf("what its refused capability runs is %+v", got)
	}
}

// And is held to what a program's name is, since a diff prints it.
func TestAProgramOfARefusedCapabilityIsStillAWellFormedOne(t *testing.T) {
	wipe := plugin.Capability{ID: "demo.wipe", Summary: "wipe it", Safety: plugin.Destructive, Inputs: []plugin.Field{
		{Name: "tool", Type: plugin.String, Help: "the program", Local: true, Config: "tool"}}}
	for name, runs := range map[string][]plugin.Program{
		"an escape in its name": {{Name: "\x1b[31mshred", Setting: "tool"}},
		"said twice":            {{Name: "shred", Setting: "tool"}, {Name: "shred"}},
	} {
		p := demo(wipe)
		p.Runs = runs
		if _, err := adopted(p, func(p *rtav1.Plugin) { p.Capabilities[1].Requires = []string{"two_person"} }); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
