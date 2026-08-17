package database

import (
	"path/filepath"
	"testing"
)

func TestUserScheduleRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sched.db")
	if err := Init(path, "secret"); err != nil {
		t.Fatalf("init: %v", err)
	}
	defer func() { _ = DB.Close() }()

	rt := &Router{Name: "r1", IP: "10.0.0.1", Port: "8728", Username: "admin"}
	if err := SaveRouter(rt); err != nil {
		t.Fatalf("save router: %v", err)
	}

	rows := []ScheduleRow{
		{RouterID: rt.ID, UserName: "bob", Day: "mon", StartMin: 360, EndMin: 1290},
		{RouterID: rt.ID, UserName: "bob", Day: "wed", StartMin: 480, EndMin: 1080},
	}
	if err := SaveUserSchedule(rt.ID, "bob", rows); err != nil {
		t.Fatalf("save schedule: %v", err)
	}
	got, err := GetUserSchedule(rt.ID, "bob")
	if err != nil || len(got) != 2 {
		t.Fatalf("get: n=%d err=%v", len(got), err)
	}

	// Replace semantics: saving again fully replaces prior rows.
	if err := SaveUserSchedule(rt.ID, "bob", []ScheduleRow{
		{RouterID: rt.ID, UserName: "bob", Day: "fri", StartMin: 0, EndMin: 60},
	}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	got, _ = GetUserSchedule(rt.ID, "bob")
	if len(got) != 1 || got[0].Day != "fri" {
		t.Fatalf("replace not clean: %+v", got)
	}

	// ListUserSchedulesByRouter groups windows per user.
	list, err := ListUserSchedulesByRouter(rt.ID)
	if err != nil || len(list) != 1 || list[0].UserName != "bob" {
		t.Fatalf("list by router: %+v err=%v", list, err)
	}

	// Delete clears the schedule.
	if err := DeleteUserSchedule(rt.ID, "bob"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got, _ = GetUserSchedule(rt.ID, "bob"); len(got) != 0 {
		t.Fatalf("delete left rows: %+v", got)
	}

	// DeleteRouter must clean up dependent schedules (FK CASCADE is inert here).
	if err := SaveUserSchedule(rt.ID, "bob", rows); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	if err := DeleteRouter(rt.ID); err != nil {
		t.Fatalf("delete router: %v", err)
	}
	var n int
	if err := DB.QueryRow(`SELECT COUNT(*) FROM hotspot_user_schedule WHERE router_id=?`, rt.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("router delete left orphan schedules: n=%d err=%v", n, err)
	}
}
