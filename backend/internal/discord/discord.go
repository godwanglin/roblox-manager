// Package discord is the dashboard's own Discord bot, REST only (no gateway, no extra
// dependencies). It answers one question: is this user a member of our server?
// The bot must be invited to the server; "Server Members Intent" must be ON in the
// Developer Portal so member search works.
package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const api = "https://discord.com/api/v10"

var ErrNotConfigured = errors.New("bot Discord belum diatur (DISCORD_BOT_TOKEN / DISCORD_GUILD_ID di .env)")

type Bot struct {
	token, guild string
	http         *http.Client
	mu           sync.Mutex // one request at a time keeps us far below Discord's rate limits
	guildName    string
	guildAt      time.Time
}

type User struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name,omitempty"`
	Avatar     string `json:"avatar,omitempty"`
	Bot        bool   `json:"bot,omitempty"`
}

type Member struct {
	User     User       `json:"user"`
	Nick     string     `json:"nick,omitempty"`
	JoinedAt *time.Time `json:"joined_at,omitempty"`
}

func New(token, guild string) *Bot {
	return &Bot{token: strings.TrimSpace(token), guild: strings.TrimSpace(guild), http: &http.Client{Timeout: 15 * time.Second}}
}

func (b *Bot) Configured() bool { return b != nil && b.token != "" && b.guild != "" }

func (b *Bot) GuildID() string { return b.guild }

// AvatarURL returns the user's avatar (or "" for the default one).
func AvatarURL(u User) string {
	if u.Avatar == "" || u.ID == "" {
		return ""
	}
	return "https://cdn.discordapp.com/avatars/" + u.ID + "/" + u.Avatar + ".png?size=64"
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string { return fmt.Sprintf("discord %d: %s", e.Status, e.Body) }

func isStatus(err error, code int) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Status == code
}

func (b *Bot) get(ctx context.Context, path string, q url.Values, out any) error {
	if !b.Configured() {
		return ErrNotConfigured
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	u := api + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	for attempt := 0; attempt < 4; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+b.token)
		req.Header.Set("User-Agent", "DiscordBot (hihu-dashboard, 1.0)")
		resp, err := b.http.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			var rl struct {
				RetryAfter float64 `json:"retry_after"`
			}
			json.Unmarshal(body, &rl)
			wait := time.Duration(rl.RetryAfter*1000) * time.Millisecond
			if wait <= 0 {
				wait = time.Second
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait + 100*time.Millisecond):
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			msg := strings.TrimSpace(string(body))
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return &apiError{resp.StatusCode, msg}
		}
		return json.Unmarshal(body, out)
	}
	return errors.New("discord: rate limited, coba lagi")
}

// GuildName is cached for 10 minutes; it also proves the token + server ID work.
func (b *Bot) GuildName(ctx context.Context) (string, error) {
	b.mu.Lock()
	if b.guildName != "" && time.Since(b.guildAt) < 10*time.Minute {
		n := b.guildName
		b.mu.Unlock()
		return n, nil
	}
	b.mu.Unlock()
	var g struct {
		Name string `json:"name"`
	}
	if err := b.get(ctx, "/guilds/"+url.PathEscape(b.guild), nil, &g); err != nil {
		return "", explain(err)
	}
	b.mu.Lock()
	b.guildName, b.guildAt = g.Name, time.Now()
	b.mu.Unlock()
	return g.Name, nil
}

// MemberByID returns the member, or (nil, nil) when the user is not in the server.
func (b *Bot) MemberByID(ctx context.Context, id string) (*Member, error) {
	var m Member
	err := b.get(ctx, "/guilds/"+url.PathEscape(b.guild)+"/members/"+url.PathEscape(id), nil, &m)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, explain(err)
	}
	return &m, nil
}

// UserByID works for any Discord account (also outside our server).
func (b *Bot) UserByID(ctx context.Context, id string) (*User, error) {
	var u User
	err := b.get(ctx, "/users/"+url.PathEscape(id), nil, &u)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, explain(err)
	}
	return &u, nil
}

// FindMember looks a username (or user ID) up among the server's members.
// Discord can't look a username up outside a server, so "not found" means
// "not in our server (or the name is wrong)".
func (b *Bot) FindMember(ctx context.Context, query string) (*Member, error) {
	query = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	if query == "" {
		return nil, errors.New("username Discord kosong")
	}
	if isSnowflake(query) {
		return b.MemberByID(ctx, query)
	}
	var list []Member
	q := url.Values{"query": {query}, "limit": {"25"}}
	if err := b.get(ctx, "/guilds/"+url.PathEscape(b.guild)+"/members/search", q, &list); err != nil {
		return nil, explain(err)
	}
	want := strings.ToLower(query)
	// exact username first (new unique usernames), then legacy name#1234
	for i := range list {
		if strings.ToLower(list[i].User.Username) == want {
			return &list[i], nil
		}
	}
	if name, _, ok := strings.Cut(want, "#"); ok {
		for i := range list {
			if strings.ToLower(list[i].User.Username) == name {
				return &list[i], nil
			}
		}
	}
	return nil, nil
}

func isSnowflake(s string) bool {
	if len(s) < 15 || len(s) > 21 {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// explain turns the common setup mistakes into readable messages.
func explain(err error) error {
	var ae *apiError
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Status {
	case http.StatusUnauthorized:
		return errors.New("token bot Discord salah (401)")
	case http.StatusForbidden:
		return errors.New("bot belum ada di server atau tidak punya akses (403); undang bot ke server + nyalakan Server Members Intent")
	case http.StatusNotFound:
		return errors.New("server Discord tidak ditemukan; cek DISCORD_GUILD_ID")
	}
	return err
}
