package streamers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/opencloud"
	"hihu-dashboard/internal/robloxweb"
)

type Service struct {
	Store  *Store
	cfg    *config.Config
	oc     *opencloud.Client
	web    *robloxweb.Client
	Bot    *discord.Bot
	audit  *audit.Log
	logger *log.Logger
	hc     *http.Client
	busy   sync.Map // "u/id" -> struct{}: one write per streamer at a time

	Requests  *RequestStore
	QueueOnly bool // Local gateway must not grant roles in the live game.
	Settings  *SettingsStore
	// Notify tells a Discord user the outcome of their request (set by the bot; may be nil)
	Notify func(discordID string, ok bool, title, text string)
	// BotStatus reports the Discord bot connection / channels (set by the bot; may be nil)
	BotStatus func() any
	// BotSetup re-runs the bot's channel setup (after the bot got new permissions)
	BotSetup func() error
}

func NewService(st *Store, rq *RequestStore, set *SettingsStore, cfg *config.Config, oc *opencloud.Client, web *robloxweb.Client, bot *discord.Bot, al *audit.Log, logger *log.Logger) *Service {
	return &Service{Store: st, Requests: rq, Settings: set, cfg: cfg, oc: oc, web: web, Bot: bot, audit: al, logger: logger, hc: &http.Client{Timeout: 15 * time.Second}}
}

// HTTP is the client used for TikTok calls (shared with the bot's live watcher).
func (s *Service) HTTP() *http.Client { return s.hc }

// Universe the Discord bot registers streamers for.
func (s *Service) Universe() string { return s.cfg.StreamerUniverse }

// ---------------------------------------------------------------- validation

type Input struct {
	GuildID      string `json:"-"`       // Set only for a verified gateway interaction.
	Roblox       string `json:"roblox"`  // username or user ID
	TikTok       string `json:"tiktok"`  // username, @username or profile link
	Discord      string `json:"discord"` // username or user ID
	Role         string `json:"role"`    // Streamers / ContentCreators
	TikTokManual bool   `json:"tiktokManual"`
	Note         string `json:"note"`
}

type RobloxCheck struct {
	OK    bool            `json:"ok"`
	User  *robloxweb.User `json:"user,omitempty"`
	Error string          `json:"error,omitempty"`
}

type GroupCheck struct {
	OK bool `json:"ok"`
	robloxweb.GroupRole
	Error string `json:"error,omitempty"`
}

type TikTokCheck struct {
	OK bool `json:"ok"`
	TikTokResult
}

const (
	DiscordOK           = "ok"           // member of our server
	DiscordNotMember    = "notmember"    // account exists (ID given) but not in our server
	DiscordNotFound     = "notfound"     // no member with that username in our server
	DiscordUnconfigured = "unconfigured" // bot not set up
	DiscordError        = "error"
)

type DiscordCheck struct {
	OK       bool          `json:"ok"`
	Status   string        `json:"status"`
	User     *discord.User `json:"user,omitempty"`
	Avatar   string        `json:"avatar,omitempty"`
	JoinedAt *time.Time    `json:"joinedAt,omitempty"`
	GuildID  string        `json:"guildId,omitempty"`
	Error    string        `json:"error,omitempty"`
}

type CheckResult struct {
	Roblox   RobloxCheck  `json:"roblox"`
	Group    GroupCheck   `json:"group"`
	TikTok   TikTokCheck  `json:"tiktok"`
	Discord  DiscordCheck `json:"discord"`
	Summit   SummitCheck  `json:"summit"`
	Existing *Record      `json:"existing,omitempty"`
	Problems []string     `json:"problems"`
	OK       bool         `json:"ok"`
}

