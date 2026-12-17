package warden

import (
	"context"
	"errors"
	"fmt"

	"hihu-dashboard/internal/streamers"
	"slices"
	"time"

	d "github.com/bwmarrin/discordgo"
)

const panelButton = "streamer:panel:v1"

func (b *Bot) registrationPanelHint(guild string, approved bool) string {
	if !b.handlesGuild(guild) {
		return ""
	}
	p := b.Apps(guild).Panel
	if p.active() == "" {
		return ""
	}
	prefix := "Setelah disetujui, buka"
	if approved {
		prefix = "Buka"
	}
	hint := "\n\n" + prefix + " <#" + p.ChannelID + "> lalu klik **Masuk ke Panel**."
	if approved && p.Command {
		hint += " Kamu juga bisa mengetik **/panel**."
	}
	return hint
}

func panelClaimHint(channel string) string {
	if channel == "" {
		return "Hubungi admin untuk mengecek akses panel."
	}
	return "Belum terdaftar? Klik **Daftar streamer** di <#" + channel + ">. Kalau sudah disetujui, coba lagi dalam beberapa detik."
}

func (b *Bot) panelInteraction(i *d.InteractionCreate, p PanelConfig) bool {
	if !b.handlesGuild(i.GuildID) || p.active() == "" {
		return false
	}
	switch i.Type {
	case d.InteractionApplicationCommand:
		if !p.Command || p.CommandID == "" || i.ApplicationCommandData().ID != p.CommandID || i.ApplicationCommandData().Name != "panel" {
			return false
		}
	case d.InteractionMessageComponent:
		if i.ChannelID != p.ChannelID || i.Message == nil || p.MessageID == "" || i.Message.ID != p.MessageID || i.MessageComponentData().CustomID != panelButton {
			return false
		}
	default:
		return false
	}
	if err := b.s.InteractionRespond(i.Interaction, &d.InteractionResponse{
		Type: d.InteractionResponseDeferredChannelMessageWithSource,
		Data: &d.InteractionResponseData{Flags: d.MessageFlagsEphemeral},
	}); err != nil {
		return true
	}
	content := "Akses panel belum tersedia. " + panelClaimHint(b.Apps(i.GuildID).Claim.active())
	components := []d.MessageComponent{}
	if i.Member != nil &&
		i.Member.User != nil && !i.Member.User.Bot && !i.Member.Pending && ((p.AdminOnly && i.Member.Permissions&d.PermissionAdministrator != 0) || (!p.AdminOnly && p.RoleID != "" && slices.Contains(i.Member.Roles, p.RoleID))) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if url, err := b.svc.PanelLogin(ctx, i.GuildID, i.Member.User.ID, p.Seconds); err == nil {
			content = fmt.Sprintf("Tautan pribadi ini berlaku %d detik dan hanya bisa digunakan sekali. Jangan bagikan kepada siapa pun.", p.Seconds)
			components = append(components, d.ActionsRow{Components: []d.MessageComponent{d.Button{Style: d.LinkButton, Label: "Masuk ke Panel", URL: url}}})
		} else if errors.Is(err, streamers.ErrStandalonePanel) {
			content = "Kamu sudah terdaftar. Akun panelmu menggunakan login biasa. Masuk dengan username dan password yang sudah ada."
			components = append(components, d.ActionsRow{Components: []d.MessageComponent{d.Button{Style: d.LinkButton, Label: "Buka halaman login", URL: "https://streamer.devnuby.id/login"}}})
		}
	}

	// Never log the interaction URL or a response containing the one-time ticket.
	if _, err := b.s.InteractionResponseEdit(i.Interaction, &d.WebhookEdit{Content: &content, Components: &components}); err != nil {
		b.logger.Print("discord: balasan panel tidak terkirim")
	}
	return true
}
