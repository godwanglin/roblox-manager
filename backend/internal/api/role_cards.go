package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/warden"
)

func (s *Server) createMemberRole(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) || !s.beginDiscordWrite(w) {
		return
	}
	defer s.discordWrite.Unlock()
	var input struct {
		Name string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		writeErr(w, 400, "Periksa nama role.")
		return
	}
	guild := q(r, "guildId")
	if s.warden == nil || s.streamers == nil || !s.warden.OnlineFor(guild) {
		writeErr(w, 503, "Hubungkan gateway untuk server ini terlebih dahulu.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, problem := s.streamers.Bot.LookupGuild(ctx, guild, true); problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	role, err := s.warden.CreateMemberRole(ctx, guild, input.Name)
	event := audit.Event{Action: "discord.roles.create", Target: guild, Before: json.RawMessage("null"), Detail: role, Remote: remote(r), OK: err == nil}
	if err != nil {
		event.Error = err.Error()
		s.audit.Write(event)
		writeErr(w, 422, event.Error)
		return
	}
	s.audit.Write(event)
	writeJSON(w, 201, role)
}

func (s *Server) roleCards(w http.ResponseWriter, r *http.Request) {
	write := r.Method == http.MethodPut
	var input struct {
		Revision *uint64           `json:"revision"`
		Enabled  *bool             `json:"enabled"`
		Channel  *string           `json:"channelId"`
		Cards    []warden.RoleCard `json:"cards"`
	}
	if write {
		if !confirmed(w, r) || !s.beginDiscordWrite(w) {
			return
		}
		defer s.discordWrite.Unlock()
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Revision == nil || input.Enabled == nil || input.Channel == nil || input.Cards == nil {
			writeErr(w, 400, "Periksa pengaturan kategori dan tombol.")
			return
		}
	}
	guild := q(r, "guildId")
	if s.warden == nil || s.streamers == nil || !s.streamers.Bot.HasToken() {
		writeErr(w, 503, "Bot belum siap.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if _, problem := s.streamers.Bot.LookupGuild(ctx, guild, write); problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	if !write {
		roles, err := s.warden.RoleOptions(ctx, guild)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		emojis, err := s.warden.RoleEmojis(ctx, guild)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"emojis": emojis, "roles": roles, "guildId": guild})
		return
	}
	if *input.Enabled && !s.warden.OnlineFor(guild) {
		writeErr(w, 503, "Hubungkan gateway untuk server ini sebelum menerbitkan kartu.")
		return
	}
	config := warden.RoleConfig{Link: warden.Link{ChannelID: *input.Channel, Enabled: *input.Enabled}, Cards: input.Cards}
	result, err := s.warden.ChangeRoles(ctx, guild, *input.Revision, config)
	before, _ := json.Marshal(result.Before.RolePanel)
	event := audit.Event{Action: "discord.apps.get-roles", Target: guild, Before: before, Detail: config.Link, Remote: remote(r), OK: err == nil}
	if err != nil {
		event.Error = err.Error()
		s.audit.Write(event)
		code := 422
		if errors.Is(err, warden.ErrStale) {
			code = 409
		}
		writeErr(w, code, event.Error)
		return
	}
	s.audit.Write(event)
	result.Apps.InviteCode = ""
	writeJSON(w, 200, result)
}
