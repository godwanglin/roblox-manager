package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/streamers"
)

// SetStreamers plugs the streamer registry in (page "Streamer").
func (s *Server) SetStreamers(svc *streamers.Service) { s.streamers = svc }

func (s *Server) streamerSvc(w http.ResponseWriter) (*streamers.Service, bool) {
	if s.streamers == nil {
		writeErr(w, http.StatusServiceUnavailable, "streamer registry is not enabled")
		return nil, false
	}
	return s.streamers, true
}

func streamerID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return 0, false
	}
	return id, true
}

// GET /api/streamers/config: what the page needs to show the setup state (never the bot token).
func (s *Server) streamerConfig(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out := map[string]any{
		"store": s.cfg.StreamerStore, "topic": s.cfg.StreamerTopic, "groupId": s.cfg.StreamerGroupID,
		"trackEvery": s.cfg.TrackInterval.String(), "roles": streamers.Roles,
	}
	if name, err := s.web.GroupName(ctx, s.cfg.StreamerGroupID); err == nil {
		out["groupName"] = name
	}
	d := map[string]any{"configured": svc.Bot.Configured()}
	// Streamers can come from any server the bot joined, so list them all.
	if svc.Bot.Configured() {
		if dir, problem := svc.Bot.Guilds(ctx, false); problem == nil {
			guilds := make([]map[string]string, 0, len(dir.Guilds))
			for _, g := range dir.Guilds {
				guilds = append(guilds, map[string]string{"id": g.ID, "name": g.Name})
			}
			d["guilds"] = guilds
		} else {
			d["error"] = problem.Message
		}
	}
	if svc.BotStatus != nil {
		d["bot"] = svc.BotStatus()
	}
	d["category"], d["claimChannel"], d["liveChannel"] = s.cfg.DiscordCategory, s.cfg.DiscordClaim, s.cfg.DiscordLive
	out["discord"] = d
	out["universe"] = s.cfg.StreamerUniverse
	out["liveEvery"] = s.cfg.LiveInterval.String()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listStreamers(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"streamers": svc.Store.List(u)})
}

// POST /check: validate without saving (the form calls it before registering).
func (s *Server) checkStreamer(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	var in streamers.Input
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, svc.Check(ctx, u, in))
}

func (s *Server) registerStreamer(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	var in streamers.Input
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, code := svc.Register(ctx, u, in, remote(r))
	if rec := res.Record; rec != nil && u == svc.Universe() && rec.Discord.GuildID == s.cfg.StreamerGuild && s.warden != nil && s.warden.PanelEnabled(rec.Discord.GuildID) {
		if err := s.warden.GrantVerified(ctx, rec.Discord.GuildID, rec.Discord.ID, remote(r)); err != nil {
			res.Warning = err.Error()
		}
	}
	writeJSON(w, code, res)
}

func (s *Server) setStreamerRole(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	id, ok := streamerID(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := svc.SetRole(r.Context(), u, id, body.Role, remote(r))
	if err != nil {
		streamerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) recheckStreamer(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	id, ok := streamerID(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	rec, err := svc.Recheck(ctx, u, id, true)
	if err != nil {
		streamerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) removeStreamer(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	id, ok := streamerID(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	if err := svc.Remove(r.Context(), u, id, remote(r)); err != nil {
		streamerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func streamerFail(w http.ResponseWriter, err error) {
	if errors.Is(err, streamers.ErrBusy) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

// ---------------------------------------------------------------- self-registrations (Discord)

func (s *Server) listStreamerRequests(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": svc.Requests.List(u), "pending": svc.Requests.PendingCount(u)})
}

func (s *Server) approveStreamerRequest(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	rec, err := svc.Approve(ctx, u, r.PathValue("id"), body.Role, remote(r))
	if err != nil {
		streamerFail(w, err)
		return
	}
	warning := "Verified Streamer belum terhubung di server pendaftar."
	req, ok := svc.Requests.Get(u, r.PathValue("id"))
	if ok && req.Status == streamers.ReqApproved && !req.Auto && req.DiscordID == rec.Discord.ID && req.GuildID == rec.Discord.GuildID && req.GuildID != "" && s.warden != nil {
		if err := s.warden.GrantVerified(ctx, req.GuildID, req.DiscordID, remote(r)); err != nil {
			warning = err.Error()
		} else {
			warning = ""
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec, "warning": warning})
}

func (s *Server) rejectStreamerRequest(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req, err := svc.Reject(u, r.PathValue("id"), body.Reason, remote(r))
	if err != nil {
		streamerFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": req})
}

// POST /api/streamers/bot/setup: refresh the registration panels linked in Discord Apps.
func (s *Server) streamerBotSetup(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	if svc.BotSetup == nil {
		writeErr(w, http.StatusServiceUnavailable, "bot Discord tidak tersambung")
		return
	}
	before, _ := json.Marshal(svc.BotStatus())
	err := svc.BotSetup()
	event := audit.Event{Action: "discord.apps.sync", Target: "streamer", Before: before, Remote: remote(r), OK: err == nil}
	if err != nil {
		event.Error = "Sinkronisasi panel gagal. Periksa kanal dan izin bot di Apps."
		s.audit.Write(event)
		writeErr(w, http.StatusBadGateway, event.Error)
		return
	}
	s.audit.Write(event)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bot": svc.BotStatus()})
}

// GET /streamers-game: creator roles in the game that aren't registered here (?fresh=1 rescans).
func (s *Server) listGameOnlyStreamers(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	list, err := svc.GameOnly(ctx, u, q(r, "fresh") == "1" || r.Header.Get("X-Refresh") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"streamers": list})
}
