package warden

import (
	"context"
	"errors"
	"fmt"
	"slices"

	d "github.com/bwmarrin/discordgo"
)

type PanelOptions struct {
	RoleID    string `json:"roleId"`
	AdminOnly bool   `json:"adminOnly"`
	Command   bool   `json:"command"`
	Seconds   int    `json:"seconds"`
}
type PanelConfig struct {
	Link
	PanelOptions
	MessageID string `json:"messageId,omitempty"`
	CommandID string `json:"commandId,omitempty"`
}

func (b *Bot) PanelEnabled(guild string) bool {
	return b.handlesGuild(guild) && b.Apps(guild).Panel.active() != ""
}

func (p PanelConfig) card() *d.MessageSend {
	text := "Klik **Masuk ke Panel**"
	if p.Command {
		text += " atau ketik **/panel**"
	}
	text += fmt.Sprintf(" untuk mendapatkan tautan pribadi sekali pakai. Tautan berlaku **%d detik**.\n\nJangan bagikan tautanmu kepada siapa pun.", p.Seconds)
	return &d.MessageSend{AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}},
		Embeds:     []*d.MessageEmbed{{Title: "Streamer Panel", Description: text, Color: 0x8B5CF6}},
		Components: []d.MessageComponent{d.ActionsRow{Components: []d.MessageComponent{d.Button{Style: d.PrimaryButton, Label: "Masuk ke Panel", CustomID: panelButton}}}}}
}

func panelMessage(m *d.Message, bot string) bool {
	if m == nil || m.Author == nil || m.Author.ID != bot {
		return false
	}
	for _, c := range m.Components {
		row, ok := c.(*d.ActionsRow)
		if !ok {
			continue
		}
		for _, item := range row.Components {
			if button, ok := item.(*d.Button); ok && button.CustomID == panelButton {
				return true
			}
		}
	}
	return false
}
func (b *Bot) publishLogin(ctx context.Context, p *PanelConfig, bot string) error {
	opt := d.WithContext(ctx)
	if p.MessageID == "" {
		// Adopt a previously published Warden card only in the selected channel.
		messages, err := b.s.ChannelMessages(p.ChannelID, 50, "", "", "", opt)
		if err != nil {
			return errors.New("Gagal memeriksa riwayat kanal.")
		}
		for _, m := range messages {
			if panelMessage(m, bot) {
				p.MessageID = m.ID
				break
			}
		}
	}
	msg := p.card()
	if p.MessageID != "" {
		_, err := b.s.ChannelMessageEditComplex(&d.MessageEdit{Channel: p.ChannelID, ID: p.MessageID, Embeds: &msg.Embeds, Components: &msg.Components, AllowedMentions: msg.AllowedMentions}, opt)
		if err == nil {
			return nil
		}
		if !missingMessage(err) {
			return errors.New("Kartu login gagal diperbarui.")
		}
	}
	sent, err := b.s.ChannelMessageSendComplex(p.ChannelID, msg, opt)
	if err != nil || sent == nil || sent.ID == "" {
		return errors.New("Kartu login gagal dikirim.")
	}
	p.MessageID = sent.ID
	return nil
}

func (b *Bot) retireLogin(ctx context.Context, p PanelConfig) error {
	if p.MessageID == "" {
		return nil
	}
	_, err := b.s.ChannelMessageEditComplex(&d.MessageEdit{Channel: p.ChannelID, ID: p.MessageID, Embeds: &[]*d.MessageEmbed{{Title: "Akses panel di kanal ini dinonaktifkan", Color: colorGrey}}, Components: &[]d.MessageComponent{}}, d.WithContext(ctx))
	if missingMessage(err) {
		return nil
	}
	return err
}

