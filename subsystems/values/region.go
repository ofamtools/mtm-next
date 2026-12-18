package values

import (
	"maps"
	"slices"
)

// RegionKind classifies the interactive view hosted in a Region.
type RegionKind string

const (
	RegionList     RegionKind = "list"
	RegionDetail   RegionKind = "detail"
	RegionNav      RegionKind = "nav"
	RegionTerminal RegionKind = "terminal"
	RegionMarkdown RegionKind = "markdown"
	RegionForm     RegionKind = "form"
)

// RegionSpec is the plain input DTO handed to NewRegion.
type RegionSpec struct {
	ID         string
	Title      string
	Kind       RegionKind
	ViewKeys   []string
	Mode       string
	BaseMode   string
	BaseModes  []string // further inherited modes after BaseMode
	HeightPct  int      // share of a stacked column; 0 shares the rest
	Source     SourceConfig
	Projection CollectionProjection
	ViewParams Map
	ViewKey    string // adapter key in ViewRegistry ("table", "tree", "grouped", "show", "edit", "screen", "cards", "markdown")
	ViewTraits ViewTraits
	Follows    string // optional sibling Region ID (derives from sibling.Selected())
	FollowMode string // "" follows at once; FollowDebounced previews the selected noun's records after a pause
	Decorators []string
	Columns    []string
	Nav        Nav
	Markdown   string // static or loaded markdown content
	PaneID     string // for RegionTerminal

	NonFocusable bool
	InnerTabs    bool
	QueryScope   string
	ScopeView    string
	ScopeViews   map[string]string
	ScopeKind    string
	ScopeKinds   []string
	TabTarget    string
	TabReturn    string
	TrailField   string
	ItemMode     string
	Input        *TextInput
	FilterSubmit Command
	Loading      bool
	LoadingLabel string

	Fit             *RegionFit
	CollapseGuard   RegionGuard
	CollapseWarning string
	CompactParams   Map

	Scopes                 []ScopeConfig
	TemplateViewKeys       []string
	TemplateScopes         []ScopeConfig
	TemplateNavigation     func(Record) TemplateNavigation
	ContextScopes          func(ViewInput) []Ref
	DisableUniversalViews  bool
	DisableUniversalScopes bool
}

// Region is one interactive surface inside a Page (owns its own Cursor, Filter, and per-route Cache).
type Region struct {
	gridWidth      int
	gridColumn     int
	gridLastRef    Ref
	properties     Map
	id             string
	title          string
	kind           RegionKind
	nonFocusable   bool
	viewKeys       []string
	mode           string
	baseMode       string
	baseModes      []string
	heightPct      int
	modeOverride   string
	source         SourceConfig
	projection     CollectionProjection
	viewParams     Map
	viewUpdates    Map
	viewKey        string
	viewTraits     ViewTraits
	follows        string
	decorators     []string
	columns        []string
	nav            Nav
	query          *QueryDraft
	queryTarget    string
	formField      int
	detailTrail    []detailFrame
	containerPath  []containerStep
	containerRoot  Ref
	graph          *graphWalkState
	onSelect       func(RunState, Record) RunState
	nested         *nestedPicker
	onCommit       func(RunState, []Record, string) RunState
	composer       *SpotlightComposer
	input          *TextInput // non-nil when inline filter/text input is focused inside this Region
	markdownWindow Window
	markdown       string // static or loaded markdown content
	paneID         string // for RegionTerminal
	terminalPane   string
	terminalMode   string
	cache          map[string]RegionState // keyed by Route.Key() so scroll never bleeds across switches
	followRef      Ref
	followRev      int64
	followMode     string
	preview        PreviewSlot // the debounced preview this Region shows (see preview.go)

	hasInnerTabs       bool
	tabHost            bool   // declared innerTabs: opened tabs outlive the followed preview
	followedRoute      string // route key of the selection last previewed in a declared host
	previewRoute       string // route key of the host tab that follows the selection
	innerTabs          TabBar
	innerScope         Ref
	projectRef         Ref
	targetPanes        []Ref
	projectTargetPanes map[Ref][]Ref
	scopeKind          string
	scopeKinds         []string
	scopeView          string
	scopeViews         map[string]string
	queryScope         string
	scopedNav          map[Ref]scopedNavEntry
	scopedNavOrder     []Ref
	followedPages      map[string]followedPageEntry
	followedPagesOrder []string
	followTargets      []Ref
	tabTarget          string
	tabReturn          string
	trailField         string
	itemMode           string
	filterSubmit       Command

	loading              bool
	loadingLabel         string
	loadToken            uint64
	pendingFollowRef     Ref
	pendingFollowRev     int64
	pendingFollowTargets []Ref
	pendingFollowRoute   string
	failedFollowRef      Ref
	failedFollowRev      int64
	failedFollowRoute    string

	followQueryRevision  queryRevision
	pendingQueryRevision queryRevision

	navigationScopes regionNavigationScopes
	contextScopes    func(ViewInput) []Ref
	markdownScrolled bool

	markdownGeometry *ScrollGeometry
	paint            *PaintState
	presence         regionPresence
}

