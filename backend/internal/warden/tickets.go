package warden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
)

type TicketConfig struct {
	StaffID      string `json:"staffId"`
	CategoryID   string `json:"categoryId"`
	CategoryName string `json:"categoryName"`
	MoveChannel  string `json:"moveChannel"`
	Limit        int    `json:"limit"`
	DailyLimit   int    `json:"dailyLimit,omitempty"`
	Archive      bool   `json:"archive"`
}
type Ticket struct {
	Number   int    `json:"number"`
	Channel  string `json:"channelId"`
	Owner    string `json:"owner"`
	Roblox   string `json:"roblox"`
	Staff    string `json:"staff"`
	Message  string `json:"messageId"`
	Claimed  string `json:"claimed,omitempty"`
	Opened   int64  `json:"opened"`
	Closed   int64  `json:"closed,omitempty"`
	ClosedBy string `json:"closedBy,omitempty"`
	Archive  bool   `json:"archive"`
}
type TicketBook struct {
	Category string   `json:"category"`
	Items    []Ticket `json:"items"`
}

var ticketID = regexp.MustCompile("^[0-9]{15,20}$")
var username = regexp.MustCompile("^[A-Za-z0-9]+(_[A-Za-z0-9]+)?$")
var errBook = errors.New("Riwayat tiket tidak tersedia. Periksa penyimpanan.")

