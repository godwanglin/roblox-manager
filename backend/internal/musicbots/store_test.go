package musicbots

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestBotSlots(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Add(0, Bot{Source: SourceWarden, UserID: "1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	bot := Bot{Source: SourceToken, UserID: "2"}
	_, v, err := s.Add(1, bot, "dummy-only")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Add(2, bot, ""); !errors.Is(err, ErrDuplicate) {
		t.Fatal("duplicate accepted")
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(s.View(""))
	if err != nil || bytes.Contains(raw, []byte("dummy-only")) {
		t.Fatal("unsafe public view")
	}
	if s.Token(v.Bots[0].ID, "reference") != "reference" || s.Token(v.Bots[1].ID, "") != "dummy-only" {
		t.Fatal("incorrect slot")
	}
	if _, _, err = s.Remove(1, v.Bots[1].ID); !errors.Is(err, ErrStale) {
		t.Fatal("stale change accepted")
	}
	if _, _, err = s.Remove(2, v.Bots[1].ID); err != nil || len(s.View("").Bots) != 1 {
		t.Fatal("remove failed")
	}
}

func TestGuildSettings(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	set := Settings{Prefix: "?", Volume: 40, IdleMinutes: 9}
	if _, _, err = s.SaveSettings(0, "111", set); err != nil {
		t.Fatal(err)
	}
	if s.View("111").Settings != set || s.View("222").Settings != Defaults() {
		t.Fatal("settings leaked between guilds")
	}
}
