// Package warden is the Discord bot "Eclipse Warden" running inside the dashboard
// backend (gateway connection, so it shows online and needs no public URL).
//
//   - On start it makes sure the server has the category (DISCORD_CATEGORY), the claim
//     channel (DISCORD_CLAIM_CHANNEL) with a "Daftar Streamer" button, and the live channel
//     (DISCORD_LIVE_CHANNEL); missing ones are created, existing ones are reused.
//   - The button opens a form (Roblox + TikTok). The Discord account is the clicker.
//     Valid forms become pending requests that an admin approves in the dashboard.
//   - Every LIVE_CHECK_INTERVAL it checks TikTok LIVE of every streamer with a role and
//     announces new lives in the live channel with @everyone.
package warden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"

	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/streamers"
)

const (
	idRegister = "ew:register"
	idForm     = "ew:form"
	idRoblox   = "roblox"
	idTikTok   = "tiktok"
	colorRed   = 0xC41016
	colorGrey  = 0x4A4A50
	colorOK    = 0x2ECC71 // green: sent / approved
	colorFail  = 0xE74C3C // red: not sent / rejected
	colorWarn  = 0xF1C40F // yellow: sent, admin checks something by hand
)

type state struct {
	CategoryID     string `json:"categoryId"`
	ClaimChannelID string `json:"claimChannelId"`
	ClaimMessageID string `json:"claimMessageId"`
	LiveChannelID  string `json:"liveChannelId"`
}

// Status is shown on the dashboard's Streamer page.
type Status struct {
	Connected    bool      `json:"connected"`
	BotName      string    `json:"botName,omitempty"`
	ClaimChannel string    `json:"claimChannel,omitempty"`
	LiveChannel  string    `json:"liveChannel,omitempty"`
	SetupError   string    `json:"setupError,omitempty"`
	LiveError    string    `json:"liveError,omitempty"`
	LastLiveScan time.Time `json:"lastLiveScan,omitempty"`
}

type Bot struct {
	cfg    *config.Config
	svc    *streamers.Service
	logger *log.Logger
	s      *discordgo.Session
	guild  string

	mu        sync.Mutex
	st        state
	statePath string
	status    Status
	setupOnce sync.Mutex
}

// Start connects the bot. Returns nil (and no error) when the bot isn't configured.
func Start(ctx context.Context, cfg *config.Config, svc *streamers.Service, logger *log.Logger) (*Bot, error) {
	if cfg.DiscordToken == "" || cfg.DiscordGuildID == "" {
		return nil, nil
	}
	s, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		return nil, err
	}
	s.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMembers
	b := &Bot{cfg: cfg, svc: svc, logger: logger, s: s, guild: cfg.DiscordGuildID, statePath: filepath.Join(cfg.DataDir, "discord_state.json")}
	b.loadState()

	s.AddHandler(b.onReady)
	s.AddHandler(b.onInteraction)
	s.AddHandler(b.onMemberRemove)
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Disconnect) {
		b.setStatus(func(st *Status) { st.Connected = false })
		logger.Printf("discord bot: disconnected, reconnecting")
	})
	// discordgo reconnects by itself; a resumed session sends Connect/Resumed, not Ready
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Connect) {
		b.setStatus(func(st *Status) { st.Connected = true })
	})
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Resumed) {
		b.setStatus(func(st *Status) { st.Connected = true })
		logger.Printf("discord bot: session resumed")
	})
	if err := s.Open(); err != nil {
		// 4014 = "Server Members Intent" is off in the Developer Portal. It only powers the
		// instant "left the server" event; the periodic tracker still catches leavers.
		if !strings.Contains(err.Error(), "4014") {
			return nil, fmt.Errorf("discord gateway: %w", err)
		}
		logger.Printf("discord bot: Server Members Intent is off, running without instant leave events")
		s.Close()
		s.Identify.Intents = discordgo.IntentsGuilds
		if err := s.Open(); err != nil {
			return nil, fmt.Errorf("discord gateway: %w", err)
		}
	}
	svc.Notify = b.dm
	svc.BotStatus = func() any { return b.Status() }
	svc.BotSetup = func() error {
		err := b.setup()
		b.setStatus(func(st *Status) {
			st.SetupError = ""
			if err != nil {
				st.SetupError = err.Error()
			}
		})
		return err
	}
	go b.liveLoop(ctx)
	go func() {
		<-ctx.Done()
		s.Close()
	}()
	return b, nil
}

func (b *Bot) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