func (s *Service) Check(ctx context.Context, u string, in Input) CheckResult {
	var res CheckResult
	var wg sync.WaitGroup

	wg.Add(3)
	go func() { // Roblox account, then community membership
		defer wg.Done()
		q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.Roblox), "@"))
		if q == "" {
			res.Roblox.Error = "Username / UserId Roblox wajib diisi"
			res.Group.Error = "Menunggu akun Roblox"
			return
		}
		user, err := s.web.Lookup(ctx, q)
		if err != nil {
			res.Roblox.Error = "Akun Roblox tidak ditemukan"
			res.Group.Error = "Menunggu akun Roblox"
			return
		}
		res.Roblox.OK, res.Roblox.User = true, user
		res.Summit = s.checkSummit(ctx, u, user.ID)
		res.Group.GroupID = s.cfg.StreamerGroupID
		gr, err := s.web.GroupRoleOf(ctx, user.ID, s.cfg.StreamerGroupID)
		if err != nil {
			res.Group.Error = "Gagal cek komunitas: " + err.Error()
			return
		}
		res.Group.GroupRole = *gr
		res.Group.OK = gr.Member
		if !gr.Member {
			res.Group.Error = "Belum join komunitas"
		}
	}()
	go func() {
		defer wg.Done()
		if strings.TrimSpace(in.TikTok) == "" {
			res.TikTok.Status, res.TikTok.Message = TikTokInvalid, "Username TikTok wajib diisi"
			return
		}
		res.TikTok.TikTokResult = CheckTikTok(ctx, s.hc, in.TikTok)
		switch res.TikTok.Status {
		case TikTokOK:
			res.TikTok.OK = true
		case TikTokUnknown, TikTokNotFound: // not found may also be a private account
			if in.TikTokManual {
				res.TikTok.OK, res.TikTok.Status, res.TikTok.Message = true, TikTokManual, "Dikonfirmasi manual oleh admin"
			}
		}
	}()
	go func() {
		defer wg.Done()
		res.Discord = s.checkDiscord(ctx, in.Discord, in.GuildID)
	}()
	wg.Wait()

	if res.Roblox.OK {
		if rec, ok := s.Store.Get(u, res.Roblox.User.ID); ok {
			res.Existing = &rec
		}
	}
	if !res.Roblox.OK {
		res.Problems = append(res.Problems, res.Roblox.Error)
	} else if !res.Group.OK {
		res.Problems = append(res.Problems, "Komunitas: "+res.Group.Error)
	}
	if !res.TikTok.OK {
		msg := res.TikTok.Message
		if res.TikTok.Status == TikTokUnknown || res.TikTok.Status == TikTokNotFound {
			msg += " (centang konfirmasi manual kalau sudah dicek)"
		}
		res.Problems = append(res.Problems, "TikTok: "+msg)
	}
	if !res.Discord.OK {
		res.Problems = append(res.Problems, "Discord: "+res.Discord.Error)
	}
	res.OK = len(res.Problems) == 0
	if res.Problems == nil {
		res.Problems = []string{}
	}
	return res
}

func (s *Service) checkDiscord(ctx context.Context, raw, guild string) DiscordCheck {
	var d DiscordCheck
	q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
	if q == "" {
		d.Status, d.Error = DiscordError, "Username Discord wajib diisi"
		return d
	}
	if !s.Bot.Configured() {
		d.Status, d.Error = DiscordUnconfigured, discord.ErrNotConfigured.Error()
		return d
	}
	var m *discord.Member
	var err error
	if guild != "" {
		m, err = s.Bot.GuildMember(ctx, guild, q)
	} else {
		m, guild, err = s.findMember(ctx, q, "")
	}
	if err != nil {
		d.Status, d.Error = DiscordError, err.Error()
		return d
	}
	if m == nil {
		// with an ID we can still tell "real account, just not in the server"
		if _, perr := strconv.ParseUint(q, 10, 64); perr == nil {
			if u, uerr := s.Bot.UserByID(ctx, q); uerr == nil && u != nil {
				d.Status, d.User, d.Avatar, d.Error = DiscordNotMember, u, discord.AvatarURL(*u), "Akun ada, tapi belum join server Discord"
				return d
			}
		}
		d.Status, d.Error = DiscordNotFound, "Tidak ditemukan di server Discord (belum join atau username salah)"
		return d
	}
	if m.User.Bot {
		d.Status, d.Error = DiscordError, "Itu akun bot"
		return d
	}
	d.OK, d.Status, d.User, d.Avatar, d.JoinedAt, d.GuildID = true, DiscordOK, &m.User, discord.AvatarURL(m.User), m.JoinedAt, guild
	return d
}

