package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// pagePickerUsage groups observations by the page definition behind each route.
func (a *PageAssembler) pagePickerUsage() (map[string]values.PageUsage, time.Time, error) {
	set, err := a.reader.Query(values.QuerySpec{Kind: values.PageUsageKind})
	if err != nil {
		return nil, time.Time{}, err
	}
	usage := make(map[string]values.PageUsage, set.Len())
	var latest time.Time
	for _, rec := range set.Items() {
		view := rec.Field("view").DisplayText()
		entry := values.ReadPageUsage(rec)
		usage[view] = usage[view].Merge(entry)
		if entry.LastAccessed.After(latest) {
			latest = entry.LastAccessed
		}
	}
	return usage, latest, nil
}

func orderPagePickerRows(rows []values.Record, usage map[string]values.PageUsage, latest time.Time, mode string) {
	slices.SortStableFunc(rows, func(left, right values.Record) int {
		a, b := usage[left.Ref().ID], usage[right.Ref().ID]
		alphabetical := cmp.Or(
			strings.Compare(strings.ToLower(left.Title()), strings.ToLower(right.Title())),
			strings.Compare(left.Ref().ID, right.Ref().ID),
		)
		switch mode {
		case "frecency":
			return cmp.Or(cmp.Compare(b.Frecency(latest), a.Frecency(latest)), b.LastAccessed.Compare(a.LastAccessed), alphabetical)
		case "recency":
			return cmp.Or(b.LastAccessed.Compare(a.LastAccessed), alphabetical)
		default:
			return alphabetical
		}
	})
}

func pageUsageSummary(description string, usage values.PageUsage) string {
	if usage.LastAccessed.IsZero() {
		return description
	}
	visits := "visits"
	if usage.Visits == 1 {
		visits = "visit"
	}
	summary := fmt.Sprintf("%d %s · last opened %s", usage.Visits, visits, usage.LastAccessed.Format(time.DateOnly))
	if description == "" {
		return summary
	}
	return summary + " · " + description
}
