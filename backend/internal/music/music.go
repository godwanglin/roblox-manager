// Package music is the "Upload Music" feature: it pulls audio from links with yt-dlp,
// re-encodes it with ffmpeg at the requested speed (asetrate, so the pitch follows) and
// gain, splits anything longer than Roblox's 7 minute limit, and only then uploads the
// tracks the user picked as assets of the community group.
//
// Nothing is uploaded automatically: Process writes files and a local list, and Upload
// is a separate explicit step.
package music

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/opencloud"
	"hihu-dashboard/internal/robloxweb"
)

const (
	// MaxAssetSeconds is Roblox's audio duration limit (7 minutes).
	MaxAssetSeconds = 420.0
	// SplitSeconds keeps every part comfortably under that limit after re-encoding.
	SplitSeconds = 294
	// OutputSampleRate / OutputBitrate are what Roblox wants (<= 48 kHz, stereo).
	OutputSampleRate = 44100
	OutputBitrate    = "192k"
	// MaxLinksPerJob caps one paste of links.
	MaxLinksPerJob = 50

	fetchTimeout   = 20 * time.Minute
	operationWait  = 4 * time.Minute
	operationPoll  = 2 * time.Second
	// Roblox rejects a displayName longer than 50 characters ("Asset name length is
	// invalid"): 50 passes, 51 is refused.
	displayNameMax = 50
	descriptionMax = 400
)

// Speeds and Gains are the choices the UI offers; the backend accepts only these.
var (
	Speeds = []float64{1.5, 2, 2.4, 3, 3.5, 5, 8}
	Gains  = []float64{0, -2, -3, -5, -6, -8, -10, -12, -15, -20}
)

