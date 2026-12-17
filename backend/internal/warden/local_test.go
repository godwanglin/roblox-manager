package warden

import (
	"testing"

	"github.com/bwmarrin/discordgo"
	"hihu-dashboard/internal/streamers"
)

func TestClaimInteractionScope(t *testing.T) {
	production, local := &Bot{}, &Bot{localGuild: other}
	for _, id := range []string{idRegister, idForm} {
		if production.claimID(id) != id || local.claimID(id) == production.claimID(id) {
			t.Fatal("claim interaction must be isolated from production")
		}
	}
}

func TestLocalGatewayScope(t *testing.T) {
	b, writes := testBot(t)
	b.localGuild = other
	b.st.Guilds[primary] = Apps{Boosters: Link{first, true}, Welcome: Link{first, true}, Goodbye: Link{first, true}, Live: Link{first, true}}
	b.st.Guilds[other] = Apps{Boosters: Link{third, true}, Live: Link{third, true}}
	if err := b.setup(); err != nil {
		t.Fatal(err)
	}
	member := &discordgo.Member{GuildID: primary, User: &discordgo.User{ID: first}}
	b.onMemberAdd(b.s, &discordgo.GuildMemberAdd{Member: member})
	b.onMemberRemove(b.s, &discordgo.GuildMemberRemove{Member: member})
	e := &discordgo.MessageCreate{Message: &discordgo.Message{ID: "1", GuildID: primary, Author: member.User, Type: 8}}
	b.onBoost(b.s, e)
	b.announce(primary, first, streamers.Record{}, streamers.LiveInfo{})
	if len(*writes) != 0 || b.handlesGuild(primary) || !b.handlesGuild(other) {
		t.Fatal("local gateway escaped its test guild")
	}
	e.GuildID = other
	b.onBoost(b.s, e)
	if len(*writes) != 1 || (*writes)[0] != "POST /channels/"+third+"/messages" {
		t.Fatal("test guild did not receive boost")
	}
}
