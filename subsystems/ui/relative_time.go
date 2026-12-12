package ui

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// FormatRelativeTime presents a timestamp relative to now without changing it.
// Invalid timestamps are returned unchanged with false.
func FormatRelativeTime(raw string, now time.Time) (string, bool) {
	at, ok := parseTimestamp(raw)
	if !ok {
		return raw, false
	}
	label, _ := relativeTime(at, now)
	return label, true
}

// relativeTime returns the label and the first instant at which it can change.
func relativeTime(at, now time.Time) (string, time.Time) {
	future := at.After(now)
	elapsed := now.Sub(at)
	if future {
		elapsed = at.Sub(now)
	}
	var quantum, lower, upper time.Duration
	var unit string
	switch {
	case elapsed < time.Minute:
		return "just now", at.Add(time.Minute)
	case elapsed < time.Hour:
		quantum, unit, lower, upper = time.Minute, "m", time.Minute, time.Hour
	case elapsed < 24*time.Hour:
		quantum, unit, lower, upper = time.Hour, "h", time.Hour, 24*time.Hour
	case elapsed < 48*time.Hour:
		if future {
			return "tomorrow", at.Add(-24*time.Hour + time.Nanosecond)
		}
		return "yesterday", at.Add(48 * time.Hour)
	case elapsed < 7*24*time.Hour:
		quantum, unit, lower, upper = 24*time.Hour, "d", 48*time.Hour, 7*24*time.Hour
	case elapsed < 30*24*time.Hour:
		quantum, unit, lower, upper = 7*24*time.Hour, "w", 7*24*time.Hour, 30*24*time.Hour
	case elapsed < 365*24*time.Hour:
		quantum, unit, lower, upper = 30*24*time.Hour, "mo", 30*24*time.Hour, 365*24*time.Hour
	default:
		quantum, unit, lower, upper = 365*24*time.Hour, "y", 365*24*time.Hour, time.Duration(1<<63-1)
	}
	count := elapsed / quantum
	label := fmt.Sprintf("%d%s", count, unit)
	if future {
		return "in " + label, at.Add(-max(count*quantum, lower) + time.Nanosecond)
	}
	return label + " ago", at.Add(count*quantum + min(quantum, upper-count*quantum))
}

func parseTimestamp(raw string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04"} {
		if at, err := time.Parse(layout, raw); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}

type timestampDisplay struct {
	relative bool
	now      time.Time
	expires  *time.Time
}

const timestampExpiryParam = "timestampExpiry"

func timestampDisplayFromParams(params values.Map) timestampDisplay {
	now, ok := params["now"].(time.Time)
	if !ok {
		now = time.Now()
	}
	expires, _ := params[timestampExpiryParam].(*time.Time)
	return timestampDisplay{relative: values.Args(params).Bool("timeRelative", true), now: now, expires: expires}
}

func (d timestampDisplay) format(raw string) string {
	at, ok := parseTimestamp(raw)
	if !ok {
		return raw
	}
	label, next := relativeTime(at, d.now)
	if d.expires != nil && (d.expires.IsZero() || next.Before(*d.expires)) {
		*d.expires = next
	}
	return label
}

func (d timestampDisplay) field(f values.Field) string {
	raw := f.DisplayText()
	if d.relative && f.Kind == values.FieldTime {
		return d.format(raw)
	}
	return raw
}

// singleLineCell flattens embedded newlines and tabs so multiline field values
// (such as shell scripts in command/notes) stay inside one table cell instead
// of shifting subsequent columns onto the next terminal row.
func singleLineCell(s string) string {
	if !strings.ContainsAny(s, "\r\n\t") {
		return s
	}
	return strings.Join(strings.Fields(s), " ")
}

func (d timestampDisplay) header(raw string) string {
	if d.relative {
		return d.format(raw)
	}
	if at, ok := parseTimestamp(raw); ok {
		return at.Format("2006-01-02 15:04")
	}
	return raw
}
