package values

import (
	"fmt"
	"slices"
)

// ActivityConfig describes a chronological parent/artifact collection. All
// noun names, classifications, status properties and routes are supplied by data.
type ActivityConfig struct {
	ShowTurnHeaders  bool   `json:"showTurnHeaders,omitempty"`
	IncludeUngrouped bool   `json:"includeUngrouped,omitempty"`
	UngroupedLabel   string `json:"ungroupedLabel,omitempty"`
	HideReadSetting  string `json:"hideReadSetting,omitempty"`
	// MaxGroups caps the newest high-level items (parents and ungrouped records)
	// of a recent feed. MaxGroupsSetting names a setting that overrides it. Zero
	// shows them all.
	MaxGroups        int    `json:"maxGroups,omitempty"`
	MaxGroupsSetting string `json:"maxGroupsSetting,omitempty"`
	// FocusableTurnHeaders makes each parent the first selectable row of its group.
	FocusableTurnHeaders bool                `json:"focusableTurnHeaders,omitempty"`
	Setting              string              `json:"setting"`
	Value                string              `json:"value"`
	Parent               ActivityType        `json:"parent"`
	Types                []ActivityType      `json:"types"`
	SortBy               string              `json:"sortBy"`
	Leading              []GroupItemConfig   `json:"leading"`
	LinksSetting         string              `json:"linksSetting"`
	TypesSetting         string              `json:"typesSetting"`
	DefaultLinks         []string            `json:"defaultLinks"`
	DefaultTypes         []string            `json:"defaultTypes"`
	Unread               PropertyPredicate   `json:"unread"`
	Retain               []PropertyPredicate `json:"retain"`
	Gutter               []ActivityStatus    `json:"gutter"`
	ReadField            string              `json:"readField"`
	Summary              string              `json:"summary"`
}

// ActivityType is a declarative classification, also used for count badges.
type ActivityType struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Label          string   `json:"label"`
	Glyph          string   `json:"glyph"`
	Tone           string   `json:"tone"`
	Where          Map      `json:"where,omitempty"`
	RequireRelated []string `json:"requireRelated,omitempty"`
}

type ActivityStatus struct {
	Predicate PropertyPredicate `json:"predicate"`
	Glyph     string            `json:"glyph"`
	Tone      string            `json:"tone"`
}

// ActivityBadge is an immutable presentation value.
type ActivityBadge struct {
	id, label, tone string
	count           int
	selected        bool
}

func (b ActivityBadge) ID() string     { return b.id }
func (b ActivityBadge) Label() string  { return b.label }
func (b ActivityBadge) Tone() string   { return b.tone }
func (b ActivityBadge) Count() int     { return b.count }
func (b ActivityBadge) Selected() bool { return b.selected }

type activityProjection struct {
	config   ActivityConfig
	scope    Ref
	view     string
	summary  string
	badges   []ActivityBadge
	selected []string
	types    map[Ref]ActivityType
	children map[Ref]RecordSet
}

func (s SourceConfig) activityEnabled(reader GraphReader) bool {
	if s.Activity == nil {
		return false
	}
	if s.Activity.Setting == "" {
		return true
	}
	rec, err := reader.Load(Ref{Kind: "setting", ID: s.Activity.Setting})
	return err == nil && rec.Field("value").DisplayText() == s.Activity.Value
}

func activityHideRead(reader GraphReader, key string) bool {
	if reader == nil || key == "" {
		return false
	}
	rec, err := reader.Load(Ref{Kind: "setting", ID: key})
	if err != nil {
		return false
	}
	if b, ok := rec.Field("value").AsBool(); ok {
		return b
	}
	return rec.Field("value").DisplayText() == "true"
}

// highLevelLimit is the live cap on a recent feed's high-level items, 0 for none.
func (c ActivityConfig) highLevelLimit(reader GraphReader) int {
	limit := c.MaxGroups
	if reader != nil && c.MaxGroupsSetting != "" {
		if rec, err := reader.Load(Ref{Kind: "setting", ID: c.MaxGroupsSetting}); err == nil {
			limit = Args{"value": rec.Field("value").Value}.Int("value", limit)
		}
	}
	return max(0, limit)
}

