package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/backup"
	"hihu-dashboard/internal/opencloud"
)

// ---------------------------------------------------------------- key + universes

func (s *Server) loadKey(ctx context.Context, force bool) (*opencloud.KeyInfo, error) {
	s.uniMu.Lock()
	defer s.uniMu.Unlock()
	if s.keyInfo != nil && !force && time.Since(s.keyAt) < 5*time.Minute {
		return s.keyInfo, nil
	}
	k, err := s.oc.Introspect(ctx)
	if err != nil {
		return nil, err
	}
	s.keyInfo, s.keyAt = k, time.Now()
	return k, nil
}

func (s *Server) getKey(w http.ResponseWriter, r *http.Request) {
	k, err := s.loadKey(r.Context(), q(r, "refresh") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name": k.Name, "authorizedUserId": k.AuthorizedUserID, "enabled": k.Enabled, "expired": k.Expired,
		"expirationTimeUtc": k.ExpirationTimeUtc, "scopes": k.Scopes, "universeIds": k.UniverseIDs(),
	})
}

// UniverseIDs = universes named on the key + DASHBOARD_UNIVERSES.
func (s *Server) UniverseIDs(ctx context.Context) []string {
	var ids []string
	seen := map[string]bool{}
	if k, err := s.loadKey(ctx, false); err == nil {
		for _, id := range k.UniverseIDs() {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	} else {
		s.logger.Printf("introspect: %v", err)
	}
	for _, id := range s.cfg.Universes {
		if digitsOnly(id) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *Server) listUniverses(w http.ResponseWriter, r *http.Request) {
	s.uniMu.Lock()
	if s.uniCache != nil && q(r, "refresh") != "1" && time.Since(s.uniAt) < 5*time.Minute {
		out := s.uniCache
		s.uniMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"universes": out})
		return
	}
	s.uniMu.Unlock()

	var out []Universe
	for _, id := range s.UniverseIDs(r.Context()) {
		u := Universe{ID: id}
		raw, err := s.oc.GetUniverse(r.Context(), id)
		if err != nil {
			u.Error = err.Error()
		} else {
			u.Info = raw
			var info struct {
				DisplayName string `json:"displayName"`
			}
			json.Unmarshal(raw, &info)
			u.DisplayName = info.DisplayName
		}
		out = append(out, u)
	}
	s.uniMu.Lock()
	s.uniCache, s.uniAt = out, time.Now()
	s.uniMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"universes": out})
}