// NewRegion constructs a Region from spec.
func NewRegion(spec RegionSpec) Region {
	var input *TextInput
	if spec.Input != nil {
		copy := *spec.Input
		input = &copy
	}
	traits := spec.ViewTraits.Clone()
	if traits.IsZero() && spec.ViewParams != nil {
		traits = ViewTraitsFromMap(spec.ViewParams["viewTraits"])
	}
	return Region{
		presence:       newRegionPresence(spec),
		id:             spec.ID,
		contextScopes:  spec.ContextScopes,
		title:          spec.Title,
		kind:           spec.Kind,
		nonFocusable:   spec.NonFocusable,
		viewParams:     maps.Clone(spec.ViewParams),
		viewKey:        spec.ViewKey,
		viewTraits:     traits,
		viewKeys:       slices.Clone(spec.ViewKeys),
		mode:           spec.Mode,
		baseMode:       spec.BaseMode,
		baseModes:      slices.Clone(spec.BaseModes),
		heightPct:      spec.HeightPct,
		source:         spec.Source,
		projection:     spec.Projection,
		follows:        spec.Follows,
		followMode:     spec.FollowMode,
		decorators:     slices.Clone(spec.Decorators),
		columns:        slices.Clone(spec.Columns),
		nav:            spec.Nav,
		markdown:       spec.Markdown,
		markdownWindow: Window{Height: 20},
		paneID:         spec.PaneID,
		hasInnerTabs:   spec.InnerTabs,
		tabHost:        spec.InnerTabs,
		scopeKind:      spec.ScopeKind,
		scopeKinds:     slices.Clone(spec.ScopeKinds),
		scopeView:      spec.ScopeView,
		scopeViews:     maps.Clone(spec.ScopeViews),
		queryScope:     spec.QueryScope,
		tabTarget:      spec.TabTarget,
		tabReturn:      spec.TabReturn,
		trailField:     spec.TrailField,
		itemMode:       spec.ItemMode,
		filterSubmit:   spec.FilterSubmit,
		input:          input,
		loading:        spec.Loading,
		loadingLabel:   spec.LoadingLabel,

		navigationScopes: newRegionNavigationScopes(spec),
	}
}

func (r Region) ID() string { return r.id }
func (r Region) Title() string {
	if r.nested != nil {
		return r.nestedPath()
	}
	return r.title
}
func (r Region) Kind() RegionKind     { return r.kind }
func (r Region) Focusable() bool      { return !r.nonFocusable && !r.Collapsed() }
func (r Region) ViewParams() Map      { return maps.Clone(r.viewParams) }
func (r Region) ViewKey() string      { return r.viewKey }
func (r Region) Follows() string      { return r.follows }
func (r Region) FollowMode() string   { return r.followMode }
func (r Region) Decorators() []string { return slices.Clone(r.decorators) }
func (r Region) Columns() []string    { return slices.Clone(r.columns) }
func (r Region) FormField() int       { return r.formField }
func (r Region) Nav() Nav             { return r.nav }
func (r Region) Markdown() string     { return r.markdown }
func (r Region) PaneID() string       { return r.paneID }
func (r Region) TrailField() string   { return r.trailField }

func (r Region) MarkdownScrolled() bool { return r.markdownScrolled }

func (r Region) trailValue(field string) string {
	candidates := []func() (Record, bool){
		r.Selected,
		r.nav.VisibleItems().First,
		r.nav.Items().First,
	}
	for _, pick := range candidates {
		if rec, ok := pick(); ok {
			if val := rec.Field(field).DisplayText(); val != "" {
				return val
			}
		}
	}
	return r.nav.Items().Meta(field)
}

func (r Region) Composer() *SpotlightComposer {
	if r.composer == nil {
		return nil
	}
	composer := *r.composer
	return &composer
}

