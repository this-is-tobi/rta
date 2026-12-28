package app

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
)

func primaryRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.Register(plugin.Plugin{
		Name: "mint", Summary: "makes a value",
		Capabilities: []plugin.Capability{{
			ID: "mint.key.make", Summary: "make a key", Safety: plugin.Read,
			Primary: "key",
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.KeyValue{Pairs: []view.Pair{
					{Key: "key", Value: "k-1234"}, {Key: "strength", Value: "256 bits"},
				}}, nil
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// The tests' stdout is a buffer, which is what a pipe is to the renderer: the
// answer is the value alone, what else it says is on stderr, and the structured
// formats are what they were.
func TestACommandWithAPrimaryValueWritesItAloneToAPipe(t *testing.T) {
	reg := primaryRegistry(t)
	out, errOut, err := run(t, reg, "mint", "key", "make")
	if err != nil {
		t.Fatal(err)
	}
	if out != "k-1234\n" {
		t.Errorf("stdout is %q, want the value and a newline", out)
	}
	if !strings.Contains(errOut, "# strength: 256 bits") {
		t.Errorf("stderr is %q, want what else the answer says", errOut)
	}

	out, _, err = run(t, reg, "mint", "key", "make", "-o", "json")
	if err != nil || !strings.Contains(out, `"strength"`) || !strings.Contains(out, `"type": "keyvalue"`) {
		t.Errorf("-o json is %q (%v), want the whole view", out, err)
	}
}

// A value that is not text arrives from a plugin with its odd bytes replaced and a warning
// beside it. Written alone, there is no beside: a script kept a password that is not the one
// stored, on exit 0.
func TestAValueThatLostACharacterIsNotWrittenAlone(t *testing.T) {
	stored := view.KeyValue{Pairs: []view.Pair{{Key: "key", Value: "k-\xe9"}, {Key: "owner", Value: "ana"}}}
	reg := func(v view.View) *registry.Registry {
		reg := registry.New()
		if err := reg.Register(plugin.Plugin{Name: "mint", Summary: "makes a value", Capabilities: []plugin.Capability{{
			ID: "mint.key.get", Summary: "get a key", Safety: plugin.Read, Primary: "key",
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return wire.ViewFromProto(wire.ViewToProto(v)), nil
			},
		}}}); err != nil {
			t.Fatal(err)
		}
		return reg
	}
	out, errOut, err := run(t, reg(stored), "mint", "key", "get")
	if err == nil || out != "" || !strings.Contains(errOut, "key holds bytes that are not text") {
		t.Errorf("a pipe was handed %q (%v), and stderr says %q", out, err, errOut)
	}
	if strings.Contains(errOut, "k-") {
		t.Errorf("the refusal repeats the value: %q", errOut)
	}
	// Whole, it says so beside it, and what was lost elsewhere is not the value's.
	out, _, err = run(t, reg(stored), "mint", "key", "get", "-o", "json")
	if err != nil || !strings.Contains(out, view.CodeNotText) {
		t.Errorf("-o json is %q (%v), want the answer and its warning", out, err)
	}
	stored.Pairs[0].Value, stored.Pairs[1].Value = "k-1", "an\xe9"
	if out, _, err = run(t, reg(stored), "mint", "key", "get"); err != nil || out != "k-1\n" {
		t.Errorf("a pipe was handed %q (%v), want the value", out, err)
	}
	// A value that holds that character is whole.
	stored.Pairs[0].Value, stored.Pairs[1].Value = "k-\ufffd", "ana"
	if out, _, err = run(t, reg(stored), "mint", "key", "get"); err != nil || out != "k-\ufffd\n" {
		t.Errorf("a pipe was handed %q (%v), want the value as it is stored", out, err)
	}
}

// A handler whose answer is a value as it is stored refuses where a program would be
// handed another one, so it is told who reads it, and whether the format holds it whole.
func TestAHandlerIsToldThatAProgramReadsItsAnswer(t *testing.T) {
	var program, exact bool
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "mint", Summary: "makes a value", Capabilities: []plugin.Capability{{
		ID: "mint.key.get", Summary: "get a key", Safety: plugin.Read,
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			program, exact = req.ReadByProgram()
			return view.Text{Body: "k-1"}, nil
		},
	}}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		format                   string
		screen                   bool
		wantProgram, wantExactly bool
	}{
		{"pretty", false, true, false}, {"pretty", true, false, false},
		{"json", false, true, true}, {"json", true, true, true},
		{"yaml", true, true, false}, {"csv", true, true, false}, {"md", true, true, false},
	} {
		t.Run(tc.format, func(t *testing.T) {
			if tc.screen {
				onATerminal(t)
			}
			if _, _, err := run(t, reg, "mint", "key", "get", "-o", tc.format); err != nil {
				t.Fatal(err)
			}
			if program != tc.wantProgram || exact != tc.wantExactly {
				t.Errorf("on a terminal %v: a program reads it %v, exactly %v; want %v, %v",
					tc.screen, program, exact, tc.wantProgram, tc.wantExactly)
			}
		})
	}
}
