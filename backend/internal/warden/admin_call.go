package warden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const helpButton = "ew:admin-call"
const helpForm = "ew:admin-reason:"

type HelpPanel struct {
	Tickets  *TicketConfig     `json:"tickets,omitempty"`
	RoleID   string            `json:"roleId"`
	Minutes  int               `json:"minutes"`
	Messages map[string]string `json:"messages"`
}

func (p *HelpPanel) panel() *d.MessageSend {
	if p.Tickets != nil {
		return p.ticketPanel()
	}
	return p.panelBase()
}
func (p *HelpPanel) panelBase() *d.MessageSend {
	return &d.MessageSend{
		Embeds:          []*d.MessageEmbed{{Title: "Butuh bantuan admin?", Description: "Tekan **Panggil Admin** dan ceritakan masalahmu secara singkat. Alasanmu akan terlihat di kanal ini. Jangan sertakan data pribadi.", Color: 0x9674f5, Footer: &d.MessageEmbedFooter{Text: fmt.Sprintf("Jeda %d menit per anggota di seluruh kanal bantuan", p.Minutes)}}},
		Components:      []d.MessageComponent{d.ActionsRow{Components: []d.MessageComponent{d.Button{CustomID: helpButton, Label: "Panggil Admin", Style: d.PrimaryButton}}}},
		AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}},
	}
}

func (b *Bot) ChangeHelp(ctx context.Context, guild string, revision uint64, minutes int, channels []string, settings ...*TicketConfig) (Result, error) {
	if !b.setupOnce.TryLock() {
		return Result{Before: b.Apps(guild)}, errors.New("Bot sedang sibuk. Coba lagi.")
	}
	defer b.setupOnce.Unlock()
	prev := b.Apps(guild)
	out := Result{Before: prev, Apps: prev}
	if revision != prev.Revision {
		return out, ErrStale
	}
	if minutes < 1 || minutes > 1440 || channels == nil || len(channels) > 10 {
		return out, errors.New("Pilih maksimal 10 kanal dan jeda 1–1440 menit.")
	}
	old := prev.Help
	if old == nil {
		old = &HelpPanel{}
	}
	p := &HelpPanel{Minutes: minutes, Messages: map[string]string{}}
	if len(settings) > 0 {
		p.Tickets = settings[0]
	}
	if len(channels) == 0 && old.Tickets != nil {
		p.Tickets = old.Tickets
		p.RoleID = old.RoleID
	}
	if old.Tickets != nil && p.Tickets == nil && len(channels) > 0 {
		return out, errors.New("Muat ulang pengaturan tiket sebelum menyimpan.")
	}
	opt := d.WithContext(ctx)
	if len(channels) > 0 {
		roles, err := b.s.GuildRoles(guild, opt)
		if err != nil {
			return out, errors.New("Gagal memeriksa role Admin.")
		}
		if p.Tickets != nil {
			if err := b.validateTickets(ctx, guild, prev, p.Tickets, roles, channels); err != nil {
				return out, err
			}
			p.RoleID = p.Tickets.StaffID
		} else {
			for _, role := range roles {
				if !role.Managed && strings.EqualFold(strings.TrimSpace(role.Name), "Admin") {
					if p.RoleID != "" {
						return out, errors.New("Ada beberapa role Admin. Gunakan satu nama unik.")
					}
					p.RoleID = role.ID
				}
			}
			if p.RoleID == "" || old.RoleID != "" && old.RoleID != p.RoleID {
				return out, errors.New("Role Admin tidak ditemukan atau berubah. Putuskan dan periksa role server.")
			}
		}
	}
	for i, ch := range channels {
		if slices.Contains(channels[:i], ch) {
			return out, errors.New("Kanal dipilih dua kali.")
		}
		if err := b.checkTarget(ctx, guild, "help", ch); err != nil {
			return out, err
		}
	}
	edit := func(ctx context.Context, ch, id string, panel *HelpPanel) error {
		m := panel.panel()
		_, err := b.s.ChannelMessageEditComplex(&d.MessageEdit{ID: id, Channel: ch, Embeds: &m.Embeds, Components: &m.Components, AllowedMentions: m.AllowedMentions}, d.WithContext(ctx))
		return err
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 6*time.Second)
		defer stop()
		for ch, id := range p.Messages {
			if id == old.Messages[ch] {
				_ = edit(cleanup, ch, id, old)
			} else {
				_ = b.s.ChannelMessageDelete(ch, id, d.WithContext(cleanup))
			}
		}
	}()
	for _, ch := range channels {
		if id := old.Messages[ch]; id != "" {
			err := edit(ctx, ch, id, p)
			if err == nil {
				p.Messages[ch] = id
				continue
			}
			if !missingMessage(err) {
				return out, errors.New("Panel bantuan gagal diperbarui.")
			}
		}
		sent, err := b.s.ChannelMessageSendComplex(ch, p.panel(), opt)
		if err != nil || sent == nil || sent.ID == "" {
			return out, errors.New("Gagal memasang panel bantuan. Periksa izin bot.")
		}
		p.Messages[ch] = sent.ID
	}
	next := prev
	next.Help = p
	next.Revision++
	if b.persist(guild, next, "") != nil {
		return out, errors.New("Pengaturan bantuan gagal disimpan.")
	}
	committed = true
	out.Apps = next
	for ch, id := range old.Messages {
		if p.Messages[ch] != "" {
			continue
		}
		if err := b.s.ChannelMessageDelete(ch, id, opt); err != nil && !missingMessage(err) {
			out.Warning = "Koneksi tersimpan. Tombol lama nonaktif, tetapi pesan lama gagal dihapus."
		}
	}
	return out, nil
}

