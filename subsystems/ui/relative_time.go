package ui

import (
	"fmt"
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
	future := at.After(now)
	elapsed := now.Sub(at)
	if future {
		elapsed = at.Sub(now)
	}
	var count int64
	var unit string
	switch {
	case elapsed < time.Minute:
		return "just now", true
	case elapsed < time.Hour:
		count, unit = int64(elapsed/time.Minute), "m"
	case elapsed < 24*time.Hour:
		count, unit = int64(elapsed/time.Hour), "h"
	case elapsed < 48*time.Hour:
		if future {
			return "tomorrow", true
		}
		return "yesterday", true
	case elapsed < 7*24*time.Hour:
		count, unit = int64(elapsed/(24*time.Hour)), "d"
	case elapsed < 30*24*time.Hour:
		count, unit = int64(elapsed/(7*24*time.Hour)), "w"
	case elapsed < 365*24*time.Hour:
		count, unit = int64(elapsed/(30*24*time.Hour)), "mo"
	default:
		count, unit = int64(elapsed/(365*24*time.Hour)), "y"
	}
	label := fmt.Sprintf("%d%s", count, unit)
	if future {
		return "in " + label, true
	}
	return label + " ago", true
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
}

func timestampDisplayFromParams(params values.Map) timestampDisplay {
	now, ok := params["now"].(time.Time)
	if !ok {
		now = time.Now()
	}
	return timestampDisplay{relative: values.Args(params).Bool("timeRelative", true), now: now}
}

func (d timestampDisplay) field(f values.Field) string {
	raw := f.DisplayText()
	if d.relative && f.Kind == values.FieldTime {
		text, _ := FormatRelativeTime(raw, d.now)
		return text
	}
	return raw
}

func (d timestampDisplay) header(raw string) string {
	if d.relative {
		text, _ := FormatRelativeTime(raw, d.now)
		return text
	}
	if at, ok := parseTimestamp(raw); ok {
		return at.Format("2006-01-02 15:04")
	}
	return raw
}
