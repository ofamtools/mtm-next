package values

import (
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	projectFocus    = "project"
	paneFocus       = "pane"
	paneExtraOwner  = "panes-nav.extra"
	paneUnreadOwner = "panes-nav.unread"
)

// PaneFocusConfig describes the scoped sections and the link rows above them.
type PaneFocusConfig struct {
	ShowUnreadSetting       string            `json:"showUnreadSetting,omitempty"`
	CollapseUnreadSetting   string            `json:"collapseUnreadSetting,omitempty"`
	UnreadViewSetting       string            `json:"unreadViewSetting,omitempty"`
	KeepUnreadListedSetting string            `json:"keepUnreadListedSetting,omitempty"`
	UnfocusedUnreadLabel    string            `json:"unfocusedUnreadLabel,omitempty"`
	PaneGlyphsSetting       string            `json:"paneGlyphsSetting,omitempty"`
	ShowOtherUnreadSetting  string            `json:"showOtherUnreadSetting,omitempty"`
	Palette                 []string          `json:"palette,omitempty"`
	UnreadTypes             []PaneExtraConfig `json:"unreadTypes,omitempty"`
	TurnKind                string            `json:"turnKind,omitempty"`
	BackAll                 GroupItemConfig   `json:"backAll,omitzero"`
	BackProject             GroupItemConfig   `json:"backProject,omitzero"`
	OtherProjects           string            `json:"otherProjects,omitempty"`
	OtherPanes              string            `json:"otherPanes,omitempty"`
	UnreadLabel             string            `json:"unreadLabel,omitempty"`
	CollectionView          string            `json:"collectionView,omitempty"`
	EverywhereLabel         string            `json:"everywhereLabel,omitempty"`
}

type panesFocus struct {
	focusKind          string
	focusRef           Ref
	focusParentProject Ref
	restoreRef         Ref
	paneGlyphs         map[Ref]string
	showPaneGlyphs     bool
	showOtherUnread    bool
	showUnread         bool
	collapseUnread     bool
	unreadOwnView      bool
	keepUnreadListed   bool
	showSwitches       bool
	scopeExpandedLabel string
}

func (c PaneFocusConfig) state(settings SettingsReader) panesFocus {
	enabled := func(key string) bool {
		return key != "" && (settings == nil || settings.Bool(key, true))
	}
	return panesFocus{
		showPaneGlyphs:   enabled(c.PaneGlyphsSetting),
		showUnread:       enabled(c.ShowUnreadSetting),
		collapseUnread:   enabled(c.CollapseUnreadSetting),
		unreadOwnView:    enabled(c.UnreadViewSetting),
		keepUnreadListed: enabled(c.KeepUnreadListedSetting),
		showOtherUnread:  enabled(c.ShowOtherUnreadSetting),
	}
}

// HasPanes reports whether this Nav is backed by a Live Panes rail.
func (n Nav) HasPanes() bool { return n.panes != nil }

func (s *panesNavState) adoptFocus(prior *panesNavState) {
	s.focusKind, s.focusRef = prior.focusKind, prior.focusRef
	s.focusParentProject, s.restoreRef = prior.focusParentProject, prior.restoreRef
	s.scopeExpandedLabel = prior.scopeExpandedLabel
}

// PaneGlyph gives a live pane's current rail glyph when glyphs are enabled.
func (n Nav) PaneGlyph(ref Ref) string {
	if n.panes == nil {
		return ""
	}
	return n.panes.paneGlyphs[ref]
}

func (s *panesNavState) sourcePane(ref Ref) (Record, bool) {
	for _, pane := range s.source.items {
		if pane.Ref() == ref {
			if s.paneView != "" {
				pane = pane.WithDefaultRoute(pane.Route(s.paneView))
			}
			return pane, true
		}
	}
	return Record{}, false
}

func (s *panesNavState) livePanes() []Record {
	var panes []Record
	for _, pane := range s.source.items {
		if s.config.recordIsLive(pane) && pane.Field("archiveStatus").DisplayText() == "active" {
			panes = append(panes, pane)
		}
	}
	return panes
}

