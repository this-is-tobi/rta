package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func scanFile(t *testing.T, path string, from int64, bound int, marker string, deadline time.Time) ([]string, int64, int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	next, long, err := scanLines(f, from, bound, []byte(marker), deadline, func(b []byte) { lines = append(lines, string(b)) })
	if err != nil {
		t.Fatal(err)
	}
	return lines, next, long
}

func TestAHalfWrittenLineIsReadOnceItEnds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte("a\nb"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, next, _ := scanFile(t, path, 0, 16, "", time.Time{})
	if !reflect.DeepEqual(lines, []string{"a"}) || next != 2 {
		t.Fatalf("first scan = %q, next %d; want [a], 2", lines, next)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("c\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	lines, next, _ = scanFile(t, path, next, 16, "", time.Time{})
	if !reflect.DeepEqual(lines, []string{"bc"}) || next != 5 {
		t.Fatalf("second scan = %q, next %d; want [bc], 5", lines, next)
	}
}

func TestALineOverTheBoundIsSkippedAndCountedWhenItCouldHoldUsage(t *testing.T) {
	withMarker := `{"usage":` + strings.Repeat("x", 31)
	without := strings.Repeat("y", 40)
	body := withMarker + "\n" + without + "\n" + "ok\n"
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, next, long := scanFile(t, path, 0, 16, `"usage"`, time.Time{})
	if !reflect.DeepEqual(lines, []string{"ok"}) || long != 1 || next != int64(len(body)) {
		t.Fatalf("scan = %q, long %d, next %d; want [ok], 1, %d", lines, long, next, len(body))
	}
}

func TestALongLineStillBeingWrittenWaits(t *testing.T) {
	body := "ok\n" + `{"usage":` + strings.Repeat("z", 40)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, next, long := scanFile(t, path, 0, 16, `"usage"`, time.Time{})
	if !reflect.DeepEqual(lines, []string{"ok"}) || long != 0 || next != 3 {
		t.Fatalf("scan = %q, long %d, next %d; want [ok], 0, 3", lines, long, next)
	}
}

// A few long lines take as long to read as many short ones, so a scan looks
// at the deadline after so many bytes as well as after so many lines.
func TestScanStopsAtTheDeadlineAfterAFewLongLines(t *testing.T) {
	line := strings.Repeat("x", clockBytes) + "\n"
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(strings.Repeat(line, 3)), 0o600); err != nil {
		t.Fatal(err)
	}
	first, next, _ := scanFile(t, path, 0, 2*clockBytes, "", time.Now().Add(-time.Second))
	if len(first) != 1 || next != int64(len(line)) {
		t.Fatalf("a past deadline read %d lines and stopped at %d; want the first line, stopped after it at %d", len(first), next, len(line))
	}
}

func TestScanStopsAtTheDeadlineOnALineBoundary(t *testing.T) {
	var b strings.Builder
	for i := range 600 {
		fmt.Fprintf(&b, "l%03d\n", i)
	}
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	first, next, _ := scanFile(t, path, 0, 64, "", time.Now().Add(-time.Second))
	if len(first) == 0 || len(first) >= 600 || next != int64(len(first)*5) {
		t.Fatalf("a past deadline read %d lines and stopped at %d; want some lines, not all, stopped on a line boundary", len(first), next)
	}
	rest, end, _ := scanFile(t, path, next, 64, "", time.Time{})
	all := append(first, rest...)
	if len(all) != 600 || end != int64(b.Len()) || all[0] != "l000" || all[599] != "l599" {
		t.Fatalf("two scans read %d lines ending at %d; want all 600 once", len(all), end)
	}
}
