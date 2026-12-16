package discord

import (
	"context"
	"slices"
)

type AccessRole struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Managed bool   `json:"managed"`
}
type RoleAccess struct {
	ID       string `json:"id"`
	ReadOnly bool   `json:"readOnly"`
}

func (b *Bot) AccessRoles(ctx context.Context, guild string) ([]AccessRole, *ChannelError) {
	if !isSnowflake(guild) {
		return nil, &ChannelError{400, "Server tidak valid."}
	}
	var roles []AccessRole
	if err := b.get(ctx, "/guilds/"+guild+"/roles", nil, &roles); err != nil {
		return nil, channelError(err)
	}
	return slices.DeleteFunc(roles, func(r AccessRole) bool { return r.Managed || r.ID == guild }), nil
}

func applyChannelRoles(base []Overwrite, guild, bot string, kind int, mode string, selected []RoleAccess, available []AccessRole) ([]Overwrite, *ChannelError) {
	if mode == "public" {
		if len(selected) != 0 {
			return nil, &ChannelError{400, "Periksa pilihan akses publik."}
		}
		selected = []RoleAccess{{ID: guild}}
	} else if mode != "roles" || len(selected) == 0 || len(selected) > 50 {
		return nil, &ChannelError{400, "Pilih 1–50 role."}
	}
	rules := restrictAccess(base, guild, bot, "private", kind)
	read := uint64(viewChannel | readHistory)
	write := uint64(sendMessages | threadWrites)
	if kind == 2 {
		read |= 1 << 20
		write |= voiceWrites
	}
	seen := map[string]bool{}
	for _, item := range selected {
		if seen[item.ID] || mode == "roles" && (item.ID == guild || !isSnowflake(item.ID) || !slices.ContainsFunc(available, func(r AccessRole) bool { return r.ID == item.ID && !r.Managed })) {
			return nil, &ChannelError{400, "Role tidak tersedia atau dipilih lebih dari sekali."}
		}
		seen[item.ID] = true
		idx := slices.IndexFunc(rules, func(r Overwrite) bool { return r.Type == 0 && r.ID == item.ID })
		if idx < 0 {
			idx = len(rules)
			rules = append(rules, Overwrite{ID: item.ID})
		}
		r := &rules[idx]
		r.Allow |= read | write
		r.Deny &^= read | write
		if item.ReadOnly {
			r.Allow &^= write
			r.Deny |= write
		}
	}
	if mode == "roles" {
		// A separate role/member allow can bypass the read-only restriction.
		for i := range rules {
			r := &rules[i]
			if r.Type == 1 && r.ID == bot || seen[r.ID] {
				continue
			}
			r.Allow &^= write
			if r.ID == guild {
				r.Deny |= write
			}
		}
	}
	return slices.DeleteFunc(rules, func(r Overwrite) bool { return r.Allow == 0 && r.Deny == 0 }), nil
}
