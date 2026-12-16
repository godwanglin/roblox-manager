package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"

	"hihu-dashboard/internal/audit"
)

func (s *Server) tickets(w http.ResponseWriter, r *http.Request) {
	write := r.Method == http.MethodPost
	if write {
		if !confirmed(w, r) || !s.beginDiscordWrite(w) {
			return
		}
		defer s.discordWrite.Unlock()
	}
	if s.warden == nil || s.streamers == nil {
		writeErr(w, 503, "Bot belum siap.")
		return
	}
	guild := q(r, "guildId")
	ctx, cancel := context.WithTimeout(r.Context(), 32*time.Second)
	defer cancel()
	if _, problem := s.streamers.Bot.LookupGuild(ctx, guild, write); problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if write {
		var in struct {
			Action string `json:"action"`
			Text   string `json:"text"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12288))
		dec.DisallowUnknownFields()
		id := r.PathValue("id")
		if !digitsOnly(id) || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || (in.Action != "claim" && in.Action != "close" && in.Action != "reply") {
			writeErr(w, 400, "Periksa tindakan tiket.")
			return
		}
		var err error
		if in.Action == "reply" {
			err = s.warden.ReplyTicket(ctx, guild, id, in.Text)
		} else {
			err = s.warden.DashboardTicket(ctx, guild, id, in.Action)
		}
		s.audit.Write(audit.Event{Action: "discord.ticket.dashboard." + in.Action, Target: guild + "/" + id, Before: json.RawMessage("null"), Remote: remote(r), OK: err == nil})
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if id := q(r, "chat"); id != "" {
		lines, err := s.warden.TicketChat(ctx, guild, id)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"lines": lines})
		return
	}
	id := q(r, "transcript")
	book, lines, err := s.warden.TicketHistory(guild, id)
	if err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	if id != "" {
		writeJSON(w, 200, map[string]any{"lines": lines})
		return
	}
	slices.Reverse(book.Items)
	apps := s.warden.Apps(guild)
	if q(r, "list") == "1" {
		writeJSON(w, 200, map[string]any{"items": book.Items, "online": s.warden.OnlineFor(guild), "apps": map[string]any{"revision": apps.Revision, "adminCall": apps.Help}})
		return
	}
	roles, problem := s.streamers.Bot.AccessRoles(ctx, guild)
	if problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	writeJSON(w, 200, map[string]any{"roles": roles, "items": book.Items, "category": book.Category})
}
