package warden

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"hihu-dashboard/internal/audit"
)

func TestInviteRepair(t *testing.T) {
	b, _ := testBot(t)
	al, err := audit.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original := b.s.Client.Transport
	missing, transient := false, false
	var writes []string
	b.s.Client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		var body string
		status := 200
		switch {
		case strings.Contains(r.URL.Path, "/invites/"):
			body = `{"guild":{"id":"` + primary + `"},"channel":{"id":"` + first + `"},"code":"active"}`
			if transient {
				status, body = 403, `{"code":50013}`
			} else if missing {
				status, body = 404, `{"code":10006}`
			}
		case strings.HasSuffix(r.URL.Path, "/invites"):
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["max_age"] != float64(0) || input["max_uses"] != float64(0) || input["unique"] != true {
				t.Fatal("not permanent")
			}
			writes = append(writes, "create")
			body = `{"code":"active"}`
			if missing {
				body = `{"code":"replaced"}`
			}
		case strings.Contains(r.URL.Path, "/messages"):
			writes = append(writes, r.Method)
			body = `{"id":"400000000000000001"}`
		default:
			return original.RoundTrip(r)
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := t.Context()
	result, err := b.Change(ctx, primary, "invite", Link{first, true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	a := result.Apps
	if err = b.renewInvite(ctx, primary, a, al); err != nil || len(writes) != 2 {
		t.Fatal("healthy invite changed")
	}
	transient = true
	if err = b.renewInvite(ctx, primary, a, al); err == nil || len(writes) != 2 {
		t.Fatal("unexpected renewal after error")
	}
	transient, missing = false, true
	if err = b.renewInvite(ctx, primary, a, al); err != nil {
		t.Fatal(err)
	}
	next := b.Apps(primary)
	if next.InviteCode != "replaced" || next.InviteMessageID != a.InviteMessageID || strings.Join(writes, ",") != "create,POST,create,PATCH" {
		t.Fatal("wrong renewal")
	}
	if _, err = b.Change(ctx, primary, "invite", Link{first, false}, next.Revision); err != nil {
		t.Fatal(err)
	}
	if err = b.renewInvite(ctx, primary, next, al); err != nil || len(writes) != 4 {
		t.Fatal("paused link changed")
	}
}
