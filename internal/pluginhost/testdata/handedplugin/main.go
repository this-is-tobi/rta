// Command handedplugin is a plugin that says which files it was started with beside
// its connection and the three that every program has: in its answer, with what the one
// it is told to read holds, and in the file `starts` of its TMPDIR, a line for each start.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

// handed is the numbers of the descriptors that whoever started this program left open
// for it. What Go opens itself closes in what it starts, and so tells itself apart.
func handed() string {
	var open []string
	for fd := 4; fd < 2048; fd++ {
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil && flags&unix.FD_CLOEXEC == 0 {
			open = append(open, fmt.Sprint(fd))
		}
	}
	return strings.Join(open, " ")
}

func main() {
	with := handed()
	starts, err := os.OpenFile(filepath.Join(os.TempDir(), "starts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = fmt.Fprintf(starts, "%s;", with)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = starts.Close()
	sdk.Serve(plugin.Plugin{
		Name:    "handed",
		Summary: "says which files it was started with",
		Capabilities: []plugin.Capability{{
			ID: "handed.read", Summary: "read a file", Safety: plugin.Read, Idempotent: true,
			Inputs: []plugin.Field{{Name: "file", Type: plugin.Path, Local: true, Required: true, Help: "file"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				content, err := os.ReadFile(req.String("file"))
				if err != nil {
					return nil, err
				}
				return view.Text{Body: fmt.Sprintf("read %q, started with %q", content, with)}, nil
			},
		}},
	})
}