// Track is one processed audio file, and later the Roblox asset made from it.
type Track struct {
	ID         string    `json:"id"`
	Index      int       `json:"index"`
	Link       string    `json:"link,omitempty"`
	Title      string    `json:"title"`
	Speed      float64   `json:"speed"`
	GainDB     float64   `json:"gainDb"`
	InputSec   float64   `json:"inputSec"`
	OutputSec  float64   `json:"outputSec"`
	Bytes      int64     `json:"bytes"`
	File       string    `json:"file"`
	SourceFile string    `json:"sourceFile,omitempty"`
	Part       int       `json:"part,omitempty"`
	PartCount  int       `json:"partCount,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`

	Status      string `json:"status"` // processed, uploading, uploaded, failed
	AssetID     string `json:"assetId,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Moderation  string `json:"moderation,omitempty"`
	Error       string `json:"error,omitempty"`
}

// Rejected reports whether Roblox moderation refused this track's asset, so a new asset
// can be made from the same file.
func (t Track) Rejected() bool {
	return t.AssetID != "" && t.Moderation == "Rejected"
}

// Uploadable reports whether the track may be uploaded (or uploaded again).
func (t Track) Uploadable() bool {
	if t.AssetID == "" {
		return t.Status == "processed" || t.Status == "failed"
	}
	return t.Rejected()
}

// ---------------------------------------------------------------- store

// Store keeps the track list in one JSON file, rewritten atomically on every change.
type Store struct {
	mu     sync.Mutex
	path   string
	tracks []*Track
}

func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(b) > 0 {
			if err := json.Unmarshal(b, &s.tracks); err != nil {
				return nil, fmt.Errorf("baca %s: %w", path, err)
			}
		}
	case os.IsNotExist(err):
		// first run
	default:
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.tracks, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List returns copies of every track, newest first. Parts cut from one long track
// share a source file and are kept in order (Part 1, 2, 3 …) so they read top-down.
func (s *Store) List() []Track {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Track, 0, len(s.tracks))
	for i := len(s.tracks) - 1; i >= 0; i-- {
		out = append(out, *s.tracks[i])
	}
	for i := 0; i < len(out); {
		j := i + 1
		for j < len(out) && out[i].SourceFile != "" && out[j].SourceFile == out[i].SourceFile {
			j++
		}
		if j-i > 1 {
			run := out[i:j]
			sort.SliceStable(run, func(a, b int) bool { return run[a].Part < run[b].Part })
		}
		i = j
	}
	return out
}

func (s *Store) Get(id string) (Track, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tracks {
		if t.ID == id {
			return *t, true
		}
	}
	return Track{}, false
}

func (s *Store) Add(t *Track) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tracks = append(s.tracks, t)
	return s.saveLocked()
}

func (s *Store) Update(id string, fn func(*Track)) (Track, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tracks {
		if t.ID != id {
			continue
		}
		fn(t)
		s.saveLocked()
		return *t, true
	}
	return Track{}, false
}

// Remove deletes one track from the list and renumbers the parts that shared its source.
func (s *Store) Remove(id string) (Track, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, cur := range s.tracks {
		if cur.ID != id {
			continue
		}
		removed := *cur
		s.tracks = append(s.tracks[:i], s.tracks[i+1:]...)
		s.renumberLocked(removed.SourceFile)
		s.saveLocked()
		return removed, true
	}
	return Track{}, false
}

// NormalizeParts recomputes Part/PartCount of every split group on startup, so a list
// edited outside the running process still reads correctly.
func (s *Store) NormalizeParts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, t := range s.tracks {
		if t.PartCount > 0 && t.SourceFile != "" && !seen[t.SourceFile] {
			seen[t.SourceFile] = true
			s.renumberLocked(t.SourceFile)
		}
	}
	s.saveLocked()
}

// renumberLocked renumbers the parts cut from one source file. A group that is down to a
// single part becomes a normal track again (no "Part 2/3" without siblings).
func (s *Store) renumberLocked(source string) {
	if source == "" {
		return
	}
	var sibs []*Track
	for _, t := range s.tracks {
		if t.SourceFile == source && t.PartCount > 0 {
			sibs = append(sibs, t)
		}
	}
	sort.SliceStable(sibs, func(a, b int) bool { return sibs[a].Part < sibs[b].Part })
	for i, t := range sibs {
		if len(sibs) == 1 {
			t.Part, t.PartCount = 0, 0
			continue
		}
		t.Part, t.PartCount = i+1, len(sibs)
	}
}

// ResetUploading clears tracks left in "uploading" by a crash or a restart.
func (s *Store) ResetUploading() {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, t := range s.tracks {
		if t.Status == "uploading" {
			t.Status = "processed"
			t.Error = ""
			changed = true
		}
	}
	if changed {
		s.saveLocked()
	}
}

// ---------------------------------------------------------------- jobs

type Item struct {
	Index    int      `json:"index"`
	Link     string   `json:"link,omitempty"`
	Title    string   `json:"title,omitempty"`
	TrackIDs []string `json:"trackIds,omitempty"`
	AssetID  string   `json:"assetId,omitempty"`
	Status   string   `json:"status"`          // pending, running, done, failed
	Stage    string   `json:"stage,omitempty"` // mengunduh, mengonversi, memotong, …
	Error    string   `json:"error,omitempty"`
}

// JobView is the JSON copy of a job (Job itself carries a mutex).
type JobView struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`   // process, upload
	Status     string     `json:"status"` // running, done, failed, canceled
	Speed      float64    `json:"speed,omitempty"`
	GainDB     float64    `json:"gainDb"`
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

func (j *Job) set(fn func(v *JobView)) {
	j.mu.Lock()
	fn(&j.view)
	j.mu.Unlock()
}

// View returns a deep copy so the HTTP layer never races the worker.
func (j *Job) View() JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := j.view
	v.Items = append([]Item(nil), j.view.Items...)
	return v
}

func (j *Job) status() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.view.Status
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
	oc    *opencloud.Client
	web   *robloxweb.Client
	store *Store

	dir     string
	rawDir  string
	procDir string

	ytdlp   string
	ffmpeg  string
	ffprobe string

	groupCfg string // MUSIC_GROUP_ID, "" = read the group from the API key

	mu   sync.Mutex
	jobs map[string]*Job

	gmu   sync.Mutex
	gID   string
	gName string

	toolsMissing []string
}

