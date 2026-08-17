package routeros

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"mikvoc/internal/core"
)

// ScheduleSchedulerPrefix is the name prefix for all MikVoc-generated schedule schedulers.
const ScheduleSchedulerPrefix = "mikvoc-sched-"

// scheduleComment marks schedulers owned by MikVoc (never touch others).
const scheduleComment = "mikvoc-sched"

var rosMonths = [...]string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}

// scheduleKey returns a stable, injection-safe key derived from a username.
func scheduleKey(userName string) string {
	sum := md5.Sum([]byte(userName))
	return hex.EncodeToString(sum[:4])
}

// escapeRouterOSString escapes a value for safe embedding inside a RouterOS
// double-quoted script string.
func escapeRouterOSString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, `$`, `\$`)
	return s
}

// buildScheduleEvent returns an idempotent on-event script that sets a user's
// disabled flag. Guarded by len check so it never errors on a missing user.
func buildScheduleEvent(userName string, disabled bool) string {
	val := "no"
	if disabled {
		val = "yes"
	}
	escaped := escapeRouterOSString(userName)
	return fmt.Sprintf(
		`:local uid [/ip hotspot user find where name="%s"]; :if ([:len $uid] > 0) do={ /ip hotspot user set disabled=%s $uid; }`,
		escaped, val,
	)
}

// rosStartDate formats a time as RouterOS scheduler start-date (jun/01/2024).
func rosStartDate(t time.Time) string {
	return fmt.Sprintf("%s/%02d/%04d", rosMonths[t.Month()-1], t.Day(), t.Year())
}

// rosStartTime formats a time as RouterOS scheduler start-time (06:00:00).
func rosStartTime(t time.Time) string {
	return fmt.Sprintf("%02d:%02d:%02d", t.Hour(), t.Minute(), t.Second())
}

// buildScheduleSchedulers produces the list of scheduler add-params for one user.
// Two schedulers per window (enable at start, disable at end), each weekly.
func buildScheduleSchedulers(userName string, windows []core.ScheduleWindow, now time.Time, loc *time.Location) []map[string]string {
	prefix := ScheduleSchedulerPrefix + scheduleKey(userName) + "-"
	events := make([]map[string]string, 0, len(windows)*2)
	for i, w := range windows {
		base := fmt.Sprintf("%s%02d", prefix, i)
		onAt := core.NextOccurrence(w.Day, w.StartMin, now, loc)
		offAt := core.NextOccurrence(w.Day, w.EndMin, now, loc)
		events = append(events,
			map[string]string{
				"name":       base + "-on",
				"start-date": rosStartDate(onAt),
				"start-time": rosStartTime(onAt),
				"interval":   "7d",
				"on-event":   buildScheduleEvent(userName, false),
				"comment":    scheduleComment,
			},
			map[string]string{
				"name":       base + "-off",
				"start-date": rosStartDate(offAt),
				"start-time": rosStartTime(offAt),
				"interval":   "7d",
				"on-event":   buildScheduleEvent(userName, true),
				"comment":    scheduleComment,
			},
		)
	}
	return events
}

// ReconcileSchedule pushes (or clears) the on-device schedulers for a user's
// schedule. Idempotent: removes any prior MikVoc schedulers for this user first,
// then adds fresh ones. Empty windows clears the schedule entirely.
func (c *Client) ReconcileSchedule(userName string, windows []core.ScheduleWindow, now time.Time, loc *time.Location) error {
	prefix := ScheduleSchedulerPrefix + scheduleKey(userName) + "-"

	// Remove existing schedulers for this user (by name prefix, MikVoc-owned only).
	rows, err := c.Run("/system/scheduler/print")
	if err != nil {
		return err
	}
	for _, row := range rows {
		name := row["name"]
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if row["comment"] != scheduleComment {
			continue
		}
		if _, err := c.Run("/system/scheduler/remove", map[string]string{".id": row[".id"]}); err != nil {
			return err
		}
	}

	for _, params := range buildScheduleSchedulers(userName, windows, now, loc) {
		if _, err := c.Run("/system/scheduler/add", params); err != nil {
			return err
		}
	}

	// Apply the current state immediately so the user is correct between now and
	// the next scheduler boundary (acceptance: active inside window, disabled
	// outside; a day with no window is disabled all day). When windows is empty
	// the schedule was cleared, so leave the user untouched.
	if len(windows) > 0 {
		disable := !core.IsActiveAt(windows, now, loc)
		if err := c.applyUserDisabled(userName, disable); err != nil {
			return err
		}
	}
	return nil
}

// applyUserDisabled sets disabled on a hotspot user by name (idempotent, no-op if absent).
func (c *Client) applyUserDisabled(userName string, disabled bool) error {
	rows, err := c.Run("/ip/hotspot/user/print", map[string]string{"?name": userName})
	if err != nil {
		return err
	}
	val := "no"
	if disabled {
		val = "yes"
	}
	for _, row := range rows {
		id := row[".id"]
		if id == "" {
			continue
		}
		if _, err := c.Run("/ip/hotspot/user/set", map[string]string{".id": id, "disabled": val}); err != nil {
			return err
		}
	}
	return nil
}
