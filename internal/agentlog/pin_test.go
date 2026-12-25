package agentlog

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/seal"
)

// The stamp of a connection is a digest anybody can take, so the record holds what its own
// key makes of it: a copy of the record is no list to hold a guess against.
func TestTheRecordHoldsNoStampThatCanBeTriedFor(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	digest := sha256.Sum256([]byte("the connection"))
	stamp := hex.EncodeToString(digest[:])
	for range 2 {
		if err := Append(Entry{Cap: "kv.get", Outcome: Refused, Auth: Blocked, Pin: stamp}); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), stamp) {
		t.Errorf("the record holds the stamp itself: %s", raw)
	}
	key, err := seal.Key(keyFile, false)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Read(2)
	if err != nil {
		t.Fatal(err)
	}
	if bare := seal.MAC(key, []byte(stamp)); rows[0].Pin == bare {
		t.Error("the key makes the same of a stamp as of any other bytes")
	}
	for _, row := range rows {
		if same, err := row.Pinned(stamp); !same || err != nil {
			t.Errorf("row %d does not hold the stamp it was written with: %v", row.Seq, err)
		}
		if same, err := row.Pinned(strings.Repeat("0", 64)); same || err != nil {
			t.Errorf("row %d holds another stamp: %v", row.Seq, err)
		}
		if same, _ := row.Pinned(""); same {
			t.Errorf("row %d holds no stamp", row.Seq)
		}
	}
	if rep, err := Verify(); err != nil || rep.Broken != 0 {
		t.Errorf("the record does not verify: %+v, %v", rep, err)
	}
}

// Without the key there is no telling, which is not a stamp that differs.
func TestAStampIsNotComparedWithoutTheKey(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := Append(Entry{Cap: "kv.get", Pin: "stamp"}); err != nil {
		t.Fatal(err)
	}
	rows, err := Read(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(seal.Path(keyFile)); err != nil {
		t.Fatal(err)
	}
	if same, err := rows[0].Pinned("stamp"); same || err == nil {
		t.Errorf("a stamp was compared without the key: %v, %v", same, err)
	}
	if _, err := os.Stat(seal.Path(keyFile)); !os.IsNotExist(err) {
		t.Errorf("reading a row made a key: %v", err)
	}
	if none, err := (Entry{}).Pinned(""); !none || err != nil {
		t.Errorf("a row with no stamp and no stamp now: %v, %v", none, err)
	}
}
