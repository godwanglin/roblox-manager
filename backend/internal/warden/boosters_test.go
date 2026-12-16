package warden

import (
	"bytes"
	"encoding/json"
	"image/gif"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestBoostNotifications(t *testing.T) {
	b, writes := testBot(t)
	ctx := t.Context()
	if _, err := b.Change(ctx, primary, "boosters", Link{third, true}, 0); err == nil {
		t.Fatal("cross-guild link")
	}
	if _, err := b.Change(ctx, primary, "boosters", Link{first, true}, 0); err != nil || len(*writes) != 0 {
		t.Fatal("link should not send a message")
	}
	saved, err := ReadApps(filepath.Dir(b.statePath), primary, primary)
	if err != nil || saved.Boosters.active() != first {
		t.Fatal("missing link")
	}
	event := &discordgo.MessageCreate{Message: &discordgo.Message{ID: "1", GuildID: primary, Author: &discordgo.User{ID: second}}}
	b.onBoost(b.s, event)
	event.Type = discordgo.MessageTypeUserPremiumGuildSubscription
	event.GuildID = other
	b.onBoost(b.s, event)
	event.GuildID = primary
	event.Author.Bot = true
	b.onBoost(b.s, event)
	event.Author.Bot = false
	if len(*writes) != 0 {
		t.Fatal("unexpected boost")
	}
	for i, kind := range []discordgo.MessageType{8, 8, 9, 10, 11} {
		event.ID = string(rune('1' + i))
		event.Type = kind
		b.onBoost(b.s, event)
		b.onBoost(b.s, event)
	}
	if len(*writes) != 5 {
		t.Fatalf("wrong number of messages %v", *writes)
	}
	for _, w := range *writes {
		if w != "POST /channels/"+first+"/messages" {
			t.Fatal("wrong boost destination")
		}
	}
	if _, err := b.TestGreeting(ctx, primary, "Test", "boosters", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Change(ctx, primary, "boosters", Link{first, false}, 1); err != nil {
		t.Fatal(err)
	}
	event.ID = "6"
	b.onBoost(b.s, event)
	if len(*writes) != 6 {
		t.Fatal("wrong send count after sample and pause")
	}
}

func TestBoostCard(t *testing.T) {
	card := boostCard("", "avatar", &discordgo.Guild{Name: "Eclipse", PremiumSubscriptionCount: 12, PremiumTier: 2})
	msg := card.boostMessage(second)
	embed := msg.Embeds[0]
	if embed.Thumbnail.URL != "avatar" || embed.Footer.Text != "12 boost  •  Level 2" || !strings.Contains(embed.Description, "<@"+second+">") || len(msg.AllowedMentions.Users) != 1 || msg.AllowedMentions.Users[0] != second || len(msg.AllowedMentions.Parse) > 0 {
		t.Fatal("incorrect boost card")
	}
	sample := card.boostMessage("")
	if len(sample.Files) != 1 || sample.Embeds[0].Author.IconURL != "attachment://"+sample.Files[0].Name || sample.Embeds[0].Author.Name != card.Title {
		t.Fatal("booster icon not attached")
	}
	animation, err := gif.DecodeAll(sample.Files[0].Reader)
	if err != nil || len(animation.Image) < 2 || animation.LoopCount != 0 || bytes.Equal(animation.Image[0].Pix, animation.Image[1].Pix) || !bytes.Equal(card.Preview, boosterIcon) {
		t.Fatal("invalid animated preview")
	}
	if sample.Content != "" || len(sample.AllowedMentions.Users)+len(sample.AllowedMentions.Parse) > 0 || !strings.Contains(sample.Embeds[0].Description, "@Luna") {
		t.Fatal("sample can ping")
	}
}

func TestBoostPreviewSuppressed(t *testing.T) {
	b, _ := testBot(t)
	b.s.Client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		raw, _ := json.Marshal(map[string]any{"id": primary, "system_channel_id": first, "system_channel_flags": 2})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})
	if _, warning := b.BoostPreview(t.Context(), primary, "Test"); warning == "" {
		t.Fatal("missing warning")
	}
}
