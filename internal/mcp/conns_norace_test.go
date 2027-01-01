//go:build !race

package mcp

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// heapHeld is what is live on the heap.
func heapHeld() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// The chart gives a pod 256 MiB, and nobody has to have a credential to open a connection
// to it. What strangers left unfinished was held for as long as the request could take to
// arrive: headers of a megabyte each, and as much of a call to the operator channel before
// its signature was looked at.
func TestStrangersDoNotFillTheMemory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("RTA_CONFIG", "")
	var headers strings.Builder
	headers.WriteString("POST /operator/v1/call HTTP/1.1\r\nHost: localhost\r\nContent-Length: 1048576\r\n")
	for i := range 480 {
		fmt.Fprintf(&headers, "X-%03d: %s\r\n", i, strings.Repeat("v", 50))
	}
	headers.WriteString("\r\n")
	for what, head := range map[string]string{
		"headers that do not end": "POST / HTTP/1.1\r\nHost: localhost\r\nX-A: ",
		"bodies that do not end":  headers.String(),
	} {
		t.Run(what, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			_, roster := enrolled(t, "tobi")
			addr := startOperatorRemote(t, roster)
			before := heapHeld()
			filler := bytes.Repeat([]byte("a"), 1000<<10)
			var wg sync.WaitGroup
			for range maxConns + 50 {
				c, err := net.Dial("tcp", addr)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = c.Close() })
				wg.Go(func() {
					// Refused where it is longer than what the server takes, which is the point.
					_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
					_, _ = io.WriteString(c, head)
					_, _ = c.Write(filler)
				})
			}
			wg.Wait()
			time.Sleep(200 * time.Millisecond)
			if held := heapHeld() - before; held > 80<<20 {
				t.Errorf("%d connections with no credential hold %d MiB", maxConns+50, held>>20)
			}
		})
	}
}