// newestHighLevel keeps the newest limit records across parents and loose
// records together. parents and groups are parallel.
func (c ActivityConfig) newestHighLevel(parents []Record, groups []Group, loose []Record, limit int) ([]Group, []Record) {
	if limit == 0 || len(parents)+len(loose) <= limit {
		return groups, loose
	}
	ranked := NewRecordSet(slices.Concat(parents, loose), nil).SortBy(c.SortBy, true).Items()
	keep := make(map[Ref]bool, limit)
	for _, rec := range ranked[:limit] {
		keep[rec.Ref()] = true
	}
	var keptGroups []Group
	for i, parent := range parents {
		if keep[parent.Ref()] {
			keptGroups = append(keptGroups, groups[i])
		}
	}
	return keptGroups, slices.DeleteFunc(loose, func(rec Record) bool { return !keep[rec.Ref()] })
}

func activitySelection(reader GraphReader, key string, scope Ref, fallback []string) []string {
	if reader != nil && key != "" {
		if rec, err := reader.Load(Ref{Kind: "setting", ID: key}); err == nil {
			if m, ok := rec.Field("value").Value.(Map); ok {
				if selected, exists := m[scope.String()]; exists {
					return slices.Clone(stringList(selected))
				}
			}
		}
	}
	return slices.Clone(fallback)
}

func (t ActivityType) matches(rec Record, required map[Ref]map[string][]Record) bool {
	if rec.Kind() != t.Kind {
		return false
	}
	if refineWhere(NewRecordSet([]Record{rec}, nil), t.Where).Empty() {
		return false
	}
	if len(t.RequireRelated) == 0 {
		return true
	}
	for _, kind := range t.RequireRelated {
		if len(required[rec.Ref()][kind]) > 0 {
			return true
		}
	}
	return false
}

