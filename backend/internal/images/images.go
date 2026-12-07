// Package images uploads pictures to Roblox as group assets (Image or Decal). It is kept
// apart from the music feature: these files come from the browser instead of a link, so
// the API layer stores them on disk first and this package only talks to Open Cloud.
package images

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/opencloud"
	"hihu-dashboard/internal/robloxweb"
)

const (
	// Roblox rejects a displayName longer than 50 characters.
	displayNameMax = 50
	descriptionMax = 400
	// MaxFileBytes is Roblox's per-asset file limit.
	MaxFileBytes = opencloud.MaxAssetBytes
	// MaxPixels is Roblox's largest accepted image (8000x8000).
	MaxPixels = 8000

	operationWait = 4 * time.Minute
	operationPoll = 2 * time.Second
)

// AssetTypes are the two shapes an uploaded picture can take.
var AssetTypes = []string{"Image", "Decal"}

// Asset is one uploaded picture.
type Asset struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	AssetType  string    `json:"assetType"` // Image | Decal
	AssetID    string    `json:"assetId,omitempty"`
	Moderation string    `json:"moderation,omitempty"`
	File       string    `json:"file"`
	Bytes      int64     `json:"bytes"`
	Width      int       `json:"width,omitempty"`
	Height     int       `json:"height,omitempty"`
	Status     string    `json:"status"` // pending, uploading, uploaded, failed
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Rejected reports whether moderation refused the asset, so it can be uploaded again.
func (a Asset) Rejected() bool { return a.AssetID != "" && a.Moderation == "Rejected" }

// Uploadable reports whether the asset may be (re)uploaded.
func (a Asset) Uploadable() bool {
	if a.AssetID == "" {
		return a.Status == "pending" || a.Status == "failed"
	}
	return a.Rejected()
}

// ---------------------------------------------------------------- store

type Store struct {
	mu     sync.Mutex
	path   string
	assets []*Asset
}

func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(b) > 0 {
			if err := json.Unmarshal(b, &s.assets); err != nil {
				return nil, fmt.Errorf("baca %s: %w", path, err)
			}
		}
	case os.IsNotExist(err):
	default:
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.assets, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List returns copies, newest first.
func (s *Store) List() []Asset {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Asset, 0, len(s.assets))
	for i := len(s.assets) - 1; i >= 0; i-- {
		out = append(out, *s.assets[i])
	}
	return out
}

func (s *Store) Get(id string) (Asset, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.assets {
		if a.ID == id {
			return *a, true
		}
	}
	return Asset{}, false
}

func (s *Store) Add(a *Asset) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.assets = append(s.assets, a)
	return s.saveLocked()
}

func (s *Store) Update(id string, fn func(*Asset)) (Asset, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.assets {
		if a.ID != id {
			continue
		}
		fn(a)
		s.saveLocked()
		return *a, true
	}
	return Asset{}, false
}

func (s *Store) Remove(id string) (Asset, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.assets {
		if a.ID != id {
			continue
		}
		removed := *a
		s.assets = append(s.assets[:i], s.assets[i+1:]...)
		s.saveLocked()
		return removed, true
	}
	return Asset{}, false
}

// ResetUploading clears rows left mid-flight by a crash.
func (s *Store) ResetUploading() {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, a := range s.assets {
		if a.Status == "uploading" {
			a.Status = "pending"
			a.Error = ""
			changed = true
		}
	}
	if changed {
		s.saveLocked()
	}
}

// ---------------------------------------------------------------- jobs

type Item struct {
	Index   int    `json:"index"`
	Name    string `json:"name"`
	AssetID string `json:"assetId,omitempty"`
	Status  string `json:"status"` // pending, running, done, failed
	Stage   string `json:"stage,omitempty"`
	Error   string `json:"error,omitempty"`
}

