package music

import "testing"

// The exact paste from the dashboard: a numbered list with ?si= tracking params.
func TestCleanLinksNumberedList(t *testing.T) {
	paste := "1. https://youtu.be/E38yeZhzt10?si=hs6r2_3h7HTAPk22\n" +
		"2. https://youtu.be/r-6570POcTg?si=13B5rzZpg-MvN1qe\n" +
		"3. https://youtu.be/GHkLPrCMmCY?si=JIni1VnN398ghv7k\n"
	got := CleanLinks([]string{paste})
	want := []string{
		"https://youtu.be/E38yeZhzt10?si=hs6r2_3h7HTAPk22",
		"https://youtu.be/r-6570POcTg?si=13B5rzZpg-MvN1qe",
		"https://youtu.be/GHkLPrCMmCY?si=JIni1VnN398ghv7k",
	}
	if len(got) != len(want) {
		t.Fatalf("dapat %d link, mau %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("link %d = %q, mau %q", i, got[i], want[i])
		}
	}
}

func TestCleanLinksVariants(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"comma", []string{"https://a.com/x,https://b.com/y"}, []string{"https://a.com/x", "https://b.com/y"}},
		{"comma + spasi", []string{"https://a.com/x , https://b.com/y"}, []string{"https://a.com/x", "https://b.com/y"}},
		{"bullet", []string{"- https://a.com/x\n• https://b.com/y"}, []string{"https://a.com/x", "https://b.com/y"}},
		{"hash", []string{"#1 https://a.com/x"}, []string{"https://a.com/x"}},
		{"paren numbering", []string{"1) https://a.com/x\n2) https://b.com/y"}, []string{"https://a.com/x", "https://b.com/y"}},
		{"bare host", []string{"youtu.be/abc123"}, []string{"https://youtu.be/abc123"}},
		{"bare host bulet", []string{"- youtu.be/abc123"}, []string{"https://youtu.be/abc123"}},
		{"prose", []string{"ini lagunya: https://a.com/x ya"}, []string{"https://a.com/x"}},
		{"titik di akhir", []string{"https://a.com/x."}, []string{"https://a.com/x"}},
		{"dalam kurung", []string{"(https://a.com/x)"}, []string{"https://a.com/x"}},
		{
			"video sama, param beda",
			[]string{"https://youtu.be/abc?si=1\nhttps://www.youtube.com/watch?v=abc&si=2"},
			[]string{"https://youtu.be/abc?si=1"},
		},
		{
			"shorts = watch",
			[]string{"https://www.youtube.com/shorts/abc\nhttps://youtu.be/abc"},
			[]string{"https://www.youtube.com/shorts/abc"},
		},
		{"kosong", []string{"  \n , ,\n"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := CleanLinks(c.in)
			if len(got) != len(c.want) {
				t.Fatalf("dapat %v, mau %v", got, c.want)
			}
			for i := range c.want {
				if got[i] != c.want[i] {
					t.Errorf("link %d = %q, mau %q", i, got[i], c.want[i])
				}
			}
		})
	}
}
