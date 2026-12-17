// Package warden is the Discord bot "Eclipse Warden" running inside the dashboard
// backend (gateway connection, so it shows online and needs no public URL).
//
//   - First startup bootstraps the primary guild. Subsequent starts respect saved
//     Apps connections, including paused or disconnected features.
//   - The button opens a form (Roblox + TikTok). The Discord account is the clicker.
//     Valid forms become pending requests that an admin approves in the dashboard.
//   - Every LIVE_CHECK_INTERVAL it checks TikTok LIVE of every streamer with a role and
//     announces new lives in the live channel with @everyone.
package warden

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"

	"hihu-dashboard/internal/audit"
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
	Guilds         map[string]Apps `json:"guilds,omitempty"`
	CategoryID     string          `json:"categoryId"`
	ClaimChannelID string          `json:"claimChannelId"`
	ClaimMessageID string          `json:"claimMessageId"`
	LiveChannelID  string          `json:"liveChannelId"`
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
	helpMu      sync.Mutex
	gateChanges chan struct{}
	roleLocks   [64]sync.Mutex
	roleAudit   *audit.Log
	cfg         *config.Config
	svc         *streamers.Service
	logger      *log.Logger
	s           *discordgo.Session
	localGuild  string // Non-empty only for the explicitly scoped local gateway.
	closed      chan struct{}

	mu                          sync.Mutex
	st                          state
	statePath                   string
	status                      Status
	setupOnce                   sync.RWMutex
	sampleOnce                  sync.Once
	boostIDs                    [256]string
	boostCursor                 int
	sampleBanner, samplePreview []byte
}

func newBot(cfg *config.Config, svc *streamers.Service, logger *log.Logger) (*Bot, error) {
	s, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		return nil, err
	}
	s.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMembers | discordgo.IntentsGuildMessages | discordgo.IntentsGuildMessageReactions
	b := &Bot{cfg: cfg, svc: svc, logger: logger, s: s, statePath: filepath.Join(cfg.DataDir, "discord_state.json")}
	if err := b.loadState(); err != nil {
		return nil, err
	}
	svc.PanelEnabled = b.PanelEnabled
	return b, nil
}

// NewREST manages panels without opening a second gateway or starting live jobs.
func NewREST(ctx context.Context, cfg *config.Config, svc *streamers.Service, logger *log.Logger) (*Bot, error) {
	b, err := newBot(cfg, svc, logger)
	if err != nil {
		return nil, err
	}
	user, err := b.s.User("@me", discordgo.WithContext(ctx))
	if err != nil || user == nil || !user.Bot || user.ID == "" {
		return nil, errors.New("identitas bot Discord tidak tersedia")
	}
	b.s.State.User = user
	return b, nil
}

// Start connects the bot. Returns nil (and no error) when the bot isn't configured.
func Start(ctx context.Context, cfg *config.Config, svc *streamers.Service, logger *log.Logger) (*Bot, error) {
	if cfg.DiscordToken == "" {
		return nil, nil
	}
	b, err := newBot(cfg, svc, logger)
	if err != nil {
		return nil, err
	}
	return b.connect(ctx)
}

// StartLocal handles events for one test guild. Never bootstrap the primary guild.
func StartLocal(ctx context.Context, cfg *config.Config, svc *streamers.Service, logger *log.Logger, guild string) (*Bot, error) {
	if guild == "" || svc == nil || svc.Bot == nil || svc.Store == nil || svc.Requests == nil {
		return nil, errors.New("pilih server uji")
	}
	check, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	if _, problem := svc.Bot.LookupGuild(check, guild, true); problem != nil {
		return nil, errors.New("server uji tidak dapat diakses")
	}
	b, err := newBot(cfg, svc, logger)
	if err != nil {
		return nil, err
	}
	b.localGuild = guild
	svc.QueueOnly = true
	return b.connect(ctx)
}

func (b *Bot) handlesGuild(id string) bool {
	return id != "" && (b.localGuild == "" || id == b.localGuild)
}

func (b *Bot) OnlineFor(guild string) bool {
	if !b.handlesGuild(guild) || !b.Status().Connected {
		return false
	}
	if b.localGuild == "" {
		return true
	}
	g, err := b.s.State.Guild(guild)
	return err == nil && g != nil && !g.Unavailable
}

