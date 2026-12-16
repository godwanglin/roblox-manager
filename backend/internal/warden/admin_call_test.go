package warden

import (
	"context"
	d "github.com/bwmarrin/discordgo"
	"slices"
	"strings"
	"testing"
)

func TestAdminCall(t *testing.T) {
	b, writes, _ := roleFixture(t)
	panel := &HelpPanel{RoleID: "staff", Minutes: 5, Messages: map[string]string{first: "one", second: "two"}}
	if err := b.persist(primary, Apps{Help: panel}, ""); err != nil {
		t.Fatal(err)
	}
	member := &d.Member{User: &d.User{ID: "123"}}
	submit := func(ch, msg string) string {
		return b.callAdmin(context.Background(), primary, ch, msg, "staff", member, "butuh bantuan")
	}
	submit(first, "old")
	submit(second, "one")
	submit(third, "two")
	if len(*writes) != 0 {
		t.Fatal("stale panel accepted")
	}
	submit(first, "one")
	if !strings.Contains(submit(second, "two"), "lagi") || len(*writes) != 1 {
		t.Fatal("cross channel cooldown")
	}
	if err := b.loadState(); err != nil {
		t.Fatal(err)
	}
	submit(first, "one")
	if len(*writes) != 1 {
		t.Fatal("lost cooldown")
	}
	member.Roles = []string{"staff"}
	submit(first, "one")
	submit(second, "two")
	if len(*writes) != 3 {
		t.Fatal("admin cooldown", *writes)
	}
	m := helpNotice("staff", "123", "@everyone <@&another>")
	if len(m.AllowedMentions.Parse) > 0 || !slices.Equal(m.AllowedMentions.Roles, []string{"staff"}) || strings.Contains(m.Embeds[0].Description, "@everyone") {
		t.Fatal("mention scope")
	}
	if len(panel.panel().AllowedMentions.Parse) > 0 || len(panel.panel().AllowedMentions.Roles) > 0 {
		t.Fatal("panel ping")
	}
}

func TestAdminCallLimits(t *testing.T) {
	b, writes, _ := roleFixture(t)
	for _, minutes := range []int{0, -1, 1441} {
		if _, err := b.ChangeHelp(context.Background(), primary, 0, minutes, []string{first}); err == nil {
			t.Fatal("invalid cooldown")
		}
	}
	if _, err := b.ChangeHelp(context.Background(), primary, 1, 5, []string{first}); err != ErrStale {
		t.Fatal("missing stale check")
	}
	if len(*writes) != 0 {
		t.Fatal("unexpected write")
	}
}
