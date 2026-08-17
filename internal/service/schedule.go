package service

import (
	"fmt"
	"time"

	"mikvoc/internal/core"
	"mikvoc/internal/repository"
)

// ScheduleService manages per-user hotspot active-schedules and pushes the
// resulting RouterOS schedulers/scripts to the device.
type ScheduleService struct {
	pool  *Pool
	store *repository.Store
}

func NewSchedule(pool *Pool, store *repository.Store) *ScheduleService {
	return &ScheduleService{pool: pool, store: store}
}

// location resolves the configured timezone, defaulting to UTC.
func (s *ScheduleService) location() *time.Location {
	name := s.store.GetSetting("timezone")
	if name == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// Get returns the stored windows for a user (may be empty).
func (s *ScheduleService) Get(routerID int, userName string) ([]core.ScheduleWindow, error) {
	return s.store.GetUserSchedule(routerID, userName)
}

// Save validates, persists, and pushes the schedule for a user. An empty
// windows slice clears the schedule.
func (s *ScheduleService) Save(routerID int, userName string, windows []core.ScheduleWindow) error {
	if routerID == 0 {
		return fmt.Errorf("router required")
	}
	if userName == "" {
		return fmt.Errorf("user required")
	}
	norm := make([]core.ScheduleWindow, 0, len(windows))
	for _, w := range windows {
		day, err := core.ValidateDay(string(w.Day))
		if err != nil {
			return err
		}
		w.Day = day
		if err := core.ValidateWindow(w); err != nil {
			return err
		}
		norm = append(norm, w)
	}
	norm = core.SortWindows(norm)

	if err := s.store.SaveUserSchedule(routerID, userName, norm); err != nil {
		return err
	}
	return s.push(routerID, userName, norm)
}

// Delete clears a user's schedule and removes it from the router.
func (s *ScheduleService) Delete(routerID int, userName string) error {
	if err := s.store.DeleteUserSchedule(routerID, userName); err != nil {
		return err
	}
	return s.push(routerID, userName, nil)
}

// push reconciles the given user's schedule on the router now. If the router
// is not connected the DB is still authoritative; a reconnect re-push will
// apply it later.
func (s *ScheduleService) push(routerID int, userName string, windows []core.ScheduleWindow) error {
	cl := s.pool.Client(routerID)
	if cl == nil || !cl.IsConnected() {
		return nil
	}
	return cl.ReconcileSchedule(userName, windows, time.Now(), s.location())
}

// PushRouter re-pushes every scheduled user for a router. Called after a
// (re)connect so the device state matches the DB.
func (s *ScheduleService) PushRouter(routerID int) error {
	cl := s.pool.Client(routerID)
	if cl == nil || !cl.IsConnected() {
		return fmt.Errorf("router %d not connected", routerID)
	}
	scheds, err := s.store.ListUserSchedulesByRouter(routerID)
	if err != nil {
		return err
	}
	loc := s.location()
	now := time.Now()
	for _, sc := range scheds {
		if err := cl.ReconcileSchedule(sc.UserName, sc.Windows, now, loc); err != nil {
			return err
		}
	}
	return nil
}