func (b *Bot) connect(ctx context.Context) (*Bot, error) {
	b.closed = make(chan struct{})
	svc, logger := b.svc, b.logger
	s := b.s

	s.AddHandler(b.onReady)
	b.gateChanges = make(chan struct{}, 1)
	s.AddHandler(func(_ *discordgo.Session, e *discordgo.ChannelCreate) {
		if e.Channel != nil && b.handlesGuild(e.GuildID) {
			if g := b.Apps(e.GuildID).Gate; g != nil && g.Enabled {
				select {
				case b.gateChanges <- struct{}{}:
				default:
				}
			}
		}
	})
	s.AddHandler(func(_ *discordgo.Session, e *discordgo.GuildMemberUpdate) { b.syncPass(e.Member) })
	s.AddHandler(func(_ *discordgo.Session, e *discordgo.GuildMemberAdd) { b.syncPass(e.Member) })
	s.AddHandler(b.onInteraction)
	s.AddHandler(func(_ *discordgo.Session, e *discordgo.MessageReactionAdd) { b.roleReaction(e.MessageReaction) })
	s.AddHandler(func(_ *discordgo.Session, e *discordgo.MessageReactionRemove) { b.roleReaction(e.MessageReaction) })
	s.AddHandler(b.onMemberRemove)
	s.AddHandler(b.onMemberAdd)
	s.AddHandler(b.onBoost)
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
		// Without member events only the periodic streamer tracker can detect leavers.
		if !strings.Contains(err.Error(), "4014") {
			return nil, fmt.Errorf("discord gateway: %w", err)
		}
		logger.Printf("discord bot: Server Members Intent is off, running without instant leave events")
		s.Close()
		s.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMessages | discordgo.IntentsGuildMessageReactions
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
		close(b.closed)
	}()
	return b, nil
}

func (b *Bot) WaitClosed() { <-b.closed }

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

// setup refreshes the registration panels linked in Discord Apps. It never creates
// channels: claim and live are chosen per server on the Apps page.
func (b *Bot) setup() error {
	if b.localGuild != "" {
		return nil
	}
	b.setupOnce.Lock()
	defer b.setupOnce.Unlock()
	return b.refreshPanels()
}

func (b *Bot) claimID(id string) string {
	if b.localGuild != "" {
		return "local:" + id
	}
	return id
}

func (b *Bot) panel(live string) *discordgo.MessageSend {
	intro := "Streamer dapat fitur khusus di Mount HIHU: interaksi penonton dan title **STREAMER**."
	if live != "" {
		intro += " Live TikTok diumumkan di <#" + live + ">."
	}
	group := "https://www.roblox.com/communities/" + strconv.FormatInt(b.cfg.StreamerGroupID, 10)
	rules := []string{
		"Akun Roblox sudah join komunitas **Eclipse Ascenders**",
	}
	if min := b.svc.Settings.Get().MinSummits; min > 0 {
		rules = append(rules, fmt.Sprintf("Mulai **%d summit**, pendaftaran diterima otomatis jika semua pemeriksaan lolos. Di bawah itu, admin akan meninjau pendaftaranmu.", min))
	}
	rules = append(rules, "Punya akun TikTok (tidak private)", "Sudah ada di server Discord ini")
	list := ""
	for i, r := range rules {
		list += fmt.Sprintf("%d. %s\n", i+1, r)
	}
	return &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title: "Daftar streamer Mount HIHU",
			Description: intro + "\n\n" +
				"**Syarat**\n" + list + "\n" +
				"Klik **Daftar streamer**, isi username Roblox dan TikTok. Jika perlu pemeriksaan admin, hasilnya dikirim lewat DM.\n" +
				"Aturan yang sama berlaku untuk streamer lama.",
			Color: colorRed,
		}},
		Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Daftar streamer", Style: discordgo.PrimaryButton, CustomID: b.claimID(idRegister)},
			discordgo.Button{Label: "Komunitas Roblox", Style: discordgo.LinkButton, URL: group},
		}}},
	}
}

