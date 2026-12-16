// Package api is the dashboard's HTTP API (JSON). Every /api route except
// /api/health needs "Authorization: Bearer <DASHBOARD_TOKEN>". Routes that change
// live data also need the header "X-Confirm: yes" so a stray click or script can't
// edit, delete, ban, restore or restart by accident.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/backup"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/images"
	"hihu-dashboard/internal/music"
	"hihu-dashboard/internal/musicbots"
	"hihu-dashboard/internal/opencloud"
	"hihu-dashboard/internal/robloxweb"
	"hihu-dashboard/internal/streamers"
	"hihu-dashboard/internal/warden"
)

type Server struct {
	cfg    *config.Config
	oc     *opencloud.Client
	web    *robloxweb.Client
	bk     *backup.Manager
	audit  *audit.Log
	logger *log.Logger

	uniMu    sync.Mutex
	uniCache []Universe
	uniAt    time.Time
	keyInfo  *opencloud.KeyInfo
	keyAt    time.Time
	cache    *readCache

	streamers     *streamers.Service
	warden        *warden.Bot
	discordWrite  sync.Mutex
	musicBotsOnce sync.Once
	musicBots     *musicbots.Store
	musicBotsErr  error
	music         *music.Manager
	images        *images.Manager
}

// SetMusic turns on the Upload Music routes. Without it they answer 503.
func (s *Server) SetMusic(m *music.Manager) { s.music = m }

// SetImages turns on the picture upload routes. Without it they answer 503.
func (s *Server) SetImages(m *images.Manager) { s.images = m }

type Universe struct {
	ID          string          `json:"id"`
	DisplayName string          `json:"displayName,omitempty"`
	Info        json.RawMessage `json:"info,omitempty"`
	Error       string          `json:"error,omitempty"`
}

