package values

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// QueryPreset is the query projection of an ordinary preset record.
type QueryPreset struct {
	ID, Title, Description, Group string
	Kinds                         []string
	Rules                         []FilterRule
	DefaultOn                     bool
	Priority                      int
}

// ReadQueryPresets resolves the query presets from the unified graph reader.
func ReadQueryPresets(reader GraphReader) ([]QueryPreset, error) {
	if reader == nil {
		return nil, nil
	}
	if _, ok := reader.Schema("preset"); !ok {
		return nil, nil
	}
	records, err := reader.Query(QuerySpec{Kind: "preset"})
	if err != nil {
		return nil, err
	}
	var presets []QueryPreset
	var problems error
	for _, record := range records.Items() {
		fields := Args(record.Raw())
		if fields.String("presetKind", "query") != "query" {
			continue
		}
		var rules []FilterRule
		raw, err := json.Marshal(fields["rules"])
		if err == nil {
			err = json.Unmarshal(raw, &rules)
		}
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("%s rules: %w", record.Ref(), err))
			continue
		}
		presets = append(presets, QueryPreset{
			ID: record.Ref().ID, Title: record.Title(), Description: fields.String("description", ""),
			Kinds: fields.Strings("kinds"), Group: fields.String("group", ""), Rules: rules,
			DefaultOn: fields.Bool("defaultOn", false), Priority: fields.Int("priority", 0),
		})
	}
	slices.SortStableFunc(presets, func(a, b QueryPreset) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), strings.Compare(a.Title, b.Title), strings.Compare(a.ID, b.ID))
	})
	return presets, problems
}

func (p QueryPreset) clone() QueryPreset {
	p.Kinds = slices.Clone(p.Kinds)
	p.Rules = (FilterSpec{}).WithRules(p.Rules).Rules()
	return p
}

func (p QueryPreset) universal() bool {
	return len(p.Kinds) == 0 || slices.Contains(p.Kinds, "*")
}

func (p QueryPreset) allowed(kinds []string) bool {
	return p.universal() || slices.ContainsFunc(kinds, func(kind string) bool {
		return slices.Contains(p.Kinds, kind)
	})
}

// filter guards mixed collections with the same OR/AND rule vocabulary.
// The last clause preserves records outside this preset's noun scope.
func (p QueryPreset) filter() FilterSpec {
	rules := p.Rules
	if !p.universal() && len(rules) != 0 {
		rules = slices.Clone(rules)
		for i, kind := range p.Kinds {
			rules = append(rules, FilterRule{Field: "recordKind", Or: i == 0,
				Alternatives: []PropertyPredicate{{Op: "neq", Value: kind}}})
		}
	}
	return (FilterSpec{}).WithRules(rules).withoutEmptyRules()
}

// leadingRule returns a rule equivalent to the preset when its property is
// supplied by the source. A fallback clause can refine a missing property.
func (p QueryPreset) leadingRule() (FilterRule, bool) {
	switch {
	case len(p.Rules) == 1:
		return p.Rules[0], true
	case len(p.Rules) > 1 && p.Rules[1].Or && p.Rules[1].Field == p.Rules[0].Field &&
		len(p.Rules[1].Alternatives) == 1 && p.Rules[1].Alternatives[0].Op == "unset":
		return p.Rules[0], true
	default:
		return FilterRule{}, false
	}
}

type presetRuleLink struct {
	id        string
	rule      FilterRule
	preceding []string
}

// CollectionKinds describes the available noun kinds even when the query has
// no matching rows. An adapter can supply declared kinds for an in-memory set.
func (n Nav) CollectionKinds() []string {
	kinds := slices.Clone(n.presetKinds)
	if n.panes != nil {
		kinds = append(kinds, n.panes.config.paneKind())
	}
	if n.collectionQuery != nil {
		kinds = append(kinds, n.collectionQuery.resultKinds...)
	}
	for _, record := range n.items.items {
		if !record.transient {
			kinds = append(kinds, record.Kind())
		}
	}
	return dedupeQueryKinds(kinds)
}

// WithQueryPresets installs the matching catalog and adopts its defaults.
func (n Nav) WithQueryPresets(presets []QueryPreset, kinds []string, defaults Map) Nav {
	return n.withQueryPresets(presets, kinds, defaults, true)
}

