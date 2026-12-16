// Package discord is the dashboard's own Discord bot, REST only (no gateway, no extra
// dependencies). It checks membership and manages guild channels.
// The bot must be invited to the server; "Server Members Intent" must be ON in the
// Developer Portal so member search works.
package discord

import (
	"bytes"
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
	directoryMu  sync.Mutex
	directory    GuildDirectory
	directoryAt  time.Time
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

func (b *Bot) HasToken() bool { return b != nil && b.token != "" }

// Discord exposes separate application flags for approved and limited member access.
func (b *Bot) MembersEnabled(ctx context.Context) (bool, error) {
	var app struct {
		Flags uint64 `json:"flags"`
	}
	err := b.get(ctx, "/applications/@me", nil, &app)
	const members = 1<<14 | 1<<15
	return app.Flags&members != 0, err
}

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
	return b.request(ctx, http.MethodGet, path, q, nil, out)
}

func (b *Bot) request(ctx context.Context, method, path string, q url.Values, payload []byte, out any) error {
	if !b.HasToken() {
		return ErrNotConfigured
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	u := api + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	for attempt := 0; attempt < 4; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+b.token)
		req.Header.Set("User-Agent", "DiscordBot (hihu-dashboard, 1.0)")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := b.http.Do(req)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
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
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := strings.TrimSpace(string(body))
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return &apiError{resp.StatusCode, msg}
		}
		if out == nil && resp.StatusCode == http.StatusNoContent {
			return nil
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
	return b.GuildMember(ctx, b.guild, id)
}

func (b *Bot) GuildMember(ctx context.Context, guild, id string) (*Member, error) {
	if !isSnowflake(guild) || !isSnowflake(id) {
		return nil, errors.New("ID Discord tidak valid")
	}
	var m Member
	err := b.get(ctx, "/guilds/"+url.PathEscape(guild)+"/members/"+url.PathEscape(id), nil, &m)
	if notMember(err) {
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

// notMember is true only for Discord's Unknown Member/User errors. A server the bot
// cannot reach also answers 404, and that must not look like a member who left.
func notMember(err error) bool {
	var ae *apiError
	if !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
		return false
	}
	var body struct {
		Code int `json:"code"`
	}
	return json.Unmarshal([]byte(ae.Body), &body) == nil && (body.Code == 10007 || body.Code == 10013)
}

// FindMember looks a username (or user ID) up among the server's members.
// Discord can't look a username up outside a server, so "not found" means
// "not in our server (or the name is wrong)".
func (b *Bot) FindMember(ctx context.Context, query string) (*Member, error) {
	return b.FindMemberIn(ctx, b.guild, query)
}

// FindMemberIn is FindMember for one server.
func (b *Bot) FindMemberIn(ctx context.Context, guild, query string) (*Member, error) {
	query = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	if query == "" {
		return nil, errors.New("username Discord kosong")
	}
	if isSnowflake(query) {
		return b.GuildMember(ctx, guild, query)
	}
	if !isSnowflake(guild) {
		return nil, errors.New("ID server tidak valid")
	}
	var list []Member
	q := url.Values{"query": {query}, "limit": {"25"}}
	if err := b.get(ctx, "/guilds/"+url.PathEscape(guild)+"/members/search", q, &list); err != nil {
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
