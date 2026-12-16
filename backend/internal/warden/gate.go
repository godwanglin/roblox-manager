package warden

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/discord"
)

type GateConfig struct {
	Enabled bool     `json:"enabled"`
	All     bool     `json:"all"`
	Roles   []string `json:"roles"`
	Except  []string `json:"except"`
}
type AccessGate struct {
	GateConfig
	Entry   string                  `json:"entry"`
	PassID  string                  `json:"passId,omitempty"`
	Managed map[string]GateSnapshot `json:"managed"`
}
type GateSnapshot struct {
	Before   []discord.Overwrite `json:"before"`
	After    []discord.Overwrite `json:"after"`
	Previous []discord.Overwrite `json:"previous,omitempty"`
}

const view = d.PermissionViewChannel

func (b *Bot) GateChanges() <-chan struct{} { return b.gateChanges }
func (b *Bot) SyncGates(parent context.Context) {
	for guild, a := range b.snapshot() {
		if a.Gate == nil || !b.OnlineFor(guild) || (!a.Gate.Enabled && len(a.Gate.Managed) == 0) {
			continue
		}
		ctx, cancel := context.WithTimeout(parent, 45*time.Second)
		result, err := b.ChangeGate(ctx, guild, a.Revision, a.Gate.GateConfig, "gateway", true)
		cancel()
		if err != nil || result.Warning != "" {
			b.logger.Printf("Access Gate sync incomplete for guild %s", guild)
		}
	}
}
func (g *AccessGate) Instruction() string {
	names := []string{}
	for _, id := range g.Roles {
		names = append(names, "<@&"+id+">")
	}
	if g.All {
		return "Ambil semua role berikut untuk membuka kanal lainnya: " + strings.Join(names, ", ") + "."
	}
	return "Pilih minimal satu role untuk membuka kanal lainnya: " + strings.Join(names, ", ") + "."
}

func gateView(rules []discord.Overwrite) map[string]int {
	out := map[string]int{}
	for _, r := range rules {
		if r.Allow&view != 0 {
			out[r.ID] = 1
		} else if r.Deny&view != 0 {
			out[r.ID] = -1
		}
	}
	return out
}

func setView(rules []discord.Overwrite, id string, t, flag int) []discord.Overwrite {
	i := slices.IndexFunc(rules, func(r discord.Overwrite) bool { return r.ID == id })
	if i < 0 {
		i = len(rules)
		rules = append(rules, discord.Overwrite{ID: id, Type: t})
	}
	r := &rules[i]
	r.Allow &^= view
	r.Deny &^= view
	if flag > 0 {
		r.Allow |= view
	} else if flag < 0 {
		r.Deny |= view
	}
	return rules
}
func cleanView(rules []discord.Overwrite) []discord.Overwrite {
	return slices.DeleteFunc(rules, func(r discord.Overwrite) bool { return r.Allow == 0 && r.Deny == 0 })
}

// Restore only the view bit. Preserve edits to chat, threads and voice.
func originalRules(live []discord.Overwrite, snap GateSnapshot) []discord.Overwrite {
	base := slices.Clone(live)
	if !maps.Equal(gateView(live), gateView(snap.After)) && (snap.Previous == nil || !maps.Equal(gateView(live), gateView(snap.Previous))) {
		return base
	}
	flags := gateView(snap.Before)
	for _, r := range live {
		base = setView(base, r.ID, r.Type, flags[r.ID])
	}
	for _, r := range snap.Before {
		base = setView(base, r.ID, r.Type, flags[r.ID])
	}
	return cleanView(base)
}

func gateRules(base []discord.Overwrite, guild, bot string, ids []string) []discord.Overwrite {
	rules := slices.Clone(base)
	for i := range rules {
		rules[i].Allow &^= view
	}
	rules = setView(rules, guild, 0, -1)
	rules = setView(rules, bot, 1, 1)
	for _, id := range ids {
		rules = setView(rules, id, 0, 1)
	}
	return cleanView(rules)
}

func (g *AccessGate) plan(guild, bot string, channels []discord.Channel) map[string]GateSnapshot {
	exempt := map[string]bool{g.Entry: true}
	for _, id := range g.Except {
		exempt[id] = true
	}
	for _, ch := range channels {
		if exempt[ch.ID] {
			exempt[ch.Parent] = true
		}
	}
	ids := g.Roles
	if g.All {
		ids = []string{g.PassID}
	}
	plan := map[string]GateSnapshot{}
	for _, ch := range channels {
		if !slices.Contains([]int{0, 2, 4, 5, 13, 15, 16}, ch.Type) {
			continue
		}
		snap, known := g.Managed[ch.ID]
		base := originalRules(ch.Overwrites, snap)
		// A newly synced child may already carry its parent's gate.
		if !known && ch.Parent != "" {
			if parent, ok := g.Managed[ch.Parent]; ok && maps.Equal(gateView(parent.After), gateView(ch.Overwrites)) {
				base = originalRules(ch.Overwrites, parent)
			}
		}
		if gateView(base)[guild] < 0 {
			continue
		}
		if !g.Enabled || exempt[ch.ID] {
			if !maps.Equal(gateView(base), gateView(ch.Overwrites)) {
				plan[ch.ID] = GateSnapshot{Before: base, After: base}
			}
			continue
		}
		plan[ch.ID] = GateSnapshot{Before: base, After: gateRules(base, guild, bot, ids)}
	}
	return plan
}

