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

// RankSignal is one property comparison that marks a record unread or pinned.
// Kinds limits the signal to those nouns. All lists additional required
// comparisons. "before" compares the field's time with the field named Value.
type RankSignal struct {
	Kinds []string            `json:"kinds,omitempty"`
	Field string              `json:"field"`
	Op    string              `json:"op"`
	Value string              `json:"value,omitempty"`
	All   []PropertyPredicate `json:"all,omitempty"`
}

func (s RankSignal) matches(rec Record) bool {
	if len(s.Kinds) > 0 && !slices.Contains(s.Kinds, rec.Kind()) {
		return false
	}
	for _, predicate := range s.All {
		if !predicate.matches(rec.Field(predicate.Field)) {
			return false
		}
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
		return at, err == nil && !at.IsZero()
	}
	return time.Time{}, false
}

// PaneExtraConfig names one kind of record a pane row can show beneath it.
// Children lists the panes whose parent is the pane; Fields adds the records
// the pane's own reference properties name. View names the page a row of
// this kind opens; ViewOwner opens that page (the pane view when View is
// empty) for the pane the row belongs to instead of the row's own record.
type PaneExtraConfig struct {
	ID        string            `json:"id"`
	Label     string            `json:"label"`
	Kind      string            `json:"kind,omitempty"`
	Fields    []string          `json:"fields,omitempty"`
	Children  bool              `json:"children,omitempty"`
	Glyph     string            `json:"glyph,omitempty"`
	Tone      string            `json:"tone,omitempty"`
	View      string            `json:"view,omitempty"`
	ViewOwner bool              `json:"viewOwner,omitempty"`
	LiveTree  *TreeLivenessSpec `json:"liveTree,omitempty"`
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
	Switches                  PaneSwitchesConfig  `json:"switches,omitzero"`
	HiddenExtrasSetting       string              `json:"hiddenExtrasSetting,omitempty"`
	Focus                     PaneFocusConfig     `json:"focus,omitzero"`
	ScopeFields               []string            `json:"scopeFields,omitempty"`
	ScopeKinds                []string            `json:"scopeKinds,omitempty"`
	Kind                      string              `json:"kind,omitempty"`
	LiveWhen                  []PropertyPredicate `json:"liveWhen,omitempty"`
	ShowDefunctSetting        string              `json:"showDefunctSetting,omitempty"`
	ChildFields               []string            `json:"childFields,omitempty"`
	ChildWhen                 []PropertyPredicate `json:"childWhen,omitempty"`
	ProjectKind               string              `json:"projectKind,omitempty"`
	ProjectFields             []string            `json:"projectFields,omitempty"`
	ProjectVia                []string            `json:"projectVia,omitempty"`
	ProjectRootKinds          []string            `json:"projectRootKinds,omitempty"`
	ProjectRootEmpty          string              `json:"projectRootEmpty,omitempty"`
	ProjectTone               string              `json:"projectTone,omitempty"`
	UngroupedLabel            string              `json:"ungroupedLabel,omitempty"`
	ProjectView               string              `json:"projectView,omitempty"`
	ProjectViewSetting        string              `json:"projectViewSetting,omitempty"`
	SelectableProjectsSetting string              `json:"selectableProjectsSetting,omitempty"`
	HeadingRowsSetting        string              `json:"headingRowsSetting,omitempty"`
	PaneView                  string              `json:"paneView,omitempty"`
	PaneViewSetting           string              `json:"paneViewSetting,omitempty"`
	ShowExtrasSetting         string              `json:"showExtrasSetting,omitempty"`
	Extras                    []PaneExtraConfig   `json:"extras,omitempty"`
	Global                    PaneGlobalConfig    `json:"global,omitzero"`
	Rank                      RankConfig          `json:"rank,omitzero"`
	Gutter                    []PaneGutterConfig  `json:"gutter,omitempty"`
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
	seconds := 0
	if settings != nil {
		seconds = settings.Int("panes.deadGraceSeconds", seconds)
	}
	return time.Duration(max(0, seconds)) * time.Second
}

// IsLive conservatively keeps archive confirmation when a host cannot
// answer and the stored status still suggests a live process.
func (c PanesNavConfig) IsLive(pane Record, reader GraphReader) bool {
	if live, known := ObservePaneProcess(pane.Ref().ID, reader, func() Record { return pane }); known {
		return live
	}
	return c.recordIsLive(pane)
}