// findMember looks in every server the bot has joined, the preferred one first. It returns
// "not found" only when every server answered, so an unreachable server is an error.
func (s *Service) findMember(ctx context.Context, query, prefer string) (*discord.Member, string, error) {
	dir, problem := s.Bot.Guilds(ctx, false)
	if problem != nil {
		return nil, "", errors.New(problem.Message)
	}
	ids := make([]string, 0, len(dir.Guilds))
	for _, g := range dir.Guilds {
		if g.ID == prefer {
			ids = append([]string{g.ID}, ids...)
		} else {
			ids = append(ids, g.ID)
		}
	}
	if len(ids) == 0 {
		return nil, "", errors.New("bot belum bergabung ke server Discord mana pun")
	}
	var first error
	for _, id := range ids {
		m, err := s.Bot.FindMemberIn(ctx, id, query)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if m != nil {
			return m, id, nil
		}
	}
	return nil, "", first
}

// ---------------------------------------------------------------- game data store

type gameRecord struct {
	Role   string `json:"Role"`
	Name   string `json:"Name,omitempty"`
	Source string `json:"Source,omitempty"`
	By     string `json:"By,omitempty"`
	At     int64  `json:"At,omitempty"`
}

// writeGame stores the role for the game and tells live servers. The returned
// GameState says whether live servers were reached (if not, it applies on next join).
func (s *Service) writeGame(ctx context.Context, u string, id int64, name, role, remote string) (GameState, error) {
	key := strconv.FormatInt(id, 10)
	val, _ := json.Marshal(gameRecord{Role: role, Name: name, Source: "Dashboard", By: "dashboard", At: time.Now().Unix()})
	var before json.RawMessage
	if e, err := s.oc.GetEntry(ctx, u, s.cfg.StreamerStore, "global", key, ""); err == nil {
		before, _ = json.Marshal(e)
	}
	_, err := s.oc.PutEntry(ctx, u, s.cfg.StreamerStore, "global", key, opencloud.EntryWrite{Value: val, Users: []string{"users/" + key}}, "")
	s.audit.Write(audit.Event{Action: "streamer.role", Universe: u, Target: s.cfg.StreamerStore + "/global/" + key,
		Detail: map[string]any{"role": role, "name": name}, Before: before, OK: err == nil, Error: errStr(err), Remote: remote})
	if err != nil {
		return GameState{}, err
	}
	gs := GameState{Role: role, Source: "Dashboard", At: time.Now().UTC(), Live: true}
	msg, _ := json.Marshal(map[string]any{"Op": "Sync", "UserId": id})
	if perr := s.oc.PublishMessage(ctx, u, s.cfg.StreamerTopic, string(msg)); perr != nil {
		gs.Live = false
		gs.Error = "Tersimpan, tapi server live tidak bisa dikabari (" + shortErr(perr) + "); berlaku saat pemain join berikutnya"
	}
	return gs, nil
}

// readGame reads what the game's data store says now.
func (s *Service) readGame(ctx context.Context, u string, id int64) (GameState, error) {
	e, err := s.oc.GetEntry(ctx, u, s.cfg.StreamerStore, "global", strconv.FormatInt(id, 10), "")
	if opencloud.IsNotFound(err) {
		return GameState{Role: "", Source: "", Error: "Belum ada di data store game"}, nil
	}
	if err != nil {
		return GameState{}, err
	}
	var g gameRecord
	json.Unmarshal(e.Value, &g)
	gs := GameState{Role: g.Role, Source: g.Source, Live: true}
	if g.At > 0 {
		gs.At = time.Unix(g.At, 0).UTC()
	}
	return gs, nil
}

// ---------------------------------------------------------------- actions

var ErrBusy = errors.New("streamer ini sedang diproses, tunggu sebentar")

func (s *Service) lock(u string, id int64) (func(), error) {
	k := u + "/" + strconv.FormatInt(id, 10)
	if _, loaded := s.busy.LoadOrStore(k, struct{}{}); loaded {
		return nil, ErrBusy
	}
	return func() { s.busy.Delete(k) }, nil
}

type RegisterResult struct {
	Record *Record     `json:"record,omitempty"`
	Check  CheckResult `json:"check"`
	Error  string      `json:"error,omitempty"`
}

