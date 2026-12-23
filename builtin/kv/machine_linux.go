package kv

import (
	"os"
	"strings"
)

// readMachineID reads machine-id(5). A container's image often has none, and its
// marks are then told apart by the copy's key alone.
func readMachineID() string {
	for _, path := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if data, err := os.ReadFile(path); err == nil {
			if id := strings.TrimSpace(string(data)); id != "" {
				return id
			}
		}
	}
	return ""
}
