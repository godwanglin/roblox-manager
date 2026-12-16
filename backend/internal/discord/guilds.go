package discord

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	administrator      = 1 << 3
	manageChannels     = 1 << 4
	viewChannel        = 1 << 10
	channelPermissions = manageChannels | viewChannel
)

type Guild struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	CanManage bool   `json:"canManage"`
}

type GuildDirectory struct {
	Guilds    []Guild `json:"guilds"`
	DefaultID string  `json:"defaultId"`
	InviteURL string  `json:"inviteUrl"`
}

// The public application ID is the only application field used in the link.
func (b *Bot) InviteURL(ctx context.Context) (string, *ChannelError) {
	var app struct {
		ID string `json:"id"`
	}
	if err := b.get(ctx, "/applications/@me", nil, &app); err != nil || !isSnowflake(app.ID) {
		return "", channelError(err)
	}
	return "https://discord.com/oauth2/authorize?client_id=" + app.ID + "&scope=bot&permissions=" + strconv.Itoa(channelPermissions) + "&integration_type=0", nil
}

func (b *Bot) Guilds(ctx context.Context, fresh bool) (GuildDirectory, *ChannelError) {
	b.directoryMu.Lock()
	defer b.directoryMu.Unlock()
	if !fresh && time.Since(b.directoryAt) < 8*time.Second {
		return b.directory, nil
	}
	out := GuildDirectory{Guilds: []Guild{}, DefaultID: b.guild, InviteURL: b.directory.InviteURL}
	if out.InviteURL == "" {
		out.InviteURL, _ = b.InviteURL(ctx)
	}
	const limit = 200
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	seen := map[string]bool{}
	for {
		var page []struct {
			Guild
			Permissions string `json:"permissions"`
			Owner       bool   `json:"owner"`
		}
		if err := b.get(ctx, "/users/@me/guilds", query, &page); err != nil {
			return GuildDirectory{}, channelError(err)
		}
		for _, g := range page {
			if !isSnowflake(g.ID) || seen[g.ID] {
				return GuildDirectory{}, &ChannelError{502, "Daftar server berubah. Coba muat ulang."}
			}
			seen[g.ID] = true
			bits, err := strconv.ParseUint(g.Permissions, 10, 64)
			g.CanManage = g.Owner || (err == nil && (bits&administrator != 0 || bits&channelPermissions == channelPermissions))
			out.Guilds = append(out.Guilds, g.Guild)
		}
		if len(page) < limit {
			break
		}
		query.Set("after", page[len(page)-1].ID)
	}
	b.directory, b.directoryAt = out, time.Now()
	return out, nil
}

func (b *Bot) LookupGuild(ctx context.Context, id string, fresh bool) (Guild, *ChannelError) {
	if !isSnowflake(id) {
		return Guild{}, &ChannelError{400, "ID server tidak valid."}
	}
	directory, problem := b.Guilds(ctx, fresh)
	if problem != nil {
		return Guild{}, problem
	}
	for _, g := range directory.Guilds {
		if g.ID == id {
			return g, nil
		}
	}
	return Guild{}, &ChannelError{400, "Bot tidak tergabung di server ini. Muat ulang daftar server."}
}

func (b *Bot) LeaveGuild(ctx context.Context, id string) error {
	if !isSnowflake(id) {
		return errors.New("invalid guild")
	}
	b.directoryMu.Lock()
	defer b.directoryMu.Unlock()
	b.directoryAt = time.Time{}
	return b.request(ctx, http.MethodDelete, "/users/@me/guilds/"+id, nil, nil, nil)
}
