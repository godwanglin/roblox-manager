package streamers

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"hihu-dashboard/internal/opencloud"
)

const AutoSummitFloor = 100

// Settings the admin changes on the Streamer page (live, no restart).
type Settings struct {
	MinSummits int       `json:"minSummits"` // Discord automatic approval threshold
	UpdatedAt  time.Time `json:"updatedAt,omitempty"`
}

type SettingsStore struct {
	mu   sync.Mutex
	path string
	v    Settings
}

func OpenSettings(dataDir string) (*SettingsStore, error) {
	s := &SettingsStore{path: filepath.Join(dataDir, "streamer_settings.json")}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.v); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	s.v.MinSummits = max(AutoSummitFloor, s.v.MinSummits)
	return s, nil
}

func (s *SettingsStore) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.v
}

func (s *SettingsStore) Set(v Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return s.v, err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return s.v, err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return s.v, err
	}
	s.v = v
	return v, nil
}

// SummitCheck = the player's summit count from the game's summit leaderboard.
type SummitCheck struct {
	OK    bool   `json:"ok"`
	Count int64  `json:"count"`
	Min   int    `json:"min"`
	Error string `json:"error,omitempty"`
}

// Summits reads the summit count from the ordered data store the game's summit board
// uses (key = UserId). No entry = 0 summits.
func (s *Service) Summits(ctx context.Context, u string, id int64) (int64, error) {
	e, err := s.oc.GetOrdered(ctx, u, s.cfg.SummitStore, "global", strconv.FormatInt(id, 10))
	if opencloud.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	raw := strings.Trim(string(e.Value), `"`)
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, err
	}
	return int64(n), nil
}

func (s *Service) checkSummit(ctx context.Context, u string, id int64) SummitCheck {
	min := s.Settings.Get().MinSummits
	n, err := s.Summits(ctx, u, id)
	if err != nil {
		return SummitCheck{Min: min, Error: "Gagal membaca summit: " + shortErr(err)}
	}
	return SummitCheck{OK: int64(min) <= n, Count: n, Min: min}
}