func (s *panesNavState) updatePaneGlyphs() {
	s.paneGlyphs = nil
	if !s.showPaneGlyphs {
		return
	}
	panes := s.livePanes()
	slices.SortFunc(panes, func(a, b Record) int { return strings.Compare(a.Ref().ID, b.Ref().ID) })
	palette := s.config.Focus.Palette
	used := make(map[string]bool, len(panes))
	s.paneGlyphs = make(map[Ref]string, len(panes))
	// Braille cells and other single-width graphic characters extend the palette.
	fallback := 0
	for _, pane := range panes {
		ref := pane.Ref()
		hash := fnv.New32a()
		_, _ = hash.Write([]byte(ref.ID))
		glyph := ""
		for step := range len(palette) {
			candidate := palette[(int(hash.Sum32()%uint32(len(palette)))+step)%len(palette)]
			if !used[candidate] && isPaneGlyph(candidate) {
				glyph = candidate
				break
			}
		}
		if glyph == "" {
			glyph, fallback = nextPaneFallback(fallback, used)
		}
		used[glyph], s.paneGlyphs[ref] = true, glyph
	}
}

func isPaneGlyph(glyph string) bool {
	r, width := utf8.DecodeRuneInString(glyph)
	return r != utf8.RuneError && width == len(glyph) && unicode.IsGraphic(r) && !unicode.IsSpace(r) && !unicode.IsMark(r)
}

// These single-cell blocks extend the curated palette with Braille, ASCII
// and alphabetic scripts whose letters have neutral terminal width.
var paneGlyphRanges = [...][2]rune{
	{0x2801, 0x28ff},
	{'0', '9'},
	{'A', 'Z'},
	{'a', 'z'},
	{0x1e00, 0x1eff}, // Latin Extended Additional
	{0x0531, 0x0587}, // Armenian
	{0x10a0, 0x10ff}, // Georgian
	{0x1200, 0x137f}, // Ethiopic
	{0x13a0, 0x13ff}, // Cherokee
	{0x1401, 0x167f}, // Unified Canadian Aboriginal Syllabics
}

func nextPaneFallback(start int, used map[string]bool) (string, int) {
	offset := 0
	for _, block := range paneGlyphRanges {
		first, last := block[0], block[1]
		for r := first + rune(max(0, start-offset)); r <= last; r++ {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSymbol(r) {
				if glyph := string(r); !used[glyph] {
					return glyph, offset + int(r-first) + 1
				}
			}
		}
		offset += int(last-first) + 1
	}
	// When the scalar alphabet fills, add nonspacing accents to a Braille
	// cell. They extend the glyph without consuming another terminal cell.
	const brailleSize = 255
	accents := [...]rune{'\u0300', '\u0301', '\u0302', '\u0308'}
	for i := max(0, start-offset); ; i++ {
		glyph := []rune{rune(0x2801 + i%brailleSize)}
		for marks := i / brailleSize; ; marks = marks/len(accents) - 1 {
			glyph = append(glyph, accents[marks%len(accents)])
			if marks < len(accents) {
				break
			}
		}
		if label := string(glyph); !used[label] {
			return label, offset + i + 1
		}
	}
}

// Re-select a particular occurrence when one record appears beneath multiple
// panes, in both an unread section and the main group, or as a project header.
func (n Nav) restorePanesRow(selected Record) Nav {
	for i, row := range n.visible.items {
		if row.Ref() == selected.Ref() &&
			row.ancestry[paneUnreadOwner] == selected.ancestry[paneUnreadOwner] &&
			row.ancestry[paneExtraOwner] == selected.ancestry[paneExtraOwner] {
			n.window.Cursor = i
			return n.normalizeWindow()
		}
	}
	return n.restoreSelection(selected.Ref())
}

func (n Nav) focusAtCursor() (string, Ref) {
	rec, ok := n.Selected()
	if !ok || n.panes == nil {
		return "", Ref{}
	}
	if n.IsProjectHeader(rec) {
		return projectFocus, rec.Ref()
	}
	if owner, ok := rec.Ancestor(paneUnreadOwner); ok {
		return paneFocus, owner
	}
	if owner, ok := rec.Ancestor(paneExtraOwner); ok {
		return paneFocus, owner
	}
	if header, ok := rec.Field("groupHeaderRef").AsRef(); ok {
		if _, found := n.panes.sourcePane(header); found {
			return paneFocus, header
		}
	}
	if _, ok := n.panes.sourcePane(rec.Ref()); ok {
		return paneFocus, rec.Ref()
	}
	return "", Ref{}
}

