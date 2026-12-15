package values

import (
	"slices"
	"strings"
)

// PrioritizedItems is an items source recipe over an ordinary record query.
// Exact matches lead the first group, prefix matches follow, and every other
// record goes in the second group. Each bucket retains the query's order.
type PrioritizedItems struct {
	Query          QuerySpec `json:"query"`
	Field          string    `json:"field"`
	Exact          []string  `json:"exact,omitempty"`
	Prefixes       []string  `json:"prefixes,omitempty"`
	Label          string    `json:"label"`
	OtherLabel     string    `json:"otherLabel"`
	GroupBy        string    `json:"groupBy,omitempty"`
	EnabledSetting string    `json:"enabledSetting,omitempty"`
}

// Groups reads current records and applies the active grouping.
func (p PrioritizedItems) Groups(reader GraphReader, settings SettingsReader, source SourceConfig) ([]Group, error) {
	query := p.Query
	if source.DedupeEnabled(settings) {
		query.Page = nil
	}
	set, err := reader.Query(query)
	if err != nil {
		return nil, err
	}
	set = source.CollapseDuplicates(set, settings)
	if p.EnabledSetting != "" && settings != nil && !settings.Bool(p.EnabledSetting, true) {
		return set.GroupBy(p.GroupBy), nil
	}

	var exact, prefixes, other []Record
	for _, record := range set.Items() {
		key := record.Field(p.Field).DisplayText()
		switch {
		case slices.Contains(p.Exact, key):
			exact = append(exact, record)
		case slices.ContainsFunc(p.Prefixes, func(prefix string) bool { return strings.HasPrefix(key, prefix) }):
			prefixes = append(prefixes, record)
		default:
			other = append(other, record)
		}
	}
	return []Group{
		NewGroup(p.Label, NewRecordSet(append(exact, prefixes...), reader)),
		NewGroup(p.OtherLabel, NewRecordSet(other, reader)),
	}, nil
}
