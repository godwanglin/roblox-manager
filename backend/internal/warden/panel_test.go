package warden

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	d "github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/streamers"
)

func TestRegistrationPanelHint(t *testing.T) {
	b, _ := testBot(t)
	p := PanelConfig{Link: Link{ChannelID: first, Enabled: true}, MessageID: second, PanelOptions: PanelOptions{Command: true}}
	b.st.Guilds[primary] = Apps{Panel: p}
	mention := "<#" + first + ">"
	pending := b.registrationPanelHint(primary, false)
	approved := b.registrationPanelHint(primary, true)
	if !strings.Contains(pending, mention) || !strings.Contains(pending, "Setelah disetujui") || !strings.Contains(approved, mention) || !strings.Contains(approved, "**/panel**") {
		t.Fatal("missing channel mention or incorrect approval instructions")
	}
	p.Command = false
	b.st.Guilds[primary] = Apps{Panel: p}
	if strings.Contains(b.registrationPanelHint(primary, true), "**/panel**") {
		t.Fatal("disabled command advertised")
	}
	p.Enabled = false
	b.st.Guilds[primary] = Apps{Panel: p}
	if b.registrationPanelHint(primary, true) != "" || b.registrationPanelHint(other, true) != "" {
		t.Fatal("inactive or unrelated guild linked")
	}
}

