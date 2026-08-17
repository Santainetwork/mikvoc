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
