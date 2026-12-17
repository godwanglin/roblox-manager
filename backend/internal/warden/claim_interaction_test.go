package warden

import (
	"bytes"
	"encoding/json"
	d "github.com/bwmarrin/discordgo"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
)

func TestClaimCallback(t *testing.T) {
	for _, tc := range []struct {
		name               string
		msg                string
		firstStatus, calls int
		response           d.InteractionResponseType
	}{
		{"active", second, 204, 1, d.InteractionResponseModal},
		{"stale", third, 204, 1, d.InteractionResponseChannelMessageWithSource},
		{"temporary", second, 503, 2, d.InteractionResponseModal},
		{"expired", second, 404, 1, d.InteractionResponseModal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := testBot(t)
			b.st.Guilds[primary] = Apps{Claim: Link{first, true}, MessageID: second}
			var logs bytes.Buffer
			b.logger = log.New(&logs, "", 0)
			hits := 0
			b.s.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				hits++
				var body struct {
					Type d.InteractionResponseType
					Data struct {
						Flags      int
						CustomID   string `json:"custom_id"`
						Components []json.RawMessage
					}
				}
				if json.NewDecoder(req.Body).Decode(&body) != nil || body.Type != tc.response {
					t.Fatal("unexpected callback")
				}
				if body.Type == d.InteractionResponseModal && (body.Data.CustomID != idForm || len(body.Data.Components) != 2) {
					t.Fatal("missing form")
				}
				if body.Type != d.InteractionResponseModal && body.Data.Flags != 64 {
					t.Fatal("public reply")
				}
				status := 204
				if hits == 1 {
					status = tc.firstStatus
				}
				raw := ""
				if status >= 400 {
					raw = `{"message":"private-test-value","code":10062}`
				}
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})}
			b.onInteraction(b.s, &d.InteractionCreate{Interaction: &d.Interaction{ID: third, Token: "private-test-value", GuildID: primary, ChannelID: first, Message: &d.Message{ID: tc.msg}, Member: &d.Member{User: &d.User{ID: first}}, Type: d.InteractionMessageComponent, Data: d.MessageComponentInteractionData{CustomID: idRegister}}})
			if hits != tc.calls || strings.Contains(logs.String(), "private-test-value") {
				t.Fatalf("unexpected callback count or unsafe log: %d", hits)
			}
		})
	}
}
