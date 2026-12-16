package discord

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Discord encodes permission bitsets as decimal strings.
type Overwrite struct {
	ID    string `json:"id"`
	Type  int    `json:"type"`
	Allow uint64 `json:"allow,string"`
	Deny  uint64 `json:"deny,string"`
}

const (
	sendMessages = 1 << 11
	readHistory  = 1 << 16
	threadWrites = 1<<35 | 1<<36 | 1<<38
	voiceWrites  = 1<<9 | 1<<21 | 1<<42 | 1<<45 // stream, speak, soundboard, external sounds
)

func accessVersion(rules []Overwrite) string {
	sorted := append([]Overwrite{}, rules...)
	slices.SortFunc(sorted, func(a, b Overwrite) int { return strings.Compare(a.ID, b.ID) })
	raw, _ := json.Marshal(sorted)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func categoryRules(channels []Channel, parent string) []Overwrite {
	for _, c := range channels {
		if c.Type == 4 && c.ID == parent {
			return c.Overwrites
		}
	}
	return nil
}

// Override only the targeted bits. An explicit role/member allow would
// otherwise take precedence over the deny on @everyone.
func restrictAccess(base []Overwrite, guild, bot, mode string, kind int) []Overwrite {
	mask := uint64(sendMessages | threadWrites)
	if kind == 2 {
		mask |= voiceWrites
	}
	if mode == "private" {
		mask = viewChannel
	}
	rules := slices.Clone(base)
	everyone, self := false, false
	for i := range rules {
		r := &rules[i]
		if r.Type == 1 && r.ID == bot {
			self = true
			continue
		}
		r.Allow &^= mask
		if r.Type == 0 && r.ID == guild {
			r.Deny |= mask
			everyone = true
		}
	}
	if !everyone {
		rules = append(rules, Overwrite{ID: guild, Deny: mask})
	}
	if !self {
		rules = append(rules, Overwrite{ID: bot, Type: 1})
	}
	for i := range rules {
		r := &rules[i]
		if r.Type == 1 && r.ID == bot {
			const needed = viewChannel | sendMessages | readHistory | 1<<14
			r.Allow |= needed
			r.Deny &^= needed
		}
	}
	return slices.DeleteFunc(rules, func(r Overwrite) bool { return r.Allow == 0 && r.Deny == 0 })
}

func (b *Bot) accessRules(ctx context.Context, channels []Channel, guild, mode string, draft Channel, old *Channel) ([]Overwrite, *ChannelError) {
	special := mode == "roles" || mode == "public"
	if special && old == nil || len(draft.Selected) > 0 && !special {
		return nil, &ChannelError{400, "Pilihan akses tidak sesuai."}
	}
	if mode == "" {
		return nil, nil
	}
	if (draft.Type == 4 && (old != nil || mode != "readonly")) || (!special && mode != "default" && mode != "readonly" && mode != "private") {
		return nil, &ChannelError{400, "Pilihan akses kanal tidak valid."}
	}
	base := categoryRules(channels, draft.Parent)
	if mode == "default" {
		if old == nil {
			return nil, nil
		}
		return append([]Overwrite{}, base...), nil
	}
	if old != nil {
		base = old.Overwrites
	}
	var me struct {
		ID string `json:"id"`
	}
	if err := b.get(ctx, "/users/@me", nil, &me); err != nil || !isSnowflake(me.ID) {
		return nil, channelError(err)
	}
	if special {
		var roles []AccessRole
		if mode == "roles" {
			var problem *ChannelError
			roles, problem = b.AccessRoles(ctx, guild)
			if problem != nil {
				return nil, problem
			}
		}
		return applyChannelRoles(base, guild, me.ID, draft.Type, mode, draft.Selected, roles)
	}
	return restrictAccess(base, guild, me.ID, mode, draft.Type), nil
}