func (s *Server) getUniverse(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	raw, err := s.oc.GetUniverse(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

func (s *Server) publishMessage(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	var body struct{ Topic, Message string }
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Topic == "" || len(body.Topic) > 80 || len(body.Message) > 1024 {
		writeErr(w, http.StatusBadRequest, "topic (1-80 chars) and message (max 1 KB) required")
		return
	}
	err := s.oc.PublishMessage(r.Context(), u, body.Topic, body.Message)
	s.audit.Write(audit.Event{Action: "message.publish", Universe: u, Target: body.Topic, Detail: body.Message, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) restartServers(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	err := s.oc.RestartServers(r.Context(), u)
	s.audit.Write(audit.Event{Action: "servers.restart", Universe: u, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- data stores

func (s *Server) listDataStores(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	res, err := s.oc.ListDataStores(r.Context(), u, q(r, "prefix"), q(r, "pageToken"), qInt(r, "pageSize", 100), q(r, "showDeleted") == "true")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	raw, err := s.oc.Snapshot(r.Context(), u)
	s.audit.Write(audit.Event{Action: "datastores.snapshot", Universe: u, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

func storeName(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	v := r.PathValue(name)
	if v == "" || len(v) > 100 {
		writeErr(w, http.StatusBadRequest, "invalid data store name")
		return "", false
	}
	return v, true
}

func (s *Server) listEntries(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	ds, ok := storeName(w, r, "ds")
	if !ok {
		return
	}
	scope := q(r, "scope")
	if scope == "" {
		scope = "-" // all scopes
	}
	res, err := s.oc.ListEntries(r.Context(), u, ds, scope, q(r, "prefix"), q(r, "pageToken"), qInt(r, "pageSize", 100))
	if err != nil {
		fail(w, err)
		return
	}
	if res.Entries == nil {
		res.Entries = []opencloud.EntryRef{}
	}
	writeJSON(w, http.StatusOK, res)
}

func entryKey(w http.ResponseWriter, r *http.Request) (key, scope string, ok bool) {
	key, scope = q(r, "key"), q(r, "scope")
	if key == "" || len(key) > 50 {
		writeErr(w, http.StatusBadRequest, "query param key (1-50 chars) required")
		return "", "", false
	}
	if scope == "" {
		scope = "global"
	}
	return key, scope, true
}

func (s *Server) getEntry(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	ds, ok := storeName(w, r, "ds")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	e, err := s.oc.GetEntry(r.Context(), u, ds, scope, key, q(r, "revision"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// putEntry body: {"value": <any JSON>, "users": ["123"], "attributes": {...}, "etag": "..."}
func (s *Server) putEntry(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	ds, ok := storeName(w, r, "ds")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	var body struct {
		opencloud.EntryWrite
		Etag string `json:"etag"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	before := s.currentValue(r, u, ds, scope, key)
	e, err := s.oc.PutEntry(r.Context(), u, ds, scope, key, body.EntryWrite, body.Etag)
	s.audit.Write(audit.Event{Action: "entry.put", Universe: u, Target: ds + "/" + scope + "/" + key, Detail: body.EntryWrite,
		Before: before, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	ds, ok := storeName(w, r, "ds")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	before := s.currentValue(r, u, ds, scope, key)
	err := s.oc.DeleteEntry(r.Context(), u, ds, scope, key)
	s.audit.Write(audit.Event{Action: "entry.delete", Universe: u, Target: ds + "/" + scope + "/" + key, Before: before,
		OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// currentValue returns the full entry before a write (for the audit log), or nil.
func (s *Server) currentValue(r *http.Request, u, ds, scope, key string) json.RawMessage {
	e, err := s.oc.GetEntry(r.Context(), u, ds, scope, key, "")
	if err != nil {
		return nil
	}
	b, _ := json.Marshal(e)
	return b
}

func (s *Server) listRevisions(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	ds, ok := storeName(w, r, "ds")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	raw, err := s.oc.ListRevisions(r.Context(), u, ds, scope, key, q(r, "pageToken"), qInt(r, "pageSize", 20))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

// ---------------------------------------------------------------- ordered

func (s *Server) listOrdered(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	ods, ok := storeName(w, r, "ods")
	if !ok {
		return
	}
	res, err := s.oc.ListOrdered(r.Context(), u, ods, q(r, "scope"), q(r, "order") != "asc", q(r, "filter"), q(r, "pageToken"), qInt(r, "pageSize", 50))
	if err != nil {
		fail(w, err)
		return
	}
	if res.Entries == nil {
		res.Entries = []opencloud.OrderedEntry{}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) getOrdered(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	ods, ok := storeName(w, r, "ods")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	e, err := s.oc.GetOrdered(r.Context(), u, ods, scope, key)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) putOrdered(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	ods, ok := storeName(w, r, "ods")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Value *int64 `json:"value"`
	}
	if err := readJSON(r, &body); err != nil || body.Value == nil {
		writeErr(w, http.StatusBadRequest, "body {\"value\": <integer>} required")
		return
	}
	var before json.RawMessage
	if e, err := s.oc.GetOrdered(r.Context(), u, ods, scope, key); err == nil {
		before, _ = json.Marshal(e)
	}
	e, err := s.oc.PutOrdered(r.Context(), u, ods, scope, key, *body.Value)
	s.audit.Write(audit.Event{Action: "ordered.put", Universe: u, Target: ods + "/" + scope + "/" + key, Detail: *body.Value,
		Before: before, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) deleteOrdered(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	ods, ok := storeName(w, r, "ods")
	if !ok {
		return
	}
	key, scope, ok := entryKey(w, r)
	if !ok {
		return
	}
	var before json.RawMessage
	if e, err := s.oc.GetOrdered(r.Context(), u, ods, scope, key); err == nil {
		before, _ = json.Marshal(e)
	}
	err := s.oc.DeleteOrdered(r.Context(), u, ods, scope, key)
	s.audit.Write(audit.Event{Action: "ordered.delete", Universe: u, Target: ods + "/" + scope + "/" + key, Before: before,
		OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- bans

func (s *Server) listBans(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	raw, err := s.oc.ListBans(r.Context(), u, q(r, "pageToken"), qInt(r, "pageSize", 50))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

func (s *Server) banLogs(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	user := q(r, "userId")
	if user != "" && !digitsOnly(user) {
		writeErr(w, http.StatusBadRequest, "invalid userId")
		return
	}
	raw, err := s.oc.BanLogs(r.Context(), u, user, q(r, "pageToken"), qInt(r, "pageSize", 50))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

func (s *Server) getBan(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok {
		return
	}
	user := r.PathValue("user")
	if !digitsOnly(user) {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return
	}
	raw, err := s.oc.GetBan(r.Context(), u, user)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

// setBan body: {"active": true, "durationSeconds": 86400, "displayReason": "...", "privateReason": "...", "excludeAltAccounts": false}
// active=false lifts the ban.
func (s *Server) setBan(w http.ResponseWriter, r *http.Request) {
	u, ok := uni(w, r)
	if !ok || !confirmed(w, r) {
		return
	}
	user := r.PathValue("user")
	if !digitsOnly(user) {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var body opencloud.BanRequest
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.DisplayReason) > 400 || len(body.PrivateReason) > 1000 || body.DurationSeconds < 0 {
		writeErr(w, http.StatusBadRequest, "displayReason max 400, privateReason max 1000, durationSeconds >= 0")
		return
	}
	before, _ := s.oc.GetBan(r.Context(), u, user)
	raw, err := s.oc.SetBan(r.Context(), u, user, body)
	action := "ban.set"
	if !body.Active {
		action = "ban.lift"
	}
	s.audit.Write(audit.Event{Action: action, Universe: u, Target: "user " + user, Detail: body, Before: before,
		OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, raw)
}

// ---------------------------------------------------------------- users

func (s *Server) lookupUser(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(q(r, "q"))
	if query == "" || len(query) > 40 {
		writeErr(w, http.StatusBadRequest, "query param q (username or user id) required")
		return
	}
	u, err := s.web.Lookup(r.Context(), query)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// batchUsers: ?ids=1,2,3 (max 100) -> {users:[{id,name,displayName,headshot}]}
func (s *Server) batchUsers(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	for _, p := range strings.Split(q(r, "ids"), ",") {
		p = strings.TrimSpace(p)
		if !digitsOnly(p) {
			continue
		}
		var n int64
		for _, c := range p {
			n = n*10 + int64(c-'0')
		}
		if n > 0 {
			ids = append(ids, n)
		}
	}
	if len(ids) == 0 || len(ids) > 100 {
		writeErr(w, http.StatusBadRequest, "query param ids (1-100 numeric ids, comma separated) required")
		return
	}
	users, err := s.web.Batch(r.Context(), ids)
	if err != nil && len(users) == 0 {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// ---------------------------------------------------------------- backups

func (s *Server) listSnapshots(w http.ResponseWriter, r *http.Request) {
	u := q(r, "universe")
	if u != "" && !digitsOnly(u) {
		writeErr(w, http.StatusBadRequest, "invalid universe id")
		return
	}
	snaps, err := s.bk.Snapshots(u)
	if err != nil {
		fail(w, err)
		return
	}
	if snaps == nil {
		snaps = []backup.SnapshotInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snaps})
}

func (s *Server) startBackup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Universe string `json:"universe"`
	}
	if err := readJSON(r, &body); err != nil || !digitsOnly(body.Universe) {
		writeErr(w, http.StatusBadRequest, "body {\"universe\": \"<id>\"} required")
		return
	}
	job, err := s.bk.Start(body.Universe, "manual")
	if errors.Is(err, backup.ErrBusy) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "job": job})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.audit.Write(audit.Event{Action: "backup.start", Universe: body.Universe, Target: job.Snapshot, OK: true, Remote: remote(r)})
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.bk.Jobs()})
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	j := s.bk.Job(r.PathValue("id"))
	if j == nil {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !s.bk.Cancel(r.PathValue("id")) {
		writeErr(w, http.StatusNotFound, "no running job with that id")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) getManifest(w http.ResponseWriter, r *http.Request) {
	man, err := s.bk.Manifest(r.PathValue("u"), r.PathValue("snap"))
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "snapshot not found")
			return
		}
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, man)
}

// snapshotEntries: ?file=<store file from manifest>&prefix=&offset=&limit=&values=1
func (s *Server) snapshotEntries(w http.ResponseWriter, r *http.Request) {
	lines, total, err := s.bk.Entries(r.PathValue("u"), r.PathValue("snap"), q(r, "file"), q(r, "prefix"),
		qInt(r, "offset", 0), qInt(r, "limit", 100), q(r, "values") == "1")
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "snapshot or store not found")
			return
		}
		fail(w, err)
		return
	}
	if lines == nil {
		lines = []backup.Line{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": lines, "total": total})
}

func (s *Server) snapshotEntry(w http.ResponseWriter, r *http.Request) {
	l, err := s.bk.Find(r.PathValue("u"), r.PathValue("snap"), q(r, "file"), q(r, "scope"), q(r, "key"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, "entry not found in this snapshot")
			return
		}
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// downloadStoreFile streams one store file of a snapshot as a file download.
func (s *Server) downloadStoreFile(w http.ResponseWriter, r *http.Request) {
	u, snap, file := r.PathValue("u"), r.PathValue("snap"), q(r, "file")
	path, err := s.bk.StoreFilePath(u, snap, file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file tidak ada di snapshot ini")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := fmt.Sprintf("backup-%s-%s-%s", u, snap, file)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// downloadSnapshot streams a whole snapshot (manifest + store files) as a zip.
func (s *Server) downloadSnapshot(w http.ResponseWriter, r *http.Request) {
	u, snap := r.PathValue("u"), r.PathValue("snap")
	if _, err := s.bk.Manifest(u, snap); err != nil {
		writeErr(w, http.StatusNotFound, "snapshot tidak ditemukan")
		return
	}
	name := fmt.Sprintf("backup-%s-%s.zip", u, snap)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	if err := s.bk.WriteZip(w, u, snap); err != nil {
		// headers are already on the wire, so all that is left is a log line
		s.logger.Printf("zip %s/%s: %v", u, snap, err)
	}
}

// restoreEntry body: {"file": "<store file>", "store": "<data store name>", "scope": "global", "key": "..."}
// Writes the backed-up value back to the live data store (standard stores only).
func (s *Server) restoreEntry(w http.ResponseWriter, r *http.Request) {
	u := r.PathValue("u")
	if !digitsOnly(u) || !confirmed(w, r) {
		if !digitsOnly(u) {
			writeErr(w, http.StatusBadRequest, "invalid universe id")
		}
		return
	}
	var body struct{ File, Store, Scope, Key string }
	if err := readJSON(r, &body); err != nil || body.File == "" || body.Store == "" || body.Key == "" {
		writeErr(w, http.StatusBadRequest, "body {file, store, scope, key} required")
		return
	}
	if strings.HasPrefix(body.File, "ordered__") {
		writeErr(w, http.StatusBadRequest, "restore of ordered data stores: use PUT /ordered/{store}/entry with the backed-up value")
		return
	}
	line, err := s.bk.Find(u, r.PathValue("snap"), body.File, body.Scope, body.Key)
	if err != nil {
		writeErr(w, http.StatusNotFound, "entry not found in this snapshot")
		return
	}
	before := s.currentValue(r, u, body.Store, line.Scope, line.Key)
	e, err := s.oc.PutEntry(r.Context(), u, body.Store, line.Scope, line.Key,
		opencloud.EntryWrite{Value: line.Value, Users: line.Users, Attributes: line.Attributes}, "")
	s.audit.Write(audit.Event{Action: "entry.restore", Universe: u, Target: body.Store + "/" + line.Scope + "/" + line.Key,
		Detail: map[string]string{"snapshot": r.PathValue("snap"), "revision": line.RevisionID}, Before: before,
		OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// ---------------------------------------------------------------- audit

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	n := qInt(r, "limit", 100)
	if n <= 0 || n > 1000 {
		n = 100
	}
	events, err := s.audit.Recent(n)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
