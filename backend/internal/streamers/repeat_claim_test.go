package streamers

import (
	"context"
	"testing"
	"time"

	"hihu-dashboard/internal/config"
)

func TestRepeatClaimUsesActivePanelGrant(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rq, err := OpenRequests(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Store: st, Requests: rq, cfg: &config.Config{StreamerUniverse: "u"}, PanelEnabled: func(string) bool { return true }}
	_, err = st.Update("u", 12, func(r *Record, _ bool) {
		r.UserID = 12
		r.Role = "Streamers"
		r.Name = "Player"
		r.Discord = DiscordState{ID: "member", GuildID: "guild", InServer: true}
		r.TikTok.Username = "creator"
	})
	if err != nil {
		t.Fatal(err)
	}
	q, err := rq.Add(Request{Universe: "u", UserID: 12, GuildID: "guild", DiscordID: "member", TikTok: "creator"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(guild, name, tt string, want bool) {
		t.Helper()
		result := s.SubmitFromDiscord(context.Background(), guild, "member", name, tt)
		if result.AlreadyActive != want || result.Request != nil || (len(result.Problems) == 0) != want || len(rq.List("u")) != 1 {
			t.Fatalf("unexpected repeat claim result for %s %s %s", guild, name, tt)
		}
	}
	check("guild", "Player", "creator", false)
	if _, err = rq.Decide("u", q.ID, ReqApproved, "Streamers", "", false); err != nil {
		t.Fatal(err)
	}
	check("guild", " @player ", "@Creator", true)
	check("other", "Player", "creator", false)
	check("guild", "Other", "creator", true)
	check("guild", "Player", "other", true)
	if _, err = st.Update("u", 12, func(r *Record, _ bool) { r.Discord.ID = "different" }); err != nil {
		t.Fatal(err)
	}
	if len(s.panelGrants()) != 0 {
		t.Fatal("approval for another Discord account still grants access")
	}
	if _, err = st.Update("u", 12, func(r *Record, _ bool) { r.Discord.ID = "member" }); err != nil {
		t.Fatal(err)
	}
	s.cfg.StreamerGuild = "guild"
	joined := time.Now()
	if _, err = st.Update("u", 12, func(r *Record, _ bool) { r.Discord.JoinedAt = &joined; r.Discord.RequestID = q.ID }); err != nil {
		t.Fatal(err)
	}
	check("guild", "Player", "creator", false)
	if _, err = st.Update("u", 12, func(r *Record, _ bool) { r.Discord.RequestID = "" }); err != nil {
		t.Fatal(err)
	}
	check("guild", "Player", "creator", true)
	if _, err = st.Update("u", 12, func(r *Record, _ bool) { r.Discord.ReclaimRequired = true }); err != nil {
		t.Fatal(err)
	}
	check("guild", "Player", "creator", false)
	s.PanelEnabled = func(string) bool { return false }
	check("guild", "Player", "creator", false)
}
