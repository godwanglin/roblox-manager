package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/music"
	"hihu-dashboard/internal/opencloud"
)

// Upload Music: links -> yt-dlp -> ffmpeg -> Roblox audio asset of the community group.
// Processing and uploading are separate on purpose: nothing leaves the machine until the
// user picks tracks in the UI and presses upload.

func (s *Server) musicMgr(w http.ResponseWriter) (*music.Manager, bool) {
	if s.music == nil {
		writeErr(w, http.StatusServiceUnavailable, "fitur Upload Music tidak aktif (manager gagal dimuat)")
		return nil, false
	}
	return s.music, true
}

func (s *Server) musicConfig(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	gid, gname, err := mgr.Group(r.Context())
	out := map[string]any{
		"speeds":       music.Speeds,
		"gains":        music.Gains,
		"dir":          mgr.Dir(),
		"toolsMissing": mgr.ToolsMissing(),
		"limits": map[string]any{
			"maxSeconds":   music.MaxAssetSeconds,
			"maxBytes":     opencloud.MaxAssetBytes,
			"splitSeconds": music.SplitSeconds,
			"maxLinks":     music.MaxLinksPerJob,
		},
	}
	if err != nil {
		out["groupError"] = err.Error()
	} else {
		out["group"] = map[string]string{"id": gid, "name": gname}
	}
	writeJSON(w, http.StatusOK, out)
}

// musicLuau renders the uploaded songs as Luau table entries for the game's music list.
func (s *Server) musicLuau(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	songs := mgr.Songs()
	// ?ids=a,b,c limits the output to the songs that own those rows (the UI selection)
	if raw := q(r, "ids"); raw != "" {
		songs = music.FilterSongsByTrack(songs, strings.Split(raw, ","))
	}
	complete := 0
	for _, sg := range songs {
		if sg.Complete() {
			complete++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imageId":  s.cfg.MusicImageID,
		"code":     music.FormatLuau(songs, s.cfg.MusicImageID),
		"total":    len(songs),
		"complete": complete,
		"songs":    songs,
	})
}

func (s *Server) musicTracks(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tracks": mgr.Tracks()})
}

// musicProcess starts the download + convert job. Body: {text, links, speed, gainDb}.
// No X-Confirm: this only writes local files, nothing reaches Roblox yet.
func (s *Server) musicProcess(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	var body struct {
		Text   string          `json:"text"`
		Links  json.RawMessage `json:"links"`
		Speed  float64         `json:"speed"`
		GainDB *float64        `json:"gainDb"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	links := music.CleanLinks([]string{body.Text})
	links = append(links, music.CleanLinks(parseLinksJSON(body.Links))...)
	links = music.CleanLinks(links)

	gain := -5.0
	if body.GainDB != nil {
		gain = *body.GainDB
	}
	job, err := mgr.Process(links, body.Speed, gain)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit.Write(audit.Event{
		Action: "music.process", Target: strings.Join(links, " "),
		Detail: map[string]any{"links": len(links), "speed": body.Speed, "gainDb": gain, "job": job.View().ID},
		OK: true, Remote: remote(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"job": job.View()})
}

// parseLinksJSON accepts either a JSON array of links or a single JSON string.
func parseLinksJSON(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		return arr
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}
	}
	return nil
}

func (s *Server) musicJob(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	job, found := mgr.Job(r.PathValue("id"))
	if !found {
		writeErr(w, http.StatusNotFound, "job tidak ditemukan (mungkin server sudah direstart)")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job})
}

func (s *Server) musicCancelJob(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	if !mgr.CancelJob(r.PathValue("id")) {
		writeErr(w, http.StatusNotFound, "job tidak ada atau sudah selesai")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canceled": true})
}

// musicUpload publishes the selected tracks as group audio assets.
func (s *Server) musicUpload(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	job, err := mgr.Upload(body.IDs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit.Write(audit.Event{
		Action: "music.upload", Target: strings.Join(body.IDs, ","),
		Detail: map[string]any{"tracks": len(body.IDs), "job": job.View().ID},
		OK: true, Remote: remote(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"job": job.View()})
}

func (s *Server) musicRefreshTrack(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	t, err := mgr.RefreshAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"track": t})
}

func (s *Server) musicDeleteTrack(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	archived := ""
	// ?roblox=1 also archives the asset on Roblox, so it really stops existing there.
	if q(r, "roblox") == "1" {
		if t, found := mgr.Track(id); found && t.AssetID != "" {
			if _, err := s.oc.ArchiveAsset(r.Context(), t.AssetID); err != nil {
				writeErr(w, http.StatusBadGateway, "gagal mengarsipkan asset di Roblox: "+err.Error())
				return
			}
			archived = t.AssetID
		}
	}
	if err := mgr.Delete(id); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	s.audit.Write(audit.Event{
		Action: "music.delete", Target: id,
		Detail: map[string]any{"archivedAsset": archived},
		OK:     true, Remote: remote(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id, "archivedAsset": archived})
}

// musicPreview streams the converted mp3 so the browser can play it before uploading.
func (s *Server) musicPreview(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.musicMgr(w)
	if !ok {
		return
	}
	t, found := mgr.Track(r.PathValue("id"))
	if !found {
		writeErr(w, http.StatusNotFound, "lagu tidak ada di daftar")
		return
	}
	path := mgr.TrackPath(t)
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file lagu sudah tidak ada di disk")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "file lagu tidak bisa dibaca")
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "private, max-age=600")
	http.ServeContent(w, r, t.File, st.ModTime(), f)
}
