// Package backup copies every standard data store entry of a universe (plus the
// configured ordered data stores) into local files:
//
//	data/backups/<universe>/<snapshot>/manifest.json
//	data/backups/<universe>/<snapshot>/<escaped store name>.ndjson   one entry per line
//	data/backups/<universe>/<snapshot>/ordered__<store>__<scope>.ndjson
//
// A snapshot is written into "<snapshot>.partial" and renamed when complete, so a
// crashed or cancelled run never looks like a finished backup.
package backup

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/opencloud"
)

type Line struct {
	Scope              string          `json:"scope"`
	Key                string          `json:"key"`
	RevisionID         string          `json:"revisionId,omitempty"`
	RevisionCreateTime string          `json:"revisionCreateTime,omitempty"`
	CreateTime         string          `json:"createTime,omitempty"`
	Users              []string        `json:"users,omitempty"`
	Attributes         json.RawMessage `json:"attributes,omitempty"`
	Value              json.RawMessage `json:"value,omitempty"` // omitted only in key listings without values=1
}

type StoreStat struct {
	Name    string `json:"name"`
	File    string `json:"file"`
	Ordered bool   `json:"ordered,omitempty"`
	Scope   string `json:"scope,omitempty"`
	Entries int    `json:"entries"`
	Errors  int    `json:"errors"`
	Bytes   int64  `json:"bytes"`
}

type Manifest struct {
	Universe     string      `json:"universe"`
	Snapshot     string      `json:"snapshot"`
	StartedAt    time.Time   `json:"startedAt"`
	FinishedAt   time.Time   `json:"finishedAt"`
	Stores       []StoreStat `json:"stores"`
	TotalEntries int         `json:"totalEntries"`
	TotalErrors  int         `json:"totalErrors"`
	Errors       []string    `json:"errors,omitempty"` // first 50
	Trigger      string      `json:"trigger"`          // manual / schedule
}