func (b *Bot) setStatus(fn func(*Status)) {
	b.mu.Lock()
	fn(&b.status)
	b.mu.Unlock()
}

func (b *Bot) loadState() {
	if raw, err := os.ReadFile(b.statePath); err == nil {
		json.Unmarshal(raw, &b.st)
	}
}

func (b *Bot) saveState() {
	b.mu.Lock()
	raw, _ := json.MarshalIndent(b.st, "", "  ")
	b.mu.Unlock()
	tmp := b.statePath + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		os.Rename(tmp, b.statePath)
	}
}

// ---------------------------------------------------------------- setup

func (b *Bot) onReady(s *discordgo.Session, r *discordgo.Ready) {
	b.setStatus(func(st *Status) { st.Connected, st.BotName = true, r.User.Username })
	b.logger.Printf("discord bot %s connected", r.User.Username)
	go func() {
		if err := b.setup(); err != nil {
			b.logger.Printf("discord setup: %v", err)
			b.setStatus(func(st *Status) { st.SetupError = err.Error() })
		} else {
			b.setStatus(func(st *Status) { st.SetupError = "" })
		}
	}()
}

func explain(err error) error {
	var re *discordgo.RESTError
	if errors.As(err, &re) && re.Response != nil && re.Response.StatusCode == 403 {
		return errors.New("bot kurang izin (403). Undang ulang bot dengan link izin terbaru (Manage Channels, Manage Roles, Send Messages, Embed Links, Mention Everyone)")
	}
	return err
}

func sameName(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "-")) }
	return norm(a) == norm(b)
}

// setup finds or creates the category + both channels and (re)posts the claim panel.
func (b *Bot) setup() error {
	b.setupOnce.Lock()
	defer b.setupOnce.Unlock()
	chans, err := b.s.GuildChannels(b.guild)
	if err != nil {
		return explain(err)
	}
	botID := b.s.State.User.ID
	byID := map[string]*discordgo.Channel{}
	for _, c := range chans {
		byID[c.ID] = c
	}
	find := func(saved string, typ discordgo.ChannelType, name, parent string) *discordgo.Channel {
		if c, ok := byID[saved]; ok && saved != "" && c.Type == typ {
			return c
		}
		var any *discordgo.Channel
		for _, c := range chans {
			if c.Type == typ && sameName(c.Name, name) {
				if parent == "" || c.ParentID == parent {
					return c
				}
				if any == nil {
					any = c
				}
			}
		}
		return any
	}

	b.mu.Lock()
	st := b.st
	b.mu.Unlock()

	cat := find(st.CategoryID, discordgo.ChannelTypeGuildCategory, b.cfg.DiscordCategory, "")
	if cat == nil {
		cat, err = b.s.GuildChannelCreateComplex(b.guild, discordgo.GuildChannelCreateData{Name: b.cfg.DiscordCategory, Type: discordgo.ChannelTypeGuildCategory})
		if err != nil {
			return fmt.Errorf("buat kategori %s: %w", b.cfg.DiscordCategory, explain(err))
		}
		b.logger.Printf("discord: created category %s", cat.Name)
	}

	// only the bot posts in its own channels; everyone else reads
	readOnly := []*discordgo.PermissionOverwrite{
		{ID: b.guild, Type: discordgo.PermissionOverwriteTypeRole, Deny: discordgo.PermissionSendMessages},
		{ID: botID, Type: discordgo.PermissionOverwriteTypeMember, Allow: discordgo.PermissionViewChannel | discordgo.PermissionSendMessages |
			discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory | discordgo.PermissionMentionEveryone},
	}
	mk := func(saved, name, topic string) (*discordgo.Channel, error) {
		if c := find(saved, discordgo.ChannelTypeGuildText, name, cat.ID); c != nil {
			return c, nil
		}
		c, err := b.s.GuildChannelCreateComplex(b.guild, discordgo.GuildChannelCreateData{
			Name: name, Type: discordgo.ChannelTypeGuildText, ParentID: cat.ID, Topic: topic, PermissionOverwrites: readOnly,
		})
		if err != nil {
			return nil, fmt.Errorf("buat channel #%s: %w", name, explain(err))
		}
		b.logger.Printf("discord: created channel #%s", c.Name)
		return c, nil
	}
	claim, err := mk(st.ClaimChannelID, b.cfg.DiscordClaim, "Daftar jadi streamer Mount HIHU: klik tombol Daftar Streamer.")
	if err != nil {
		return err
	}
	live, err := mk(st.LiveChannelID, b.cfg.DiscordLive, "Notifikasi otomatis saat streamer Mount HIHU sedang live di TikTok.")
	if err != nil {
		return err
	}

	b.mu.Lock()
	b.st.CategoryID, b.st.ClaimChannelID, b.st.LiveChannelID = cat.ID, claim.ID, live.ID
	msgID := b.st.ClaimMessageID
	b.mu.Unlock()

	panel := b.panel()
	if msgID != "" {
		if _, err := b.s.ChannelMessage(claim.ID, msgID); err == nil {
			_, err = b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: msgID, Channel: claim.ID, Embeds: &panel.Embeds, Components: &panel.Components})
			if err != nil {
				return fmt.Errorf("perbarui pesan pendaftaran: %w", explain(err))
			}
		} else {
			msgID = ""
		}
	}
	if msgID == "" {
		m, err := b.s.ChannelMessageSendComplex(claim.ID, panel)
		if err != nil {
			return fmt.Errorf("kirim pesan pendaftaran ke #%s: %w", claim.Name, explain(err))
		}
		msgID = m.ID
	}
	b.mu.Lock()
	b.st.ClaimMessageID = msgID
	b.mu.Unlock()
	b.saveState()
	b.setStatus(func(st *Status) { st.ClaimChannel, st.LiveChannel = claim.Name, live.Name })
	b.logger.Printf("discord: ready in #%s and #%s", claim.Name, live.Name)
	return nil
}

