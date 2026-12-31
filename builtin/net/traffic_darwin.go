package net

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// readTrafficHere asks nettop, which macOS ships and which reads the kernel's own statistics
// of every account's sockets: what gives them to a program is private to Apple's. Loopback is
// left out by naming the other two kinds of interface, "undefined" being the tunnels of a VPN.
func readTrafficHere(ctx context.Context, every time.Duration) (before, after reading, err error) {
	seconds := max(int(every/time.Second), 1)
	ctx, cancel := context.WithTimeout(ctx, every+10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/nettop", "-L", "2", "-s", strconv.Itoa(seconds), "-n", "-x",
		"-t", "external", "-t", "undefined", "-J", "interface,state,bytes_in,bytes_out")
	cmd.Env = []string{"LC_ALL=C"}
	// An input that is open and says nothing. It waits for a key while it measures, and at the
	// end of its input, which /dev/null is from the start, it asks again at once: most of a
	// core for as long as it runs, in place of a few hundredths of one.
	quiet, err := cmd.StdinPipe()
	if err != nil {
		return reading{}, reading{}, fmt.Errorf("nettop: %w", err)
	}
	defer func() { _ = quiet.Close() }()
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return reading{}, reading{}, fmt.Errorf("nettop: %w", err)
	}
	all, err := parseNettop(string(out))
	if err != nil {
		return reading{}, reading{}, err
	}
	return all[0], all[1], nil
}
