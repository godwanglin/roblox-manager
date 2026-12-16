package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/warden"
)

// DiscordPreview manages live channels and panels over REST without a gateway.
func (s *Server) DiscordPreview() http.Handler {
	mux := http.NewServeMux()
	s.registerMusicBots(mux)
	mux.Handle("GET /api/key", s.auth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]bool{"ok": true})
	})))
	mux.Handle("GET /api/universes", s.auth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"universes": []string{}})
	})))
	mux.Handle("GET /api/discord/guilds", s.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.serveGuilds(w, r, true)
	})))
	mux.Handle("GET /api/discord/channels", s.auth(http.HandlerFunc(s.discordChannels)))
	mux.Handle("POST /api/discord/channels", s.auth(http.HandlerFunc(s.discordChannels)))
	mux.Handle("PUT /api/discord/channels/{id}", s.auth(http.HandlerFunc(s.changeDiscordChannel)))
	mux.Handle("DELETE /api/discord/channels/{id}", s.auth(http.HandlerFunc(s.changeDiscordChannel)))
	mux.Handle("GET /api/discord/apps", s.auth(http.HandlerFunc(s.discordApps)))
	mux.Handle("PUT /api/discord/access-gate", s.auth(http.HandlerFunc(s.accessGate)))
	mux.Handle("PUT /api/discord/admin-call", s.auth(http.HandlerFunc(s.adminCall)))
	mux.Handle("GET /api/discord/tickets", s.auth(http.HandlerFunc(s.tickets)))
	mux.Handle("POST /api/discord/tickets/{id}", s.auth(http.HandlerFunc(s.tickets)))
	mux.Handle("GET /api/discord/role-cards", s.auth(http.HandlerFunc(s.roleCards)))
	mux.Handle("POST /api/discord/member-roles", s.auth(http.HandlerFunc(s.createMemberRole)))
	mux.Handle("PUT /api/discord/role-cards", s.auth(http.HandlerFunc(s.roleCards)))
	mux.Handle("POST /api/discord/apps/{app}/test", s.auth(http.HandlerFunc(s.testGreeting)))
	mux.Handle("PUT /api/discord/apps/{app}", s.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleDiscordApps(w, r, true)
	})))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, 405, "Fitur ini tidak tersedia di panel Discord lokal.")
	})
	web := spaHandler(s.cfg.WebDir)
	if web != nil {
		mux.Handle("GET /assets/", web)
		mux.Handle("GET /discord", web)
		mux.Handle("GET /discord/apps", web)
		mux.Handle("GET /discord/ticket", web)
		mux.Handle("GET /discord/music", web)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/discord", http.StatusFound)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.Host != "127.0.0.1:5189" {
			http.Error(w, "Host tidak valid.", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) beginDiscordWrite(w http.ResponseWriter) bool {
	if s.discordWrite.TryLock() {
		return true
	}
	writeErr(w, 409, "Perubahan Discord lain sedang diproses. Coba lagi sebentar.")
	return false
}

func (s *Server) changeDiscordChannel(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) || !s.beginDiscordWrite(w) {
		return
	}
	defer s.discordWrite.Unlock()
	if s.streamers == nil || !s.streamers.Bot.HasToken() {
		writeErr(w, 503, "Bot belum diatur.")
		return
	}
	var input struct {
		Guild  string `json:"guildId"`
		Before struct {
			AccessVersion string  `json:"accessVersion"`
			Name          string  `json:"name"`
			Parent        *string `json:"parent_id"`
		} `json:"before"`
		Access string               `json:"access"`
		Roles  []discord.RoleAccess `json:"roles"`
		Name   string               `json:"name"`
		Parent *string              `json:"parent_id"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Before.Parent == nil || input.Before.Name == "" || !digitsOnly(input.Guild) {
		writeErr(w, 400, "Data kanal tidak lengkap. Muat ulang daftar.")
		return
	}
	id := r.PathValue("id")
	if s.warden != nil && (input.Access != "" || r.Method == http.MethodDelete) {
		book, _, err := s.warden.TicketHistory(input.Guild, "")
		if err != nil {
			writeErr(w, 503, "Status tiket tidak tersedia.")
			return
		}
		for _, ticket := range book.Items {
			if ticket.Channel == id && (ticket.Closed == 0 || ticket.Archive && input.Access != "") {
				writeErr(w, 409, "Kelola kanal privat ini dari menu Ticket.")
				return
			}
		}
	}
	var next *discord.Channel
	action := "discord.channel.update"
	if r.Method == http.MethodDelete {
		action = "discord.channel.delete"
		var apps warden.Apps
		if s.warden != nil {
			apps = s.warden.Apps(input.Guild)
		} else {
			var err error
			apps, err = warden.ReadApps(s.cfg.DataDir, s.cfg.DiscordGuildID, input.Guild)
			if err != nil {
				writeErr(w, 503, "Koneksi Apps tidak bisa diperiksa.")
				return
			}
		}
		if apps.Claim.ChannelID == id || apps.Live.ChannelID == id || apps.Welcome.ChannelID == id || apps.Goodbye.ChannelID == id || apps.Invite.ChannelID == id || apps.Boosters.ChannelID == id || (apps.RolePanel != nil && apps.RolePanel.ChannelID == id) || (apps.Help != nil && apps.Help.Messages[id] != "") {
			writeErr(w, 409, "Putuskan koneksi kanal di Apps atau Ticket sebelum menghapusnya.")
			return
		}
	} else {
		if input.Parent == nil || input.Name == "" {
			writeErr(w, 400, "Periksa nama dan kategori tujuan.")
			return
		}
		next = &discord.Channel{Name: input.Name, Parent: *input.Parent, Selected: input.Roles}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	before := discord.Channel{Name: input.Before.Name, Parent: *input.Before.Parent, AccessVersion: input.Before.AccessVersion}
	old, result, problem := s.streamers.Bot.ChangeChannel(ctx, input.Guild, id, before, next, input.Access)
	raw, _ := json.Marshal(old)
	event := audit.Event{Action: action, Target: input.Guild + "/" + id, Before: raw, Detail: result, OK: problem == nil, Remote: remote(r)}
	if problem != nil {
		event.Error = problem.Message
		s.audit.Write(event)
		writeErr(w, problem.Status, problem.Message)
		return
	}
	s.audit.Write(event)
	writeJSON(w, 200, result)
}

func (s *Server) discordGuilds(w http.ResponseWriter, r *http.Request) {
	s.serveGuilds(w, r, false)
}

func (s *Server) serveGuilds(w http.ResponseWriter, r *http.Request, localApps bool) {
	if s.streamers == nil || !s.streamers.Bot.HasToken() {
		writeErr(w, 503, "Bot Discord belum diatur. Cek konfigurasi server.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	directory, problem := s.streamers.Bot.Guilds(ctx, r.Header.Get("X-Refresh") == "1")
	if problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	writeJSON(w, 200, struct {
		discord.GuildDirectory
		LocalApps bool `json:"localApps"`
		// Old browser tabs must keep their simulation until the new UI loads.
		ReadOnly bool `json:"readOnly"`
	}{directory, localApps, localApps})
}

func (s *Server) discordChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !confirmed(w, r) {
		return
	}
	if r.Method == http.MethodPost {
		if !s.beginDiscordWrite(w) {
			return
		}
		defer s.discordWrite.Unlock()
	}
	if s.streamers == nil || !s.streamers.Bot.HasToken() {
		writeErr(w, 503, "Bot Discord belum diatur. Cek konfigurasi server.")
		return
	}
	bot := s.streamers.Bot
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if r.Method != http.MethodPost {
		id := q(r, "guildId")
		if id == "" {
			id = bot.GuildID()
		}
		guild, problem := bot.LookupGuild(ctx, id, false)
		if problem != nil {
			writeErr(w, problem.Status, problem.Message)
			return
		}
		channels, problem := bot.Channels(ctx, guild.ID)
		if problem != nil {
			writeErr(w, problem.Status, problem.Message)
			return
		}
		if target := q(r, "accessFor"); target != "" {
			for _, channel := range channels {
				if channel.ID != target {
					continue
				}
				roles, problem := bot.AccessRoles(ctx, guild.ID)
				if problem != nil {
					writeErr(w, problem.Status, problem.Message)
					return
				}
				writeJSON(w, 200, map[string]any{"roles": roles, "channel": channel})
				return
			}
			writeErr(w, 404, "Kanal tidak tersedia.")
			return
		}
		for i := range channels {
			channels[i].Overwrites = nil
		}
		writeJSON(w, 200, map[string]any{"channels": channels, "guildId": guild.ID, "name": guild.Name})
		return
	}
	var input struct {
		Guild  string `json:"guildId"`
		Name   string `json:"name"`
		Type   *int   `json:"type"`
		Parent string `json:"parent_id"`
		Access string `json:"access"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Type == nil || input.Guild == "" {
		writeErr(w, 400, "Data kanal atau server tidak sesuai. Muat ulang daftar.")
		return
	}
	created, problem := bot.CreateChannel(ctx, input.Guild, input.Name, *input.Type, input.Parent, input.Access)
	event := audit.Event{Action: "discord.channel.create", Target: input.Guild, Remote: remote(r), Before: json.RawMessage("null"), OK: problem == nil}
	if problem != nil {
		event.Detail = input
		event.Error = problem.Message
		s.audit.Write(event)
		writeErr(w, problem.Status, problem.Message)
		return
	}
	event.Detail = created
	s.audit.Write(event)
	writeJSON(w, 201, created)
}