func (p *HelpPanel) accepts(ch, id string) bool {
	return p != nil && p.RoleID != "" && id != "" && p.Messages[ch] == id
}

func (b *Bot) helpInteraction(i *d.InteractionCreate, p *HelpPanel) bool {
	if i.Member == nil || i.Member.User == nil || i.Member.User.Bot {
		return false
	}
	if b.ticketInteraction(i, p) {
		return true
	}
	switch i.Type {
	case d.InteractionMessageComponent:
		if i.MessageComponentData().CustomID != helpButton {
			return false
		}
		if i.Message == nil || !p.accepts(i.ChannelID, i.Message.ID) {
			return true
		}
		modal := &d.InteractionResponseData{CustomID: helpForm + i.Message.ID + ":" + p.RoleID, Title: "Panggil Admin", Components: []d.MessageComponent{
			d.ActionsRow{Components: []d.MessageComponent{d.TextInput{CustomID: "reason", Style: d.TextInputParagraph, Label: "Alasan (terlihat di kanal)", Required: true, MinLength: 3, MaxLength: 400, Placeholder: "Jelaskan masalahmu tanpa membagikan data pribadi."}}},
		}}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = b.s.InteractionRespond(i.Interaction, &d.InteractionResponse{Type: d.InteractionResponseModal, Data: modal}, d.WithContext(ctx))
		return true
	case d.InteractionModalSubmit:
		data := i.ModalSubmitData()
		if !strings.HasPrefix(data.CustomID, helpForm) {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		defer cancel()
		if b.s.InteractionRespond(i.Interaction, &d.InteractionResponse{Type: d.InteractionResponseDeferredChannelMessageWithSource, Data: &d.InteractionResponseData{Flags: d.MessageFlagsEphemeral}}, d.WithContext(ctx)) != nil {
			return true
		}
		msg, role, _ := strings.Cut(strings.TrimPrefix(data.CustomID, helpForm), ":")
		answer := b.callAdmin(ctx, i.GuildID, i.ChannelID, msg, role, i.Member, formValue(data, "reason"))
		_, _ = b.s.InteractionResponseEdit(i.Interaction, &d.WebhookEdit{Content: &answer}, d.WithContext(ctx))
		return true
	}
	return false
}

func helpNotice(role, user, reason string) *d.MessageSend {
	return &d.MessageSend{Content: "<@&" + role + "> • <@" + user + "> meminta bantuan.",
		AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}, Roles: []string{role}},
		Embeds:          []*d.MessageEmbed{{Title: "Permintaan bantuan", Description: strings.ReplaceAll(reason, "@", "@\u200b"), Color: 0x9674f5, Timestamp: time.Now().UTC().Format(time.RFC3339)}}}
}

func saveHelpTimes(path string, times map[string]int64) error {
	data, err := json.Marshal(times)
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (b *Bot) callAdmin(ctx context.Context, guild, ch, msg, role string, m *d.Member, reason string) string {
	const busy = "Bot sedang sibuk. Coba lagi sebentar."
	if !b.setupOnce.TryRLock() {
		return busy
	}
	defer b.setupOnce.RUnlock()
	p := b.Apps(guild).Help
	if !p.accepts(ch, msg) || p.RoleID != role || !b.handlesGuild(guild) || p.Tickets != nil {
		return "Panel tidak aktif. Gunakan panel terbaru."
	}
	if len([]rune(strings.TrimSpace(reason))) < 3 || discordLength(reason) > 400 {
		return "Tulis alasan sepanjang 3–400 karakter."
	}
	if m == nil || m.Pending || m.User == nil || m.User.Bot || m.User.ID == "" {
		return "Keanggotaan belum terverifikasi."
	}
	b.mu.Lock()
	al := b.roleAudit
	b.mu.Unlock()
	if al == nil || !b.helpMu.TryLock() {
		return busy
	}
	defer b.helpMu.Unlock()
	user := m.User.ID
	admin := slices.Contains(m.Roles, role)
	path := filepath.Join(filepath.Dir(b.statePath), "admin-calls-"+guild+".json")
	times := map[string]int64{}
	if !admin {
		raw, err := os.ReadFile(path)
		if err == nil {
			if json.Unmarshal(raw, &times) != nil || times == nil {
				return "Jeda panggilan belum bisa diperiksa."
			}
		} else if !os.IsNotExist(err) {
			return busy
		}
		now := time.Now().Unix()
		if until := times[user] + int64(p.Minutes)*60; until > now {
			return fmt.Sprintf("Kamu bisa memanggil admin lagi <t:%d:R>.", until)
		}
		for id, t := range times {
			if now-t >= 86400 {
				delete(times, id)
			}
		}
		times[user] = now
		if saveHelpTimes(path, times) != nil {
			return "Jeda tidak dapat disimpan. Panggilan dibatalkan."
		}
	}
	sent, err := b.s.ChannelMessageSendComplex(ch, helpNotice(role, user, reason), d.WithContext(ctx))
	event := audit.Event{Action: "discord.admin-call.send", Target: guild + "/" + ch + "/" + user, Before: json.RawMessage("null"), OK: err == nil}
	if sent != nil {
		event.Detail = sent.ID
	}
	al.Write(event)
	if err != nil {
		var re *d.RESTError
		if !admin && errors.As(err, &re) && re.Response != nil && re.Response.StatusCode < 500 {
			delete(times, user)
			_ = saveHelpTimes(path, times)
		}
		return "Panggilan belum terkonfirmasi. Periksa kanal sebelum mencoba lagi."
	}
	return "Admin sudah dipanggil. Tunggu respons tim."
}
