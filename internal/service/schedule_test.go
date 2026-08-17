package service

import (
	"path/filepath"
	"testing"

	"mikvoc/internal/core"
	"mikvoc/internal/database"
	"mikvoc/internal/repository"
)

func TestScheduleServiceWorkflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "svc-sched.db")
	if err := database.Init(path, "test-secret"); err != nil {
		t.Fatalf("init: %v", err)
	}
	defer func() { _ = database.DB.Close() }()
	rt := &database.Router{Name: "r1", IP: "10.0.0.1", Port: "8728", Username: "admin"}
	if err := database.SaveRouter(rt); err != nil {
		t.Fatalf("save router: %v", err)
	}
	svc := NewSchedule(NewPool(), repository.NewStore())

	// Save with no connected router: persists, push is a graceful no-op.
	win := []core.ScheduleWindow{
		{Day: core.Mon, StartMin: 360, EndMin: 1290},
		{Day: core.Wed, StartMin: 480, EndMin: 1080},
	}
	if err := svc.Save(rt.ID, "bob", win); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := svc.Get(rt.ID, "bob")
	if err != nil || len(got) != 2 {
		t.Fatalf("get: n=%d err=%v", len(got), err)
	}

	// Windows come back sorted (mon before wed).
	if got[0].Day != core.Mon || got[1].Day != core.Wed {
		t.Fatalf("windows not sorted: %+v", got)
	}

	// Validation: bad day rejected, nothing persisted-over.
	if err := svc.Save(rt.ID, "bob", []core.ScheduleWindow{{Day: "funday", StartMin: 0, EndMin: 60}}); err == nil {
		t.Fatal("expected invalid day error")
	}
	// Validation: end <= start rejected (no midnight crossing in v1).
	if err := svc.Save(rt.ID, "bob", []core.ScheduleWindow{{Day: core.Mon, StartMin: 600, EndMin: 600}}); err == nil {
		t.Fatal("expected end<=start error")
	}
	// Prior good schedule still intact after failed saves.
	if got, _ = svc.Get(rt.ID, "bob"); len(got) != 2 {
		t.Fatalf("failed save clobbered data: %+v", got)
	}

	// Missing router/user rejected.
	if err := svc.Save(0, "bob", win); err == nil {
		t.Fatal("expected router-required error")
	}
	if err := svc.Save(rt.ID, "", win); err == nil {
		t.Fatal("expected user-required error")
	}

	// Delete clears persistence.
	if err := svc.Delete(rt.ID, "bob"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got, _ = svc.Get(rt.ID, "bob"); len(got) != 0 {
		t.Fatalf("delete left rows: %+v", got)
	}

	// PushRouter with no connection is an explicit error (caller-visible).
	if err := svc.PushRouter(rt.ID); err == nil {
		t.Fatal("expected not-connected error from PushRouter")
	}
}