// New prepares the music manager: it creates the work folders, loads the track list and
// checks that yt-dlp and ffmpeg exist (a missing tool only disables processing, the
// uploaded list still works).
func New(cfg *config.Config, oc *opencloud.Client, web *robloxweb.Client) (*Manager, error) {
	dir := cfg.MusicDir
	if dir == "" {
		dir = filepath.Join(cfg.DataDir, "music")
	}
	m := &Manager{
		oc:       oc,
		web:      web,
		dir:      dir,
		rawDir:   filepath.Join(dir, "raw"),
		procDir:  filepath.Join(dir, "processed"),
		ytdlp:    cfg.YtDlpPath,
		ffmpeg:   cfg.FFmpegPath,
		ffprobe:  cfg.FFprobePath,
		groupCfg: cfg.MusicGroupID,
		jobs:     map[string]*Job{},
	}
	if m.ytdlp == "" {
		m.ytdlp = "yt-dlp"
	}
	if m.ffmpeg == "" {
		m.ffmpeg = "ffmpeg"
	}
	if m.ffprobe == "" {
		m.ffprobe = "ffprobe"
	}
	for _, d := range []string{m.rawDir, m.procDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	for _, tool := range []string{m.ytdlp, m.ffmpeg, m.ffprobe} {
		if _, err := exec.LookPath(tool); err != nil {
			m.toolsMissing = append(m.toolsMissing, tool)
		}
	}
	st, err := OpenStore(filepath.Join(dir, "tracks.json"))
	if err != nil {
		return nil, err
	}
	st.ResetUploading()
	st.NormalizeParts()
	m.store = st
	return m, nil
}

func (m *Manager) Dir() string        { return m.dir }
func (m *Manager) ToolsMissing() []string { return append([]string(nil), m.toolsMissing...) }

// TrackPath is the absolute file of a track (preview + delete).
func (m *Manager) TrackPath(t Track) string {
	if t.File == "" {
		return ""
	}
	return filepath.Join(m.procDir, t.File)
}

func (m *Manager) Tracks() []Track { return m.store.List() }

func (m *Manager) Track(id string) (Track, bool) { return m.store.Get(id) }

// Group returns the community that assets are created in: MUSIC_GROUP_ID when set,
// otherwise the group ids the API key's asset scope names.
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
	if m.web != nil {
		if gid, perr := strconv.ParseInt(m.gID, 10, 64); perr == nil {
			if n, nerr := m.web.GroupName(ctx, gid); nerr == nil {
				m.gName = n
			}
		}
	}
	return m.gID, m.gName, nil
}

// ---------------------------------------------------------------- process

// CleanLinks turns a pasted textarea into a deduplicated list of links. It accepts a
// numbered list ("1. https://…"), bullets, "#1", links separated by commas or newlines,
// and bare hosts ("youtu.be/xxx"). The same video pasted twice (with different ?si=…)
// counts once.
func CleanLinks(raw []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(candidate string) {
		u := normalizeLink(candidate)
		if u == "" {
			return
		}
		key := linkKey(u)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, u)
	}
	for _, chunk := range raw {
		for _, part := range strings.FieldsFunc(chunk, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		}) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			// Take the URLs out of the token, so "1. https://…" and prose around a link work.
			if found := reURL.FindAllString(part, -1); len(found) > 0 {
				for _, f := range found {
					add(f)
				}
				continue
			}
			add(part)
		}
	}
	return out
}

var (
	// a URL inside free text (stops at whitespace, a comma, or quotes)
	reURL = regexp.MustCompile(`(?i)https?://[^\s,<>"']+`)
	// a list marker: "1.", "2)", "3:", "#4", "-", "•", "›", ">"
	reMarker = regexp.MustCompile(`^\s*(?:#?\d{1,3}\s*[.)\]:\-–—]|[-–—•*·>]+)\s*`)
)

// normalizeLink strips list markers and punctuation, and adds https:// to a bare host.
func normalizeLink(s string) string {
	s = reMarker.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "<>\"'`")
	s = strings.TrimRight(s, ".,;:!?)]}\"'")
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		// "youtu.be/xxx" or "www.youtube.com/watch?v=…" -> a real URL
		if strings.Contains(s, ".") && strings.Contains(s, "/") {
			s = "https://" + s
		}
	}
	return s
}

// linkKey identifies the same video behind different links ("youtu.be/<id>" and
// "youtube.com/watch?v=<id>", with or without tracking params).
func linkKey(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return s
	}
	host := strings.ToLower(strings.TrimPrefix(u.Host, "www."))
	var id string
	switch {
	case host == "youtu.be":
		id = strings.Trim(u.Path, "/")
	case strings.HasSuffix(host, "youtube.com") || host == "youtube-nocookie.com":
		p := strings.Trim(u.Path, "/")
		switch {
		case p == "watch":
			id = u.Query().Get("v")
		case strings.HasPrefix(p, "shorts/"), strings.HasPrefix(p, "embed/"), strings.HasPrefix(p, "live/"):
			id = p[strings.Index(p, "/")+1:]
		}
	}
	if id != "" {
		return "yt:" + id
	}
	q := u.Query()
	for _, k := range []string{"si", "feature", "pp", "ref", "utm_source", "utm_medium"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func validSpeed(v float64) bool {
	for _, s := range Speeds {
		if s == v {
			return true
		}
	}
	return false
}

func validGain(v float64) bool {
	for _, g := range Gains {
		if g == v {
			return true
		}
	}
	return false
}

// Process downloads and converts every link in the background. Nothing is uploaded.
func (m *Manager) Process(links []string, speed, gainDB float64) (*Job, error) {
	if len(m.toolsMissing) > 0 {
		return nil, fmt.Errorf("alat tidak ditemukan di PATH: %s", strings.Join(m.toolsMissing, ", "))
	}
	links = CleanLinks(links)
	if len(links) == 0 {
		return nil, errors.New("isi minimal satu link")
	}
	if len(links) > MaxLinksPerJob {
		return nil, fmt.Errorf("maksimal %d link sekali proses", MaxLinksPerJob)
	}
	if !validSpeed(speed) {
		return nil, fmt.Errorf("speed %v tidak didukung", speed)
	}
	if !validGain(gainDB) {
		return nil, fmt.Errorf("gain %v dB tidak didukung", gainDB)
	}

	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	items := make([]Item, len(links))
	for i, l := range links {
		items[i] = Item{Index: i + 1, Link: l, Status: "pending"}
	}
	j := &Job{
		view: JobView{
			ID: newID(), Kind: "process", Status: "running", Speed: speed, GainDB: gainDB,
			Total: len(links), Items: items, StartedAt: time.Now().UTC(),
		},
		stop: cancel,
	}
	m.mu.Lock()
	m.jobs[j.view.ID] = j
	m.mu.Unlock()
	go func() {
		defer cancel()
		m.runProcess(ctx, j)
	}()
	return j, nil
}

func (m *Manager) runProcess(ctx context.Context, j *Job) {
	failed := 0
	for i := range j.View().Items {
		if ctx.Err() != nil {
			j.finish("canceled")
			return
		}
		item := j.View().Items[i]
		j.set(func(v *JobView) {
			v.Current = item.Link
			v.Stage = "menyiapkan"
			v.Items[i].Status = "running"
			v.Items[i].Stage = "menyiapkan"
		})
		tracks, title, err := m.processOne(ctx, item.Index, item.Link, j.View().Speed, j.View().GainDB, func(stage string) {
			j.set(func(v *JobView) {
				v.Stage = stage
				v.Items[i].Stage = stage
			})
		})
		if err != nil {
			failed++
			j.set(func(v *JobView) {
				v.Items[i].Status = "failed"
				v.Items[i].Stage = ""
				v.Items[i].Error = err.Error()
				v.Failed = failed
				v.Done = i + 1
			})
			continue
		}
		ids := make([]string, 0, len(tracks))
		for _, t := range tracks {
			if err := m.store.Add(t); err != nil {
				m.logf("simpan track gagal: %v", err)
				continue
			}
			ids = append(ids, t.ID)
		}
		j.set(func(v *JobView) {
			v.Items[i].Status = "done"
			v.Items[i].Stage = ""
			v.Items[i].Title = title
			v.Items[i].TrackIDs = ids
			v.Done = i + 1
		})
	}
	if failed > 0 {
		j.finish("failed")
		return
	}
	j.finish("done")
}

// processOne turns one link into one or more tracks (more when it has to be split).
// stage is called before each step so the UI can show what is happening.
func (m *Manager) processOne(ctx context.Context, index int, link string, speed, gainDB float64, stage func(string)) ([]*Track, string, error) {
	// Unique per attempt, so a failed download can never pick up an older file.
	base := newID()
	rawTemplate := filepath.Join(m.rawDir, base) + ".%(ext)s"

	stage("mengunduh audio")
	title, reported, err := download(ctx, m.ytdlp, link, rawTemplate)
	if err != nil {
		return nil, "", err
	}
	rawFile := newestFile(m.rawDir, base)
	if rawFile == "" || !fileExists(rawFile) {
		return nil, title, errors.New("yt-dlp selesai tetapi file audionya tidak ditemukan")
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(rawFile), filepath.Ext(rawFile))
	}

	stage("membaca audio")
	in, err := probeAudio(ctx, m.ffprobe, rawFile)
	if err != nil {
		return nil, title, err
	}
	if in.SampleRate > 48000 {
		return nil, title, fmt.Errorf("sample rate %d Hz melebihi batas Roblox (48 kHz)", in.SampleRate)
	}
	inputSec := in.Duration
	if inputSec <= 0 {
		inputSec = reported
	}

	stage("mengonversi x" + trimFloat(speed))
	out := filepath.Join(m.procDir, base+"_"+slug(title)+".mp3")
	if err := convert(ctx, m.ffmpeg, rawFile, out, in.SampleRate, speed, gainDB); err != nil {
		return nil, title, err
	}
	stage("memeriksa hasil")
	conv, err := probeAudio(ctx, m.ffprobe, out)
	if err != nil {
		return nil, title, err
	}
	size := fileSize(out)

	if conv.Duration > MaxAssetSeconds || size > opencloud.MaxAssetBytes {
		stage("memotong jadi bagian")
		tracks, serr := m.splitTrack(ctx, index, link, title, rawFile, out, inputSec, speed, gainDB)
		if serr != nil {
			_ = os.Remove(out)
			return nil, title, serr
		}
		_ = os.Remove(out) // the full-length file can never be uploaded anyway
		return tracks, title, nil
	}

	t := &Track{
		ID: newID(), Index: index, Link: link, Title: title, Speed: speed, GainDB: gainDB,
		InputSec: inputSec, OutputSec: conv.Duration, Bytes: size,
		File: filepath.Base(out), SourceFile: filepath.Base(rawFile),
		CreatedAt: time.Now().UTC(), Status: "processed",
	}
	return []*Track{t}, title, nil
}

