package warden

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestGreetingPortraitAndMentions(t *testing.T) {
	g := greeting("welcome", "Server")
	pic := image.NewRGBA(image.Rect(0, 0, 1, 1))
	pic.Set(0, 0, color.White)
	banner, err := png.Decode(bytes.NewReader(g.withPortrait(pic).Banner))
	if err != nil || banner.Bounds().Dx() != 2172 {
		t.Fatal("bad banner")
	}
	r, _, _, _ := banner.At(1071, 201).RGBA()
	if r != 65535 {
		t.Fatal("portrait not centered")
	}
	msg := g.message(first, false)
	if msg.Content != "**Selamat datang, <@"+first+">!**" || len(msg.AllowedMentions.Users) != 1 || msg.AllowedMentions.Users[0] != first || len(msg.AllowedMentions.Parse) > 0 {
		t.Fatal("wrong mention")
	}
	for _, m := range []*discordgo.MessageSend{g.message(first, true), greeting("goodbye", "S").message(first, false)} {
		if len(m.AllowedMentions.Users)+len(m.AllowedMentions.Parse) > 0 {
			t.Fatal("unexpected ping")
		}
	}
}

func TestGreetingLinks(t *testing.T) {
	old := avatarClient
	avatarClient = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	t.Cleanup(func() { avatarClient = old })
	b, writes := testBot(t)
	ctx := context.Background()
	if _, err := b.Change(ctx, primary, "welcome", Link{first, true}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Change(ctx, primary, "goodbye", Link{second, true}, 1); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadApps(filepath.Dir(b.statePath), primary, primary)
	if err != nil || saved.Welcome.active() != first || saved.Goodbye.active() != second || len(*writes) != 0 {
		t.Fatal("invalid saved links or unexpected message")
	}
	if _, err := b.TestGreeting(ctx, primary, "Test", "welcome", 1); !errors.Is(err, ErrStale) {
		t.Fatal("stale test allowed")
	}
	m := &discordgo.Member{GuildID: primary, User: &discordgo.User{ID: first, Username: "Luna", Bot: true}}
	b.memberNotice("welcome", m)
	m.User.Bot = false
	m.GuildID = other
	b.memberNotice("welcome", m)
	m.GuildID = primary
	b.onMemberAdd(b.s, &discordgo.GuildMemberAdd{Member: m})
	b.memberNotice("goodbye", m)
	if _, err := b.Change(ctx, primary, "welcome", Link{second, false}, 2); err != nil {
		t.Fatal(err)
	}
	b.memberNotice("welcome", m)
	if _, err := b.TestGreeting(ctx, primary, "Test", "welcome", 3); err == nil {
		t.Fatal("paused test allowed")
	}
	if _, err := b.TestGreeting(ctx, primary, "Test", "goodbye", 3); err != nil {
		t.Fatal(err)
	}
	if len(*writes) != 3 || !strings.Contains((*writes)[0], first) || !strings.Contains((*writes)[1], second) || !strings.Contains((*writes)[2], second) {
		t.Fatalf("wrong sends %v", *writes)
	}
}

func TestGreetingBannerFallback(t *testing.T) {
	b, _ := testBot(t)
	n := 0
	b.s.Client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		n++
		body, _ := io.ReadAll(r.Body)
		raw := string(body)
		if !strings.Contains(raw, `"parse":[]`) || strings.Contains(raw, "UJI") || !strings.Contains(raw, "**Selamat datang, @Luna!**") {
			t.Fatal("wrong sample greeting or no-mention policy")
		}
		status, response := 200, `{"id":"1"}`
		if n == 1 {
			if !strings.Contains(raw, "attachment://eclipse.png") {
				t.Fatal("missing banner")
			}
			status, response = 403, `{"code":50013,"message":"Missing Permissions"}`
		} else if strings.Contains(raw, "eclipse.png") {
			t.Fatal("attachment not removed")
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	if err := b.sendGreeting(t.Context(), first, greeting("welcome", "Test").message("", true)); err != nil || n != 2 {
		t.Fatalf("fallback failed: %v", err)
	}
}