func (r Region) WithComposer(composer SpotlightComposer) Region { r.composer = &composer; return r }

// WithInput gives this region the usual inline editor.
func (r Region) WithInput(input TextInput) Region { r.input = &input; return r }

// CloseInput returns focus to the region.
func (r Region) CloseInput() Region { r.input = nil; return r }

// WithFilterChoiceResolver gives an inline filter an optional resolved choice.
// The regular filtering and selection flow applies when it finds no choice.
func (r Region) WithFilterChoiceResolver(resolve func(string) (Record, bool)) Region {
	r.nav.resolveFilterChoice = resolve
	r.nav.appendFilterChoice = false
	r.nav = r.nav.withFilter(r.nav.Filter(), true)
	return r
}

// WithFilterAppendChoiceResolver gives an inline filter an optional choice
// appended after matching rows (for example, creating a record from the typed
// filter query). Regular filtering stays intact alongside the appended option.
func (r Region) WithFilterAppendChoiceResolver(resolve func(string) (Record, bool)) Region {
	r.nav.resolveFilterChoice = resolve
	r.nav.appendFilterChoice = true
	r.nav = r.nav.withFilter(r.nav.Filter(), true)
	return r
}

// WithSelection sets the action a selection surface applies on Enter.
func (r Region) WithSelection(selectRecord func(RunState, Record) RunState) Region {
	r.onSelect = selectRecord
	return r
}

// IsPicker reports whether this region owns a picker interaction, including
// picker regions whose rows drive another region instead of being accepted.
func (r Region) IsPicker() bool {
	return r.onSelect != nil || r.onCommit != nil || isPickerMode(r.LocalMode()) || isPickerMode(r.BaseMode())
}

func isPickerMode(mode string) bool {
	switch mode {
	case "picker", "open-page", "choose-command", "invoke-command", "theme-picker", "help",
		"multi-select", "multi-select-browse", "portal-project-picker", "act-context", "act-actions":
		return true
	}
	return false
}

// ownsLeafFocus reports whether the region itself (a form editing a field or a
// picker accepting a selection) sits at the top of the focused path ahead of
// its subject record.
func (r Region) ownsLeafFocus() bool {
	return r.HasViewTrait(ViewTraitLeafFocus) || len(r.detailTrail) > 0 || r.InContainer() || r.kind == RegionForm || r.IsPicker() || r.mode == "portal-panes" || r.viewParams["multiSelect"] == true
}

// OwnsLeafFocus reports whether this region owns leaf focus ahead of its subject record.
func (r Region) OwnsLeafFocus() bool { return r.ownsLeafFocus() }

func (r Region) refresh(fresh Region) Region {
	if fresh.IsCollectionFollower() && fresh.followRef != r.followRef {
		fresh.nav, fresh.followRef, fresh.followRev = r.nav, r.followRef, r.followRev
		fresh.followQueryRevision, fresh.followTargets = r.followQueryRevision, r.followTargets
	} else if fresh.FollowMode() == FollowDebounced {
		fresh.nav = r.nav
	} else {
		fresh.nav = r.nav.refresh(fresh.nav)
	}
	if r.shouldRetainViewKey(fresh) {
		fresh.viewKey = r.viewKey
	}
	fresh.detailTrail = slices.Clone(r.detailTrail)
	if len(r.detailTrail) > 0 {
		fresh.nav = r.nav
	}
	if steps := r.activeContainerPath(); len(steps) > 0 {
		if oldRec, ok1 := r.Selected(); ok1 {
			if newRec, ok2 := fresh.Selected(); ok2 && oldRec.Ref() == newRec.Ref() {
				fresh.containerPath = slices.Clone(steps)
				fresh.containerRoot = r.containerRoot
			}
		}
	}
	fresh.graph = cloneGraphWalk(r.graph)
	if r.graph != nil && len(r.graph.history) > 0 {
		fresh.nav = r.nav
	}
	fresh.properties = CopyJSONMap(r.properties)
	if fresh.ViewKey() == r.ViewKey() && len(r.viewUpdates) > 0 {
		fresh = fresh.WithViewParams(r.viewUpdates)
	}
	fresh.gridWidth, fresh.gridColumn, fresh.gridLastRef = r.gridWidth, r.gridColumn, r.gridLastRef
	if r.input != nil {
		fresh.input = r.input
	}
	fresh.formField, fresh.onSelect = r.formField, r.onSelect
	fresh.onCommit = r.onCommit
	if fresh.mode == r.mode {
		fresh.modeOverride = r.modeOverride
	}
	fresh.query, fresh.queryTarget = r.query, r.queryTarget
	fresh.cache, fresh.preview = r.cache, r.preview
	fresh.scopedNav = r.scopedNav
	fresh.scopedNavOrder = slices.Clone(r.scopedNavOrder)
	fresh.followedPages = r.followedPages
	fresh.followedPagesOrder = slices.Clone(r.followedPagesOrder)
	fresh.markdownWindow = r.markdownWindow
	fresh.markdownScrolled = r.markdownScrolled
	if fresh.markdown == r.markdown {
		fresh.markdownGeometry = r.markdownGeometry
	} else {
		fresh.markdownGeometry = nil
	}
	fresh = fresh.normalizeMarkdown()
	fresh.terminalPane, fresh.terminalMode = r.terminalPane, r.terminalMode
	if r.paint != nil {
		cp := r.paint.Clone()
		fresh.paint = &cp
	}
	if r.HasInnerTabs() && (fresh.HasInnerTabs() || (fresh.Follows() != "" && fresh.FollowMode() == "route" && !fresh.HasFixedTabs())) {
		if fresh.HasFixedTabs() {
			fresh = r.mergeFixedTabs(fresh)
		} else {
			fresh.hasInnerTabs = true
			fresh.innerTabs, fresh.innerScope = r.InnerTabs(), r.ScopeRef()
		}
		fresh.followedRoute, fresh.previewRoute = r.followedRoute, r.previewRoute
		fresh.projectRef = r.projectRef
		fresh.targetPanes = slices.Clone(r.targetPanes)
		fresh.projectTargetPanes = maps.Clone(r.projectTargetPanes)
	}
	return r.retainScope(r.retainRuntime(fresh))
}