// splitTrack cuts a too-long conversion into numbered parts.
func (m *Manager) splitTrack(ctx context.Context, index int, link, title, rawFile, converted string, inputSec, speed, gainDB float64) ([]*Track, error) {
	// Derive the part prefix from the converted file, which already carries a unique id.
	stem := strings.TrimSuffix(filepath.Base(converted), filepath.Ext(converted))
	prefix := stem + "_part"
	tmpl := filepath.Join(m.procDir, prefix) + "%02d.mp3"
	if err := splitForRoblox(ctx, m.ffmpeg, converted, tmpl); err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(m.procDir, prefix+"*.mp3"))
	if err != nil || len(files) == 0 {
		return nil, errors.New("pemotongan menghasilkan file kosong")
	}
	sort.Strings(files)

	var tracks []*Track
	for _, f := range files {
		p, perr := probeAudio(ctx, m.ffprobe, f)
		if perr != nil {
			continue
		}
		size := fileSize(f)
		if p.Duration < 2 || size == 0 {
			_ = os.Remove(f) // junk tail
			continue
		}
		if p.Duration > MaxAssetSeconds || size > opencloud.MaxAssetBytes {
			_ = os.Remove(f)
			continue
		}
		tracks = append(tracks, &Track{
			ID: newID(), Index: index, Link: link, Title: title, Speed: speed, GainDB: gainDB,
			InputSec: inputSec, OutputSec: p.Duration, Bytes: size,
			File: filepath.Base(f), SourceFile: filepath.Base(rawFile),
			Part: len(tracks) + 1, CreatedAt: time.Now().UTC(), Status: "processed",
		})
	}
	if len(tracks) == 0 {
		return nil, errors.New("tidak ada bagian yang lolos batas Roblox")
	}
	for _, t := range tracks {
		t.PartCount = len(tracks)
	}
	return tracks, nil
}

// ---------------------------------------------------------------- upload

