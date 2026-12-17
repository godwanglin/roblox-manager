package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/warden"
)

func (s *Server) SetWarden(b *warden.Bot) {
	s.warden = b
	if b != nil {
		b.SetRoleAudit(s.audit)
	}
}

func (s *Server) discordApps(w http.ResponseWriter, r *http.Request) {
	s.handleDiscordApps(w, r, false)
}

func (s *Server) handleDiscordApps(w http.ResponseWriter, r *http.Request, localREST bool) {
	write := r.Method == http.MethodPut
	if write && !confirmed(w, r) {
		return
	}
	if write {
		if !s.beginDiscordWrite(w) {
			return
		}
		defer s.discordWrite.Unlock()
	}
	if s.streamers == nil || !s.streamers.Bot.HasToken() {
		writeErr(w, 503, "Bot Discord belum diatur.")
		return
	}
	app := r.PathValue("app")
	var input struct {
		Panel    *warden.PanelOptions `json:"panel"`
		Guild    string               `json:"guildId"`
		Channel  *string              `json:"channelId"`
		Enabled  *bool                `json:"enabled"`
		Revision *uint64              `json:"revision"`
	}
	guild := q(r, "guildId")
	if write {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || (app == "panel") != (input.Panel != nil) || (app != "panel" && app != "claim" && app != "live" && app != "welcome" && app != "goodbye" && app != "invite" && app != "boosters") ||
			input.Channel == nil || input.Enabled == nil || input.Revision == nil || (*input.Channel != "" && (!digitsOnly(*input.Channel) || len(*input.Channel) > 20 || len(*input.Channel) < 15)) || (*input.Enabled && *input.Channel == "") {
			writeErr(w, 400, "Periksa aplikasi, kanal, dan status koneksi.")
			return
		}
		guild = input.Guild
		if s.warden == nil || (!localREST && !s.warden.Status().Connected) {
			writeErr(w, 503, "Bot belum tersambung. Coba lagi setelah bot online.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	server, problem := s.streamers.Bot.LookupGuild(ctx, guild, write)
	if problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	if !write {
		var apps warden.Apps
		online := false
		if s.warden != nil {
			apps = s.warden.Apps(guild)
			online = s.warden.OnlineFor(guild)
		} else {
			var err error
			apps, err = warden.ReadApps(s.cfg.DataDir, guild)
			if err != nil {
				writeErr(w, 500, "Koneksi aplikasi tidak terbaca.")
				return
			}
		}
		var previews map[string]warden.Greeting
		var boostWarning string
		if s.warden != nil {
			previews = s.warden.GreetingPreviews(ctx, server.Name)
			check, stop := context.WithTimeout(ctx, 7*time.Second)
			previews["boosters"], boostWarning = s.warden.BoostPreview(check, guild, server.Name)
			stop()
		}
		var roles []discord.AccessRole
		if online {
			roles, _ = s.streamers.Bot.AccessRoles(ctx, guild)
		}
		apps.InviteCode = ""
		writeJSON(w, 200, map[string]any{"guildId": guild, "apps": apps, "online": online, "panelRoles": roles,
			"memberEvents": online && s.warden.MemberEvents(), "previews": previews, "boostWarning": boostWarning})
		return
	}
	link := warden.Link{ChannelID: *input.Channel, Enabled: *input.Enabled}
	var result warden.Result
	var err error
	var detail any = link
	if app == "panel" {
		result, err = s.warden.ChangePanel(ctx, guild, link, *input.Panel, *input.Revision)
		detail = result.Apps.Panel
	} else {
		result, err = s.warden.Change(ctx, guild, app, link, *input.Revision)
	}
	result.Before.InviteCode = ""
	result.Apps.InviteCode = ""
	before, _ := json.Marshal(result.Before)
	event := audit.Event{Action: "discord.apps." + app, Target: guild, Before: before, Detail: detail, Remote: remote(r), OK: err == nil}
	if err != nil {
		event.Error = err.Error()
		s.audit.Write(event)
		code := http.StatusUnprocessableEntity
		if errors.Is(err, warden.ErrStale) {
			code = http.StatusConflict
		}
		writeErr(w, code, event.Error)
		return
	}
	s.audit.Write(event)
	writeJSON(w, 200, result)
}

func (s *Server) testGreeting(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) || !s.beginDiscordWrite(w) {
		return
	}
	defer s.discordWrite.Unlock()
	app := r.PathValue("app")
	var input struct {
		Guild    string  `json:"guildId"`
		Revision *uint64 `json:"revision"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if (app != "welcome" && app != "goodbye" && app != "boosters") || dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Revision == nil || !digitsOnly(input.Guild) {
		writeErr(w, 400, "Periksa server dan aplikasi yang dipilih.")
		return
	}
	if s.warden == nil || s.streamers == nil || !s.streamers.Bot.HasToken() {
		writeErr(w, 503, "Bot belum siap.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	g, problem := s.streamers.Bot.LookupGuild(ctx, input.Guild, true)
	if problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	ch, err := s.warden.TestGreeting(ctx, g.ID, g.Name, app, *input.Revision)
	event := audit.Event{Action: "discord.apps." + app + ".test", Target: g.ID + "/" + ch, Remote: r.RemoteAddr, Before: json.RawMessage("null"), OK: err == nil}
	if err != nil {
		event.Error = err.Error()
	}
	s.audit.Write(event)
	if err != nil {
		code := 422
		if errors.Is(err, warden.ErrStale) {
			code = 409
		}
		writeErr(w, code, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
