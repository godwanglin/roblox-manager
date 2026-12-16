package warden

import (
	"context"
	"errors"
	"slices"
	"time"

	d "github.com/bwmarrin/discordgo"
)

func (b *Bot) editCard(ctx context.Context, ch, id string, card RoleCard) error {
	m := card.message()
	_, err := b.s.ChannelMessageEditComplex(&d.MessageEdit{Channel: ch, ID: id, Embeds: &m.Embeds, Components: &m.Components, AllowedMentions: m.AllowedMentions}, d.WithContext(ctx))
	return err
}

// Slots follow Discord's chronological message order, even after a reorder.
// If a slot disappeared, rebuild the suffix so a new message cannot jump ahead.
func (b *Bot) ChangeRoles(ctx context.Context, guild string, revision uint64, config RoleConfig) (Result, error) {
	if !b.setupOnce.TryLock() {
		return Result{Before: b.Apps(guild)}, errors.New("Bot sedang menyinkronkan koneksi. Coba lagi.")
	}
	defer b.setupOnce.Unlock()
	prev := b.Apps(guild)
	out := Result{Before: prev, Apps: prev}
	if prev.Revision != revision {
		return out, ErrStale
	}
	if g := prev.Gate; g != nil && g.Enabled {
		ids := map[string]bool{}
		for _, card := range config.Cards {
			for _, btn := range card.Buttons {
				ids[btn.RoleID] = true
			}
		}
		if !config.Enabled || config.ChannelID != g.Entry || slices.ContainsFunc(g.Roles, func(id string) bool { return !ids[id] }) {
			return out, errors.New("Ubah atau nonaktifkan Access Gate sebelum melepas kanal atau role persyaratan.")
		}
	}
	old := prev.RolePanel
	if old == nil {
		old = &RolePanel{}
	}
	if err := config.validate(nil); err != nil {
		return out, err
	}
	if config.ChannelID != "" && (config.Enabled || config.ChannelID != old.ChannelID) {
		if err := b.checkTarget(ctx, guild, "roles", config.ChannelID); err != nil {
			return out, err
		}
	}
	if config.Enabled || len(config.Cards) > 0 && !sameCards(config.Cards, old.Cards) {
		options, err := b.RoleOptions(ctx, guild)
		if err != nil {
			return out, err
		}
		if err = config.validate(options); err != nil {
			return out, err
		}
	}
	panel := &RolePanel{RoleConfig: config, Reactions: true}
	if config.Enabled {
		var available []string
		for _, card := range config.Cards {
			for _, btn := range card.Buttons {
				if !customReaction.MatchString(btn.Emoji) {
					continue
				}
				if available == nil {
					var err error
					available, err = b.RoleEmojis(ctx, guild)
					if err != nil {
						return out, err
					}
				}
				if !slices.Contains(available, btn.Emoji) {
					return out, errors.New("Pilih emoji aktif dari server ini.")
				}
			}
		}
	}
	reused := 0
	committed := false
	defer func() {
		if committed {
			return
		}
		recovery, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		for i, id := range panel.Messages {
			if i < reused {
				_ = b.editCard(recovery, old.ChannelID, id, old.Cards[i])
			} else {
				_ = b.s.ChannelMessageDelete(panel.ChannelID, id, d.WithContext(recovery))
			}
		}
	}()
	if config.Enabled {
		for i, card := range config.Cards {
			if config.ChannelID == old.active() && i == reused && i < len(old.Messages) && i < len(old.Cards) && (!old.Reactions || slices.EqualFunc(card.Buttons, old.Cards[i].Buttons, func(a, b RoleButton) bool { return a.RoleID == b.RoleID && a.Emoji == b.Emoji })) {
				id := old.Messages[i]
				err := b.editCard(ctx, config.ChannelID, id, card)
				if err == nil {
					panel.Messages = append(panel.Messages, id)
					reused++
					continue
				}
				if !missingMessage(err) {
					return out, errors.New("Kartu gagal diperbarui. Periksa emoji, gambar, dan izin bot lalu sinkronkan lagi.")
				}
			}
			msg, err := b.s.ChannelMessageSendComplex(config.ChannelID, card.message(), d.WithContext(ctx))
			if err != nil || msg == nil || msg.ID == "" {
				return out, errors.New("Kartu gagal dikirim. Periksa emoji, gambar, dan izin bot lalu sinkronkan lagi.")
			}
			panel.Messages = append(panel.Messages, msg.ID)
		}
	}
	if config.Enabled {
		for i, card := range config.Cards {
			for _, btn := range card.Buttons {
				_, api := reactionParts(btn.Emoji)
				if err := b.s.MessageReactionAdd(config.ChannelID, panel.Messages[i], api, d.WithContext(ctx)); err != nil {
					return out, errors.New("Gagal memasang reaksi. Periksa emoji dan izin Tambahkan Reaksi.")
				}
			}
		}
	}
	next := prev
	next.RolePanel = panel
	next.Revision++
	if err := b.persist(guild, next, ""); err != nil {
		return out, errors.New("Kartu gagal disimpan. Periksa penyimpanan lokal.")
	}
	committed = true
	out.Apps = next
	for _, id := range old.Messages[reused:] {
		if err := b.s.ChannelMessageDelete(old.ChannelID, id, d.WithContext(ctx)); err != nil && !missingMessage(err) {
			out.Warning = "Tersimpan. Ada pesan lama yang gagal dihapus. Tombol lamanya sudah tidak aktif."
		}
	}
	return out, nil
}

func sameCards(a, b []RoleCard) bool {
	return slices.EqualFunc(a, b, func(x, y RoleCard) bool { return x.prefix() == y.prefix() })
}
