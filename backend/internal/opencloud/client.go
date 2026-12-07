// Package opencloud is a small Roblox Open Cloud client: API key auth, per-universe
// data store rate limiting, and retries with backoff on 429 / 5xx.
package opencloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Base = "https://apis.roblox.com"

type Client struct {
	key   string
	http  *http.Client
	asset *http.Client // asset uploads: 20 MB per file, so a much longer timeout
	lim   *limiters
}

func New(apiKey string, rates Rates) *Client {
	return &Client{
		key:   apiKey,
		http:  &http.Client{Timeout: 60 * time.Second},
		asset: &http.Client{Timeout: 5 * time.Minute},
		lim:   &limiters{rates: rates, m: map[string]*bucket{}},
	}
}

// APIError is a non-2xx answer from Roblox. Body is Roblox's error JSON/text.
type APIError struct {
	Status int
	Method string
	Path   string
	Body   string
}

func (e *APIError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if len(msg) > 400 {
		msg = msg[:400] + "..."
	}
	return fmt.Sprintf("roblox %s %s: %d %s", e.Method, e.Path, e.Status, msg)
}

func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// Request describes one Open Cloud call. Path is relative to Base and must
// already be escaped (use Seg for user-provided path segments).
type Request struct {
	Kind     Kind
	Universe string
	Method   string
	Path     string
	Query    url.Values
	Body     any // marshalled as JSON when non-nil
	Header   map[string]string
}

// Do sends the request and returns the raw JSON body (nil for empty bodies).
func (c *Client) Do(ctx context.Context, r Request) (json.RawMessage, error) {
	var payload []byte
	if r.Body != nil {
		var err error
		if payload, err = json.Marshal(r.Body); err != nil {
			return nil, err
		}
	}
	u := Base + r.Path
	if len(r.Query) > 0 {
		u += "?" + r.Query.Encode()
	}

	const maxAttempts = 5
	for attempt := 1; ; attempt++ {
		if err := c.lim.wait(ctx, r.Universe, r.Kind); err != nil {
			return nil, err
		}
		var body io.Reader
		if payload != nil {
			body = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, r.Method, u, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", c.key)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range r.Header {
			req.Header.Set(k, v)
		}

		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil || attempt >= maxAttempts {
				return nil, err
			}
			if !sleep(ctx, backoff(attempt, 0)) {
				return nil, ctx.Err()
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if len(bytes.TrimSpace(data)) == 0 {
				return nil, nil
			}
			return json.RawMessage(data), nil
		}
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if retryable && attempt < maxAttempts {
			wait := backoff(attempt, retryAfter(resp.Header.Get("Retry-After")))
			if !sleep(ctx, wait) {
				return nil, ctx.Err()
			}
			continue
		}
		return nil, &APIError{Status: resp.StatusCode, Method: r.Method, Path: r.Path, Body: string(data)}
	}
}

// DoInto is Do + json.Unmarshal into out.
func (c *Client) DoInto(ctx context.Context, r Request, out any) error {
	raw, err := c.Do(ctx, r)
	if err != nil {
		return err
	}
	if out == nil || raw == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func backoff(attempt int, hint time.Duration) time.Duration {
	if hint > 0 {
		return hint
	}
	d := time.Second << (attempt - 1) // 1s, 2s, 4s, 8s
	return d + time.Duration(rand.Int63n(int64(d/2)+1))
}

func retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 && n < 120 {
		return time.Duration(n) * time.Second
	}
	return 0
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Seg escapes one path segment. ':' is escaped too because Open Cloud uses
// ":verb" suffixes (":increment", ":listRevisions").
func Seg(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), ":", "%3A")
}