type JobView struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"` // running, done, failed, canceled
	AssetType  string     `json:"assetType"`
	Total      int        `json:"total"`
	Done       int        `json:"done"`
	Failed     int        `json:"failed"`
	Current    string     `json:"current,omitempty"`
	Stage      string     `json:"stage,omitempty"`
	Items      []Item     `json:"items"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type Job struct {
	mu   sync.Mutex
	view JobView
	stop context.CancelFunc
}

func (j *Job) set(fn func(*JobView)) {
	j.mu.Lock()
	fn(&j.view)
	j.mu.Unlock()
}

func (j *Job) View() JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := j.view
	v.Items = append([]Item(nil), j.view.Items...)
	return v
}

func (j *Job) finish(status string) {
	j.set(func(v *JobView) {
		if v.Status == "canceled" {
			status = "canceled"
		}
		v.Status = status
		now := time.Now().UTC()
		v.FinishedAt = &now
		v.Current = ""
		v.Stage = ""
	})
}

// ---------------------------------------------------------------- manager

type Manager struct {
	dir     string
	filesDir string
	store   *Store
	oc      *opencloud.Client
	web     *robloxweb.Client
	groupCfg string

	mu   sync.Mutex
	jobs map[string]*Job

	gmu   sync.Mutex
	gID   string
	gName string
}

func New(cfg *config.Config, oc *opencloud.Client, web *robloxweb.Client) (*Manager, error) {
	dir := cfg.ImagesDir
	if dir == "" {
		dir = filepath.Join(cfg.DataDir, "images")
	}
	m := &Manager{
		dir:      dir,
		filesDir: filepath.Join(dir, "files"),
		oc:       oc,
		web:      web,
		groupCfg: cfg.MusicGroupID,
		jobs:     map[string]*Job{},
	}
	if err := os.MkdirAll(m.filesDir, 0o700); err != nil {
		return nil, err
	}
	st, err := OpenStore(filepath.Join(dir, "images.json"))
	if err != nil {
		return nil, err
	}
	st.ResetUploading()
	m.store = st
	return m, nil
}

func (m *Manager) Dir() string { return m.dir }

func (m *Manager) Assets() []Asset { return m.store.List() }

func (m *Manager) Asset(id string) (Asset, bool) { return m.store.Get(id) }

// FilePath is the absolute path of an asset's source picture.
func (m *Manager) FilePath(a Asset) string {
	if a.File == "" {
		return ""
	}
	return filepath.Join(m.filesDir, a.File)
}

// Group returns the community the assets belong to: MUSIC_GROUP_ID when set, otherwise
// the group ids on the API key's asset scope.
func (m *Manager) Group(ctx context.Context) (id, name string, err error) {
	m.gmu.Lock()
	defer m.gmu.Unlock()
	if m.gID != "" {
		return m.gID, m.gName, nil
	}
	if m.groupCfg != "" {
		m.gID = m.groupCfg
	} else {
		info, ierr := m.oc.Introspect(ctx)
		if ierr != nil {
			return "", "", fmt.Errorf("tidak bisa membaca izin API key: %w", ierr)
		}
		for _, s := range info.Scopes {
			if s.Name != "asset" {
				continue
			}
			for _, g := range s.GroupIDs {
				if g != "" {
					m.gID = g
					break
				}
			}
		}
		if m.gID == "" {
			return "", "", errors.New("API key tidak punya izin asset untuk group mana pun; set MUSIC_GROUP_ID di .env")
		}
	}
	if m.web != nil && m.gID != "" {
		if gid, perr := parseInt(m.gID); perr == nil {
			if n, nerr := m.web.GroupName(ctx, gid); nerr == nil {
				m.gName = n
			}
		}
	}
	return m.gID, m.gName, nil
}

// Save stores one uploaded picture under the working folder and records it as pending.
func (m *Manager) Save(name string, size int64, width, height int, assetType string, write func(string) error) (Asset, error) {
	id := newID()
	safe := slug(strings.TrimSuffix(name, filepath.Ext(name)))
	ext := strings.ToLower(filepath.Ext(name))
	fileName := id + "_" + safe + ext
	path := filepath.Join(m.filesDir, fileName)
	if err := write(path); err != nil {
		_ = os.Remove(path)
		return Asset{}, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return Asset{}, err
	}
	a := &Asset{
		ID: id, Name: strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name))),
		AssetType: assetType, File: fileName, Bytes: st.Size(),
		Width: width, Height: height, Status: "pending", CreatedAt: time.Now().UTC(),
	}
	if a.Name == "" {
		a.Name = safe
	}
	if err := m.store.Add(a); err != nil {
		return Asset{}, err
	}
	return *a, nil
}

// Upload sends the given assets to Roblox in the background.
func (m *Manager) Upload(ids []string) (*Job, error) {
	if len(ids) == 0 {
		return nil, errors.New("tidak ada gambar yang dipilih")
	}
	items := make([]Item, 0, len(ids))
	assetType := ""
	for i, id := range ids {
		a, ok := m.store.Get(id)
		if !ok {
			return nil, fmt.Errorf("gambar %s tidak ada di daftar", id)
		}
		if !a.Uploadable() {
			if a.AssetID != "" {
				return nil, fmt.Errorf("%q sudah terupload (asset %s, moderasi %s)", a.Name, a.AssetID, a.Moderation)
			}
			return nil, fmt.Errorf("%q belum siap diupload", a.Name)
		}
		if assetType == "" {
			assetType = a.AssetType
		}
		items = append(items, Item{Index: i + 1, Name: a.Name, Status: "pending"})
	}
	if assetType == "" {
		assetType = "Image"
	}

	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{
		view: JobView{
			ID: newID(), Status: "running", AssetType: assetType,
			Total: len(items), Items: items, StartedAt: time.Now().UTC(),
		},
		stop: cancel,
	}
	m.mu.Lock()
	m.jobs[j.view.ID] = j
	m.mu.Unlock()
	go func() {
		defer cancel()
		m.runUpload(ctx, j, ids)
	}()
	return j, nil
}

func (m *Manager) runUpload(ctx context.Context, j *Job, ids []string) {
	gid, gname, err := m.Group(ctx)
	if err != nil {
		j.set(func(v *JobView) { v.Error = err.Error() })
		j.finish("failed")
		return
	}
	label := gname
	if label == "" {
		label = "group " + gid
	}

	failed := 0
	for i, id := range ids {
		if ctx.Err() != nil {
			j.finish("canceled")
			return
		}
		a, ok := m.store.Get(id)
		if !ok {
			failed++
			j.set(func(v *JobView) {
				v.Items[i].Status = "failed"
				v.Items[i].Error = "gambar hilang dari daftar"
				v.Failed = failed
				v.Done = i + 1
			})
			continue
		}
		stage := func(s string) {
			j.set(func(v *JobView) {
				v.Stage = s
				v.Items[i].Stage = s
			})
		}
		j.set(func(v *JobView) {
			v.Current = a.Name
			v.Stage = "mengunggah"
			v.Items[i].Status = "running"
			v.Items[i].Stage = "mengunggah"
		})
		m.store.Update(id, func(a *Asset) { a.Status = "uploading" })

		assetID, moderation, uerr := m.uploadOne(ctx, gid, label, a, stage)
		if uerr != nil {
			failed++
			m.store.Update(id, func(a *Asset) {
				a.Status = "failed"
				a.Error = uerr.Error()
			})
			j.set(func(v *JobView) {
				v.Items[i].Status = "failed"
				v.Items[i].Stage = ""
				v.Items[i].Error = uerr.Error()
				v.Failed = failed
				v.Done = i + 1
			})
			continue
		}
		m.store.Update(id, func(a *Asset) {
			a.Status = "uploaded"
			a.AssetID = assetID
			a.Moderation = moderation
			a.Error = ""
		})
		j.set(func(v *JobView) {
			v.Items[i].Status = "done"
			v.Items[i].Stage = ""
			v.Items[i].AssetID = assetID
			v.Done = i + 1
		})
	}
	if failed > 0 {
		j.finish("failed")
		return
	}
	j.finish("done")
}

func (m *Manager) uploadOne(ctx context.Context, groupID, groupName string, a Asset, stage func(string)) (assetID, moderation string, err error) {
	path := m.FilePath(a)
	if path == "" {
		return "", "", errors.New("file gambar tidak ada")
	}
	if _, statErr := os.Stat(path); statErr != nil {
		return "", "", fmt.Errorf("file %s tidak bisa dibaca: %w", filepath.Base(path), statErr)
	}
	assetType := a.AssetType
	if assetType == "" {
		assetType = "Image"
	}
	name := shorten(a.Name, displayNameMax)
	if name == "" {
		name = "Gambar"
	}
	desc := fmt.Sprintf("%s - gambar %s. Diunggah lewat HIHU Dashboard.", groupName, strings.ToLower(assetType))
	if len([]rune(desc)) > descriptionMax {
		desc = string([]rune(desc)[:descriptionMax])
	}

	stage("mengunggah ke Roblox")
	op, err := m.oc.CreateAsset(ctx, opencloud.CreateAssetRequest{
		AssetType:   assetType,
		DisplayName: name,
		Description: desc,
		Creator:     opencloud.Creator{GroupID: groupID},
		FilePath:    path,
		ContentType: contentTypeOf(path),
	})
	if err != nil {
		return "", "", err
	}
	stage("menunggu Roblox memproses")
	done, err := m.waitOperation(ctx, op)
	if err != nil {
		return "", "", err
	}
	if msg := done.Failed(); msg != "" {
		return "", "", errors.New(msg)
	}
	if done.Response == nil || done.Response.AssetID == "" {
		return "", "", errors.New("upload selesai tanpa asset id")
	}
	return done.Response.AssetID.String(), done.Response.Moderation(), nil
}

func (m *Manager) waitOperation(ctx context.Context, op *opencloud.Operation) (*opencloud.Operation, error) {
	deadline := time.Now().Add(operationWait)
	cur := op
	for {
		if cur.Done {
			return cur, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("Roblox belum selesai memproses upload setelah 4 menit")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(operationPoll):
		}
		next, err := m.oc.GetOperation(ctx, cur.ID())
		if err != nil {
			return nil, err
		}
		cur = next
	}
}

// RefreshAsset updates the moderation state of one uploaded picture.
func (m *Manager) RefreshAsset(ctx context.Context, id string) (Asset, error) {
	a, ok := m.store.Get(id)
	if !ok {
		return Asset{}, errors.New("gambar tidak ada di daftar")
	}
	if a.AssetID == "" {
		return a, errors.New("gambar ini belum diupload")
	}
	meta, err := m.oc.GetAsset(ctx, a.AssetID)
	if err != nil {
		return a, err
	}
	mod := meta.Moderation()
	out, _ := m.store.Update(id, func(x *Asset) {
		if mod != "" {
			x.Moderation = mod
		}
		if meta.DisplayName != "" {
			x.Name = meta.DisplayName
		}
	})
	return out, nil
}

// Delete forgets one picture and removes its file.
func (m *Manager) Delete(id string) error {
	a, ok := m.store.Remove(id)
	if !ok {
		return errors.New("gambar tidak ada di daftar")
	}
	if a.File != "" {
		_ = os.Remove(filepath.Join(m.filesDir, a.File))
	}
	return nil
}

func (m *Manager) Job(id string) (JobView, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return JobView{}, false
	}
	return j.View(), true
}

func (m *Manager) CancelJob(id string) bool {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return false
	}
	if j.View().Status != "running" {
		return false
	}
	j.set(func(v *JobView) { v.Status = "canceled" })
	if j.stop != nil {
		j.stop()
	}
	return true
}

// ---------------------------------------------------------------- helpers

// ContentTypeOf maps an image extension to the type Roblox expects.
func ContentTypeOf(path string) string { return contentTypeOf(path) }

func contentTypeOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".bmp":
		return "image/bmp"
	case ".tga":
		return "image/tga"
	}
	return "application/octet-stream"
}

// AllowedExt reports whether Roblox accepts this picture format.
func AllowedExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".bmp", ".tga":
		return true
	}
	return false
}

// shorten cuts s to at most n characters, backing off to the last word.
func shorten(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexAny(cut, " \t-–—|/"); i >= 8 {
		cut = strings.TrimRight(cut[:i], " \t-–—|/.,:;!?")
	}
	return strings.TrimSpace(cut)
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	if out == "" {
		out = "gambar"
	}
	return out
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func parseInt(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }
