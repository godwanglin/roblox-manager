package warden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	d "github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"hihu-dashboard/internal/audit"
)

func roleFixture(t *testing.T) (*Bot, *[]string, *bool) {
	t.Helper()
	b, writes := testBot(t)
	al, err := audit.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.SetRoleAudit(al)
	base := b.s.Client.Transport
	privileged := false
	b.s.Client.Transport = transport(func(req *http.Request) (*http.Response, error) {
		path := req.URL.Path
		var body string
		switch {
		case strings.HasSuffix(path, "/emojis"):
			body = `[{"id":"123456789012345678","name":"blue","available":true}]`
		case strings.Contains(path, "/reactions/"):
			body = "[]"
			if req.Method == "GET" && strings.Contains(path, "blue:") {
				body = `[{"id":"123"}]`
			}
		case strings.HasSuffix(path, "/members/123"):
			body = `{"user":{"id":"123"},"roles":["red","unrelated"]}`
		case strings.HasSuffix(path, "/roles") && req.Method == "POST":
			var data map[string]any
			if json.NewDecoder(req.Body).Decode(&data) != nil || data["permissions"] != "0" || data["name"] != "Baru" {
				t.Fatal("unsafe role creation")
			}
			*writes = append(*writes, "create")
			body = `{"id":"new","name":"Baru"}`
		case strings.HasSuffix(path, "/roles"):
			perms := "0"
			if privileged {
				perms = "8"
			}
			body = fmt.Sprintf(`[{"id":"%s","permissions":"0"},{"id":"bot","permissions":"268435456","position":4},{"id":"red","permissions":"0","position":1},{"id":"blue","permissions":"%s","position":2},{"id":"admin","permissions":"8","position":1},{"id":"managed","managed":true,"position":1},{"id":"higher","position":5}]`, primary, perms)
		case strings.Contains(path, "/members/") && strings.Contains(path, "/roles/"):
			*writes = append(*writes, req.Method+" "+path[strings.Index(path, "/members/"):])
			body = "{}"
		case strings.HasSuffix(path, "/members/300000000000000001"):
			body = `{"user":{"id":"300000000000000001"},"roles":["bot"]}`
		case strings.Contains(path, "/members/u"):
			body = `{"user":{"id":"` + path[strings.LastIndex(path, "/")+1:] + `"},"roles":["red","unrelated"]}`
		default:
			return base.RoundTrip(req)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return b, writes, &privileged
}

func roleExample() RoleConfig {
	return RoleConfig{Link{first, true}, []RoleCard{{Title: "Warna", Color: "#abcdef", Buttons: []RoleButton{{"red", "Merah", "🔴"}, {"blue", "Biru", "<:blue:123456789012345678>"}}}}}
}

func TestCreateMemberRole(t *testing.T) {
	b, writes, _ := roleFixture(t)
	if _, err := b.CreateMemberRole(context.Background(), primary, "@everyone"); err == nil {
		t.Fatal("accepted reserved name")
	}
	r, err := b.CreateMemberRole(context.Background(), primary, " Baru ")
	if err != nil || r.ID != "new" || len(*writes) != 1 {
		t.Fatal(r, err)
	}
}

func TestRoleCardsPublishAndPause(t *testing.T) {
	b, writes, _ := roleFixture(t)
	ctx := context.Background()
	cfg := roleExample()
	cfg.Enabled = false
	if _, err := b.ChangeRoles(ctx, primary, 0, cfg); err != nil || len(*writes) > 0 {
		t.Fatalf("draft %v %v", err, *writes)
	}
	cfg.Enabled = true
	if _, err := b.ChangeRoles(ctx, primary, 0, cfg); !errors.Is(err, ErrStale) {
		t.Fatal("stale accepted")
	}
	if _, err := b.ChangeRoles(ctx, primary, 1, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ChangeRoles(ctx, primary, 2, cfg); err != nil {
		t.Fatal(err)
	}
	if err := b.loadState(); err != nil {
		t.Fatal(err)
	}
	if len(b.Apps(primary).RolePanel.Messages) != 1 || b.Apps(other).RolePanel != nil {
		t.Fatal("wrong persisted panel")
	}
	cfg.Enabled = false
	if _, err := b.ChangeRoles(ctx, primary, 3, cfg); err != nil {
		t.Fatal(err)
	}
	if len(*writes) != 3 || !strings.HasPrefix((*writes)[0], "POST ") || !strings.HasPrefix((*writes)[1], "PATCH ") || !strings.HasPrefix((*writes)[2], "DELETE ") {
		t.Fatal(*writes)
	}
}

func TestRoleClickIsolationAndPermissions(t *testing.T) {
	b, writes, privileged := roleFixture(t)
	ctx := context.Background()
	cfg := roleExample()
	roles, err := b.RoleOptions(ctx, primary)
	if err != nil || len(roles) != 2 {
		t.Fatal(roles, err)
	}
	result, err := b.ChangeRoles(ctx, primary, 0, cfg)
	if err != nil {
		t.Fatal(err)
	}
	msg := result.Apps.RolePanel.Messages[0]
	*writes = nil
	e := &d.MessageReaction{GuildID: primary, ChannelID: first, MessageID: msg, UserID: "123", Emoji: d.Emoji{Name: "blue", ID: "123456789012345678"}}
	*privileged = true
	b.roleReaction(e)
	*privileged = false
	e.ChannelID = second
	b.roleReaction(e)
	e.ChannelID = first
	e.MessageID = "old"
	b.roleReaction(e)
	e.MessageID = msg
	if len(*writes) != 0 {
		t.Fatal(*writes)
	}
	b.roleReaction(e)
	e.Emoji = d.Emoji{Name: "🔴"}
	b.roleReaction(e)
	if !slices.Equal(*writes, []string{"PUT /members/123/roles/blue", "DELETE /members/123/roles/red"}) {
		t.Fatal(*writes)
	}
}
func TestRoleCardBounds(t *testing.T) {
	cfg := roleExample()
	cfg.Cards[0].Buttons[0].Emoji = "<a:other:123456789012345678>"
	if cfg.validate(nil) == nil {
		t.Fatal("duplicate emoji ID")
	}
	cfg = roleExample()
	for i := 2; i < 20; i++ {
		cfg.Cards[0].Buttons = append(cfg.Cards[0].Buttons, RoleButton{fmt.Sprint(i), "Role", string(rune(0x1F600 + i))})
	}
	m := cfg.Cards[0].message()
	if cfg.validate(nil) != nil || len(m.Components) != 0 || !strings.Contains(m.Embeds[0].Description, "<@&red>") || len(m.AllowedMentions.Parse) != 0 {
		t.Fatal("invalid reaction card")
	}
	cfg.Cards[0].Buttons = append(cfg.Cards[0].Buttons, RoleButton{"extra", "Role", "⭐"})
	if cfg.validate(nil) == nil {
		t.Fatal("accepted overflow")
	}
}