func (r Region) refreshRecord(prior Ref, fresh Record) Region {
	r.nav = r.nav.refreshRecord(prior, fresh)
	if !r.containerRoot.IsZero() && r.containerRoot == prior {
		r.containerRoot = fresh.Ref()
	}
	if r.HasInnerTabs() {
		r.innerTabs = r.innerTabs.refreshRecord(prior, fresh)
		if r.ScopeRef() == prior {
			r.innerScope = fresh.Ref()
		}
		if r.projectRef == prior {
			r.projectRef = fresh.Ref()
		}
		if slices.Contains(r.targetPanes, prior) {
			r.targetPanes = slices.Clone(r.targetPanes)
			for i, ref := range r.targetPanes {
				if ref == prior {
					r.targetPanes[i] = fresh.Ref()
				}
			}
		}
	}
	return r.restoreScope()
}

// Input returns the inline TextInput when one is focused inside this Region.
func (r Region) Input() (TextInput, bool) {
	if r.input == nil {
		return TextInput{}, false
	}
	return r.input.withKeyScope(r.Ref()), true
}

// CachedState returns the remembered per-route state for routeKey.
func (r Region) CachedState(routeKey string) RegionState { return r.cache[routeKey] }

// UpdateInput applies fn to the inline TextInput (no-op when none) and keeps
// the Nav filter synchronized with an inline filter input.
func (r Region) UpdateInput(fn func(TextInput) TextInput) Region {
	return r.updateInput(fn, Region.syncFilter)
}

func (r Region) updateInput(fn func(TextInput) TextInput, sync func(Region) Region) Region {
	if r.input == nil {
		return r
	}
	updated := fn(*r.input)
	r.input = &updated
	return sync(r)
}

func (r Region) syncFilter() Region {
	if r.input != nil && r.input.IsCollectionQuery() {
		r.gridLastRef = Ref{}
		r.nav = r.nav.updateQuery(r.input.Value())
	}
	return r
}

func (r Region) cycleFilterMode() Region {
	if r.input != nil {
		r.nav = r.nav.cycleFilterMode(r.input.Value())
	}
	return r
}

func (r Region) toggleSearchMode() Region {
	if r.input != nil {
		r.nav = r.nav.toggleSearchMode(r.input.Value())
	}
	return r
}

// Move applies m to this Region's Nav cursor.
func (r Region) Move(m Motion) Region {
	return r.move(m, false)
}

