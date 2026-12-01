package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/opencloud"
)

// Live servers, through the game's own ServerBrowser (ServerStorage.ClimbSystem.Server.ServerBrowser):
//   - Ping: publish {Op:"Ping"} on SkyfallServerCmd; every server then writes itself to the
//     memory store sorted map SkyfallServers_v1 (TTL 30 s) and keeps it fresh for ~25 s.
//   - Shutdown / Restart: publish {Op, Mode: One|All|Outdated, Job, Latest} on the same topic.
//     The game runs its own countdown + banner + soft restart.
//
// Announcements go to Announcer's topic SkyfallAnnounce as a Global message.
// Open Cloud messages are plain strings, so everything is sent as JSON (the game decodes it).
const (
	serverMap     = "SkyfallServers_v1"
	serverTopic   = "SkyfallServerCmd"
	announceTopic = "SkyfallAnnounce"
	pingGap       = 5 * time.Second
	pingWait      = 3 * time.Second
)

var dashboardSender = map[string]any{"Name": "Developer", "DisplayName": "Developer", "Rank": "DEVELOPER"}

var (
	pingMu   sync.Mutex
	lastPing = map[string]time.Time{}
)

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	h := hex.EncodeToString(b)
	return strings.ToUpper(h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:])
}

func (s *Server) publishJSON(ctx context.Context, u, topic string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.oc.PublishMessage(ctx, u, topic, string(b))
}

type liveServer struct {
	Job       string       `json:"job"`
	Count     int          `json:"count"`
	Max       int          `json:"max"`
	Players   []livePlayer `json:"players"`
	StartedAt int64        `json:"startedAt"`
	Version   int          `json:"version"`
	Private   bool         `json:"private"`
	Closing   string       `json:"closing,omitempty"`
	UpdatedAt int64        `json:"updatedAt"`
	Outdated  bool         `json:"outdated"`
}

type livePlayer struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

// raw shape written by ServerBrowser.entry()
type rawServer struct {
	Job     string          `json:"Job"`
	Count   int             `json:"Count"`
	Max     int             `json:"Max"`
	Players [][]any         `json:"Players"`
	Start   int64           `json:"Start"`
	Version int             `json:"Version"`
	Private bool            `json:"Private"`
	Closing json.RawMessage `json:"Closing"`
	At      int64           `json:"At"`
}

func (s *Server) readServers(ctx context.Context, u string) ([]liveServer, int, error) {
	out := []liveServer{}
	token := ""
	for page := 0; page < 3; page++ {
		res, err := s.oc.ListSortedMap(ctx, u, serverMap, token, 100)
		if err != nil {
			return nil, 0, err
		}
		for _, it := range res.Items {
			var raw rawServer
			if json.Unmarshal(it.Value, &raw) != nil || raw.Job == "" {
				continue
			}
			ls := liveServer{Job: raw.Job, Count: raw.Count, Max: raw.Max, StartedAt: raw.Start, Version: raw.Version, Private: raw.Private, UpdatedAt: raw.At, Players: []livePlayer{}}
			var closing string
			if json.Unmarshal(raw.Closing, &closing) == nil {
				ls.Closing = closing
			}
			for _, p := range raw.Players {
				if len(p) < 3 {
					continue
				}
				id, _ := p[0].(float64)
				name, _ := p[1].(string)
				display, _ := p[2].(string)
				ls.Players = append(ls.Players, livePlayer{ID: int64(id), Name: name, DisplayName: display})
			}
			out = append(out, ls)
		}
		if res.NextPageToken == "" {
			break
		}
		token = res.NextPageToken
	}
	latest := 0
	for _, v := range out {
		latest = max(latest, v.Version)
	}
	for i := range out {
		out[i].Outdated = out[i].Version < latest
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Count != out[b].Count {
			return out[a].Count > out[b].Count
		}
		return out[a].StartedAt < out[b].StartedAt
	})
	return out, latest, nil
}

