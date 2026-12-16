package discord

import "testing"

func TestAccessForRoles(t *testing.T) {
	const g = "100000000000000001"
	const rw = "100000000000000002"
	const ro = "100000000000000003"
	roles := []AccessRole{{ID: rw}, {ID: ro}}
	base := []Overwrite{{ID: "outsider", Allow: viewChannel | sendMessages | readHistory}, {ID: rw, Deny: viewChannel | sendMessages}}
	got, problem := applyChannelRoles(base, g, "bot", 0, "roles", []RoleAccess{{ID: rw}, {ID: ro, ReadOnly: true}}, roles)
	if problem != nil {
		t.Fatal(problem)
	}
	m := map[string]Overwrite{}
	for _, item := range got {
		m[item.ID] = item
	}
	if m[g].Deny&viewChannel == 0 || m["outsider"].Allow != readHistory || m["bot"].Allow&viewChannel == 0 || m[rw].Allow&(viewChannel|sendMessages) != viewChannel|sendMessages || m[rw].Deny != 0 || m[ro].Deny&sendMessages == 0 || m[ro].Allow&viewChannel == 0 {
		t.Fatal(got)
	}
	for _, bad := range [][]RoleAccess{nil, {{ID: g}}, {{ID: rw}, {ID: rw}}, {{ID: "100000000000000004"}}} {
		if _, p := applyChannelRoles(nil, g, "bot", 0, "roles", bad, roles); p == nil {
			t.Fatal("bad selection accepted")
		}
	}
}
