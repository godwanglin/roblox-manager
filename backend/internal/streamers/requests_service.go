package streamers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hihu-dashboard/internal/audit"
)

// SubmitResult is what the bot shows the player (only they see it).
type SubmitResult struct {
	AlreadyActive bool // existing approval, no new request
	Request       *Request
	Check         CheckResult
	Problems      []string // why it was not accepted (empty when accepted)
	Warnings      []string // accepted, but the admin will look at these
	AutoRole      string   // role granted after successful automatic approval
}

func canAutoApprove(chk CheckResult, queueOnly bool) bool {
	return !queueOnly && chk.OK && chk.Roblox.OK && chk.Group.OK && chk.Discord.OK &&
		chk.TikTok.OK && chk.TikTok.Status == TikTokOK && chk.Summit.Error == "" &&
		chk.Summit.Count >= int64(max(AutoSummitFloor, chk.Summit.Min)) &&
		(chk.Existing == nil || chk.Existing.Role == "")
}

// SubmitFromDiscord queues valid applications before attempting automatic approval.
func (s *Service) SubmitFromDiscord(ctx context.Context, guildID, discordID, roblox, tiktok string) SubmitResult {
	u := s.Universe()
	var res SubmitResult
	for _, r := range s.Store.List(u) {
		if r.Role != "" && r.Discord.ID == discordID {
			for _, grant := range s.panelGrants() {
				if discordID != "" && grant.Guild == guildID && grant.Discord == discordID {
					return SubmitResult{AlreadyActive: true}
				}
			}
			res.Problems = append(res.Problems, fmt.Sprintf("Akun Discord kamu sudah terdaftar sebagai streamer (Roblox @%s).", r.Name))
			return res
		}
	}
	chk := s.Check(ctx, u, Input{GuildID: guildID, Roblox: roblox, TikTok: tiktok, Discord: discordID})
	res.Check = chk
	if !chk.Roblox.OK {
		res.Problems = append(res.Problems, "Akun Roblox tidak ditemukan. Cek lagi username-nya.")
	} else if !chk.Group.OK {
		if chk.Group.Error != "" && !strings.HasPrefix(chk.Group.Error, "Belum") {
			res.Problems = append(res.Problems, "Gagal mengecek komunitas Roblox, coba lagi sebentar.")
		} else {
			res.Problems = append(res.Problems, "Akun Roblox kamu belum join komunitas Eclipse Ascenders. Join dulu, lalu daftar lagi.")
		}
	}
	switch chk.TikTok.Status {
	case TikTokInvalid:
		res.Problems = append(res.Problems, "Username TikTok tidak valid.")
	case TikTokNotFound:
		res.Warnings = append(res.Warnings, "Akun TikTok tidak bisa dicek otomatis (tidak ditemukan atau private). Admin akan mengecek manual.")
	case TikTokUnknown:
		res.Warnings = append(res.Warnings, "TikTok sedang tidak bisa dicek otomatis. Admin akan mengecek manual.")
	}
	if !chk.Discord.OK {
		res.Problems = append(res.Problems, "Akun Discord kamu tidak terbaca sebagai member server ini, coba lagi sebentar.")
	}
	if chk.Summit.Error != "" {
		res.Warnings = append(res.Warnings, "Jumlah summit belum bisa dicek. Admin akan memeriksa pengajuanmu.")
	} else if !chk.Summit.OK {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Kamu punya %d summit. Di bawah %d summit, pengajuan diperiksa admin.", chk.Summit.Count, chk.Summit.Min))
	}
	if chk.Existing != nil && chk.Existing.Role != "" {
		res.Problems = append(res.Problems, fmt.Sprintf("Akun Roblox @%s sudah terdaftar sebagai streamer.", chk.Existing.Name))
	}
	if len(res.Problems) > 0 {
		return res
	}
	user := chk.Roblox.User
	du := chk.Discord.User
	req, err := s.Requests.Add(Request{
		GuildID: guildID, Universe: u, UserID: user.ID, Name: user.Name, DisplayName: user.DisplayName, Headshot: user.Headshot, GroupRole: chk.Group.Role, Summits: chk.Summit.Count,
		TikTok: chk.TikTok.Username, TikTokStatus: chk.TikTok.Status, TikTokNick: chk.TikTok.Nickname,
		DiscordID: du.ID, DiscordName: du.Username, DiscordNick: du.GlobalName, Avatar: chk.Discord.Avatar,
	})
	if err != nil {
		res.Problems = append(res.Problems, "Gagal menyimpan permintaan, coba lagi.")
		s.logger.Printf("streamer request save: %v", err)
		return res
	}
	s.logger.Printf("streamer request %s: %s (%d) via Discord @%s", req.ID, user.Name, user.ID, du.Username)
	res.Request = &req

	if canAutoApprove(chk, s.QueueOnly) {
		if rec, err := s.approve(ctx, u, req.ID, "Streamers", "discord:auto", true); err == nil {
			res.AutoRole = rec.Role
			if r, ok := s.Requests.Get(u, req.ID); ok {
				res.Request = &r
			}
			s.logger.Printf("streamer request %s auto-approved (%s, %s)", req.ID, user.Name, rec.Role)
		} else {
			s.logger.Printf("streamer request %s auto-approve failed, left for an admin: %v", req.ID, err)
		}
	}
	return res
}