func (b *Bot) ChangeGate(ctx context.Context, guild string, revision uint64, cfg GateConfig, remote string, auto bool) (Result, error) {
	if !b.setupOnce.TryLock() {
		return Result{}, errors.New("Bot sedang sibuk. Coba lagi.")
	}
	defer b.setupOnce.Unlock()
	prev := b.Apps(guild)
	out := Result{Before: prev, Apps: prev}
	if prev.Revision != revision {
		return out, ErrStale
	}
	b.mu.Lock()
	al := b.roleAudit
	b.mu.Unlock()
	if al == nil || !b.OnlineFor(guild) {
		return out, errors.New("Gateway belum terhubung.")
	}
	g := AccessGate{GateConfig: cfg}
	if prev.Gate != nil {
		g.PassID = prev.Gate.PassID
		g.Managed = prev.Gate.Managed
	}
	channels, problem := b.svc.Bot.Channels(ctx, guild)
	if problem != nil {
		return out, errors.New(problem.Message)
	}
	if cfg.Enabled {
		if prev.RolePanel == nil || prev.RolePanel.active() == "" || len(cfg.Roles) == 0 || len(cfg.Roles) > 20 {
			return out, errors.New("Aktifkan Get Roles dan pilih 1–20 role.")
		}
		g.Entry = prev.RolePanel.ChannelID
		choices := map[string]bool{}
		for _, card := range prev.RolePanel.Cards {
			for _, r := range card.Buttons {
				choices[r.RoleID] = true
			}
		}
		for _, id := range cfg.Roles {
			if !choices[id] {
				return out, errors.New("Pilih role berbeda yang tersedia di Get Roles.")
			}
			delete(choices, id)
		}
		for _, id := range append(slices.Clone(cfg.Except), g.Entry) {
			i := slices.IndexFunc(channels, func(c discord.Channel) bool { return c.ID == id && c.Type != 4 })
			if i < 0 {
				if auto && id != g.Entry {
					continue
				}
				return out, errors.New("Kanal pengecualian tidak ditemukan.")
			}
			if id == g.Entry && gateView(originalRules(channels[i].Overwrites, g.Managed[id]))[guild] < 0 {
				return out, errors.New("Buka akses Get Roles terlebih dahulu.")
			}
		}
		if !auto {
			roles, err := b.RoleOptions(ctx, guild)
			if err != nil {
				return out, err
			}
			for _, id := range cfg.Roles {
				if !eligible(roles, id) {
					return out, errors.New("Role persyaratan sudah tidak tersedia.")
				}
			}
		}
	}
	if !cfg.Enabled && prev.Gate != nil {
		g.GateConfig = prev.Gate.GateConfig
		g.Enabled = false
	}
	if cfg.Enabled && cfg.All {
		if err := b.preparePass(ctx, guild, &g, al, auto); err != nil {
			return out, err
		}
	}
	b.s.State.RLock()
	me := b.s.State.User
	b.s.State.RUnlock()
	if me == nil {
		return out, errors.New("Bot belum siap.")
	}
	plan := g.plan(guild, me.ID, channels)
	if g.Enabled && prev.Help != nil {
		for channel := range prev.Help.Messages {
			if snap, ok := plan[channel]; ok && gateView(snap.After)[guild] < 0 {
				snap.After = setView(snap.After, prev.Help.RoleID, 0, 1)
				plan[channel] = snap
			}
		}
	}
	next := prev
	next.Gate = &g
	// Write recovery data before changing Discord. Retain pending restorations on failure.
	pending := maps.Clone(plan)
	for id, snap := range plan {
		if prior, ok := g.Managed[id]; ok && !maps.Equal(gateView(prior.After), gateView(snap.After)) {
			snap.Previous = prior.After
			pending[id] = snap
		}
		if maps.Equal(gateView(snap.Before), gateView(snap.After)) {
			if prior, ok := g.Managed[id]; ok {
				pending[id] = prior
			}
		}
	}
	g.Managed = pending
	if !auto {
		next.Revision++
	}
	changed := false
	for _, c := range channels {
		if snap, ok := plan[c.ID]; ok && !maps.Equal(gateView(c.Overwrites), gateView(snap.After)) {
			changed = true
		}
	}
	if auto && !changed && len(pending) == len(prev.Gate.Managed) {
		return out, nil
	}
	if err := b.persist(guild, next, ""); err != nil {
		return out, errors.New("Gagal menyimpan pengaturan Access Gate.")
	}
	out.Apps = next
	// Children first so category propagation cannot lock an exempt channel.
	slices.SortStableFunc(channels, func(a, b discord.Channel) int {
		if (a.Type == 4) == (b.Type == 4) {
			return 0
		}
		if a.Type == 4 {
			return 1
		}
		return -1
	})
	for _, c := range channels {
		snap, ok := plan[c.ID]
		if !ok || maps.Equal(gateView(c.Overwrites), gateView(snap.After)) {
			continue
		}
		before, _ := json.Marshal(c.Overwrites)
		problem := b.svc.Bot.ApplyGate(ctx, guild, c, snap.After)
		event := audit.Event{Action: "discord.gate.channel", Target: guild + "/" + c.ID, Remote: remote, Before: before, OK: problem == nil}
		if problem != nil {
			event.Error = problem.Message
			out.Warning = "Sinkronisasi belum selesai di " + c.Name + ". " + problem.Message
		}
		al.Write(event)
		if problem != nil {
			return out, nil
		}
	}
	maps.DeleteFunc(plan, func(_ string, snap GateSnapshot) bool { return maps.Equal(gateView(snap.Before), gateView(snap.After)) })
	if changed || len(plan) != len(pending) {
		done := g
		done.Managed = plan
		next.Gate = &done
		if b.persist(guild, next, "") == nil {
			out.Apps = next
		}
	}
	return out, nil
}
