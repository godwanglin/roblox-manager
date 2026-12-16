package warden

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

//go:embed eclipse.png
var eclipseArt []byte

func (b *Bot) MemberEvents() bool {
	return b.Status().Connected && b.MemberIntentRequested()
}

func (b *Bot) MemberIntentRequested() bool {
	return b.s.Identify.Intents&discordgo.IntentsGuildMembers != 0
}

func (a Apps) greetingChannel(app string) string {
	switch app {
	case "boosters":
		return a.Boosters.active()
	case "welcome":
		return a.Welcome.active()
	case "goodbye":
		return a.Goodbye.active()
	}
	return ""
}

type Greeting struct {
	welcome     bool
	Title       string `json:"title"`
	Description string `json:"description"`
	Footer      string `json:"footer"`
	Color       int    `json:"color"`
	Banner      []byte `json:"-"`
	Preview     []byte `json:"banner,omitempty"`
	Thumbnail   string `json:"thumbnail,omitempty"`
}

func greeting(app, guild string) Greeting {
	if app == "welcome" {
		return Greeting{true, "Selamat datang, @Luna!",
			"Senang kamu bergabung di " + guild + ". Sapa teman baru di obrolan dan ceritakan apa yang membawamu ke sini.",
			"Sampai jumpa di puncak", 0x9674F5, eclipseArt, nil, ""}
	}
	return Greeting{false, "Sampai jumpa, @Luna!",
		"Terima kasih sudah menjadi bagian dari " + guild + ". Semoga langkah berikutnya membawamu ke tempat yang kamu impikan.",
		"Sampai kita bertemu lagi", 0xEA9262, eclipseArt, nil, ""}
}

func (g Greeting) message(memberID string, test bool) *discordgo.MessageSend {
	embed := &discordgo.MessageEmbed{Description: g.Description, Color: g.Color,
		Footer:    &discordgo.MessageEmbedFooter{Text: g.Footer},
		Timestamp: time.Now().UTC().Format(time.RFC3339)}
	content := g.Title
	allowed := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	if !test && memberID != "" {
		content = strings.Replace(g.Title, "@Luna", "<@"+memberID+">", 1)
		if g.welcome {
			allowed.Users = []string{memberID}
		}
	}
	embed.Image = &discordgo.MessageEmbedImage{URL: "attachment://eclipse.png"}
	return &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{embed},
		Files:   []*discordgo.File{{Name: "eclipse.png", ContentType: "image/png", Reader: bytes.NewReader(g.Banner)}},
		Content: "**" + content + "**", AllowedMentions: allowed}
}

func (b *Bot) sendGreeting(ctx context.Context, ch string, msg *discordgo.MessageSend) error {
	_, err := b.s.ChannelMessageSendComplex(ch, msg, discordgo.WithContext(ctx))
	var re *discordgo.RESTError
	// Only retry an explicit permission refusal. A timeout could mean it was delivered.
	if errors.As(err, &re) && re.Response != nil && re.Response.StatusCode == http.StatusForbidden && re.Message != nil && re.Message.Code == 50013 {
		msg.Files = nil
		msg.Embeds[0].Image = nil
		if author := msg.Embeds[0].Author; author != nil {
			author.IconURL = ""
		}
		_, err = b.s.ChannelMessageSendComplex(ch, msg, discordgo.WithContext(ctx))
	}
	return err
}

func (b *Bot) onMemberAdd(_ *discordgo.Session, m *discordgo.GuildMemberAdd) {
	if m != nil {
		b.memberNotice("welcome", m.Member)
	}
}

func (b *Bot) memberNotice(app string, m *discordgo.Member) {
	if m == nil || m.User == nil || m.User.Bot || m.User.ID == "" || !b.handlesGuild(m.GuildID) {
		return
	}
	ch := b.Apps(m.GuildID).greetingChannel(app)
	if ch == "" {
		return
	}
	server := "server ini"
	if guild, err := b.s.State.Guild(m.GuildID); err == nil {
		server = guild.Name
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	msg := greeting(app, server).withPortrait(fetchPortrait(ctx, m.User)).message(m.User.ID, false)
	if app == "welcome" {
		if gate := b.Apps(m.GuildID).Gate; gate != nil && gate.Enabled {
			msg.Content += "\nMulai di <#" + gate.Entry + ">. " + gate.Instruction()
		}
	}
	if err := b.sendGreeting(ctx, ch, msg); err != nil {
		b.logger.Printf("discord: gagal mengirim %s untuk server %s", app, m.GuildID)
	}
}

func (b *Bot) TestGreeting(ctx context.Context, guild, server, app string, revision uint64) (string, error) {
	b.setupOnce.RLock()
	defer b.setupOnce.RUnlock()
	a := b.Apps(guild)
	if a.Revision != revision {
		return "", ErrStale
	}
	ch := a.greetingChannel(app)
	if ch == "" {
		return "", errors.New("Aktifkan koneksi kanal sebelum mengirim uji.")
	}
	if err := b.checkTarget(ctx, guild, app, ch); err != nil {
		return ch, err
	}
	if app == "boosters" {
		preview, _ := b.BoostPreview(ctx, guild, server)
		if err := b.sendGreeting(ctx, ch, preview.boostMessage("")); err != nil {
			return ch, errors.New("Pesan uji boost gagal dikirim. Periksa akses bot.")
		}
		return ch, nil
	}
	msg := b.GreetingPreviews(ctx, server)[app].message("", true)
	if err := b.sendGreeting(ctx, ch, msg); err != nil {
		return ch, errors.New("Pesan uji gagal dikirim. Periksa akses bot.")
	}
	return ch, nil
}
