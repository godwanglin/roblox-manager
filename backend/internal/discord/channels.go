package discord

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Channel struct {
	Selected      []RoleAccess `json:"-"`
	ID            string       `json:"id,omitempty"`
	Name          string       `json:"name"`
	Type          int          `json:"type"`
	Parent        string       `json:"parent_id,omitempty"`
	Position      int          `json:"position,omitempty"`
	Overwrites    []Overwrite  `json:"permission_overwrites,omitempty"`
	AccessVersion string       `json:"accessVersion,omitempty"`
}

type ChannelError struct {
	Status  int
	Message string
}

func (b *Bot) ApplyGate(ctx context.Context, guild string, old Channel, rules []Overwrite) *ChannelError {
	if !isSnowflake(old.ID) || !isSnowflake(guild) {
		return &ChannelError{400, "ID tidak valid."}
	}
	var live struct {
		Channel
		Guild string `json:"guild_id"`
	}
	path := "/channels/" + old.ID
	if err := b.get(ctx, path, nil, &live); err != nil {
		return channelError(err)
	}
	if live.Guild != guild || accessVersion(live.Overwrites) != accessVersion(old.Overwrites) {
		return &ChannelError{409, "Izin kanal berubah. Sinkronkan kembali."}
	}
	body, _ := json.Marshal(map[string]any{"permission_overwrites": append([]Overwrite{}, rules...)})
	var updated Channel
	if err := b.request(ctx, http.MethodPatch, path, nil, body, &updated); err != nil {
		return channelError(err)
	}
	return nil
}

func channelError(err error) *ChannelError {
	switch {
	case isStatus(err, 403):
		return &ChannelError{403, "Cek izin Lihat Kanal, Kelola Kanal, dan Kelola Peran untuk mengubah akses."}
	case isStatus(err, 400):
		return &ChannelError{400, "Discord menolak permintaan. Cek nama dan batas kanal server."}
	case isStatus(err, 401), isStatus(err, 404):
		return &ChannelError{502, "Cek konfigurasi bot dan aksesnya ke server Discord."}
	default:
		return &ChannelError{502, "Discord belum merespons dengan benar. Muat ulang daftar sebelum mencoba lagi."}
	}
}

func (b *Bot) Channels(ctx context.Context, guildID string) ([]Channel, *ChannelError) {
	if !isSnowflake(guildID) {
		return nil, &ChannelError{400, "ID server tidak valid."}
	}
	channels := []Channel{}
	if err := b.get(ctx, "/guilds/"+url.PathEscape(guildID)+"/channels", nil, &channels); err != nil {
		return nil, channelError(err)
	}
	for i := range channels {
		channels[i].AccessVersion = accessVersion(channels[i].Overwrites)
	}
	return channels, nil
}

func validateChannel(channels []Channel, id, name string, kind int, parent string) (Channel, *ChannelError) {
	name = strings.TrimSpace(name)
	if kind == 0 || kind == 5 {
		name = strings.ToLower(strings.Join(strings.Fields(name), "-"))
	}
	if (kind != 0 && kind != 2 && kind != 4 && !(kind == 5 && id != "")) || name == "" || utf8.RuneCountInString(name) > 100 ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || (parent != "" && (kind == 4 || !isSnowflake(parent))) {
		return Channel{}, &ChannelError{400, "Periksa jenis, kategori, dan nama kanal (1–100 karakter)."}
	}
	found := parent == ""
	for _, c := range channels {
		if c.Type == 4 && c.ID == parent {
			found = true
		}
		if c.ID != id && c.Type == kind && c.Parent == parent && strings.EqualFold(c.Name, name) {
			return Channel{}, &ChannelError{409, "Nama ini sudah dipakai untuk jenis dan kategori yang sama."}
		}
	}
	if !found {
		return Channel{}, &ChannelError{400, "Kategori tidak ditemukan. Muat ulang daftar."}
	}
	return Channel{Name: name, Type: kind, Parent: parent}, nil
}

func (b *Bot) manageable(ctx context.Context, guildID string) ([]Channel, *ChannelError) {
	guild, problem := b.LookupGuild(ctx, guildID, true)
	if problem != nil {
		return nil, problem
	}
	if !guild.CanManage {
		return nil, &ChannelError{403, "Beri bot izin Lihat Kanal dan Kelola Kanal di server ini."}
	}
	return b.Channels(ctx, guildID)
}

func (b *Bot) CreateChannel(ctx context.Context, guildID, name string, kind int, parent, access string) (Channel, *ChannelError) {
	channels, problem := b.manageable(ctx, guildID)
	if problem != nil {
		return Channel{}, problem
	}
	draft, problem := validateChannel(channels, "", name, kind, parent)
	if problem != nil {
		return Channel{}, problem
	}
	draft.Overwrites, problem = b.accessRules(ctx, channels, guildID, access, draft, nil)
	if problem != nil {
		return Channel{}, problem
	}
	body, err := json.Marshal(draft)
	if err != nil {
		return Channel{}, channelError(err)
	}
	var created Channel
	if err := b.request(ctx, http.MethodPost, "/guilds/"+url.PathEscape(guildID)+"/channels", nil, body, &created); err != nil || created.ID == "" {
		return Channel{}, channelError(err)
	}
	return created, nil
}

// ChangeChannel returns the previous channel for the audit log, including on conflicts.
func (b *Bot) ChangeChannel(ctx context.Context, guildID, id string, before Channel, next *Channel, access string) (old, updated Channel, problem *ChannelError) {
	if !isSnowflake(id) {
		return old, updated, &ChannelError{400, "ID kanal tidak valid."}
	}
	channels, problem := b.manageable(ctx, guildID)
	if problem != nil {
		return old, updated, problem
	}
	for _, c := range channels {
		if c.ID == id {
			old = c
			break
		}
	}
	if old.ID == "" || (old.Type != 0 && old.Type != 2 && old.Type != 4 && old.Type != 5) {
		return old, updated, &ChannelError{400, "Kanal tidak ditemukan atau jenis kanal belum didukung."}
	}
	if old.Name != before.Name || old.Parent != before.Parent || (access != "" && old.AccessVersion != before.AccessVersion) {
		return old, updated, &ChannelError{409, "Kanal berubah. Muat ulang daftar sebelum melanjutkan."}
	}
	path := "/channels/" + url.PathEscape(id)
	if next == nil {
		for _, c := range channels {
			if c.Parent == id {
				return old, updated, &ChannelError{409, "Pindahkan semua kanal sebelum menghapus kategori."}
			}
		}
		if err := b.request(ctx, http.MethodDelete, path, nil, nil, &updated); err != nil {
			return old, updated, channelError(err)
		}
		return old, updated, nil
	}
	draft, problem := validateChannel(channels, id, next.Name, old.Type, next.Parent)
	if problem != nil {
		return old, updated, problem
	}
	fields := map[string]any{"name": draft.Name}
	draft.Selected = next.Selected
	rules, problem := b.accessRules(ctx, channels, guildID, access, draft, &old)
	if problem != nil {
		return old, updated, problem
	}
	if rules != nil {
		fields["permission_overwrites"] = rules
		if next.Name == old.Name {
			delete(fields, "name")
		}
	}
	if draft.Parent != old.Parent {
		if draft.Parent == "" {
			fields["parent_id"] = nil
		} else {
			fields["parent_id"] = draft.Parent
		}
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return old, updated, channelError(err)
	}
	if err := b.request(ctx, http.MethodPatch, path, nil, body, &updated); err != nil {
		return old, updated, channelError(err)
	}
	return old, updated, nil
}
