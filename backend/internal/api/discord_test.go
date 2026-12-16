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

type mockDiscord func(*http.Request) (*http.Response, error)

func (f mockDiscord) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDiscordPreviewAccess(t *testing.T) {
	cfg := &config.Config{Token: t.Name()}
	handler := New(cfg, nil, nil, nil, nil, log.New(io.Discard, "", 0)).DiscordPreview()
	for _, tc := range []struct {
		method, path string
		auth         bool
		want         int
	}{
		{"GET", "/api/discord/guilds", false, 401},
		{"DELETE", "/api/discord/guilds/123/bots/warden", false, 401},
		{"DELETE", "/api/discord/guilds/123/bots/music", true, 428},
		{"GET", "/api/discord/channels", false, 401},
		{"GET", "/api/discord/apps", false, 401},
		{"PUT", "/api/discord/apps/live", false, 401},
		{"PUT", "/api/discord/apps/claim", true, 428},
		{"POST", "/api/discord/apps/welcome/test", false, 401},
		{"POST", "/api/discord/apps/goodbye/test", true, 428},
		{"POST", "/api/discord/apps/boosters/test", true, 428},
		{"PUT", "/api/discord/apps/boosters", true, 428},
		{"POST", "/api/discord/apps/live/test", true, 400},
		{"GET", "/api/key", true, 200},
		{"POST", "/api/discord/channels", false, 401},
		{"PUT", "/api/discord/channels/1", false, 401},
		{"DELETE", "/api/discord/channels/1", false, 401},
		{"POST", "/api/streamers/bot/setup", true, 405},
		{"GET", "/api/audit", true, 405},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:5189"+tc.path, nil)
		if tc.want != 428 {
			r.Header.Set("X-Confirm", "yes")
		}
		if tc.auth {
			r.Header.Set("Authorization", "Bearer "+cfg.Token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestDiscordChannels(t *testing.T) {
	const guild = "100000000000000001"
	const parent = "100000000000000002"
	al, err := audit.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Token: t.Name(), DataDir: t.TempDir()}
	s := New(cfg, nil, nil, nil, al, log.New(io.Discard, "", 0))
	s.SetStreamers(&streamers.Service{Bot: discord.New(t.Name())})
	handler := s.Handler()
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	writes := 0
	http.DefaultTransport = mockDiscord(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "discord.com" {
			t.Fatal("unexpected host")
		}
		body := `{"name":"HIHU Lokal"}`
		status := 200
		if r.URL.Path == "/api/v10/applications/@me" {
			body = `{"id":"100000000000000009"}`
		} else if r.URL.Path == "/api/v10/users/@me/guilds" {
			body = `[{"id":"100000000000000001","name":"HIHU Lokal","permissions":"1040"},{"id":"100000000000000004","name":"Baca","permissions":"1024"},{"id":"100000000000000005","name":"Lain","permissions":"8"}]`
		} else if r.URL.Path == "/api/v10/guilds/100000000000000005/channels" {
			if r.Method == "POST" {
				writes++
				body = `{"id":"100000000000000007","type":4,"name":"Komunitas"}`
			} else {
				body = "[]"
			}
		} else if r.URL.Path == "/api/v10/guilds/"+guild+"/channels" {
			body = `[{"id":"100000000000000002","name":"Komunitas","type":4}]`
			if r.Method == "POST" {
				writes++
				var c discord.Channel
				if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
					t.Fatal(err)
				}
				if c.Name == "ditolak" {
					status = 403
					body = "internal diagnostics"
				} else {
					if c.Name != "「💬」general-chat" || c.Parent != parent || c.Type != 0 {
						t.Fatalf("unexpected channel: %+v", c)
					}
					body = `{"name":"「💬」general-chat","type":0,"id":"100000000000000003","parent_id":"100000000000000002"}`
					status = 201
				}
			}
		} else {
			t.Fatal("unexpected route")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	call := func(method, body string, auth, confirm bool, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/discord/channels?guildId=100000000000000001", strings.NewReader(body))
		if auth {
			req.Header.Set("Authorization", "Bearer "+cfg.Token)
		}
		if confirm {
			req.Header.Set("X-Confirm", "yes")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		return w.Body.String()
	}
	if !strings.Contains(call("GET", "", true, false, 200), "HIHU Lokal") {
		t.Fatal("server name missing")
	}
	valid := `{"guildId":"100000000000000001","type":0,"name":"「💬」General Chat","parent_id":"100000000000000002"}`
	call("POST", valid, false, true, 401)
	call("POST", valid, true, false, 428)
	call("POST", strings.Replace(valid, guild, parent, 1), true, true, 400)
	call("POST", strings.Replace(valid, parent, guild, 1), true, true, 400)
	call("POST", `{"guildId":"100000000000000001","type":4,"name":"komunitas"}`, true, true, 409)
	call("POST", strings.Replace(valid, "General Chat", strings.Repeat("a", 98), 1), true, true, 400)
	call("POST", valid, true, true, 201)
	events, err := al.Recent(1)
	if err != nil || len(events) != 1 || !strings.Contains(string(events[0]), `"before":null`) || !strings.Contains(string(events[0]), `"ok":true`) {
		t.Fatal("missing creation audit")
	}
	if strings.Contains(call("POST", `{"guildId":"100000000000000001","type":2,"name":"ditolak"}`, true, true, 403), "diagnostics") {
		t.Fatal("upstream error exposed")
	}
	if writes != 2 {
		t.Fatalf("got %d posts", writes)
	}
	call("POST", strings.Replace(valid, guild, "100000000000000004", 1), true, true, 403)
	call("POST", `{"guildId":"100000000000000005","type":4,"name":"Komunitas"}`, true, true, 201)
	events, err = al.Recent(1)
	if writes != 3 || err != nil || len(events) != 1 || !strings.Contains(string(events[0]), `"target":"100000000000000005"`) {
		t.Fatal("wrong destination for multi-guild creation")
	}
	for path, want := range map[string]string{
		"/api/discord/apps?guildId=100000000000000005":     `"online":false`,
		"/api/discord/guilds":                              "client_id=100000000000000009",
		"/api/discord/channels?guildId=100000000000000005": "Lain",
		"/api/discord/channels?guildId=100000000000000001": "HIHU Lokal",
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("unexpected response for %s", path)
		}
	}
	req := httptest.NewRequest("GET", "/api/discord/channels", nil)
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Fatalf("missing server returned %d", w.Code)
	}
}

func TestAppWriteGuards(t *testing.T) {
	cfg := &config.Config{Token: t.Name()}
	s := New(cfg, nil, nil, nil, nil, log.New(io.Discard, "", 0))
	s.SetStreamers(&streamers.Service{Bot: discord.New(t.Name())})
	h := s.Handler()
	valid := `{"guildId":"100000000000000001","channelId":"200000000000000001","enabled":true,"revision":0}`
	for _, tc := range []struct {
		app, body     string
		auth, confirm bool
		want          int
	}{
		{"claim", valid, false, true, 401},
		{"claim", valid, true, false, 428},
		{"live", valid, true, false, 428},
		{"unknown", valid, true, true, 400},
		{"claim", strings.Replace(valid, "200000000000000001", "", 1), true, true, 400},
		{"live", valid, true, true, 503},
	} {
		req := httptest.NewRequest("PUT", "/api/discord/apps/"+tc.app, strings.NewReader(tc.body))
		if tc.auth {
			req.Header.Set("Authorization", "Bearer "+cfg.Token)
		}
		if tc.confirm {
			req.Header.Set("X-Confirm", "yes")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: got %d want %d", tc.app, w.Code, tc.want)
		}
	}
}