// Register re-runs every check (never trusts the browser), then writes the game role + local record.
func (s *Service) Register(ctx context.Context, u string, in Input, remote string) (RegisterResult, int) {
	if _, ok := Roles[in.Role]; !ok {
		return RegisterResult{Error: "Role harus Streamers atau ContentCreators"}, http.StatusBadRequest
	}
	chk := s.Check(ctx, u, in)
	if !chk.OK {
		return RegisterResult{Check: chk, Error: "Validasi belum lolos"}, http.StatusUnprocessableEntity
	}
	user := chk.Roblox.User
	unlock, err := s.lock(u, user.ID)
	if err != nil {
		return RegisterResult{Check: chk, Error: err.Error()}, http.StatusConflict
	}
	defer unlock()

	gs, err := s.writeGame(ctx, u, user.ID, user.Name, in.Role, remote)
	if err != nil {
		return RegisterResult{Check: chk, Error: "Gagal menulis data store game: " + shortErr(err)}, http.StatusBadGateway
	}
	now := time.Now().UTC()
	rec, err := s.Store.Update(u, user.ID, func(r *Record, isNew bool) {
		r.Name, r.DisplayName, r.Headshot, r.Role = user.Name, user.DisplayName, user.Headshot, in.Role
		r.Group = GroupState{Member: chk.Group.Member, Role: chk.Group.Role, Rank: chk.Group.Rank, CheckedAt: now}
		r.TikTok = TikTokState{Username: chk.TikTok.Username, Status: chk.TikTok.Status, Nickname: chk.TikTok.Nickname, CheckedAt: now}
		du := chk.Discord.User
		guild := in.GuildID
		if guild == "" {
			guild = chk.Discord.GuildID
		}
		r.Discord = DiscordState{GuildID: guild, ID: du.ID, Username: du.Username, GlobalName: du.GlobalName, Avatar: chk.Discord.Avatar,
			InServer: true, JoinedAt: chk.Discord.JoinedAt, CheckedAt: now}
		r.Note = strings.TrimSpace(in.Note)
		r.Game = gs
		if isNew {
			r.Log("register", "Didaftarkan sebagai "+Roles[in.Role])
		} else {
			r.Log("register", "Data diperbarui, role "+Roles[in.Role])
		}
	})
	if err != nil {
		return RegisterResult{Check: chk, Error: "Role game tersimpan, tapi file lokal gagal: " + err.Error()}, http.StatusInternalServerError
	}
	return RegisterResult{Record: &rec, Check: chk}, http.StatusOK
}

// SetRole changes / revokes ("" ) the in-game role of a registered streamer.
func (s *Service) SetRole(ctx context.Context, u string, id int64, role, remote string) (Record, error) {
	if _, ok := Roles[role]; !ok && role != "" {
		return Record{}, errors.New("role tidak dikenal")
	}
	rec, ok := s.Store.Get(u, id)
	if !ok {
		return Record{}, errors.New("streamer tidak terdaftar")
	}
	unlock, err := s.lock(u, id)
	if err != nil {
		return Record{}, err
	}
	defer unlock()
	gs, err := s.writeGame(ctx, u, id, rec.Name, role, remote)
	if err != nil {
		return Record{}, fmt.Errorf("gagal menulis data store game: %s", shortErr(err))
	}
	return s.Store.Update(u, id, func(r *Record, _ bool) {
		r.Role, r.Game = role, gs
		if role == "" {
			r.Log("role", "Role dicabut")
		} else {
			r.Log("role", "Role diubah ke "+Roles[role])
		}
	})
}

// Remove revokes the in-game role, then forgets the local metadata.
func (s *Service) Remove(ctx context.Context, u string, id int64, remote string) error {
	rec, ok := s.Store.Get(u, id)
	if !ok {
		return errors.New("streamer tidak terdaftar")
	}
	unlock, err := s.lock(u, id)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := s.writeGame(ctx, u, id, rec.Name, "", remote); err != nil {
		return fmt.Errorf("gagal mencabut role di game: %s", shortErr(err))
	}
	b, _ := json.Marshal(rec)
	s.audit.Write(audit.Event{Action: "streamer.remove", Universe: u, Target: strconv.FormatInt(id, 10), Before: b, OK: true, Remote: remote})
	return s.Store.Delete(u, id)
}

// Recheck refreshes community, Discord, TikTok and the game's data store for one streamer.
func (s *Service) Recheck(ctx context.Context, u string, id int64, withTikTok bool) (Record, error) {
	rec, ok := s.Store.Get(u, id)
	if !ok {
		return Record{}, errors.New("streamer tidak terdaftar")
	}
	s.refresh(ctx, u, rec, withTikTok, true)
	rec, _ = s.Store.Get(u, id)
	return rec, nil
}