func New(cfg *config.Config, oc *opencloud.Client, web *robloxweb.Client, bk *backup.Manager, al *audit.Log, logger *log.Logger) *Server {
	return &Server{cfg: cfg, oc: oc, web: web, bk: bk, audit: al, logger: logger, cache: newReadCache()}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now().UTC()})
	})

	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, s.auth(s.cached(fn))) }

	// key + universes
	h("GET /api/key", s.getKey)
	h("GET /api/universes", s.listUniverses)
	h("GET /api/universes/{u}", s.getUniverse)
	h("POST /api/universes/{u}/message", s.publishMessage)
	h("POST /api/universes/{u}/restart", s.restartServers)
	h("POST /api/universes/{u}/announce", s.announce)

	// live servers (game ServerBrowser via MessagingService + memory store)
	h("GET /api/universes/{u}/servers", s.listServers)
	h("POST /api/universes/{u}/servers/command", s.serverCommand)

	// standard data stores (entry key + scope travel as query params: keys may contain any character)
	h("GET /api/universes/{u}/datastores", s.listDataStores)
	h("POST /api/universes/{u}/datastores/snapshot", s.snapshot)
	h("GET /api/universes/{u}/datastores/{ds}/entries", s.listEntries)
	h("GET /api/universes/{u}/datastores/{ds}/entry", s.getEntry)
	h("PUT /api/universes/{u}/datastores/{ds}/entry", s.putEntry)
	h("DELETE /api/universes/{u}/datastores/{ds}/entry", s.deleteEntry)
	h("GET /api/universes/{u}/datastores/{ds}/revisions", s.listRevisions)

	// ordered data stores (names can't be listed by Roblox; the caller passes them)
	h("GET /api/universes/{u}/ordered/{ods}/entries", s.listOrdered)
	h("GET /api/universes/{u}/ordered/{ods}/entry", s.getOrdered)
	h("PUT /api/universes/{u}/ordered/{ods}/entry", s.putOrdered)
	h("DELETE /api/universes/{u}/ordered/{ods}/entry", s.deleteOrdered)

	// bans
	h("GET /api/universes/{u}/bans", s.listBans)
	h("GET /api/universes/{u}/bans/logs", s.banLogs)
	h("GET /api/universes/{u}/bans/{user}", s.getBan)
	h("PUT /api/universes/{u}/bans/{user}", s.setBan)

	// users
	h("GET /api/users/lookup", s.lookupUser)
	h("GET /api/users/batch", s.batchUsers)

	// backups
	h("GET /api/backups", s.listSnapshots)
	h("POST /api/backups", s.startBackup)
	h("GET /api/backups/jobs", s.listJobs)
	h("GET /api/backups/jobs/{id}", s.getJob)
	h("POST /api/backups/jobs/{id}/cancel", s.cancelJob)
	h("GET /api/backups/{u}/{snap}", s.getManifest)
	h("GET /api/backups/{u}/{snap}/archive", s.downloadSnapshot)
	h("GET /api/backups/{u}/{snap}/file", s.downloadStoreFile)
	h("GET /api/backups/{u}/{snap}/entries", s.snapshotEntries)
	h("GET /api/backups/{u}/{snap}/entry", s.snapshotEntry)
	h("POST /api/backups/{u}/{snap}/restore", s.restoreEntry)

	s.registerMusicBots(mux)
	h("GET /api/discord/guilds", s.discordGuilds)
	h("GET /api/discord/apps", s.discordApps)
	h("PUT /api/discord/access-gate", s.accessGate)
	h("PUT /api/discord/admin-call", s.adminCall)
	h("GET /api/discord/tickets", s.tickets)
	h("POST /api/discord/tickets/{id}", s.tickets)
	h("GET /api/discord/role-cards", s.roleCards)
	h("POST /api/discord/member-roles", s.createMemberRole)
	h("PUT /api/discord/role-cards", s.roleCards)
	h("PUT /api/discord/apps/{app}", s.discordApps)
	h("POST /api/discord/apps/{app}/test", s.testGreeting)
	h("GET /api/discord/channels", s.discordChannels)
	h("POST /api/discord/channels", s.discordChannels)
	h("PUT /api/discord/channels/{id}", s.changeDiscordChannel)
	h("DELETE /api/discord/channels/{id}", s.changeDiscordChannel)

	// streamer registry (role in the game's data store + local TikTok / Discord metadata)
	h("GET /api/streamers/config", s.streamerConfig)
	h("POST /api/streamers/bot/setup", s.streamerBotSetup)
	h("GET /api/streamers/settings", s.getStreamerSettings)
	h("PUT /api/streamers/settings", s.putStreamerSettings)
	h("GET /api/universes/{u}/streamers", s.listStreamers)
	h("POST /api/universes/{u}/streamers/check", s.checkStreamer)
	h("POST /api/universes/{u}/streamers", s.registerStreamer)
	h("PUT /api/universes/{u}/streamers/{user}/role", s.setStreamerRole)
	h("POST /api/universes/{u}/streamers/{user}/recheck", s.recheckStreamer)
	h("DELETE /api/universes/{u}/streamers/{user}", s.removeStreamer)
	h("GET /api/universes/{u}/streamer-requests", s.listStreamerRequests)
	h("GET /api/universes/{u}/streamers-game", s.listGameOnlyStreamers)
	h("POST /api/universes/{u}/streamer-requests/{id}/approve", s.approveStreamerRequest)
	h("POST /api/universes/{u}/streamer-requests/{id}/reject", s.rejectStreamerRequest)

	// upload music: process links locally first, upload only the tracks the user picks
	h("GET /api/music/config", s.musicConfig)
	h("GET /api/music/tracks", s.musicTracks)
	h("GET /api/music/luau", s.musicLuau)
	h("POST /api/music/process", s.musicProcess)
	h("GET /api/music/jobs/{id}", s.musicJob)
	h("POST /api/music/jobs/{id}/cancel", s.musicCancelJob)
	h("POST /api/music/upload", s.musicUpload)
	h("POST /api/music/tracks/{id}/refresh", s.musicRefreshTrack)
	h("DELETE /api/music/tracks/{id}", s.musicDeleteTrack)
	h("GET /api/music/preview/{id}", s.musicPreview)

	// picture upload: Image / Decal assets of the community group
	h("GET /api/images/config", s.imagesConfig)
	h("GET /api/images", s.imagesList)
	h("POST /api/images/upload", s.imagesUpload)
	h("GET /api/images/jobs/{id}", s.imagesJob)
	h("POST /api/images/jobs/{id}/cancel", s.imagesCancelJob)
	h("POST /api/images/{id}/reupload", s.imagesReupload)
	h("POST /api/images/{id}/refresh", s.imagesRefresh)
	h("DELETE /api/images/{id}", s.imagesDelete)
	h("GET /api/images/preview/{id}", s.imagesPreview)

	// audit
	h("GET /api/audit", s.listAudit)

	// everything else: unknown /api routes stay JSON 404; other GETs serve the built frontend
	// (frontend/dist) on the same origin, so one process runs the whole dashboard (no Vite needed)
	web := spaHandler(s.cfg.WebDir)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || web == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			writeErr(w, http.StatusNotFound, "no such route")
			return
		}
		web.ServeHTTP(w, r)
	})

	// The picture upload is multipart and carries real files (up to 20 MB each), so it
	// caps its own body size instead of the 5 MB limit that protects the JSON routes.
	limited := http.MaxBytesHandler(mux, 5<<20)
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/images/upload" {
			mux.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	})
	return s.logRequests(s.cors(root))
}

