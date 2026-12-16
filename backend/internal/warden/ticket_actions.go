package warden

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	d "github.com/bwmarrin/discordgo"
)

const ticketOpen = "ew:ticket:open"
const ticketForm = "ew:ticket:form:"
const ticketClaim = "ew:ticket:claim"
const ticketClose = "ew:ticket:close"
const ticketConfirm = "ew:ticket:confirm:"

func (p *HelpPanel) ticketPanel() *d.MessageSend {
	m := p.panelBase()
	e := m.Embeds[0]
	e.Title = "Pusat bantuan Eclipse"
	e.Description = "Tekan **Buka tiket**, isi username Roblox dan pesanmu. Bot akan membuat kanal privat bersama tim bantuan. Percakapan disimpan sebagai transkrip saat tiket ditutup. Jangan kirim kata sandi atau kode masuk."
	e.Footer.Text = fmt.Sprintf("Maksimal %d tiket aktif • %d tiket per hari per anggota • Reset 00.00 WIB • Jeda %d menit", p.Tickets.Limit, p.Tickets.dailyQuota(), p.Minutes)
	m.Components = []d.MessageComponent{d.ActionsRow{Components: []d.MessageComponent{d.Button{CustomID: ticketOpen, Label: "Buka tiket", Style: d.PrimaryButton}}}}
	return m
}

func (t Ticket) notice(reason string) *d.MessageSend {
	m := helpNotice(t.Staff, t.Owner, reason)
	m.Embeds[0].Title = fmt.Sprintf("Tiket #%04d • Roblox @%s", t.Number, t.Roblox)
	m.Components = []d.MessageComponent{d.ActionsRow{Components: []d.MessageComponent{
		d.Button{CustomID: ticketClaim, Label: "Ambil tiket", Style: d.PrimaryButton},
		d.Button{CustomID: ticketClose, Label: "Tutup tiket", Style: d.DangerButton},
	}}}
	return m
}

func (b *Bot) ticketInteraction(i *d.InteractionCreate, p *HelpPanel) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	opt := d.WithContext(ctx)
	var answer func() string
	switch i.Type {
	case d.InteractionMessageComponent:
		key := i.MessageComponentData().CustomID
		if !strings.HasPrefix(key, "ew:ticket:") {
			return false
		}
		if i.Message == nil {
			return true
		}
		id := i.Message.ID
		if key == ticketOpen && p.accepts(i.ChannelID, id) && p.Tickets != nil {
			data := &d.InteractionResponseData{Title: "Buka tiket bantuan", CustomID: ticketForm + id + ":" + p.RoleID, Components: []d.MessageComponent{
				d.ActionsRow{Components: []d.MessageComponent{d.TextInput{CustomID: "roblox", Label: "Username Roblox", Placeholder: "Username akun, bukan nama tampilan", Style: d.TextInputShort, MinLength: 3, MaxLength: 20, Required: true}}},
				d.ActionsRow{Components: []d.MessageComponent{d.TextInput{CustomID: "reason", Label: "Pesan", Placeholder: "Ceritakan masalahmu tanpa data pribadi", Style: d.TextInputParagraph, MinLength: 3, MaxLength: 1000, Required: true}}},
			}}
			_ = b.s.InteractionRespond(i.Interaction, &d.InteractionResponse{Type: d.InteractionResponseModal, Data: data}, opt)
			return true
		}
		if key == ticketClose {
			data := &d.InteractionResponseData{Flags: d.MessageFlagsEphemeral, Content: "Tutup tiket dan simpan transkrip? Kanal akan dihapus atau diarsipkan sesuai pengaturan saat dibuka.", Components: []d.MessageComponent{d.ActionsRow{Components: []d.MessageComponent{d.Button{CustomID: ticketConfirm + id, Style: d.DangerButton, Label: "Ya, tutup tiket"}}}}}
			_ = b.s.InteractionRespond(i.Interaction, &d.InteractionResponse{Type: d.InteractionResponseChannelMessageWithSource, Data: data}, opt)
			return true
		}
		action := "claim"
		if strings.HasPrefix(key, ticketConfirm) {
			action = "close"
			id = strings.TrimPrefix(key, ticketConfirm)
		} else if key != ticketClaim {
			return true
		}
		answer = func() string {
			err := b.ticketAction(ctx, i.GuildID, i.ChannelID, id, action, i.Member)
			if err != nil {
				return err.Error()
			}
			if action == "claim" {
				return "Kamu menangani tiket ini."
			}
			return "Tiket ditutup dan transkrip tersimpan."
		}
	case d.InteractionModalSubmit:
		data := i.ModalSubmitData()
		if !strings.HasPrefix(data.CustomID, ticketForm) {
			return false
		}
		id, role, _ := strings.Cut(strings.TrimPrefix(data.CustomID, ticketForm), ":")
		answer = func() string {
			return b.openTicket(ctx, i.GuildID, i.ChannelID, id, role, i.Member, formValue(data, "roblox"), formValue(data, "reason"))
		}
	default:
		return false
	}
	if b.s.InteractionRespond(i.Interaction, &d.InteractionResponse{Type: d.InteractionResponseDeferredChannelMessageWithSource, Data: &d.InteractionResponseData{Flags: d.MessageFlagsEphemeral}}, opt) != nil {
		return true
	}
	text := answer()
	_, _ = b.s.InteractionResponseEdit(i.Interaction, &d.WebhookEdit{Content: &text}, opt)
	return true
}

