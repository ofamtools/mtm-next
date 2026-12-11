package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sources of the Live Panes page: its project-grouped rail and the app-wide
// collections its lower entries open.
const (
	SourcePanes          = "panes"            // live panes grouped by project, their extras, and app-wide entries
	SourcePaneCollection = "panes.collection" // one app-wide collection in rank order
)

// PaneLiveness is implemented by a GraphReader that also knows which panes a
// terminal host still runs. known is false when the host has no answer for
// the pane, and the pane's own record then decides.
type PaneLiveness interface {
	PaneLive(paneID string) (live, known bool)
}

// RankSignal is one property comparison that marks a record unread or pinned.
// Kinds limits the signal to those nouns; "before" compares the field's time
// with the time in the field Value names.
type RankSignal struct {
	Kinds []string `json:"kinds,omitempty"`
	Field string   `json:"field"`
	Op    string   `json:"op"`
	Value string   `json:"value,omitempty"`
}

func (s RankSignal) matches(rec Record) bool {
	if len(s.Kinds) > 0 && !slices.Contains(s.Kinds, rec.Kind()) {
		return false
	}
	if s.Op == "before" {
		at, hasAt := recordTime(rec, s.Field)
		than, hasThan := recordTime(rec, s.Value)
		return hasAt && hasThan && at.Before(than)
	}
	return PropertyPredicate{Field: s.Field, Op: s.Op, Value: s.Value}.matches(rec.Field(s.Field))
}

// RankConfig is the order every list of the Live Panes page uses: unread
// records newest first, then pinned records newest first, then the rest
// newest first. Recent names the timestamp properties, first present wins.
type RankConfig struct {
	Unread []RankSignal `json:"unread,omitempty"`
	Pinned []RankSignal `json:"pinned,omitempty"`
	Recent []string     `json:"recent,omitempty"`
}

// IsUnread reports whether any unread signal holds for rec.
func (c RankConfig) IsUnread(rec Record) bool { return anyRankSignal(c.Unread, rec) }

// IsPinned reports whether any pinned signal holds for rec.
func (c RankConfig) IsPinned(rec Record) bool { return anyRankSignal(c.Pinned, rec) }

func anyRankSignal(signals []RankSignal, rec Record) bool {
	return slices.ContainsFunc(signals, func(s RankSignal) bool { return s.matches(rec) })
}

func (c RankConfig) tier(rec Record) int {
	switch {
	case c.IsUnread(rec):
		return 0
	case c.IsPinned(rec):
		return 1
	}
	return 2
}

func (c RankConfig) recentFields() []string {
	if len(c.Recent) > 0 {
		return c.Recent
	}
	return []string{"updatedAt", "createdAt"}
}

// Compare orders a before b when it returns a negative number.
func (c RankConfig) Compare(a, b Record) int {
	if diff := c.tier(a) - c.tier(b); diff != 0 {
		return diff
	}
	return compareRecent(a, b, c.recentFields())
}

// Rank returns records in rank order; equal records keep their given order.
func (c RankConfig) Rank(records []Record) []Record {
	out := slices.Clone(records)
	slices.SortStableFunc(out, c.Compare)
	return out
}

func compareRecent(a, b Record, fields []string) int {
	at, hasA := firstRecordTime(a, fields)
	bt, hasB := firstRecordTime(b, fields)
	switch {
	case hasA && hasB:
		return bt.Compare(at)
	case hasA:
		return -1
	case hasB:
		return 1
	}
	return 0
}

func firstRecordTime(rec Record, fields []string) (time.Time, bool) {
	for _, field := range fields {
		if at, ok := recordTime(rec, field); ok {
			return at, true
		}
	}
	return time.Time{}, false
}

func recordTime(rec Record, field string) (time.Time, bool) {
	switch value := rec.Field(field).Value.(type) {
	case time.Time:
		return value, !value.IsZero()
	case string:
		at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
		return at, err == nil
	}
	return time.Time{}, false
}

// PaneExtraConfig names one kind of record a pane row can show beneath it.
// Children lists the panes whose parent is the pane; Fields adds the records
// the pane's own reference properties name.
type PaneExtraConfig struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	Children bool     `json:"children,omitempty"`
	Glyph    string   `json:"glyph,omitempty"`
	Tone     string   `json:"tone,omitempty"`
}