func (n Nav) focusPanes(kind string, ref Ref) Nav {
	if n.panes == nil || ref.IsZero() {
		return n
	}
	state := n.panes.clone()
	if state.focusRef.IsZero() {
		prior, _ := n.Selected()
		state.restoreRef = prior.Ref()
	}
	n.collapsed = state.restoreScopeCollapse(n.collapsed)
	state.focusKind, state.focusRef = kind, ref
	n.panes = state
	n = n.projectPanes()
	if groups := n.panes.projects; len(groups) == 1 && n.collapsed[groups[0].label] {
		n.panes.scopeExpandedLabel = groups[0].label
		delete(n.collapsed, groups[0].label)
		n = n.rebuild()
	}
	return n.restorePanesRow(Record{ref: ref})
}

func (s *panesNavState) restoreScopeCollapse(collapsed map[string]bool) map[string]bool {
	collapsed = maps.Clone(collapsed)
	if s.scopeExpandedLabel != "" {
		if collapsed == nil {
			collapsed = map[string]bool{}
		}
		collapsed[s.scopeExpandedLabel] = true
		s.scopeExpandedLabel = ""
	}
	return collapsed
}

func (n Nav) togglePanesFocus() Nav {
	kind, ref := n.focusAtCursor()
	if kind == "" {
		return n
	}
	if n.panes.focusKind == kind && n.panes.focusRef == ref {
		return n.clearPanesFocus()
	}
	return n.focusPanes(kind, ref)
}

func (n Nav) clearPanesFocus() Nav {
	if n.panes == nil || n.panes.focusRef.IsZero() {
		return n
	}
	state := n.panes.clone()
	focused, prior := state.focusRef, state.restoreRef
	state.focusKind, state.focusRef, state.focusParentProject, state.restoreRef = "", Ref{}, Ref{}, Ref{}
	n.collapsed = state.restoreScopeCollapse(n.collapsed)
	n.panes = state
	n = n.projectPanes().restorePanesRow(Record{ref: focused})
	if rec, _ := n.Selected(); rec.Ref() != focused {
		n = n.restoreSelection(prior)
	}
	return n
}

func (r Region) panesFocusCapabilities() []Capability {
	if r.nav.panes == nil {
		return nil
	}
	caps := []Capability{r.collectionCapability("panes.focusProject", "focus project", func(cur Region, args Args) Region {
		ref, ok := args.Ref("ref")
		if !ok {
			ref = cur.nav.panes.focusParentProject
			if rec, ok := cur.Selected(); ok && cur.nav.IsProjectHeader(rec) {
				ref = rec.Ref()
			}
		}
		if cur.nav.panes.projectRecord(ref).Ref() == ref {
			cur.nav = cur.nav.focusPanes(projectFocus, ref)
		}
		return cur
	})}
	if kind, _ := r.nav.focusAtCursor(); kind != "" {
		caps = append(caps, r.navCapability("panes.focusScope", "focus project or pane", Nav.togglePanesFocus))
	}
	if !r.nav.panes.focusRef.IsZero() {
		caps = append(caps, r.navCapability("panes.clearFocus", "back to all projects", Nav.clearPanesFocus))
	}
	return caps
}

func (s *panesNavState) projectRecord(ref Ref) Record {
	if ref.IsZero() {
		return Record{}
	}
	record, err := s.reader.Load(ref)
	if err == nil && (record.Kind() == s.config.projectKind() || s.config.isProjectRoot(record)) {
		return record
	}
	return Record{}
}

// PanesFocusProjects returns the rail's active projects and root records.
func (n Nav) PanesFocusProjects() ([]Record, error) {
	if n.panes == nil {
		return nil, nil
	}
	state := n.panes
	kinds := append([]string{state.config.projectKind()}, state.config.ProjectRootKinds...)
	items, err := QueryPickerItems(state.reader, QuerySpec{Where: Map{"archiveStatus": "active"}}, kinds, "", "")
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(rec Record) bool {
		return rec.Kind() != state.config.projectKind() && !state.config.isProjectRoot(rec)
	})
	return NewRecordSet(items, state.reader).OrderBy([]SortRule{{Field: "updatedAt", Desc: true}}).Items(), nil
}

func (s *panesNavState) focusLinks() RecordSet {
	var items []GroupItemConfig
	if s.showSwitches {
		items = append(items, s.config.Switches.Entry)
	}
	if s.focusRef.IsZero() {
		return NewRecordSet((GroupConfig{Items: items}).routeItems(s.route), nil)
	}
	cfg := s.config.Focus
	items = append(items, cfg.BackAll)
	if parent := s.projectRecord(s.focusParentProject); !parent.Ref().IsZero() {
		back := cfg.BackProject
		back.Title = focusLabel(back.Title, parent.Title())
		if back.Action != nil {
			action := *back.Action
			action.Args = maps.Clone(action.Args)
			if action.Args == nil {
				action.Args = Args{}
			}
			action.Args["ref"] = parent.Ref()
			back.Action = &action
		}
		items = append(items, back)
	}
	return NewRecordSet((GroupConfig{Items: items}).routeItems(s.route), nil)
}

