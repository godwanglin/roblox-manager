// Package config loads dashboard settings from the environment and a .env file.
//
// The .env file is searched in the working directory and up to two parent
// directories, so running from CustomDashboard/backend picks up CustomDashboard/.env.
// Real environment variables always win over values from the file.
package config

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	APIKey  string // ROBLOX_OPEN_CLOUD_API_KEY (never logged, never sent to the browser)
	Token   string // DASHBOARD_TOKEN: bearer token the frontend must send
	Listen  string // LISTEN_ADDR, default 127.0.0.1:8787 (local only)
	Origins []string
	DataDir string // DATA_DIR: backups + audit log
	WebDir  string // WEB_DIR: built frontend (frontend/dist) served at /, empty or missing = API only

	Universes []string // DASHBOARD_UNIVERSES: extra universe IDs (added to the ones found on the key)

	BackupInterval  time.Duration // BACKUP_INTERVAL, e.g. "6h"; 0 = only manual backups
	BackupKeep      int           // BACKUP_KEEP: snapshots kept per universe
	BackupUniverses []string      // BACKUP_UNIVERSES: which universes the scheduler backs up (default: all)
	BackupOrdered   []OrderedSpec // BACKUP_ORDERED: "universe:store:scope,..." ordered stores to include
	BackupWorkers   int

	// Open Cloud data store requests share the budget with live game servers,
	// so the dashboard throttles itself per universe (requests per minute).
	ReadPerMin   int
	ListPerMin   int
	WritePerMin  int
	RemovePerMin int

	// streamer registry (Streamers page): role record in a Roblox data store + local metadata
	StreamerStore    string        // STREAMER_STORE: data store read by the game's StreamerSync
	StreamerTopic    string        // STREAMER_TOPIC: MessagingService topic, makes live servers apply at once
	StreamerGroupID  int64         // STREAMER_GROUP_ID: Roblox community the streamer must have joined
	SummitStore      string        // SUMMIT_STORE: ordered data store of the summit board (key = UserId)
	PanelSecret      string        // STREAMER_PANEL_SECRET: separate backend credential
	StreamerGuild    string        // STREAMER_ACCESS_GUILD: revoke game access on departure
	StreamerUniverse string        // STREAMER_UNIVERSE: game the Discord bot registers streamers for (Mount HIHU)
	DiscordCategory  string        // DISCORD_CATEGORY: category the bot keeps its channels in
	DiscordClaim     string        // DISCORD_CLAIM_CHANNEL: self-registration channel
	DiscordLive      string        // DISCORD_LIVE_CHANNEL: "is live on TikTok" announcements (@everyone)
	LiveInterval     time.Duration // LIVE_CHECK_INTERVAL: how often TikTok LIVE is checked
	DiscordToken     string        // DISCORD_BOT_TOKEN (never logged, never sent to the browser)
	TrackInterval    time.Duration // STREAMER_TRACK_INTERVAL: how often Discord + community membership are re-checked

	// Upload Music: links -> yt-dlp -> ffmpeg -> Roblox audio asset of the community group
	MusicDir     string // MUSIC_DIR: downloaded + converted files (default data/music)
	MusicGroupID string // MUSIC_GROUP_ID: group that owns the assets; "" = read it from the API key
	MusicImageID string // MUSIC_IMAGE_ID: ImageId written into the generated Luau (default: Eclipse logo)
	ImagesDir    string // IMAGES_DIR: uploaded pictures (default data/images)
	YtDlpPath    string // YTDLP_PATH: yt-dlp executable (default: from PATH)
	FFmpegPath   string // FFMPEG_PATH
	FFprobePath  string // FFPROBE_PATH

	EnvPath string
}

type OrderedSpec struct {
	Universe, Store, Scope string
}

// defaultMusicImageID is the Eclipse Ascenders logo uploaded to the group as an Image
// asset. It is written into every generated Luau entry as ImageId; override with
// MUSIC_IMAGE_ID in .env.
const defaultMusicImageID = "95360008912681"

