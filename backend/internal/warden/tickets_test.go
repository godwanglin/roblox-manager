package warden

import (
	"context"
	"encoding/json"
	d "github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDailyTicketLimit(t *testing.T) {
	reset := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	now := reset.Add(-time.Second)
	book := TicketBook{Items: []Ticket{
		{Owner: "a", Opened: reset.Add(-24 * time.Hour).Unix(), Closed: now.Unix()},
		{Owner: "b", Opened: now.Unix()},
		{Owner: "a", Opened: now.Unix(), Closed: now.Unix()},
	}}
	if book.dailyTicketLimit("a", TicketConfig{}, now) != "" || book.dailyTicketLimit("a", TicketConfig{DailyLimit: 2}, now) == "" {
		t.Fatal("wrong per-user count or custom limit")
	}
	book.Items = append(book.Items, Ticket{Owner: "a", Opened: now.Unix()})
	if book.dailyTicketLimit("a", TicketConfig{}, now) == "" || book.dailyTicketLimit("a", TicketConfig{}, reset) != "" {
		t.Fatal("expected fourth ticket blocked until midnight WIB")
	}
}

func TestTicketLifecycle(t *testing.T) {
	b, _, _ := roleFixture(t)
	ctx := context.Background()
	cfg := &TicketConfig{StaffID: other, CategoryName: "SUPPORT TICKETS", Limit: 1, MoveChannel: first}
	p := &HelpPanel{RoleID: other, Minutes: 5, Messages: map[string]string{first: "panel"}, Tickets: cfg}
	if err := b.persist(primary, Apps{Help: p}, ""); err != nil {
		t.Fatal(err)
	}
	owner := &d.Member{User: &d.User{ID: "500000000000000001"}}
	staff := &d.Member{User: &d.User{ID: "500000000000000002"}, Roles: []string{other}}
	created, moved, deleted := 0, false, false
	failRead := true
	const post = "400000000000000001"
	b.s.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		path := req.URL.Path
		body := "{}"
		switch {
		case strings.HasSuffix(path, "/guilds/"+primary+"/channels"):
			var ch d.GuildChannelCreateData
			if json.NewDecoder(req.Body).Decode(&ch) != nil {
				t.Fatal("invalid channel body")
			}
			created++
			if ch.PermissionOverwrites[0].Deny&d.PermissionViewChannel == 0 || ch.PermissionOverwrites[1].ID != other {
				t.Fatal("not private")
			}
			if created == 1 {
				if ch.Type != 4 || ch.Name != cfg.CategoryName {
					t.Fatal("missing category")
				}
				body = `{"id":"` + second + `"}`
			} else {
				if ch.ParentID != second || !strings.Contains(ch.Name, "0001") || len(ch.PermissionOverwrites) != 4 || ch.PermissionOverwrites[3].ID != owner.User.ID {
					t.Fatal("ticket ACL")
				}
				body = `{"id":"` + third + `"}`
			}
		case strings.HasSuffix(path, "/channels/"+first):
			if req.Method == "PATCH" {
				moved = true
			}
			body = `{"id":"` + first + `","guild_id":"` + primary + `"}`
		case strings.HasSuffix(path, "/channels/"+third):
			if req.Method == "DELETE" {
				deleted = true
			}
			body = `{"id":"` + third + `","guild_id":"` + primary + `","type":0}`
		case strings.HasSuffix(path, "/channels/"+third+"/messages"):
			if req.Method == "GET" {
				body = "[]"
				if !failRead {
					body = `[{"id":"456","content":"reply","author":{"id":"123","username":"staff"}},{"id":"` + post + `","content":"reason","author":{"id":"321","username":"bot"}}]`
				}
			} else {
				var sent struct {
					Content string
					Allowed d.MessageAllowedMentions `json:"allowed_mentions"`
				}
				if json.NewDecoder(req.Body).Decode(&sent) != nil {
					t.Fatal("bad notice")
				}
				if strings.Contains(sent.Content, "meminta bantuan") && (len(sent.Allowed.Roles) != 1 || sent.Allowed.Roles[0] != other) {
					t.Fatal("unexpected mentions")
				}
				body = `{"id":"` + post + `"}`
			}
		default:
			t.Fatal("unexpected request", path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	submit := func(name string) string {
		return b.openTicket(ctx, primary, first, "panel", other, owner, name, "butuh bantuan")
	}
	if !strings.Contains(submit("bad name"), "Periksa") || created != 0 {
		t.Fatal("invalid username accepted")
	}
	if got := submit("Test_123"); !strings.Contains(got, third) || created != 2 || !moved {
		t.Fatal(got)
	}
	if !strings.Contains(submit("Test_123"), "Batas") {
		t.Fatal("duplicate")
	}
	act := func(action string, m *d.Member) error { return b.ticketAction(ctx, primary, third, post, action, m) }
	if act("claim", owner) == nil || act("close", owner) == nil {
		t.Fatal("unauthorized")
	}
	if err := act("claim", staff); err != nil {
		t.Fatal(err)
	}
	if act("claim", staff) == nil {
		t.Fatal("double claim")
	}
	if act("close", staff) == nil || deleted {
		t.Fatal("deleted without transcript")
	}
	failRead = false
	if err := act("close", staff); err != nil || !deleted {
		t.Fatal(err)
	}
	book, lines, err := b.TicketHistory(primary, third)
	if err != nil || len(lines) != 2 || lines[0].Text != "reason" || book.Items[0].ClosedBy != staff.User.ID || book.Category != second {
		t.Fatal("bad transcript", err)
	}
	if !strings.Contains(submit("Test_123"), "lagi") {
		t.Fatal("cooldown")
	}
	if _, _, err = b.TicketHistory(other, third); err == nil {
		t.Fatal("cross-server read")
	}
}

func TestDashboardTicketReply(t *testing.T) {
	b, _, _ := roleFixture(t)
	b.setStatus(func(s *Status) { s.Connected = true })
	ctx := context.Background()
	item := Ticket{Number: 1, Channel: first, Owner: second, Staff: third}
	save := func() {
		if err := b.saveBook(primary, TicketBook{Items: []Ticket{item}}); err != nil {
			t.Fatal(err)
		}
	}
	save()
	exposed := false
	sends := 0
	b.s.Client.Transport = transport(func(req *http.Request) (*http.Response, error) {
		body := "{}"
		switch {
		case strings.HasSuffix(req.URL.Path, "/channels/"+first):
			rules := ticketRules(primary, third, b.s.State.User.ID, second)
			if exposed {
				rules[0].Deny = 0
			}
			data, _ := json.Marshal(d.Channel{ID: first, GuildID: primary, PermissionOverwrites: rules})
			body = string(data)
		case strings.HasSuffix(req.URL.Path, "/channels/"+first+"/messages"):
			if req.Method == "GET" {
				body = `[{"id":"2","author":{"id":"123","username":"user"},"content":"second"},{"id":"1","author":{"id":"123","username":"user"},"content":"first"}]`
			} else {
				var data struct {
					Content  string
					Mentions *d.MessageAllowedMentions `json:"allowed_mentions"`
				}
				if json.NewDecoder(req.Body).Decode(&data) != nil || data.Mentions == nil || len(data.Mentions.Parse) != 0 || len(data.Mentions.Users) != 0 || len(data.Mentions.Roles) != 0 {
					t.Fatal("invalid reply")
				}
				if sends == 0 && data.Content != "Tiket ditangani oleh <@"+b.s.State.User.ID+">." {
					t.Fatal("missing bot mention")
				}
				if sends == 1 && !strings.HasPrefix(data.Content, "**Tim bantuan**") {
					t.Fatal("invalid reply prefix")
				}
				sends++
				body = `{"id":"3"}`
			}
		default:
			t.Fatal("unexpected route")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	lines, err := b.TicketChat(ctx, primary, first)
	if err != nil || len(lines) != 2 || lines[0].Text != "first" {
		t.Fatal(lines, err)
	}
	if b.ReplyTicket(ctx, primary, first, "test") == nil {
		t.Fatal("unclaimed")
	}
	if err = b.DashboardTicket(ctx, primary, first, "claim"); err != nil {
		t.Fatal(err)
	}
	if err = b.ReplyTicket(ctx, primary, first, "@everyone <@123>"); err != nil {
		t.Fatal(err)
	}
	exposed = true
	if b.ReplyTicket(ctx, primary, first, "test") == nil {
		t.Fatal("public")
	}
	exposed = false
	if b.ReplyTicket(ctx, other, first, "test") == nil {
		t.Fatal("wrong guild")
	}
	item.Closed = 1
	save()
	if b.ReplyTicket(ctx, primary, first, "test") == nil || sends != 2 {
		t.Fatal("closed")
	}
}
