package warden

import (
	"context"
	"encoding/json"
	"errors"
	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
	"slices"
	"time"
)

const gatePassName = "Access Gate · Semua syarat"

func (g *AccessGate) qualifies(ids []string) bool {
	if len(g.Roles) == 0 {
		return false
	}
	for _, id := range g.Roles {
		if slices.Contains(ids, id) != g.All {
			return !g.All
		}
	}
	return g.All
}

func (b *Bot) preparePass(ctx context.Context, guild string, g *AccessGate, al *audit.Log, auto bool) error {
	if !b.MemberEvents() {
		return errors.New("Mode semua role perlu Server Members Intent.")
	}
	if g.PassID == "" {
		if auto {
			return errors.New("Role akses belum tersedia.")
		}
		role, err := b.CreateMemberRole(ctx, guild, gatePassName)
		al.Write(audit.Event{Action: "discord.gate.pass.create", Target: guild, Before: json.RawMessage("null"), Detail: role.ID, OK: err == nil})
		if err != nil {
			return err
		}
		g.PassID = role.ID
		a := b.Apps(guild)
		saved := AccessGate{PassID: g.PassID}
		if a.Gate != nil {
			saved = *a.Gate
			saved.PassID = g.PassID
		}
		a.Gate = &saved
		if b.persist(guild, a, "") != nil {
			return errors.New("Gagal menyimpan role akses.")
		}
	}
	if auto {
		return nil
	}
	roles, err := b.checkRoles(ctx, guild, "")
	if err != nil || !eligible(roles, g.PassID) {
		return errors.New("Periksa izin dan posisi role Access Gate.")
	}
	after := ""
	for {
		members, err := b.s.GuildMembers(guild, after, 1000, d.WithContext(ctx))
		if err != nil {
			return errors.New("Gagal membaca anggota. Periksa Server Members Intent.")
		}
		for _, m := range members {
			if m.User == nil {
				continue
			}
			after = m.User.ID
			if !b.applyPass(ctx, guild, g, m, al) {
				return errors.New("Penyelarasan role anggota belum selesai. Coba lagi.")
			}
		}
		if len(members) < 1000 {
			return nil
		}
	}
}
func (b *Bot) applyPass(ctx context.Context, guild string, g *AccessGate, m *d.Member, al *audit.Log) bool {
	if m.User == nil || m.User.Bot {
		return true
	}
	grant := g.qualifies(m.Roles)
	if grant == slices.Contains(m.Roles, g.PassID) {
		return true
	}
	before, _ := json.Marshal(m.Roles)
	var err error
	if grant {
		err = b.s.GuildMemberRoleAdd(guild, m.User.ID, g.PassID, d.WithContext(ctx))
	} else {
		err = b.s.GuildMemberRoleRemove(guild, m.User.ID, g.PassID, d.WithContext(ctx))
	}
	al.Write(audit.Event{Action: "discord.gate.pass", Target: guild + "/" + m.User.ID + "/" + g.PassID, Before: before, Detail: grant, OK: err == nil})
	return err == nil
}
func (b *Bot) syncPass(m *d.Member) {
	if m == nil || m.User == nil || m.User.Bot || !b.handlesGuild(m.GuildID) {
		return
	}
	b.setupOnce.RLock()
	defer b.setupOnce.RUnlock()
	g := b.Apps(m.GuildID).Gate
	if g == nil || !g.Enabled || !g.All || g.PassID == "" || g.qualifies(m.Roles) == slices.Contains(m.Roles, g.PassID) {
		return
	}
	b.mu.Lock()
	al := b.roleAudit
	b.mu.Unlock()
	if al == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	roles, err := b.checkRoles(ctx, m.GuildID, "")
	if err != nil || !eligible(roles, g.PassID) {
		return
	}
	live, err := b.s.GuildMember(m.GuildID, m.User.ID, d.WithContext(ctx))
	if err == nil && live != nil {
		b.applyPass(ctx, m.GuildID, g, live, al)
	}
}
