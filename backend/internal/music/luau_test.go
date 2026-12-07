package music

import (
	"strings"
	"testing"
)

// The exact shape the game's music list expects, including the "N segmen" comment and
// PlaybackSpeed derived from the speed the user picked.
func TestFormatLuau(t *testing.T) {
	songs := []Song{{
		Title:    "REMIX LAMPUNG STYLE MUSIK LEPAS PENGHILANG KALAH FULL GACOR",
		AssetIDs: []string{"81261075451976", "135891388914812", "124106982878224"},
		Parts:    3,
		Speed:    2.4,
	}}
	want := "\t{\n" +
		"\t\tSongName = \"REMIX LAMPUNG STYLE MUSIK LEPAS PENGHILANG KALAH FULL GACOR\",\n" +
		"\t\tSoundId = \"rbxassetid://81261075451976,135891388914812,124106982878224\", -- 3 segmen\n" +
		"\t\tImageId = \"rbxassetid://95360008912681\",\n" +
		"\t\tPlaybackSpeed = 0.4167,\n" +
		"\t},\n"
	if got := FormatLuau(songs, "95360008912681"); got != want {
		t.Errorf("hasil:\n%s\nmau:\n%s", got, want)
	}
}

func TestFormatLuauSingleSegmentAndSpeed(t *testing.T) {
	songs := []Song{{Title: "Happier", AssetIDs: []string{"111"}, Parts: 1, Speed: 2}}
	out := FormatLuau(songs, "999")
	if strings.Contains(out, "segmen") {
		t.Errorf("satu segmen tidak boleh dapat komentar: %s", out)
	}
	if !strings.Contains(out, `SoundId = "rbxassetid://111",`) {
		t.Errorf("SoundId salah: %s", out)
	}
	if !strings.Contains(out, "PlaybackSpeed = 0.5,") {
		t.Errorf("PlaybackSpeed x2 harus 0.5: %s", out)
	}
}

func TestFormatLuauSkipsIncomplete(t *testing.T) {
	songs := []Song{
		{Title: "Lengkap", AssetIDs: []string{"1", "2"}, Parts: 2, Speed: 2},
		{Title: "Bolong", AssetIDs: []string{"3"}, Parts: 2, Missing: 1, Speed: 2},
	}
	out := FormatLuau(songs, "999")
	if !strings.Contains(out, "Lengkap") {
		t.Error("lagu lengkap harus ikut")
	}
	if strings.Contains(out, "Bolong") {
		t.Error("lagu yang belum lengkap tidak boleh ikut")
	}
}

// Songs() folds the parts of one split track into a single entry, in playing order, and
// leaves out anything that has no asset yet.
func TestSongsGroupsParts(t *testing.T) {
	st := newTestStore(t)
	add := func(id, title, source string, part, parts int, speed float64, asset string) {
		if err := st.Add(&Track{
			ID: id, Title: title, SourceFile: source, Part: part, PartCount: parts,
			Speed: speed, AssetID: asset, Status: "uploaded",
		}); err != nil {
			t.Fatalf("add %s: %v", id, err)
		}
	}
	// split track: added part 1, 2, 3 like splitTrack does
	add("p1", "Lagu Panjang", "a.webm", 1, 3, 2.4, "AAA")
	add("p2", "Lagu Panjang", "a.webm", 2, 3, 2.4, "BBB")
	add("p3", "Lagu Panjang", "a.webm", 3, 3, 2.4, "CCC")
	// a normal, fully uploaded track
	add("s1", "Lagu Pendek", "b.webm", 0, 0, 2, "DDD")
	// processed but not uploaded yet: must not appear in the output
	add("n1", "Belum Upload", "c.webm", 0, 0, 2, "")

	m := &Manager{store: st}
	songs := m.Songs()
	if len(songs) != 2 {
		t.Fatalf("dapat %d lagu, mau 2: %+v", len(songs), songs)
	}

	short, long := songs[0], songs[1]
	if short.Title != "Lagu Pendek" || len(short.AssetIDs) != 1 || short.AssetIDs[0] != "DDD" {
		t.Errorf("lagu pendek salah: %+v", short)
	}
	if long.Title != "Lagu Panjang" {
		t.Fatalf("lagu kedua = %q", long.Title)
	}
	if got := strings.Join(long.AssetIDs, ","); got != "AAA,BBB,CCC" {
		t.Errorf("urutan segmen = %q, mau AAA,BBB,CCC", got)
	}
	if long.Parts != 3 || long.Missing != 0 || !long.Complete() {
		t.Errorf("lagu panjang: parts=%d missing=%d", long.Parts, long.Missing)
	}

	code := FormatLuau(songs, "IMG")
	if !strings.Contains(code, "rbxassetid://AAA,BBB,CCC") {
		t.Errorf("SoundId gabungan tidak ada:\n%s", code)
	}
	if strings.Contains(code, "Belum Upload") {
		t.Errorf("lagu yang belum diupload ikut masuk:\n%s", code)
	}
}

