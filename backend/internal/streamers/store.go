// Package streamers keeps the streamer registry: the in-game role lives in a Roblox
// data store (read by the game's StreamerSync), everything else (TikTok, Discord,
// community check, history) lives here in data/streamers.json.
package streamers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Roles the game knows (AdminConfig.StaticTitles[].Rank). "" = no creator role.
var Roles = map[string]string{
	"Streamers":       "STREAMER",
	"ContentCreators": "CONTENT CREATOR",
}

type Record struct {
	UserID      int64  `json:"userId"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Headshot    string `json:"headshot,omitempty"`
	Role        string `json:"role"` // "" = revoked

	Group   GroupState   `json:"group"`
	TikTok  TikTokState  `json:"tiktok"`
	Discord DiscordState `json:"discord"`

	Note string `json:"note,omitempty"`

	// what the game's data store said the last time we wrote / read it
	Game GameState `json:"game"`

	// TikTok LIVE as seen by the Discord live watcher
	Live LiveState `json:"live"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	History   []Event   `json:"history,omitempty"`
}

type GroupState struct {
	Member    bool      `json:"member"`
	Role      string    `json:"role,omitempty"`
	Rank      int       `json:"rank,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
	Error     string    `json:"error,omitempty"`
}

type TikTokState struct {
	Username  string    `json:"username"`
	Status    string    `json:"status"`
	Nickname  string    `json:"nickname,omitempty"`
	CheckedAt time.Time `json:"checkedAt"`
}

type DiscordState struct {
	RequestID       string     `json:"requestId,omitempty"`
	ReclaimRequired bool       `json:"reclaimRequired,omitempty"`
	GuildID         string     `json:"guildId,omitempty"`
	ID              string     `json:"id"`
	Username        string     `json:"username"`
	GlobalName      string     `json:"globalName,omitempty"`
	Avatar          string     `json:"avatar,omitempty"`
	InServer        bool       `json:"inServer"`
	JoinedAt        *time.Time `json:"joinedAt,omitempty"` // when they joined the Discord server
	LeftAt          *time.Time `json:"leftAt,omitempty"`   // first check that found them gone
	CheckedAt       time.Time  `json:"checkedAt"`
	Error           string     `json:"error,omitempty"`
}

type GameState struct {
	Role   string    `json:"role"`
	Source string    `json:"source,omitempty"` // Dashboard / Panel
	At     time.Time `json:"at"`
	Live   bool      `json:"live"` // the sync message reached live servers
	Error  string    `json:"error,omitempty"`
}

type Event struct {
	Time time.Time `json:"time"`
	Kind string    `json:"kind"`
	Text string    `json:"text"`
}

const maxHistory = 50

func (r *Record) Log(kind, text string) {
	r.History = append([]Event{{Time: time.Now().UTC(), Kind: kind, Text: text}}, r.History...)
	if len(r.History) > maxHistory {
		r.History = r.History[:maxHistory]
	}
}

// Store = universe -> userId -> record, saved as one JSON file (atomic rename).
type Store struct {
	mu   sync.Mutex
	path string
	data map[string]map[int64]*Record
}

func Open(dataDir string) (*Store, error) {
	s := &Store{path: filepath.Join(dataDir, "streamers.json"), data: map[string]map[int64]*Record{}}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.data); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func clone(r *Record) Record {
	c := *r
	c.Live.Announcements = append([]Announcement(nil), r.Live.Announcements...)
	c.History = append([]Event(nil), r.History...)
	return c
}

func (s *Store) List(u string) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0, len(s.data[u]))
	for _, r := range s.data[u] {
		out = append(out, clone(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (s *Store) Get(u string, id int64) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.data[u][id]
	if !ok {
		return Record{}, false
	}
	return clone(r), true
}

// Update runs fn on the record (a new one when missing) and saves.
func (s *Store) Update(u string, id int64, fn func(r *Record, isNew bool)) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.data[u]
	if m == nil {
		m = map[int64]*Record{}
		s.data[u] = m
	}
	r, ok := m[id]
	if !ok {
		r = &Record{UserID: id, CreatedAt: time.Now().UTC()}
	}
	fn(r, !ok)
	r.UpdatedAt = time.Now().UTC()
	m[id] = r
	return clone(r), s.saveLocked()
}

func (s *Store) Delete(u string, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data[u], id)
	return s.saveLocked()
}

// All returns (universe, userId) pairs, for the tracker.
func (s *Store) All() map[string][]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]int64{}
	for u, m := range s.data {
		for id := range m {
			out[u] = append(out[u], id)
		}
	}
	return out
}
