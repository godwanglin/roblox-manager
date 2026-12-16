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

func (s *Server) adminCall(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) || !s.beginDiscordWrite(w) {
		return
	}
	defer s.discordWrite.Unlock()
	var input struct {
		Guild    string               `json:"guildId"`
		Revision *uint64              `json:"revision"`
		Minutes  int                  `json:"minutes"`
		Channels []string             `json:"channels"`
		Tickets  *warden.TicketConfig `json:"tickets"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Revision == nil || !digitsOnly(input.Guild) || input.Channels == nil {
		writeErr(w, 400, "Periksa kanal dan jeda panggilan.")
		return
	}
	if s.warden == nil || s.streamers == nil || !s.warden.OnlineFor(input.Guild) {
		writeErr(w, 503, "Gateway belum terhubung.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 32*time.Second)
	defer cancel()
	if _, problem := s.streamers.Bot.LookupGuild(ctx, input.Guild, true); problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	result, err := s.warden.ChangeHelp(ctx, input.Guild, *input.Revision, input.Minutes, input.Channels, input.Tickets)
	before, _ := json.Marshal(result.Before.Help)
	event := audit.Event{Action: "discord.admin-call.configure", Before: before, Target: input.Guild, Remote: remote(r), OK: err == nil, Detail: result.Apps.Help}
	if err != nil {
		event.Error = err.Error()
		s.audit.Write(event)
		code := 422
		if errors.Is(err, warden.ErrStale) {
			code = 409
		}
		writeErr(w, code, err.Error())
		return
	}
	s.audit.Write(event)
	if gate := result.Apps.Gate; gate != nil && gate.Enabled {
		synced, problem := s.warden.ChangeGate(ctx, input.Guild, result.Apps.Revision, gate.GateConfig, remote(r), true)
		if problem != nil || synced.Warning != "" {
			result.Warning = "Panel tersimpan. Sinkronkan Access Gate untuk memeriksa izin lihat Admin."
		} else {
			result.Apps = synced.Apps
		}
	}
	result.Apps.InviteCode = ""
	writeJSON(w, 200, result)
}