// A half-uploaded split track stays in the list but is flagged and kept out of the Luau.
func TestSongsIncompletePart(t *testing.T) {
	st := newTestStore(t)
	_ = st.Add(&Track{ID: "p1", Title: "Setengah", SourceFile: "a.webm", Part: 1, PartCount: 2, Speed: 2, AssetID: "AAA"})
	_ = st.Add(&Track{ID: "p2", Title: "Setengah", SourceFile: "a.webm", Part: 2, PartCount: 2, Speed: 2})

	m := &Manager{store: st}
	songs := m.Songs()
	if len(songs) != 1 {
		t.Fatalf("dapat %d lagu, mau 1", len(songs))
	}
	if songs[0].Missing != 1 || songs[0].Complete() {
		t.Errorf("harus dianggap belum lengkap: %+v", songs[0])
	}
	if code := FormatLuau(songs, "IMG"); code != "" {
		t.Errorf("lagu belum lengkap tidak boleh muncul:\n%s", code)
	}
}

// Selecting one row of a split track copies the whole song entry (all its segments).
func TestFilterSongsByTrack(t *testing.T) {
	st := newTestStore(t)
	for i := 1; i <= 3; i++ {
		_ = st.Add(&Track{
			ID: "p" + string(rune('0'+i)), Title: "Panjang", SourceFile: "a.webm",
			Part: i, PartCount: 3, Speed: 2, AssetID: "A" + string(rune('0'+i)),
		})
	}
	_ = st.Add(&Track{ID: "solo", Title: "Sendiri", SourceFile: "b.webm", Speed: 2, AssetID: "B1"})

	m := &Manager{store: st}
	all := m.Songs()
	if len(all) != 2 {
		t.Fatalf("dapat %d lagu, mau 2", len(all))
	}

	// picking part 2 must yield the whole 3-segment song
	got := FilterSongsByTrack(all, []string{"p2"})
	if len(got) != 1 || got[0].Title != "Panjang" {
		t.Fatalf("pilih 1 part harus dapat 1 lagu utuh: %+v", got)
	}
	if len(got[0].AssetIDs) != 3 {
		t.Errorf("segmen = %v, mau 3", got[0].AssetIDs)
	}

	// picking rows from two songs yields both
	if got := FilterSongsByTrack(all, []string{"p1", "solo"}); len(got) != 2 {
		t.Errorf("pilih 2 lagu harus dapat 2, dapat %d", len(got))
	}

	// nothing selected -> everything stays
	if got := FilterSongsByTrack(all, nil); len(got) != 2 {
		t.Errorf("tanpa filter harus dapat 2, dapat %d", len(got))
	}

	// ids that match nothing -> empty
	if got := FilterSongsByTrack(all, []string{"", "tidak-ada"}); len(got) != 0 {
		t.Errorf("id tak dikenal harus kosong, dapat %d", len(got))
	}
}

// A rejected part makes its song incomplete again, so it stays out of the Luau until it
// is uploaded a second time.
func TestRejectedAssetDropped(t *testing.T) {
	st := newTestStore(t)
	_ = st.Add(&Track{ID: "a", Title: "X", SourceFile: "s.webm", Part: 1, PartCount: 2, Speed: 2, AssetID: "AAA", Moderation: "Approved", Status: "uploaded"})
	_ = st.Add(&Track{ID: "b", Title: "X", SourceFile: "s.webm", Part: 2, PartCount: 2, Speed: 2, AssetID: "BBB", Moderation: "Rejected", Status: "uploaded"})

	m := &Manager{store: st}
	songs := m.Songs()
	if len(songs) != 1 {
		t.Fatalf("dapat %d lagu, mau 1", len(songs))
	}
	if len(songs[0].AssetIDs) != 1 || songs[0].AssetIDs[0] != "AAA" {
		t.Errorf("asset ditolak ikut masuk: %v", songs[0].AssetIDs)
	}
	if songs[0].Missing != 1 || songs[0].Complete() {
		t.Errorf("lagu harus dianggap belum lengkap: %+v", songs[0])
	}
	if code := FormatLuau(songs, "IMG"); code != "" {
		t.Errorf("lagu dengan part ditolak tidak boleh masuk Luau:\n%s", code)
	}
}

func TestTrackUploadable(t *testing.T) {
	cases := []struct {
		name string
		tr   Track
		want bool
	}{
		{"baru diproses", Track{Status: "processed"}, true},
		{"gagal upload", Track{Status: "failed"}, true},
		{"sedang upload", Track{Status: "uploading"}, false},
		{"sudah terupload", Track{AssetID: "1", Status: "uploaded", Moderation: "Approved"}, false},
		{"reviewing", Track{AssetID: "1", Status: "uploaded", Moderation: "Reviewing"}, false},
		{"ditolak moderation", Track{AssetID: "1", Status: "uploaded", Moderation: "Rejected"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.tr.Uploadable(); got != c.want {
				t.Errorf("Uploadable = %v, mau %v", got, c.want)
			}
		})
	}
}

func TestFormatLuauEscapesTitle(t *testing.T) {	songs := []Song{{
		Title:    `Lagu "Spesial" — Cahaya Malam\n#1`,
		AssetIDs: []string{"7"}, Parts: 1, Speed: 3,
	}}
	out := FormatLuau(songs, "999")
	if !strings.Contains(out, `SongName = "Lagu \"Spesial\" — Cahaya Malam`) {
		t.Errorf("judul tidak di-escape benar: %s", out)
	}
	if strings.Contains(out, `\u`) {
		t.Errorf("tidak boleh ada escape \\u: %s", out)
	}
	if !strings.Contains(out, "PlaybackSpeed = 0.3333,") {
		t.Errorf("x3 harus 0.3333: %s", out)
	}
}
