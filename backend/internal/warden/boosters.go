package warden

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

//go:embed booster.gif
var boosterIcon []byte

func boostCard(server, avatar string, g *discordgo.Guild) Greeting {
	footer := "Server Boost"
	if g != nil {
		server = g.Name
		footer = fmt.Sprintf("%d boost  •  Level %d", g.PremiumSubscriptionCount, g.PremiumTier)
	}
	return Greeting{
		Title:       "🎉 🎉 BOOSTER PARTY 🎉 🎉",
		Preview:     boosterIcon,
		Description: "Terima kasih, @Luna, sudah memberikan boost untuk " + server + "!\n\nBerkat dukunganmu, kita bisa menikmati lebih banyak fitur Discord bersama.\n\nSalam hangat,\nTim " + server,
		Footer:      footer, Color: 0xC476F1, Thumbnail: avatar,
	}
}

func (g Greeting) boostMessage(id string) *discordgo.MessageSend {
	allowed := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	content := ""
	if id != "" {
		content = "<@" + id + ">"
		allowed.Users = []string{id}
		g.Description = strings.Replace(g.Description, "@Luna", content, 1)
	}
	embed := &discordgo.MessageEmbed{Author: &discordgo.MessageEmbedAuthor{Name: g.Title, IconURL: "attachment://booster.gif"}, Description: g.Description, Color: g.Color,
		Footer: &discordgo.MessageEmbedFooter{Text: g.Footer}, Timestamp: time.Now().UTC().Format(time.RFC3339)}
	if g.Thumbnail != "" {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: g.Thumbnail}
	}
	return &discordgo.MessageSend{Content: content, Embeds: []*discordgo.MessageEmbed{embed}, AllowedMentions: allowed,
		Files: []*discordgo.File{{Name: "booster.gif", ContentType: "image/gif", Reader: bytes.NewReader(boosterIcon)}}}
}

func (b *Bot) BoostPreview(ctx context.Context, guild, server string) (Greeting, string) {
	b.s.State.RLock()
	user := b.s.State.User
	b.s.State.RUnlock()
	avatar := ""
	if user != nil {
		avatar = user.AvatarURL("128")
	}
	g, err := b.s.Guild(guild, discordgo.WithContext(ctx))
	card := boostCard(server, avatar, g)
	if err != nil || g == nil || user == nil {
		return card, "Pengaturan boost belum bisa diperiksa."
	}
	if g.SystemChannelID == "" || g.SystemChannelFlags&discordgo.SystemChannelFlagsSuppressPremium != 0 {
		return card, "Pilih kanal pesan sistem dan aktifkan notifikasi boost di pengaturan server Discord."
	}
	p, err := b.s.UserChannelPermissions(user.ID, g.SystemChannelID, discordgo.WithContext(ctx))
	if err != nil || p&(discordgo.PermissionViewChannel|discordgo.PermissionAdministrator) == 0 {
		return card, "Pastikan bot dapat melihat kanal pesan sistem Discord."
	}
	return card, ""
}

// Discord emits one system message per notification, including repeat boosts
// by the same member. Suppress replayed IDs, never the member ID.
func (b *Bot) onBoost(_ *discordgo.Session, e *discordgo.MessageCreate) {
	if e == nil || e.Message == nil || !b.handlesGuild(e.GuildID) || e.ID == "" || e.Author == nil || e.Author.Bot || e.Author.ID == "" || e.WebhookID != "" {
		return
	}
	switch e.Type {
	case discordgo.MessageTypeUserPremiumGuildSubscription, discordgo.MessageTypeUserPremiumGuildSubscriptionTierOne,
		discordgo.MessageTypeUserPremiumGuildSubscriptionTierTwo, discordgo.MessageTypeUserPremiumGuildSubscriptionTierThree:
	default:
		return
	}
	ch := b.Apps(e.GuildID).Boosters.active()
	if ch == "" {
		return
	}
	b.mu.Lock()
	if slices.Contains(b.boostIDs[:], e.ID) {
		b.mu.Unlock()
		return
	}
	b.boostIDs[b.boostCursor] = e.ID
	b.boostCursor = (b.boostCursor + 1) % len(b.boostIDs)
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stats, stop := context.WithTimeout(ctx, 6*time.Second)
	g, err := b.s.Guild(e.GuildID, discordgo.WithContext(stats))
	stop()
	if err != nil {
		g = nil
	}
	card := boostCard("server ini", e.Author.AvatarURL("128"), g)
	if b.Apps(e.GuildID).Boosters.active() != ch {
		return
	}
	if err = b.sendGreeting(ctx, ch, card.boostMessage(e.Author.ID)); err != nil {
		b.logger.Printf("discord: ucapan boost gagal dikirim untuk server %s", e.GuildID)
	}
}
