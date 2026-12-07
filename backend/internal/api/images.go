package api

import (
	"image"
	_ "image/jpeg" // register the decoder for the dimension check
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/images"
)

// Picture upload: the browser posts multipart/form-data, the backend stores the files in
// data/images/files and creates Image or Decal assets owned by the community group.
// Unlike every other route this one carries real files, so it caps its own body size
// instead of the 5 MB limit the rest of the API uses.

func (s *Server) imagesMgr(w http.ResponseWriter) (*images.Manager, bool) {
	if s.images == nil {
		writeErr(w, http.StatusServiceUnavailable, "fitur upload gambar tidak aktif")
		return nil, false
	}
	return s.images, true
}

func (s *Server) imagesConfig(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	gid, gname, err := mgr.Group(r.Context())
	out := map[string]any{
		"assetTypes": images.AssetTypes,
		"maxBytes":   images.MaxFileBytes,
		"maxPixels":  images.MaxPixels,
		"formats":    []string{"png", "jpg", "jpeg", "bmp", "tga"},
		"dir":        mgr.Dir(),
	}
	if err != nil {
		out["groupError"] = err.Error()
	} else {
		out["group"] = map[string]string{"id": gid, "name": gname}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) imagesList(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": mgr.Assets()})
}

// imagesUpload stores the uploaded files and starts the upload job.
func (s *Server) imagesUpload(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	// header overhead on top of the file limit
	r.Body = http.MaxBytesReader(w, r.Body, images.MaxFileBytes+8<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "form tidak bisa dibaca: "+err.Error())
		return
	}
	assetType := strings.TrimSpace(r.FormValue("assetType"))
	if assetType == "" {
		assetType = "Image"
	}
	if assetType != "Image" && assetType != "Decal" {
		writeErr(w, http.StatusBadRequest, "assetType harus Image atau Decal")
		return
	}

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "tidak ada file yang dikirim")
		return
	}
	if len(files) > 20 {
		writeErr(w, http.StatusBadRequest, "maksimal 20 gambar sekali upload")
		return
	}

	var ids []string
	var skipped []string
	for _, fh := range files {
		name := filepath.Base(fh.Filename)
		if !images.AllowedExt(name) {
			skipped = append(skipped, name+": format harus PNG, JPG, BMP, atau TGA")
			continue
		}
		if fh.Size > images.MaxFileBytes {
			skipped = append(skipped, name+": lebih dari 20 MB")
			continue
		}
		src, err := fh.Open()
		if err != nil {
			skipped = append(skipped, name+": "+err.Error())
			continue
		}
		width, height, okDim := imageSize(src)
		if okDim && (width > images.MaxPixels || height > images.MaxPixels) {
			src.Close()
			skipped = append(skipped, name+": "+itoa(width)+"x"+itoa(height)+", maksimal 8000x8000 px")
			continue
		}
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			src.Close()
			skipped = append(skipped, name+": "+err.Error())
			continue
		}
		a, err := mgr.Save(name, fh.Size, width, height, assetType, func(path string) error {
			dst, cerr := os.Create(path)
			if cerr != nil {
				return cerr
			}
			defer dst.Close()
			_, cerr = io.Copy(dst, src)
			return cerr
		})
		src.Close()
		if err != nil {
			skipped = append(skipped, name+": "+err.Error())
			continue
		}
		ids = append(ids, a.ID)
	}

	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, firstOr(strings.Join(skipped, "; "), "tidak ada gambar yang bisa dipakai"))
		return
	}

	job, err := mgr.Upload(ids)
	s.audit.Write(audit.Event{
		Action: "images.upload", Target: strings.Join(ids, ","),
		Detail: map[string]any{"assetType": assetType, "files": len(ids), "skipped": len(skipped)},
		OK:     err == nil, Error: errStr(err), Remote: remote(r),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job.View(), "accepted": len(ids), "skipped": skipped})
}

func (s *Server) imagesJob(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.imagesMgr(w)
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

func (s *Server) imagesCancelJob(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	if !mgr.CancelJob(r.PathValue("id")) {
		writeErr(w, http.StatusNotFound, "job tidak ada atau sudah selesai")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canceled": true})
}

// imagesReupload uploads one stored picture again (used when moderation rejected it).
func (s *Server) imagesReupload(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	job, err := mgr.Upload([]string{id})
	s.audit.Write(audit.Event{
		Action: "images.reupload", Target: id, OK: err == nil, Error: errStr(err), Remote: remote(r),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job.View()})
}

func (s *Server) imagesRefresh(w http.ResponseWriter, r *http.Request) {	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	a, err := mgr.RefreshAsset(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset": a})
}

func (s *Server) imagesDelete(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := mgr.Delete(id); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	s.audit.Write(audit.Event{Action: "images.delete", Target: id, OK: true, Remote: remote(r)})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// imagesPreview streams a stored picture so the browser can show what will be uploaded.
func (s *Server) imagesPreview(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.imagesMgr(w)
	if !ok {
		return
	}
	a, found := mgr.Asset(r.PathValue("id"))
	if !found {
		writeErr(w, http.StatusNotFound, "gambar tidak ada di daftar")
		return
	}
	path := mgr.FilePath(a)
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file gambar sudah tidak ada di disk")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "file gambar tidak bisa dibaca")
		return
	}
	w.Header().Set("Content-Type", images.ContentTypeOf(path))
	w.Header().Set("Cache-Control", "private, max-age=600")
	http.ServeContent(w, r, a.File, st.ModTime(), f)
}

// imageSize reads only the image header, so a bad file is rejected before it is stored.
func imageSize(r io.ReadSeeker) (int, int, bool) {
	cfg, _, err := image.DecodeConfig(r)
	if err != nil {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func firstOr(a, b string) string {
	if strings.TrimSpace(a) == "" {
		return b
	}
	return a
}
