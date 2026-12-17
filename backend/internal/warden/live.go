package warden

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"hihu-dashboard/internal/streamers"
)

func (b *Bot) liveLoop(ctx context.Context) {
	b.logger.Printf("tiktok live watcher: every %s", b.cfg.LiveInterval)
	t := time.NewTicker(b.cfg.LiveInterval)
	defer t.Stop()
	for {
		b.scanLive(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// scanLive checks every streamer that has a role, one at a time (gentle on TikTok).
func (b *Bot) scanLive(ctx context.Context) {
	u := b.svc.Universe()
	fails := 0
	var lastErr error
	for _, r := range b.svc.Store.List(u) {
		if !r.LiveEligible() {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		info, err := streamers.CheckLive(c, b.svc.HTTP(), r.TikTok.Username)
		cancel()
		if err != nil {
			fails++
			lastErr = err
			b.svc.Store.Update(u, r.UserID, func(rec *streamers.Record, _ bool) {
				rec.Live.Error, rec.Live.CheckedAt = err.Error(), time.Now().UTC()
			})
		} else {
			b.applyLive(u, r, info)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
	b.setStatus(func(st *Status) {
		st.LastLiveScan = time.Now().UTC()
		st.LiveError = ""
		if lastErr != nil {
			st.LiveError = fmt.Sprintf("%d akun gagal dicek: %v", fails, lastErr)
		}
	})
}

func (b *Bot) applyLive(u string, r streamers.Record, info streamers.LiveInfo) {
	current, ok := b.svc.Store.Get(u, r.UserID)
	if !ok || !current.LiveEligible() || current.TikTok.Username != r.TikTok.Username {
		return
	}
	r = current
	now := time.Now().UTC()
	prev := r.Live
	switch {
	case info.Live && !prev.Live && prev.RoomID != "" && prev.RoomID == info.RoomID:
		// same room as the last announcement: TikTok briefly reported "not live" (or the
		// stream reconnected). No new @everyone, just mark it live again.
		b.svc.Store.Update(u, r.UserID, func(rec *streamers.Record, _ bool) {
			rec.Live.Live, rec.Live.Title, rec.Live.Viewers, rec.Live.CheckedAt, rec.Live.Error = true, info.Title, info.Viewers, now, ""
			rec.Live.EndedAt = time.Time{}
		})
	case info.Live && (!prev.Live || prev.RoomID != info.RoomID):
		// a new live: announce it (once per room)
		if prev.Live {
			b.finishAnnouncements(r, prev)
		}
		var targets []streamers.Announcement
		for guild, a := range b.snapshot() {
			ch := a.Live.active()
			if ch == "" {
				continue
			}
			msg := b.announce(guild, ch, b.forGuild(r, guild), info)
			if msg != "" {
				targets = append(targets, streamers.Announcement{GuildID: guild, ChannelID: ch, MessageID: msg})
			}
		}
		b.svc.Store.Update(u, r.UserID, func(rec *streamers.Record, _ bool) {
			rec.Live = streamers.LiveState{Live: true, RoomID: info.RoomID, Title: info.Title, StartedAt: info.StartedAt,
				Viewers: info.Viewers, Announcements: targets, CheckedAt: now}
			if rec.Live.StartedAt.IsZero() {
				rec.Live.StartedAt = now
			}
			rec.Log("live", "Mulai live TikTok: "+orDash(info.Title))
		})
		b.logger.Printf("tiktok live: @%s (%s) is live", r.TikTok.Username, r.Name)
	case info.Live:
		b.svc.Store.Update(u, r.UserID, func(rec *streamers.Record, _ bool) {
			rec.Live.Title, rec.Live.Viewers, rec.Live.CheckedAt, rec.Live.Error = info.Title, info.Viewers, now, ""
		})
	case prev.Live:
		b.finishAnnouncements(r, prev)
		b.svc.Store.Update(u, r.UserID, func(rec *streamers.Record, _ bool) {
			rec.Live.Live, rec.Live.EndedAt, rec.Live.CheckedAt, rec.Live.Error = false, now, now, ""
			rec.Log("live", "Selesai live TikTok")
		})
	default:
		b.svc.Store.Update(u, r.UserID, func(rec *streamers.Record, _ bool) {
			rec.Live.CheckedAt, rec.Live.Error = now, ""
		})
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (b *Bot) forGuild(r streamers.Record, guild string) streamers.Record {
	if guild != r.Discord.GuildID {
		r.Discord.ID = ""
	}
	return r
}

func (b *Bot) finishAnnouncements(r streamers.Record, prev streamers.LiveState) {
	// An old announcement has no server; find it by its live channel.
	if prev.ChannelID != "" && prev.MessageID != "" {
		for guild, a := range b.snapshot() {
			if a.Live.ChannelID == prev.ChannelID {
				prev.Announcements = append(prev.Announcements, streamers.Announcement{GuildID: guild, ChannelID: prev.ChannelID, MessageID: prev.MessageID})
			}
		}
	}
	for _, target := range prev.Announcements {
		if !b.handlesGuild(target.GuildID) || b.Apps(target.GuildID).Live.active() != target.ChannelID {
			continue
		}
		prev.ChannelID, prev.MessageID = target.ChannelID, target.MessageID
		b.ended(b.forGuild(r, target.GuildID), prev)
	}
}

func (b *Bot) announce(guild, ch string, r streamers.Record, info streamers.LiveInfo) string {
	// A pause or move must not complete while a ping is still in flight.
	b.setupOnce.RLock()
	defer b.setupOnce.RUnlock()
	if !b.handlesGuild(guild) || b.Apps(guild).Live.active() != ch {
		return ""
	}
	msg := liveMessage(r, info)
	if b.localGuild != "" {
		msg.Content = strings.TrimPrefix(msg.Content, "@everyone ")
		msg.AllowedMentions = &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	}
	m, err := b.s.ChannelMessageSendComplex(ch, msg)
	if err != nil {
		b.logger.Printf("discord: live announcement for %s: %v", r.Name, explain(err))
		return ""
	}
	return m.ID
}

func liveMessage(r streamers.Record, info streamers.LiveInfo) *discordgo.MessageSend {
	who := "**@" + r.TikTok.Username + "**"
	if r.Discord.ID != "" {
		who = "<@" + r.Discord.ID + ">"
	}
	link := streamers.LiveURL(r.TikTok.Username)
	title := info.Title
	if title == "" {
		title = "LIVE di TikTok"
	}
	embed := &discordgo.MessageEmbed{
		Title:       title,
		URL:         link,
		Description: fmt.Sprintf("%s sedang live di TikTok sekarang. Yuk mampir!", who),
		Color:       colorRed,
		Author:      &discordgo.MessageEmbedAuthor{Name: "@" + r.TikTok.Username + nick(info.Nickname), URL: link, IconURL: info.Avatar},
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Roblox", Value: "@" + r.Name, Inline: true},
		},
		Footer: &discordgo.MessageEmbedFooter{Text: "Streamer Mount HIHU"},
	}
	if info.Viewers > 0 {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: "Penonton", Value: strconv.Itoa(info.Viewers), Inline: true})
	}
	if info.Cover != "" {
		embed.Image = &discordgo.MessageEmbedImage{URL: info.Cover}
	}
	if !info.StartedAt.IsZero() {
		embed.Timestamp = info.StartedAt.Format(time.RFC3339)
	}
	users := []string{}
	if r.Discord.ID != "" {
		users = append(users, r.Discord.ID)
	}
	return &discordgo.MessageSend{
		Content: "@everyone " + who + " sedang live di TikTok sekarang!",
		Embeds:  []*discordgo.MessageEmbed{embed},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Tonton live", Style: discordgo.LinkButton, URL: link},
		}}},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{discordgo.AllowedMentionTypeEveryone}, Users: users},
	}
}

func nick(n string) string {
	if n == "" {
		return ""
	}
	return " · " + n
}

// ended edits the announcement so the channel shows the live is over (no new ping).
func (b *Bot) ended(r streamers.Record, prev streamers.LiveState) {
	if prev.MessageID == "" || prev.ChannelID == "" {
		return
	}
	who := "**@" + r.TikTok.Username + "**"
	if r.Discord.ID != "" {
		who = "<@" + r.Discord.ID + ">"
	}
	content := who + " sudah selesai live."
	embeds := []*discordgo.MessageEmbed{{
		Title:       "Live selesai",
		Description: fmt.Sprintf("%s · %s", orDash(prev.Title), durationText(prev.StartedAt, time.Now())),
		URL:         "https://www.tiktok.com/@" + r.TikTok.Username,
		Color:       colorGrey,
		Footer:      &discordgo.MessageEmbedFooter{Text: "Streamer Mount HIHU"},
	}}
	comps := []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{Label: "Profil TikTok", Style: discordgo.LinkButton, URL: "https://www.tiktok.com/@" + r.TikTok.Username},
	}}}
	_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID: prev.MessageID, Channel: prev.ChannelID, Content: &content, Embeds: &embeds, Components: &comps,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	})
	if err != nil {
		b.logger.Printf("discord: edit ended live for %s: %v", r.Name, err)
	}
}

func durationText(from, to time.Time) string {
	if from.IsZero() {
		return "durasi tidak diketahui"
	}
	d := to.Sub(from).Round(time.Minute)
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h > 0 {
		return fmt.Sprintf("live %d jam %d menit", h, m)
	}
	return fmt.Sprintf("live %d menit", m)
}
