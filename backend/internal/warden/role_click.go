package warden

import (
	"context"
	"encoding/json"
	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/audit"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (b *Bot) SetRoleAudit(al *audit.Log) {
	b.mu.Lock()
	b.roleAudit = al
	b.mu.Unlock()
}

var customReaction = regexp.MustCompile("^<a?:([A-Za-z0-9_]{2,32}):([0-9]{15,20})>$")

func reactionParts(raw string) (key, api string) {
	if m := customReaction.FindStringSubmatch(raw); m != nil {
		return m[2], m[1] + ":" + m[2]
	}
	if raw == "" || strings.ContainsAny(raw, "<>: \r\n\t") || discordLength(raw) > 32 {
		return "", ""
	}
	key = strings.ReplaceAll(raw, "\ufe0f", "")
	if !strings.ContainsFunc(key, func(r rune) bool { return r > 127 }) {
		return "", ""
	}
	return key, raw
}

func (b *Bot) roleReaction(e *d.MessageReaction) {
	if e == nil || !b.handlesGuild(e.GuildID) {
		return
	}
	uid, err := strconv.ParseUint(e.UserID, 10, 64)
	if err != nil || uid == 0 {
		return
	}
	b.s.State.RLock()
	me := b.s.State.User
	b.s.State.RUnlock()
	if me == nil || me.ID == e.UserID {
		return
	}
	pre := b.Apps(e.GuildID).RolePanel
	if pre == nil || pre.active() != e.ChannelID || !slices.Contains(pre.Messages, e.MessageID) {
		return
	}
	lock := &b.roleLocks[uid%uint64(len(b.roleLocks))]
	lock.Lock()
	defer lock.Unlock()
	b.setupOnce.RLock()
	defer b.setupOnce.RUnlock()
	panel := b.Apps(e.GuildID).RolePanel
	if panel == nil || panel.active() != e.ChannelID {
		return
	}
	idx := slices.Index(panel.Messages, e.MessageID)
	if idx < 0 || idx >= len(panel.Cards) {
		return
	}
	key := e.Emoji.ID
	if key == "" {
		key, _ = reactionParts(e.Emoji.Name)
	}
	for _, r := range panel.Cards[idx].Buttons {
		k, _ := reactionParts(r.Emoji)
		if key == "" || key != k {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		defer cancel()
		b.syncReaction(ctx, e, r.RoleID, uid)
		return
	}
}

// Fetch the first reactor at or after this user to handle rapid and out-of-order events.
func (b *Bot) syncReaction(ctx context.Context, e *d.MessageReaction, id string, uid uint64) {
	b.mu.Lock()
	al := b.roleAudit
	b.mu.Unlock()
	if al == nil {
		return
	}
	opt := d.WithContext(ctx)
	roles, err := b.RoleOptions(ctx, e.GuildID)
	if err != nil || !eligible(roles, id) {
		return
	}
	m, err := b.s.GuildMember(e.GuildID, e.UserID, opt)
	if err != nil || m == nil || m.Pending || m.User == nil || m.User.ID != e.UserID || m.User.Bot {
		return
	}
	users, err := b.s.MessageReactions(e.ChannelID, e.MessageID, e.Emoji.APIName(), 1, "", strconv.FormatUint(uid-1, 10), opt)
	if err != nil {
		return
	}
	add := len(users) > 0 && users[0].ID == e.UserID
	if slices.Contains(m.Roles, id) == add {
		return
	}
	before, _ := json.Marshal(m.Roles)
	if add {
		err = b.s.GuildMemberRoleAdd(e.GuildID, e.UserID, id, opt)
	} else {
		err = b.s.GuildMemberRoleRemove(e.GuildID, e.UserID, id, opt)
	}
	al.Write(audit.Event{Action: "discord.roles.reaction", Target: e.GuildID + "/" + e.UserID + "/" + id, Before: before, Detail: map[string]bool{"add": add}, OK: err == nil})
}