func Load() (*Config, error) {
	envPath := findEnv()
	file := map[string]string{}
	if envPath != "" {
		var err error
		if file, err = parseEnv(envPath); err != nil {
			return nil, fmt.Errorf("read %s: %w", envPath, err)
		}
	}
	get := func(k, def string) string {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			return v
		}
		if v, ok := file[k]; ok && v != "" {
			return v
		}
		return def
	}

	c := &Config{
		APIKey:           get("ROBLOX_OPEN_CLOUD_API_KEY", get("ROBLOX_API_KEY", "")),
		Token:            get("DASHBOARD_TOKEN", ""),
		Listen:           get("LISTEN_ADDR", "127.0.0.1:8787"),
		Origins:          list(get("CORS_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173")),
		Universes:        list(get("DASHBOARD_UNIVERSES", "")),
		BackupUniverses:  list(get("BACKUP_UNIVERSES", "")),
		BackupKeep:       atoi(get("BACKUP_KEEP", "14"), 14),
		BackupWorkers:    atoi(get("BACKUP_WORKERS", "3"), 3),
		ReadPerMin:       atoi(get("RATE_READ_PER_MIN", "120"), 120),
		ListPerMin:       atoi(get("RATE_LIST_PER_MIN", "60"), 60),
		WritePerMin:      atoi(get("RATE_WRITE_PER_MIN", "60"), 60),
		RemovePerMin:     atoi(get("RATE_REMOVE_PER_MIN", "60"), 60),
		StreamerStore:    get("STREAMER_STORE", "HIHUStreamers_v1"),
		StreamerTopic:    get("STREAMER_TOPIC", "HIHUStreamerSync"),
		StreamerGroupID:  int64(atoi(get("STREAMER_GROUP_ID", "857517367"), 857517367)),
		PanelSecret:      get("STREAMER_PANEL_SECRET", ""),
		StreamerGuild:    get("STREAMER_ACCESS_GUILD", "1477664322237759500"),
		StreamerUniverse: get("STREAMER_UNIVERSE", "10778510408"),
		SummitStore:      get("SUMMIT_STORE", "SkyfallSummits_v1"),
		DiscordCategory:  get("DISCORD_CATEGORY", "Stream"),
		DiscordClaim:     get("DISCORD_CLAIM_CHANNEL", "claim-feature-streamer"),
		DiscordLive:      get("DISCORD_LIVE_CHANNEL", "streamer-live"),
		LiveInterval:     90 * time.Second,
		DiscordToken:     get("DISCORD_BOT_TOKEN", ""),
		TrackInterval:    10 * time.Minute,
		MusicDir:         get("MUSIC_DIR", ""),
		MusicGroupID:     get("MUSIC_GROUP_ID", ""),
		MusicImageID:     get("MUSIC_IMAGE_ID", defaultMusicImageID),
		ImagesDir:        get("IMAGES_DIR", ""),
		YtDlpPath:        get("YTDLP_PATH", ""),
		FFmpegPath:       get("FFMPEG_PATH", ""),
		FFprobePath:      get("FFPROBE_PATH", ""),
		EnvPath:          envPath,
	}
	if s := get("LIVE_CHECK_INTERVAL", ""); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < 30*time.Second {
			return nil, fmt.Errorf("LIVE_CHECK_INTERVAL %q: want a Go duration of at least 30s", s)
		}
		c.LiveInterval = d
	}
	if s := get("STREAMER_TRACK_INTERVAL", ""); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < time.Minute {
			return nil, fmt.Errorf("STREAMER_TRACK_INTERVAL %q: want a Go duration of at least 1m", s)
		}
		c.TrackInterval = d
	}
	if c.APIKey == "" {
		return nil, errors.New("ROBLOX_OPEN_CLOUD_API_KEY is not set (put it in CustomDashboard/.env)")
	}

	dataDir := get("DATA_DIR", "")
	if dataDir == "" {
		base := "."
		if envPath != "" {
			base = filepath.Dir(envPath)
		}
		dataDir = filepath.Join(base, "data")
	}
	c.DataDir = dataDir

	webDir := get("WEB_DIR", "")
	if webDir == "" {
		base := "."
		if envPath != "" {
			base = filepath.Dir(envPath)
		}
		webDir = filepath.Join(base, "frontend", "dist")
	}
	c.WebDir = webDir

	if s := get("BACKUP_INTERVAL", ""); s != "" && s != "0" {
		d, err := time.ParseDuration(s)
		if err != nil {
			return nil, fmt.Errorf("BACKUP_INTERVAL %q: %w", s, err)
		}
		if d < 10*time.Minute {
			return nil, errors.New("BACKUP_INTERVAL must be at least 10m")
		}
		c.BackupInterval = d
	}
	for _, item := range list(get("BACKUP_ORDERED", "")) {
		p := strings.Split(item, ":")
		if len(p) < 2 {
			return nil, fmt.Errorf("BACKUP_ORDERED item %q: want universe:store[:scope]", item)
		}
		spec := OrderedSpec{Universe: p[0], Store: p[1], Scope: "global"}
		if len(p) > 2 && p[2] != "" {
			spec.Scope = p[2]
		}
		c.BackupOrdered = append(c.BackupOrdered, spec)
	}

	if c.Token == "" {
		tok, err := newToken()
		if err != nil {
			return nil, err
		}
		c.Token = tok
		if envPath != "" {
			if err := appendEnv(envPath, "DASHBOARD_TOKEN", tok); err != nil {
				return nil, fmt.Errorf("save DASHBOARD_TOKEN: %w", err)
			}
		}
	}
	return c, nil
}

func findEnv() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, ".env")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func parseEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		out[k] = v
	}
	return out, sc.Err()
}

func appendEnv(path, key, value string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	prefix := ""
	if len(b) > 0 && b[len(b)-1] != '\n' {
		prefix = "\n"
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s%s=\"%s\"\n", prefix, key, value)
	return err
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func list(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func atoi(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return def
	}
	return n
}
