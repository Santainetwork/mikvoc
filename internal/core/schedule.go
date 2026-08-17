package core

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// DayOfWeek is a RouterOS/MikVoc day-of-week abbreviation.
type DayOfWeek string

const (
	Mon DayOfWeek = "mon"
	Tue DayOfWeek = "tue"
	Wed DayOfWeek = "wed"
	Thu DayOfWeek = "thu"
	Fri DayOfWeek = "fri"
	Sat DayOfWeek = "sat"
	Sun DayOfWeek = "sun"
)

// ScheduleWindow is a single active time window on a specific day.
// StartMin/EndMin are minutes since 00:00. End > Start (no midnight crossing in v1).
type ScheduleWindow struct {
	Day      DayOfWeek `json:"day"`
	StartMin int       `json:"start_min"`
	EndMin   int       `json:"end_min"`
}

// Schedule is the full active-window schedule for one hotspot user.
type Schedule struct {
	RouterID int              `json:"router_id"`
	UserName string           `json:"user_name"`
	Windows  []ScheduleWindow `json:"windows"`
}

// ValidateDay returns a normalized day or an error.
func ValidateDay(d string) (DayOfWeek, error) {
	switch DayOfWeek(strings.ToLower(strings.TrimSpace(d))) {
	case Mon:
		return Mon, nil
	case Tue:
		return Tue, nil
	case Wed:
		return Wed, nil
	case Thu:
		return Thu, nil
	case Fri:
		return Fri, nil
	case Sat:
		return Sat, nil
	case Sun:
		return Sun, nil
	default:
		return "", fmt.Errorf("invalid day_of_week %q", d)
	}
}

// timeDay returns the time.Weekday for a DayOfWeek (Sunday=0 convention).
func (d DayOfWeek) weekday() time.Weekday {
	switch d {
	case Mon:
		return time.Monday
	case Tue:
		return time.Tuesday
	case Wed:
		return time.Wednesday
	case Thu:
		return time.Thursday
	case Fri:
		return time.Friday
	case Sat:
		return time.Saturday
	case Sun:
		return time.Sunday
	}
	return time.Monday
}

// ValidateWindow checks minute ranges and the no-midnight-crossing constraint.
func ValidateWindow(w ScheduleWindow) error {
	if _, err := ValidateDay(string(w.Day)); err != nil {
		return err
	}
	if w.StartMin < 0 || w.StartMin >= 24*60 {
		return fmt.Errorf("start time out of range: %d", w.StartMin)
	}
	if w.EndMin < 0 || w.EndMin > 24*60 {
		return fmt.Errorf("end time out of range: %d", w.EndMin)
	}
	if w.EndMin <= w.StartMin {
		return fmt.Errorf("window must not cross midnight (end %d <= start %d)", w.EndMin, w.StartMin)
	}
	return nil
}

// SortWindows returns a deterministic ordering of windows (day, then start).
func SortWindows(ws []ScheduleWindow) []ScheduleWindow {
	out := make([]ScheduleWindow, len(ws))
	copy(out, ws)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		if out[i].StartMin != out[j].StartMin {
			return out[i].StartMin < out[j].StartMin
		}
		return out[i].EndMin < out[j].EndMin
	})
	return out
}

// NextOccurrence returns the next date/time (in loc) at or after now whose
// weekday matches d and whose time-of-day equals minutesSinceMidnight.
// Used to anchor a weekly (interval=7d) RouterOS scheduler's start-date/start-time.
func NextOccurrence(d DayOfWeek, minutesSinceMidnight int, now time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	wd := d.weekday()

	// First candidate: today at the target time.
	candidate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).
		Add(time.Duration(minutesSinceMidnight) * time.Minute)

	// Advance day-by-day until candidate weekday matches and candidate >= now.
	// Cap to 8 days to guarantee termination (weekday must repeat within 7 days).
	for i := 0; i < 8; i++ {
		if candidate.Weekday() == wd && !candidate.Before(now) {
			return candidate
		}
		candidate = candidate.AddDate(0, 0, 1)
	}
	// Unreachable: fall back to the 8-day-ahead value.
	return candidate
}

// MinutesSinceMidnight parses an "HH:MM" or "HH:MM:SS" string into minutes.
func MinutesSinceMidnight(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty time")
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return 0, fmt.Errorf("invalid time %q", s)
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil {
		return 0, fmt.Errorf("invalid hour in %q", s)
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil {
		return 0, fmt.Errorf("invalid minute in %q", s)
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("time out of range %q", s)
	}
	return h*60 + m, nil
}

// FormatMin returns "HH:MM" for a minute count.
func FormatMin(min int) string {
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

// IsActiveAt reports whether any window makes the user active at t (in loc).
// A window matches when t's weekday equals the window day and its minute-of-day
// is in [StartMin, EndMin). Empty windows => never active.
func IsActiveAt(windows []ScheduleWindow, t time.Time, loc *time.Location) bool {
	if loc == nil {
		loc = time.Local
	}
	t = t.In(loc)
	wd := t.Weekday()
	minute := t.Hour()*60 + t.Minute()
	for _, w := range windows {
		if w.Day.weekday() != wd {
			continue
		}
		if minute >= w.StartMin && minute < w.EndMin {
			return true
		}
	}
	return false
}
