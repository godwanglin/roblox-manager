package discord

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Permissions a music bot needs: View Channel, Send Messages, Embed Links,
// Read Message History, Connect and Speak.
const musicPermissions = 1<<10 | 1<<11 | 1<<14 | 1<<16 | 1<<20 | 1<<21

// Identity is what the dashboard may show about a bot account. It never holds the token.
type Identity struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Avatar         string     `json:"avatar,omitempty"`
	Public         bool       `json:"public"`
	MessageContent bool       `json:"messageContent"`
	InGuild        bool       `json:"inGuild"`
	Guilds         []GuildRef `json:"guilds"`
	InviteURL      string     `json:"inviteUrl"`
}

// GuildRef is a server the bot has joined.
type GuildRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// InviteFor preselects guild in the invite link. The server picker stays enabled.
func (id Identity) InviteFor(guild string) string {
	if guild == "" {
		return id.InviteURL
	}
	return id.InviteURL + "&guild_id=" + url.QueryEscape(guild)
}

// Joined reports whether the bot is a member of guild.
func (id Identity) Joined(guild string) bool {
	for _, g := range id.Guilds {
		if g.ID == guild {
			return true
		}
	}
	return false
}

// ErrUnauthorized means Discord rejected the token.
var ErrUnauthorized = &apiError{Status: http.StatusUnauthorized, Body: "invalid token"}

func IsUnauthorized(err error) bool { return isStatus(err, http.StatusUnauthorized) }

// Identity reads the bot account, its application flags and the servers it joined.
// It only performs GET requests.
func (b *Bot) Identity(ctx context.Context) (Identity, error) {
	var me User
	if err := b.get(ctx, "/users/@me", nil, &me); err != nil {
		return Identity{}, err
	}
	if !me.Bot || me.ID == "" {
		return Identity{}, ErrUnauthorized
	}
	var app struct {
		ID        string `json:"id"`
		BotPublic bool   `json:"bot_public"`
		Flags     uint64 `json:"flags"`
	}
	if err := b.get(ctx, "/applications/@me", nil, &app); err != nil {
		return Identity{}, err
	}
	const messageContent = 1<<18 | 1<<19
	name := me.GlobalName
	if name == "" {
		name = me.Username
	}
	id := Identity{ID: me.ID, Name: name, Avatar: AvatarURL(me), Public: app.BotPublic, MessageContent: app.Flags&messageContent != 0, Guilds: []GuildRef{}}
	q := url.Values{"permissions": {strconv.Itoa(musicPermissions)}, "scope": {"bot"}, "integration_type": {"0"}, "client_id": {app.ID}}
	id.InviteURL = "https://discord.com/oauth2/authorize?" + q.Encode()
	after := ""
	for page := 0; page < 5; page++ {
		var list []GuildRef
		query := url.Values{"limit": {"200"}}
		if after != "" {
			query.Set("after", after)
		}
		if err := b.get(ctx, "/users/@me/guilds", query, &list); err != nil {
			return Identity{}, err
		}
		id.Guilds = append(id.Guilds, list...)
		if len(list) < 200 {
			break
		}
		after = list[len(list)-1].ID
	}
	return id, nil
}
