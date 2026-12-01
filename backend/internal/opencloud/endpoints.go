package opencloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- API key

type KeyScope struct {
	Name               string   `json:"name"`
	Operations         []string `json:"operations"`
	UniverseIDs        []string `json:"universeIds,omitempty"`
	GroupIDs           []string `json:"groupIds,omitempty"`
	UserIDs            []string `json:"userIds,omitempty"`
	UniverseDatastores []struct {
		UniverseID    string `json:"universeId"`
		DatastoreName string `json:"datastoreName"`
	} `json:"universeDatastores,omitempty"`
}

type KeyInfo struct {
	Name              string     `json:"name"`
	AuthorizedUserID  int64      `json:"authorizedUserId"`
	Scopes            []KeyScope `json:"scopes"`
	Enabled           bool       `json:"enabled"`
	Expired           bool       `json:"expired"`
	ExpirationTimeUtc string     `json:"expirationTimeUtc,omitempty"`
}

// Introspect asks Roblox what the configured key may do (no secret in the answer).
func (c *Client) Introspect(ctx context.Context) (*KeyInfo, error) {
	var out KeyInfo
	err := c.DoInto(ctx, Request{Method: http.MethodPost, Path: "/api-keys/v1/introspect", Body: map[string]string{"apiKey": c.key}}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UniverseIDs lists the universes named on the key ("*" entries are skipped:
// a wildcard can't be enumerated, add those IDs via DASHBOARD_UNIVERSES).
func (k *KeyInfo) UniverseIDs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && id != "*" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, s := range k.Scopes {
		for _, id := range s.UniverseIDs {
			add(id)
		}
		for _, d := range s.UniverseDatastores {
			add(d.UniverseID)
		}
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- universes

func (c *Client) GetUniverse(ctx context.Context, u string) (json.RawMessage, error) {
	return c.Do(ctx, Request{Method: http.MethodGet, Path: "/cloud/v2/universes/" + Seg(u)})
}

func (c *Client) PublishMessage(ctx context.Context, u, topic, message string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/cloud/v2/universes/" + Seg(u) + ":publishMessage",
		Body: map[string]string{"topic": topic, "message": message}})
	return err
}

func (c *Client) RestartServers(ctx context.Context, u string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/cloud/v2/universes/" + Seg(u) + ":restartServers", Body: map[string]any{}})
	return err
}

// ---------------------------------------------------------------- data stores

type DataStore struct {
	ID         string `json:"id"`
	Path       string `json:"path,omitempty"`
	CreateTime string `json:"createTime,omitempty"`
	State      string `json:"state,omitempty"`
	ExpireTime string `json:"expireTime,omitempty"`
}

type ListDataStoresResult struct {
	DataStores    []DataStore `json:"dataStores"`
	NextPageToken string      `json:"nextPageToken,omitempty"`
}

func (c *Client) ListDataStores(ctx context.Context, u, prefix, pageToken string, pageSize int, showDeleted bool) (*ListDataStoresResult, error) {
	q := url.Values{}
	if pageSize > 0 {
		q.Set("maxPageSize", strconv.Itoa(pageSize))
	}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	if prefix != "" {
		q.Set("filter", fmt.Sprintf("id.startsWith(%q)", prefix))
	}
	if showDeleted {
		q.Set("showDeleted", "true")
	}
	var out ListDataStoresResult
	err := c.DoInto(ctx, Request{Kind: KindList, Universe: u, Method: http.MethodGet, Path: "/cloud/v2/universes/" + Seg(u) + "/data-stores", Query: q}, &out)
	return &out, err
}

// AllDataStores pages through every data store of a universe.
func (c *Client) AllDataStores(ctx context.Context, u string) ([]DataStore, error) {
	var all []DataStore
	token := ""
	for {
		page, err := c.ListDataStores(ctx, u, "", token, 100, false)
		if err != nil {
			return nil, err
		}
		all = append(all, page.DataStores...)
		if page.NextPageToken == "" {
			return all, nil
		}
		token = page.NextPageToken
	}
}

type Entry struct {
	Path               string          `json:"path,omitempty"`
	ID                 string          `json:"id,omitempty"`
	CreateTime         string          `json:"createTime,omitempty"`
	RevisionID         string          `json:"revisionId,omitempty"`
	RevisionCreateTime string          `json:"revisionCreateTime,omitempty"`
	State              string          `json:"state,omitempty"`
	Etag               string          `json:"etag,omitempty"`
	Value              json.RawMessage `json:"value,omitempty"`
	Users              []string        `json:"users,omitempty"`
	Attributes         json.RawMessage `json:"attributes,omitempty"`
}

// Scope / Key are filled in from Path for listing results.
type EntryRef struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
}

type ListEntriesResult struct {
	Entries       []EntryRef `json:"entries"`
	NextPageToken string     `json:"nextPageToken,omitempty"`
}

func storePath(u, ds string) string {
	return "/cloud/v2/universes/" + Seg(u) + "/data-stores/" + Seg(ds)
}

func scopeOrGlobal(scope string) string {
	if scope == "" {
		return "global"
	}
	return scope
}

// entryPath builds .../scopes/{scope}/entries/{key}[@revision]. A key that itself
// contains '@' needs an explicit "@latest", otherwise Roblox reads the tail as a revision.
func entryPath(u, ds, scope, key, revision string) string {
	p := storePath(u, ds) + "/scopes/" + Seg(scopeOrGlobal(scope)) + "/entries/" + Seg(key)
	switch {
	case revision != "":
		p += "@" + Seg(revision)
	case strings.Contains(key, "@"):
		p += "@latest"
	}
	return p
}

// ListEntries lists keys. scope "" = global, "-" = every scope.
func (c *Client) ListEntries(ctx context.Context, u, ds, scope, prefix, pageToken string, pageSize int) (*ListEntriesResult, error) {
	q := url.Values{}
	if pageSize <= 0 {
		pageSize = 100
	}
	q.Set("maxPageSize", strconv.Itoa(pageSize))
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	if prefix != "" {
		q.Set("filter", fmt.Sprintf("id.startsWith(%q)", prefix))
	}
	var raw struct {
		DataStoreEntries []Entry `json:"dataStoreEntries"`
		NextPageToken    string  `json:"nextPageToken"`
	}
	path := storePath(u, ds) + "/scopes/" + Seg(scopeOrGlobal(scope)) + "/entries"
	if err := c.DoInto(ctx, Request{Kind: KindList, Universe: u, Method: http.MethodGet, Path: path, Query: q}, &raw); err != nil {
		return nil, err
	}
	out := &ListEntriesResult{NextPageToken: raw.NextPageToken}
	for _, e := range raw.DataStoreEntries {
		ref := ParseEntryPath(e.Path)
		if ref.Key == "" {
			ref = EntryRef{Scope: scopeOrGlobal(scope), Key: e.ID}
		}
		out.Entries = append(out.Entries, ref)
	}
	return out, nil
}

// ParseEntryPath splits "universes/1/data-stores/x/scopes/s/entries/k" into scope + key.
func ParseEntryPath(p string) EntryRef {
	ref := EntryRef{Scope: "global"}
	i := strings.Index(p, "/entries/")
	if i < 0 {
		return EntryRef{}
	}
	key := p[i+len("/entries/"):]
	head := p[:i]
	if j := strings.LastIndex(head, "/scopes/"); j >= 0 {
		ref.Scope = unescape(head[j+len("/scopes/"):])
	}
	ref.Key = unescape(key)
	return ref
}

func unescape(s string) string {
	if v, err := url.PathUnescape(s); err == nil {
		return v
	}
	return s
}

func (c *Client) GetEntry(ctx context.Context, u, ds, scope, key, revision string) (*Entry, error) {
	var out Entry
	err := c.DoInto(ctx, Request{Kind: KindRead, Universe: u, Method: http.MethodGet, Path: entryPath(u, ds, scope, key, revision)}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

var ErrAtInKey = errors.New("writing keys that contain '@' is not supported by Open Cloud (the part after '@' is read as a revision)")

type EntryWrite struct {
	Value      json.RawMessage `json:"value"`
	Users      []string        `json:"users,omitempty"`
	Attributes json.RawMessage `json:"attributes,omitempty"`
}

// PutEntry replaces value + users + attributes (Open Cloud has no partial update).
// etag != "" makes it a compare-and-swap.
func (c *Client) PutEntry(ctx context.Context, u, ds, scope, key string, w EntryWrite, etag string) (*Entry, error) {
	if strings.Contains(key, "@") {
		return nil, ErrAtInKey
	}
	if len(w.Value) == 0 {
		return nil, errors.New("value is required")
	}
	body := map[string]any{"value": w.Value}
	if len(w.Users) > 0 {
		body["users"] = w.Users
	}
	if len(w.Attributes) > 0 && string(w.Attributes) != "null" {
		body["attributes"] = w.Attributes
	}
	if etag != "" {
		body["etag"] = etag
	}
	q := url.Values{"allowMissing": {"true"}}
	var out Entry
	err := c.DoInto(ctx, Request{Kind: KindWrite, Universe: u, Method: http.MethodPatch, Path: entryPath(u, ds, scope, key, ""), Query: q, Body: body}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteEntry(ctx context.Context, u, ds, scope, key string) error {
	if strings.Contains(key, "@") {
		return ErrAtInKey
	}
	_, err := c.Do(ctx, Request{Kind: KindRemove, Universe: u, Method: http.MethodDelete, Path: entryPath(u, ds, scope, key, "")})
	return err
}

func (c *Client) ListRevisions(ctx context.Context, u, ds, scope, key, pageToken string, pageSize int) (json.RawMessage, error) {
	q := url.Values{}
	if pageSize <= 0 {
		pageSize = 20
	}
	q.Set("maxPageSize", strconv.Itoa(pageSize))
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	p := storePath(u, ds) + "/scopes/" + Seg(scopeOrGlobal(scope)) + "/entries/" + Seg(key) + ":listRevisions"
	return c.Do(ctx, Request{Kind: KindList, Universe: u, Method: http.MethodGet, Path: p, Query: q})
}

// Snapshot asks Roblox to take its own data store snapshot (useful right before a restore).
func (c *Client) Snapshot(ctx context.Context, u string) (json.RawMessage, error) {
	return c.Do(ctx, Request{Method: http.MethodPost, Path: "/cloud/v2/universes/" + Seg(u) + "/data-stores:snapshot", Body: map[string]any{}})
}

// ---------------------------------------------------------------- ordered data stores

func orderedPath(u, ods, scope string) string {
	return "/cloud/v2/universes/" + Seg(u) + "/ordered-data-stores/" + Seg(ods) + "/scopes/" + Seg(scopeOrGlobal(scope)) + "/entries"
}

type OrderedEntry struct {
	Path  string          `json:"path,omitempty"`
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
}

type OrderedPage struct {
	Entries       []OrderedEntry `json:"orderedDataStoreEntries"`
	NextPageToken string         `json:"nextPageToken,omitempty"`
}

func (c *Client) ListOrdered(ctx context.Context, u, ods, scope string, desc bool, filter, pageToken string, pageSize int) (*OrderedPage, error) {
	q := url.Values{}
	if pageSize <= 0 {
		pageSize = 50
	}
	q.Set("maxPageSize", strconv.Itoa(pageSize))
	if desc {
		q.Set("orderBy", "value desc")
	}
	if filter != "" {
		q.Set("filter", filter)
	}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	var out OrderedPage
	err := c.DoInto(ctx, Request{Kind: KindList, Universe: u, Method: http.MethodGet, Path: orderedPath(u, ods, scope), Query: q}, &out)
	return &out, err
}

func (c *Client) GetOrdered(ctx context.Context, u, ods, scope, key string) (*OrderedEntry, error) {
	var out OrderedEntry
	err := c.DoInto(ctx, Request{Kind: KindRead, Universe: u, Method: http.MethodGet, Path: orderedPath(u, ods, scope) + "/" + Seg(key)}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PutOrdered(ctx context.Context, u, ods, scope, key string, value int64) (*OrderedEntry, error) {
	var out OrderedEntry
	err := c.DoInto(ctx, Request{Kind: KindWrite, Universe: u, Method: http.MethodPatch, Path: orderedPath(u, ods, scope) + "/" + Seg(key),
		Query: url.Values{"allowMissing": {"true"}}, Body: map[string]any{"value": value}}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteOrdered(ctx context.Context, u, ods, scope, key string) error {
	_, err := c.Do(ctx, Request{Kind: KindRemove, Universe: u, Method: http.MethodDelete, Path: orderedPath(u, ods, scope) + "/" + Seg(key)})
	return err
}

// ---------------------------------------------------------------- bans (user restrictions)

func restrictionsPath(u string) string { return "/cloud/v2/universes/" + Seg(u) + "/user-restrictions" }

func (c *Client) ListBans(ctx context.Context, u, pageToken string, pageSize int) (json.RawMessage, error) {
	q := url.Values{}
	if pageSize <= 0 {
		pageSize = 50
	}
	q.Set("maxPageSize", strconv.Itoa(pageSize))
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	return c.Do(ctx, Request{Method: http.MethodGet, Path: restrictionsPath(u), Query: q})
}

func (c *Client) GetBan(ctx context.Context, u, userID string) (json.RawMessage, error) {
	return c.Do(ctx, Request{Method: http.MethodGet, Path: restrictionsPath(u) + "/" + Seg(userID)})
}

func (c *Client) BanLogs(ctx context.Context, u, userID, pageToken string, pageSize int) (json.RawMessage, error) {
	q := url.Values{}
	if pageSize <= 0 {
		pageSize = 50
	}
	q.Set("maxPageSize", strconv.Itoa(pageSize))
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	if userID != "" {
		q.Set("filter", fmt.Sprintf("user == 'users/%s'", userID))
	}
	return c.Do(ctx, Request{Method: http.MethodGet, Path: restrictionsPath(u) + ":listLogs", Query: q})
}

type BanRequest struct {
	Active             bool   `json:"active"`
	DurationSeconds    int64  `json:"durationSeconds,omitempty"` // 0 = permanent
	DisplayReason      string `json:"displayReason,omitempty"`
	PrivateReason      string `json:"privateReason,omitempty"`
	ExcludeAltAccounts bool   `json:"excludeAltAccounts,omitempty"`
}

func (c *Client) SetBan(ctx context.Context, u, userID string, b BanRequest) (json.RawMessage, error) {
	gjr := map[string]any{"active": b.Active}
	if b.Active {
		if b.DurationSeconds > 0 {
			gjr["duration"] = strconv.FormatInt(b.DurationSeconds, 10) + "s" // protobuf Duration JSON
		}
		if b.DisplayReason != "" {
			gjr["displayReason"] = b.DisplayReason
		}
		if b.PrivateReason != "" {
			gjr["privateReason"] = b.PrivateReason
		}
		gjr["excludeAltAccounts"] = b.ExcludeAltAccounts
	}
	return c.Do(ctx, Request{Method: http.MethodPatch, Path: restrictionsPath(u) + "/" + Seg(userID),
		Query: url.Values{"updateMask": {"gameJoinRestriction"}}, Body: map[string]any{"gameJoinRestriction": gjr}})
}

// ---------------------------------------------------------------- memory store (sorted maps)

type SortedMapItem struct {
	Path       string          `json:"path,omitempty"`
	ID         string          `json:"id,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
	Etag       string          `json:"etag,omitempty"`
	ExpireTime string          `json:"expireTime,omitempty"`
}

type SortedMapPage struct {
	Items         []SortedMapItem `json:"memoryStoreSortedMapItems"`
	NextPageToken string          `json:"nextPageToken,omitempty"`
}

// ListSortedMap reads one page (max 100) of a memory store sorted map, ascending by key.
func (c *Client) ListSortedMap(ctx context.Context, u, mapName, pageToken string, pageSize int) (*SortedMapPage, error) {
	q := url.Values{}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 100
	}
	q.Set("maxPageSize", strconv.Itoa(pageSize))
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	var out SortedMapPage
	err := c.DoInto(ctx, Request{Method: http.MethodGet, Path: "/cloud/v2/universes/" + Seg(u) + "/memory-store/sorted-maps/" + Seg(mapName) + "/items", Query: q}, &out)
	return &out, err
}
