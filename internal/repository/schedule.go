package repository

import (
	"mikvoc/internal/core"
	"mikvoc/internal/database"
)

func (s *Store) SaveUserSchedule(routerID int, userName string, windows []core.ScheduleWindow) error {
	rows := make([]database.ScheduleRow, len(windows))
	for i, w := range windows {
		rows[i] = database.ScheduleRow{
			Day:      string(w.Day),
			StartMin: w.StartMin,
			EndMin:   w.EndMin,
		}
	}
	return database.SaveUserSchedule(routerID, userName, rows)
}

func (s *Store) GetUserSchedule(routerID int, userName string) ([]core.ScheduleWindow, error) {
	rows, err := database.GetUserSchedule(routerID, userName)
	if err != nil {
		return nil, err
	}
	out := make([]core.ScheduleWindow, len(rows))
	for i, r := range rows {
		out[i] = core.ScheduleWindow{Day: core.DayOfWeek(r.Day), StartMin: r.StartMin, EndMin: r.EndMin}
	}
	return out, nil
}

func (s *Store) DeleteUserSchedule(routerID int, userName string) error {
	return database.DeleteUserSchedule(routerID, userName)
}

func (s *Store) ListScheduledUsers() ([]core.Schedule, error) {
	rows, err := database.ListScheduledUsers()
	if err != nil {
		return nil, err
	}
	return groupScheduleRows(rows), nil
}

func (s *Store) ListUserSchedulesByRouter(routerID int) ([]core.Schedule, error) {
	rows, err := database.ListUserSchedulesByRouter(routerID)
	if err != nil {
		return nil, err
	}
	return groupScheduleRows(rows), nil
}

// groupScheduleRows coalesces flat rows into per-user Schedule values.
func groupScheduleRows(rows []database.ScheduleRow) []core.Schedule {
	byUser := map[string]*core.Schedule{}
	order := []string{}
	for _, r := range rows {
		sched, ok := byUser[r.UserName]
		if !ok {
			sched = &core.Schedule{RouterID: r.RouterID, UserName: r.UserName}
			byUser[r.UserName] = sched
			order = append(order, r.UserName)
		}
		sched.Windows = append(sched.Windows, core.ScheduleWindow{
			Day:      core.DayOfWeek(r.Day),
			StartMin: r.StartMin,
			EndMin:   r.EndMin,
		})
	}
	out := make([]core.Schedule, 0, len(order))
	for _, name := range order {
		out = append(out, *byUser[name])
	}
	return out
}