func (s SourceConfig) activityNav(title string, subject Record, route Route, reader GraphReader) (Nav, error) {
	cfg := *s.Activity
	scope := subject.Ref()
	route.Ref = &scope
	projection := &activityProjection{config: cfg, scope: scope, view: s.ActivityView, types: map[Ref]ActivityType{}}
	// The project scope includes every linked pane, independent of the selected
	// target-pane subset. Pane activity stays local to that pane.
	records, _, _, _ := s.buildRelatedScope(subject, reader, nil)
	if !isRootScopeSubject(subject) {
		records = []Record{subject}
	}
	parentBatch, err := ReadRelatedBatch(reader, activityRefs(records), []string{cfg.Parent.Kind})
	if err != nil {
		return Nav{}, err
	}
	recent := s.ActivityView == "recent"
	hideRead := recent && activityHideRead(reader, cfg.HideReadSetting)
	parentSort := cfg.SortBy
	if recent {
		parentSort = "createdAt"
	}
	parents := activityRelated(records, cfg.Parent.Kind, parentBatch, reader).SortBy(parentSort, recent)
	hops, requiredHops := []string{}, []string{}
	for _, typ := range cfg.Types {
		hops = append(hops, typ.Kind)
		requiredHops = append(requiredHops, typ.RequireRelated...)
	}
	from := activityRefs(parents.Items())
	if s.ActivityView == "home" || cfg.IncludeUngrouped {
		from = append(from, activityRefs(records)...)
	}
	artifacts, err := ReadRelatedBatch(reader, from, hops)
	if err != nil {
		return Nav{}, err
	}
	// Only classifications with a relationship predicate need this second walk.
	requiredRefs := map[Ref]bool{}
	for _, linked := range artifacts {
		for _, typ := range cfg.Types {
			if len(typ.RequireRelated) > 0 {
				for _, rec := range linked[typ.Kind] {
					requiredRefs[rec.Ref()] = true
				}
			}
		}
	}
	from = nil
	for ref := range requiredRefs {
		from = append(from, ref)
	}
	required, err := ReadRelatedBatch(reader, from, requiredHops)
	if err != nil {
		return Nav{}, err
	}
	selected := activitySelection(reader, cfg.TypesSetting, scope, cfg.DefaultTypes)
	if override := Args(route.Params).Strings("activityTypes"); override != nil {
		selected = override
	}
	projection.selected = slices.Clone(selected)
	counts := map[string]int{}
	seen := map[Ref]bool{}
	var groups []Group
	var all, parentRows []Record
	unread := 0
	for _, parent := range parents.Items() {
		var children []Record
		groupSeen := seen
		if recent {
			groupSeen = make(map[Ref]bool)
		}
		for _, typ := range cfg.Types {
			for _, rec := range activityRelated([]Record{parent}, typ.Kind, artifacts, reader).Items() {
				if (recent && rec.Ref() == scope) || groupSeen[rec.Ref()] || !typ.matches(rec, required) {
					continue
				}
				if hideRead && !RecordIsUnread(rec) {
					continue
				}
				groupSeen[rec.Ref()] = true
				seen[rec.Ref()] = true
				projection.types[rec.Ref()] = typ
				children = append(children, rec)
				counts[typ.ID]++
				if cfg.Unread.matches(rec.Field(cfg.Unread.Field)) {
					unread++
				}
			}
		}
		children = NewRecordSet(children, reader).SortBy(cfg.SortBy, recent).Items()
		if len(children) == 0 {
			// A focusable parent is an item itself, so it stays while unread.
			shown := !hideRead || cfg.FocusableTurnHeaders && RecordIsUnread(parent)
			if !recent || !cfg.ShowTurnHeaders || !shown {
				continue
			}
		}
		counts[cfg.Parent.ID]++
		parentRows = append(parentRows, parent)
		projection.types[parent.Ref()] = cfg.Parent
		all = append(all, children...)
		rows := children
		if recent && cfg.ShowTurnHeaders && cfg.FocusableTurnHeaders {
			rows = append([]Record{parent}, children...)
		}
		group := NewGroup(parent.Ref().String(), NewRecordSet(rows, reader))
		if recent && cfg.ShowTurnHeaders {
			group.header = parent
		}
		groups = append(groups, group)
	}
	if cfg.Summary != "" {
		projection.summary = fmt.Sprintf(cfg.Summary, len(groups), unread)
	}
	for _, typ := range append([]ActivityType{cfg.Parent}, cfg.Types...) {
		if counts[typ.ID] > 0 {
			projection.badges = append(projection.badges, ActivityBadge{id: typ.ID, label: typ.Label, tone: typ.Tone, count: counts[typ.ID], selected: slices.Contains(selected, typ.ID)})
		}
	}
	var nav Nav
	switch s.ActivityView {
	case "recent":
		var loose []Record
		if cfg.IncludeUngrouped {
			for _, typ := range cfg.Types {
				for _, rec := range activityRelated(records, typ.Kind, artifacts, reader).Items() {
					if rec.Ref() == scope || seen[rec.Ref()] || !typ.matches(rec, required) {
						continue
					}
					if hideRead && !RecordIsUnread(rec) {
						continue
					}
					seen[rec.Ref()] = true
					projection.types[rec.Ref()] = typ
					loose = append(loose, rec)
				}
			}
		}
		groups, loose = cfg.newestHighLevel(parentRows, groups, loose, cfg.highLevelLimit(reader))
		if len(loose) > 0 {
			groups = append(groups, NewGroup(cfg.UngroupedLabel, NewRecordSet(loose, reader).SortBy(cfg.SortBy, true)))
		}
		nav = NewGroupedNav(title, groups...)
	case "nav":
		nav = NewGroupedNav(title, groups...)
		links := activitySelection(reader, cfg.LinksSetting, scope, cfg.DefaultLinks)
		var leading []GroupItemConfig
		for _, item := range cfg.Leading {
			if item.SelectionKey == "" || slices.Contains(links, item.SelectionKey) {
				leading = append(leading, item)
			}
		}
		nav.leading = NewRecordSet((GroupConfig{Items: leading}).routeItems(route), reader)
		nav.items = NewRecordSet(append(nav.leading.Items(), all...), reader)
	case "home":
		// Include saved records directly attached to a scope, as well as artifacts
		// reachable through parents. A record appears once even with several flags.
		for _, typ := range cfg.Types {
			for _, rec := range activityRelated(records, typ.Kind, artifacts, reader).Items() {
				if !seen[rec.Ref()] && typ.matches(rec, required) {
					seen[rec.Ref()] = true
					all = append(all, rec)
					projection.types[rec.Ref()] = typ
				}
			}
		}
		var retained []Record
		for _, rec := range all {
			for _, rule := range cfg.Retain {
				if rule.matches(rec.Field(rule.Field)) {
					retained = append(retained, rec)
					break
				}
			}
		}
		nav = NewNav(title, NewRecordSet(retained, reader).SortBy(cfg.SortBy, false))
	default:
		var feed []Record
		projection.children = make(map[Ref]RecordSet)
		parentsSelected := slices.Contains(selected, cfg.Parent.ID)
		typed := slices.ContainsFunc(selected, func(id string) bool { return id != cfg.Parent.ID })
		if parentsSelected {
			for i, parent := range parentRows {
				var children []Record
				for _, rec := range groups[i].Items.Items() {
					if !typed || slices.Contains(selected, projection.types[rec.Ref()].ID) {
						children = append(children, rec)
					}
				}
				if len(children) > 0 {
					feed = append(feed, parent)
					projection.children[parent.Ref()] = NewRecordSet(children, reader)
				}
			}
		} else {
			for _, rec := range all {
				if slices.Contains(selected, projection.types[rec.Ref()].ID) {
					feed = append(feed, rec)
				}
			}
		}
		nav = NewNav(title, NewRecordSet(feed, reader).SortBy(cfg.SortBy, false))
		nav.relationCounts = make(map[Ref][]ChoiceOption)
		for i, parent := range parentRows {
			totals := map[string]int{}
			for _, rec := range groups[i].Items.Items() {
				totals[projection.types[rec.Ref()].ID]++
			}
			for _, typ := range cfg.Types {
				if totals[typ.ID] > 0 {
					nav.relationCounts[parent.Ref()] = append(nav.relationCounts[parent.Ref()], ChoiceOption{Label: typ.Label, Tone: typ.Tone, Count: totals[typ.ID]})
				}
			}
		}
	}
	nav.activity = projection
	nav = nav.rebuild()
	if s.ActivityView == "nav" && len(groups) == 0 {
		nav.visible = nav.leading
		nav = nav.normalizeWindow()
	}
	return nav, nil
}

