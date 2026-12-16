package warden

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/bwmarrin/discordgo"
)

type Link struct {
	ChannelID string `json:"channelId"`
	Enabled   bool   `json:"enabled"`
}

func (l Link) active() string {
	if l.Enabled {
		return l.ChannelID
	}
	return ""
}

type Apps struct {
	Help            *HelpPanel  `json:"adminCall,omitempty"`
	Gate            *AccessGate `json:"gate,omitempty"`
	VerifiedRoleID  string      `json:"verifiedRoleId,omitempty"`
	RolePanel       *RolePanel  `json:"rolePanel,omitempty"`
	Boosters        Link        `json:"boosters"`
	Invite          Link        `json:"invite"`
	InviteMessageID string      `json:"inviteMessageId,omitempty"`
	InviteCode      string      `json:"inviteCode,omitempty"`
	Welcome         Link        `json:"welcome"`
	Goodbye         Link        `json:"goodbye"`
	Claim           Link        `json:"claim"`
	Live            Link        `json:"live"`
	Revision        uint64      `json:"revision"`
	MessageID       string      `json:"messageId,omitempty"`
}

func (a Apps) accepts(channel string) bool {
	return channel != "" && a.Claim.active() == channel && a.MessageID != ""
}

func (b *Bot) Apps(guild string) Apps {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st.Guilds[guild]
}

func (b *Bot) snapshot() map[string]Apps {
	b.mu.Lock()
	defer b.mu.Unlock()
	return maps.Clone(b.st.Guilds)
}

// ReadApps is also used by the local preview, which never opens a gateway.
func ReadApps(dir, primary, guild string) (Apps, error) {
	b := Bot{guild: primary, statePath: filepath.Join(dir, "discord_state.json")}
	if err := b.loadState(); err != nil {
		return Apps{}, err
	}
	return b.Apps(guild), nil
}

