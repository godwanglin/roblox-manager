package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/musicbots"
)

// Eclipse Music settings. The player itself is the separate music-bot service, which reads
// data/music_bots.json and reports back through data/music_status.json.
// Tokens go from the browser to the backend once and are never sent back.

func (s *Server) registerMusicBots(mux *http.ServeMux) {
	for route, fn := range map[string]http.HandlerFunc{
		"DELETE /api/discord/guilds/{guild}/bots/{bot}": s.leaveGuild,
		"GET /api/discord/music":                        s.eclipseMusic, "PUT /api/discord/music": s.eclipseMusicSettings,
		"POST /api/discord/music/bots": s.addMusicBot, "PUT /api/discord/music/bots/{id}": s.changeMusicBot, "DELETE /api/discord/music/bots/{id}": s.changeMusicBot,
	} {
		mux.Handle(route, s.auth(fn))
	}
}

type musicBotStatus struct {
	musicbots.Bot
	State    string            `json:"state"` // ready, invalid, missing, error
	Identity *discord.Identity `json:"identity,omitempty"`
	Player   *playerBot        `json:"player,omitempty"`
}

type playerBot struct {
	ID       string `json:"id"`
	Online   bool   `json:"online"`
	Error    string `json:"error,omitempty"`
	Sessions []struct {
		GuildID   string `json:"guildId"`
		ChannelID string `json:"channelId"`
		Title     string `json:"title"`
		Queue     int    `json:"queue"`
		Paused    bool   `json:"paused"`
	} `json:"sessions"`
}

// playerStatus reads the heartbeat of the music-bot service. It counts as running only
// while the heartbeat is fresh, so a crashed player shows as stopped.
func (s *Server) playerStatus() (bool, map[string]*playerBot) {
	raw, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "music_status.json"))
	if err != nil {
		return false, nil
	}
	var st struct {
		UpdatedAt time.Time   `json:"updatedAt"`
		Running   bool        `json:"running"`
		Bots      []playerBot `json:"bots"`
	}
	if json.Unmarshal(raw, &st) != nil || !st.Running || time.Since(st.UpdatedAt) > 45*time.Second {
		return false, nil
	}
	bots := map[string]*playerBot{}
	for i := range st.Bots {
		bots[st.Bots[i].ID] = &st.Bots[i]
	}
	return true, bots
}

func (s *Server) musicBotStore(w http.ResponseWriter) *musicbots.Store {
	s.musicBotsOnce.Do(func() {
		s.musicBots, s.musicBotsErr = musicbots.Open(s.cfg.DataDir)
	})
	if s.musicBotsErr != nil {
		writeErr(w, 503, "Pengaturan Eclipse Music tidak bisa dibaca.")
		return nil
	}
	return s.musicBots
}

func (s *Server) checkMusicBot(ctx context.Context, store *musicbots.Store, b musicbots.Bot) musicBotStatus {
	out := musicBotStatus{Bot: b}
	token := store.Token(b.ID, s.cfg.DiscordToken)
	if token == "" {
		out.State = "missing"
		return out
	}
	id, err := discord.New(token, "").Identity(ctx)
	switch {
	case discord.IsUnauthorized(err) || (err == nil && id.ID != b.UserID):
		out.State = "invalid"
	case err != nil:
		out.State = "error"
	default:
		out.State, out.Identity = "ready", &id
		out.Name, out.Avatar = id.Name, id.Avatar
	}
	return out
}

