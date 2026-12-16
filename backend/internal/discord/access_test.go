package discord

import (
	"context"
	"slices"
	"testing"
)

func TestRestrictedChannel(t *testing.T) {
	const guild, bot = "guild", "bot"
	base := []Overwrite{
		{ID: guild, Allow: sendMessages, Deny: viewChannel},
		{ID: "role", Allow: sendMessages | threadWrites | viewChannel},
		{ID: "member", Type: 1, Allow: sendMessages | viewChannel, Deny: readHistory},
		{ID: bot, Type: 1, Deny: sendMessages | viewChannel},
	}
	original := slices.Clone(base)
	ro := restrictAccess(base, guild, bot, "readonly", 0)
	if len(ro) != 4 || ro[0].Deny != viewChannel|sendMessages|threadWrites || ro[0].Allow != 0 ||
		ro[1].Allow != viewChannel || ro[2].Allow != viewChannel || ro[2].Deny != readHistory ||
		ro[3].Deny != 0 || ro[3].Allow&sendMessages == 0 {
		t.Fatalf("wrong read-only rules: %+v", ro)
	}
	private := restrictAccess(base, guild, bot, "private", 0)
	if private[0].Deny&viewChannel == 0 || private[1].Allow&viewChannel != 0 || private[2].Allow&viewChannel != 0 ||
		private[3].Allow&viewChannel == 0 || !slices.Equal(original, base) {
		t.Fatal("private access or source rules changed")
	}
	voice := restrictAccess(nil, guild, bot, "readonly", 2)
	if len(voice) != 2 || voice[0].Deny&voiceWrites != voiceWrites || voice[0].Deny&(1<<20) != 0 {
		t.Fatal("voice permissions")
	}
	slices.Reverse(original)
	if accessVersion(original) != accessVersion(base) || accessVersion(ro) == accessVersion(base) {
		t.Fatal("access revision mismatch")
	}
}

func TestDefaultChannelAccess(t *testing.T) {
	b := &Bot{}
	old := Channel{Overwrites: []Overwrite{{ID: "guild", Deny: viewChannel}}}
	category := Channel{ID: "parent", Type: 4, Overwrites: []Overwrite{{ID: "guild", Deny: sendMessages}}}
	for _, tc := range []struct {
		mode    string
		draft   Channel
		want    []Overwrite
		invalid bool
	}{
		{"", Channel{}, nil, false},
		{"default", Channel{}, []Overwrite{}, false},
		{"default", Channel{Parent: "parent"}, category.Overwrites, false},
		{"private", Channel{Type: 4}, nil, true},
		{"readonly", Channel{Type: 4}, nil, true},
		{"unknown", Channel{}, nil, true},
	} {
		got, err := b.accessRules(context.Background(), []Channel{category}, "guild", tc.mode, tc.draft, &old)
		if (err != nil) != tc.invalid || (got == nil) != (tc.want == nil) || !slices.Equal(got, tc.want) {
			t.Fatalf("unexpected result for %+v", tc)
		}
	}
}
