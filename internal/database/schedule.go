package database

// ScheduleRow is a single persisted schedule window.
type ScheduleRow struct {
	ID       int
	RouterID int
	UserName string
	Day      string
	StartMin int
	EndMin   int
}

// SaveUserSchedule replaces all schedule windows for a (router, user) pair with the
// given rows (empty clears the schedule). Wrapped in a transaction for atomicity.
func SaveUserSchedule(routerID int, userName string, windows []ScheduleRow) error {
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM hotspot_user_schedule WHERE router_id=? AND user_name=?`, routerID, userName); err != nil {
		_ = tx.Rollback()
		return err
	}
	for _, w := range windows {
		if _, err := tx.Exec(
			`INSERT INTO hotspot_user_schedule (router_id, user_name, day, start_min, end_min) VALUES (?,?,?,?,?)`,
			routerID, userName, w.Day, w.StartMin, w.EndMin,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// GetUserSchedule returns all schedule windows for a (router, user) pair.
func GetUserSchedule(routerID int, userName string) ([]ScheduleRow, error) {
	rows, err := DB.Query(
		`SELECT id, router_id, user_name, day, start_min, end_min FROM hotspot_user_schedule WHERE router_id=? AND user_name=? ORDER BY day, start_min`,
		routerID, userName,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScheduleRow
	for rows.Next() {
		var r ScheduleRow
		if err := rows.Scan(&r.ID, &r.RouterID, &r.UserName, &r.Day, &r.StartMin, &r.EndMin); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteUserSchedule removes all schedule windows for a (router, user) pair.
func DeleteUserSchedule(routerID int, userName string) error {
	_, err := DB.Exec(`DELETE FROM hotspot_user_schedule WHERE router_id=? AND user_name=?`, routerID, userName)
	return err
}

// ListScheduledUsers returns all (router_id, user_name) pairs that have a schedule.
func ListScheduledUsers() ([]ScheduleRow, error) {
	rows, err := DB.Query(
		`SELECT DISTINCT router_id, user_name FROM hotspot_user_schedule ORDER BY router_id, user_name`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScheduleRow
	for rows.Next() {
		var r ScheduleRow
		if err := rows.Scan(&r.RouterID, &r.UserName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListUserSchedulesByRouter returns all schedules for a router (for re-push on reconnect).
func ListUserSchedulesByRouter(routerID int) ([]ScheduleRow, error) {
	rows, err := DB.Query(
		`SELECT id, router_id, user_name, day, start_min, end_min FROM hotspot_user_schedule WHERE router_id=? ORDER BY user_name, day, start_min`,
		routerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScheduleRow
	for rows.Next() {
		var r ScheduleRow
		if err := rows.Scan(&r.ID, &r.RouterID, &r.UserName, &r.Day, &r.StartMin, &r.EndMin); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
