package warden

import (
	"context"
	"errors"
	"slices"
	"strings"

	d "github.com/bwmarrin/discordgo"
)

func (b *Bot) activeChat(ctx context.Context, guild, id string) (Ticket, error) {
	if !b.handlesGuild(guild) || !ticketID.MatchString(id) {
		return Ticket{}, errors.New("Server atau kanal tidak sesuai.")
	}
	book, err := b.book(guild)
	if err != nil {
		return Ticket{}, err
	}
	idx := slices.IndexFunc(book.Items, func(t Ticket) bool { return t.Channel == id && t.Closed == 0 })
	if idx < 0 {
		return Ticket{}, errors.New("Tiket tidak aktif. Muat ulang daftar tiket.")
	}
	t := book.Items[idx]
	channel, err := b.s.Channel(id, d.WithContext(ctx))
	if err != nil || channel == nil || channel.ID != id || channel.GuildID != guild || channel.Type != d.ChannelTypeGuildText {
		return Ticket{}, errors.New("Kanal tiket tidak tersedia.")
	}
	b.s.State.RLock()
	me := b.s.State.User
	b.s.State.RUnlock()
	if me == nil {
		return Ticket{}, errors.New("Bot belum siap.")
	}
	private, owner := false, false
	for _, r := range channel.PermissionOverwrites {
		if r.ID == guild && r.Deny&d.PermissionViewChannel != 0 {
			private = true
		}
		if r.Allow&d.PermissionViewChannel != 0 {
			switch r.ID {
			case t.Owner:
				owner = true
			case t.Staff, me.ID:
			default:
				return Ticket{}, errors.New("Akses kanal berubah. Periksa izin tiket sebelum melanjutkan.")
			}
		}
	}
	if !private || !owner {
		return Ticket{}, errors.New("Izin privat tiket tidak sesuai. Periksa kanal di Discord.")
	}
	return t, nil
}

func (b *Bot) TicketChat(ctx context.Context, guild, id string) ([]TranscriptLine, error) {
	t, err := b.activeChat(ctx, guild, id)
	if err != nil {
		return nil, err
	}
	batch, err := b.s.ChannelMessages(id, 100, "", "", "", d.WithContext(ctx))
	if err != nil {
		return nil, errors.New("Gagal membaca pesan Discord.")
	}
	lines := make([]TranscriptLine, 0, len(batch))
	for _, m := range batch {
		if m.Author == nil {
			continue
		}
		text := ticketText(m)
		if text == "" {
			text = "(Isi pesan tidak tersedia)"
		}
		text = strings.ReplaceAll(text, "<@&"+t.Staff+">", "@Petugas")
		text = strings.ReplaceAll(text, "<@"+t.Owner+">", "@"+t.Roblox)
		lines = append(lines, TranscriptLine{m.Author.Username, m.Author.ID, text, m.Timestamp})
	}
	slices.Reverse(lines)
	return lines, nil
}

func (b *Bot) ReplyTicket(ctx context.Context, guild, id, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || discordLength(text) > 1900 {
		return errors.New("Isi balasan 1–1900 karakter.")
	}
	if !b.OnlineFor(guild) {
		return errors.New("Gateway belum terhubung.")
	}
	if !b.helpMu.TryLock() {
		return errors.New("Tiket sedang diproses. Coba lagi.")
	}
	defer b.helpMu.Unlock()
	t, err := b.activeChat(ctx, guild, id)
	if err != nil {
		return err
	}
	if t.Claimed != "Dashboard" {
		return errors.New("Hanya tiket yang diambil melalui dashboard yang bisa dibalas dari web.")
	}
	notice := &d.MessageSend{Content: "**Tim bantuan**\n" + text, AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}}, Flags: d.MessageFlagsSuppressEmbeds}
	sent, err := b.s.ChannelMessageSendComplex(id, notice, d.WithContext(ctx), d.WithRestRetries(0))
	if err != nil || sent == nil || sent.ID == "" {
		return errors.New("Pengiriman belum terkonfirmasi. Periksa percakapan sebelum mencoba lagi.")
	}
	return nil
}
