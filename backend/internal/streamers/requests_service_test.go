package streamers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscordAutoApproval(t *testing.T) {
	var c CheckResult
	c.OK, c.Roblox.OK, c.Group.OK, c.Discord.OK, c.TikTok.OK = true, true, true, true, true
	c.TikTok.Status = TikTokOK
	for _, n := range []int64{0, 49, 50, 99, 100, 101} {
		c.Summit = SummitCheck{Min: 100, Count: n, OK: n >= 100}
		if canAutoApprove(c, false) != (n >= 100) {
			t.Fatalf("unexpected approval at %d", n)
		}
	}
	if canAutoApprove(c, true) {
		t.Fatal("local preview granted a role")
	}
	for name, change := range map[string]func(*CheckResult){
		"higher threshold":   func(c *CheckResult) { c.Summit.Min = 150 },
		"old threshold":      func(c *CheckResult) { c.Summit.Min, c.Summit.Count = 50, 99 },
		"summit unavailable": func(c *CheckResult) { c.Summit.Error = "timeout" },
		"manual":             func(c *CheckResult) { c.TikTok.Status = TikTokManual },
		"private":            func(c *CheckResult) { c.TikTok.Status = TikTokNotFound },
		"unknown":            func(c *CheckResult) { c.TikTok.Status = TikTokUnknown },
		"left guild":         func(c *CheckResult) { c.Discord.OK = false },
		"left group":         func(c *CheckResult) { c.Group.OK = false },
		"duplicate":          func(c *CheckResult) { c.Existing = &Record{Role: "Streamers"} },
	} {
		check := c
		change(&check)
		if canAutoApprove(check, false) {
			t.Errorf("approved %s", name)
		}
	}
}

func TestOldSummitSettingAndApprovalHistory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "streamer_settings.json"), []byte(`{"minSummits":50}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSettings(dir)
	if err != nil || s.Get().MinSummits != 100 {
		t.Fatal("expected threshold 100", err)
	}
	store, err := OpenRequests(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := store.Add(Request{Universe: "test", Summits: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Decide("test", r.ID, ReqApproved, "Streamers", "", true); err != nil {
		t.Fatal(err)
	}
	store, err = OpenRequests(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := store.Get("test", r.ID); !ok || !got.Auto || got.Status != ReqApproved {
		t.Fatal("lost automatic approval")
	}
}