// GET /api/universes/{u}/servers?ping=1
func (s *Server) listServers(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	resp := map[string]any{}
	if q(r, "ping") == "1" {
		pingMu.Lock()
		due := time.Since(lastPing[u]) >= pingGap
		if due {
			lastPing[u] = time.Now()
		}
		pingMu.Unlock()
		if due {
			if err := s.publishJSON(r.Context(), u, serverTopic, map[string]any{"Id": newID(), "Op": "Ping"}); err != nil {
				resp["pingError"] = err.Error()
			} else {
				select {
				case <-time.After(pingWait): // let every server write itself to the map
				case <-r.Context().Done():
					return
				}
			}
		}
	}
	// The public player count needs no scope, so a failed server list still returns 200 with listError.
	servers, latest, err := s.readServers(r.Context(), u)
	if err != nil {
		resp["listError"] = err.Error()
		var ae *opencloud.APIError
		if errors.As(err, &ae) {
			resp["listStatus"] = ae.Status
		}
		servers = []liveServer{}
	}
	resp["servers"] = servers
	resp["latest"] = latest
	resp["now"] = time.Now().Unix()
	if g, err := s.web.Game(r.Context(), u); err == nil {
		resp["playing"] = g.Playing
		resp["rootPlaceId"] = g.RootPlaceID
		if n, err := s.web.PublicServerCount(r.Context(), g.RootPlaceID); err == nil {
			resp["publicServers"] = n // servers Roblox sees, whether or not they answer the ping
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/universes/{u}/servers/command {op: Shutdown|Restart, mode: One|All|Outdated, job}
func (s *Server) serverCommand(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	var body struct{ Op, Mode, Job string }
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Op != "Shutdown" && body.Op != "Restart" {
		writeErr(w, http.StatusBadRequest, "op must be Shutdown or Restart")
		return
	}
	cmd := map[string]any{"Id": newID(), "Op": body.Op, "Mode": body.Mode, "From": dashboardSender}
	switch body.Mode {
	case "One":
		if body.Job == "" {
			writeErr(w, http.StatusBadRequest, "job required for mode One")
			return
		}
		cmd["Job"] = body.Job
	case "All":
	case "Outdated":
		if body.Op != "Restart" {
			writeErr(w, http.StatusBadRequest, "Outdated is only for Restart")
			return
		}
		servers, latest, err := s.readServers(r.Context(), u)
		if err != nil {
			fail(w, err)
			return
		}
		n := 0
		for _, v := range servers {
			if v.Outdated && !v.Private {
				n++
			}
		}
		if n == 0 {
			writeErr(w, http.StatusConflict, "Tidak ada server dengan versi lama. Muat ulang daftar server dulu.")
			return
		}
		cmd["Latest"] = latest
	default:
		writeErr(w, http.StatusBadRequest, "mode must be One, All or Outdated")
		return
	}
	err := s.publishJSON(r.Context(), u, serverTopic, cmd)
	s.audit.Write(audit.Event{Action: "servers.command", Universe: u, Target: strings.TrimSpace(body.Op + " " + body.Mode + " " + body.Job), Detail: cmd, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// POST /api/universes/{u}/announce {text, duration, theme}: Global announcement through the game's Announcer
func (s *Server) announce(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	var body struct {
		Text     string `json:"text"`
		Duration int    `json:"duration"`
		Theme    int    `json:"theme"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	text := strings.TrimSpace(strings.Join(strings.Fields(body.Text), " "))
	if text == "" || utf8.RuneCountInString(text) > 200 {
		writeErr(w, http.StatusBadRequest, "Pesan harus 1 sampai 200 karakter.")
		return
	}
	if body.Duration != 5 && body.Duration != 15 {
		body.Duration = 10
	}
	if body.Theme != 2 {
		body.Theme = 1
	}
	msg := map[string]any{"Id": newID(), "Kind": "Global", "Text": text, "Duration": body.Duration, "Theme": body.Theme, "At": time.Now().Unix(), "From": dashboardSender}
	err := s.publishJSON(r.Context(), u, announceTopic, msg)
	s.audit.Write(audit.Event{Action: "announce.global", Universe: u, Target: announceTopic, Detail: msg, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
