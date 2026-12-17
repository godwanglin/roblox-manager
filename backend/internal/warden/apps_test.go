package warden

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/streamers"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	primary = "100000000000000001"
	other   = "100000000000000002"
	first   = "200000000000000001"
	second  = "200000000000000002"
	third   = "200000000000000003"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testBot(t *testing.T) (*Bot, *[]string) {
	t.Helper()
	dir := t.TempDir()
	s, err := discordgo.New("")
	if err != nil {
		t.Fatal(err)
	}
	s.State.User = &discordgo.User{ID: "300000000000000001"}
	settings, err := streamers.OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := streamers.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &Bot{cfg: &config.Config{}, s: s, statePath: filepath.Join(dir, "discord_state.json"), svc: &streamers.Service{Settings: settings, Store: store}, logger: log.New(io.Discard, "", 0)}
	if err := b.loadState(); err != nil {
		t.Fatal(err)
	}
	var writes []string
	s.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v9")
		if i := strings.Index(path, "/channels/"); i >= 0 {
			path = path[i:]
		} else if i := strings.Index(path, "/guilds/"); i >= 0 {
			path = path[i:]
		}
		var body string
		switch {
		case strings.Contains(path, "/messages"):
			writes = append(writes, r.Method+" "+path)
			body = `{"id":"400000000000000001"}`
		case strings.Contains(path, "/members/"):
			body = `{"roles":[],"user":{"id":"300000000000000001"}}`
		case strings.HasPrefix(path, "/guilds/"):
			guild := strings.TrimPrefix(path, "/guilds/")
			body = `{"id":"` + guild + `","roles":[{"id":"` + guild + `","permissions":"8"}]}`
		case strings.HasPrefix(path, "/channels/"):
			id := strings.TrimPrefix(path, "/channels/")
			guild := primary
			if id == third {
				guild = other
			}
			body = `{"id":"` + id + `","guild_id":"` + guild + `","type":0,"name":"test"}`
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return b, &writes
}

func TestSavedStateAndIndependentLinks(t *testing.T) {
	b, writes := testBot(t)
	legacy := state{Guilds: map[string]Apps{primary: {Claim: Link{first, true}, MessageID: "400000000000000001", Live: Link{second, true}}}}
	raw, _ := json.Marshal(legacy)
	if err := os.WriteFile(b.statePath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	b.st = state{}
	if err := b.loadState(); err != nil {
		t.Fatal(err)
	}
	before := b.Apps(primary)
	if !before.accepts(first) || before.accepts(second) || before.Live.active() != second || b.Apps(other) != (Apps{}) {
		t.Fatal("legacy links not isolated")
	}
	ctx := context.Background()
	if _, err := b.Change(ctx, other, "claim", Link{first, true}, 0); err == nil || len(*writes) != 0 {
		t.Fatal("cross-guild channel accepted")
	}
	if _, err := b.Change(ctx, other, "claim", Link{third, true}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Change(ctx, other, "live", Link{third, true}, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Change(ctx, other, "live", Link{}, 1); !errors.Is(err, ErrStale) {
		t.Fatal("stale write accepted")
	}
	if _, err := b.Change(ctx, other, "claim", Link{third, false}, 2); err != nil {
		t.Fatal(err)
	}
	if b.Apps(other).accepts(third) || b.Apps(other).Live.active() != third {
		t.Fatal("pause affected other feature")
	}
	if _, err := b.Change(ctx, other, "claim", Link{third, true}, 3); err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.Join(*writes, " "), "POST") != 1 {
		t.Fatal("duplicate panel")
	}
	if _, err := b.Change(ctx, primary, "claim", Link{second, true}, 0); err != nil {
		t.Fatal(err)
	}
	if b.Apps(primary).accepts(first) || !b.Apps(primary).accepts(second) {
		t.Fatal("stale button still active")
	}
	if _, err := b.Change(ctx, primary, "claim", Link{}, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Change(ctx, primary, "live", Link{}, 2); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(b.statePath)
	for _, g := range []string{primary, other} {
		saved, err := ReadApps(dir, g)
		if err != nil || saved != b.Apps(g) {
			t.Fatal("lost links on restart")
		}
	}
	if b.Apps(primary).Claim.ChannelID != "" || b.Apps(other).Live.active() != third {
		t.Fatal("unlink affected other guild")
	}
}

func TestLiveDestinations(t *testing.T) {
	b, writes := testBot(t)
	b.st.Guilds[primary] = Apps{Live: Link{first, true}}
	b.st.Guilds[other] = Apps{Live: Link{third, true}}
	rec := streamers.Record{UserID: 1, Name: "Test"}
	rec.Discord.ID = "123"
	rec.TikTok.Username = "test"
	rec.Role = "Streamers"
	if _, err := b.svc.Store.Update("1", 1, func(v *streamers.Record, _ bool) { *v = rec }); err != nil {
		t.Fatal(err)
	}
	if b.forGuild(rec, other).Discord.ID != "" {
		t.Fatal("cross-guild mention")
	}
	info := streamers.LiveInfo{Live: true, RoomID: "test-room"}
	b.applyLive("1", rec, info)
	saved, _ := b.svc.Store.Get("1", 1)
	if len(saved.Live.Announcements) != 2 || len(*writes) != 2 {
		t.Fatal("expected one message per guild")
	}
	b.applyLive("1", saved, info)
	if len(*writes) != 2 {
		t.Fatal("duplicate notification")
	}
	b.applyLive("1", saved, streamers.LiveInfo{})
	if len(*writes) != 4 || !strings.HasPrefix((*writes)[3], "PATCH") {
		t.Fatal("missing end edits")
	}
	if _, err := b.svc.Store.Update("1", 1, func(v *streamers.Record, _ bool) { v.Discord.ReclaimRequired = true }); err != nil {
		t.Fatal(err)
	}
	b.applyLive("1", saved, streamers.LiveInfo{Live: true, RoomID: "late-room"})
	if len(*writes) != 4 {
		t.Fatal("sent a stale LIVE notification after departure")
	}
}

func TestPersistenceFailureKeepsPreviousLinks(t *testing.T) {
	b, _ := testBot(t)
	b.statePath = filepath.Join(t.TempDir(), "missing", "state.json")
	if _, err := b.Change(context.Background(), primary, "live", Link{second, true}, 0); err == nil || b.Apps(primary) != (Apps{}) {
		t.Fatal("failed save changed state")
	}
}