// Approve registers the request's accounts (all checks run again) with the chosen role.
// The admin approving counts as the manual TikTok check.
func (s *Service) Approve(ctx context.Context, u, id, role, remote string) (Record, error) {
	return s.approve(ctx, u, id, role, remote, false)
}

func (s *Service) approve(ctx context.Context, u, id, role, remote string, automatic bool) (Record, error) {
	req, ok := s.Requests.Get(u, id)
	if !ok {
		return Record{}, errors.New("permintaan tidak ditemukan")
	}
	if req.Status != ReqPending {
		return Record{}, errors.New("permintaan ini sudah diproses")
	}
	if role == "" {
		role = "Streamers"
	}
	res, _ := s.register(ctx, u, Input{
		requestID: req.ID, claimedAt: req.CreatedAt, GuildID: req.GuildID, Roblox: strconv.FormatInt(req.UserID, 10), TikTok: req.TikTok, Discord: req.DiscordID, Role: role,
		TikTokManual: !automatic, Note: "Daftar sendiri lewat Discord",
	}, remote, automatic)
	if res.Record == nil {
		msg := res.Error
		if len(res.Check.Problems) > 0 {
			msg += ": " + strings.Join(res.Check.Problems, "; ")
		}
		return Record{}, errors.New(msg)
	}
	role = res.Record.Role
	if _, err := s.Requests.Decide(u, id, ReqApproved, role, "", automatic); err != nil {
		s.logger.Printf("request %s decide: %v", id, err)
		return Record{}, errors.New("Registrasi tersimpan tetapi status persetujuan gagal disimpan. Periksa data sebelum melanjutkan.")
	}
	s.panelChanged()
	s.auditReq("streamer.request.approve", u, req, remote, role)
	if !automatic && s.Notify != nil {
		go s.Notify(req.GuildID, req.DiscordID, true, "Pendaftaran streamer diterima",
			fmt.Sprintf("Akun Roblox **@%s** sekarang punya role **%s** di Mount HIHU.\nKalau sedang di dalam game, fiturnya langsung aktif; kalau tidak, aktif saat kamu masuk.", req.Name, Roles[role]))
	}
	return *res.Record, nil
}

func (s *Service) Reject(u, id, reason, remote string) (Request, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > 300 {
		reason = reason[:300]
	}
	req, err := s.Requests.Decide(u, id, ReqRejected, "", reason, false)
	if err != nil {
		return req, err
	}
	s.auditReq("streamer.request.reject", u, req, remote, reason)
	if s.Notify != nil {
		text := fmt.Sprintf("Pendaftaran untuk akun Roblox **@%s** belum bisa diterima.", req.Name)
		if reason != "" {
			text += "\n\n**Alasan:** " + reason
		}
		text += "\n\nKamu bisa daftar lagi lewat channel klaim streamer."
		go s.Notify(req.GuildID, req.DiscordID, false, "Pendaftaran streamer ditolak", text)
	}
	return req, nil
}

func (s *Service) auditReq(action, u string, req Request, remote, detail string) {
	b, _ := json.Marshal(req)
	s.audit.Write(audit.Event{Action: action, Universe: u, Target: strconv.FormatInt(req.UserID, 10), Detail: detail, Before: b, OK: true, Remote: remote})
}