func (n Nav) withQueryPresets(presets []QueryPreset, kinds []string, defaults Map, linkDefaults bool) Nav {
	previous := n.effectiveFilter(n.filter)
	sourceDefaults := n.withLinkedRules(n.defaultRules, presetIDs(n.presets))
	manualDefaults := slices.Clone(sourceDefaults)
	manual := n.filter
	install := !n.presetCatalog
	n.presets, n.presetLinks, n.defaultPresets = nil, nil, nil
	n.presetCatalog = true
	n.presetKinds = dedupeQueryKinds(slices.Concat(kinds, n.CollectionKinds()))
	for _, preset := range presets {
		if preset.allowed(n.presetKinds) {
			n.presets = append(n.presets, preset.clone())
		}
	}
	for _, preset := range n.presets {
		if rule, ok := preset.leadingRule(); ok && linkDefaults {
			index := slices.IndexFunc(manualDefaults, func(current FilterRule) bool { return current.Field == rule.Field })
			if index >= 0 {
				if !sameFilterRule(manualDefaults[index], rule) {
					continue
				}
				link := presetRuleLink{id: preset.ID, rule: rule}
				for _, current := range sourceDefaults {
					if current.Field == rule.Field {
						break
					}
					link.preceding = append(link.preceding, current.Field)
				}
				n.presetLinks = append(n.presetLinks, link)
				manualDefaults = slices.Delete(manualDefaults, index, index+1)
			}
		}
		if Args(defaults).Bool(preset.ID, preset.DefaultOn) {
			n.defaultPresets = append(n.defaultPresets, preset.ID)
		}
	}
	slices.SortStableFunc(n.presetLinks, func(a, b presetRuleLink) int {
		return cmp.Compare(len(a.preceding), len(b.preceding))
	})
	n.defaultRules = manualDefaults
	if install {
		manual = manual.WithRules(n.withoutPresetLinks(manual.rules))
	}
	if n.presetSelection {
		n.activePresets = n.keepPresetIDs(n.activePresets)
	} else {
		n.activePresets = n.defaultPresets
	}
	if !previous.equivalent(n.effectiveFilter(manual)) {
		return n.withFilter(manual, true)
	}
	n.filter = manual
	return n
}

// QueryPresets returns independent copies of the matching preset records.
func (n Nav) QueryPresets() []QueryPreset {
	out := make([]QueryPreset, len(n.presets))
	for i, preset := range n.presets {
		out[i] = preset.clone()
	}
	return out
}

// ActivePresets returns the currently checked IDs.
func (n Nav) ActivePresets() []string { return slices.Clone(n.activePresets) }

// WithPresets updates the preset selection while keeping manual filters and search.
func (n Nav) WithPresets(selected []QueryPreset) Nav {
	if !n.presetCatalog {
		n.presets = make([]QueryPreset, len(selected))
		for i, preset := range selected {
			n.presets[i] = preset.clone()
		}
		n.activePresets, n.presetSelection = presetIDs(selected), true
		return n.withFilter(n.filter, true)
	}
	return n.withPresetIDs(presetIDs(selected), true)
}

func presetIDs(presets []QueryPreset) []string {
	ids := make([]string, len(presets))
	for i, preset := range presets {
		ids[i] = preset.ID
	}
	return ids
}

func (n Nav) keepPresetIDs(ids []string) []string {
	var selected []string
	for _, preset := range n.presets {
		if slices.Contains(ids, preset.ID) {
			selected = append(selected, preset.ID)
		}
	}
	return selected
}

func (n Nav) withPresetIDs(ids []string, explicit bool) Nav {
	selected := n.keepPresetIDs(ids)
	if len(n.presets) == 0 {
		return n
	}
	same := slices.Equal(n.activePresets, selected)
	n.activePresets, n.presetSelection = selected, explicit
	if same {
		return n
	}
	return n.withFilter(n.filter, true)
}

func (n Nav) presetFilter() FilterSpec {
	var filter FilterSpec
	for _, preset := range n.presets {
		if slices.Contains(n.activePresets, preset.ID) {
			if at := slices.IndexFunc(n.presetLinks, func(link presetRuleLink) bool { return link.id == preset.ID }); at >= 0 {
				preset.Rules = []FilterRule{n.presetLinks[at].rule}
			}
			filter = filter.And(preset.filter())
		}
	}
	return filter
}

func (n Nav) effectiveFilter(manual FilterSpec) FilterSpec {
	return n.presetFilter().And(manual)
}

func (n Nav) withoutPresetLinks(rules []FilterRule) []FilterRule {
	return slices.DeleteFunc(slices.Clone(rules), func(rule FilterRule) bool {
		return slices.ContainsFunc(n.presetLinks, func(link presetRuleLink) bool {
			return sameFilterRule(link.rule, rule)
		})
	})
}

func (n Nav) withLinkedRules(rules []FilterRule, ids []string) []FilterRule {
	out := slices.Clone(rules)
	for _, link := range n.presetLinks {
		if slices.Contains(ids, link.id) && !slices.ContainsFunc(out, func(rule FilterRule) bool { return rule.Field == link.rule.Field }) {
			position := 0
			for i, rule := range out {
				if slices.Contains(link.preceding, rule.Field) {
					position = i + 1
				}
			}
			out = slices.Insert(out, position, link.rule)
		}
	}
	return out
}

