package streamers

import (
	"context"
	"errors"
	"time"

	"hihu-dashboard/internal/robloxweb"
)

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
	if err := s.SyncMembership(ctx, u, rec.UserID); err != nil {
		s.logger.Printf("streamer membership %d: %v", rec.UserID, err)
	}
	unlock, err := s.lock(u, rec.UserID)
	if err != nil {
		return
	}
	defer unlock()
	rec, ok := s.Store.Get(u, rec.UserID)
	if !ok {
		return
	}
	now := time.Now().UTC()
	var gr *robloxweb.GroupRole
	gErr := ""
	if g, err := s.web.GroupRoleOf(ctx, rec.UserID, s.cfg.StreamerGroupID); err == nil {
		gr = g
	} else {
		gErr = shortErr(err)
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
			if !r.Discord.ReclaimRequired && gs.Role != r.Role && gs.Source == "Panel" {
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
