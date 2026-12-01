package streamers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// TikTok has no public API to look a username up, so this is best effort:
// check the format, then read the public profile page. TikTok may block or change
// the page at any time; then the status is "unknown" and an admin confirms by hand.
const (
	TikTokOK       = "ok"       // profile page names this exact account
	TikTokNotFound = "notfound" // TikTok says the account doesn't exist
	TikTokUnknown  = "unknown"  // couldn't tell (blocked / page changed)
	TikTokInvalid  = "invalid"  // not a possible TikTok username
	TikTokManual   = "manual"   // an admin confirmed it by hand
)

var tiktokName = regexp.MustCompile(`^[A-Za-z0-9_.]{2,24}$`)

type TikTokResult struct {
	Username string `json:"username"`
	Status   string `json:"status"`
	Nickname string `json:"nickname,omitempty"`
	Message  string `json:"message,omitempty"`
}

func CleanTikTok(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "www.")
	s = strings.TrimPrefix(s, "tiktok.com/")
	s = strings.TrimPrefix(s, "@")
	if i := strings.IndexAny(s, "/?"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}

func CheckTikTok(ctx context.Context, hc *http.Client, raw string) TikTokResult {
	name := CleanTikTok(raw)
	r := TikTokResult{Username: name}
	if !tiktokName.MatchString(name) || strings.HasSuffix(name, ".") {
		r.Status, r.Message = TikTokInvalid, "Format username TikTok tidak valid (2-24 huruf, angka, _ atau .)"
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// The profile page sits behind an anti-bot challenge, so use TikTok's public oEmbed
	// endpoint: 200 + author for an existing account, 400 when it doesn't exist.
	u := "https://www.tiktok.com/oembed?url=" + url.QueryEscape("https://www.tiktok.com/@"+name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		r.Status, r.Message = TikTokUnknown, err.Error()
		return r
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		r.Status, r.Message = TikTokUnknown, "TikTok tidak bisa dihubungi; cek manual"
		return r
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusOK:
		var oe struct {
			AuthorName string `json:"author_name"`
			AuthorURL  string `json:"author_url"`
			HTML       string `json:"html"`
		}
		if json.Unmarshal(body, &oe) != nil {
			r.Status, r.Message = TikTokUnknown, "Jawaban TikTok tidak terbaca; cek manual"
			return r
		}
		got := strings.ToLower(strings.TrimPrefix(oe.AuthorURL[strings.LastIndex(oe.AuthorURL, "/")+1:], "@"))
		if got != "" && got != name {
			r.Status, r.Message = TikTokUnknown, "TikTok mengembalikan akun lain (@"+got+"); cek manual"
			return r
		}
		r.Status, r.Nickname = TikTokOK, oe.AuthorName
	case http.StatusBadRequest, http.StatusNotFound:
		r.Status, r.Message = TikTokNotFound, "Akun TikTok tidak ditemukan (atau akunnya private)"
	default:
		r.Status, r.Message = TikTokUnknown, "TikTok sedang tidak bisa dicek ("+resp.Status+"); cek manual"
	}
	return r
}