// refresh = one tracker pass for one streamer; changes are written to the history.
func (s *Service) refresh(ctx context.Context, u string, rec Record, withTikTok, withGame bool) {
	now := time.Now().UTC()
	var gr *robloxweb.GroupRole
	gErr := ""
	if g, err := s.web.GroupRoleOf(ctx, rec.UserID, s.cfg.StreamerGroupID); err == nil {
		gr = g
	} else {
		gErr = shortErr(err)
	}
	var mem *discord.Member
	dErr, dChecked, dGuild := "", false, ""
	if s.Bot.Configured() && rec.Discord.ID != "" {
		m, guild, err := s.findMember(ctx, rec.Discord.ID, rec.Discord.GuildID)
		if err != nil {
			dErr = shortErr(err)
		} else {
			mem, dChecked, dGuild = m, true, guild
		}
	}
	var tt *TikTokResult
	if withTikTok && rec.TikTok.Status != TikTokManual {
		r := CheckTikTok(ctx, s.hc, rec.TikTok.Username)
		tt = &r
	}
	var gs *GameState
	if withGame {
		if g, err := s.readGame(ctx, u, rec.UserID); err == nil {
			gs = &g
		}
	}

	s.Store.Update(u, rec.UserID, func(r *Record, _ bool) {
		if gr != nil {
			if r.Group.Member && !gr.Member {
				r.Log("group", "Keluar dari komunitas Roblox")
				s.logger.Printf("streamer %s (%d) left the Roblox community", r.Name, r.UserID)
			} else if !r.Group.Member && gr.Member {
				r.Log("group", "Join komunitas Roblox lagi")
			}
			r.Group = GroupState{Member: gr.Member, Role: gr.Role, Rank: gr.Rank, CheckedAt: now}
		} else {
			r.Group.Error = gErr
		}
		if dChecked {
			in := mem != nil
			switch {
			case r.Discord.InServer && !in:
				t := now
				r.Discord.LeftAt = &t
				r.Log("discord", "Keluar dari server Discord")
				s.logger.Printf("streamer %s (%d) left the Discord server", r.Name, r.UserID)
			case !r.Discord.InServer && in:
				r.Discord.LeftAt = nil
				r.Log("discord", "Join server Discord lagi")
			}
			r.Discord.InServer = in
			if mem != nil {
				r.Discord.GuildID = dGuild
				r.Discord.Username, r.Discord.GlobalName, r.Discord.JoinedAt = mem.User.Username, mem.User.GlobalName, mem.JoinedAt
				r.Discord.Avatar = discord.AvatarURL(mem.User)
			}
			r.Discord.CheckedAt, r.Discord.Error = now, ""
		} else if dErr != "" {
			r.Discord.Error = dErr
		}
		if tt != nil && tt.Status != TikTokUnknown {
			if r.TikTok.Status == TikTokOK && tt.Status == TikTokNotFound {
				r.Log("tiktok", "Akun TikTok tidak ditemukan lagi")
			}
			r.TikTok.Status, r.TikTok.CheckedAt = tt.Status, now
			if tt.Nickname != "" {
				r.TikTok.Nickname = tt.Nickname
			}
		}
		if gs != nil {
			if gs.Role != r.Role && gs.Source == "Panel" {
				r.Log("game", "Role diubah dari panel game: "+roleText(gs.Role))
				r.Role = gs.Role
			}
			live := r.Game.Live
			r.Game = *gs
			r.Game.Live = live
		}
	})
}

// Track re-checks community + Discord for every streamer, every TrackInterval
// (TikTok + game data store once a day, they are slower / cost data store budget).
func (s *Service) Track(ctx context.Context) {
	if s.cfg.TrackInterval <= 0 {
		return
	}
	s.logger.Printf("streamer tracker: every %s (discord bot configured: %v)", s.cfg.TrackInterval, s.Bot.Configured())
	t := time.NewTicker(s.cfg.TrackInterval)
	defer t.Stop()
	lastDeep := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		deep := time.Since(lastDeep) > 24*time.Hour
		if deep {
			lastDeep = time.Now()
		}
		for u, ids := range s.Store.All() {
			for _, id := range ids {
				rec, ok := s.Store.Get(u, id)
				if !ok {
					continue
				}
				c, cancel := context.WithTimeout(ctx, 60*time.Second)
				s.refresh(c, u, rec, deep, deep)
				cancel()
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		}
	}
}

func roleText(r string) string {
	if t, ok := Roles[r]; ok {
		return t
	}
	return "tanpa role"
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 160 {
		s = s[:160] + "..."
	}
	return s
}
