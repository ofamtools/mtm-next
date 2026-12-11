package ui

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func pickerRowHint(record values.Record) string {
	keys := values.Args(record.Raw()).Strings("badgeKeys")
	if text, ok := record.Field("badgeKeys").Value.(string); ok {
		keys = strings.Fields(text)
	}
	if len(keys) == 0 {
		return ""
	}
	return strings.Join(keys, "")
}

func pickerHintCell(label string) any {
	if label == "" {
		return ""
	}
	return []ochazukeui.InlineRun{{Text: "[" + label + "]", Tone: "key"}}
}

func hasPickerHints(set values.RecordSet) bool {
	for _, record := range set.Items() {
		if pickerRowHint(record) != "" {
			return true
		}
	}
	return false
}

func distinctPickerBadges(set values.RecordSet, field string) bool {
	for _, record := range set.Items() {
		badge := pickerBadgeValue(record, field, nil)
		if badge != "" && badge != pickerRowHint(record) {
			return true
		}
	}
	return false
}
