package warden

import (
	"context"
	"slices"
	"testing"
)

func TestVerifiedRoleIsolation(t *testing.T) {
	b, writes, unsafe := roleFixture(t)
	ctx := context.Background()
	if err := b.persist(primary, Apps{VerifiedRoleID: "blue"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := b.loadState(); err != nil {
		t.Fatal(err)
	}
	choices, err := b.RoleOptions(ctx, primary)
	if err != nil || eligible(choices, "blue") || !eligible(choices, "red") {
		t.Fatal("protected role exposed")
	}
	if err := b.GrantVerified(ctx, other, "123", "test"); err == nil {
		t.Fatal("cross guild")
	}
	*unsafe = true
	if err := b.GrantVerified(ctx, primary, "123", "test"); err == nil {
		t.Fatal("privileged role")
	}
	*unsafe = false
	if err := b.GrantVerified(ctx, primary, "123", "test"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*writes, []string{"PUT /members/123/roles/blue"}) {
		t.Fatal(*writes)
	}
}