func focusLabel(pattern, title string) string {
	return strings.ReplaceAll(pattern, "{title}", title)
}

func (s *panesNavState) scopePanes(panes []Record) ([]Group, string, []Record, error) {
	if s.focusRef.IsZero() {
		var unread []Group
		var err error
		if s.showUnread {
			unread, err = s.unreadGroups(s.config.Focus.UnfocusedUnreadLabel, "", func(Record) bool { return true }, func(Record) bool { return false })
		}
		return unread, s.config.Global.Label, s.global, err
	}
	s.focusParentProject = Ref{}
	loaded := map[Ref]Record{}
	inside := func(pane Record) bool { return pane.Ref() == s.focusRef }
	other := func(pane Record) bool { return !inside(pane) }
	otherLabel := s.config.Focus.OtherPanes
	var group panesProject
	switch s.focusKind {
	case projectFocus:
		group.project = s.projectRecord(s.focusRef)
		if group.project.Ref().IsZero() {
			return nil, s.config.Global.Label, s.global, nil
		}
		group.label = group.project.Title()
		otherLabel = s.config.Focus.OtherProjects
		inside = func(pane Record) bool {
			project, _ := s.config.projectOf(pane, s.reader, loaded)
			return project.Ref() == s.focusRef
		}
		other = func(pane Record) bool {
			project, found := s.config.projectOf(pane, s.reader, loaded)
			return found && project.Ref() != s.focusRef
		}
		for _, pane := range panes {
			if inside(pane) {
				group.panes = append(group.panes, pane)
			}
		}
	case paneFocus:
		pane, ok := s.sourcePane(s.focusRef)
		if !ok {
			return nil, s.config.Global.Label, s.global, nil
		}
		group.label = pane.Title()
		for _, candidate := range panes {
			if inside(candidate) {
				group.panes = append(group.panes, candidate)
			}
		}
		if project, ok := s.config.projectOf(pane, s.reader, loaded); ok {
			s.focusParentProject = project.Ref()
		}
	}
	s.projects = []panesProject{group}
	unread, err := s.unreadGroups(focusLabel(s.config.Focus.UnreadLabel, group.label), otherLabel, inside, other)
	return unread, focusLabel(s.config.Focus.EverywhereLabel, group.label), s.scopedGlobal(), err
}

func (s *panesNavState) scopedGlobal() []Record {
	out := make([]Record, 0, len(s.global))
	for _, rec := range s.global {
		route := rec.DefaultRoute()
		if route.View != s.config.Focus.CollectionView || !s.scopesToFocus(route) {
			out = append(out, rec)
			continue
		}
		route.Params = maps.Clone(route.Params)
		if route.Params == nil {
			route.Params = Map{}
		}
		delete(route.Params, "source")
		route.Params["scopeRef"] = s.focusRef.String()
		rec.raw = rec.Raw()
		rec.raw["route"] = route
		out = append(out, rec.WithDefaultRoute(route))
	}
	return out
}

// scopesToFocus reports whether a global collection item narrows to the
// focused project or pane. An item whose route names a scopeSetting narrows
// only while that setting is on; every other item always narrows.
func (s *panesNavState) scopesToFocus(route Route) bool {
	key := Args(route.Params).String("scopeSetting", "")
	return key == "" || (s.settings != nil && s.settings.Bool(key, false))
}

func (s *panesNavState) paneGroups() []Group {
	top := map[Ref]bool{}
	for _, pane := range s.topPanes() {
		top[pane.Ref()] = true
		s.rows[pane.Ref()] = panesRow{}
	}
	groups := make([]Group, 0, len(s.projects)+1)
	for _, project := range s.projects {
		var rows []Record
		if s.projectView != "" && !project.project.Ref().IsZero() {
			record := project.project
			rows = append(rows, record.WithDefaultRoute(record.Route(s.projectView)))
			s.rows[record.Ref()] = panesRow{project: true}
		}
		for _, pane := range project.panes {
			rows = append(rows, pane)
			if !s.showsExtras(pane.Ref()) {
				continue
			}
			for _, extra := range s.extrasOf(pane, top) {
				rows = append(rows, extra.record.WithAncestry(paneExtraOwner, pane.Ref()))
			}
		}
		group := NewGroup(project.label, NewRecordSet(rows, s.reader))
		group.tone = s.config.ProjectTone
		groups = append(groups, group)
	}
	return groups
}