// PaneGutterConfig draws one rank signal ("unread" or "pinned") beside a row.
type PaneGutterConfig struct {
	Signal string `json:"signal"`
	Glyph  string `json:"glyph"`
	Tone   string `json:"tone,omitempty"`
}

// PaneGlobalConfig is the group of app-wide entries below the project groups.
type PaneGlobalConfig struct {
	Label string            `json:"label"`
	Tone  string            `json:"tone,omitempty"`
	Items []GroupItemConfig `json:"items"`
}

// PanesNavConfig describes the Live Panes rail as data: which panes are live,
// which are children, how panes find their project, what a pane's extras are,
// the app-wide entries, and the one rank order all of them share.
type PanesNavConfig struct {
	Kind               string              `json:"kind,omitempty"`
	LiveWhen           []PropertyPredicate `json:"liveWhen,omitempty"`
	ShowDefunctSetting string              `json:"showDefunctSetting,omitempty"`
	ChildFields        []string            `json:"childFields,omitempty"`
	ChildWhen          []PropertyPredicate `json:"childWhen,omitempty"`
	ProjectKind        string              `json:"projectKind,omitempty"`
	ProjectFields      []string            `json:"projectFields,omitempty"`
	ProjectVia         []string            `json:"projectVia,omitempty"`
	ProjectRootKinds   []string            `json:"projectRootKinds,omitempty"`
	ProjectRootEmpty   string              `json:"projectRootEmpty,omitempty"`
	ProjectTone        string              `json:"projectTone,omitempty"`
	UngroupedLabel     string              `json:"ungroupedLabel,omitempty"`
	PaneView           string              `json:"paneView,omitempty"`
	PaneViewSetting    string              `json:"paneViewSetting,omitempty"`
	ShowExtrasSetting  string              `json:"showExtrasSetting,omitempty"`
	Extras             []PaneExtraConfig   `json:"extras,omitempty"`
	Global             PaneGlobalConfig    `json:"global,omitzero"`
	Rank               RankConfig          `json:"rank,omitzero"`
	Gutter             []PaneGutterConfig  `json:"gutter,omitempty"`
}

func (c PanesNavConfig) paneKind() string {
	if c.Kind != "" {
		return c.Kind
	}
	return "pane"
}

func (c PanesNavConfig) projectKind() string {
	if c.ProjectKind != "" {
		return c.ProjectKind
	}
	return "project"
}

func settingBool(settings SettingsReader, key string) bool {
	return key != "" && settings != nil && settings.Bool(key, false)
}

// PaneExitSnapshot is the observed exit state shared by page loads and the live rail.
type PaneExitSnapshot struct {
	DiedAt map[string]time.Time
	At     time.Time
	rev    int64
}

// PaneLifecycle stores confirmed exits for background page loaders.
type PaneLifecycle struct {
	mu       sync.RWMutex
	snapshot PaneExitSnapshot
}

// PaneExits returns a snapshot whose map is immutable.
func (l *PaneLifecycle) PaneExits() PaneExitSnapshot {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.snapshot
}

func (l *PaneLifecycle) PaneExited(id string) bool {
	_, exited := l.PaneExits().DiedAt[id]
	return exited
}

func (l *PaneLifecycle) Revision() int64 {
	return l.PaneExits().rev
}

// Observe advances the graph revision on transitions and at grace expiry.
func (l *PaneLifecycle) Observe(event PaneLivenessEvent, grace time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	before := l.snapshot
	now := event.At
	if now.Before(before.At) {
		return
	}
	l.snapshot.At = now
	changed := false
	for id, running := range event.Running {
		_, exited := before.DiedAt[id]
		if running != exited {
			continue
		}
		if !changed {
			l.snapshot.DiedAt = maps.Clone(before.DiedAt)
			if l.snapshot.DiedAt == nil {
				l.snapshot.DiedAt = make(map[string]time.Time)
			}
		}
		if running {
			delete(l.snapshot.DiedAt, id)
		} else {
			l.snapshot.DiedAt[id] = now
		}
		changed = true
	}
	expiry := before.nextExpiry(grace)
	if changed || !expiry.IsZero() && !now.Before(expiry) {
		l.snapshot.rev++
	}
}

