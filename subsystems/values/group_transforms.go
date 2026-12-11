package values

import (
	"fmt"
	"strings"
	"time"
)

// ParseGroupExpr splits a transform expression, or returns a plain field.
func ParseGroupExpr(expr string) (fn, field string) {
	expr = strings.TrimSpace(expr)
	name, operand, open := strings.Cut(expr, "(")
	operand, closed := strings.CutSuffix(operand, ")")
	name, operand = strings.TrimSpace(name), strings.TrimSpace(operand)
	if !open || !closed || name == "" || operand == "" || strings.ContainsAny(operand, "()") {
		return "", expr
	}
	return name, operand
}

// FormatGroupExpr builds an expression. Exact grouping uses the plain field name.
func FormatGroupExpr(fn, field string) string {
	if fn == "" || fn == "exact" {
		return field
	}
	return fn + "(" + field + ")"
}

// IsDateField reports whether a property supports the date transform picker.
func IsDateField(field Field) bool {
	return field.Kind == FieldDate || field.Kind == FieldTime ||
		field.Name == "snoozedUntil" || strings.HasSuffix(field.Name, "At")
}

var groupTransforms = [...]string{"date", "week", "month", "year", "hour", "relative", "exact"}

func groupLabel(fn string, field Field, now time.Time) string {
	if fn == "" || fn == "exact" {
		if text := field.DisplayText(); text != "" {
			return text
		}
		return "(none)"
	}
	stamp, ok := field.Value.(time.Time)
	if !ok {
		stamp, _, ok = parseAbsoluteDate(strings.TrimSpace(field.DisplayText()))
	}
	if !ok {
		return "(none)"
	}
	stamp = stamp.UTC()
	switch fn {
	case "date":
		return stamp.Format(time.DateOnly)
	case "week":
		year, week := stamp.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	case "month":
		return stamp.Format("2006-01")
	case "year":
		return stamp.Format("2006")
	case "hour":
		return stamp.Format("2006-01-02 15:00")
	case "relative":
		return relativeGroupLabel(stamp, now.UTC())
	default:
		return "(none)"
	}
}

func relativeGroupLabel(stamp, now time.Time) string {
	today := now.Truncate(24 * time.Hour)
	y, w := today.ISOWeek()
	stampYear, stampWeek := stamp.ISOWeek()
	switch {
	case stamp.After(now):
		return "Upcoming"
	case !stamp.Before(today):
		return "Today"
	case !stamp.Before(today.AddDate(0, 0, -1)):
		return "Yesterday"
	case y == stampYear && w == stampWeek:
		return "This week"
	case today.Year() == stamp.Year() && today.Month() == stamp.Month():
		return "This month"
	default:
		return "Earlier"
	}
}