func (r Region) move(m Motion, wrapAtEdge bool) Region {
	if r.viewParams["edgeWrap"] == false {
		wrapAtEdge = false
	}
	if scopeHandlesMotion(m) && r.HasActiveScope() {
		if moved, ok := r.moveInScope(m); ok {
			return moved
		}
	}
	if r.kind == RegionMarkdown {
		return r.moveMarkdown(m)
	}
	r.nav, _ = r.nav.applyMotion(m, wrapAtEdge)
	return r
}

// NextPage turns this Region's list to its next page.
func (r Region) NextPage() (Region, error) { return r.turnPage(r.nav.NextPage()) }

// PrevPage turns this Region's list to its previous page.
func (r Region) PrevPage() (Region, error) { return r.turnPage(r.nav.PrevPage()) }

// GoToPage turns this Region's list to page number (size rows to a page
// when given).
func (r Region) GoToPage(number int, size ...int) (Region, error) {
	return r.turnPage(r.nav.GoToPage(number, size...))
}

func (r Region) turnPage(nav Nav, err error) (Region, error) {
	if err == nil {
		r.nav = nav
	}
	return r, err
}

// pageCapability builds one list paging Capability bound to this Region.
func (r Region) pageCapability(name, hint string, turn func(Region, Args) (Region, error)) Capability {
	id := r.id
	return Capability{
		Name:  name,
		Hint:  hint,
		Owner: r.Ref(),
		Apply: func(rs RunState, a Args) RunState {
			var failed error
			screen := rs.Screen().UpdateRegion(id, func(cur Region) Region {
				next, err := turn(cur, a)
				failed = err
				return next
			})
			if failed != nil {
				return rs.Fail(failed)
			}
			return rs.WithScreen(screen)
		},
	}
}

// pageCapabilities returns the paging actions valid now: list.nextPage and
// list.prevPage only when the items have such a page.
func (r Region) pageCapabilities() []Capability {
	var caps []Capability
	if r.nav.HasNextPage() {
		caps = append(caps, r.pageCapability("list.nextPage", "next page", func(cur Region, _ Args) (Region, error) { return cur.NextPage() }))
	}
	if r.nav.HasPrevPage() {
		caps = append(caps, r.pageCapability("list.prevPage", "previous page", func(cur Region, _ Args) (Region, error) { return cur.PrevPage() }))
	}
	return append(caps, r.pageCapability("list.goToPage", "go to page", func(cur Region, a Args) (Region, error) {
		return cur.GoToPage(a.Int("page", 1), a.Int("size", 0))
	}))
}

// OpenFilter opens the inline filter input bound to this Region.
func (r Region) OpenFilter() Region { return r.openQuery(false) }

func (r Region) openQuery(search bool) Region {
	return r.openQueryInput(search, false)
}

func (r Region) openQueryInput(search, unified bool) Region {
	r.nav = r.nav.openQuery(search)
	id := r.id
	in := NewTextInput(id+".filter", "/", r.nav.queryText(), "insert",
		func(st RunState, val string) RunState {
			var submit bool
			st = st.WithScreen(st.Screen().UpdateRegion(id, func(cur Region) Region {
				submit = !cur.nav.Searching()
				cur.nav = cur.nav.acceptQuery(val)
				return cur.CloseInput()
			}))
			if submit && r.filterSubmit.Verb != "" && st.Screen().Top().Z() == 0 {
				return st.Invoke(r.filterSubmit)
			}
			return st
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(id, Region.CancelFilter))
		},
	)
	in = in.forCollectionQuery()
	if unified {
		in = in.forUnifiedFilter(r.nav.hasQuerySource())
	}
	return r.WithInput(in)
}

// AcceptFilter commits query as the filter and closes the inline input.
func (r Region) AcceptFilter(query string) Region {
	r.gridLastRef = Ref{}
	r.nav = r.nav.acceptFilter(query)
	return r.CloseInput()
}

// CancelFilter restores the saved query and closes the inline input.
func (r Region) CancelFilter() Region {
	r.nav = r.nav.cancelQuery()
	return r.CloseInput()
}

func (r Region) openCollectionInput(label, initial string, apply func(Nav, string) Nav) Region {
	id := r.id
	in := NewTextInput(id+"/collection-input", label, initial, "insert",
		func(rs RunState, text string) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
				cur.nav = apply(cur.nav, text)
				return cur.CloseInput()
			}))
		},
		func(rs RunState) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, Region.CloseInput))
		},
	)
	return r.WithInput(in)
}

func (r Region) collectionCapability(name, hint string, apply func(Region, Args) Region) Capability {
	id := r.id
	return Capability{
		Name: name, Hint: hint, Owner: r.Ref(),
		Apply: func(rs RunState, args Args) RunState {
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
				return apply(cur, args)
			}))
		},
	}
}