func (l *PaneLifecycle) NextExpiry(grace time.Duration) time.Time {
	return l.PaneExits().nextExpiry(grace)
}

func (s PaneExitSnapshot) nextExpiry(grace time.Duration) time.Time {
	var next time.Time
	for _, diedAt := range s.DiedAt {
		expiry := diedAt.Add(grace)
		if s.At.Before(expiry) && (next.IsZero() || expiry.Before(next)) {
			next = expiry
		}
	}
	return next
}

func paneExits(reader GraphReader) PaneExitSnapshot {
	if lifecycle, ok := reader.(interface{ PaneExits() PaneExitSnapshot }); ok {
		return lifecycle.PaneExits()
	}
	return PaneExitSnapshot{}
}

// RecheckPaneSnapshot keeps a page refreshable if liveness changed while
// its rail was loading in the background.
func (p Page) RecheckPaneSnapshot() Page {
	exitRev := paneExits(p.Reader()).rev
	for _, r := range p.regions {
		if rail := r.Nav().panes; rail != nil && rail.exits.rev != exitRev {
			p.revision = 0
			break
		}
	}
	return p
}

// PaneDeadGrace is the configured time an exited pane stays in the rail.
func PaneDeadGrace(settings SettingsReader) time.Duration {
	seconds := 10
	if settings != nil {
		seconds = settings.Int("panes.deadGraceSeconds", seconds)
	}
	return time.Duration(max(0, seconds)) * time.Second
}

// IsLive reports whether pane still runs: its record must satisfy a liveWhen
// predicate, and a reader that knows the terminal host's panes must not
// report it gone.
func (c PanesNavConfig) IsLive(pane Record, reader GraphReader) bool {
	if !c.recordIsLive(pane) {
		return false
	}
	if host, ok := reader.(PaneLiveness); ok {
		if live, known := host.PaneLive(pane.Ref().ID); known && !live {
			return false
		}
	}
	return true
}

func (c PanesNavConfig) recordIsLive(pane Record) bool {
	return slices.ContainsFunc(c.LiveWhen, func(p PropertyPredicate) bool {
		return p.matches(pane.Field(p.Field))
	})
}

// ParentPane returns the pane a child pane belongs to. A pane that satisfies
// childWhen without naming a parent is a child with a zero parent.
func (c PanesNavConfig) ParentPane(pane Record) (Ref, bool) {
	for _, field := range c.ChildFields {
		if ref, ok := pane.Field(field).AsRef(); ok && ref.Kind == c.paneKind() && !ref.IsZero() {
			return ref, true
		}
	}
	child := slices.ContainsFunc(c.ChildWhen, func(p PropertyPredicate) bool {
		return p.matches(pane.Field(p.Field))
	})
	return Ref{}, child
}

// shownPanes reads every pane the page may show, split into top-level panes
// and the children of each parent, both in rank order.
func (c PanesNavConfig) shownPanes(reader GraphReader, settings SettingsReader, exits PaneExitSnapshot) (top []Record, children map[Ref][]Record, orphans []Record, fields []Field, err error) {
	showDefunct := settingBool(settings, c.ShowDefunctSetting)
	set, err := reader.Query(QuerySpec{Kind: c.paneKind(), IncludeArchived: showDefunct})
	if err != nil {
		return nil, nil, nil, nil, err
	}
	children = map[Ref][]Record{}
	for _, pane := range c.Rank.Rank(set.Items()) {
		if !showDefunct && !c.showPane(pane, reader, settings, exits) {
			continue
		}
		parent, child := c.ParentPane(pane)
		switch {
		case !child:
			top = append(top, pane)
		case parent.IsZero():
			orphans = append(orphans, pane)
		default:
			children[parent] = append(children[parent], pane)
		}
	}
	return top, children, orphans, set.AllFields(), nil
}

func (c PanesNavConfig) showPane(pane Record, reader GraphReader, settings SettingsReader, exits PaneExitSnapshot) bool {
	if diedAt, exited := exits.DiedAt[pane.Ref().ID]; exited {
		return exits.At.Before(diedAt.Add(PaneDeadGrace(settings)))
	}
	return c.IsLive(pane, reader)
}

// panesProject is one project group of the rail.
type panesProject struct {
	label   string
	project Record
	panes   []Record
}