func (n Nav) ActivitySummary() (string, bool) {
	if n.activity == nil {
		return "", false
	}
	return n.activity.summary, true
}

// ActivityTurnHeaders reports whether the grouped feed displays its turn headings.
func (n Nav) ActivityTurnHeaders() bool {
	return n.activity != nil && n.activity.view == "recent" && n.activity.config.ShowTurnHeaders
}

// ActivityFocusableHeaders reports whether those headings are selectable rows.
func (n Nav) ActivityFocusableHeaders() bool {
	return n.ActivityTurnHeaders() && n.activity.config.FocusableTurnHeaders
}

func (n Nav) ActivityBadges() []ActivityBadge {
	if n.activity == nil || n.activity.view != "feed" {
		return nil
	}
	return slices.Clone(n.activity.badges)
}
func (n Nav) ActivityGutter(rec Record) []ChoiceOption {
	if n.activity == nil {
		return nil
	}
	var out []ChoiceOption
	for _, status := range n.activity.config.Gutter {
		glyph := " "
		if status.Predicate.matches(rec.Field(status.Predicate.Field)) {
			glyph = status.Glyph
		}
		out = append(out, ChoiceOption{Label: glyph, Tone: status.Tone})
	}
	typ := n.activity.types[rec.Ref()]
	out = append(out, ChoiceOption{Label: typ.Glyph, Tone: typ.Tone})
	return out
}

// ActivityChildren returns the selected artifact values of a parent card.
func (n Nav) ActivityChildren(ref Ref) RecordSet {
	if n.activity == nil {
		return RecordSet{}
	}
	return n.activity.children[ref]
}

// BatchGraphReader optionally resolves several one-hop walks together. Each hop
// keeps Related's ordering and meaning, including relation and property names.
type BatchGraphReader interface {
	RelatedBatch([]Ref, []string) (map[Ref]map[string][]Record, error)
}

// ReadRelatedBatch uses a reader's batch capability, or its ordinary graph API.
func ReadRelatedBatch(reader GraphReader, from []Ref, hops []string) (map[Ref]map[string][]Record, error) {
	if len(from) == 0 || len(hops) == 0 {
		return map[Ref]map[string][]Record{}, nil
	}
	if batch, ok := reader.(BatchGraphReader); ok {
		return batch.RelatedBatch(from, hops)
	}
	out := make(map[Ref]map[string][]Record, len(from))
	for _, ref := range from {
		if _, exists := out[ref]; exists {
			continue
		}
		out[ref] = map[string][]Record{}
		for _, hop := range hops {
			if _, exists := out[ref][hop]; exists {
				continue
			}
			rows, err := reader.Related(ref, hop)
			if err != nil {
				return nil, err
			}
			out[ref][hop] = rows
		}
	}
	return out, nil
}

// related takes ancestry from the source record just as RecordSet.Related does.
func activityRelated(from []Record, hop string, batch map[Ref]map[string][]Record, reader GraphReader) RecordSet {
	seen := map[Ref]bool{}
	var out []Record
	for _, parent := range from {
		for _, rec := range batch[parent.Ref()][hop] {
			if !seen[rec.Ref()] {
				seen[rec.Ref()] = true
				out = append(out, rec.InheritAncestry(parent).WithAncestry(parent.Kind(), parent.Ref()))
			}
		}
	}
	return NewRecordSet(out, reader)
}

func activityRefs(records []Record) []Ref {
	refs := make([]Ref, len(records))
	for i, rec := range records {
		refs[i] = rec.Ref()
	}
	return refs
}
