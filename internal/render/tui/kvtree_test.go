package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The store's own tree, on the store's own declaration: enter on a key opens its page
// under its whole name, a folder has none to open, and nothing on the way shows a value.
func TestEnterOnAKeyOfTheStoresTreeOpensItsPage(t *testing.T) {
	m, _ := kvModel(t)
	keyLockedStore(t, m)
	value := strings.Repeat("pr0d", 4)
	set := plugin.NewRequest(map[string]any{"key": "prod/api/token", "value": value}, false, false)
	if _, err := capability(t, m, "kv.set").Run(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = pressAll(t, fromCatalogue(t, sized.(Model), "kv.tree"), keyDown)
	onNodeOf(t, m, "", "prod/")
	if label, _ := offeredKey(m, "enter"); label == "show" {
		t.Error("the page of a key is offered on a folder")
	}
	m = pressAll(t, m, keyDown, keyDown)
	onNodeOf(t, m, "", "prod/", "api/", "token")
	if label, _ := offeredKey(m, "enter"); label != "show" {
		t.Errorf("enter on a key is %q", label)
	}
	m = play(t, m, "enter")
	screen := plain(m.View().Content)
	if m.current.ID != "kv.show" || !strings.Contains(screen, "prod/api/token") {
		t.Errorf("enter opened %s:\n%s", m.current.ID, screen)
	}
	if strings.Contains(screen, value) {
		t.Error("the page of a key shows its value")
	}
}
