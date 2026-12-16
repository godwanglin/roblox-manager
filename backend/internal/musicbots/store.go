// Package musicbots keeps the Eclipse Music settings and the Discord bot accounts that will
// play music. Tokens are write-only: they are stored under DATA_DIR with mode 0600 and never
// leave the backend. A bot with source "warden" reuses DISCORD_BOT_TOKEN without copying it.
package musicbots

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	SourceWarden = "warden"
	SourceToken  = "token"
	MaxBots      = 10
)

var (
	ErrStale     = errors.New("Pengaturan sudah berubah. Muat ulang halaman lalu coba lagi.")
	ErrDuplicate = errors.New("Bot ini sudah terdaftar.")
	ErrFull      = errors.New("Jumlah bot musik sudah maksimal.")
	ErrNotFound  = errors.New("Bot tidak ditemukan.")
)

type Settings struct {
	Prefix      string `json:"prefix"`
	Volume      int    `json:"volume"`
	IdleMinutes int    `json:"idleMinutes"`
}

func Defaults() Settings { return Settings{Prefix: "!", Volume: 70, IdleMinutes: 3} }

// Validate trims and checks settings, returning an Indonesian message on failure.
func (s *Settings) Validate() string {
	s.Prefix = strings.TrimSpace(s.Prefix)
	switch {
	case s.Prefix == "" || len([]rune(s.Prefix)) > 5 || strings.ContainsAny(s.Prefix, " \t\n@#`"):
		return "Prefix 1 sampai 5 karakter, tanpa spasi, @, # atau backtick."
	case s.Volume < 1 || s.Volume > 100:
		return "Volume awal harus 1 sampai 100."
	case s.IdleMinutes < 1 || s.IdleMinutes > 60:
		return "Keluar otomatis harus 1 sampai 60 menit."
	}
	return ""
}

// Bot is the public view of one bot slot.
type Bot struct {
	ID      string    `json:"id"`
	Source  string    `json:"source"`
	UserID  string    `json:"userId"`
	Name    string    `json:"name"`
	Avatar  string    `json:"avatar,omitempty"`
	Enabled bool      `json:"enabled"`
	AddedAt time.Time `json:"addedAt"`
}

type record struct {
	Bot
	Token string `json:"token,omitempty"`
}

type file struct {
	Revision int                 `json:"revision"`
	Settings Settings            `json:"settings"` // default for servers without their own settings
	Guilds   map[string]Settings `json:"guilds,omitempty"`
	Bots     []record            `json:"bots"`
}

// View is what the API returns. It holds no tokens.
type View struct {
	Revision int      `json:"revision"`
	Settings Settings `json:"settings"`
	Bots     []Bot    `json:"bots"`
}

type Store struct {
	mu   sync.Mutex
	path string
	data file
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "music_bots.json"), data: file{Settings: Defaults()}}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, err
	}
	return s, nil
}

// View returns the bots and the settings of guild.
func (s *Store) View(guild string) View {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view(guild)
}

func (s *Store) view(guild string) View {
	set, ok := s.data.Guilds[guild]
	if !ok {
		set = s.data.Settings
	}
	v := View{Revision: s.data.Revision, Settings: set, Bots: make([]Bot, len(s.data.Bots))}
	for i, b := range s.data.Bots {
		v.Bots[i] = b.Bot
	}
	return v
}

// Token returns the stored token of a slot. Warden slots resolve to wardenToken.
func (s *Store) Token(id, wardenToken string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.data.Bots {
		if b.ID == id {
			if b.Source == SourceWarden {
				return wardenToken
			}
			return b.Token
		}
	}
	return ""
}

// change runs fn on a copy and saves it only when revision matches and fn succeeds.
func (s *Store) change(revision int, guild string, fn func(*file) error) (before, after View, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before = s.view(guild)
	if revision != s.data.Revision {
		return before, before, ErrStale
	}
	next := s.data
	next.Bots = append([]record(nil), s.data.Bots...)
	if err := fn(&next); err != nil {
		return before, before, err
	}
	next.Revision++
	if err := write(s.path, next); err != nil {
		return before, before, err
	}
	s.data = next
	return before, s.view(guild), nil
}

func (s *Store) SaveSettings(revision int, guild string, set Settings) (View, View, error) {
	return s.change(revision, guild, func(f *file) error {
		guilds := make(map[string]Settings, len(f.Guilds)+1)
		for k, v := range f.Guilds {
			guilds[k] = v
		}
		guilds[guild] = set
		f.Guilds = guilds
		return nil
	})
}

// Add saves a checked bot. token is empty for the warden source.
func (s *Store) Add(revision int, b Bot, token string) (View, View, error) {
	return s.change(revision, "", func(f *file) error {
		if len(f.Bots) >= MaxBots {
			return ErrFull
		}
		for _, old := range f.Bots {
			if old.UserID == b.UserID || (b.Source == SourceWarden && old.Source == SourceWarden) {
				return ErrDuplicate
			}
		}
		var id [6]byte
		if _, err := rand.Read(id[:]); err != nil {
			return err
		}
		b.ID, b.Enabled, b.AddedAt = hex.EncodeToString(id[:]), true, time.Now().UTC()
		f.Bots = append(f.Bots, record{Bot: b, Token: token})
		return nil
	})
}

func (s *Store) SetEnabled(revision int, id string, enabled bool) (View, View, error) {
	return s.change(revision, "", func(f *file) error {
		for i := range f.Bots {
			if f.Bots[i].ID == id {
				f.Bots[i].Enabled = enabled
				return nil
			}
		}
		return ErrNotFound
	})
}

func (s *Store) Remove(revision int, id string) (View, View, error) {
	return s.change(revision, "", func(f *file) error {
		for i := range f.Bots {
			if f.Bots[i].ID == id {
				f.Bots = append(f.Bots[:i], f.Bots[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
}

func write(path string, f file) error {
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Chmod(path, 0o600)
}
