package sys

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The root of a container run read-only is an overlay that could be written to,
// mounted so that it cannot be: the option is the mount's and not the filesystem's.
func TestTheMountTableSaysWhatCannotBeWrittenTo(t *testing.T) {
	table := filepath.Join(t.TempDir(), "mountinfo")
	lines := []string{
		"600 500 0:52 / / ro,relatime - overlay overlay rw,lowerdir=/l,upperdir=/u,workdir=/w",
		"601 600 254:1 / /data rw,relatime - ext4 /dev/vda1 rw,errors=remount-ro",
		"602 600 7:0 / /mnt/installer ro,relatime - iso9660 /dev/loop0 ro,nojoliet",
	}
	if err := os.WriteFile(table, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOST_PROC_MOUNTINFO", table)
	parts, err := listMounts(context.Background(), true)
	if err != nil || len(parts) != len(lines) {
		t.Fatalf("mounts = %+v, %v, want the three of the table", parts, err)
	}
	for i, want := range []string{"read-only", "", "read-only"} {
		if got, never := neverFills(parts[i]); got != want || never != (want != "") {
			t.Errorf("%s with the options %v is %q, want %q", parts[i].Mountpoint, parts[i].Opts, got, want)
		}
	}
}