// panesRow is how one rail row is drawn: its depth beneath a pane, the glyph
// of the extra it is, or that it is an app-wide entry.
type panesRow struct {
	depth  int
	glyph  string
	tone   string
	global bool
}

// panesExtra is one record beneath a pane and how its row is drawn.
type panesExtra struct {
	record Record
	row    panesRow
}

// panesNavState is the Live Panes projection a Nav carries between rebuilds.
type panesNavState struct {
	config          PanesNavConfig
	reader          GraphReader
	projects        []panesProject
	children        map[Ref][]Record
	global          []Record
	extras          map[Ref][]panesExtra
	rows            map[Ref]panesRow
	expanded        map[Ref]bool
	extrasByDefault bool
	allExtras       *bool
	paneView        string
	exits           PaneExitSnapshot
}

// PanesNav builds the Live Panes rail: one group of live top-level panes per
// project in rank order, then the app-wide entries. With no live pane it
// holds only the app-wide entries; it never shows a defunct pane in place of
// a live one.
func (c PanesNavConfig) PanesNav(title string, route Route, reader GraphReader, settings SettingsReader) (Nav, error) {
	if reader == nil {
		return Nav{}, fmt.Errorf("panes source needs a graph reader")
	}
	exits := paneExits(reader)
	top, children, _, _, err := c.shownPanes(reader, settings, exits)
	if err != nil {
		return Nav{}, err
	}
	view := c.resolvedPaneView(settings)
	state := &panesNavState{
		config: c, reader: reader, children: children, paneView: view,
		extras:          map[Ref][]panesExtra{},
		extrasByDefault: settingBool(settings, c.ShowExtrasSetting),
		global:          (GroupConfig{Label: c.Global.Label, Items: c.Global.Items}).routeItems(route),
		exits:           exits,
	}
	state.projects = c.projectGroups(top, view, reader)
	nav := Nav{title: title, panes: state, sections: true, window: Window{Height: 20}}
	return nav.projectPanes(), nil
}

func (c PanesNavConfig) resolvedPaneView(settings SettingsReader) string {
	if c.PaneViewSetting != "" && settings != nil {
		return settings.String(c.PaneViewSetting, c.PaneView)
	}
	return c.PaneView
}

// PaneView is the configured view of a region's pane rows, including while
// its initial collection is loading.
func (r Region) PaneView(settings SettingsReader) string {
	if r.nav.panes != nil {
		return r.nav.panes.paneView
	}
	if r.source.Panes != nil {
		return r.source.Panes.resolvedPaneView(settings)
	}
	return ""
}

// projectGroups files each pane under its project and ranks the groups by
// their project record; panes with no project form the last group.
func (c PanesNavConfig) projectGroups(panes []Record, view string, reader GraphReader) []panesProject {
	index := map[Ref]int{}
	loaded := map[Ref]Record{}
	var groups []panesProject
	var loose []Record
	for _, pane := range panes {
		if view != "" {
			pane = pane.WithDefaultRoute(pane.Route(view))
		}
		project, ok := c.projectOf(pane, reader, loaded)
		if !ok {
			loose = append(loose, pane)
			continue
		}
		at, seen := index[project.Ref()]
		if !seen {
			at = len(groups)
			index[project.Ref()] = at
			groups = append(groups, panesProject{label: project.Title(), project: project})
		}
		groups[at].panes = append(groups[at].panes, pane)
	}
	slices.SortStableFunc(groups, func(a, b panesProject) int {
		if diff := c.Rank.Compare(a.project, b.project); diff != 0 {
			return diff
		}
		return c.Rank.Compare(a.panes[0], b.panes[0])
	})
	if len(loose) > 0 {
		groups = append(groups, panesProject{label: c.UngroupedLabel, panes: loose})
	}
	return uniqueProjectLabels(groups)
}

// uniqueProjectLabels keeps group labels distinct, since a Nav addresses its
// groups by label.
func uniqueProjectLabels(groups []panesProject) []panesProject {
	used := map[string]int{}
	for i, group := range groups {
		used[group.label]++
		if count := used[group.label]; count > 1 {
			groups[i].label = fmt.Sprintf("%s (%d)", group.label, count)
		}
	}
	return groups
}