func (r Region) navCapability(name, hint string, apply func(Nav) Nav) Capability {
	return r.collectionCapability(name, hint, func(cur Region, _ Args) Region {
		cur.nav = apply(cur.nav)
		return cur
	})
}

func (r Region) filterCollection(args Args, keepGroups bool) Region {
	r.nav.keepFilterGroups = keepGroups
	if _, given := args["query"]; given {
		return r.AcceptFilter(args.String("query", ""))
	}
	if !args.Bool("unified", false) {
		return r.OpenFilter()
	}
	return r.openQueryInput(false, true)
}

func (r Region) filterCapability() Capability {
	return Capability{Name: "list.filter", Hint: "filter", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
		screen := rs.Screen()
		page, _ := screen.Top().Page().FocusedLeaf()
		settings := page.Settings()
		keepGroups := settings == nil || settings.Bool("list.filterSegmentedKeepSections", true)
		if target := args.String("region", ""); target != "" {
			id := page.Route().Key() + "/" + target
			if _, ok := page.RegionByID(id); ok {
				next := screen.updateContainingPage(id, func(p Page) Page { return p.Focus(id) })
				return rs.WithScreen(next.UpdateRegion(id, func(cur Region) Region { return cur.filterCollection(args, keepGroups) }))
			}
		}
		return rs.WithScreen(screen.UpdateRegion(r.ID(), func(cur Region) Region { return cur.filterCollection(args, keepGroups) }))
	}}
}

func (r Region) searchCollection(args Args) Region {
	if query, given := args["query"].(string); given {
		r.nav = r.nav.Search(query)
		return r
	}
	return r.openQuery(true)
}

func (r Region) groupCollection(args Args) Region {
	if field, given := args["field"].(string); given {
		r.nav = r.nav.GroupBy(field)
	} else {
		r.nav = r.nav.cycleGroup()
	}
	return r
}

func (r Region) sortCollection(args Args) Region {
	desc := args.Bool("desc", false)
	switch field, given := args["field"].(string); {
	case given:
		r.nav = r.nav.SortBy(field, desc)
	case args.Bool("toggle", false) && r.nav.SortField() != "":
		r.nav = r.nav.ReverseSort()
	default:
		return r.openCollectionInput("Sort by", r.nav.SortField(), func(nav Nav, field string) Nav {
			return nav.SortBy(field, desc)
		})
	}
	return r
}

func (r Region) collectionCapabilities() []Capability {
	caps := []Capability{
		r.collectionCapability("list.setMode", "set mode", func(cur Region, args Args) Region {
			cur.modeOverride = args.String("mode", "")
			return cur
		}),
		r.filterCapability(),
		{Name: "collection.toggleFilterSetting", Hint: "toggle filter setting", Owner: r.Ref(), Apply: r.toggleFilterSetting},
		{Name: "collection.openQuery", Hint: "edit collection query", Owner: r.Ref(), Apply: r.openCollectionQuery},
		{Name: "list.clearFilter", Hint: "clear filters", Owner: r.Ref(), Apply: r.clearCollectionFilter},
		{Name: "list.clearQuery", Hint: "clear query", Owner: r.Ref(), Apply: r.clearCollectionQuery},
		r.collectionCapability("list.search", "search", Region.searchCollection),
		r.navCapability("list.nextMatch", "next match", Nav.NextMatch),
		r.navCapability("list.prevMatch", "previous match", Nav.PrevMatch),
		r.navCapability("list.clearSearch", "clear search", Nav.ClearSearch),
		r.collectionCapability("list.groupBy", "group by property", Region.groupCollection),
		r.navCapability("list.clearGroup", "clear grouping", Nav.ClearGroup),
		r.collectionCapability("list.sortBy", "sort by property", Region.sortCollection),
		r.navCapability("list.reverseSort", "reverse sort", Nav.ReverseSort),
	}
	if len(r.nav.defaultRules) > 0 || len(r.nav.presetLinks) > 0 {
		caps = append(caps, r.navCapability("list.toggleDefaultFilter", "toggle default filter", Nav.ToggleDefaultFilter))
	}
	return caps
}

func (r Region) NounKind() string {
	switch r.kind {
	case RegionList, RegionNav:
		return "list"
	case RegionTerminal:
		return "terminal"
	case RegionForm:
		return "form"
	default:
		return "region"
	}
}

