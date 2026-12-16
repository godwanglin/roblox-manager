package warden

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
)

var inviteCodePattern = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func (b *Bot) validInvite(ctx context.Context, guild string, a Apps) (bool, error) {
	if a.InviteCode == "" {
		return false, nil
	}
	if !inviteCodePattern.MatchString(a.InviteCode) {
		return false, errors.New("Kode undangan tidak valid.")
	}
	inv, err := b.s.Invite(a.InviteCode, discordgo.WithContext(ctx))
	var re *discordgo.RESTError
	if errors.As(err, &re) && re.Response != nil && re.Response.StatusCode == http.StatusNotFound && re.Message != nil && re.Message.Code == 10006 {
		return false, nil
	}
	if err != nil || inv == nil || inv.Guild == nil || inv.Guild.ID != guild || inv.Channel == nil || inv.Channel.ID != a.Invite.ChannelID || inv.Code != a.InviteCode {
		return false, errors.New("Undangan belum dapat diverifikasi. Coba lagi nanti.")
	}
	return true, nil
}

func (b *Bot) publishInvite(ctx context.Context, a *Apps) error {
	opt := discordgo.WithContext(ctx)
	ch := a.Invite.ChannelID
	fresh := a.InviteCode == ""
	if fresh {
		inv, err := b.s.ChannelInviteCreate(ch, discordgo.Invite{Unique: true}, opt)
		if err != nil || inv == nil || !inviteCodePattern.MatchString(inv.Code) || inv.MaxAge != 0 || inv.MaxUses != 0 || inv.Temporary || inv.ExpiresAt != nil {
			return errors.New("Gagal membuat undangan permanen. Periksa izin dan pengaturan server.")
		}
		a.InviteCode = inv.Code
	}
	link := "https://discord.gg/" + a.InviteCode
	embeds := []*discordgo.MessageEmbed{{Author: &discordgo.MessageEmbedAuthor{Name: "ECLIPSE   •   ORBIT"}, Title: "Ajak teman bergabung", Description: "Salin tautan ini untuk mengundang teman ke server kita.\n\n" + link, Color: 0x9674F5, Footer: &discordgo.MessageEmbedFooter{Text: "Undangan resmi server"}}}
	buttons := []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.Button{Style: discordgo.LinkButton, Label: "Buka undangan", URL: link}}}}
	mentions := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	var msg *discordgo.Message
	var err error
	if a.InviteMessageID != "" {
		msg, err = b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{Channel: ch, ID: a.InviteMessageID, Embeds: &embeds, Components: &buttons, AllowedMentions: mentions}, opt)
	}
	if a.InviteMessageID == "" || missingMessage(err) {
		msg, err = b.s.ChannelMessageSendComplex(ch, &discordgo.MessageSend{Embeds: embeds, Components: buttons, AllowedMentions: mentions}, opt)
	}
	if err != nil || msg == nil || msg.ID == "" {
		if fresh {
			_, _ = b.s.InviteDelete(a.InviteCode, opt)
		}
		return errors.New("Panel undangan gagal dikirim. Periksa izin bot.")
	}
	a.InviteMessageID = msg.ID
	return nil
}

// Called under setupOnce, including automatic renewals.
func (b *Bot) changeInvite(ctx context.Context, guild string, prev, next Apps) (Result, error) {
	out := Result{Before: prev, Apps: prev}
	moved := prev.Invite.ChannelID != next.Invite.ChannelID
	if moved {
		next.InviteCode = ""
		next.InviteMessageID = ""
	}
	if next.Invite.Enabled {
		valid, err := b.validInvite(ctx, guild, next)
		if err != nil {
			return out, err
		}
		if !valid {
			next.InviteCode = ""
		}
		if err := b.publishInvite(ctx, &next); err != nil {
			return out, err
		}
	}
	next.Revision++
	if err := b.persist(guild, next, ""); err != nil {
		return out, errors.New("Koneksi undangan gagal disimpan. Periksa penyimpanan lokal.")
	}
	out.Apps = next
	if moved && prev.InviteMessageID != "" {
		embeds := []*discordgo.MessageEmbed{{Title: "Tautan undangan tidak lagi ditampilkan di sini", Color: colorGrey}}
		_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: prev.InviteMessageID, Channel: prev.Invite.ChannelID, Embeds: &embeds, Components: &[]discordgo.MessageComponent{}}, discordgo.WithContext(ctx))
		if err != nil && !missingMessage(err) {
			out.Warning = "Koneksi tersimpan, tetapi panel lama tidak dapat diperbarui."
		}
	}
	return out, nil
}

func (b *Bot) renewInvite(ctx context.Context, guild string, a Apps, al *audit.Log) error {
	if a.Invite.active() == "" {
		return nil
	}
	valid, err := b.validInvite(ctx, guild, a)
	if err != nil || valid {
		return err
	}
	if !b.setupOnce.TryLock() {
		return nil
	}
	defer b.setupOnce.Unlock()
	if b.Apps(guild) != a {
		return nil
	}
	if err := b.checkTarget(ctx, guild, "invite", a.Invite.ChannelID); err != nil {
		return err
	}
	next := a
	next.InviteCode = ""
	result, err := b.changeInvite(ctx, guild, a, next)
	a.InviteCode = ""
	before, _ := json.Marshal(a)
	event := audit.Event{Action: "discord.apps.invite.renew", Target: guild + "/" + a.Invite.ChannelID, Before: before, Detail: result.Apps.InviteMessageID, OK: err == nil}
	if err != nil {
		event.Error = err.Error()
	}
	al.Write(event)
	return err
}

func (b *Bot) WatchInvites(ctx context.Context, al *audit.Log) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		for guild, a := range b.snapshot() {
			if !b.handlesGuild(guild) {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			check, cancel := context.WithTimeout(ctx, 25*time.Second)
			if err := b.renewInvite(check, guild, a, al); err != nil {
				b.logger.Printf("discord: pemeriksaan undangan gagal untuk %s: %v", guild, err)
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
