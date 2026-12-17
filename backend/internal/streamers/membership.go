package streamers

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/discord"
)

const leaveSource = "discord:member-left"

func (r Record) LiveEligible() bool {
	return r.Role != "" && !r.Discord.ReclaimRequired && r.TikTok.Username != ""
}

func (r Record) acceptsReclaim(in Input, member DiscordCheck, automatic bool) bool {
	return r.Role == "" && in.GuildID != "" && in.GuildID == r.Discord.GuildID &&
		member.OK && member.JoinedAt != nil && !member.JoinedAt.IsZero() &&
		!in.claimedAt.Before(*member.JoinedAt) && (!automatic || in.Discord == r.Discord.ID)
}

// SyncMembership is shared by the gateway and the periodic tracker. Read the
// current binding under the same lock as registration, never an event snapshot.
func (s *Service) SyncMembership(ctx context.Context, u string, id int64) error {
	if s.QueueOnly || !s.Bot.Configured() {
		return nil
	}
	unlock, err := s.lock(u, id)
	for errors.Is(err, ErrBusy) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
			unlock, err = s.lock(u, id)
		}
	}
	if err != nil {
		return err
	}
	defer unlock()
	r, ok := s.Store.Get(u, id)
	if !ok || r.Discord.ID == "" {
		return nil
	}
	guild := r.Discord.GuildID
	protected := guild != "" && guild == s.cfg.StreamerGuild && u == s.Universe()
	var member *discord.Member
	if guild == "" {
		member, guild, err = s.findMember(ctx, r.Discord.ID, "")
	} else {
		member, err = s.Bot.GuildMember(ctx, guild, r.Discord.ID)
	}
	if err != nil || member != nil && member.User.ID != r.Discord.ID {
		if err == nil {
			err = errors.New("ID anggota Discord tidak cocok")
		}
		_, saveErr := s.Store.Update(u, id, func(v *Record, _ bool) { v.Discord.Error = shortErr(err) })
		return errors.Join(err, saveErr)
	}
	now := time.Now().UTC()
	// A later join timestamp proves a membership gap even if the gateway was offline.
	rejoined := member != nil && member.JoinedAt != nil && r.Discord.JoinedAt != nil &&
		!r.Discord.JoinedAt.IsZero() && member.JoinedAt.After(*r.Discord.JoinedAt)
	left := protected && r.Role != "" && (member == nil || rejoined)
	updated, err := s.Store.Update(u, id, func(v *Record, _ bool) {
		d := &v.Discord
		if d.InServer && member == nil || rejoined {
			d.LeftAt = &now
			v.Log("discord", "Keluar dari server Discord")
		}
		if member != nil {
			if !d.InServer || rejoined {
				v.Log("discord", "Join server Discord lagi")
			}
			d.LeftAt = nil
			d.GuildID, d.Username, d.GlobalName = guild, member.User.Username, member.User.GlobalName
			if member.JoinedAt != nil {
				d.JoinedAt = member.JoinedAt
			}
			d.Avatar = discord.AvatarURL(member.User)
		}
		d.InServer, d.CheckedAt, d.Error = member != nil, now, ""
		if left && !d.ReclaimRequired {
			d.ReclaimRequired = true
			v.Live = LiveState{}
			v.Log("role", "Keluar dari Eclipse Ascenders. Notifikasi LIVE dihentikan dan wajib klaim ulang.")
		}
	})
	if err != nil || !protected || !updated.Discord.ReclaimRequired || updated.Role == "" {
		return err
	}

	s.panelChanged()
	// Keep the flag and old role on a failed write so the next pass retries
	// even when the member has already rejoined.
	before, _ := json.Marshal(r)
	gs, err := s.writeGame(ctx, u, id, r.Name, "", leaveSource)
	if err == nil {
		_, err = s.Store.Update(u, id, func(v *Record, _ bool) {
			v.Role, v.Game, v.Live = "", gs, LiveState{}
			v.Log("role", "Role game dicabut karena keluar dari Eclipse Ascenders.")
		})
	} else {
		_, saveErr := s.Store.Update(u, id, func(v *Record, _ bool) {
			v.Discord.Error = "Pencabutan role game tertunda. Akan dicoba lagi saat pemeriksaan berikutnya."
		})
		err = errors.Join(err, saveErr)
	}
	s.audit.Write(audit.Event{Action: "streamer.discord.leave", Universe: u, Target: strconv.FormatInt(id, 10), Before: before, OK: err == nil, Remote: leaveSource})
	return err
}