type TranscriptLine struct {
	Author string    `json:"author"`
	User   string    `json:"userId"`
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
}

func (b *Bot) transcript(ctx context.Context, guild string, t Ticket) error {
	lines := []TranscriptLine{}
	before := ""
	found := false
	for {
		batch, err := b.s.ChannelMessages(t.Channel, 100, before, "", "", d.WithContext(ctx))
		if err != nil {
			return errors.New("Gagal membaca percakapan. Kanal dipertahankan.")
		}
		for _, m := range batch {
			before = m.ID
			if m.ID == t.Message {
				found = true
			}
			if m.Author == nil {
				continue
			}
			text := ticketText(m)
			if strings.TrimSpace(text) == "" && m.Type == d.MessageTypeDefault {
				return errors.New("Isi pesan tidak terbaca. Periksa Message Content Intent. Kanal dipertahankan.")
			}
			lines = append(lines, TranscriptLine{m.Author.Username, m.Author.ID, strings.TrimSpace(text), m.Timestamp})
		}
		if len(batch) < 100 {
			break
		}
		if len(lines) > 50000 {
			return errors.New("Transkrip terlalu besar. Kanal dipertahankan.")
		}
	}
	if !found {
		return errors.New("Pesan pembuka tiket tidak ditemukan. Kanal dipertahankan.")
	}
	slices.Reverse(lines)
	return writeTicket(b.ticketPath(guild, t.Channel), lines)
}

