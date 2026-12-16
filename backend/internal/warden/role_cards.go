package warden

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	d "github.com/bwmarrin/discordgo"
)

const rolePrefix = "get-role:"

type RoleOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type RoleButton struct {
	RoleID string `json:"roleId"`
	Label  string `json:"label"`
	Emoji  string `json:"emoji"`
}
type RoleCard struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Color       string       `json:"color"`
	Image       string       `json:"image"`
	Multiple    bool         `json:"multiple"`
	Buttons     []RoleButton `json:"buttons"`
}
type RoleConfig struct {
	Link
	Cards []RoleCard `json:"cards"`
}
type RolePanel struct {
	Reactions bool `json:"reactions,omitempty"`
	RoleConfig
	Messages []string `json:"messages,omitempty"`
}

// Unknown permission bits are excluded until reviewed.
const memberPermissions = d.PermissionViewChannel | d.PermissionSendMessages | d.PermissionReadMessageHistory |
	d.PermissionAddReactions | d.PermissionAttachFiles | d.PermissionEmbedLinks | d.PermissionUseExternalEmojis |
	d.PermissionUseExternalStickers | d.PermissionCreatePublicThreads | d.PermissionCreatePrivateThreads |
	d.PermissionSendMessagesInThreads | d.PermissionSendVoiceMessages | d.PermissionSendPolls |
	d.PermissionVoiceConnect | d.PermissionVoiceSpeak | d.PermissionVoiceUseVAD | d.PermissionVoiceStreamVideo |
	d.PermissionVoiceRequestToSpeak | d.PermissionUseSoundboard | d.PermissionUseExternalSounds |
	d.PermissionUseActivities | d.PermissionChangeNickname | d.PermissionUseApplicationCommands |
	d.PermissionUseExternalApps | d.PermissionCreateInstantInvite

func (b *Bot) RoleOptions(ctx context.Context, guild string) ([]RoleOption, error) {
	list, err := b.checkRoles(ctx, guild, "")
	a := b.Apps(guild)
	return slices.DeleteFunc(list, func(r RoleOption) bool {
		return r.ID == a.VerifiedRoleID || isVerifiedName(r.Name) || (a.Help != nil && a.Help.RoleID == r.ID) || strings.EqualFold(strings.TrimSpace(r.Name), "Admin") || (a.Gate != nil && a.Gate.PassID == r.ID) || r.Name == gatePassName
	}), err
}

func (b *Bot) CreateMemberRole(ctx context.Context, guild, name string) (RoleOption, error) {
	name = strings.TrimSpace(name)
	if isVerifiedName(name) {
		if !b.setupOnce.TryLock() {
			return RoleOption{}, errors.New("Bot sedang menyinkronkan koneksi. Coba lagi.")
		}
		defer b.setupOnce.Unlock()
		name = verifiedName
		if b.Apps(guild).VerifiedRoleID != "" {
			return RoleOption{}, errors.New("Role verifikasi sudah terhubung.")
		}
	}
	if name == "" || discordLength(name) > 100 || strings.ContainsAny(name, "@\r\n") {
		return RoleOption{}, errors.New("Gunakan nama role 1–100 karakter tanpa tanda @.")
	}
	if _, err := b.checkRoles(ctx, guild, name); err != nil {
		return RoleOption{}, err
	}
	var permissions int64
	role, err := b.s.GuildRoleCreate(guild, &d.RoleParams{Name: name, Permissions: &permissions}, d.WithContext(ctx))
	if err != nil || role == nil || role.ID == "" {
		return RoleOption{}, errors.New("Pembuatan role belum terkonfirmasi. Muat ulang role sebelum mencoba lagi.")
	}
	if name == verifiedName {
		a := b.Apps(guild)
		a.VerifiedRoleID = role.ID
		if err := b.persist(guild, a, ""); err != nil {
			return RoleOption{}, errors.New("Role dibuat tetapi ID gagal disimpan. Periksa penyimpanan.")
		}
	}
	return RoleOption{role.ID, role.Name}, nil
}

