package warden

import (
	"context"
	"errors"
	"time"

	d "github.com/bwmarrin/discordgo"
)

// Keep Discord callback URLs, which contain interaction tokens, out of logs.
func (b *Bot) acknowledge(i *d.InteractionCreate, action string, response *d.InteractionResponse) bool {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 2700*time.Millisecond)
	defer cancel()
	// Only repeat the Discord acknowledgement, never the application or login.
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		err = b.s.InteractionRespond(i.Interaction, response, d.WithContext(ctx), d.WithRestRetries(0))
		var failure *d.RESTError
		if err == nil || time.Since(start) > 1500*time.Millisecond || (errors.As(err, &failure) && (failure.Response == nil || failure.Response.StatusCode < 500)) {
			break
		}
		if attempt == 0 {
			time.Sleep(120 * time.Millisecond)
		}
	}
	status, code := 0, 0
	var rest *d.RESTError
	if errors.As(err, &rest) {
		if rest.Response != nil {
			status = rest.Response.StatusCode
		}
		if rest.Message != nil {
			code = rest.Message.Code
		}
	}
	b.logger.Printf("discord callback action=%s ok=%t ms=%d http=%d code=%d", action, err == nil, time.Since(start).Milliseconds(), status, code)
	return err == nil
}

func (b *Bot) unavailable(i *d.InteractionCreate, action, channel string) bool {
	text := "Fitur ini sedang tidak aktif. Hubungi admin."
	if channel != "" {
		text = "Kartu ini sudah tidak aktif. Buka kartu terbaru di <#" + channel + ">."
	}
	b.acknowledge(i, action, &d.InteractionResponse{Type: d.InteractionResponseChannelMessageWithSource, Data: &d.InteractionResponseData{Content: text, Flags: d.MessageFlagsEphemeral, AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}}}})
	return true
}

func (b *Bot) claimInteraction(i *d.InteractionCreate, a Apps) bool {
	switch i.Type {
	case d.InteractionMessageComponent:
		if i.MessageComponentData().CustomID != b.claimID(idRegister) {
			return false
		}
	case d.InteractionModalSubmit:
		if i.ModalSubmitData().CustomID != b.claimID(idForm) {
			return false
		}
	default:
		return false
	}
	if !a.accepts(i.ChannelID) || i.Member == nil || i.Member.User == nil || i.Member.User.Bot {
		return b.unavailable(i, "claim_unavailable", a.Claim.active())
	}
	if i.Type == d.InteractionModalSubmit {
		b.submitForm(i)
		return true
	}
	if i.Message == nil || i.Message.ID != a.MessageID {
		return b.unavailable(i, "claim_stale", a.Claim.active())
	}
	b.openForm(i)
	return true
}

func (b *Bot) panelStatus(guild, user string, p PanelConfig, allowed bool) string {
	apps := b.Apps(guild)
	if user == "" {
		return "Keanggotaan Discord belum terbaca. Coba lagi dari server ini."
	}
	u := b.svc.Universe()
	if b.svc.Requests != nil {
		if q, ok := b.svc.Requests.PendingFor(u, user); ok && q.GuildID == guild {
			return "Pendaftaranmu sudah terkirim. Tunggu pemeriksaan admin dan cek DM."
		}
	}
	for _, r := range b.svc.Store.List(u) {
		if r.Discord.ID != user {
			continue
		}
		if r.Discord.GuildID != "" && r.Discord.GuildID != guild {
			return "Pendaftaranmu terhubung ke server lain. Hubungi admin untuk memeriksa akun."
		}
		if r.Discord.ReclaimRequired {
			return "Keanggotaanmu berubah. Klaim ulang melalui kanal pendaftaran."
		}
		if r.Role == "" {
			return "Role streamer kamu sudah tidak aktif. Hubungi admin untuk memeriksa akses."
		}
		if !allowed {
			if p.AdminOnly {
				return "Panel ini khusus administrator server."
			}
			return "Kamu sudah terdaftar. Role akses panel belum terpasang. Minta admin memeriksa role Discord kamu."
		}
		return "Kamu sudah terdaftar. Akses panel belum tersinkron. Coba lagi dalam satu menit. Kalau masih gagal, hubungi admin."
	}
	return panelClaimHint(apps.Claim.active())
}