// ---------------------------------------------------------------- middleware

func (s *Server) auth(next http.Handler) http.Handler {
	want := []byte("Bearer " + s.cfg.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			writeErr(w, http.StatusUnauthorized, "missing or wrong dashboard token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(s.cfg.Origins, origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Confirm, X-Refresh")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if r.URL.Path != "/api/health" && !strings.HasPrefix(r.URL.Path, "/api/backups/jobs") {
			s.logger.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.code, time.Since(start).Round(time.Millisecond))
		}
	})
}

func confirmed(w http.ResponseWriter, r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("X-Confirm"), "yes") {
		return true
	}
	writeErr(w, http.StatusPreconditionRequired, "this action changes live data: resend with header X-Confirm: yes")
	return false
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if raw, ok := v.(json.RawMessage); ok {
		if raw == nil {
			raw = json.RawMessage("{}")
		}
		w.Write(raw)
		return
	}
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

// fail maps Open Cloud errors to the same HTTP status so the UI can tell
// "not found" / "no permission" / "throttled" apart.
func fail(w http.ResponseWriter, err error) {
	var ae *opencloud.APIError
	if errors.As(err, &ae) {
		code := ae.Status
		if code < 400 || code > 599 {
			code = http.StatusBadGateway
		}
		writeJSON(w, code, map[string]any{"error": ae.Error(), "roblox": json.RawMessage(safeJSON(ae.Body))})
		return
	}
	if errors.Is(err, context.Canceled) {
		writeErr(w, 499, "canceled")
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

func safeJSON(s string) string {
	if json.Valid([]byte(s)) {
		return s
	}
	b, _ := json.Marshal(s)
	return string(b)
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func q(r *http.Request, k string) string { return r.URL.Query().Get(k) }

func qInt(r *http.Request, k string, def int) int {
	var n int
	if _, err := fmt.Sscanf(q(r, k), "%d", &n); err != nil {
		return def
	}
	return n
}

func remote(r *http.Request) string { return r.RemoteAddr }

func digitsOnly(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// universe path value, validated (numeric only)
func uni(w http.ResponseWriter, r *http.Request) (string, bool) {
	u := r.PathValue("u")
	if !digitsOnly(u) {
		writeErr(w, http.StatusBadRequest, "invalid universe id")
		return "", false
	}
	return u, true
}

// spaHandler serves the built React app. Paths that are not a file get index.html,
// because the app uses path-based routes (/universe/<slug>/<page>).
func spaHandler(dir string) http.Handler {
	if dir == "" {
		return nil
	}
	index := filepath.Join(dir, "index.html")
	if _, err := os.Stat(index); err != nil {
		return nil
	}
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean("/" + r.URL.Path)
		if clean != "/" {
			if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(clean))); err == nil && !st.IsDir() {
				if strings.HasPrefix(clean, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // hashed file names
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	})
}