func (b *Bot) loadState() error {
	raw, err := os.ReadFile(b.statePath)
	if err == nil {
		if err = json.Unmarshal(raw, &b.st); err != nil {
			return errors.New("gagal membaca koneksi Discord")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if b.st.Guilds == nil {
		b.st.Guilds = make(map[string]Apps)
		if b.guild != "" && (b.st.ClaimChannelID != "" || b.st.LiveChannelID != "") {
			b.st.Guilds[b.guild] = Apps{
				Claim:     Link{b.st.ClaimChannelID, b.st.ClaimChannelID != ""},
				Live:      Link{b.st.LiveChannelID, b.st.LiveChannelID != ""},
				MessageID: b.st.ClaimMessageID,
			}
		}
	}
	return nil
}

// setupOnce serializes writers. Readers only see the new state after rename.
func (b *Bot) persist(guild string, a Apps, category string) error {
	b.mu.Lock()
	next := b.st
	next.Guilds = maps.Clone(b.st.Guilds)
	b.mu.Unlock()
	next.Guilds[guild] = a
	if guild == b.guild {
		if category != "" {
			next.CategoryID = category
		}
		next.ClaimChannelID, next.ClaimMessageID, next.LiveChannelID = a.Claim.active(), a.MessageID, a.Live.active()
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := b.statePath + ".tmp"
	if err = os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	if err = os.Rename(tmp, b.statePath); err != nil {
		return err
	}
	b.mu.Lock()
	b.st = next
	b.mu.Unlock()
	return nil
}

func (b *Bot) checkTarget(ctx context.Context, guild, app, id string) error {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil || len(id) < 15 {
		return errors.New("ID kanal tidak valid.")
	}
	opt := discordgo.WithContext(ctx)
	ch, err := b.s.Channel(id, opt)
	if err != nil || ch == nil || ch.ID != id || ch.GuildID != guild || (ch.Type != discordgo.ChannelTypeGuildText && ch.Type != discordgo.ChannelTypeGuildNews) {
		return errors.New("Pilih kanal teks atau pengumuman yang dapat diakses bot di server ini.")
	}
	b.s.State.RLock()
	user := b.s.State.User
	b.s.State.RUnlock()
	if user == nil {
		return errors.New("Bot belum siap. Coba lagi.")
	}
	perms, err := b.s.UserChannelPermissions(user.ID, id, opt)
	if err != nil {
		return errors.New("Izin bot tidak dapat diperiksa. Coba lagi.")
	}
	if perms&discordgo.PermissionAdministrator != 0 {
		return nil
	}
	needed := int64(discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks)
	if perms&needed != needed {
		return errors.New("Bot perlu izin melihat kanal, mengirim pesan, dan menyematkan tautan.")
	}
	if (app == "claim" || app == "invite" || app == "roles") && perms&discordgo.PermissionReadMessageHistory == 0 {
		return errors.New("Bot perlu izin membaca riwayat pesan untuk panel ini.")
	}
	if app == "invite" && perms&discordgo.PermissionCreateInstantInvite == 0 {
		return errors.New("Bot perlu izin membuat undangan di kanal ini.")
	}
	if app == "help" && perms&discordgo.PermissionMentionEveryone == 0 {
		return errors.New("Bot memerlukan izin menyebut role Admin di kanal tujuan.")
	}
	if app == "live" && perms&discordgo.PermissionMentionEveryone == 0 {
		return errors.New("Notifikasi live memerlukan izin menyebut @everyone.")
	}
	return nil
}

func missingMessage(err error) bool {
	var re *discordgo.RESTError
	return errors.As(err, &re) && re.Response != nil && re.Response.StatusCode == http.StatusNotFound && re.Message != nil && re.Message.Code == 10008
}

func (b *Bot) syncPanel(ctx context.Context, a *Apps) error {
	ch := a.Claim.active()
	if ch == "" {
		return nil
	}
	panel := b.panel(a.Live.active())
	opt := discordgo.WithContext(ctx)
	if a.MessageID != "" {
		_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: a.MessageID, Channel: ch, Embeds: &panel.Embeds, Components: &panel.Components}, opt)
		if err == nil {
			return nil
		}
		if !missingMessage(err) {
			return errors.New("Gagal memperbarui panel registrasi. Periksa izin bot.")
		}
	}
	msg, err := b.s.ChannelMessageSendComplex(ch, panel, opt)
	if err != nil {
		return errors.New("Gagal mengirim panel registrasi. Periksa izin bot.")
	}
	a.MessageID = msg.ID
	return nil
}

func (b *Bot) retire(ctx context.Context, a Apps) error {
	if a.MessageID == "" || a.Claim.ChannelID == "" {
		return nil
	}
	embeds := []*discordgo.MessageEmbed{{Title: "Pendaftaran di kanal ini dinonaktifkan", Color: colorGrey}}
	_, err := b.s.ChannelMessageEditComplex(&discordgo.MessageEdit{Channel: a.Claim.ChannelID, ID: a.MessageID, Embeds: &embeds, Components: &[]discordgo.MessageComponent{}}, discordgo.WithContext(ctx))
	if missingMessage(err) {
		return nil
	}
	return err
}

func (b *Bot) updateNames(guild string, a Apps) {
	if guild != b.guild {
		return
	}
	name := func(l Link) string {
		if l.active() == "" {
			return ""
		}
		if ch, err := b.s.State.Channel(l.ChannelID); err == nil {
			return ch.Name
		}
		return l.ChannelID
	}
	claim, live := name(a.Claim), name(a.Live)
	b.setStatus(func(st *Status) { st.ClaimChannel, st.LiveChannel = claim, live })
}

func (b *Bot) refreshPanels() error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var first error
	for guild, a := range b.snapshot() {
		b.updateNames(guild, a)
		if a.Claim.active() == "" {
			continue
		}
		old := a.MessageID
		err := b.checkTarget(ctx, guild, "claim", a.Claim.ChannelID)
		if err == nil {
			err = b.syncPanel(ctx, &a)
		}
		if err == nil && old != a.MessageID {
			err = b.persist(guild, a, "")
		}
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}

type Result struct {
	Before  Apps   `json:"-"`
	Apps    Apps   `json:"apps"`
	Warning string `json:"warning,omitempty"`
}

var ErrStale = errors.New("Koneksi sudah berubah. Muat ulang sebelum menyimpan.")

// Change updates one feature. The other may point to the same channel.
func (b *Bot) Change(ctx context.Context, guild, app string, link Link, revision uint64) (Result, error) {
	if !b.setupOnce.TryLock() {
		return Result{Before: b.Apps(guild)}, errors.New("Bot sedang menyinkronkan koneksi. Coba lagi sebentar.")
	}
	defer b.setupOnce.Unlock()
	prev := b.Apps(guild)
	out := Result{Before: prev, Apps: prev}
	if prev.Revision != revision {
		return out, ErrStale
	}
	next := prev
	var old Link
	switch app {
	case "boosters":
		old, next.Boosters = prev.Boosters, link
	case "claim":
		old, next.Claim = prev.Claim, link
	case "live":
		old, next.Live = prev.Live, link
	case "welcome":
		old, next.Welcome = prev.Welcome, link
	case "goodbye":
		old, next.Goodbye = prev.Goodbye, link
	case "invite":
		old, next.Invite = prev.Invite, link
	default:
		return out, errors.New("Aplikasi tidak dikenal.")
	}
	if link.Enabled && link.ChannelID == "" {
		return out, errors.New("Pilih kanal tujuan.")
	}
	if link == old {
		return out, nil
	}
	if link.ChannelID != "" && (link.Enabled || link.ChannelID != old.ChannelID) {
		if err := b.checkTarget(ctx, guild, app, link.ChannelID); err != nil {
			return out, err
		}
	}
	if next.Claim.ChannelID != prev.Claim.ChannelID {
		next.MessageID = ""
	}
	if app == "invite" {
		return b.changeInvite(ctx, guild, prev, next)
	}
	if app == "claim" && link.Enabled {
		if err := b.syncPanel(ctx, &next); err != nil {
			return out, err
		}
	}
	next.Revision++
	if err := b.persist(guild, next, ""); err != nil {
		if app == "claim" && link.Enabled {
			_ = b.retire(ctx, next)
		}
		return out, errors.New("Gagal menyimpan koneksi. Periksa penyimpanan dashboard.")
	}
	out.Apps = next
	b.updateNames(guild, next)
	if prev.Claim.active() != "" && prev.Claim.active() != next.Claim.active() {
		if err := b.retire(ctx, prev); err != nil {
			out.Warning = "Koneksi tersimpan. Tombol lama sudah tidak berfungsi, tetapi pesan lama tidak dapat diperbarui."
		}
	}
	if app == "live" && next.Claim.active() != "" && prev.Live.active() != next.Live.active() {
		if err := b.syncPanel(ctx, &next); err != nil {
			out.Warning = "Koneksi tersimpan. Panel registrasi belum diperbarui."
		} else if next.MessageID != out.Apps.MessageID {
			if err := b.persist(guild, next, ""); err != nil {
				out.Warning = "ID panel baru gagal disimpan."
			} else {
				out.Apps = next
			}
		}
	}
	return out, nil
}
