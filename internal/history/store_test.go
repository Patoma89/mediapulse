package history

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreAddSummaryClearAndAtomicPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	s := &Store{
		path:    path,
		entries: make([]Entry, 0),
	}

	if err := s.Add(Entry{ID: "1", InputBytes: 1000, OutputBytes: 400}); err != nil {
		t.Fatalf("Add 1 failed: %v", err)
	}
	if err := s.Add(Entry{ID: "2", InputBytes: 2000, OutputBytes: 500}); err != nil {
		t.Fatalf("Add 2 failed: %v", err)
	}

	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected no .tmp file left behind, stat err=%v", err)
	}

	sum := s.Summary()
	if sum.TotalJobs != 2 || sum.TotalInputBytes != 3000 || sum.TotalOutputBytes != 900 || sum.TotalSavedBytes != 2100 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if sum.Entries[0].ID != "2" || sum.Entries[1].ID != "1" {
		t.Fatalf("expected newest entry first, got %s then %s", sum.Entries[0].ID, sum.Entries[1].ID)
	}

	reloaded := &Store{path: path, entries: make([]Entry, 0)}
	if err := reloaded.load(); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.Summary().TotalJobs != 2 {
		t.Fatalf("expected 2 reloaded entries, got %d", reloaded.Summary().TotalJobs)
	}

	if err := s.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if s.Summary().TotalJobs != 0 {
		t.Fatalf("expected 0 entries after Clear")
	}
}

func TestStoreMaxEntriesCap(t *testing.T) {
	dir := t.TempDir()
	s := &Store{
		path:    filepath.Join(dir, "history.json"),
		entries: make([]Entry, 0),
	}

	for i := 0; i < maxEntries+15; i++ {
		if err := s.Add(Entry{ID: fmt.Sprintf("e-%d", i), InputBytes: 100, OutputBytes: 50}); err != nil {
			t.Fatalf("Add %d failed: %v", i, err)
		}
	}
	sum := s.Summary()
	if sum.TotalJobs != maxEntries {
		t.Fatalf("expected cap at %d entries, got %d", maxEntries, sum.TotalJobs)
	}
	expectedNewest := fmt.Sprintf("e-%d", maxEntries+14)
	if sum.Entries[0].ID != expectedNewest {
		t.Fatalf("expected newest ID %q, got %q", expectedNewest, sum.Entries[0].ID)
	}
}