func (b *Bot) panel() *discordgo.MessageSend {
	group := "https://www.roblox.com/communities/" + strconv.FormatInt(b.cfg.StreamerGroupID, 10)
	rules := []string{
		"Akun Roblox sudah join komunitas **Eclipse Ascenders**",
	}
	if min := b.svc.Settings.Get().MinSummits; min > 0 {
		rules = append(rules, fmt.Sprintf("Sudah mencapai minimal **%d summit** di Mount HIHU", min))
	}
	rules = append(rules, "Punya akun TikTok (tidak private)", "Sudah ada di server Discord ini")
	list := ""
	for i, r := range rules {
		list += fmt.Sprintf("%d. %s\n", i+1, r)
	}
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title: "Daftar streamer Mount HIHU",
			Description: "Streamer dapat fitur khusus di Mount HIHU: interaksi penonton, title **STREAMER**, dan pengumuman otomatis di <#" + b.liveChannelID() + "> setiap kamu live di TikTok.\n\n" +
				"**Syarat**\n" + list + "\n" +
				"Klik **Daftar streamer**, isi username Roblox dan TikTok. Admin akan mengecek lalu menyetujui. Hasilnya dikirim lewat DM.\n" +
				"Sudah punya role streamer di game? Daftar di sini juga, langsung diterima otomatis supaya live kamu ikut diumumkan.",
			Color: colorRed,
		}},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Daftar streamer", Style: discordgo.PrimaryButton, CustomID: idRegister},
			discordgo.Button{Label: "Komunitas Roblox", Style: discordgo.LinkButton, URL: group},
		}}},
	}
}

func (b *Bot) liveChannelID() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st.LiveChannelID
}

// ---------------------------------------------------------------- interactions

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID != b.guild || i.Member == nil || i.Member.User == nil {
		return
	}
	switch i.Type {
	case discordgo.InteractionMessageComponent:
		if i.MessageComponentData().CustomID == idRegister {
			b.openForm(i)
		}
	case discordgo.InteractionModalSubmit:
		if i.ModalSubmitData().CustomID == idForm {
			b.submitForm(i)
		}
	}
}

func (b *Bot) openForm(i *discordgo.InteractionCreate) {
	err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID: idForm,
			Title:    "Daftar streamer",
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{
					CustomID: idRoblox, Label: "Username Roblox", Style: discordgo.TextInputShort,
					Placeholder: "username, bukan display name", Required: true, MinLength: 3, MaxLength: 32,
				}}},
				discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{
					CustomID: idTikTok, Label: "Username TikTok", Style: discordgo.TextInputShort,
					Placeholder: "@namatiktok", Required: true, MinLength: 2, MaxLength: 60,
				}}},
			},
		},
	})
	if err != nil {
		b.logger.Printf("discord: open form: %v", err)
	}
}