func (c PanesNavConfig) projectOf(pane Record, reader GraphReader, loaded map[Ref]Record) (Record, bool) {
	load := func(ref Ref) (Record, bool) {
		if rec, ok := loaded[ref]; ok {
			return rec, !rec.Ref().IsZero()
		}
		rec, err := reader.Load(ref)
		if err != nil {
			rec = Record{}
		}
		loaded[ref] = rec
		return rec, err == nil
	}
	projectIn := func(rec Record) (Record, bool) {
		for _, field := range c.ProjectFields {
			if ref, ok := rec.Field(field).AsRef(); ok && ref.Kind == c.projectKind() {
				if project, found := load(ref); found {
					return project, true
				}
			}
		}
		return Record{}, false
	}
	// Walk upward from the pane through the via fields. A record that names a
	// project ends the walk; so does a root record, which is its own project.
	seen := map[Ref]bool{pane.Ref(): true}
	var walk func(rec Record, start bool) (Record, bool)
	walk = func(rec Record, start bool) (Record, bool) {
		if project, ok := projectIn(rec); ok {
			return project, true
		}
		if !start && c.isProjectRoot(rec) {
			return rec, true
		}
		for _, field := range c.ProjectVia {
			ref, ok := rec.Field(field).AsRef()
			if !ok || ref.IsZero() || seen[ref] {
				continue
			}
			seen[ref] = true
			if via, found := load(ref); found {
				if project, ok := walk(via, false); ok {
					return project, true
				}
			}
		}
		return Record{}, false
	}
	return walk(pane, true)
}

// isProjectRoot reports whether rec stands as a project itself: one of the
// root kinds with its root field empty, as a task with no parent.
func (c PanesNavConfig) isProjectRoot(rec Record) bool {
	if !slices.Contains(c.ProjectRootKinds, rec.Kind()) {
		return false
	}
	if c.ProjectRootEmpty == "" {
		return true
	}
	ref, ok := rec.Field(c.ProjectRootEmpty).AsRef()
	return !ok || ref.IsZero()
}

// extrasOf reads pane's extras, grouped by kind in configured order and
// ranked within each kind. A top-level pane is never another pane's extra.
func (s *panesNavState) extrasOf(pane Record, top map[Ref]bool) []panesExtra {
	if rows, ok := s.extras[pane.Ref()]; ok {
		return rows
	}
	var out []panesExtra
	seen := map[Ref]bool{pane.Ref(): true}
	for _, extra := range s.config.Extras {
		var found []Record
		if extra.Children {
			found = append(found, s.children[pane.Ref()]...)
		}
		if extra.Kind != "" {
			if related, err := s.reader.Related(pane.Ref(), extra.Kind); err == nil {
				found = append(found, related...)
			}
		}
		for _, field := range extra.Fields {
			if ref, ok := pane.Field(field).AsRef(); ok && (extra.Kind == "" || ref.Kind == extra.Kind) {
				if rec, err := s.reader.Load(ref); err == nil {
					found = append(found, rec)
				}
			}
		}
		for _, rec := range s.config.Rank.Rank(found) {
			if seen[rec.Ref()] || top[rec.Ref()] {
				continue
			}
			seen[rec.Ref()] = true
			if rec.Kind() == s.config.paneKind() && s.paneView != "" {
				rec = rec.WithDefaultRoute(rec.Route(s.paneView))
			}
			out = append(out, panesExtra{record: rec, row: panesRow{depth: 1, glyph: extra.Glyph, tone: extra.Tone}})
		}
	}
	s.extras[pane.Ref()] = out
	return out
}

func (s *panesNavState) showsExtras(pane Ref) bool {
	if shown, ok := s.expanded[pane]; ok {
		return shown
	}
	if s.allExtras != nil {
		return *s.allExtras
	}
	return s.extrasByDefault
}

func (s *panesNavState) topPanes() []Record {
	var out []Record
	for _, project := range s.projects {
		out = append(out, project.panes...)
	}
	return out
}

// clone copies the state a toggle or a refresh changes.
func (s *panesNavState) clone() *panesNavState {
	next := *s
	next.expanded = make(map[Ref]bool, len(s.expanded))
	for ref, shown := range s.expanded {
		next.expanded[ref] = shown
	}
	next.extras = make(map[Ref][]panesExtra, len(s.extras))
	for ref, rows := range s.extras {
		next.extras[ref] = rows
	}
	return &next
}