// Upload sends the selected tracks to Roblox as assets of the community group.
func (m *Manager) Upload(ids []string) (*Job, error) {
	if len(ids) == 0 {
		return nil, errors.New("tidak ada lagu yang dipilih")
	}
	items := make([]Item, 0, len(ids))
	for i, id := range ids {
		t, ok := m.store.Get(id)
		if !ok {
			return nil, fmt.Errorf("lagu %s tidak ada di daftar", id)
		}
		if !t.Uploadable() {
			if t.AssetID != "" {
				return nil, fmt.Errorf("%q sudah terupload (asset %s, moderasi %s)", t.Title, t.AssetID, t.Moderation)
			}
			return nil, fmt.Errorf("%q belum siap diupload", t.Title)
		}
		items = append(items, Item{Index: i + 1, Title: t.Title, TrackIDs: []string{t.ID}, Status: "pending"})
	}

	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{
		view: JobView{
			ID: newID(), Kind: "upload", Status: "running",
			Total: len(items), Items: items, StartedAt: time.Now().UTC(),
		},
		stop: cancel,
	}
	m.mu.Lock()
	m.jobs[j.view.ID] = j
	m.mu.Unlock()
	go func() {
		defer cancel()
		m.runUpload(ctx, j)
	}()
	return j, nil
}