func (s *Server) eclipseMusic(w http.ResponseWriter, r *http.Request) {
	store := s.musicBotStore(w)
	if store == nil {
		return
	}
	guild := r.URL.Query().Get("guildId")
	if guild != "" && !digitsOnly(guild) {
		writeErr(w, 400, "ID server tidak valid.")
		return
	}
	view := store.View("")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	bots := make([]musicBotStatus, len(view.Bots))
	var wg sync.WaitGroup
	for i, b := range view.Bots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bots[i] = s.checkMusicBot(ctx, store, b)
		}()
	}
	wg.Wait()
	// Servers come from Eclipse Warden and from every music bot, so a server
	// that only a music bot joined can still be configured.
	guilds := []discord.GuildRef{}
	seen := map[string]bool{}
	addGuild := func(g discord.GuildRef) {
		if g.ID != "" && !seen[g.ID] {
			seen[g.ID] = true
			guilds = append(guilds, g)
		}
	}
	if s.streamers != nil && s.streamers.Bot.HasToken() {
		if dir, problem := s.streamers.Bot.Guilds(ctx, false); problem == nil {
			for _, g := range dir.Guilds {
				addGuild(discord.GuildRef{ID: g.ID, Name: g.Name})
			}
		}
	}
	for _, b := range bots {
		if b.Identity != nil {
			for _, g := range b.Identity.Guilds {
				addGuild(g)
			}
		}
	}
	// The selection is shared with the other Discord pages, so it may name a server
	// no bot here can see. Fall back to the first known server.
	if !seen[guild] {
		guild = ""
		if len(guilds) > 0 {
			guild = guilds[0].ID
		}
	}
	for i := range bots {
		if id := bots[i].Identity; id != nil {
			id.InGuild, id.InviteURL = guild != "" && id.Joined(guild), id.InviteFor(guild)
		}
	}
	running, players := s.playerStatus()
	for i := range bots {
		bots[i].Player = players[bots[i].ID]
	}
	writeJSON(w, 200, map[string]any{
		"revision": view.Revision, "settings": store.View(guild).Settings, "bots": bots, "maxBots": musicbots.MaxBots,
		"guilds": guilds, "guildId": guild, "wardenToken": s.cfg.DiscordToken != "", "player": running,
	})
}

func readMusicInput(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, 400, "Data yang dikirim tidak valid.")
		return false
	}
	return true
}

func musicStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, musicbots.ErrStale), errors.Is(err, musicbots.ErrDuplicate):
		writeErr(w, 409, err.Error())
	case errors.Is(err, musicbots.ErrFull):
		writeErr(w, 400, err.Error())
	case errors.Is(err, musicbots.ErrNotFound):
		writeErr(w, 404, err.Error())
	default:
		writeErr(w, 500, "Pengaturan Eclipse Music gagal disimpan.")
	}
}

func (s *Server) auditMusic(r *http.Request, action, target string, before musicbots.View, detail any, err error) {
	raw, _ := json.Marshal(before)
	event := audit.Event{Action: action, Target: target, Before: raw, Detail: detail, OK: err == nil, Remote: remote(r)}
	if err != nil {
		event.Error = err.Error()
	}
	s.audit.Write(event)
}

func (s *Server) eclipseMusicSettings(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	store := s.musicBotStore(w)
	if store == nil {
		return
	}
	var input struct {
		Revision int                `json:"revision"`
		Guild    string             `json:"guildId"`
		Settings musicbots.Settings `json:"settings"`
	}
	if !readMusicInput(w, r, &input) {
		return
	}
	if !digitsOnly(input.Guild) {
		writeErr(w, 400, "Pilih server Discord dulu.")
		return
	}
	if msg := input.Settings.Validate(); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	before, after, err := store.SaveSettings(input.Revision, input.Guild, input.Settings)
	s.auditMusic(r, "discord.music.settings", input.Guild, before, input.Settings, err)
	if err != nil {
		musicStoreError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "revision": after.Revision})
}

