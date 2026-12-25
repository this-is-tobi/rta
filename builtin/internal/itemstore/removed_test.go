package itemstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func removedAt(id int, at time.Time, movedUpFrom ...int) Removed {
	return Removed{Item: Item{ID: id, Title: "gone", MovedUpFrom: movedUpFrom}, RemovedAt: at}
}

func removedIDs(s Store) []int {
	var out []int
	for _, r := range s.Removed {
		out = append(out, r.ID)
	}
	return out
}

// saved writes s and reads it back, which is what the next command finds.
func saved(t *testing.T, s Store) Store {
	t.Helper()
	if err := Save("probe.json", "probe", s); err != nil {
		t.Fatal(err)
	}
	back, err := Load("probe.json", "probe")
	if err != nil {
		t.Fatal(err)
	}
	return back
}

// A removed item is dropped by the write that finds it older than it is kept
// for, and by no read: a listing that forgot what it was asked to list would
// change the file under somebody who only looked.
func TestAnOldRemovalIsDroppedByAWriteAndNeverByARead(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	now := time.Now()
	s := Store{NextID: 4, Items: []Item{{ID: 1, Title: "live"}}, Removed: []Removed{
		removedAt(2, now.Add(-RemovedKept-time.Minute)),
		removedAt(3, now.Add(-RemovedKept+time.Minute)),
	}}
	path := filepath.Join(os.Getenv("RTA_DATA_DIR"), "probe.json")
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	read, err := Load("probe.json", "probe")
	if err != nil {
		t.Fatal(err)
	}
	if got := removedIDs(read); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("a read lists %v, want both: what is still in the file is what it says", got)
	}
	if after, _ := os.ReadFile(path); string(after) != string(raw) {
		t.Error("a read changed the file")
	}

	if got := removedIDs(saved(t, read)); !slices.Equal(got, []int{3}) {
		t.Errorf("after a write %v are kept, want the one that is not yet old", got)
	}
}

// However many are removed inside the time they are kept, only so many are: the
// oldest go first.
func TestOnlySoManyRemovedItemsAreKeptTheNewest(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	now := time.Now()
	s := Store{}
	for id := 1; id <= MaxRemoved+3; id++ {
		s.Removed = append(s.Removed, removedAt(id, now))
	}
	got := removedIDs(saved(t, s))
	if len(got) != MaxRemoved || got[0] != 4 || got[len(got)-1] != MaxRemoved+3 {
		t.Errorf("%d are kept, from %d to %d, want the last %d", len(got), got[0], got[len(got)-1], MaxRemoved)
	}
}

// What an item was moved up from is forgotten with the item it names: that one
// can never be put back, and the list would grow with every removal above it.
func TestWhatIsNoLongerKeptIsForgottenByWhatItLeftBehind(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	now := time.Now()
	s := saved(t, Store{
		Items: []Item{{ID: 5, MovedUpFrom: []int{4, 3, 2}}, {ID: 6, MovedUpFrom: []int{3}}},
		Removed: []Removed{
			removedAt(3, now.Add(-2*RemovedKept)), removedAt(2, now), removedAt(4, now, 3, 2),
		},
	})
	if got := s.Items[0].MovedUpFrom; !slices.Equal(got, []int{4, 2}) {
		t.Errorf("item 5 was moved up from %v, want 4 and 2: 3 is gone", got)
	}
	if got := s.Items[1].MovedUpFrom; len(got) != 0 {
		t.Errorf("item 6 was moved up from %v, want nothing left", got)
	}
	if got := s.Removed[1].MovedUpFrom; !slices.Equal(got, []int{2}) {
		t.Errorf("removed item 4 was moved up from %v, want 2", got)
	}
}

// A store with nothing removed is written as it was before anything was kept.
func TestAStoreWithNothingRemovedSaysNothingOfIt(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	saved(t, Store{NextID: 2, Items: []Item{{ID: 1, Title: "live"}}})
	raw, err := os.ReadFile(filepath.Join(os.Getenv("RTA_DATA_DIR"), "probe.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, there := fields["removed"]; there || len(fields) != 2 {
		t.Errorf("the file holds %s", raw)
	}
}

// An rta that has never heard of a removed item reads the file, and writes it
// without the ones it does not know: they are lost, and no live item is, nor one
// left under a parent that is not there.
func TestAnOlderBuildReadsAndWritesTheStoreAndLosesNoLiveItem(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	path := filepath.Join(os.Getenv("RTA_DATA_DIR"), "probe.json")
	saved(t, Store{NextID: 4,
		Items:   []Item{{ID: 1, Title: "top"}, {ID: 3, Title: "moved up", Parent: 1, MovedUpFrom: []int{2}}},
		Removed: []Removed{{Item: Item{ID: 2, Title: "gone", Parent: 1}, RemovedAt: time.Now()}},
	})

	var old struct {
		NextID int `json:"nextId"`
		Items  []struct {
			ID     int    `json:"id"`
			Title  string `json:"title"`
			Parent int    `json:"parent,omitempty"`
		} `json:"items"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatalf("an older build cannot read the file: %v", err)
	}
	if raw, err = json.Marshal(old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Load("probe.json", "probe")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Items) != 2 || s.Items[1].Title != "moved up" || s.Items[1].Parent != 1 || s.NextID != 4 {
		t.Errorf("after an older build wrote it: %+v", s)
	}
	if len(s.Removed) != 0 {
		t.Errorf("an older build kept what it does not know: %+v", s.Removed)
	}
}