func formValue(d discordgo.ModalSubmitInteractionData, id string) string {
	for _, row := range d.Components {
		r, ok := row.(*discordgo.ActionsRow)
		if !ok {
			continue
		}
		for _, c := range r.Components {
			if t, ok := c.(*discordgo.TextInput); ok && t.CustomID == id {
				return strings.TrimSpace(t.Value)
			}
		}
	}
	return ""
}

func (b *Bot) submitForm(i *discordgo.InteractionCreate) {
	// the checks take a few seconds: acknowledge now (only the player sees the answer)
	if err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		b.logger.Printf("discord: defer: %v", err)
		return
	}
	d := i.ModalSubmitData()
	roblox, tiktok := formValue(d, idRoblox), formValue(d, idTikTok)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	res := b.svc.SubmitFromDiscord(ctx, i.Member.User.ID, roblox, tiktok)

	var embed *discordgo.MessageEmbed
	comps := []discordgo.MessageComponent{}
	if len(res.Problems) > 0 {
		embed = &discordgo.MessageEmbed{
			Title:       "Pendaftaran belum bisa dikirim",
			Description: "- " + strings.Join(res.Problems, "\n- "),
			Color:       colorFail,
			Footer:      &discordgo.MessageEmbedFooter{Text: "Perbaiki lalu klik Daftar streamer lagi."},
		}
		if !res.Check.Group.OK && res.Check.Roblox.OK {
			comps = append(comps, discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				discordgo.Button{Label: "Join komunitas Roblox", Style: discordgo.LinkButton, URL: "https://www.roblox.com/communities/" + strconv.FormatInt(b.cfg.StreamerGroupID, 10)},
			}})
		}
	} else {
		r := res.Request
		embed = &discordgo.MessageEmbed{
			Title:       "Pendaftaran terkirim",
			Description: "Admin akan mengecek dan kamu dapat DM saat sudah diproses.",
			Color:       colorOK,
			Fields: []*discordgo.MessageEmbedField{
				{Name: "Roblox", Value: fmt.Sprintf("%s (@%s)", r.DisplayName, r.Name), Inline: true},
				{Name: "TikTok", Value: "@" + r.TikTok, Inline: true},
			},
			Footer: &discordgo.MessageEmbedFooter{Text: "Pastikan DM dari member server ini tidak kamu matikan."},
		}
		if r.Headshot != "" {
			embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: r.Headshot}
		}
		if res.AutoRole != "" {
			// already a streamer in the game: accepted at once, no admin needed
			embed.Title = "Pendaftaran diterima"
			embed.Description = fmt.Sprintf("Kamu sudah punya role **%s** di Mount HIHU, jadi pendaftaranmu langsung diterima.\nSetiap kamu live di TikTok, bot mengumumkannya di <#%s>.",
				streamers.Roles[res.AutoRole], b.liveChannelID())
			embed.Footer = &discordgo.MessageEmbedFooter{Text: "Eclipse Warden · Mount HIHU"}
		} else if len(res.Warnings) > 0 {
			embed.Color = colorWarn // sent, but the admin has to look at something by hand
			embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: "Catatan", Value: strings.Join(res.Warnings, "\n")})
		}
	}
	empty := ""
	if _, err := b.s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &empty, Embeds: &[]*discordgo.MessageEmbed{embed}, Components: &comps}); err != nil {
		b.logger.Printf("discord: reply: %v", err)
	}
}

// a streamer leaving the server shows up in their history right away (not at the next tracker pass)
func (b *Bot) onMemberRemove(_ *discordgo.Session, m *discordgo.GuildMemberRemove) {
	if m.GuildID != b.guild || m.User == nil {
		return
	}
	u := b.svc.Universe()
	for _, r := range b.svc.Store.List(u) {
		if r.Discord.ID == m.User.ID {
			go func(id int64) {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				b.svc.Recheck(ctx, u, id, false)
			}(r.UserID)
		}
	}
}

// dm sends the result as a coloured box: green = approved, red = rejected.
func (b *Bot) dm(discordID string, ok bool, title, text string) {
	color := colorFail
	if ok {
		color = colorOK
	}
	ch, err := b.s.UserChannelCreate(discordID)
	if err == nil {
		_, err = b.s.ChannelMessageSendComplex(ch.ID, &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{{
			Title: title, Description: text, Color: color,
			Footer: &discordgo.MessageEmbedFooter{Text: "Eclipse Warden · Mount HIHU"},
		}}})
	}
	if err != nil {
		b.logger.Printf("discord: DM to %s failed (DMs closed?): %v", discordID, err)
	}
}