func (s *Server) addMusicBot(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	store := s.musicBotStore(w)
	if store == nil {
		return
	}
	var input struct {
		Revision int    `json:"revision"`
		Source   string `json:"source"`
		Token    string `json:"token"`
	}
	if !readMusicInput(w, r, &input) {
		return
	}
	token := ""
	switch input.Source {
	case musicbots.SourceWarden:
		token = s.cfg.DiscordToken
		if token == "" {
			writeErr(w, 503, "Token Eclipse Warden belum diatur di server.")
			return
		}
	case musicbots.SourceToken:
		token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(input.Token), "Bot "))
		if len(token) < 50 || len(token) > 120 || strings.ContainsAny(token, " \t\r\n") {
			writeErr(w, 400, "Format token bot tidak valid.")
			return
		}
		if token == s.cfg.DiscordToken {
			writeErr(w, 409, "Ini token Eclipse Warden. Pilih opsi Pakai token Eclipse Warden.")
			return
		}
	default:
		writeErr(w, 400, "Sumber token tidak dikenal.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	id, err := discord.New(token, "").Identity(ctx)
	if discord.IsUnauthorized(err) {
		writeErr(w, 400, "Token ditolak Discord. Salin ulang token dari Developer Portal.")
		return
	}
	if err != nil {
		writeErr(w, 502, "Discord tidak bisa dihubungi. Coba lagi sebentar.")
		return
	}
	stored := ""
	if input.Source == musicbots.SourceToken {
		stored = token
	}
	bot := musicbots.Bot{Source: input.Source, UserID: id.ID, Name: id.Name, Avatar: id.Avatar}
	before, after, err := store.Add(input.Revision, bot, stored)
	s.auditMusic(r, "discord.music.bot.add", id.ID, before, bot, err)
	if err != nil {
		musicStoreError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "revision": after.Revision})
}

func (s *Server) changeMusicBot(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	store := s.musicBotStore(w)
	if store == nil {
		return
	}
	var input struct {
		Revision int   `json:"revision"`
		Enabled  *bool `json:"enabled"`
	}
	if !readMusicInput(w, r, &input) {
		return
	}
	id := r.PathValue("id")
	var before, after musicbots.View
	var err error
	action := "discord.music.bot.remove"
	if r.Method == http.MethodDelete {
		before, after, err = store.Remove(input.Revision, id)
	} else {
		if input.Enabled == nil {
			writeErr(w, 400, "Status bot wajib diisi.")
			return
		}
		action = "discord.music.bot.update"
		before, after, err = store.SetEnabled(input.Revision, id, *input.Enabled)
	}
	s.auditMusic(r, action, id, before, input.Enabled, err)
	if err != nil {
		musicStoreError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "revision": after.Revision})
}

func (s *Server) leaveGuild(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) || !s.beginDiscordWrite(w) {
		return
	}
	defer s.discordWrite.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	key := r.PathValue("bot")
	var bot *discord.Bot
	actor := "warden"
	if key == "warden" {
		if s.streamers == nil || !s.streamers.Bot.HasToken() {
			writeErr(w, 503, "Eclipse Warden belum diatur.")
			return
		}
		bot = s.streamers.Bot
	} else {
		store := s.musicBotStore(w)
		if store == nil {
			return
		}
		token := store.Token(key, "")
		if token == "" || token == s.cfg.DiscordToken {
			writeErr(w, 404, "Bot musik tidak tersedia.")
			return
		}
		bot = discord.New(token, "")
		identity, err := bot.Identity(ctx)
		if err != nil {
			writeErr(w, 502, "Gagal memeriksa akun bot musik.")
			return
		}
		matched := false
		for _, b := range store.View("").Bots {
			if b.ID == key && b.Source == musicbots.SourceToken && b.UserID == identity.ID {
				matched = true
				break
			}
		}
		if !matched {
			writeErr(w, 409, "Akun bot berubah. Muat ulang halaman.")
			return
		}
		actor = identity.ID
	}
	guild, problem := bot.LookupGuild(ctx, r.PathValue("guild"), true)
	if problem != nil {
		writeErr(w, problem.Status, problem.Message)
		return
	}
	raw, _ := json.Marshal(guild)
	err := bot.LeaveGuild(ctx, guild.ID)
	event := audit.Event{Action: "discord.guild.leave", Target: guild.ID + "/" + actor, Before: raw, OK: err == nil, Remote: remote(r)}
	if err != nil {
		event.Error = "Gagal memastikan bot keluar. Muat ulang daftar server."
	}
	s.audit.Write(event)
	if err != nil {
		writeErr(w, 502, event.Error)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