func (b *Bot) ticketPath(guild, name string) string {
	return filepath.Join(filepath.Dir(b.statePath), "tickets", guild, name+".json")
}
func (b *Bot) book(guild string) (TicketBook, error) {
	var book TicketBook
	if !ticketID.MatchString(guild) {
		return book, errBook
	}
	raw, err := os.ReadFile(b.ticketPath(guild, "history"))
	if os.IsNotExist(err) {
		return book, nil
	}
	if err != nil || json.Unmarshal(raw, &book) != nil {
		return book, errBook
	}
	return book, nil
}
func writeTicket(path string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path+".tmp", raw, 0600) != nil || os.Rename(path+".tmp", path) != nil {
		return errBook
	}
	return nil
}
func (b *Bot) saveBook(guild string, book TicketBook) error {
	return writeTicket(b.ticketPath(guild, "history"), book)
}
func (b *Bot) TicketHistory(guild, id string) (TicketBook, []TranscriptLine, error) {
	book, err := b.book(guild)
	if err != nil || id == "" {
		return book, nil, err
	}
	var lines []TranscriptLine
	if !ticketID.MatchString(id) || !slices.ContainsFunc(book.Items, func(t Ticket) bool { return t.Channel == id && t.Closed != 0 }) {
		return book, nil, errors.New("Transkrip tidak ditemukan.")
	}
	raw, err := os.ReadFile(b.ticketPath(guild, id))
	if err != nil || json.Unmarshal(raw, &lines) != nil {
		return book, nil, errBook
	}
	return book, lines, nil
}
func (b *Bot) validateTickets(ctx context.Context, guild string, a Apps, c *TicketConfig, roles []*d.Role, channels []string) error {
	if c.Limit < 1 || c.Limit > 10 || c.DailyLimit < 0 || c.DailyLimit > 100 || strings.TrimSpace(c.CategoryName) == "" || discordLength(c.CategoryName) > 100 || c.MoveChannel != "" && !slices.Contains(channels, c.MoveChannel) {
		return errors.New("Periksa kategori, kanal bantuan, dan batas tiket.")
	}
	if !slices.ContainsFunc(roles, func(r *d.Role) bool { return r.ID == c.StaffID && !r.Managed && r.ID != guild }) {
		return errors.New("Pilih role petugas yang tersedia.")
	}
	if a.RolePanel != nil {
		for _, card := range a.RolePanel.Cards {
			for _, btn := range card.Buttons {
				if btn.RoleID == c.StaffID {
					return errors.New("Role dari Get Roles tidak boleh menjadi petugas tiket.")
				}
			}
		}
	}
	if a.Gate != nil && c.StaffID == a.Gate.PassID || a.VerifiedRoleID == c.StaffID {
		return errors.New("Pilih role petugas khusus.")
	}
	if c.CategoryID != "" {
		if !ticketID.MatchString(c.CategoryID) {
			return errors.New("ID kategori tidak valid.")
		}
		ch, err := b.s.Channel(c.CategoryID, d.WithContext(ctx))
		if err != nil || ch.Type != d.ChannelTypeGuildCategory || ch.GuildID != guild {
			return errors.New("Kategori tidak tersedia.")
		}
	}
	return nil
}
func ticketRules(guild, staff, bot, owner string) []*d.PermissionOverwrite {
	const access = d.PermissionViewChannel | d.PermissionSendMessages | d.PermissionReadMessageHistory | d.PermissionAttachFiles | d.PermissionEmbedLinks
	const threads = d.PermissionCreatePrivateThreads | d.PermissionCreatePublicThreads | d.PermissionSendMessagesInThreads
	rules := []*d.PermissionOverwrite{{ID: guild, Deny: d.PermissionViewChannel | threads}, {ID: staff, Allow: access}, {ID: bot, Type: d.PermissionOverwriteTypeMember, Allow: access}}
	if owner != "" {
		rules = append(rules, &d.PermissionOverwrite{ID: owner, Type: d.PermissionOverwriteTypeMember, Allow: access})
	}
	return rules
}
func (b *Bot) ticketAudit(action, guild, id string, before any, ok bool) {
	b.mu.Lock()
	al := b.roleAudit
	b.mu.Unlock()
	if al != nil {
		raw, _ := json.Marshal(before)
		al.Write(audit.Event{Action: "discord.ticket." + action, Target: guild + "/" + id, Before: raw, OK: ok})
	}
}
func (b *Bot) ticketCategory(ctx context.Context, guild, bot string, c *TicketConfig, book *TicketBook) (string, error) {
	opt := d.WithContext(ctx)
	id := c.CategoryID
	if id == "" {
		id = book.Category
	}
	if id == "" {
		cat, err := b.s.GuildChannelCreateComplex(guild, d.GuildChannelCreateData{Name: c.CategoryName, Type: d.ChannelTypeGuildCategory, PermissionOverwrites: ticketRules(guild, c.StaffID, bot, "")}, opt)
		if err != nil || cat == nil || cat.ID == "" {
			return "", errors.New("Gagal membuat kategori tiket. Periksa izin bot.")
		}
		id = cat.ID
		b.ticketAudit("category", guild, id, nil, true)
		book.Category = id
		if err = b.saveBook(guild, *book); err != nil {
			return "", err
		}
	} else {
		cat, err := b.s.Channel(id, opt)
		if err != nil || cat.GuildID != guild || cat.Type != d.ChannelTypeGuildCategory {
			return "", errors.New("Kategori tiket tidak tersedia. Pilih kategori lain di dashboard.")
		}
	}
	if c.MoveChannel != "" {
		ch, err := b.s.Channel(c.MoveChannel, opt)
		if err != nil || ch.GuildID != guild {
			return "", errors.New("Kanal bantuan tidak tersedia.")
		}
		if ch.ParentID != id {
			_, err = b.s.ChannelEdit(ch.ID, &d.ChannelEdit{ParentID: id, PermissionOverwrites: ch.PermissionOverwrites}, opt)
			b.ticketAudit("move", guild, ch.ID, ch, err == nil)
			if err != nil {
				return "", errors.New("Kanal bantuan belum bisa dipindahkan.")
			}
		}
	}
	return id, nil
}

var ticketZone = time.FixedZone("WIB", 7*60*60)

func (c TicketConfig) dailyQuota() int {
	if c.DailyLimit == 0 { // Existing panels predate the daily limit.
		return 3
	}
	return c.DailyLimit
}

