package core

import (
	"testing"
	"time"
)

func TestValidateWindow(t *testing.T) {
	valid := ScheduleWindow{Day: "mon", StartMin: 360, EndMin: 1290}
	if err := ValidateWindow(valid); err != nil {
		t.Fatalf("expected valid window, got %v", err)
	}

	tests := []struct {
		name string
		w    ScheduleWindow
	}{
		{"bad day", ScheduleWindow{Day: "xyz", StartMin: 0, EndMin: 60}},
		{"negative start", ScheduleWindow{Day: "mon", StartMin: -1, EndMin: 60}},
		{"start at midnight overflow", ScheduleWindow{Day: "mon", StartMin: 1440, EndMin: 60}},
		{"end out of range", ScheduleWindow{Day: "mon", StartMin: 0, EndMin: 1441}},
		{"crosses midnight", ScheduleWindow{Day: "mon", StartMin: 1300, EndMin: 100}},
		{"empty window", ScheduleWindow{Day: "mon", StartMin: 60, EndMin: 60}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateWindow(tt.w); err == nil {
				t.Fatalf("expected error for %+v", tt.w)
			}
		})
	}
}

func TestNextOccurrence(t *testing.T) {
	loc := time.UTC
	// 2026-08-17 is a Monday.
	now := time.Date(2026, 8, 17, 10, 0, 0, 0, loc)

	tests := []struct {
		name   string
		day    DayOfWeek
		min    int
		want   string // "YYYY-MM-DD HH:MM"
	}{
		{"same day later", Mon, 11*60, "2026-08-17 11:00"},
		{"same day earlier -> next week", Mon, 9*60, "2026-08-24 09:00"},
		{"tomorrow", Tue, 8*60, "2026-08-18 08:00"},
		{"previous day -> next week", Sun, 12*60, "2026-08-23 12:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NextOccurrence(tt.day, tt.min, now, loc)
			if got.Format("2006-01-02 15:04") != tt.want {
				t.Fatalf("NextOccurrence(%s, %d) = %s, want %s", tt.day, tt.min, got.Format("2006-01-02 15:04"), tt.want)
			}
		})
	}
}

func TestMinutesSinceMidnight(t *testing.T) {
	tests := []struct {
		in   string
		want int
		err  bool
	}{
		{"06:00", 360, false},
		{"21:30", 1290, false},
		{"00:00", 0, false},
		{"23:59", 1439, false},
		{"24:00", 0, true},
		{"06:60", 0, true},
		{"", 0, true},
		{"abc", 0, true},
	}
	for _, tt := range tests {
		got, err := MinutesSinceMidnight(tt.in)
		if tt.err && err == nil {
			t.Fatalf("MinutesSinceMidnight(%q) expected error", tt.in)
		}
		if !tt.err && err != nil {
			t.Fatalf("MinutesSinceMidnight(%q) unexpected error: %v", tt.in, err)
		}
		if !tt.err && got != tt.want {
			t.Fatalf("MinutesSinceMidnight(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestFormatMin(t *testing.T) {
	if FormatMin(1290) != "21:30" {
		t.Fatalf("FormatMin(1290) = %s", FormatMin(1290))
	}
	if FormatMin(360) != "06:00" {
		t.Fatalf("FormatMin(360) = %s", FormatMin(360))
	}
	if FormatMin(0) != "00:00" {
		t.Fatalf("FormatMin(0) = %s", FormatMin(0))
	}
}

func TestIsActiveAt(t *testing.T) {
	// Mon 06:00-21:30
	win := []ScheduleWindow{{Day: Mon, StartMin: 360, EndMin: 1290}}
	loc := time.UTC
	mk := func(y int, mo time.Month, d, h, mi int) time.Time {
		return time.Date(y, mo, d, h, mi, 0, 0, loc)
	}
	// 2024-06-03 is a Monday.
	if !IsActiveAt(win, mk(2024, 6, 3, 10, 0), loc) {
		t.Fatal("Mon 10:00 should be active")
	}
	if IsActiveAt(win, mk(2024, 6, 3, 5, 59), loc) {
		t.Fatal("Mon 05:59 should be inactive (before start)")
	}
	if IsActiveAt(win, mk(2024, 6, 3, 21, 30), loc) {
		t.Fatal("Mon 21:30 should be inactive (end exclusive)")
	}
	// Tue: no window => inactive all day (acceptance #3).
	if IsActiveAt(win, mk(2024, 6, 4, 10, 0), loc) {
		t.Fatal("Tue should be inactive (no window)")
	}
	// Empty schedule => never active.
	if IsActiveAt(nil, mk(2024, 6, 3, 10, 0), loc) {
		t.Fatal("empty schedule never active")
	}
	// Multi-window same day (acceptance #2): 06-09 and 18-21.
	multi := []ScheduleWindow{
		{Day: Mon, StartMin: 360, EndMin: 540},
		{Day: Mon, StartMin: 1080, EndMin: 1260},
	}
	if !IsActiveAt(multi, mk(2024, 6, 3, 8, 0), loc) {
		t.Fatal("Mon 08:00 active (first window)")
	}
	if IsActiveAt(multi, mk(2024, 6, 3, 12, 0), loc) {
		t.Fatal("Mon 12:00 inactive (gap)")
	}
	if !IsActiveAt(multi, mk(2024, 6, 3, 19, 0), loc) {
		t.Fatal("Mon 19:00 active (second window)")
	}
}