// applyPresetDraft converts a removed or edited linked rule into a preset
// change. Other active presets stay separate from the draft's manual rules.
func (n Nav) applyPresetDraft(d QueryDraft) (Nav, []FilterRule) {
	if !d.editPresetLinks {
		if d.sharePresets {
			n.activePresets = n.keepPresetIDs(d.presetIDs)
			n.presetSelection = d.presetSelection
		}
		return n, d.rules
	}
	if d.resetFilter {
		n.activePresets = n.defaultPresets
		n.presetSelection = false
		return n, n.withoutPresetLinks(d.rules)
	}
	ids := slices.Clone(n.activePresets)
	rules := slices.Clone(d.rules)
	for _, link := range n.presetLinks {
		// Only a badge the draft originally represented has preset ownership.
		if !slices.Contains(d.linkedPresetIDs, link.id) {
			continue
		}
		if index := slices.IndexFunc(rules, func(rule FilterRule) bool { return sameFilterRule(rule, link.rule) }); index >= 0 {
			rules = slices.Delete(rules, index, index+1)
		} else {
			ids = slices.DeleteFunc(ids, func(id string) bool { return id == link.id })
		}
	}
	n.presetSelection = n.presetSelection || !slices.Equal(n.activePresets, ids)
	n.activePresets = ids
	return n, rules
}

// ActivePresets returns this region's checked IDs.
func (r Region) ActivePresets() []string { return r.nav.ActivePresets() }

// WithPresets applies the checked presets to this region's collection.
func (r Region) WithPresets(selected []QueryPreset) Region {
	r.nav = r.nav.WithPresets(selected)
	return r
}

// ApplyQueryPresets updates the owning region and its declared query scope.
func (s Screen) ApplyQueryPresets(target string, selected []QueryPreset) Screen {
	return s.applyQuery(target, func(nav Nav) Nav { return nav.WithPresets(selected) })
}

// WithCollectionPresets mounts the catalog on a list or navigation collection.
func (r Region) WithCollectionPresets(reader GraphReader, settings SettingsReader, kinds []string, defaults Map) Region {
	if r.IsPicker() {
		return r
	}
	return r.withCollectionPresets(reader, settings, kinds, defaults, true)
}

// WithQuerySwitchPresets makes configured presets available when Switches is
// opened on a picker, without applying preset defaults to the picker's source.
func (r Region) WithQuerySwitchPresets(reader GraphReader, settings SettingsReader, defaults Map) Region {
	return r.withCollectionPresets(reader, settings, nil, defaults, !r.IsPicker())
}

func (r Region) withCollectionPresets(reader GraphReader, settings SettingsReader, kinds []string, defaults Map, applyDefaults bool) Region {
	if (r.kind != RegionList && r.kind != RegionNav) ||
		settings != nil && !settings.Bool("query.presetsEnabled", true) {
		return r
	}
	presets, err := ReadQueryPresets(reader)
	r.nav.presetWarnings = nil
	if err != nil {
		r.nav.presetWarnings = []string{err.Error()}
	}
	overrides := make(Map, len(r.source.PresetDefaults)+len(defaults))
	maps.Copy(overrides, r.source.PresetDefaults)
	for id, setting := range r.source.PresetDefaultOffWhen {
		if settings != nil && settings.Bool(setting, false) {
			overrides[id] = false
		}
	}
	maps.Copy(overrides, defaults)
	if !applyDefaults {
		for _, preset := range presets {
			overrides[preset.ID] = false
		}
		r.nav.presetSelection = true
	}
	r.nav = r.nav.withQueryPresets(presets, kinds, overrides, applyDefaults)
	return r
}

// QueryPresetRules captures the collection's structured rules for a saved preset.
func (n Nav) QueryPresetRules() []FilterRule {
	var result []FilterRule
	// Distribute AND across each expression's OR groups so saving and
	// reapplying the current rules preserves their meaning.
	result = conjoinFilterRules(result, n.filter.rules)
	for _, preset := range n.presets {
		if slices.Contains(n.activePresets, preset.ID) {
			result = conjoinFilterRules(result, preset.filter().rules)
		}
	}
	return (FilterSpec{}).WithRules(result).Rules()
}

func conjoinFilterRules(a, b []FilterRule) []FilterRule {
	if len(a) == 0 {
		return slices.Clone(b)
	}
	if len(b) == 0 {
		return slices.Clone(a)
	}
	var joined []FilterRule
	for _, left := range filterRuleClauses(a) {
		for _, right := range filterRuleClauses(b) {
			clause := slices.Concat(left, right)
			clause[0].Or, clause[len(left)].Or = len(joined) > 0, false
			joined = append(joined, clause...)
		}
	}
	return joined
}

func filterRuleClauses(rules []FilterRule) [][]FilterRule {
	var clauses [][]FilterRule
	for _, rule := range rules {
		if len(clauses) == 0 || rule.Or {
			clauses = append(clauses, nil)
		}
		i := len(clauses) - 1
		clauses[i] = append(clauses[i], rule)
	}
	return clauses
}
