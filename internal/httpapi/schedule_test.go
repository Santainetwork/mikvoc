package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mikvoc/internal/database"
	"mikvoc/internal/middleware"
	"mikvoc/internal/repository"
	"mikvoc/internal/service"
)

func scheduleTestApp(t *testing.T) *App {
	t.Helper()
	path := t.TempDir() + "/http-sched.db"
	if err := database.Init(path, "test-secret-key-for-testing-only-32-chars"); err != nil {
		t.Fatalf("init: %v", err)
	}
	middleware.InitSession("test-secret-key-for-testing-only-32-chars")
	rt := &database.Router{Name: "r1", IP: "10.0.0.1", Port: "8728", Username: "admin"}
	if err := database.SaveRouter(rt); err != nil {
		t.Fatalf("save router: %v", err)
	}
	store := repository.NewStore()
	pool := service.NewPool()
	app := NewApp(store, pool, nil, nil, nil, nil, nil, nil)
	app.Schedule = service.NewSchedule(pool, store)
	return app
}

func authReq(r *http.Request, routerID int) {
	sess, _ := middleware.Store.Get(r, middleware.SessionName)
	sess.Values["router_id"] = routerID
	sess.Values["authenticated"] = true
	sess.Save(r, httptest.NewRecorder())
}

func TestHandleUserScheduleSaveAndGet(t *testing.T) {
	app := scheduleTestApp(t)
	defer func() { _ = database.DB.Close() }()

	// POST save with HH:MM inputs.
	body := `{"user":"bob","windows":[{"day":"mon","start":"06:00","end":"21:30"}]}`
	req := httptest.NewRequest(http.MethodPost, "/hotspot/users/schedule", strings.NewReader(body))
	authReq(req, 1)
	w := httptest.NewRecorder()
	app.HandleUserScheduleSave(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("save status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("save body=%s", w.Body.String())
	}

	// GET returns the stored window with minute fields.
	greq := httptest.NewRequest(http.MethodGet, "/api/hotspot/user/schedule?user=bob", nil)
	authReq(greq, 1)
	gw := httptest.NewRecorder()
	app.HandleUserScheduleGet(gw, greq)
	if gw.Code != http.StatusOK {
		t.Fatalf("get status=%d", gw.Code)
	}
	gb := gw.Body.String()
	if !strings.Contains(gb, `"start_min":360`) || !strings.Contains(gb, `"end_min":1290`) {
		t.Fatalf("get body missing minutes: %s", gb)
	}
	if !strings.Contains(gb, `"day":"mon"`) {
		t.Fatalf("get body missing day: %s", gb)
	}
}

func TestHandleUserScheduleClearAndErrors(t *testing.T) {
	app := scheduleTestApp(t)
	defer func() { _ = database.DB.Close() }()

	save := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/hotspot/users/schedule", strings.NewReader(body))
		authReq(req, 1)
		w := httptest.NewRecorder()
		app.HandleUserScheduleSave(w, req)
		return w
	}

	// Seed then clear via empty windows.
	if w := save(`{"user":"bob","windows":[{"day":"tue","start":"08:00","end":"12:00"}]}`); w.Code != http.StatusOK {
		t.Fatalf("seed status=%d", w.Code)
	}
	if w := save(`{"user":"bob","windows":[]}`); w.Code != http.StatusOK {
		t.Fatalf("clear status=%d body=%s", w.Code, w.Body.String())
	}
	got, _ := app.Schedule.Get(1, "bob")
	if len(got) != 0 {
		t.Fatalf("clear left rows: %+v", got)
	}

	// Bad JSON => 400.
	if w := save(`{not json`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad json status=%d", w.Code)
	}
	// Empty user => 400.
	if w := save(`{"user":"","windows":[]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("empty user status=%d", w.Code)
	}
	// Invalid time => 400.
	if w := save(`{"user":"bob","windows":[{"day":"mon","start":"25:00","end":"26:00"}]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad time status=%d", w.Code)
	}
}