// paneLiveValue projects a nullable boolean. A reader without an observer
// uses its configured predicates. A failed observation stays unknown.
func (c PanesNavConfig) paneLiveValue(pane Record, reader GraphReader) any {
	state := observePaneProcess(pane.Ref().ID, reader, func() Record { return pane })
	switch state {
	case PaneHostUnobserved:
		return c.recordIsLive(pane)
	case PaneHostUnknown:
		return nil
	}
	return state == PaneHostRunning
}

// paneIsLive reads the projected process liveness of a pane. An unknown or
// missing observation is not live.
func paneIsLive(pane Record) bool {
	live, ok := pane.Field("live").Value.(bool)
	return ok && live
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

var paneQueryFields = []Field{
	{Name: "live", Label: "Live", Kind: FieldBool},
	{Name: "subpane", Label: "Subpane", Kind: FieldBool},
}

func (c PanesNavConfig) projectPane(pane Record, reader GraphReader, exits PaneExitSnapshot) Record {
	_, child := c.ParentPane(pane)
	_, exited := exits.DiedAt[pane.Ref().ID]
	pane.raw = pane.Raw()
	pane.raw["live"], pane.raw["subpane"] = false, child
	if !exited {
		pane.raw["live"] = c.paneLiveValue(pane, reader)
	}
	pane.schema.Fields = slices.Clone(pane.schema.Fields)
	for _, field := range paneQueryFields {
		index := slices.IndexFunc(pane.schema.Fields, func(current Field) bool { return current.Name == field.Name })
		if index < 0 {
			pane.schema.Fields = append(pane.schema.Fields, field)
		} else {
			pane.schema.Fields[index] = field
		}
	}
	return pane
}

func (c PanesNavConfig) paneSource(reader GraphReader, exits PaneExitSnapshot) (RecordSet, error) {
	set, err := reader.Query(QuerySpec{Kind: c.paneKind(), IncludeArchived: true})
	if err != nil {
		return RecordSet{}, err
	}
	rows := set.Items()
	for i, pane := range rows {
		rows[i] = c.projectPane(pane, reader, exits)
	}
	fields := append(slices.Clone(paneQueryFields), set.AllFields()...)
	return NewRecordSet(rows, reader).WithFields(fields), nil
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
	depth   int
	glyph   string
	tone    string
	global  bool
	project bool
}

// panesExtra is one record beneath a pane and how its row is drawn.
type panesExtra struct {
	record Record
	row    panesRow
}

// panesNavState is the Live Panes projection a Nav carries between rebuilds.
type panesNavState struct {
	presetMatches func(Record) bool
	panesFocus
	route           Route
	config          PanesNavConfig
	source          RecordSet
	grace           time.Duration
	reader          GraphReader
	settings        SettingsReader
	treeCandidates  map[string][]Record
	now             time.Time
	projects        []panesProject
	children        map[Ref][]Record
	global          []Record
	extras          map[Ref][]panesExtra
	rows            map[Ref]panesRow
	expanded        map[Ref]bool
	hiddenExtras    []string
	extrasByDefault bool
	allExtras       *bool
	paneView        string
	projectView     string
	exits           PaneExitSnapshot
	unreadRows      map[Ref][]Record
	unreadErr       error
}

// PanesNav builds the Live Panes rail and keeps the full pane collection
// available for query edits.
func (c PanesNavConfig) PanesNav(title string, route Route, reader GraphReader, settings SettingsReader) (Nav, error) {
	if reader == nil {
		return Nav{}, fmt.Errorf("panes source needs a graph reader")
	}
	exits := paneExits(reader)
	source, err := c.paneSource(reader, exits)
	if err != nil {
		return Nav{}, err
	}
	state := &panesNavState{
		config: c, reader: reader, settings: settings, source: source, route: route, paneView: c.resolvedPaneView(settings),
		panesFocus:      c.Focus.state(settings),
		grace:           PaneDeadGrace(settings),
		extras:          map[Ref][]panesExtra{},
		extrasByDefault: settingBool(settings, c.ShowExtrasSetting),
		global:          (GroupConfig{Label: c.Global.Label, Items: c.Global.Items}).routeItems(route),
		exits:           exits,
	}
	state.showSwitches = c.Switches.Entry.ID != "" && (settings == nil || settings.Bool(c.Switches.ShowSetting, true))
	if c.HiddenExtrasSetting != "" {
		if rec, err := reader.Load(Ref{Kind: "setting", ID: c.HiddenExtrasSetting}); err == nil {
			state.hiddenExtras = Args{"value": rec.Field("value").Value}.Strings("value")
		}
	}
	if settings == nil || settings.Bool(c.SelectableProjectsSetting, true) {
		state.projectView = c.resolvedProjectView(settings)
	}
	var rules []FilterRule
	if !settingBool(settings, c.ShowDefunctSetting) {
		rules = append(rules, EqualRule("archiveStatus", "active"), EqualRule("live", "true"))
	}
	rules = append(rules, EqualRule("subpane", "false"))
	headings := c.HeadingRowsSetting != "" && (settings == nil || settings.Bool(c.HeadingRowsSetting, true))
	nav := Nav{title: title, panes: state, sections: true, headingRows: headings, window: Window{Height: 20}}
	return nav.WithQueryDefaults(rules, []SortRule{{Field: "updatedAt", Desc: true}}, []string{"project"}), nil
}

func (c PanesNavConfig) resolvedPaneView(settings SettingsReader) string {
	if c.PaneViewSetting != "" && settings != nil {
		return settings.String(c.PaneViewSetting, c.PaneView)
	}
	return c.PaneView
}

func (c PanesNavConfig) resolvedProjectView(settings SettingsReader) string {
	if c.ProjectViewSetting != "" && settings != nil {
		return settings.String(c.ProjectViewSetting, c.ProjectView)
	}
	return c.ProjectView
}

// RecordViews returns the configured pane and project views for settings discovery.
func (c PanesNavConfig) RecordViews(settings SettingsReader) []string {
	return []string{c.resolvedPaneView(settings), c.resolvedProjectView(settings)}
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
		if slices.Contains(s.hiddenExtras, extra.ID) {
			continue
		}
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
		var live TreeLivenessConfig
		if extra.LiveTree != nil {
			live = extra.LiveTree.Config(s.settings)
			found = expandRecordTrees(found, live.ParentFields, s.reader, s.treeCandidates)
		}
		if live.Enabled {
			found = FlattenRecordTrees(FilterLiveTrees(found, live, s.now))
		} else {
			found = s.config.Rank.Rank(found)
		}
		for _, rec := range found {
			if seen[rec.Ref()] || top[rec.Ref()] || !s.presetMatches(rec) {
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
	return s.extrasByDefault || (s.focusKind == paneFocus && s.focusRef == pane)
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

// paneMatches keeps recently exited rows in the rail during its exit
// animation. The displayed record retains its observed live value.
func (s *panesNavState) paneMatches(pane Record, matches func(Record) bool) bool {
	if matches(pane) {
		return true
	}
	diedAt, exited := s.exits.DiedAt[pane.Ref().ID]
	if !exited || !s.exits.At.Before(diedAt.Add(s.grace)) {
		return false
	}
	pane.raw = pane.Raw()
	pane.raw["live"] = true
	return matches(pane)
}

func (s *panesNavState) updateChildren(filter FilterSpec) {
	s.children = map[Ref][]Record{}
	matches := filter.withoutField("subpane").matcher(s.source.AllFields()...)
	for _, pane := range s.source.items {
		if parent, child := s.config.ParentPane(pane); child && !parent.IsZero() && s.paneMatches(pane, matches) {
			s.children[parent] = append(s.children[parent], pane)
		}
	}
}

// projectPanes rebuilds the rail with the current query, then appends Everywhere.
func (n Nav) projectPanes() Nav {
	state := n.panes.clone()
	state.rows = map[Ref]panesRow{}
	state.extras = map[Ref][]panesExtra{}
	state.treeCandidates = map[string][]Record{}
	state.now = time.Now()
	filter := n.effectiveFilter(n.filter)
	state.presetMatches = n.presetFilter().matcher(state.source.AllFields()...)
	state.updateChildren(filter)
	state.readUnread()
	held := state.heldPanes()
	rows := state.source.OrderBy(n.sortRules)
	var panes []Record
	matches := filter.matcher(state.source.AllFields()...)
	for _, pane := range rows.items {
		if state.paneMatches(pane, matches) || held[pane.Ref()] {
			if state.paneView != "" {
				pane = pane.WithDefaultRoute(pane.Route(state.paneView))
			}
			panes = append(panes, pane)
		}
	}
	state.projects = nil
	groupFields := n.groupFields
	if len(groupFields) > 0 && groupFields[0] == "project" {
		state.projects = state.config.projectGroups(panes, state.paneView, state.reader)
		groupFields = groupFields[1:]
	} else if len(panes) > 0 {
		state.projects = []panesProject{{panes: panes}}
	}
	if len(groupFields) > 0 {
		var groups []panesProject
		for _, project := range state.projects {
			for i, group := range n.groupItems(NewRecordSet(project.panes, state.reader), project.label, groupFields) {
				sub := panesProject{label: group.Label, panes: group.Items.items}
				if i == 0 {
					sub.project = project.project
				}
				groups = append(groups, sub)
			}
		}
		state.projects = groups
	}
	n.panes = state
	return n.renderPanes(panes)
}

func (n Nav) renderPanes(panes []Record) Nav {
	state := n.panes
	state.updatePaneGlyphs()
	groups, globalLabel, entries, err := state.scopePanes(panes)
	n.warnings = nil
	if err != nil {
		n.warnings = []string{fmt.Sprintf("Read pane unread items: %v", err)}
	}
	groups = append(groups, state.paneGroups()...)
	state.treeCandidates = nil
	for _, entry := range entries {
		state.rows[entry.Ref()] = panesRow{global: true}
	}
	if len(entries) > 0 {
		group := NewGroup(globalLabel, NewRecordSet(entries, nil))
		group.tone = state.config.Global.Tone
		groups = append(groups, group)
	}
	n.leading = state.focusLinks()
	n.groups, n.groupSources = groups, slices.Clone(groups)
	n.items = flattenGroups(groups).WithFields(state.source.AllFields())
	return n.rebuild()
}

// adoptPanes carries the extras the owner opened onto a freshly read rail.
// A changed default (the setting) starts again from that default.
func (n Nav) adoptPanes(fresh Nav) Nav {
	if n.panes == nil || fresh.panes == nil {
		return fresh
	}
	state := fresh.panes.clone()
	state.adoptFocus(n.panes)
	if state.extrasByDefault == n.panes.extrasByDefault {
		state.allExtras = n.panes.allExtras
		for ref, shown := range n.panes.expanded {
			state.expanded[ref] = shown
		}
	}
	fresh.panes = state
	return fresh
}

// refreshPanesRecord updates the full source before the rail is projected again.
func (n Nav) refreshPanesRecord(prior Ref, fresh Record) Nav {
	if n.panes == nil {
		return n
	}
	state := n.panes.clone()
	if fresh.Kind() == state.config.paneKind() {
		fresh = state.config.projectPane(fresh, state.reader, state.exits)
		state.source = state.source.refreshRecord(prior, fresh)
	}
	n.panes = state
	return n.projectPanes()
}

// paneAtCursor returns the top-level pane the selected row is, or belongs to.
func (n Nav) paneAtCursor() (Record, bool) {
	if n.panes == nil {
		return Record{}, false
	}
	row, _ := n.Selected()
	ref, ok := row.Ancestor(paneExtraOwner)
	if !ok {
		ref = row.Ref()
	}
	for _, pane := range n.panes.topPanes() {
		if pane.Ref() == ref {
			return pane, true
		}
	}
	return Record{}, false
}

// IsProjectRow reports whether ref is a selectable project header.
func (n Nav) IsProjectRow(ref Ref) bool {
	return n.panes != nil && n.panes.rows[ref].project
}

// ProjectPaneCount counts the panes in a selectable project group.
func (n Nav) ProjectPaneCount(ref Ref) int {
	if n.panes != nil {
		for _, group := range n.panes.projects {
			if group.project.Ref() == ref {
				return len(group.panes)
			}
		}
	}
	return 0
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
	row, owner, ok := n.panes.rowGutter(rec)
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
	if glyph := n.PaneGlyph(owner); glyph != "" {
		out = append(out, ChoiceOption{Label: glyph, Tone: "accent"})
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
			!exited && paneIsLive(pane) {
			ids[id] = true
		}
	}
}

func (r Region) panesCapabilities() []Capability {
	caps := r.panesFocusCapabilities()
	if !r.nav.HasPaneExtras() {
		return caps
	}
	caps = append(caps, r.navCapability("panes.toggleAllExtras", "toggle all extras", Nav.ToggleAllPaneExtras))
	if r.nav.CanTogglePaneExtras() {
		caps = append(caps, r.navCapability("panes.toggleExtras", "toggle extras", Nav.TogglePaneExtras))
	}
	return caps
}
