package streamers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/opencloud"
)

type membershipTransport func(*http.Request) (*http.Response, error)

func (f membershipTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMembershipRevocation(t *testing.T) {
	const guild = "100000000000000001"
	const user = "100000000000000002"
	const other = "100000000000000003"
	const joined = `{"user":{"id":"100000000000000002"},"joined_at":"2026-01-02T00:00:00Z"}`
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	al, err := audit.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Store: store, cfg: &config.Config{StreamerGuild: guild, StreamerUniverse: "1", StreamerStore: "test", StreamerTopic: "test"}, Bot: discord.New("fixture"), oc: opencloud.New("fixture", opencloud.Rates{}), audit: al}
	status, body := 404, `{"code":10007}`
	writes, publishes := 0, 0
	failWrite := false
	expectedGuild := guild
	http.DefaultTransport = membershipTransport(func(r *http.Request) (*http.Response, error) {
		code, data := 200, "{}"
		switch {
		case strings.HasSuffix(r.URL.Path, "/guilds/"+expectedGuild+"/members/"+user):
			code, data = status, body
		case r.URL.Host == "apis.roblox.com" && r.Method == "GET":
			data = `{"value":{"Role":"Streamers"},"etag":"revision"}`
		case r.URL.Host == "apis.roblox.com" && r.Method == "PATCH":
			var w struct {
				Value map[string]any
				Etag  string
			}
			if json.NewDecoder(r.Body).Decode(&w) != nil || w.Value["Role"] != "" || w.Etag != "revision" {
				t.Fatal("bad revocation")
			}
			writes++
			if failWrite {
				code = 403
			}
		case strings.HasSuffix(r.URL.Path, ":publishMessage"):
			publishes++
		default:
			t.Fatal("unexpected route", r.URL.Path)
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	seed := func(id int64, g string) {
		expectedGuild = g
		before := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		_, err := s.Store.Update("1", id, func(v *Record, _ bool) {
			v.Role = "Streamers"
			v.TikTok.Username = "fixture"
			v.Live.Live = true
			v.Discord = DiscordState{ID: user, GuildID: g, JoinedAt: &before, InServer: true}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(id int64, wantErr bool) Record {
		t.Helper()
		if err := s.SyncMembership(context.Background(), "1", id); (err != nil) != wantErr {
			t.Fatalf("membership error %v", err)
		}
		v, _ := s.Store.Get("1", id)
		return v
	}
	seed(1, other)
	if check(1, false).Role == "" {
		t.Fatal("unrelated server")
	}
	seed(2, guild)
	s.QueueOnly = true
	check(2, false)
	s.QueueOnly = false
	body = `{"code":10004}`
	check(2, true)
	status = 403
	check(2, true)
	if writes != 0 {
		t.Fatal("unsafe revocation")
	}
	status, body = 404, `{"code":10007}`
	failWrite = true
	v := check(2, true)
	if v.LiveEligible() || v.Live.Live || !v.Discord.ReclaimRequired || v.Role == "" {
		t.Fatal("lost pending retry")
	}
	s.Store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	failWrite = false
	status, body = 200, joined
	v = check(2, false)
	if v.Role != "" || !v.Discord.InServer || !v.Discord.ReclaimRequired || len(v.History) == 0 {
		t.Fatal("rejoin restored access")
	}
	check(2, false)
	if _, err := s.SetRole(context.Background(), "1", 2, "Streamers", "test"); err == nil {
		t.Fatal("reclaim bypass")
	}
	in := Input{GuildID: guild, Discord: user, claimedAt: v.Discord.JoinedAt.Add(-time.Hour)}
	member := DiscordCheck{OK: true, JoinedAt: v.Discord.JoinedAt}
	if v.acceptsReclaim(in, member, true) {
		t.Fatal("stale claim accepted")
	}
	in.claimedAt = v.Discord.JoinedAt.Add(time.Hour)
	if !v.acceptsReclaim(in, member, true) {
		t.Fatal("fresh claim blocked")
	}
	in.Discord = other
	if v.acceptsReclaim(in, member, true) {
		t.Fatal("automatic account takeover")
	}
	seed(3, guild)
	if check(3, false).Role != "" {
		t.Fatal("missed quick rejoin")
	}
	seed(4, guild)
	status, body = 404, `{"code":10007}`
	if check(4, false).Role != "" {
		t.Fatal("leave did not revoke")
	}
	check(4, false)
	if writes != 4 || publishes != 3 {
		t.Fatal("unexpected writes or publishes", writes, publishes)
	}
}
