package streamers

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"
)

// GameOnly = someone who has a creator role in the game's data store (given in the
// in-game panel, imported by StreamerSync) but no TikTok / Discord data here yet.
type GameOnly struct {
	UserID int64     `json:"userId"`
	Name   string    `json:"name"`
	Role   string    `json:"role"`
	Source string    `json:"source,omitempty"`
	At     time.Time `json:"at,omitempty"`
}

type gameCache struct {
	mu   sync.Mutex
	at   time.Time
	u    string
	list []GameOnly
}

var gc gameCache

// GameOnly lists creator roles in the game's data store that aren't registered here.
// The data store scan is cached for 5 minutes (it costs Open Cloud budget).
func (s *Service) GameOnly(ctx context.Context, u string, fresh bool) ([]GameOnly, error) {
	gc.mu.Lock()
	defer gc.mu.Unlock()
	if fresh || gc.u != u || time.Since(gc.at) > 5*time.Minute {
		var all []GameOnly
		token := ""
		for page := 0; page < 20; page++ {
			res, err := s.oc.ListEntries(ctx, u, s.cfg.StreamerStore, "global", "", token, 100)
			if err != nil {
				return nil, err
			}
			for _, e := range res.Entries {
				id, err := strconv.ParseInt(e.Key, 10, 64)
				if err != nil || id <= 0 {
					continue // "_import" marker
				}
				all = append(all, GameOnly{UserID: id})
			}
			if res.NextPageToken == "" {
				break
			}
			token = res.NextPageToken
		}
		// values: only for keys not registered here (registered ones are read on recheck)
		out := []GameOnly{}
		for _, g := range all {
			if _, ok := s.Store.Get(u, g.UserID); ok {
				continue
			}
			e, err := s.oc.GetEntry(ctx, u, s.cfg.StreamerStore, "global", strconv.FormatInt(g.UserID, 10), "")
			if err != nil {
				continue
			}
			var rec gameRecord
			if json.Unmarshal(e.Value, &rec) != nil || rec.Role == "" {
				continue
			}
			g.Name, g.Role, g.Source = rec.Name, rec.Role, rec.Source
			if rec.At > 0 {
				g.At = time.Unix(rec.At, 0).UTC()
			}
			out = append(out, g)
		}
		gc.u, gc.at, gc.list = u, time.Now(), out
	}
	// drop the ones registered since the scan
	out := make([]GameOnly, 0, len(gc.list))
	for _, g := range gc.list {
		if _, ok := s.Store.Get(u, g.UserID); !ok {
			out = append(out, g)
		}
	}
	return out, nil
}

// gameRole reads the role the game currently has for a user ("" = none / unknown).
func (s *Service) gameRole(ctx context.Context, u string, id int64) string {
	gs, err := s.readGame(ctx, u, id)
	if err != nil {
		return ""
	}
	return gs.Role
}
