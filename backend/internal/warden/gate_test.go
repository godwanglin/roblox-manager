package warden

import (
	"hihu-dashboard/internal/discord"
	"maps"
	"slices"
	"testing"
)

func TestGateLifecycle(t *testing.T) {
	g := AccessGate{GateConfig: GateConfig{Enabled: true, Roles: []string{"pc", "mobile", "console"}, Except: []string{"welcome", "link"}}, Entry: "get"}
	for _, id := range g.Roles {
		if !g.qualifies([]string{id}) {
			t.Fatal(id)
		}
	}
	if g.qualifies([]string{"notification"}) {
		t.Fatal("bypass")
	}
	const send = 1 << 11
	rules := []discord.Overwrite{{ID: "guild", Deny: send}, {ID: "bot", Type: 1, Allow: view | send}}
	private := []discord.Overwrite{{ID: "guild", Deny: view}, {ID: "verified", Allow: view}}
	channels := []discord.Channel{
		{ID: "entrance", Type: 4}, {ID: "get", Parent: "entrance"}, {ID: "welcome", Parent: "entrance"}, {ID: "link"},
		{ID: "goodbye", Overwrites: rules}, {ID: "private", Overwrites: private}, {ID: "voice", Type: 2}, {ID: "community", Type: 4},
	}
	plan := g.plan("guild", "bot", channels)
	if len(plan) != 3 || !slices.Equal(plan["goodbye"].Before, rules) {
		t.Fatal(plan)
	}
	for id, snap := range plan {
		if !maps.Equal(gateView(snap.After), map[string]int{"guild": -1, "pc": 1, "mobile": 1, "console": 1, "bot": 1}) {
			t.Fatal(id)
		}
		if id == "goodbye" && snap.After[0].Deny&send == 0 {
			t.Fatal("read only removed")
		}
	}
	g.Managed = plan
	for i, c := range channels {
		if p, ok := plan[c.ID]; ok {
			channels[i].Overwrites = p.After
		}
	}
	channels = append(channels, discord.Channel{ID: "new", Parent: "community", Overwrites: plan["community"].After})
	second := g.plan("guild", "bot", channels)
	if len(second) != 4 || len(second["new"].Before) != 0 {
		t.Fatal("new channel not tracked")
	}
	g.Managed = second
	g.All = true
	g.PassID = "pass"
	if g.qualifies([]string{"pc"}) || !g.qualifies(g.Roles) {
		t.Fatal("all")
	}
	if gateView(g.plan("guild", "bot", channels)["voice"].After)["pass"] != 1 {
		t.Fatal("missing pass")
	}
	g.Enabled = false
	restore := g.plan("guild", "bot", channels)
	if len(restore) != 4 || !slices.Equal(restore["goodbye"].After, rules) || len(restore["voice"].After) != 0 {
		t.Fatal(restore)
	}
}
func TestGateRespectsNewPrivateRules(t *testing.T) {
	g := AccessGate{GateConfig: GateConfig{Enabled: true, Roles: []string{"pc"}}}
	ch := discord.Channel{ID: "channel"}
	g.Managed = g.plan("guild", "bot", []discord.Channel{ch})
	ch.Overwrites = []discord.Overwrite{{ID: "guild", Deny: view}, {ID: "staff", Allow: view}}
	if len(g.plan("guild", "bot", []discord.Channel{ch})) != 0 {
		t.Fatal("private channel would open")
	}
}
