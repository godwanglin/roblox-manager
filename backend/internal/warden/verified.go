package warden

import (
	"context"
	"encoding/json"
	"errors"
	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
	"slices"
	"strings"
)

const verifiedName = "Verified Streamer"

func isVerifiedName(name string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(name), " "), verifiedName)
}

// Only called for a saved admin approval. Never take the target role from the client.
func (b *Bot) GrantVerified(ctx context.Context, guild, user, remote string) error {
	id := b.Apps(guild).VerifiedRoleID
	if id == "" || !b.handlesGuild(guild) || user == "" {
		return errors.New("Verified Streamer belum terhubung di server pendaftar.")
	}
	b.mu.Lock()
	al := b.roleAudit
	b.mu.Unlock()
	if al == nil {
		return errors.New("Log verifikasi tidak tersedia.")
	}
	roles, err := b.checkRoles(ctx, guild, "")
	if err != nil {
		return err
	}
	if !eligible(roles, id) {
		return errors.New("Periksa izin dan posisi Verified Streamer di Discord.")
	}
	opt := d.WithContext(ctx)
	member, err := b.s.GuildMember(guild, user, opt)
	if err != nil || member == nil || member.User == nil || member.User.Bot || member.User.ID != user || member.Pending {
		return errors.New("Keanggotaan Discord belum bisa diverifikasi.")
	}
	if slices.Contains(member.Roles, id) {
		return nil
	}
	before, _ := json.Marshal(member.Roles)
	err = b.s.GuildMemberRoleAdd(guild, user, id, opt)
	al.Write(audit.Event{Action: "discord.roles.verified", Target: guild + "/" + user + "/" + id, Remote: remote, Before: before, OK: err == nil})
	if err != nil {
		return errors.New("Gagal memasang Verified Streamer. Periksa izin bot dan berikan role secara manual.")
	}
	return nil
}