func (r Region) LocalMode() string {
	if r.query != nil {
		return r.mode + r.query.modeSuffix()
	}
	if r.kind == RegionTerminal {
		return r.terminalLocalMode()
	}
	if r.HasViewTrait(ViewTraitPaint) && r.paint != nil {
		if r.paint.PaletteOpen {
			return PaintPaletteMode
		}
		if r.paint.TextMode {
			return PaintTextMode
		}
	}
	if r.modeOverride != "" {
		return r.modeOverride
	}
	if traits := r.ActiveViewTraits(); traits.DefaultMode != "" && (r.mode == "" || r.mode == "browse") {
		return traits.DefaultMode
	}
	if r.mode != "" {
		return r.mode
	}
	return "browse"
}

// PaintState returns this region's local paint tool state (or defaults).
func (r Region) PaintState() PaintState {
	if r.paint == nil {
		return DefaultPaintState()
	}
	return r.paint.Clone()
}

// WithPaintState stores an immutable copy of state on this region.
func (r Region) WithPaintState(state PaintState) Region {
	cp := state.Clone()
	r.paint = &cp
	return r
}

// UpdatePaintState transforms this region's paint tool state.
func (r Region) UpdatePaintState(fn func(PaintState) PaintState) Region {
	return r.WithPaintState(fn(r.PaintState()))
}

// BaseMode returns the optional mode providing inherited region bindings.
func (r Region) BaseMode() string {
	if r.query != nil {
		return r.mode
	}
	if traits := r.ActiveViewTraits(); traits.BaseMode != "" && (r.mode == "" || r.mode == "browse") && r.baseMode == "" {
		return traits.BaseMode
	}
	return r.baseMode
}

func (r Region) Ref() Ref { return runtimeRef(r.properties, r.NounKind(), r.id) }

// Selected returns the focused Record inside this Region (for list/nav regions).
func (r Region) Selected() (Record, bool) {
	if r.HasViewTrait(ViewTraitRelationGraph) && r.graph != nil && r.graph.focusedRecord != nil {
		rec := *r.graph.focusedRecord
		if r.itemMode != "" {
			rec = rec.InMode(r.itemMode)
		}
		return rec, true
	}
	rec, ok := r.nav.Selected()
	if ok && r.itemMode != "" {
		rec = rec.InMode(r.itemMode)
	}
	return rec, ok
}

// motionCapability builds one list motion Capability bound to this Region.
func (r Region) motionCapability(name, hint string, dir Dir, unit Unit) Capability {
	id := r.id
	return Capability{
		Name:  name,
		Hint:  hint,
		Owner: r.Ref(),
		Apply: func(rs RunState, a Args) RunState {
			m := Motion{Direction: dir, Unit: unit, Count: a.Int("count", 1)}
			wrapAtEdge := false
			if unit == UnitItem && (dir == DirDown || dir == DirUp) {
				settings := rs.Screen().Top().Page().Settings()
				wrapAtEdge = settings == nil || settings.Bool("list.wrapAtEdge", true)
			}
			return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
				wrap := wrapAtEdge
				if cur.viewParams["edgeWrap"] == false {
					wrap = false
				}
				return cur.move(m, wrap)
			}))
		},
	}
}

// Capabilities returns the actions available in this region’s current state.
func (r Region) Capabilities() []Capability {
	return append(r.interactionCapabilities(), r.viewScopeCapabilities()...)
}

