package streamers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Announcement identifies a single guild's message for a TikTok session.
type Announcement struct {
	GuildID   string `json:"guildId"`
	ChannelID string `json:"channelId"`
	MessageID string `json:"messageId"`
}

type LiveState struct {
	Announcements []Announcement `json:"announcements,omitempty"`
	Live          bool           `json:"live"`
	RoomID        string         `json:"roomId,omitempty"`
	Title         string         `json:"title,omitempty"`
	StartedAt     time.Time      `json:"startedAt,omitempty"`
	EndedAt       time.Time      `json:"endedAt,omitempty"`
	Viewers       int            `json:"viewers,omitempty"`
	MessageID     string         `json:"messageId,omitempty"` // Discord announcement (edited when the live ends)
	ChannelID     string         `json:"channelId,omitempty"`
	CheckedAt     time.Time      `json:"checkedAt,omitempty"`
	Error         string         `json:"error,omitempty"`
}

type LiveInfo struct {
	Live      bool
	RoomID    string
	Title     string
	Cover     string
	Nickname  string
	Avatar    string
	StartedAt time.Time
	Viewers   int
}

var ErrTikTokUser = errors.New("akun TikTok tidak ditemukan")

// CheckLive asks TikTok's public (unofficial) live endpoint whether @name is live now.
// Room status 2 = live, 4 = ended. The endpoint may change or be blocked by TikTok.
func CheckLive(ctx context.Context, hc *http.Client, name string) (LiveInfo, error) {
	var info LiveInfo
	name = CleanTikTok(name)
	if !tiktokName.MatchString(name) {
		return info, ErrTikTokUser
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	q := url.Values{"aid": {"1988"}, "sourceType": {"54"}, "uniqueId": {name}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.tiktok.com/api-live/user/room/?"+q.Encode(), nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != http.StatusOK {
		return info, errors.New("tiktok live " + resp.Status)
	}
	var res struct {
		Message    string `json:"message"`
		StatusCode int    `json:"statusCode"`
		Data       *struct {
			User struct {
				Nickname    string `json:"nickname"`
				AvatarThumb string `json:"avatarThumb"`
				RoomID      string `json:"roomId"`
				Status      int    `json:"status"`
			} `json:"user"`
			LiveRoom struct {
				Title     string `json:"title"`
				CoverURL  string `json:"coverUrl"`
				StartTime int64  `json:"startTime"`
				Status    int    `json:"status"`
				Stats     struct {
					UserCount int `json:"userCount"`
				} `json:"liveRoomStats"`
			} `json:"liveRoom"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return info, errors.New("jawaban live TikTok tidak terbaca")
	}
	if res.Data == nil {
		if res.Message == "user_not_found" {
			return info, ErrTikTokUser
		}
		return info, errors.New("tiktok live: " + res.Message + " " + strconv.Itoa(res.StatusCode))
	}
	u, lr := res.Data.User, res.Data.LiveRoom
	info.Nickname, info.Avatar, info.RoomID = u.Nickname, u.AvatarThumb, u.RoomID
	info.Live = lr.Status == 2 || (lr.Status == 0 && u.Status == 2)
	info.Title, info.Cover, info.Viewers = lr.Title, lr.CoverURL, lr.Stats.UserCount
	if lr.StartTime > 0 {
		info.StartedAt = time.Unix(lr.StartTime, 0).UTC()
	}
	return info, nil
}

func LiveURL(name string) string { return "https://www.tiktok.com/@" + CleanTikTok(name) + "/live" }
