package api

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/streamers"
)

func TestDiscordChannelChanges(t *testing.T) {
	const guild = "100000000000000001"
	const channel = "200000000000000001"
	const category = "300000000000000001"
	cfg := &config.Config{Token: t.Name(), DataDir: t.TempDir(), DiscordGuildID: guild}
	al, err := audit.New(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, nil, nil, nil, al, log.New(io.Discard, "", 0))
	s.SetStreamers(&streamers.Service{Bot: discord.New(t.Name(), guild)})
	h := s.DiscordPreview()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var writes []string
	http.DefaultTransport = mockDiscord(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/v10/users/@me":
			body = `{"id":"500000000000000001"}`
		case "/api/v10/applications/@me":
			body = `{"id":"500000000000000001"}`
		case "/api/v10/users/@me/guilds":
			body = `[{"id":"100000000000000001","permissions":"1040"}]`
		case "/api/v10/guilds/" + guild + "/channels":
			body = `[{"id":"200000000000000001","type":0,"name":"awal","parent_id":"300000000000000001"},{"id":"300000000000000001","type":4,"name":"Utama"}]`
		case "/api/v10/channels/" + channel:
			writes = append(writes, r.Method)
			if r.Method == "PATCH" {
				var fields map[string]any
				if json.NewDecoder(r.Body).Decode(&fields) != nil {
					t.Fatal("invalid patch")
				}
				if rules, ok := fields["permission_overwrites"].([]any); ok {
					if len(fields) != 1 || len(rules) != 2 {
						t.Fatal("access patch modified extra fields")
					}
				} else if len(fields) != 2 || fields["name"] != "nama-baru" || fields["parent_id"] != nil {
					t.Fatal("wrong patch")
				}
			}
			body = `{"id":"200000000000000001","type":0,"name":"nama-baru"}`
		default:
			t.Fatal("unexpected route")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	call := func(method, id, body string, confirm bool, want int) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/discord/channels/"+id, strings.NewReader(body))
		req.Host = "127.0.0.1:5189"
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		if confirm {
			req.Header.Set("X-Confirm", "yes")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
	}
	before := `{"guildId":"100000000000000001","before":{"name":"awal","parent_id":"300000000000000001"}}`
	update := strings.TrimSuffix(before, "}") + `,"name":"Nama Baru","parent_id":""}`
	call("DELETE", channel, before, false, 428)
	call("PUT", channel, update, false, 428)
	call("PUT", channel, strings.Replace(update, "awal", "lama", 1), true, 409)
	list, problem := s.streamers.Bot.Channels(t.Context(), guild)
	if problem != nil || len(list) == 0 {
		t.Fatal("missing channels")
	}
	access := strings.TrimSuffix(before, "}}") + `,"accessVersion":"` + list[0].AccessVersion + `"},"name":"awal","parent_id":"300000000000000001","access":"readonly"}`
	call("PUT", channel, strings.Replace(access, list[0].AccessVersion, "stale", 1), true, 409)
	call("PUT", channel, access, true, 200)
	call("DELETE", "400000000000000001", before, true, 400)
	call("DELETE", category, `{"guildId":"100000000000000001","before":{"name":"Utama","parent_id":""}}`, true, 409)
	call("PUT", channel, update, true, 200)
	call("DELETE", channel, before, true, 200)
	if strings.Join(writes, ",") != "PATCH,PATCH,DELETE" {
		t.Fatal("unexpected upstream writes")
	}
	events, err := al.Recent(2)
	if err != nil || len(events) != 2 {
		t.Fatal("missing audit events")
	}
	for _, e := range events {
		var event audit.Event
		if json.Unmarshal(e, &event) != nil || !event.OK || !strings.Contains(string(event.Before), `"name":"awal"`) {
			t.Fatal("missing previous value")
		}
	}
}
