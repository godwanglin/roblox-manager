// Package robloxweb wraps the public (no auth) Roblox web APIs the dashboard needs:
// username <-> user ID and avatar headshots. Results are cached for 10 minutes.
package robloxweb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type User struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Headshot    string `json:"headshot,omitempty"`
}

type Client struct {
	http  *http.Client
	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	u  *User
	at time.Time
}

func New() *Client {
	return &Client{http: &http.Client{Timeout: 15 * time.Second}, cache: map[string]cached{}}
}

// Lookup accepts a user ID or a username.
func (c *Client) Lookup(ctx context.Context, q string) (*User, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, fmt.Errorf("empty query")
	}
	key := strings.ToLower(q)
	c.mu.Lock()
	if e, ok := c.cache[key]; ok && time.Since(e.at) < 10*time.Minute {
		c.mu.Unlock()
		return e.u, nil
	}
	c.mu.Unlock()

	var u *User
	var err error
	if id, perr := strconv.ParseInt(q, 10, 64); perr == nil && id > 0 {
		u, err = c.byID(ctx, id)
	} else {
		u, err = c.byName(ctx, q)
	}
	if err != nil {
		return nil, err
	}
	u.Headshot = c.headshot(ctx, u.ID)

	c.mu.Lock()
	if len(c.cache) > 2000 {
		c.cache = map[string]cached{}
	}
	c.cache[key] = cached{u, time.Now()}
	c.mu.Unlock()
	return u, nil
}

// Batch resolves up to 100 user IDs to names + headshots (missing IDs are skipped).
func (c *Client) Batch(ctx context.Context, ids []int64) ([]User, error) {
	if len(ids) > 100 {
		ids = ids[:100]
	}
	out := make([]User, 0, len(ids))
	var need []int64
	c.mu.Lock()
	for _, id := range ids {
		if e, ok := c.cache["#"+strconv.FormatInt(id, 10)]; ok && time.Since(e.at) < 10*time.Minute {
			out = append(out, *e.u)
		} else {
			need = append(need, id)
		}
	}
	c.mu.Unlock()
	if len(need) == 0 {
		return out, nil
	}
	var res struct {
		Data []User `json:"data"`
	}
	if err := c.getJSON(ctx, http.MethodPost, "https://users.roblox.com/v1/users", map[string]any{"userIds": need, "excludeBannedUsers": false}, &res); err != nil {
		return out, err
	}
	// headshots in one call
	idStrs := make([]string, len(res.Data))
	for i, u := range res.Data {
		idStrs[i] = strconv.FormatInt(u.ID, 10)
	}
	heads := map[int64]string{}
	if len(idStrs) > 0 {
		var th struct {
			Data []struct {
				TargetID int64  `json:"targetId"`
				ImageURL string `json:"imageUrl"`
			} `json:"data"`
		}
		u := "https://thumbnails.roblox.com/v1/users/avatar-headshot?size=48x48&format=Png&isCircular=false&userIds=" + strings.Join(idStrs, ",")
		if c.getJSON(ctx, http.MethodGet, u, nil, &th) == nil {
			for _, d := range th.Data {
				heads[d.TargetID] = d.ImageURL
			}
		}
	}
	c.mu.Lock()
	if len(c.cache) > 2000 {
		c.cache = map[string]cached{}
	}
	for _, u := range res.Data {
		u := u
		u.Headshot = heads[u.ID]
		c.cache["#"+strconv.FormatInt(u.ID, 10)] = cached{&u, time.Now()}
		out = append(out, u)
	}
	c.mu.Unlock()
	return out, nil
}

func (c *Client) byID(ctx context.Context, id int64) (*User, error) {
	var out User
	if err := c.getJSON(ctx, http.MethodGet, fmt.Sprintf("https://users.roblox.com/v1/users/%d", id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) byName(ctx context.Context, name string) (*User, error) {
	var out struct {
		Data []User `json:"data"`
	}
	body := map[string]any{"usernames": []string{name}, "excludeBannedUsers": false}
	if err := c.getJSON(ctx, http.MethodPost, "https://users.roblox.com/v1/usernames/users", body, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("user %q not found", name)
	}
	return &out.Data[0], nil
}

func (c *Client) headshot(ctx context.Context, id int64) string {
	var out struct {
		Data []struct {
			ImageURL string `json:"imageUrl"`
		} `json:"data"`
	}
	u := fmt.Sprintf("https://thumbnails.roblox.com/v1/users/avatar-headshot?userIds=%d&size=150x150&format=Png&isCircular=false", id)
	if err := c.getJSON(ctx, http.MethodGet, u, nil, &out); err != nil || len(out.Data) == 0 {
		return ""
	}
	return out.Data[0].ImageURL
}

func (c *Client) getJSON(ctx context.Context, method, url string, body any, out any) error {
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	var req *http.Request
	var err error
	if rd != nil {
		req, err = http.NewRequestWithContext(ctx, method, url, rd)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, url, nil)
	}
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("user not found")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("roblox web api %s: %d", url, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