func (m *Manager) runUpload(ctx context.Context, j *Job) {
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
	for i := range j.View().Items {
		if ctx.Err() != nil {
			j.finish("canceled")
			return
		}
		item := j.View().Items[i]
		trackID := item.TrackIDs[0]
		t, ok := m.store.Get(trackID)
		if !ok {
			failed++
			j.set(func(v *JobView) {
				v.Items[i].Status = "failed"
				v.Items[i].Error = "lagu hilang dari daftar"
				v.Failed = failed
				v.Done = i + 1
			})
			continue
		}
		path := m.TrackPath(t)
		j.set(func(v *JobView) {
			v.Current = t.Title
			v.Stage = "mengupload"
			v.Items[i].Status = "running"
			v.Items[i].Stage = "mengupload"
		})
		m.store.Update(trackID, func(tr *Track) { tr.Status = "uploading" })

		assetID, moderation, uerr := m.uploadOne(ctx, gid, label, t, path, func(stage string) {
			j.set(func(v *JobView) {
				v.Stage = stage
				v.Items[i].Stage = stage
			})
		})
		if uerr != nil {
			failed++
			m.store.Update(trackID, func(tr *Track) {
				tr.Status = "failed"
				tr.Error = uerr.Error()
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
		m.store.Update(trackID, func(tr *Track) {
			tr.Status = "uploaded"
			tr.AssetID = assetID
			tr.Moderation = moderation
			tr.DisplayName = displayNameOf(trackID, *tr)
			tr.Error = ""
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

// uploadOne creates one Audio asset and waits for Roblox to finish processing it.
func (m *Manager) uploadOne(ctx context.Context, groupID, groupName string, t Track, path string, stage func(string)) (assetID, moderation string, err error) {
	if path == "" {
		return "", "", errors.New("file lagu tidak ada")
	}
	if _, statErr := os.Stat(path); statErr != nil {
		return "", "", fmt.Errorf("file %s tidak bisa dibaca: %w", filepath.Base(path), statErr)
	}
	name := displayNameOf(t.ID, t)
	desc := fmt.Sprintf("Musik %s - speed x%s, gain %s dB. Diproses lewat HIHU Dashboard.", groupName, trimFloat(t.Speed), trimFloat(t.GainDB))
	if len(desc) > descriptionMax {
		desc = desc[:descriptionMax]
	}
	stage("mengunggah ke Roblox")
	op, err := m.oc.CreateAsset(ctx, opencloud.CreateAssetRequest{
		AssetType:   "Audio",
		DisplayName: name,
		Description: desc,
		Creator:     opencloud.Creator{GroupID: groupID},
		FilePath:    path,
		ContentType: "audio/mpeg",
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
		return "", "", fmt.Errorf("%s", msg)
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

// RefreshAsset updates the moderation state of an already uploaded track.
func (m *Manager) RefreshAsset(ctx context.Context, id string) (Track, error) {
	t, ok := m.store.Get(id)
	if !ok {
		return Track{}, errors.New("lagu tidak ada di daftar")
	}
	if t.AssetID == "" {
		return t, errors.New("lagu ini belum diupload")
	}
	a, err := m.oc.GetAsset(ctx, t.AssetID)
	if err != nil {
		return t, err
	}
	mod := a.Moderation()
	out, _ := m.store.Update(id, func(tr *Track) {
		if mod != "" {
			tr.Moderation = mod
		}
		if a.DisplayName != "" {
			tr.DisplayName = a.DisplayName
		}
	})
	return out, nil
}

// Delete forgets one track and removes its files.
func (m *Manager) Delete(id string) error {
	t, ok := m.store.Remove(id)
	if !ok {
		return errors.New("lagu tidak ada di daftar")
	}
	if t.File != "" {
		_ = os.Remove(filepath.Join(m.procDir, t.File))
	}
	// keep the raw download only while another part still refers to it
	if t.SourceFile != "" && !m.sourceInUse(t.SourceFile) {
		_ = os.Remove(filepath.Join(m.rawDir, t.SourceFile))
	}
	return nil
}

func (m *Manager) sourceInUse(name string) bool {
	for _, t := range m.store.List() {
		if t.SourceFile == name {
			return true
		}
	}
	return false
}

// Songs groups uploaded tracks the way the game's music list wants them: one entry per
// source link, with the asset ids of its segments in order. A group with nothing uploaded
// yet is left out; a group with only some segments uploaded stays, with Missing set.
func (m *Manager) Songs() []Song {
	var songs []Song
	for _, t := range m.store.List() {
		key := t.SourceFile
		if key == "" {
			key = t.ID
		}
		parts := t.PartCount
		if parts < 1 {
			parts = 1
		}
		if n := len(songs); n > 0 && songs[n-1].key == key {
			s := &songs[n-1]
			s.Parts = parts
			s.Seconds += t.OutputSec
			s.TrackIDs = append(s.TrackIDs, t.ID)
			if t.AssetID != "" && !t.Rejected() {
				s.AssetIDs = append(s.AssetIDs, t.AssetID)
			}
			s.Missing = s.Parts - len(s.AssetIDs)
			if s.Missing < 0 {
				s.Missing = 0
			}
			continue
		}
		s := Song{
			Title: t.Title, Speed: t.Speed, GainDB: t.GainDB,
			Parts: parts, Seconds: t.OutputSec, key: key, TrackIDs: []string{t.ID},
		}
		if t.AssetID != "" && !t.Rejected() {
			s.AssetIDs = append(s.AssetIDs, t.AssetID)
		}
		s.Missing = s.Parts - len(s.AssetIDs)
		if s.Missing < 0 {
			s.Missing = 0
		}
		songs = append(songs, s)
	}
	out := songs[:0]
	for _, s := range songs {
		if len(s.AssetIDs) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// ---------------------------------------------------------------- job lookups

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
	if !ok || j.status() != "running" {
		return false
	}
	j.set(func(v *JobView) { v.Status = "canceled" })
	if j.stop != nil {
		j.stop()
	}
	return true
}

// ---------------------------------------------------------------- helpers

// displayNameOf builds the asset name: at most 50 characters (Roblox's limit), shortened
// at a word boundary so a title is never cut in half, and the part marker always kept.
func displayNameOf(id string, t Track) string {
	name := strings.TrimSpace(t.Title)
	if name == "" {
		name = strings.TrimSuffix(t.File, filepath.Ext(t.File))
	}
	suffix := ""
	if t.PartCount > 1 {
		suffix = fmt.Sprintf(" (Part %d/%d)", t.Part, t.PartCount)
	}
	name = shortenToFit(name, displayNameMax-len([]rune(suffix)))
	if name == "" {
		name = "Track"
	}
	return name + suffix
}

// shortenToFit cuts s to at most max characters. It backs off to the last word so a word
// is never split in half, and keeps the hard cut when that would leave too little.
func shortenToFit(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return strings.TrimSpace(s)
	}
	cut := string(r[:max])
	if i := strings.LastIndexAny(cut, " \t-–—|/"); i >= 8 {
		cut = strings.TrimRight(cut[:i], " \t-–—|/.,:;!?")
	}
	return strings.TrimSpace(cut)
}

func newestFile(dir, base string) string {
	entries, err := filepath.Glob(filepath.Join(dir, base+".*"))
	if err != nil {
		return ""
	}
	best := ""
	var bestT time.Time
	for _, e := range entries {
		if strings.HasSuffix(e, ".part") || strings.HasSuffix(e, ".ytdl") {
			continue
		}
		st, err := os.Stat(e)
		if err != nil || st.IsDir() {
			continue
		}
		if best == "" || st.ModTime().After(bestT) {
			best, bestT = e, st.ModTime()
		}
	}
	return best
}

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

func (m *Manager) logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "music: "+format+"\n", args...)
}