func (b *Bot) DashboardTicket(ctx context.Context, guild, id, action string) error {
	if !b.OnlineFor(guild) {
		return errors.New("Gateway belum terhubung.")
	}
	return b.ticketAction(ctx, guild, id, "", action, nil)
}
func (b *Bot) ticketAction(ctx context.Context, guild, id, msg, action string, m *d.Member) error {
	if !b.helpMu.TryLock() {
		return errors.New("Tiket sedang diproses. Coba lagi.")
	}
	defer b.helpMu.Unlock()
	book, err := b.book(guild)
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(book.Items, func(t Ticket) bool { return t.Channel == id && t.Closed == 0 })
	if idx < 0 {
		return errors.New("Tiket sudah ditutup atau tidak ditemukan.")
	}
	t := book.Items[idx]
	old := t
	actor := "Dashboard"
	if m != nil {
		if m.User == nil || m.User.Bot || msg != t.Message || (!slices.Contains(m.Roles, t.Staff) && m.Permissions&d.PermissionAdministrator == 0) {
			return errors.New("Hanya petugas tiket yang bisa melakukannya.")
		}
		actor = m.User.ID
	} else if msg != "" {
		return errors.New("Akses ditolak.")
	}
	opt := d.WithContext(ctx)
	ch, err := b.s.Channel(id, opt)
	if err != nil || ch.GuildID != guild || ch.Type != d.ChannelTypeGuildText {
		return errors.New("Kanal tiket tidak tersedia.")
	}
	switch action {
	case "claim":
		if t.Claimed != "" {
			return errors.New("Tiket sudah ditangani.")
		}
		// Keep the dashboard claim marker for web reply authorization.
		mentionID := actor
		if m == nil {
			b.s.State.RLock()
			me := b.s.State.User
			b.s.State.RUnlock()
			if me == nil || me.ID == "" {
				return errors.New("Identitas bot belum tersedia. Coba lagi.")
			}
			mentionID = me.ID
		}
		t.Claimed = actor
		book.Items[idx] = t
		if b.saveBook(guild, book) != nil {
			return errBook
		}
		b.ticketAudit("claim", guild, id, old, true)
		_, err = b.s.ChannelMessageSendComplex(id, &d.MessageSend{Content: "Tiket ditangani oleh <@" + mentionID + ">.", AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}}}, opt)
		if err != nil {
			return errors.New("Penugasan tersimpan, tetapi pemberitahuan gagal.")
		}
		return nil
	case "close":
		b.s.State.RLock()
		me := b.s.State.User
		b.s.State.RUnlock()
		if me == nil {
			return errors.New("Bot belum siap.")
		}
		rules := ticketRules(guild, t.Staff, me.ID, t.Owner)
		for _, r := range rules {
			if r.ID != me.ID {
				r.Allow &^= d.PermissionSendMessages
				r.Deny |= d.PermissionSendMessages
			}
		}
		if _, err = b.s.ChannelEdit(id, &d.ChannelEdit{PermissionOverwrites: rules}, opt); err != nil {
			return errors.New("Gagal mengunci kanal. Tiket belum ditutup.")
		}
		rollback := true
		defer func() {
			if rollback {
				recovery, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				_, _ = b.s.ChannelEdit(id, &d.ChannelEdit{PermissionOverwrites: ch.PermissionOverwrites}, d.WithContext(recovery))
			}
		}()
		if err = b.transcript(ctx, guild, t); err != nil {
			return err
		}
		t.Closed = time.Now().Unix()
		t.ClosedBy = actor
		book.Items[idx] = t
		if b.saveBook(guild, book) != nil {
			return errBook
		}
		rollback = false
		if t.Archive {
			_, err = b.s.ChannelEdit(id, &d.ChannelEdit{Name: fmt.Sprintf("arsip-%04d", t.Number), PermissionOverwrites: rules[:3]}, opt)
		} else {
			_, err = b.s.ChannelDelete(id, opt)
		}
		b.ticketAudit("close", guild, id, old, err == nil)
		if err != nil {
			return errors.New("Transkrip tersimpan. Periksa kanal yang belum berhasil dihapus atau diarsipkan.")
		}
		return nil
	default:
		return errors.New("Tindakan tidak valid.")
	}
}
func ticketText(m *d.Message) string {
	text := m.Content
	if m.Author != nil && m.Author.Bot && text == "Tiket ditangani oleh <@"+m.Author.ID+">." {
		text = "Tiket ditangani oleh @" + m.Author.Username + "."
	}
	for _, e := range m.Embeds {
		if e.Title != "" || e.Description != "" {
			text += "\n" + e.Title + "\n" + e.Description
		}
	}
	for _, a := range m.Attachments {
		text += "\nLampiran: " + a.Filename + " " + a.URL
	}
	for _, s := range m.StickerItems {
		text += "\nStiker: " + s.Name
	}
	return strings.TrimSpace(text)
}
