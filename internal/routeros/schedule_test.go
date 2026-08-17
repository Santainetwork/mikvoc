package routeros

import (
	"strings"
	"testing"
	"time"

	"mikvoc/internal/core"
)

func TestEscapeRouterOSString(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{`simple`, `simple`},
		{`has "quote"`, `has \"quote\"`},
		{`back\slash`, `back\\slash`},
		{`dollar$sign`, `dollar\$sign`},
		{`a"b\c$d`, `a\"b\\c\$d`},
	}
	for _, tt := range tests {
		if got := escapeRouterOSString(tt.in); got != tt.want {
			t.Fatalf("escapeRouterOSString(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestBuildScheduleEventEscapesName(t *testing.T) {
	event := buildScheduleEvent(`evil"$name`, false)
	if strings.Contains(event, `name="evil"`) {
		t.Fatalf("event did not escape quotes: %s", event)
	}
	if !strings.Contains(event, `name="evil\"\$name"`) {
		t.Fatalf("event missing escaped name: %s", event)
	}
	if !strings.Contains(event, "disabled=no") {
		t.Fatalf("enable event missing disabled=no: %s", event)
	}
}

func TestBuildScheduleSchedulersCountAndOrder(t *testing.T) {
	now := time.Date(2026, 8, 17, 5, 0, 0, 0, time.UTC) // Monday 05:00
	windows := []core.ScheduleWindow{
		{Day: "mon", StartMin: 360, EndMin: 1290},
		{Day: "tue", StartMin: 360, EndMin: 540},
	}
	scheds := buildScheduleSchedulers("user", windows, now, time.UTC)
	if len(scheds) != 4 {
		t.Fatalf("expected 4 schedulers, got %d", len(scheds))
	}
	if scheds[0]["name"] != scheds[0]["name"][:len(ScheduleSchedulerPrefix+scheduleKey("user")+"-")]+"00-on" {
		t.Fatalf("unexpected first scheduler name: %s", scheds[0]["name"])
	}
	if scheds[0]["interval"] != "7d" {
		t.Fatalf("expected 7d interval, got %s", scheds[0]["interval"])
	}
	if scheds[0]["start-date"] != "aug/17/2026" {
		t.Fatalf("expected aug/17/2026, got %s", scheds[0]["start-date"])
	}
	if scheds[0]["start-time"] != "06:00:00" {
		t.Fatalf("expected 06:00:00, got %s", scheds[0]["start-time"])
	}
	if scheds[0]["comment"] != scheduleComment {
		t.Fatalf("missing ownership comment")
	}
}

func TestRosStartDateFormat(t *testing.T) {
	d := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	if got := rosStartDate(d); got != "nov/05/2026" {
		t.Fatalf("rosStartDate = %s, want nov/05/2026", got)
	}
	if got := rosStartTime(d); got != "00:00:00" {
		t.Fatalf("rosStartTime = %s, want 00:00:00", got)
	}
}

func TestBuildScheduleSchedulers(t *testing.T) {
	loc := time.UTC
	now := time.Date(2024, 6, 3, 8, 0, 0, 0, loc) // Monday
	win := []core.ScheduleWindow{
		{Day: core.Mon, StartMin: 360, EndMin: 1290},  // 06:00-21:30
		{Day: core.Wed, StartMin: 480, EndMin: 1080},  // 08:00-18:00
	}
	got := buildScheduleSchedulers("bob", win, now, loc)
	if len(got) != 4 { // 2 windows * (on+off)
		t.Fatalf("want 4 schedulers, got %d", len(got))
	}
	prefix := ScheduleSchedulerPrefix + scheduleKey("bob") + "-"
	for _, p := range got {
		if !strings.HasPrefix(p["name"], prefix) {
			t.Fatalf("scheduler name %q missing idempotency prefix %q", p["name"], prefix)
		}
		if p["comment"] != scheduleComment {
			t.Fatalf("scheduler missing owner comment: %v", p)
		}
		if p["interval"] != "7d" {
			t.Fatalf("scheduler interval = %q, want 7d", p["interval"])
		}
		if p["start-date"] == "" || p["start-time"] == "" {
			t.Fatalf("scheduler missing start-date/start-time: %v", p)
		}
	}
	// Clear (empty windows) => no schedulers, so reconcile removes and adds none.
	if n := len(buildScheduleSchedulers("bob", nil, now, loc)); n != 0 {
		t.Fatalf("empty windows should produce 0 schedulers, got %d", n)
	}
}

func TestScheduleKeyStable(t *testing.T) {
	// Same name => same key (idempotent naming across pushes).
	if scheduleKey("alice") != scheduleKey("alice") {
		t.Fatal("scheduleKey not stable")
	}
	if scheduleKey("alice") == scheduleKey("bob") {
		t.Fatal("scheduleKey collided for distinct names")
	}
}
