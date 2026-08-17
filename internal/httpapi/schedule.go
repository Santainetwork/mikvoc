package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"mikvoc/internal/core"
)

// HandleUserScheduleGet returns the stored schedule windows for a user (JSON).
func (a *App) HandleUserScheduleGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	name := strings.TrimSpace(r.URL.Query().Get("user"))
	if name == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "Nama user tidak valid"})
		return
	}
	if a.Schedule == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "Schedule tidak tersedia"})
		return
	}
	windows, err := a.Schedule.Get(sessionRouterID(r), name)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "user": name, "windows": windows})
}

type scheduleWinReq struct {
	Day      string `json:"day"`
	Start    string `json:"start"`
	End      string `json:"end"`
	StartMin *int   `json:"start_min"`
	EndMin   *int   `json:"end_min"`
}

type scheduleSaveReq struct {
	User    string           `json:"user"`
	Windows []scheduleWinReq `json:"windows"`
}

func (r scheduleWinReq) toWindow() (core.ScheduleWindow, error) {
	w := core.ScheduleWindow{Day: core.DayOfWeek(strings.TrimSpace(r.Day))}
	if r.StartMin != nil {
		w.StartMin = *r.StartMin
	} else {
		m, err := core.MinutesSinceMidnight(r.Start)
		if err != nil {
			return w, err
		}
		w.StartMin = m
	}
	if r.EndMin != nil {
		w.EndMin = *r.EndMin
	} else {
		m, err := core.MinutesSinceMidnight(r.End)
		if err != nil {
			return w, err
		}
		w.EndMin = m
	}
	return w, nil
}

// HandleUserScheduleSave persists and pushes a user's schedule (POST JSON).
// An empty windows list clears the schedule.
func (a *App) HandleUserScheduleSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if a.Schedule == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "Schedule tidak tersedia"})
		return
	}
	var req scheduleSaveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "JSON tidak valid: " + err.Error()})
		return
	}
	req.User = strings.TrimSpace(req.User)
	if req.User == "" {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": "Nama user tidak valid"})
		return
	}
	windows := make([]core.ScheduleWindow, 0, len(req.Windows))
	for _, wr := range req.Windows {
		win, err := wr.toWindow()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": err.Error()})
			return
		}
		windows = append(windows, win)
	}
	rid := sessionRouterID(r)
	var err error
	if len(windows) == 0 {
		err = a.Schedule.Delete(rid, req.User)
	} else {
		err = a.Schedule.Save(rid, req.User, windows)
	}
	if err != nil {
		w.WriteHeader(core.StatusOf(err))
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "message": err.Error()})
		return
	}
	a.audit(r, "user_schedule_save", req.User)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "message": "Jadwal berhasil disimpan."})
}
