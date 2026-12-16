package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type directoryTransport func(*http.Request) (*http.Response, error)

func (f directoryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMembersEnabled(t *testing.T) {
	b := New(t.Name(), "")
	for _, tc := range []struct {
		flags int
		want  bool
	}{
		{0, false}, {1 << 13, false}, {1 << 14, true}, {1 << 15, true}, {1 << 18, false},
	} {
		b.http.Transport = directoryTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.Path != "/api/v10/applications/@me" {
				t.Fatal("unexpected request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"flags":%d}`, tc.flags)))}, nil
		})
		if got, err := b.MembersEnabled(t.Context()); err != nil || got != tc.want {
			t.Fatalf("wrong intent status for %d", tc.flags)
		}
	}
}

func TestGuildDirectoryRefresh(t *testing.T) {
	b := New(t.Name(), "")
	pages := 0
	joined := false
	b.http.Transport = directoryTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		body := `{"id":"100000000000000001"}`
		switch r.URL.Path {
		case "/api/v10/applications/@me":
		case "/api/v10/users/@me/guilds":
			pages++
			switch r.URL.Query().Get("after") {
			case "":
				var page []map[string]string
				for i := 1; i <= 200; i++ {
					page = append(page, map[string]string{"id": fmt.Sprintf("100000000000000%03d", i), "permissions": "1024"})
				}
				encoded, _ := json.Marshal(page)
				body = string(encoded)
			case "100000000000000200":
				body = "[]"
				if joined {
					body = `[{"id":"100000000000000201","permissions":"1040"}]`
				}
			default:
				t.Fatal("wrong cursor")
			}
		default:
			t.Fatal("unexpected route")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := context.Background()
	directory, problem := b.Guilds(ctx, false)
	if problem != nil || len(directory.Guilds) != 200 || directory.Guilds[0].CanManage || directory.InviteURL != "https://discord.com/oauth2/authorize?client_id=100000000000000001&scope=bot&permissions=1040&integration_type=0" {
		t.Fatal("unexpected initial directory")
	}
	joined = true
	if _, problem := b.LookupGuild(ctx, "100000000000000201", false); problem == nil || pages != 2 {
		t.Fatal("expected cached directory")
	}
	if g, problem := b.LookupGuild(ctx, "100000000000000201", true); problem != nil || !g.CanManage || pages != 4 {
		t.Fatal("new guild missing")
	}
	joined = false
	if _, problem := b.LookupGuild(ctx, "100000000000000201", true); problem == nil {
		t.Fatal("removed guild still accessible")
	}
}

func TestLeaveGuild(t *testing.T) {
	b := New(t.Name(), "")
	calls := 0
	b.http.Transport = directoryTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "DELETE" || r.URL.Path != "/api/v10/users/@me/guilds/123456789012345678" {
			t.Fatal("wrong target")
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	if b.LeaveGuild(t.Context(), "../bad") == nil {
		t.Fatal("invalid guild accepted")
	}
	if err := b.LeaveGuild(t.Context(), "123456789012345678"); err != nil || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestGuildMemberMissingServer(t *testing.T) {
	b := New(t.Name(), "")
	for _, tc := range []struct {
		body    string
		missing bool
	}{
		{`{"code":10007,"message":"Unknown Member"}`, true},
		{`{"code":10013,"message":"Unknown User"}`, true},
		{`{"code":10004,"message":"Unknown Guild"}`, false},
		{`not json`, false},
	} {
		b.http.Transport = directoryTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/v10/guilds/123456789012345678/members/223456789012345678" {
				t.Fatal("wrong member lookup")
			}
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		m, err := b.FindMemberIn(t.Context(), "123456789012345678", "223456789012345678")
		if m != nil || (err == nil) != tc.missing {
			t.Fatalf("%s: member=%v err=%v", tc.body, m, err)
		}
	}
}
