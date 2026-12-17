package streamers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	panelOrigin   = "https://streamer.devnuby.id"
	panelInternal = "http://127.0.0.1:18787"
)

type panelGrant struct {
	Approved bool   `json:"approved,omitempty"`
	Guild    string `json:"guild"`
	Seconds  int    `json:"seconds,omitempty"`
	Discord  string `json:"discord"`
	Roblox   int64  `json:"roblox"`
	Name     string `json:"name"`
	TikTok   string `json:"tiktok"`
	Claim    string `json:"claim"`
}

func (s *Service) panelGrants() []panelGrant {
	u := s.Universe()
	active := map[int64]Record{}
	for _, r := range s.Store.List(u) {
		if r.Discord.ID != "" && r.Discord.GuildID != "" && s.PanelEnabled != nil && s.PanelEnabled(r.Discord.GuildID) && r.Discord.InServer && r.LiveEligible() && Roles[r.Role] != "" {
			active[r.UserID] = r
		}
	}
	grants := []panelGrant{}
	used := map[string]bool{}
	for _, q := range s.Requests.List(u) {
		if q.Status != ReqApproved || used[q.DiscordID] {
			continue
		}
		r, ok := active[q.UserID]
		if !ok || (r.Discord.RequestID != "" && r.Discord.RequestID != q.ID) || q.GuildID != r.Discord.GuildID || r.Discord.ID != q.DiscordID || !strings.EqualFold(r.TikTok.Username, q.TikTok) {
			continue
		}
		if joined := r.Discord.JoinedAt; joined != nil && joined.After(q.CreatedAt) {
			continue
		}
		grants = append(grants, panelGrant{Guild: q.GuildID, Discord: q.DiscordID, Roblox: r.UserID, Name: r.Name, TikTok: r.TikTok.Username, Claim: q.ID, Approved: true})
		used[q.DiscordID] = true
		delete(active, q.UserID)
	}
	// Direct registrations and pre-guild records use the active membership.
	// Never bypass a pending or failed Discord approval.
	for _, r := range active {
		d := r.Discord
		if d.GuildID != s.cfg.StreamerGuild || d.RequestID != "" || used[d.ID] ||
			d.JoinedAt == nil || d.JoinedAt.IsZero() || d.LeftAt != nil || d.Error != "" {
			continue
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d/%d/%d", d.GuildID, d.ID, r.UserID, r.CreatedAt.UnixNano(), d.JoinedAt.UnixNano())))
		grants = append(grants, panelGrant{Guild: d.GuildID, Discord: d.ID, Roblox: r.UserID, Name: r.Name, TikTok: r.TikTok.Username, Claim: hex.EncodeToString(sum[:6])})
		used[d.ID] = true
	}
	return grants
}

var ErrNoPanelGrant = errors.New("belum ada akses panel aktif")
var ErrStandalonePanel = errors.New("gunakan login panel biasa")
var errPanel = errors.New("panel streamer tidak tersedia")

func (s *Service) panelPost(ctx context.Context, action string, body, out any) error {
	if s.QueueOnly || len(s.cfg.PanelSecret) < 32 {
		return errPanel
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return errPanel
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, panelInternal+"/api/warden/"+action, bytes.NewReader(raw))
	if err != nil {
		return errPanel
	}
	req.Header.Set("Authorization", "Bearer "+s.cfg.PanelSecret)
	req.Header.Set("X-Confirm", "yes")
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return errPanel
	}
	defer resp.Body.Close()
	if action == "ticket" && resp.StatusCode == http.StatusConflict {
		return ErrStandalonePanel
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(out) != nil {
		return errPanel
	}
	return nil
}

func (s *Service) NotifyPanelChange() { s.panelChanged() }
func (s *Service) panelChanged() {
	select {
	case s.panelChanges <- struct{}{}:
	default:
	}
}

// A single writer sends the authoritative list. Empty lists revoke only
// Warden-managed sessions. Heartbeats also retry after a process restart.
func (s *Service) WatchPanel(ctx context.Context) {
	if s.QueueOnly || len(s.cfg.PanelSecret) < 32 || s.PanelEnabled == nil {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		var result struct {
			Conflicts int `json:"conflicts"`
		}
		if err := s.panelPost(ctx, "sync", map[string]any{"grants": s.panelGrants()}, &result); err != nil {
			s.logger.Print("streamer panel: sinkronisasi gagal, akan dicoba lagi")
		} else if result.Conflicts > 0 {
			s.logger.Printf("streamer panel: %d akun bentrok, periksa tautan akun", result.Conflicts)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.panelChanges:
		}
	}
}

func (s *Service) PanelLogin(ctx context.Context, guild, user string, seconds int) (string, error) {
	if s.QueueOnly || guild == "" || seconds < 30 || seconds > 300 || len(s.cfg.PanelSecret) < 32 {
		return "", errPanel
	}
	for _, g := range s.panelGrants() {
		if g.Guild != guild || g.Discord != user {
			continue
		}
		g.Seconds = seconds
		var result struct {
			Ticket string `json:"ticket"`
		}
		if err := s.panelPost(ctx, "ticket", g, &result); err != nil {
			return "", err
		}
		if len(result.Ticket) != 64 {
			return "", errPanel
		}
		if _, err := hex.DecodeString(result.Ticket); err != nil {
			return "", errPanel
		}
		return panelOrigin + "/login#ticket=" + result.Ticket, nil
	}
	return "", ErrNoPanelGrant
}