// projectPanes rebuilds the Nav's groups from its panes state.
func (n Nav) projectPanes() Nav {
	state := n.panes
	if state == nil {
		return n
	}
	state.rows = map[Ref]panesRow{}
	top := map[Ref]bool{}
	for _, pane := range state.topPanes() {
		top[pane.Ref()] = true
		state.rows[pane.Ref()] = panesRow{}
	}
	groups := make([]Group, 0, len(state.projects)+1)
	for _, project := range state.projects {
		var rows []Record
		for _, pane := range project.panes {
			rows = append(rows, pane)
			if !state.showsExtras(pane.Ref()) {
				continue
			}
			for _, extra := range state.extrasOf(pane, top) {
				rows = append(rows, extra.record)
				state.rows[extra.record.Ref()] = extra.row
			}
		}
		group := NewGroup(project.label, NewRecordSet(rows, state.reader))
		group.tone = state.config.ProjectTone
		groups = append(groups, group)
	}
	for _, entry := range state.global {
		state.rows[entry.Ref()] = panesRow{global: true}
	}
	if len(state.global) > 0 {
		group := NewGroup(state.config.Global.Label, NewRecordSet(state.global, nil))
		group.tone = state.config.Global.Tone
		groups = append(groups, group)
	}
	n.groups, n.groupSources = groups, slices.Clone(groups)
	n.items = flattenGroups(groups)
	return n.rebuild()
}

// adoptPanes carries the extras the owner opened onto a freshly read rail.
// A changed default (the setting) starts again from that default.
func (n Nav) adoptPanes(fresh Nav) Nav {
	if n.panes == nil || fresh.panes == nil || n.panes.extrasByDefault != fresh.panes.extrasByDefault {
		return fresh
	}
	state := fresh.panes.clone()
	state.allExtras = n.panes.allExtras
	for ref, shown := range n.panes.expanded {
		state.expanded[ref] = shown
	}
	fresh.panes = state
	return fresh.projectPanes()
}

// refreshPanesRecord replaces one saved record in the panes state in place.
func (n Nav) refreshPanesRecord(prior Ref, fresh Record) Nav {
	if n.panes == nil {
		return n
	}
	state := n.panes.clone()
	state.projects = slices.Clone(state.projects)
	for i, project := range state.projects {
		panes := slices.Clone(project.panes)
		for at, pane := range panes {
			if pane.Ref() == prior {
				panes[at] = fresh.WithDefaultRoute(pane.DefaultRoute())
			}
		}
		state.projects[i].panes = panes
	}
	for ref, rows := range state.extras {
		rows = slices.Clone(rows)
		for at, extra := range rows {
			if extra.record.Ref() == prior {
				rows[at].record = fresh.WithDefaultRoute(extra.record.DefaultRoute())
			}
		}
		state.extras[ref] = rows
	}
	n.panes = state
	return n
}

// paneAtCursor returns the top-level pane the selected row is, or belongs to.
func (n Nav) paneAtCursor() (Record, bool) {
	if n.panes == nil {
		return Record{}, false
	}
	top := map[Ref]Record{}
	for _, pane := range n.panes.topPanes() {
		top[pane.Ref()] = pane
	}
	rows := n.visible.Items()
	for i := min(n.window.Cursor, len(rows)-1); i >= 0; i-- {
		if row, drawn := n.panes.rows[rows[i].Ref()]; !drawn || row.global {
			return Record{}, false
		}
		if pane, ok := top[rows[i].Ref()]; ok {
			return pane, true
		}
	}
	return Record{}, false
}

// CanTogglePaneExtras reports whether the selected row is a pane or an extra.
func (n Nav) CanTogglePaneExtras() bool {
	_, ok := n.paneAtCursor()
	return ok
}

// HasPaneExtras reports whether this Nav is a Live Panes rail with panes.
func (n Nav) HasPaneExtras() bool { return n.panes != nil && len(n.panes.topPanes()) > 0 }

// PaneExtrasShown reports whether pane's extras are in the rail.
func (n Nav) PaneExtrasShown(pane Ref) bool { return n.panes != nil && n.panes.showsExtras(pane) }