func (r Region) interactionCapabilities() []Capability {
	if r.query != nil {
		return r.queryCapabilities()
	}
	if r.kind == RegionTerminal {
		return r.terminalCapabilities()
	}
	if r.kind == RegionForm {
		return r.formCapabilities()
	}
	if r.HasViewTrait(ViewTraitDetails) || len(r.detailTrail) > 0 || r.InContainer() {
		return append(r.detailCapabilities(), r.scopeMotionCapabilities()...)
	}
	if r.HasViewTrait(ViewTraitRelationGraph) {
		return r.graphCapabilities()
	}
	caps := r.innerTabCapabilities()
	if r.kind == RegionMarkdown {
		if r.input == nil {
			caps = append(caps, r.inputCapability())
		}
		return append(append(caps, r.collectionCapabilities()...), r.markdownCapabilities()...)
	}
	if r.kind != RegionList && r.kind != RegionNav {
		if r.kind == RegionDetail && r.input == nil {
			caps = append(caps, r.inputCapability())
		}
		return caps
	}
	caps = append(caps, r.gridCapabilities()...)
	caps = append(caps, r.selectionCapabilities()...)
	caps = append(caps, r.nestedCapabilities()...)
	caps = append(caps, r.activityCapabilities()...)
	caps = append(caps, r.panesCapabilities()...)
	if r.viewParams["multiSelect"] == true || r.mode == "portal-panes" {
		caps = append(caps, r.multiSelectCapabilities()...)
	}
	caps = append(caps, r.markedCapability())
	caps = append(caps,
		r.motionCapability("list.down", "down", DirDown, UnitItem),
		r.motionCapability("list.up", "up", DirUp, UnitItem),
	)
	caps = append(caps, r.pageCapabilities()...)
	caps = append(caps,
		r.motionCapability("list.top", "top", DirTop, UnitEdge),
		r.motionCapability("list.bottom", "bottom", DirBottom, UnitEdge),
	)
	caps = append(caps, r.collectionCapabilities()...)
	if r.CardPagingEnabled() {
		caps = append(caps, r.cardPageCapabilities()...)
	}
	if record, ok := r.Selected(); ok {
		if depthControl, _ := record.Field("depthControl").AsBool(); depthControl {
			caps = append(caps, r.collectionCapability("collection.sectionDepth", "adjust section depth", Region.adjustSectionDepth))
		}
	}
	if r.nav.HasSections() {
		caps = append(caps, r.collectionCapability("collection.sectionPage", "turn section page", Region.adjustSectionPage))
	}
	if r.Nav().CanToggleGroup() {
		caps = append(caps, r.collectionCapability("list.toggleGroup", "toggle group", func(cur Region, args Args) Region {
			cur.nav = cur.nav.ToggleGroup(args.String("label", ""))
			return cur
		}))
	}
	if r.Nav().CanCollapseGroup() {
		caps = append(caps, r.navCapability("list.collapseGroup", "collapse group", Nav.CollapseGroup))
	}
	if r.Nav().HasCollapsedGroups() {
		caps = append(caps, r.navCapability("list.expandGroups", "expand groups", Nav.ExpandGroups))
	}
	caps = append(caps, r.motionCapabilities()...)
	caps = append(caps, r.findCapabilities()...)
	caps = append(caps, r.horizontalCapabilities()...)
	if r.nav.outline != nil {
		caps = append(caps, r.outlineCapabilities()...)
	}
	if r.input == nil {
		caps = append(caps, r.inputCapability())
	}
	return caps
}

// WithViewParams returns a region with updated presentation inputs.
func (r Region) WithViewParams(params Map) Region {
	next := Map{}
	maps.Copy(next, r.viewUpdates)
	maps.Copy(next, params)
	r.viewUpdates = next
	r.viewParams = r.ViewParams()
	if r.viewParams == nil {
		r.viewParams = Map{}
	}
	maps.Copy(r.viewParams, next)
	if raw, ok := next["viewTraits"]; ok {
		r.viewTraits = ViewTraitsFromMap(raw)
	}
	return r
}

func (r Region) activeRecordKind() string {
	if r.graph != nil && r.graph.focusedRecord != nil {
		return r.graph.focusedRecord.Kind()
	}
	if rec, ok := r.nav.Selected(); ok {
		return rec.Kind()
	}
	return ""
}

// ActiveViewTraits returns the resolved interaction traits for this Region's
// current view or active composed template variant.
func (r Region) ActiveViewTraits() ViewTraits {
	if r.viewKey == "composition" {
		if kind := r.activeRecordKind(); kind != "" && len(r.viewTraits.ByKind) > 0 {
			if variant, ok := r.viewTraits.ByKind[kind]; ok {
				return variant.Clone()
			}
		}
		return r.viewTraits.Clone()
	}
	traits := DefaultViewTraits(r.viewKey)
	if !r.viewTraits.IsZero() && slices.Contains(r.viewTraits.LeafViews, r.viewKey) {
		traits = traits.Merge(r.viewTraits)
	}
	return traits
}

// HasViewTrait reports whether this Region's active view or composed template provides trait.
func (r Region) HasViewTrait(trait ViewTrait) bool { return r.ActiveViewTraits().Has(trait) }

// ActiveInteractiveViews returns the interactive leaf view keys exposed by this
// Region's current view or active composed template.
func (r Region) ActiveInteractiveViews() []string {
	return slices.Clone(r.ActiveViewTraits().LeafViews)
}
