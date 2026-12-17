package api

import (
	"encoding/json"
	"net/http"

	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/streamers"
)

// ---------------------------------------------------------------- streamer settings (live, no restart)

func (s *Server) getStreamerSettings(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, svc.Settings.Get())
}

func (s *Server) putStreamerSettings(w http.ResponseWriter, r *http.Request) {
	if !confirmed(w, r) {
		return
	}
	svc, ok := s.streamerSvc(w)
	if !ok {
		return
	}
	var body struct {
		MinSummits *int `json:"minSummits"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cur := svc.Settings.Get()
	before, _ := json.Marshal(cur)
	if body.MinSummits != nil {
		if *body.MinSummits < streamers.AutoSummitFloor || *body.MinSummits > 1000000 {
			writeErr(w, http.StatusBadRequest, "ambang persetujuan otomatis harus 100 sampai 1.000.000")
			return
		}
		cur.MinSummits = *body.MinSummits
	}
	v, err := svc.Settings.Set(cur)
	s.audit.Write(audit.Event{Action: "streamer.settings", Detail: v, Before: before, OK: err == nil, Error: errStr(err), Remote: remote(r)})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// the Discord panel lists the requirements: refresh it
	if svc.BotSetup != nil {
		go svc.BotSetup()
	}
	writeJSON(w, http.StatusOK, v)
}
