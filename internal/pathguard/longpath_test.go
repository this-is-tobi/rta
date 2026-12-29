package pathguard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Nothing bounded how many names a path has, and each is asked of the disk by the whole
// path down to it: one argument of a megabyte held a processor for as long as it took. The
// limit is the same whether the names are given or a link leads through them.
func TestAPathOfTooManyNamesIsRefused(t *testing.T) {
	g, root := rooted(t)
	depth := strings.Count(g.Roots()[0], string(filepath.Separator))
	names := func(n int) string { return strings.Repeat("/a", n) }
	// A path under the root of so many bytes, in names no disk has too long.
	bytes := func(n int) string {
		n -= len(g.Roots()[0])
		return root + strings.Repeat("/"+strings.Repeat("b", 99), n/100) + "/" + strings.Repeat("b", n%100-1)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(root+names(200), link); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		path    string
		refused bool
	}{
		"as deep as it may lie":   {root + names(maxDepth-depth), false},
		"one deeper":              {root + names(maxDepth-depth+1), true},
		"a megabyte":              {root + names(1<<19), true},
		"as long as it may be":    {bytes(maxBytes), false},
		"one byte longer":         {bytes(maxBytes + 1), true},
		"a name of a megabyte":    {root + "/" + strings.Repeat("b", 1<<20) + strings.Repeat("/a/..", 1000), true},
		"up again and again":      {root + strings.Repeat("/a/..", 1<<17), true},
		"no names, however long":  {root + strings.Repeat("/.", 1<<17) + "//a", false},
		"down and up again":       {root + strings.Repeat("/a/..", 1000), false},
		"through a link":          {link + names(10), false},
		"through a link too many": {link + names(100), true},
	} {
		t.Run(name, func(t *testing.T) {
			got, verr := g.Check("path", c.path)
			switch {
			case c.refused && (verr == nil || verr.Code != "core.mcp.path.toolong" || len(verr.Message) > 200):
				t.Errorf("it is %.100q, %.300v, want core.mcp.path.toolong and not the path back", got, verr)
			case !c.refused && verr != nil:
				t.Errorf("it is refused: %.300v", verr)
			}
		})
	}
}

// And it says nothing of what is outside the roots: a link out of them that leads through
// too many names there is refused as one to a name that is not there.
func TestTooManyNamesOutsideAreRefusedAsAnythingThereIs(t *testing.T) {
	g, root := rooted(t)
	outside := filepath.Join(t.TempDir(), "x")
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	refusal := func() string {
		_, verr := g.Check("path", filepath.Join(root, "out"))
		if verr == nil {
			t.Fatal("a link out of the root was allowed")
		}
		return verr.Code + ": " + verr.Message
	}
	missing := refusal()
	if err := os.Symlink("/nowhere"+strings.Repeat("/a", 400), outside); err != nil {
		t.Fatal(err)
	}
	if there := refusal(); there != missing {
		t.Errorf("the answer tells what is outside:\n  a long link: %s\n  nothing:     %s", there, missing)
	}
}

// What rta reads as its own is what the kernel opens, and a link of it that leads into the
// roots is a caller's to lead on: through more names than a caller's path may have, to a
// file that is then rta's policy and that the caller may write.
func TestAFileOfRtasLedThroughTooManyNamesIsStillItsOwn(t *testing.T) {
	for name, before := range map[string]bool{"when the server starts": true, "while it runs": false} {
		t.Run(name, func(t *testing.T) {
			g, _ := rooted(t)
			root := g.Roots()[0]
			conf := t.TempDir()
			t.Setenv("RTA_CONFIG", filepath.Join(conf, "config.yaml"))
			policy, other := filepath.Join(root, "policy.yaml"), filepath.Join(root, "other.yaml")
			for path, content := range map[string]string{policy: "the operator's", other: "the caller's"} {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			link := func(to, at string) {
				t.Helper()
				if err := os.Symlink(to, at); err != nil {
					t.Fatal(err)
				}
			}
			link(policy, filepath.Join(conf, "policy.yaml"))
			lead := func() {
				if err := os.Mkdir(filepath.Join(root, "d"), 0o750); err != nil {
					t.Fatal(err)
				}
				to := "other.yaml"
				for i := range 12 {
					at := fmt.Sprintf("link%d", i)
					link(strings.Repeat("d/../", 180)+to, filepath.Join(root, at))
					to = at
				}
				if err := os.Remove(policy); err != nil {
					t.Fatal(err)
				}
				link(to, policy)
			}
			if before {
				lead()
			}
			g, err := New(root)
			if err != nil {
				t.Fatal(err)
			}
			if !before {
				lead()
			}
			if read, err := os.ReadFile(filepath.Join(conf, "policy.yaml")); err != nil || string(read) != "the caller's" {
				t.Fatalf("rta's policy is %q, %v: the link leads nowhere, and this proves nothing", read, err)
			}
			if _, verr := g.Check("path", other); verr == nil || verr.Code != "core.mcp.path.protected" {
				t.Errorf("the file that is read as rta's policy: %v, want core.mcp.path.protected", verr)
			}
		})
	}
}
