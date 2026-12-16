package streamers

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Request = a self-registration from the Discord claim channel, waiting for an admin.
type Request struct {
	GuildID  string `json:"guildId,omitempty"`
	ID       string `json:"id"`
	Universe string `json:"universe"`
	Status   string `json:"status"` // pending / approved / rejected

	UserID      int64  `json:"userId"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Headshot    string `json:"headshot,omitempty"`
	GroupRole   string `json:"groupRole,omitempty"`
	Summits     int64  `json:"summits"`

	TikTok       string `json:"tiktok"`
	TikTokStatus string `json:"tiktokStatus"`
	TikTokNick   string `json:"tiktokNick,omitempty"`

	DiscordID   string `json:"discordId"`
	DiscordName string `json:"discordName"`
	DiscordNick string `json:"discordNick,omitempty"`
	Avatar      string `json:"avatar,omitempty"`

	CreatedAt time.Time  `json:"createdAt"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	Role      string     `json:"role,omitempty"`   // role given on approval
	Reason    string     `json:"reason,omitempty"` // rejection reason (sent to the player)
	Auto      bool       `json:"auto,omitempty"`   // approved automatically (already a streamer in the game)
}

const (
	ReqPending  = "pending"
	ReqApproved = "approved"
	ReqRejected = "rejected"
)

var ErrDuplicate = errors.New("duplicate")

type RequestStore struct {
	mu   sync.Mutex
	path string
	list []*Request
}

func OpenRequests(dataDir string) (*RequestStore, error) {
	s := &RequestStore{path: filepath.Join(dataDir, "streamer_requests.json")}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.list); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *RequestStore) saveLocked() error {
	// keep every pending one + the newest 300 decided ones
	sort.Slice(s.list, func(i, j int) bool { return s.list[i].CreatedAt.After(s.list[j].CreatedAt) })
	kept, decided := s.list[:0], 0
	for _, r := range s.list {
		if r.Status != ReqPending {
			decided++
			if decided > 300 {
				continue
			}
		}
		kept = append(kept, r)
	}
	s.list = kept
	b, err := json.MarshalIndent(s.list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newReqID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

// Add stores a new pending request. A pending one for the same Discord user or
// Roblox account is replaced (the player re-submitted with new data).
func (s *RequestStore) Add(r Request) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.list[:0]
	for _, o := range s.list {
		if o.Universe == r.Universe && o.Status == ReqPending && (o.DiscordID == r.DiscordID || o.UserID == r.UserID) {
			continue
		}
		kept = append(kept, o)
	}
	s.list = kept
	r.ID, r.Status, r.CreatedAt = newReqID(), ReqPending, time.Now().UTC()
	c := r
	s.list = append(s.list, &c)
	return r, s.saveLocked()
}

func (s *RequestStore) List(u string) []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Request{}
	for _, r := range s.list {
		if r.Universe == u {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Status == ReqPending) != (out[j].Status == ReqPending) {
			return out[i].Status == ReqPending
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func (s *RequestStore) Get(u, id string) (Request, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.list {
		if r.Universe == u && r.ID == id {
			return *r, true
		}
	}
	return Request{}, false
}

// Decide marks a pending request approved / rejected (fails when already decided).
func (s *RequestStore) Decide(u, id, status, role, reason string) (Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.list {
		if r.Universe == u && r.ID == id {
			if r.Status != ReqPending {
				return *r, errors.New("permintaan ini sudah diproses")
			}
			now := time.Now().UTC()
			r.Status, r.Role, r.Reason, r.DecidedAt = status, role, reason, &now
			return *r, s.saveLocked()
		}
	}
	return Request{}, errors.New("permintaan tidak ditemukan")
}

// MarkAuto flags a request as approved automatically.
func (s *RequestStore) MarkAuto(u, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.list {
		if r.Universe == u && r.ID == id {
			r.Auto = true
			s.saveLocked()
			return
		}
	}
}

// PendingFor reports a pending request of this Discord user (to stop double submits).
func (s *RequestStore) PendingFor(u, discordID string) (Request, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.list {
		if r.Universe == u && r.Status == ReqPending && r.DiscordID == discordID {
			return *r, true
		}
	}
	return Request{}, false
}

func (s *RequestStore) PendingCount(u string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.list {
		if r.Universe == u && r.Status == ReqPending {
			n++
		}
	}
	return n
}