// ---------------------------------------------------------------- interactions

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !b.handlesGuild(i.GuildID) {
		return
	}
	apps := b.Apps(i.GuildID)
	if b.panelInteraction(i, apps.Panel) {
		return
	}
	if b.helpInteraction(i, apps.Help) {
		return
	}
	if !apps.accepts(i.ChannelID) || i.Member == nil || i.Member.User == nil {
		return
	}
	switch i.Type {
	case discordgo.InteractionMessageComponent:
		if i.Message != nil && i.Message.ID == apps.MessageID && i.MessageComponentData().CustomID == b.claimID(idRegister) {
			b.openForm(i)
		}
	case discordgo.InteractionModalSubmit:
		if i.ModalSubmitData().CustomID == b.claimID(idForm) {
			b.submitForm(i)
		}
	}
}

func (b *Bot) openForm(i *discordgo.InteractionCreate) {
	title := "Daftar streamer"
	if b.localGuild != "" {
		title += " (lokal)"
	}
	err := b.s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID: b.claimID(idForm),
			Title:    title,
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
	res := b.svc.SubmitFromDiscord(ctx, i.GuildID, i.Member.User.ID, roblox, tiktok)

	var embed *discordgo.MessageEmbed
	comps := []discordgo.MessageComponent{}
	if res.AlreadyActive {
		embed = &discordgo.MessageEmbed{
			Title:       "Kamu sudah terdaftar sebagai streamer",
			Description: "Kamu tidak perlu daftar lagi." + b.registrationPanelHint(i.GuildID, true),
			Color:       colorOK,
		}
	} else if len(res.Problems) > 0 {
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
			embed.Title = "Pendaftaran diterima"
			embed.Description = fmt.Sprintf("Semua pemeriksaan lolos. Pendaftaranmu sebagai **%s** di Mount HIHU diterima otomatis.", streamers.Roles[res.AutoRole])
			if (i.GuildID == b.cfg.StreamerGuild || b.PanelEnabled(i.GuildID)) && b.localGuild == "" {
				if err := b.GrantVerified(ctx, i.GuildID, i.Member.User.ID, "discord:auto"); err != nil {
					embed.Description += "\nVerified Streamer belum terpasang. Hubungi admin untuk akses panel."
				}
			}
			if live := b.Apps(i.GuildID).Live.active(); live != "" {
				embed.Description += "\nLive TikTok diumumkan di <#" + live + ">."
			}
			embed.Footer = &discordgo.MessageEmbedFooter{Text: "Eclipse Warden · Mount HIHU"}
		} else if len(res.Warnings) > 0 {
			embed.Color = colorWarn // sent, but the admin has to look at something by hand
			embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: "Catatan", Value: strings.Join(res.Warnings, "\n")})
		}
		embed.Description += b.registrationPanelHint(i.GuildID, res.AutoRole != "")
	}
	empty := ""
	if _, err := b.s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &empty, Embeds: &[]*discordgo.MessageEmbed{embed}, Components: &comps}); err != nil {
		b.logger.Printf("discord: reply: %v", err)
	}
}

// a streamer leaving the server shows up in their history right away (not at the next tracker pass)
func (b *Bot) onMemberRemove(_ *discordgo.Session, m *discordgo.GuildMemberRemove) {
	if m == nil || m.Member == nil || m.User == nil || !b.handlesGuild(m.GuildID) {
		return
	}
	defer b.memberNotice("goodbye", m.Member)
	if b.localGuild != "" {
		return
	}
	u := b.svc.Universe()
	for _, r := range b.svc.Store.List(u) {
		if r.Discord.GuildID == m.GuildID && r.Discord.ID == m.User.ID {
			go func(id int64) {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				if err := b.svc.SyncMembership(ctx, u, id); err != nil {
					b.logger.Printf("streamer leave %d: %v", id, err)
				}
			}(r.UserID)
		}
	}
}

// dm sends the result as a coloured box: green = approved, red = rejected.
func (b *Bot) dm(guild, discordID string, ok bool, title, text string) {
	color := colorFail
	if ok {
		color = colorOK
		text += b.registrationPanelHint(guild, true)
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
