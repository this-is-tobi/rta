package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/mcp"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A title is for a screen, and a plugin chooses it. An agent is told what a
// capability does by its summary and description, and a program reads it by its
// ID, so a capability with a title and one without are the same tool and the
// same machine-readable card. Held here because a new field on a declaration is
// the kind of thing a surface picks up by walking the struct.
func TestATitleIsNeitherPublishedToAnAgentNorInTheMachineReadableCard(t *testing.T) {
	const title = "Zebras Everywhere"
	regWith := func(title string) *registry.Registry {
		reg := registry.New()
		if err := reg.Register(plugin.Plugin{
			Name: "demo", Summary: "demo plugin",
			Capabilities: []plugin.Capability{{
				ID: "demo.item.list", Summary: "list items", Title: title, Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
			}},
		}); err != nil {
			t.Fatal(err)
		}
		return reg
	}

	tools := func(reg *registry.Registry) string {
		ctx := context.Background()
		server := mcp.NewServer(reg, "test", mcp.Options{})
		st, ct := sdk.NewInMemoryTransports()
		if _, err := server.Connect(ctx, st, nil); err != nil {
			t.Fatal(err)
		}
		session, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		res, err := session.ListTools(ctx, &sdk.ListToolsParams{})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(res.Tools)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	cli := func(reg *registry.Registry, args ...string) string {
		out, _, err := run(t, reg, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}

	plain, titled := regWith(""), regWith(title)
	for _, surface := range []struct {
		name string
		read func(*registry.Registry) string
	}{
		{"tools/list", tools},
		{"explain -o json", func(r *registry.Registry) string { return cli(r, "explain", "-o", "json") }},
		{"explain card -o json", func(r *registry.Registry) string { return cli(r, "explain", "demo.item.list", "-o", "json") }},
	} {
		want, got := surface.read(plain), surface.read(titled)
		if got != want {
			t.Errorf("%s differs with a title:\n%s\nwithout:\n%s", surface.name, got, want)
		}
		if strings.Contains(got, title) {
			t.Errorf("%s publishes the title:\n%s", surface.name, got)
		}
	}
}