type Job struct {
	ID         string    `json:"id"`
	Universe   string    `json:"universe"`
	Trigger    string    `json:"trigger"`
	Status     string    `json:"status"` // running, done, failed, canceled
	Snapshot   string    `json:"snapshot"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	Stores     int       `json:"stores"`
	StoresDone int       `json:"storesDone"`
	Entries    int64     `json:"entries"`
	Errors     int64     `json:"errors"`
	Current    string    `json:"current,omitempty"`
	Error      string    `json:"error,omitempty"`

	cancel context.CancelFunc
}

type Manager struct {
	oc      *opencloud.Client
	cfg     *config.Config
	root    string
	mu      sync.Mutex
	jobs    map[string]*Job
	active  map[string]*Job // universe -> running job
	ordered []config.OrderedSpec
}

func NewManager(oc *opencloud.Client, cfg *config.Config) (*Manager, error) {
	root := filepath.Join(cfg.DataDir, "backups")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{oc: oc, cfg: cfg, root: root, jobs: map[string]*Job{}, active: map[string]*Job{}, ordered: cfg.BackupOrdered}
	m.cleanupPartials()
	return m, nil
}

var ErrBusy = errors.New("a backup for this universe is already running")

// Start launches a backup in the background and returns its job.
func (m *Manager) Start(universe, trigger string) (*Job, error) {
	if !validID(universe) {
		return nil, fmt.Errorf("invalid universe id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.active[universe]; j != nil {
		return j.snapshotCopy(), ErrBusy
	}
	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{
		ID: fmt.Sprintf("%s-%d", universe, now.UnixNano()), Universe: universe, Trigger: trigger,
		Status: "running", Snapshot: now.Format("20060102-150405"), StartedAt: now, cancel: cancel,
	}
	m.jobs[j.ID] = j
	m.active[universe] = j
	go m.run(ctx, j)
	return j.snapshotCopy(), nil
}

func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil || j.Status != "running" {
		return false
	}
	j.cancel()
	return true
}

func (m *Manager) Jobs() []*Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, j.snapshotCopy())
	}
	sort.Slice(out, func(a, b int) bool { return out[a].StartedAt.After(out[b].StartedAt) })
	return out
}

func (m *Manager) Job(id string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[id]; j != nil {
		return j.snapshotCopy()
	}
	return nil
}

func (j *Job) snapshotCopy() *Job {
	c := *j
	c.cancel = nil
	c.Entries = atomic.LoadInt64(&j.Entries)
	c.Errors = atomic.LoadInt64(&j.Errors)
	return &c
}

func (m *Manager) update(j *Job, fn func(*Job)) {
	m.mu.Lock()
	fn(j)
	m.mu.Unlock()
}

func (m *Manager) run(ctx context.Context, j *Job) {
	err := m.backup(ctx, j)
	m.mu.Lock()
	defer m.mu.Unlock()
	j.FinishedAt = time.Now().UTC()
	j.Current = ""
	switch {
	case err == nil:
		j.Status = "done"
	case errors.Is(err, context.Canceled):
		j.Status = "canceled"
	default:
		j.Status = "failed"
		j.Error = err.Error()
	}
	delete(m.active, j.Universe)
	// keep the job list short
	if len(m.jobs) > 50 {
		var old []*Job
		for _, x := range m.jobs {
			if x.Status != "running" {
				old = append(old, x)
			}
		}
		sort.Slice(old, func(a, b int) bool { return old[a].StartedAt.Before(old[b].StartedAt) })
		for i := 0; i < len(old)-30; i++ {
			delete(m.jobs, old[i].ID)
		}
	}
}

func (m *Manager) backup(ctx context.Context, j *Job) error {
	udir := filepath.Join(m.root, j.Universe)
	final := filepath.Join(udir, j.Snapshot)
	tmp := final + ".partial"
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()

	man := Manifest{Universe: j.Universe, Snapshot: j.Snapshot, StartedAt: j.StartedAt, Trigger: j.Trigger}
	var errMu sync.Mutex
	noteErr := func(msg string) {
		atomic.AddInt64(&j.Errors, 1)
		errMu.Lock()
		if len(man.Errors) < 50 {
			man.Errors = append(man.Errors, msg)
		}
		errMu.Unlock()
	}

	m.update(j, func(j *Job) { j.Current = "listing data stores" })
	stores, err := m.oc.AllDataStores(ctx, j.Universe)
	if err != nil {
		return fmt.Errorf("list data stores: %w", err)
	}
	var ordered []config.OrderedSpec
	for _, o := range m.ordered {
		if o.Universe == j.Universe {
			ordered = append(ordered, o)
		}
	}
	m.update(j, func(j *Job) { j.Stores = len(stores) + len(ordered) })

	for _, ds := range stores {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.update(j, func(j *Job) { j.Current = ds.ID })
		st, err := m.backupStore(ctx, j, tmp, ds.ID, noteErr)
		if err != nil {
			return fmt.Errorf("data store %q: %w", ds.ID, err)
		}
		man.Stores = append(man.Stores, st)
		m.update(j, func(j *Job) { j.StoresDone++ })
	}
	for _, o := range ordered {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.update(j, func(j *Job) { j.Current = "ordered " + o.Store })
		st, err := m.backupOrdered(ctx, j, tmp, o)
		if err != nil {
			noteErr(fmt.Sprintf("ordered %s/%s: %v", o.Store, o.Scope, err))
		} else {
			man.Stores = append(man.Stores, st)
		}
		m.update(j, func(j *Job) { j.StoresDone++ })
	}

	for _, s := range man.Stores {
		man.TotalEntries += s.Entries
		man.TotalErrors += s.Errors
	}
	man.FinishedAt = time.Now().UTC()
	b, _ := json.MarshalIndent(man, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	ok = true
	m.prune(j.Universe)
	return nil
}

func storeFile(name string) string { return url.PathEscape(name) + ".ndjson" }

func (m *Manager) backupStore(ctx context.Context, j *Job, dir, ds string, noteErr func(string)) (StoreStat, error) {
	st := StoreStat{Name: ds, File: storeFile(ds)}
	f, err := os.OpenFile(filepath.Join(dir, st.File), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return st, err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	refs := make(chan opencloud.EntryRef, 64)
	type result struct {
		line Line
		err  error
		ref  opencloud.EntryRef
	}
	results := make(chan result, 64)
	workers := m.cfg.BackupWorkers
	if workers < 1 {
		workers = 1
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ref := range refs {
				e, err := m.oc.GetEntry(ctx, j.Universe, ds, ref.Scope, ref.Key, "")
				if err != nil {
					results <- result{err: err, ref: ref}
					continue
				}
				results <- result{ref: ref, line: Line{
					Scope: ref.Scope, Key: ref.Key, RevisionID: e.RevisionID, RevisionCreateTime: e.RevisionCreateTime,
					CreateTime: e.CreateTime, Users: e.Users, Attributes: e.Attributes, Value: e.Value,
				}}
			}
		}()
	}

	// lister: every scope ("-"), all pages
	listErr := make(chan error, 1)
	go func() {
		defer close(refs)
		token := ""
		for {
			page, err := m.oc.ListEntries(ctx, j.Universe, ds, "-", "", token, 256)
			if err != nil {
				listErr <- err
				return
			}
			for _, r := range page.Entries {
				select {
				case refs <- r:
				case <-ctx.Done():
					listErr <- ctx.Err()
					return
				}
			}
			if page.NextPageToken == "" {
				listErr <- nil
				return
			}
			token = page.NextPageToken
		}
	}()
	go func() { wg.Wait(); close(results) }()

	for r := range results {
		if r.err != nil {
			if opencloud.IsNotFound(r.err) { // deleted between list and get
				continue
			}
			st.Errors++
			noteErr(fmt.Sprintf("%s/%s/%s: %v", ds, r.ref.Scope, r.ref.Key, r.err))
			continue
		}
		b, err := json.Marshal(r.line)
		if err != nil {
			st.Errors++
			noteErr(fmt.Sprintf("%s/%s: encode: %v", ds, r.ref.Key, err))
			continue
		}
		n, _ := w.Write(append(b, '\n'))
		st.Bytes += int64(n)
		st.Entries++
		atomic.AddInt64(&j.Entries, 1)
	}
	if err := <-listErr; err != nil {
		return st, err
	}
	return st, ctx.Err()
}

func (m *Manager) backupOrdered(ctx context.Context, j *Job, dir string, o config.OrderedSpec) (StoreStat, error) {
	st := StoreStat{Name: o.Store, Ordered: true, Scope: o.Scope,
		File: "ordered__" + url.PathEscape(o.Store) + "__" + url.PathEscape(o.Scope) + ".ndjson"}
	f, err := os.OpenFile(filepath.Join(dir, st.File), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return st, err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	token := ""
	for {
		page, err := m.oc.ListOrdered(ctx, j.Universe, o.Store, o.Scope, true, "", token, 100)
		if err != nil {
			return st, err
		}
		for _, e := range page.Entries {
			b, _ := json.Marshal(Line{Scope: o.Scope, Key: e.ID, Value: e.Value})
			n, _ := w.Write(append(b, '\n'))
			st.Bytes += int64(n)
			st.Entries++
			atomic.AddInt64(&j.Entries, 1)
		}
		if page.NextPageToken == "" {
			return st, nil
		}
		token = page.NextPageToken
	}
}

// ---------------------------------------------------------------- reading backups

type SnapshotInfo struct {
	Universe     string    `json:"universe"`
	Snapshot     string    `json:"snapshot"`
	StartedAt    time.Time `json:"startedAt"`
	FinishedAt   time.Time `json:"finishedAt"`
	TotalEntries int       `json:"totalEntries"`
	TotalErrors  int       `json:"totalErrors"`
	Stores       int       `json:"stores"`
	Trigger      string    `json:"trigger"`
}

func (m *Manager) Snapshots(universe string) ([]SnapshotInfo, error) {
	var out []SnapshotInfo
	unis := []string{universe}
	if universe == "" {
		ents, err := os.ReadDir(m.root)
		if err != nil {
			return nil, err
		}
		unis = nil
		for _, e := range ents {
			if e.IsDir() && validID(e.Name()) {
				unis = append(unis, e.Name())
			}
		}
	} else if !validID(universe) {
		return nil, fmt.Errorf("invalid universe id")
	}
	for _, u := range unis {
		ents, err := os.ReadDir(filepath.Join(m.root, u))
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() || strings.HasSuffix(e.Name(), ".partial") {
				continue
			}
			man, err := m.Manifest(u, e.Name())
			if err != nil {
				continue
			}
			out = append(out, SnapshotInfo{Universe: u, Snapshot: man.Snapshot, StartedAt: man.StartedAt, FinishedAt: man.FinishedAt,
				TotalEntries: man.TotalEntries, TotalErrors: man.TotalErrors, Stores: len(man.Stores), Trigger: man.Trigger})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].StartedAt.After(out[b].StartedAt) })
	return out, nil
}

func (m *Manager) snapDir(universe, snapshot string) (string, error) {
	if !validID(universe) || !validSnap(snapshot) {
		return "", fmt.Errorf("invalid universe or snapshot")
	}
	return filepath.Join(m.root, universe, snapshot), nil
}

// StoreFilePath validates a store file name and returns its path, so the API can stream
// one .ndjson file to the browser.
func (m *Manager) StoreFilePath(universe, snapshot, file string) (string, error) {
	dir, err := m.snapDir(universe, snapshot)
	if err != nil {
		return "", err
	}
	if file == "" || strings.ContainsAny(file, `/\`) || !strings.HasSuffix(file, ".ndjson") {
		return "", fmt.Errorf("invalid store file")
	}
	return filepath.Join(dir, file), nil
}

// WriteZip streams a whole snapshot (manifest + every store file) as a zip archive.
func (m *Manager) WriteZip(w io.Writer, universe, snapshot string) error {
	dir, err := m.snapDir(universe, snapshot)
	if err != nil {
		return err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	for _, e := range ents {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".partial") {
			continue
		}
		if err := zipOne(zw, filepath.Join(dir, e.Name()), e.Name()); err != nil {
			zw.Close()
			return err
		}
	}
	return zw.Close()
}

func zipOne(zw *zip.Writer, path, name string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(st)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	dst, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}

func (m *Manager) Manifest(universe, snapshot string) (*Manifest, error) {
	dir, err := m.snapDir(universe, snapshot)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var man Manifest
	return &man, json.Unmarshal(b, &man)
}

// Entries reads one store file of a snapshot. prefix filters keys; offset/limit page.
func (m *Manager) Entries(universe, snapshot, file, prefix string, offset, limit int, withValues bool) ([]Line, int, error) {
	dir, err := m.snapDir(universe, snapshot)
	if err != nil {
		return nil, 0, err
	}
	if file == "" || strings.ContainsAny(file, `/\`) || !strings.HasSuffix(file, ".ndjson") {
		return nil, 0, fmt.Errorf("invalid store file")
	}
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []Line
	total := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	for sc.Scan() {
		var l Line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			continue
		}
		if prefix != "" && !strings.HasPrefix(l.Key, prefix) {
			continue
		}
		if total >= offset && len(out) < limit {
			if !withValues {
				l.Value, l.Attributes = nil, nil
			}
			out = append(out, l)
		}
		total++
	}
	return out, total, sc.Err()
}

// Find returns one entry (scope+key) from a snapshot store file.
func (m *Manager) Find(universe, snapshot, file, scope, key string) (*Line, error) {
	dir, err := m.snapDir(universe, snapshot)
	if err != nil {
		return nil, err
	}
	if file == "" || strings.ContainsAny(file, `/\`) || !strings.HasSuffix(file, ".ndjson") {
		return nil, fmt.Errorf("invalid store file")
	}
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if scope == "" {
		scope = "global"
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	for sc.Scan() {
		var l Line
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.Key == key && l.Scope == scope {
			return &l, nil
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return nil, os.ErrNotExist
}

// ---------------------------------------------------------------- housekeeping

func (m *Manager) prune(universe string) {
	snaps, err := m.Snapshots(universe)
	if err != nil || len(snaps) <= m.cfg.BackupKeep {
		return
	}
	for _, s := range snaps[m.cfg.BackupKeep:] { // newest first
		if dir, err := m.snapDir(universe, s.Snapshot); err == nil {
			os.RemoveAll(dir)
		}
	}
}

func (m *Manager) cleanupPartials() {
	unis, _ := os.ReadDir(m.root)
	for _, u := range unis {
		snaps, _ := os.ReadDir(filepath.Join(m.root, u.Name()))
		for _, s := range snaps {
			if strings.HasSuffix(s.Name(), ".partial") {
				os.RemoveAll(filepath.Join(m.root, u.Name(), s.Name()))
			}
		}
	}
}

// RunScheduler backs up the given universes one after another every interval.
func (m *Manager) RunScheduler(ctx context.Context, interval time.Duration, universes func() []string, logf func(string, ...any)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, u := range universes() {
			job, err := m.Start(u, "schedule")
			if err != nil {
				logf("scheduled backup %s: %v", u, err)
				continue
			}
			for { // wait for this universe before starting the next (shared rate budget)
				if ctx.Err() != nil {
					return
				}
				cur := m.Job(job.ID)
				if cur == nil || cur.Status != "running" {
					if cur != nil {
						logf("scheduled backup %s: %s (%d entries, %d errors)", u, cur.Status, cur.Entries, cur.Errors)
					}
					break
				}
				time.Sleep(5 * time.Second)
			}
		}
	}
}

func validID(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func validSnap(s string) bool {
	if len(s) != 15 {
		return false
	}
	for i, r := range s {
		if i == 8 {
			if r != '-' {
				return false
			}
		} else if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