func (b *Bot) checkRoles(ctx context.Context, guild, newName string) ([]RoleOption, error) {
	b.s.State.RLock()
	user := b.s.State.User
	b.s.State.RUnlock()
	if user == nil {
		return nil, errors.New("Bot belum siap.")
	}
	opt := d.WithContext(ctx)
	me, err := b.s.GuildMember(guild, user.ID, opt)
	if err != nil || me == nil {
		return nil, errors.New("Tidak bisa memeriksa role bot.")
	}
	roles, err := b.s.GuildRoles(guild, opt)
	if err != nil {
		return nil, errors.New("Gagal membaca role Discord.")
	}
	var highest int
	var perms int64
	for _, r := range roles {
		if r.ID == guild || slices.Contains(me.Roles, r.ID) {
			highest = max(highest, r.Position)
			perms |= r.Permissions
		}
	}
	if perms&(d.PermissionManageRoles|d.PermissionAdministrator) == 0 {
		return nil, errors.New("Bot memerlukan izin Kelola Role.")
	}
	options := []RoleOption{}
	for _, r := range roles {
		if newName != "" && strings.EqualFold(strings.TrimSpace(r.Name), newName) {
			return nil, errors.New("Nama role sudah ada di server ini.")
		}
		if !r.Managed && r.ID != guild && r.Position < highest && r.Permissions&^int64(memberPermissions) == 0 {
			options = append(options, RoleOption{r.ID, r.Name})
		}
	}
	return options, nil
}

func eligible(roles []RoleOption, id string) bool {
	return slices.ContainsFunc(roles, func(r RoleOption) bool { return r.ID == id })
}

func discordLength(s string) int { return len(utf16.Encode([]rune(s))) }

func (c RoleConfig) validate(roles []RoleOption) error {
	if len(c.Cards) > 10 || c.Enabled && (c.ChannelID == "" || len(c.Cards) == 0) {
		return errors.New("Pilih kanal dan siapkan 1–10 kategori untuk mengaktifkan Get Roles.")
	}
	seen := map[string]bool{}
	for _, card := range c.Cards {
		if strings.TrimSpace(card.Title) == "" || discordLength(card.Title) > 206 || discordLength(card.description()) > 4096 || len(card.Buttons) < 1 || len(card.Buttons) > 20 {
			return errors.New("Isi judul dan 1–20 pilihan di setiap kategori. Periksa panjang teks.")
		}
		if _, err := strconv.ParseUint(strings.TrimPrefix(card.Color, "#"), 16, 24); err != nil || len(card.Color) != 7 || card.Color[0] != '#' {
			return errors.New("Warna kartu tidak valid.")
		}
		if card.Image != "" {
			u, err := url.Parse(card.Image)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(card.Image) > 2048 {
				return errors.New("Gunakan URL gambar HTTPS yang valid.")
			}
		}
		emojis := map[string]bool{}
		for _, btn := range card.Buttons {
			key, _ := reactionParts(btn.Emoji)
			if key == "" || emojis[key] {
				return errors.New("Setiap role dalam satu kategori perlu emoji berbeda.")
			}
			emojis[key] = true
			if strings.TrimSpace(btn.Label) == "" || discordLength(btn.Label) > 80 {
				return errors.New("Periksa label dan emoji pada pilihan.")
			}
			if seen[btn.RoleID] || btn.RoleID == "" {
				return errors.New("Pilih role yang berbeda untuk tiap pilihan.")
			}
			if roles != nil && !eligible(roles, btn.RoleID) {
				return errors.New("Role tidak tersedia atau izinnya berubah. Muat ulang daftar role.")
			}
			seen[btn.RoleID] = true
		}
	}
	return nil
}

func (c RoleCard) prefix() string {
	data, _ := json.Marshal(c)
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%s%x:", rolePrefix, sum[:12])
}

func (c RoleCard) message() *d.MessageSend {
	color, _ := strconv.ParseUint(strings.TrimPrefix(c.Color, "#"), 16, 24)
	hint := "Klik reaksi untuk mengambil role. Hapus reaksi untuk melepas."
	embed := &d.MessageEmbed{Title: c.Title, Description: c.Description, Color: int(color), Footer: &d.MessageEmbedFooter{Text: hint}}
	if c.Image != "" {
		embed.Thumbnail = &d.MessageEmbedThumbnail{URL: c.Image}
	}
	msg := &d.MessageSend{Embeds: []*d.MessageEmbed{embed}, AllowedMentions: &d.MessageAllowedMentions{Parse: []d.AllowedMentionType{}}}

	embed.Description = c.description()
	msg.Components = []d.MessageComponent{}
	return msg
}
func (c RoleCard) description() string {
	text := strings.TrimSpace(c.Description) + "\n"
	for _, r := range c.Buttons {
		text += "\n" + r.Emoji + "  =  <@&" + r.RoleID + ">"
	}
	return strings.TrimSpace(text)
}

func (b *Bot) RoleEmojis(ctx context.Context, guild string) ([]string, error) {
	list, err := b.s.GuildEmojis(guild, d.WithContext(ctx))
	if err != nil {
		return nil, errors.New("Gagal memuat emoji server.")
	}
	out := []string{}
	for _, e := range list {
		if e.Available && len(e.Roles) == 0 {
			out = append(out, e.MessageFormat())
		}
	}
	return out, nil
}