func (book TicketBook) dailyTicketLimit(user string, config TicketConfig, now time.Time) string {
	limit := config.dailyQuota()
	y, m, d := now.In(ticketZone).Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, ticketZone).Unix()
	count := 0
	for _, t := range book.Items {
		if t.Owner == user && t.Opened >= start && t.Opened <= now.Unix() {
			count++
			if count >= limit {
				return fmt.Sprintf("Kamu sudah membuka %d tiket hari ini. Coba lagi besok pukul 00.00 WIB.", limit)
			}
		}
	}
	return ""
}

func (b *Bot) openTicket(ctx context.Context, guild, ch, msg, role string, m *d.Member, roblox, reason string) string {
	const busy = "Bot sedang memproses tiket lain. Coba lagi sebentar."
	if !b.setupOnce.TryRLock() {
		return busy
	}
	defer b.setupOnce.RUnlock()
	p := b.Apps(guild).Help
	if !b.handlesGuild(guild) || !p.accepts(ch, msg) || p.Tickets == nil || p.RoleID != role || m == nil || m.User == nil || m.User.Bot || m.Pending {
		return "Panel atau keanggotaan tidak valid."
	}
	if len(roblox) < 3 || len(roblox) > 20 || !username.MatchString(roblox) || len([]rune(strings.TrimSpace(reason))) < 3 || discordLength(reason) > 1000 {
		return "Periksa username Roblox dan pesan (3–1000 karakter)."
	}
	if !b.helpMu.TryLock() {
		return busy
	}
	defer b.helpMu.Unlock()
	book, err := b.book(guild)
	if err != nil {
		return err.Error()
	}
	user := m.User.ID
	now := time.Now()
	if warning := book.dailyTicketLimit(user, *p.Tickets, now); warning != "" {
		return warning
	}
	active := 0
	last := int64(0)
	for _, t := range book.Items {
		if t.Owner == user {
			last = max(last, t.Opened)
			if t.Closed == 0 {
				active++
				if active >= p.Tickets.Limit {
					return "Batas tiket aktif tercapai. Lanjutkan di <#" + t.Channel + ">."
				}
			}
		}
	}
	if until := last + int64(p.Minutes)*60; until > time.Now().Unix() && !slices.Contains(m.Roles, role) {
		return fmt.Sprintf("Kamu bisa membuka tiket lagi <t:%d:R>.", until)
	}
	b.s.State.RLock()
	me := b.s.State.User
	b.s.State.RUnlock()
	if me == nil {
		return busy
	}
	category, err := b.ticketCategory(ctx, guild, me.ID, p.Tickets, &book)
	if err != nil {
		return err.Error()
	}
	t := Ticket{Number: len(book.Items) + 1, Owner: user, Roblox: roblox, Staff: role, Opened: now.Unix(), Archive: p.Tickets.Archive}
	opt := d.WithContext(ctx)
	created, err := b.s.GuildChannelCreateComplex(guild, d.GuildChannelCreateData{Name: fmt.Sprintf("🎫・ticket-%04d", t.Number), ParentID: category, Type: d.ChannelTypeGuildText, PermissionOverwrites: ticketRules(guild, role, me.ID, user)}, opt)
	if err != nil || created == nil || created.ID == "" {
		return "Tiket gagal dibuat. Periksa izin dan kapasitas kategori."
	}
	t.Channel = created.ID
	b.ticketAudit("open", guild, t.Channel, nil, true)
	sent, err := b.s.ChannelMessageSendComplex(t.Channel, t.notice(reason), opt)
	if err == nil && sent != nil && sent.ID != "" {
		t.Message = sent.ID
		book.Items = append(book.Items, t)
		if b.saveBook(guild, book) == nil {
			return "Tiket berhasil dibuat di <#" + t.Channel + ">."
		}
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = b.s.ChannelDelete(t.Channel, d.WithContext(cleanup))
	b.ticketAudit("rollback", guild, t.Channel, t, err == nil)
	return "Tiket belum bisa disimpan. Hubungi admin."
}
