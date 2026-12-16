package api

import (
	"context"
	"encoding/json"
	"errors"
	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/warden"
	"io"
	"net/http"
	"time"
)

func (s *Server) accessGate(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) || !s.beginDiscordWrite(w) {
		return
	}
	defer s.discordWrite.Unlock()
	var input struct {
		Guild    string             `json:"guildId"`
		Revision *uint64            `json:"revision"`
		Config   *warden.GateConfig `json:"config"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Config == nil || input.Revision == nil || !digitsOnly(input.Guild) {
		writeErr(w, 400, "Periksa pengaturan Access Gate.")
		return
	}
	if s.warden == nil || s.streamers == nil {
		writeErr(w, 503, "Bot belum siap.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 32*time.Second)
	defer cancel()
	if _, problem := s.streamers.Bot.LookupGuild(ctx, input.Guild, true); problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	result, err := s.warden.ChangeGate(ctx, input.Guild, *input.Revision, *input.Config, remote(r), false)
	before, _ := json.Marshal(result.Before.Gate)
	event := audit.Event{Action: "discord.gate.configure", Before: before, Target: input.Guild, Remote: remote(r), OK: err == nil, Detail: input.Config}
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
	result.Apps.InviteCode = ""
	writeJSON(w, 200, result)
}

// Share the Discord writer with channel edits, including gateway-created channels.
func (s *Server) WatchGate(ctx context.Context) {
	tick := time.NewTicker(90 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.warden.GateChanges():
		}
		s.discordWrite.Lock()
		s.warden.SyncGates(ctx)
		s.discordWrite.Unlock()
	}
}
