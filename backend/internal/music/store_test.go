package music

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := OpenStore(filepath.Join(t.TempDir(), "tracks.json"))
	if err != nil {
		t.Fatalf("buka store: %v", err)
	}
	return st
}

// Deleting one part of a split track renumbers the rest; a single survivor becomes a
// normal track again instead of claiming "Part 2/3" on its own.
func TestStoreRenumberAfterDelete(t *testing.T) {
	st := newTestStore(t)
	for i := 1; i <= 3; i++ {
		id := string(rune('a' + i - 1))
		if err := st.Add(&Track{ID: id, Title: "lagu", SourceFile: "src.webm", Part: i, PartCount: 3}); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}

	if _, ok := st.Remove("b"); !ok {
		t.Fatal("b tidak terhapus")
	}
	a, _ := st.Get("a")
	c, _ := st.Get("c")
	if a.Part != 1 || a.PartCount != 2 {
		t.Errorf("a = %d/%d, mau 1/2", a.Part, a.PartCount)
	}
	if c.Part != 2 || c.PartCount != 2 {
		t.Errorf("c = %d/%d, mau 2/2", c.Part, c.PartCount)
	}

	if _, ok := st.Remove("a"); !ok {
		t.Fatal("a tidak terhapus")
	}
	c, _ = st.Get("c")
	if c.Part != 0 || c.PartCount != 0 {
		t.Errorf("c = %d/%d, mau 0/0 (lagu biasa lagi)", c.Part, c.PartCount)
	}
}

// The list is newest first, but parts of one track still read 1, 2, 3 top-down.
func TestStoreListKeepsPartOrder(t *testing.T) {
	st := newTestStore(t)
	for i := 1; i <= 3; i++ {
		if err := st.Add(&Track{ID: "p" + string(rune('0'+i)), SourceFile: "src.webm", Part: i, PartCount: 3}); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	list := st.List()
	if len(list) != 3 {
		t.Fatalf("dapat %d baris, mau 3", len(list))
	}
	for i, tk := range list {
		if tk.Part != i+1 {
			t.Errorf("baris %d = Part %d, mau %d", i, tk.Part, i+1)
		}
	}
}

// A list written by an older build (a lone part still saying 2/3) is fixed on load.
func TestNormalizePartsFixesLoneSurvivor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tracks.json")
	stale := `[{"id":"x","title":"lagu","sourceFile":"s.webm","part":2,"partCount":3,"status":"processed"}]`
	if err := os.WriteFile(path, []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(path)
	if err != nil {
		t.Fatalf("buka store: %v", err)
	}
	st.NormalizeParts()
	tk, ok := st.Get("x")
	if !ok {
		t.Fatal("track hilang")
	}
	if tk.Part != 0 || tk.PartCount != 0 {
		t.Errorf("part = %d/%d, mau 0/0", tk.Part, tk.PartCount)
	}
}