// unreadByPane reads the unread records of every live pane and of its turns,
// filed under the pane and ranked. It is read once per projection so the
// Unread section and the panes list agree on the panes it holds.
func (s *panesNavState) unreadByPane() (map[Ref][]Record, error) {
	panes := s.livePanes()
	cfg := s.config.Focus
	kinds := make([]string, 0, len(cfg.UnreadTypes))
	for _, entry := range cfg.UnreadTypes {
		kinds = append(kinds, entry.Kind)
	}
	paneRefs := activityRefs(panes)
	turns, err := ReadRelatedBatch(s.reader, paneRefs, []string{cfg.TurnKind})
	if err != nil {
		return nil, err
	}
	owners := slices.Clone(paneRefs)
	for _, ref := range paneRefs {
		owners = append(owners, activityRefs(turns[ref][cfg.TurnKind])...)
	}
	items, err := ReadRelatedBatch(s.reader, owners, kinds)
	if err != nil {
		return nil, err
	}
	out := map[Ref][]Record{}
	for _, pane := range panes {
		ref := pane.Ref()
		byRef := map[Ref]Record{}
		sources := append([]Ref{ref}, activityRefs(turns[ref][cfg.TurnKind])...)
		for _, source := range sources {
			for _, kind := range kinds {
				for _, rec := range items[source][kind] {
					if rec.Kind() == kind && kind != s.config.paneKind() && s.config.Rank.IsUnread(rec) && s.presetMatches(rec) {
						byRef[rec.Ref()] = s.unreadRow(rec, ref)
					}
				}
			}
		}
		if len(byRef) == 0 {
			continue
		}
		rows := slices.Collect(maps.Values(byRef))
		slices.SortFunc(rows, func(a, b Record) int { return strings.Compare(a.Ref().String(), b.Ref().String()) })
		out[ref] = s.config.Rank.Rank(rows)
	}
	return out, nil
}

// readUnread fills the unread rows of the projection when an Unread section shows.
func (s *panesNavState) readUnread() {
	s.unreadRows, s.unreadErr = nil, nil
	if s.showUnread || !s.focusRef.IsZero() {
		s.unreadRows, s.unreadErr = s.unreadByPane()
	}
}

// heldPanes are the top-level panes the Unread section shows, which the panes
// list keeps even when its own filter would drop them.
func (s *panesNavState) heldPanes() map[Ref]bool {
	if !s.keepUnreadListed {
		return nil
	}
	held := map[Ref]bool{}
	for _, pane := range s.livePanes() {
		if _, child := s.config.ParentPane(pane); !child && len(s.unreadRows[pane.Ref()]) > 0 {
			held[pane.Ref()] = true
		}
	}
	return held
}

func (s *panesNavState) unreadGroups(title, otherTitle string, inside, other func(Record) bool) ([]Group, error) {
	type paneUnreadBucket struct {
		pane Record
		rows []Record
	}
	var relatedBuckets, otherBuckets []paneUnreadBucket
	for _, pane := range s.config.Rank.Rank(s.livePanes()) {
		rows := s.unreadRows[pane.Ref()]
		switch {
		case len(rows) == 0:
		case inside(pane):
			relatedBuckets = append(relatedBuckets, paneUnreadBucket{pane: pane, rows: rows})
		case s.showOtherUnread && other(pane):
			otherBuckets = append(otherBuckets, paneUnreadBucket{pane: pane, rows: rows})
		}
	}
	var groups []Group
	appendUnread := func(sectionTitle string, buckets []paneUnreadBucket) {
		if len(buckets) == 0 {
			return
		}
		if !s.collapseUnread {
			var flat []Record
			for _, b := range buckets {
				flat = append(flat, b.rows...)
			}
			groups = append(groups, NewGroup(sectionTitle, NewRecordSet(flat, s.reader)).WithUnread(true))
			return
		}
		used := map[string]int{}
		for _, b := range buckets {
			name := b.pane.Title()
			if name == "" {
				name = b.pane.Ref().ID
			}
			used[name]++
			label := sectionTitle + " / " + name
			if used[name] > 1 {
				label = fmt.Sprintf("%s / %s (%d)", sectionTitle, name, used[name])
			}
			header := b.pane
			if s.paneView != "" {
				header = header.WithDefaultRoute(header.Route(s.paneView))
			}
			group := NewGroup(label, NewRecordSet(b.rows, s.reader)).
				WithSection(sectionTitle).
				WithHeader(header).
				WithCollapsed(true).
				WithUnread(true)
			groups = append(groups, group)
		}
	}
	appendUnread(otherTitle, otherBuckets)
	appendUnread(title, relatedBuckets)
	return groups, s.unreadErr
}

