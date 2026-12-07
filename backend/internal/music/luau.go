package music

import (
	"math"
	"strconv"
	"strings"
)

// Song is one entry of the in-game music list: a track, or all parts cut from one track,
// with their Roblox asset ids in playing order.
type Song struct {
	Title    string   `json:"title"`
	AssetIDs []string `json:"assetIds"`
	TrackIDs []string `json:"trackIds"`
	Parts    int      `json:"parts"`   // how many segments the song was cut into
	Missing  int      `json:"missing"` // segments that are not uploaded yet
	Speed    float64  `json:"speed"`
	GainDB   float64  `json:"gainDb"`
	Seconds  float64  `json:"seconds"`

	key string // source file, only used for grouping
}

// FilterSongsByTrack keeps the songs that contain at least one of the given tracks, so the
// UI can copy the Luau for just the rows the user selected. An empty list means all.
func FilterSongsByTrack(songs []Song, ids []string) []Song {
	if len(ids) == 0 {
		return songs
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	var out []Song
	for _, s := range songs {
		for _, id := range s.TrackIDs {
			if want[id] {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// Complete reports whether every segment of the song has an asset id.
func (s Song) Complete() bool { return s.Missing == 0 && len(s.AssetIDs) > 0 }

// PlaybackSpeed is the value the game should use so the sped-up file plays back at its
// original speed: 1 / speed (x2.4 -> 0.4167).
func (s Song) PlaybackSpeed() float64 { return 1 / s.Speed }

// FormatLuau renders the uploaded songs as Luau table entries, ready to paste into the
// game's music list. Incomplete songs are skipped, because a song missing one segment
// would stop playing halfway through.
func FormatLuau(songs []Song, imageID string) string {
	var b strings.Builder
	for _, s := range songs {
		if !s.Complete() {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("\t{\n")
		b.WriteString("\t\tSongName = " + luaString(s.Title) + ",\n")
		ids := s.AssetIDs
		if len(ids) == 1 {
			b.WriteString("\t\tSoundId = " + luaString("rbxassetid://"+ids[0]) + ",\n")
		} else {
			b.WriteString("\t\tSoundId = " + luaString("rbxassetid://"+strings.Join(ids, ",")) +
				", -- " + strconv.Itoa(len(ids)) + " segmen\n")
		}
		b.WriteString("\t\tImageId = " + luaString("rbxassetid://"+imageID) + ",\n")
		b.WriteString("\t\tPlaybackSpeed = " + formatNumber(s.PlaybackSpeed()) + ",\n")
		b.WriteString("\t},\n")
	}
	return b.String()
}

// luaString quotes a value for Luau, keeping UTF-8 as it is (Go's %q would escape
// non-ASCII into \u sequences Lua does not understand).
func luaString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return `"` + s + `"`
}

// formatNumber trims a float to at most 4 decimals: 0.4166666 -> 0.4167, 0.5 -> 0.5.
func formatNumber(v float64) string {
	r := math.Round(v*10000) / 10000
	return strconv.FormatFloat(r, 'f', -1, 64)
}
