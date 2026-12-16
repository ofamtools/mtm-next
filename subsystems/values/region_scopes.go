package values

import (
	"slices"
	"strings"
)

// ScopeConfig declares which targets a region can navigate as a unit.
type ScopeConfig struct {
	ID          string   `json:"id"`
	Label       string   `json:"label,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Fields      []string `json:"fields,omitempty"`
	Description string   `json:"description,omitempty"`
}

func (s ScopeConfig) kind() string {
	if s.Kind == "" {
		return s.ID
	}
	return s.Kind
}

// ScopeTarget locates one unit of navigation in a region's visible content.
// StartCol and EndCol are byte offsets in Line of Field (or the Markdown source).
type ScopeTarget struct {
	ScopeID   string
	RecordRef Ref
	RowIndex  int
	Field     string
	Line      int
	StartCol  int
	EndCol    int
	Label     string
	Target    string
	TargetRef Ref
	Kind      string
}

// Followable reports whether the target can be opened or used as a jump.
func (t ScopeTarget) Followable() bool {
	switch t.Kind {
	case "record":
		return !t.TargetRef.IsZero()
	case "url", "file", "anchor":
		return t.Target != ""
	case "heading", "block", "task", "section":
		return true
	default:
		return false
	}
}

// TemplateNavigation is the navigation declared by a resolved view template.
type TemplateNavigation struct {
	Scopes   []ScopeConfig
	ViewKeys []string
}

type regionNavigationScopes struct {
	explicit       []ScopeConfig
	template       TemplateNavigation
	selectTemplate func(Record) TemplateNavigation
	disableViews   bool
	disableScope   bool
	initialView    string
	active         string
	index          int
}

func newRegionNavigationScopes(spec RegionSpec) regionNavigationScopes {
	return regionNavigationScopes{
		explicit:       cloneScopeConfigs(spec.Scopes),
		template:       TemplateNavigation{Scopes: cloneScopeConfigs(spec.TemplateScopes), ViewKeys: slices.Clone(spec.TemplateViewKeys)},
		selectTemplate: spec.TemplateNavigation,
		disableViews:   spec.DisableUniversalViews, disableScope: spec.DisableUniversalScopes,
		initialView: spec.ViewKey,
	}
}

func cloneScopeConfigs(in []ScopeConfig) []ScopeConfig {
	out := slices.Clone(in)
	for i := range out {
		out[i].Fields = slices.Clone(out[i].Fields)
	}
	return out
}

func (r Region) activeTemplateNavigation() TemplateNavigation {
	if resolve := r.navigationScopes.selectTemplate; resolve != nil {
		rec, _ := r.Selected()
		return resolve(rec)
	}
	return TemplateNavigation{}
}

// shouldRetainViewKey keeps a manually cycled or picked view across reloads
// while still honoring setting/variant changes that alter the configured default.
func (r Region) shouldRetainViewKey(fresh Region) bool {
	if r.viewKey == "" || r.viewKey == r.navigationScopes.initialView {
		return false
	}
	if r.navigationScopes.initialView != fresh.navigationScopes.initialView {
		return false
	}
	return slices.Contains(fresh.AvailableViews(), r.viewKey)
}

// AvailableViews returns the ordered union of region, template, and default views.
func (r Region) AvailableViews() []string {
	var defaults []string
	if !r.navigationScopes.disableViews {
		switch r.kind {
		case RegionList, RegionNav:
			defaults = []string{"table", "cards"}
			if r.nav.outline != nil {
				defaults = append(defaults, "tree")
			}
		case RegionDetail:
			defaults = []string{"show"}
			if Args(r.viewParams).Bool("showFocusViews", true) {
				if rec, ok := r.Selected(); ok {
					for _, focus := range rec.AvailableShowFocuses() {
						defaults = append(defaults, focus.ViewKey())
					}
				}
			}
			defaults = append(defaults, "cards")
		case RegionMarkdown:
			defaults = []string{"markdown", "show"}
		}
	}
	var views []string
	for _, source := range [][]string{r.viewKeys, r.activeTemplateNavigation().ViewKeys, r.navigationScopes.template.ViewKeys, defaults, {r.navigationScopes.initialView, r.viewKey}} {
		for _, key := range source {
			if key != "" && !slices.Contains(views, key) {
				views = append(views, key)
			}
		}
	}
	return views
}

// SetViewKey selects one of the region's available views.
func (r Region) SetViewKey(key string) Region {
	if slices.Contains(r.AvailableViews(), key) {
		r.viewKey = key
	}
	return r
}

func (r Region) cycleView(args Args) Region {
	views := r.AvailableViews()
	if len(views) == 0 {
		return r
	}
	r.viewKey = views[cycleIndex(slices.Index(views, r.viewKey), args.Int("dir", 1), len(views))]
	return r
}

func cycleIndex(index, shift, count int) int {
	if index < 0 {
		if shift < 0 {
			return count - 1
		}
		return 0
	}
	return (index + shift%count + count) % count
}

var itemScope = ScopeConfig{ID: "items", Label: "Items", Kind: "items"}
var lineScope = ScopeConfig{ID: "lines", Label: "Lines", Kind: "lines"}
var linkScope = ScopeConfig{ID: "links", Label: "Links", Kind: "links"}

func (r Region) defaultScope() ScopeConfig {
	switch r.kind {
	case RegionList, RegionNav:
		return itemScope
	case RegionMarkdown:
		return lineScope
	default:
		return ScopeConfig{}
	}
}

// AvailableScopes returns region, template, and default scopes in precedence order.
func (r Region) AvailableScopes() []ScopeConfig {
	base := r.defaultScope()
	var defaults []ScopeConfig
	if !r.navigationScopes.disableScope {
		switch base.ID {
		case "items":
			defaults = []ScopeConfig{itemScope, linkScope}
			if len(r.nav.Groups()) > 1 {
				defaults = append(defaults, ScopeConfig{ID: "sections", Label: "Sections", Kind: "sections"})
			}
		case "lines":
			defaults = []ScopeConfig{
				lineScope, {ID: "headings", Label: "Headings", Kind: "headings"}, linkScope,
				{ID: "blocks", Label: "Blocks", Kind: "blocks"}, {ID: "tasks", Label: "Tasks", Kind: "tasks"},
			}
		}
	}
	var scopes []ScopeConfig
	for _, source := range [][]ScopeConfig{r.navigationScopes.explicit, r.activeTemplateNavigation().Scopes, r.navigationScopes.template.Scopes, defaults} {
		for _, scope := range source {
			if scope.ID != "" && !slices.ContainsFunc(scopes, func(s ScopeConfig) bool { return s.ID == scope.ID }) {
				scopes = append(scopes, scope)
			}
		}
	}
	if len(scopes) > 0 {
		if base.ID == "" {
			base = itemScope
		}
		if !slices.ContainsFunc(scopes, func(s ScopeConfig) bool { return s.kind() == base.Kind }) {
			scopes = append([]ScopeConfig{base}, scopes...)
		}
	}
	return cloneScopeConfigs(scopes)
}

// DefaultScopeID identifies the scope that preserves ordinary row or line motion.
func (r Region) DefaultScopeID() string {
	return r.defaultConfiguredScope(r.AvailableScopes()).ID
}

func (r Region) defaultConfiguredScope(scopes []ScopeConfig) ScopeConfig {
	base := r.defaultScope()
	if base.ID == "" && len(scopes) > 0 {
		base = itemScope
	}
	for _, scope := range scopes {
		if scope.kind() == base.Kind {
			return scope
		}
	}
	return base
}

func (r Region) configuredScope(id string, scopes []ScopeConfig) ScopeConfig {
	for _, scope := range scopes {
		if scope.ID == id {
			return scope
		}
	}
	if base := r.defaultScope(); base.ID == id {
		return base
	}
	return ScopeConfig{}
}

func (r Region) currentScope(scopes []ScopeConfig) ScopeConfig {
	if scope := r.configuredScope(r.navigationScopes.active, scopes); scope.ID != "" {
		return scope
	}
	return r.defaultConfiguredScope(scopes)
}

// ScopeID identifies the current navigation unit.
func (r Region) ScopeID() string { return r.currentScope(r.AvailableScopes()).ID }

// HasActiveScope reports whether navigation targets replace ordinary movement.
func (r Region) HasActiveScope() bool {
	return r.scopeIsActive(r.currentScope(r.AvailableScopes()))
}

func (r Region) scopeIsActive(scope ScopeConfig) bool {
	return scope.ID != "" && scope.kind() != "items" && scope.kind() != "lines"
}

// ScopeTargets returns the configured scope's targets in row or source order.
func (r Region) ScopeTargets(id string) []ScopeTarget {
	return r.scopeTargets(r.configuredScope(id, r.AvailableScopes()))
}

func (r Region) scopeTargets(scope ScopeConfig) []ScopeTarget {
	if scope.ID == "" {
		return nil
	}
	if r.kind == RegionMarkdown {
		return r.markdownScopeTargets(scope)
	}
	if scope.kind() == "sections" {
		return r.sectionScopeTargets(scope.ID)
	}
	var targets []ScopeTarget
	for row, rec := range r.nav.VisibleItems().Items() {
		switch scope.kind() {
		case "items":
			targets = append(targets, ScopeTarget{ScopeID: scope.ID, RecordRef: rec.Ref(), RowIndex: row, Label: rec.HumanTitle(), Kind: "record"})
		case "links":
			for _, link := range extractRecordLinks(rec, scope.Fields) {
				target := scopeLinkTarget(scope.ID, link.InlineLink)
				target.RecordRef, target.RowIndex = rec.Ref(), row
				target.Field, target.Line = link.field, link.line
				target.StartCol -= link.lineOffset
				target.EndCol -= link.lineOffset
				targets = append(targets, target)
			}
		}
	}
	return targets
}

func scopeLinkTarget(id string, link InlineLink) ScopeTarget {
	return ScopeTarget{
		ScopeID: id, StartCol: link.StartCol, EndCol: link.EndCol,
		Label: link.Label, Target: link.Target, TargetRef: link.TargetRef, Kind: link.Kind,
	}
}

func (r Region) sectionScopeTargets(id string) []ScopeTarget {
	rows := map[Ref]int{}
	for i, rec := range r.nav.VisibleItems().Items() {
		if _, seen := rows[rec.Ref()]; !seen {
			rows[rec.Ref()] = i
		}
	}
	var targets []ScopeTarget
	for _, group := range r.nav.Groups() {
		if !r.nav.GroupExpanded(group.Label) {
			continue
		}
		if rec, ok := group.Items.First(); ok {
			if row, visible := rows[rec.Ref()]; visible {
				targets = append(targets, ScopeTarget{ScopeID: id, RecordRef: rec.Ref(), RowIndex: row, Label: group.Label, Kind: "section"})
			}
		}
	}
	return targets
}

func (r Region) markdownScopeTargets(scope ScopeConfig) []ScopeTarget {
	if r.markdown == "" {
		return nil
	}
	var targets []ScopeTarget
	lines := strings.Split(r.markdown, "\n")
	if scope.kind() == "blocks" {
		for _, line := range MarkdownBlockStarts(r.markdown) {
			targets = append(targets, markdownScopeTarget(scope.ID, "block", line, lines[line]))
		}
		return targets
	}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch scope.kind() {
		case "lines":
			targets = append(targets, markdownScopeTarget(scope.ID, "line", i, line))
		case "links":
			params := Args(r.viewParams)
			for _, link := range extractLinks(line, params.Bool("authoredBlocks", false) && params.Bool("presentationEnabled", true)) {
				target := scopeLinkTarget(scope.ID, link)
				target.Line, target.RowIndex = i, i
				targets = append(targets, target)
			}
		case "headings":
			if markdownHeading(trimmed) {
				targets = append(targets, markdownScopeTarget(scope.ID, "heading", i, line))
			}
		case "tasks":
			if markdownTask(trimmed) {
				targets = append(targets, markdownScopeTarget(scope.ID, "task", i, line))
			}
		}
	}
	return targets
}

func markdownTask(line string) bool {
	return len(line) >= 5 && (line[0] == '-' || line[0] == '*') &&
		line[1:3] == " [" && (line[3] == ' ' || line[3] == 'x' || line[3] == 'X') && line[4] == ']' &&
		(len(line) == 5 || line[5] == ' ' || line[5] == '\t')
}

func markdownScopeTarget(id, kind string, index int, line string) ScopeTarget {
	content := strings.TrimLeft(line, " \t")
	switch {
	case (kind == "heading" || kind == "block") && markdownHeading(content):
		content = strings.TrimLeft(strings.TrimLeft(content, "#"), " \t")
	case (kind == "task" || kind == "block") && markdownTask(content):
		content = strings.TrimLeft(content[5:], " \t")
	case kind == "block":
		if _, width := markdownFence(content); width > 0 {
			return ScopeTarget{ScopeID: id, RowIndex: index, Line: index, Label: strings.TrimSpace(content), Kind: kind}
		}
	}
	start := len(line) - len(content)
	content = strings.TrimRight(content, " \t\r")
	if kind == "heading" || kind == "block" && markdownHeading(strings.TrimSpace(line)) {
		if withoutHashes := strings.TrimRight(content, "#"); withoutHashes != content &&
			(withoutHashes == "" || strings.HasSuffix(withoutHashes, " ") || strings.HasSuffix(withoutHashes, "\t")) {
			content = strings.TrimRight(withoutHashes, " \t")
		}
	}
	return ScopeTarget{ScopeID: id, RowIndex: index, Line: index, StartCol: start, EndCol: start + len(content), Label: content, Kind: kind}
}

// ActiveScopeTarget returns the selected target while a specialized scope is active.
func (r Region) ActiveScopeTarget() (ScopeTarget, bool) {
	target, index, _ := r.ScopeSelection()
	return target, index > 0
}

// ScopeSelection returns the active target, its one-based index, and target count.
func (r Region) ScopeSelection() (ScopeTarget, int, int) {
	return r.scopeSelection(r.currentScope(r.AvailableScopes()))
}

func (r Region) scopeSelection(scope ScopeConfig) (ScopeTarget, int, int) {
	if r.scopeIsActive(scope) {
		targets := r.scopeTargets(scope)
		if len(targets) > 0 {
			index := r.clampScopeIndex(len(targets))
			return targets[index], index + 1, len(targets)
		}
	}
	return ScopeTarget{}, 0, 0
}

func (r Region) clampScopeIndex(total int) int {
	return max(0, min(r.navigationScopes.index, total-1))
}

// ScopeIndex reports the active specialized target's one-based position.
func (r Region) ScopeIndex() int {
	_, index, _ := r.ScopeSelection()
	return index
}

// SetScope switches units and snaps to the first target at or beyond the cursor.
func (r Region) SetScope(id string) Region {
	scopes := r.AvailableScopes()
	scope := r.configuredScope(id, scopes)
	previous := r.currentScope(scopes)
	if scope.ID == "" || scope.ID == previous.ID {
		return r
	}
	cursor := r.nav.Window().Cursor
	if r.kind == RegionMarkdown {
		cursor = r.markdownSourceLine(r.markdownMotionWindow().Offset)
	}
	if target, ok := r.ActiveScopeTarget(); ok {
		cursor = target.RowIndex
	}
	r.navigationScopes.active, r.navigationScopes.index = scope.ID, 0
	if !r.scopeIsActive(scope) {
		return r
	}
	targets := r.scopeTargets(scope)
	for i, target := range targets {
		if target.RowIndex >= cursor {
			return r.selectScopeTarget(targets, i)
		}
	}
	return r.selectScopeTarget(targets, len(targets)-1)
}

// CycleScope rotates through declared scopes in order, wrapping at each end.
func (r Region) CycleScope(dir int) Region {
	scopes := r.AvailableScopes()
	if len(scopes) < 2 {
		return r
	}
	current := r.currentScope(scopes).ID
	index := slices.IndexFunc(scopes, func(scope ScopeConfig) bool { return scope.ID == current })
	return r.SetScope(scopes[cycleIndex(index, dir, len(scopes))].ID)
}

func (r Region) markdownSourceLine(offset int) int {
	if r.markdownGeometry == nil {
		return offset
	}
	starts := MarkdownBlockStarts(r.markdown)
	offsets := r.markdownGeometry.BlockOffsets
	if len(starts) != len(offsets) {
		return offset
	}
	for i := len(offsets) - 1; i >= 0; i-- {
		if offsets[i] <= offset {
			line := starts[i] + offset - offsets[i]
			if i+1 < len(starts) {
				line = min(line, starts[i+1]-1)
			}
			return line
		}
	}
	return offset
}

func (r Region) markdownLinePosition(line int) int {
	if r.markdownGeometry == nil {
		return line
	}
	starts := MarkdownBlockStarts(r.markdown)
	if len(starts) != len(r.markdownGeometry.BlockOffsets) {
		return line
	}
	for i := len(starts) - 1; i >= 0; i-- {
		if starts[i] <= line {
			offsets := r.markdownGeometry.BlockOffsets
			position := offsets[i] + line - starts[i]
			if i+1 < len(offsets) {
				position = min(position, offsets[i+1])
			}
			return position
		}
	}
	return line
}

func (r Region) selectScopeTarget(targets []ScopeTarget, index int) Region {
	if len(targets) == 0 {
		r.navigationScopes.index = 0
		return r
	}
	index = max(0, min(index, len(targets)-1))
	r.navigationScopes.index = index
	target := targets[index]
	if r.kind == RegionMarkdown {
		return r.markdownAt(r.markdownLinePosition(target.Line))
	}
	r.nav = r.nav.atIndex(target.RowIndex)
	return r
}

func scopeHandlesMotion(m Motion) bool {
	switch m.Direction {
	case DirUp, DirDown:
		return m.Unit == UnitLine || m.Unit == UnitItem
	case DirTop, DirBottom:
		return m.Unit == UnitEdge
	default:
		return false
	}
}

// MoveInScope applies row or line motion to the active scope's targets.
func (r Region) MoveInScope(m Motion) Region {
	moved, _ := r.moveInScope(m)
	return moved
}

func (r Region) moveInScope(m Motion) (Region, bool) {
	scope := r.currentScope(r.AvailableScopes())
	if !r.scopeIsActive(scope) || !scopeHandlesMotion(m) {
		return r, false
	}
	targets := r.scopeTargets(scope)
	if len(targets) == 0 {
		return r, false
	}
	index := m.Apply(Window{Cursor: r.clampScopeIndex(len(targets)), Total: len(targets), Height: 1}).Window.Cursor
	return r.selectScopeTarget(targets, index), true
}

func (r Region) restoreScope() Region {
	if scope := r.currentScope(r.AvailableScopes()); r.scopeIsActive(scope) {
		return r.selectScopeTarget(r.scopeTargets(scope), r.navigationScopes.index)
	}
	return r
}

func (r Region) retainScope(fresh Region) Region {
	if scope := fresh.configuredScope(r.navigationScopes.active, fresh.AvailableScopes()); scope.ID != "" {
		fresh.navigationScopes.active = scope.ID
		fresh.navigationScopes.index = r.navigationScopes.index
		fresh = fresh.restoreScope()
	}
	return fresh
}

// Facts reports the available views and active navigation scope.
func (r Region) Facts() Map {
	scopes := r.AvailableScopes()
	scope := r.currentScope(scopes)
	active := r.scopeIsActive(scope)
	var index, count int
	var followable bool
	if active {
		var target ScopeTarget
		target, index, count = r.scopeSelection(scope)
		followable = target.Followable()
	} else {
		switch scope.kind() {
		case "items":
			count = r.nav.VisibleItems().Len()
		case "lines":
			if r.markdown != "" {
				count = strings.Count(r.markdown, "\n") + 1
			}
		}
	}
	facts := Map{
		"outlineFocused": r.nav.outline != nil && !r.nav.outline.FocusRef().IsZero(),
		"drawerKind":     r.drawerKind(),
		"hasViews":       len(r.AvailableViews()) > 1,
		"cardPaging":     r.CardPagingEnabled(),
		"authoredBlocks": Args(r.viewParams).Bool("authoredBlocks", false),
		"presenting":     Args(r.viewParams).Bool("presenting", false),
		"scope":          scope.ID, "hasScopes": len(scopes) > 1, "scopeActive": active,
		"scopeFollowable": followable, "scopeIndex": index, "scopeCount": count,
	}
	if r.HasViewTrait(ViewTraitGrid) {
		for key, value := range r.GridGeometry().Facts(r.nav.Window().Cursor) {
			facts[key] = value
		}
	}
	for key, value := range r.dotFacts() {
		facts[key] = value
	}
	return facts
}

func (r Region) viewScopeCapabilities() []Capability {
	var caps []Capability
	if len(r.AvailableViews()) > 1 {
		caps = append(caps, r.collectionCapability("view.cycle", "cycle view", Region.cycleView))
	}
	if len(r.AvailableScopes()) > 1 {
		caps = append(caps, r.collectionCapability("scope.cycle", "cycle navigation scope", func(cur Region, args Args) Region {
			return cur.CycleScope(args.Int("dir", 1))
		}))
	}
	return caps
}

// BindingKinds exposes the Region bindings in every region's binding path.
func (r Region) BindingKinds() []string {
	kind := r.NounKind()
	if kind == "region" {
		return []string{kind}
	}
	return []string{kind, "region"}
}

func (r Region) scopeMotionCapabilities() []Capability {
	if !r.HasActiveScope() {
		return nil
	}
	return []Capability{
		r.motionCapability("list.down", "next target", DirDown, UnitItem),
		r.motionCapability("list.up", "previous target", DirUp, UnitItem),
		r.motionCapability("list.top", "first target", DirTop, UnitEdge),
		r.motionCapability("list.bottom", "last target", DirBottom, UnitEdge),
	}
}