func (b *Bot) syncCommand(ctx context.Context, guild, bot string, p *PanelConfig) error {
	if !p.Enabled && p.CommandID == "" {
		return nil
	}
	opt := d.WithContext(ctx)
	list, err := b.s.ApplicationCommands(bot, guild, opt)
	if err != nil {
		return errors.New("Daftar perintah Discord tidak tersedia.")
	}
	var current *d.ApplicationCommand
	for _, cmd := range list {
		if cmd.Name == "panel" && cmd.Type == d.ChatApplicationCommand {
			current = cmd
			break
		}
	}
	if !p.Enabled || !p.Command {
		if current != nil && current.ID == p.CommandID {
			if err := b.s.ApplicationCommandDelete(bot, guild, current.ID, opt); err != nil {
				return errors.New("Gagal menonaktifkan /panel.")
			}
		}
		p.CommandID = ""
		return nil
	}
	perm := int64(d.PermissionUseApplicationCommands)
	if p.AdminOnly {
		perm = d.PermissionAdministrator
	}
	if current == nil || current.DefaultMemberPermissions == nil || *current.DefaultMemberPermissions != perm {
		current, err = b.s.ApplicationCommandCreate(bot, guild, &d.ApplicationCommand{Name: "panel", Description: "Minta tautan pribadi untuk masuk ke Streamer Panel.", DefaultMemberPermissions: &perm}, opt)
		if err != nil {
			return errors.New("Gagal mengaktifkan /panel. Periksa izin bot.")
		}
	}
	p.CommandID = current.ID
	return nil
}

func (b *Bot) ChangePanel(ctx context.Context, guild string, link Link, o PanelOptions, rev uint64) (Result, error) {
	if !b.setupOnce.TryLock() {
		return Result{Before: b.Apps(guild)}, errors.New("Bot sedang menyinkronkan Apps. Coba lagi.")
	}
	defer b.setupOnce.Unlock()
	prev := b.Apps(guild)
	out := Result{Before: prev, Apps: prev}
	if prev.Revision != rev {
		return out, ErrStale
	}
	if !b.handlesGuild(guild) || !b.OnlineFor(guild) {
		return out, errors.New("Gateway server belum aktif.")
	}
	old := prev.Panel
	p := PanelConfig{Link: link, PanelOptions: o, CommandID: old.CommandID}
	if !link.Enabled {
		if link.ChannelID != "" && link.ChannelID != old.ChannelID {
			return out, errors.New("Jeda hanya berlaku untuk kanal saat ini.")
		}
		p = old
		p.Enabled = false
	} else {
		if o.Seconds < 30 || o.Seconds > 300 || o.AdminOnly != (o.RoleID == "") {
			return out, errors.New("Pilih akses dan masa berlaku 30–300 detik.")
		}
		if !o.AdminOnly {
			roles, err := b.s.GuildRoles(guild, d.WithContext(ctx))
			if err != nil || !slices.ContainsFunc(roles, func(r *d.Role) bool { return r.ID == o.RoleID && r.ID != guild && !r.Managed }) {
				return out, errors.New("Pilih role anggota dari server ini.")
			}
		}
		if err := b.checkTarget(ctx, guild, "panel", link.ChannelID); err != nil {
			return out, err
		}
		if link.ChannelID == old.ChannelID {
			p.MessageID = old.MessageID
		}
	}
	b.s.State.RLock()
	me := b.s.State.User
	b.s.State.RUnlock()
	if me == nil {
		return out, errors.New("Identitas bot belum tersedia.")
	}
	if p.Enabled {
		if err := b.publishLogin(ctx, &p, me.ID); err != nil {
			return out, err
		}
	}
	if err := b.syncCommand(ctx, guild, me.ID, &p); err != nil {
		if p.MessageID != old.MessageID {
			_ = b.retireLogin(ctx, p)
		}
		return out, err
	}
	if link.ChannelID == "" {
		p = PanelConfig{}
	}
	next := prev
	next.Panel = p
	next.Revision++
	if err := b.persist(guild, next, ""); err != nil {
		if p.MessageID != old.MessageID {
			_ = b.retireLogin(ctx, p)
		}
		old.CommandID = p.CommandID
		_ = b.syncCommand(ctx, guild, me.ID, &old)
		return out, errors.New("Koneksi gagal disimpan. Sinkronkan ulang kartu.")
	}
	out.Apps = next
	b.svc.NotifyPanelChange()
	if old.Enabled && (!p.Enabled || old.MessageID != p.MessageID) {
		if b.retireLogin(ctx, old) != nil {
			out.Warning = "Tombol lama tidak berlaku, tetapi kartunya gagal diperbarui."
		}
	}
	return out, nil
}