func TestPanelSettingsLifecycle(t *testing.T) {
	b, writes := testBot(t)
	b.setStatus(func(s *Status) { s.Connected = true })
	base := b.s.Client.Transport
	command := false
	b.s.Client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		path := r.URL.Path
		body := ""
		switch {
		case strings.Contains(path, "/commands"):
			cmd := `{"id":"400000000000000002","type":1,"name":"panel","default_member_permissions":"8"}`
			switch r.Method {
			case "GET":
				body = "[]"
				if command {
					body = "[" + cmd + "]"
				}
			case "POST":
				command = true
				body = cmd
			case "DELETE":
				command = false
				body = "{}"
			}
		case strings.HasSuffix(path, "/messages") && r.Method == "GET":
			body = "[]"
		case strings.HasSuffix(path, "/roles"):
			body = `[{"id":"` + second + `"}]`
		default:
			return base.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := context.Background()
	opts := PanelOptions{Seconds: 60, AdminOnly: true, Command: true}
	link := Link{first, true}
	if _, err := b.ChangePanel(ctx, primary, Link{third, true}, opts, 0); err == nil {
		t.Fatal("foreign channel")
	}
	if _, err := b.ChangePanel(ctx, primary, link, PanelOptions{RoleID: third, Seconds: 60}, 0); err == nil {
		t.Fatal("foreign role")
	}
	if _, err := b.ChangePanel(ctx, primary, link, PanelOptions{Seconds: 301, AdminOnly: true}, 0); err == nil {
		t.Fatal("invalid lifetime")
	}
	save := func(link Link, o PanelOptions, rev uint64) PanelConfig {
		t.Helper()
		result, err := b.ChangePanel(ctx, primary, link, o, rev)
		if err != nil {
			t.Fatal(err)
		}
		disk, err := ReadApps(filepath.Dir(b.statePath), primary)
		if err != nil || disk.Panel != result.Apps.Panel || disk.Revision != rev+1 || b.PanelEnabled(other) {
			t.Fatal("incorrect persisted state")
		}
		return disk.Panel
	}
	p := save(link, opts, 0)
	if !command || p.MessageID == "" || !b.PanelEnabled(primary) {
		t.Fatal("not active")
	}
	if _, err := b.ChangePanel(ctx, primary, link, opts, 0); !errors.Is(err, ErrStale) {
		t.Fatal("stale accepted")
	}
	if save(link, opts, 1).MessageID != p.MessageID || len(*writes) != 2 || !strings.HasPrefix((*writes)[1], "PATCH") {
		t.Fatal("duplicate card")
	}
	paused := save(Link{first, false}, PanelOptions{}, 2)
	if command || paused.Enabled || paused.MessageID != p.MessageID {
		t.Fatal("pause")
	}
	resumed := save(link, PanelOptions{Seconds: 90, RoleID: second}, 3)
	if command || !resumed.Enabled || resumed.Seconds != 90 || resumed.RoleID != second {
		t.Fatal("resume")
	}
	if save(Link{}, PanelOptions{}, 4) != (PanelConfig{}) || b.PanelEnabled(primary) {
		t.Fatal("disconnect")
	}
}

func TestPanelPrivateLogin(t *testing.T) {
	b, _ := testBot(t)
	dir := t.TempDir()
	q, err := streamers.OpenRequests(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{StreamerGuild: primary, StreamerUniverse: "1", PanelSecret: strings.Repeat("a", 32)}
	b.cfg = cfg
	b.svc = streamers.NewService(b.svc.Store, q, b.svc.Settings, cfg, nil, nil, nil, nil, b.logger)
	req, err := q.Add(streamers.Request{GuildID: primary, Universe: "1", DiscordID: first, UserID: 55, TikTok: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.Decide("1", req.ID, streamers.ReqApproved, "Streamers", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err = b.svc.Store.Update("1", 55, func(r *streamers.Record, _ bool) {
		r.Discord = streamers.DiscordState{ID: first, GuildID: primary, InServer: true}
		r.TikTok.Username = "test"
		r.Role = "Streamers"
		r.Name = "Example"
	}); err != nil {
		t.Fatal(err)
	}
	saved := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = saved })
	p := PanelConfig{Link: Link{ChannelID: first, Enabled: true}, PanelOptions: PanelOptions{RoleID: second, Seconds: 90, Command: true}, MessageID: third, CommandID: primary}
	b.svc.PanelEnabled = b.PanelEnabled
	b.st.Guilds[primary] = Apps{Panel: p, Claim: Link{ChannelID: third, Enabled: true}}
	hits, private, links, hints, normal, missing := 0, 0, 0, 0, 0, 0
	resp := func(body string) *http.Response {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	}
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		hits++
		if hits == 3 {
			r := resp("{}")
			r.StatusCode = 409
			return r, nil
		}
		var input struct {
			Approved bool
			Guild    string
			Discord  string
			Roblox   int64
			Claim    string
			Seconds  int
		}
		if r.URL.String() != "http://127.0.0.1:18787/api/warden/ticket" || r.Header.Get("X-Confirm") != "yes" || r.Header.Get("Authorization") != "Bearer "+cfg.PanelSecret ||
			json.NewDecoder(r.Body).Decode(&input) != nil || !input.Approved || input.Guild != primary || input.Discord != first || input.Roblox != 55 || input.Claim != req.ID || input.Seconds != 90 {
			t.Fatal("invalid panel request")
		}
		return resp(`{"ticket":"` + strings.Repeat("b", 64) + `"}`), nil
	})
	b.s.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		if r.Method == "POST" {
			var deferred struct{ Data struct{ Flags int } }
			if json.Unmarshal(raw, &deferred) != nil || deferred.Data.Flags != 64 {
				t.Fatal("public panel response")
			}
			private++
		} else if r.Method == "PATCH" {
			var reply struct{ Content string }
			if json.Unmarshal(raw, &reply) != nil {
				t.Fatal("invalid reply")
			}
			if strings.Contains(reply.Content, "Role akses") || strings.Contains(reply.Content, "Klaim ulang") {
				missing++
			}
			if strings.Contains(reply.Content, "login biasa") && strings.Contains(string(raw), "https://streamer.devnuby.id/login") {
				normal++
			}
			if strings.Contains(reply.Content, "<#"+third+">") {
				hints++
			}
			if strings.Contains(string(raw), "https://streamer.devnuby.id/login#ticket=") {
				links++
			}
		}
		return resp("{}"), nil
	})}
	i := &d.InteractionCreate{Interaction: &d.Interaction{ID: primary, GuildID: primary, ChannelID: first, Message: &d.Message{ID: third}, Member: &d.Member{User: &d.User{ID: first}, Roles: []string{second}}, Type: d.InteractionApplicationCommand, Data: d.ApplicationCommandInteractionData{ID: primary, Name: "panel"}}}
	b.panelInteraction(i, p)
	i.Type = d.InteractionMessageComponent
	i.Data = d.MessageComponentInteractionData{CustomID: panelButton}
	b.panelInteraction(i, p)
	b.panelInteraction(i, p)
	i.Member.Roles = nil
	b.panelInteraction(i, p)
	i.Member.Roles = []string{second}
	i.GuildID = other
	b.panelInteraction(i, b.Apps(other).Panel)
	i.GuildID = primary
	if _, err = b.svc.Store.Update("1", 55, func(r *streamers.Record, _ bool) { r.Discord.ReclaimRequired = true }); err != nil {
		t.Fatal(err)
	}
	b.panelInteraction(i, p)
	if hits != 3 || normal != 1 || links != 2 || private != 6 || hints != 0 || missing != 2 {
		t.Fatal("panel permissions or response", hits, links, private)
	}
}