// unreadRow files rec under the pane it is unread for and, when the unread
// type declares one, routes it to its own page instead of Show.
func (s *panesNavState) unreadRow(rec Record, owner Ref) Record {
	rec = rec.WithAncestry(paneUnreadOwner, owner)
	if !s.unreadOwnView {
		return rec
	}
	for _, entry := range s.config.Focus.UnreadTypes {
		if entry.Kind != rec.Kind() {
			continue
		}
		switch view := entry.View; {
		case entry.ViewOwner:
			if view == "" {
				view = s.paneView
			}
			if view != "" {
				target := owner
				return rec.WithDefaultRoute(Route{View: view, Ref: &target})
			}
		case view != "":
			return rec.WithDefaultRoute(rec.Route(view))
		}
		return rec
	}
	return rec
}

// IsProjectHeader identifies a selectable project heading in its own group.
func (n Nav) IsProjectHeader(rec Record) bool {
	if !n.IsProjectRow(rec.Ref()) {
		return false
	}
	_, extra := rec.Ancestor(paneExtraOwner)
	return !extra && !n.panes.isUnreadRow(rec)
}

func (s *panesNavState) isUnreadRow(rec Record) bool {
	_, unread := rec.Ancestor(paneUnreadOwner)
	return unread
}

func (s *panesNavState) rowGutter(rec Record) (panesRow, Ref, bool) {
	if owner, ok := rec.Ancestor(paneUnreadOwner); ok {
		for _, entry := range s.config.Focus.UnreadTypes {
			if entry.Kind == rec.Kind() {
				return panesRow{glyph: entry.Glyph, tone: entry.Tone}, owner, true
			}
		}
	}
	if owner, ok := rec.Ancestor(paneExtraOwner); ok {
		for _, item := range s.extras[owner] {
			if item.record.Ref() == rec.Ref() {
				return item.row, rec.Ref(), true
			}
		}
	}
	row, ok := s.rows[rec.Ref()]
	return row, rec.Ref(), ok
}

// PaneSwitchSetting declares one boolean setting in the shared switches picker.
type PaneSwitchSetting struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Group string `json:"group"`
}

// PaneSwitchesConfig describes the nav action and its data-driven switch groups.
type PaneSwitchesConfig struct {
	Entry            GroupItemConfig     `json:"entry"`
	ShowSetting      string              `json:"showSetting"`
	Title            string              `json:"title"`
	OnLabel          string              `json:"onLabel"`
	OffLabel         string              `json:"offLabel"`
	Settings         []PaneSwitchSetting `json:"settings"`
	PresetsGroup     string              `json:"presetsGroup"`
	ExtrasGroup      string              `json:"extrasGroup"`
	AllExtrasLabel   string              `json:"allExtrasLabel"`
	ExtraDescription string              `json:"extraDescription"`
}

// PanesConfig returns the live rail's declarative source configuration.
func (r Region) PanesConfig() (PanesNavConfig, bool) {
	if r.nav.panes != nil {
		return r.nav.panes.config, true
	}
	if r.source.Panes != nil {
		return *r.source.Panes, true
	}
	return PanesNavConfig{}, false
}

// AllPaneExtras reports the effective master expansion state, including X.
func (n Nav) AllPaneExtras() bool {
	if n.panes == nil {
		return false
	}
	if n.panes.allExtras != nil {
		return *n.panes.allExtras
	}
	return n.panes.extrasByDefault
}

// WithAllPaneExtras sets master expansion while clearing per-pane overrides.
func (n Nav) WithAllPaneExtras(show bool) Nav {
	if n.panes == nil {
		return n
	}
	state := n.panes.clone()
	state.allExtras, state.expanded = &show, map[Ref]bool{}
	n.panes = state
	return n.projectPanes()
}

// WithAllPaneExtras updates the rail through its collection capability.
func (r Region) WithAllPaneExtras(show bool) Region {
	r.nav = r.nav.WithAllPaneExtras(show)
	return r
}
