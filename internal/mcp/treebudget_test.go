package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/pathguard"
)

// A directory larger than a result may hold is shown as far down as one holds: the
// budget the bridge hands a call is the one it cuts and refuses by.
func TestADirectoryTooLargeForAResultIsShownAsFarDownAsFits(t *testing.T) {
	root := t.TempDir()
	long := strings.Repeat("n", 120)
	for i := range 20 {
		dir := filepath.Join(root, fmt.Sprintf("area-%02d", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := range 40 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%02d", long, j)), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := pathguard.New(root)
	if err != nil {
		t.Fatal(err)
	}
	s := connectWithData(t, reg, Options{Paths: guard})
	res := callTool(t, s, "fs_tree", map[string]any{"path": root, "depth": 4, "limit": 500})
	text := res.Content[0].(*sdk.TextContent).Text
	if res.IsError || len(text) > maxResultBytes {
		t.Fatalf("a %d byte result, error %v, want one within %d: %.300s", len(text), res.IsError, maxResultBytes, text)
	}
	for _, want := range []string{`"40 entries"`, `"area-19/"`, "core.mcp.result.cut", "showing 1 level of the tree"} {
		if !strings.Contains(text, want) {
			t.Errorf("the answer does not say %s: %.600s", want, text)
		}
	}
}
