package music

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Roblox refuses a displayName longer than 50 characters, so the generated name must
// never exceed it, whatever the title looks like.
func TestDisplayNameFitsRoblox(t *testing.T) {
	long := strings.Repeat("A", 120)

	t.Run("judul panjang tanpa spasi dipotong keras", func(t *testing.T) {
		got := displayNameOf("id", Track{Title: long, File: "x.mp3"})
		if n := utf8.RuneCountInString(got); n != displayNameMax {
			t.Errorf("panjang %d, mau %d: %q", n, displayNameMax, got)
		}
	})

	// The real case: a long YouTube title must not end on half a word.
	t.Run("dipotong di batas kata", func(t *testing.T) {
		tr := Track{
			Title:  "DJ SOUND DONGHUA V19 - KAUN TUJHE ARIJITA FULL BASS VIRAL TIKTOK",
			File:   "x.mp3",
			Part:   1,
			PartCount: 5,
		}
		got := displayNameOf("id", tr)
		if n := utf8.RuneCountInString(got); n > displayNameMax {
			t.Errorf("panjang %d, maksimal %d: %q", n, displayNameMax, got)
		}
		if !strings.HasSuffix(got, " (Part 1/5)") {
			t.Errorf("penanda part hilang: %q", got)
		}
		if strings.Contains(got, "ARIJI") {
			t.Errorf("kata terpotong di tengah: %q", got)
		}
		want := "DJ SOUND DONGHUA V19 - KAUN TUJHE (Part 1/5)"
		if got != want {
			t.Errorf("dapat %q, mau %q", got, want)
		}
	})

	t.Run("penanda part tetap utuh", func(t *testing.T) {
		got := displayNameOf("id", Track{Title: long, File: "x.mp3", Part: 2, PartCount: 3})
		if n := utf8.RuneCountInString(got); n > displayNameMax {
			t.Errorf("panjang %d, maksimal %d: %q", n, displayNameMax, got)
		}
		if !strings.HasSuffix(got, " (Part 2/3)") {
			t.Errorf("penanda part hilang: %q", got)
		}
	})

	t.Run("judul pendek dibiarkan", func(t *testing.T) {
		got := displayNameOf("id", Track{Title: "Happier", File: "x.mp3"})
		if got != "Happier" {
			t.Errorf("dapat %q, mau Happier", got)
		}
	})

	t.Run("emoji tidak terpotong di tengah", func(t *testing.T) {
		got := displayNameOf("id", Track{Title: strings.Repeat("🎵", 60), File: "x.mp3"})
		if !utf8.ValidString(got) {
			t.Errorf("bukan UTF-8 valid: %q", got)
		}
		if n := utf8.RuneCountInString(got); n > displayNameMax {
			t.Errorf("panjang %d, maksimal %d", n, displayNameMax)
		}
	})

	t.Run("judul kosong", func(t *testing.T) {
		got := displayNameOf("id", Track{Title: "   ", File: "abc.mp3"})
		if got != "abc" {
			t.Errorf("dapat %q, mau abc", got)
		}
	})
}