// TogglePaneExtras shows or removes the extras of the pane at the cursor only.
func (n Nav) TogglePaneExtras() Nav {
	pane, ok := n.paneAtCursor()
	if !ok {
		return n
	}
	state := n.panes.clone()
	state.expanded[pane.Ref()] = !n.panes.showsExtras(pane.Ref())
	n.panes = state
	return n.projectPanes().restoreSelection(pane.Ref())
}

// ToggleAllPaneExtras shows every pane's extras when any pane has none
// showing, and removes them all when every pane shows them.
func (n Nav) ToggleAllPaneExtras() Nav {
	if !n.HasPaneExtras() {
		return n
	}
	selected, _ := n.Selected()
	if pane, ok := n.paneAtCursor(); ok {
		selected = pane
	}
	state := n.panes.clone()
	show := slices.ContainsFunc(state.topPanes(), func(pane Record) bool { return !state.showsExtras(pane.Ref()) })
	state.allExtras, state.expanded = &show, map[Ref]bool{}
	n.panes = state
	return n.projectPanes().restoreSelection(selected.Ref())
}

// RowGutter returns the glyphs drawn before a row of a Live Panes rail: its
// indent, its unread and pinned marks, and the glyph of the extra it is.
func (n Nav) RowGutter(rec Record) []ChoiceOption {
	if n.panes == nil {
		return nil
	}
	row, ok := n.panes.rows[rec.Ref()]
	if !ok {
		return nil
	}
	var out []ChoiceOption
	for range row.depth {
		out = append(out, ChoiceOption{Label: " "})
	}
	if _, exited := n.panes.exits.DiedAt[rec.Ref().ID]; rec.Kind() == n.panes.config.paneKind() && exited {
		return append(out, ChoiceOption{Label: "exited", Tone: "muted"})
	}
	rank := n.panes.config.Rank
	for _, mark := range n.panes.config.Gutter {
		glyph := " "
		if row.global {
			out = append(out, ChoiceOption{Label: glyph})
			continue
		}
		if (mark.Signal == "unread" && rank.IsUnread(rec)) || (mark.Signal == "pinned" && rank.IsPinned(rec)) {
			glyph = mark.Glyph
		}
		out = append(out, ChoiceOption{Label: glyph, Tone: mark.Tone})
	}
	if row.glyph != "" {
		out = append(out, ChoiceOption{Label: row.glyph, Tone: row.tone})
	}
	return out
}

func (n Nav) livePaneIDs(ids map[string]bool) {
	if n.panes == nil {
		return
	}
	for _, pane := range n.Items().items {
		id := pane.Ref().ID
		if _, exited := n.panes.exits.DiedAt[id]; pane.Kind() == n.panes.config.paneKind() &&
			!exited && n.panes.config.recordIsLive(pane) {
			ids[id] = true
		}
	}
}

func (r Region) panesCapabilities() []Capability {
	if !r.nav.HasPaneExtras() {
		return nil
	}
	caps := []Capability{r.navCapability("panes.toggleAllExtras", "toggle all extras", Nav.ToggleAllPaneExtras)}
	if r.nav.CanTogglePaneExtras() {
		caps = append(caps, r.navCapability("panes.toggleExtras", "toggle extras", Nav.TogglePaneExtras))
	}
	return caps
}

// CollectionNav lists one app-wide collection in rank order: the route's
// "kind", or every live child pane when its "children" param is set.
func (c PanesNavConfig) CollectionNav(title string, route Route, reader GraphReader, settings SettingsReader) (Nav, error) {
	if reader == nil {
		return Nav{}, fmt.Errorf("panes collection needs a graph reader")
	}
	params := Args(route.Params)
	if params.Bool("children", false) {
		_, children, orphans, fields, err := c.shownPanes(reader, settings, paneExits(reader))
		if err != nil {
			return Nav{}, err
		}
		rows := orphans
		for _, group := range children {
			rows = append(rows, group...)
		}
		return NewNav(title, NewRecordSet(c.Rank.Rank(rows), reader).WithFields(fields)), nil
	}
	kind := params.String("kind", "")
	if kind == "" {
		return Nav{}, fmt.Errorf("panes collection needs a kind")
	}
	set, err := reader.Query(QuerySpec{Kind: kind})
	if err != nil {
		return Nav{}, err
	}
	return NewNav(title, NewRecordSet(c.Rank.Rank(set.Items()), reader).WithFields(set.AllFields())), nil
}
