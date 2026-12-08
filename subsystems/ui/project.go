package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Projector compiles a Screen into a ViewTree through the view registry.
type Projector struct {
	views    *ViewRegistry
	settings values.SettingsReader
}

// NewProjector returns a Projector drawing with views and settings.
func NewProjector(views *ViewRegistry, settings values.SettingsReader) *Projector {
	return &Projector{views: views, settings: settingsOrDefault(settings)}
}

// projection accumulates the focus target and warnings while compiling.
type projection struct {
	focusID  string
	warnings []string
}

func (p *projection) focus(id string) { p.focusID = id }

func (p *projection) warn(err error) { p.warnings = append(p.warnings, err.Error()) }

func (p *projection) tree(root ochazukeui.ViewNode, screen values.Screen) viewtree.ViewTree {
	chain := projectContext(screen, root, p.focusID)
	warnings := append(p.warnings, screen.Top().Page().Warnings()...)
	return viewtree.New(root, p.focusID, chain, warnings, screen)
}

// Project compiles every Z layer (Z=0 the active tab, Z>=1 isolating
// overlays), then the chord bar and the toasts, outside the Z order and last.
func (p *Projector) Project(screen values.Screen) viewtree.ViewTree {
	var acc projection
	var kids []ochazukeui.ViewNode
	hasOverlay := false
	// Each layer resets the focus, so the highest Z ends up owning it.
	for _, layer := range screen.Layers() {
		if layer.Z() > 0 {
			hasOverlay = true
		}
		acc.focus("")
		kids = append(kids, p.layerNode(screen, layer, &acc))
	}
	if !screen.Chord().Idle() {
		kids = append(kids, chordBar(screen.Chord(), screen.Size()))
	}
	if toasts := screen.Notifications(); len(toasts) > 0 {
		kids = append(kids, p.toastStack(toasts, hasOverlay))
	}
	root := ochazukeui.ViewNode{ID: "screen", Kind: ochazukeui.KindVStack, Scope: "screen", Ref: coreRef(screen.Ref()), Children: kids}
	return acc.tree(root, screen)
}

func projectContext(screen values.Screen, root ochazukeui.ViewNode, focusID string) []core.ContextFrame {
	projected := ochazukeui.ContextChain(root, focusID, map[string]any{"z": screen.Top().Z(), "theme": screen.Theme()})
	path := screen.ResponderPath(nil)
	chain := make([]core.ContextFrame, 0, len(path))
	for _, responder := range path {
		chain = append(chain, responderFrame(responder, projected))
	}
	return chain
}

func responderFrame(responder values.Capable, projected []core.ContextFrame) core.ContextFrame {
	ref := coreRef(responder.Ref())
	scope := responder.NounKind()
	for _, frame := range projected {
		if frame.Scope == scope && (frame.Subject == nil || *frame.Subject == *ref) {
			frame.Subject = ref
			return frame
		}
	}
	frame := core.ContextFrame{Scope: scope, Subject: ref}
	if instance, ok := responder.(values.Instance); ok {
		frame.Label = instance.Title()
	}
	if _, screen := responder.(values.Screen); screen {
		frame.NodeID = "screen"
	}
	return frame
}

const (
	defaultModalWidthPct    = 70
	defaultModalHeightPct   = 70
	minModalPct             = 20
	maxModalPct             = 100
	wideOverlayWidthPct     = 70
	mediumOverlayWidthPct   = 80
	mediumOverlayMaxWidth   = 140
	narrowOverlayWidthPct   = 92
	narrowOverlayMaxWidth   = 90
	compactOverlayWidthPct  = 60
	defaultOverlayHeightPct = 82
	compactOverlayMaxRows   = 6
	narrowThreePaneMaxWidth = 96
	narrowThreePaneLeftPct  = 35
)

func clampModalPct(v, fallback int) int {
	if v <= 0 {
		return fallback
	}
	return min(max(v, minModalPct), maxModalPct)
}

func overlayWidthPct(screenW int) int {
	switch {
	case screenW > 0 && screenW <= narrowOverlayMaxWidth:
		return narrowOverlayWidthPct
	case screenW > narrowOverlayMaxWidth && screenW <= mediumOverlayMaxWidth:
		return mediumOverlayWidthPct
	default:
		return wideOverlayWidthPct
	}
}

func isCompactOverlay(lp values.Page) bool {
	regions := lp.Regions()
	if len(regions) != 1 {
		return false
	}
	r := regions[0]
	if r.Kind() != values.RegionList || r.ViewKey() != "picker" || r.Nav().Filter().Active() {
		return false
	}
	if _, hasInput := r.Input(); hasInput {
		return false
	}
	return r.Nav().Items().Len() <= compactOverlayMaxRows
}

func (p *Projector) layerNode(screen values.Screen, layer values.Layer, acc *projection) ochazukeui.ViewNode {
	z, lp := layer.Z(), layer.Page()
	prefix := values.LayerNodePrefix(z)
	inOverlay := z > 0 && len(lp.Regions()) == 1
	screenW := screen.Size().Width
	screenH := screen.Size().Height
	fixedModal := p.settings.Bool("modal.fixedSize", true)
	compact := z > 0 && !fixedModal && isCompactOverlay(lp)
	var widthPct int
	if fixedModal {
		widthPct = clampModalPct(p.settings.Int("modal.widthPct", defaultModalWidthPct), defaultModalWidthPct)
	} else {
		widthPct = overlayWidthPct(screenW)
		if compact && screenW > narrowOverlayMaxWidth {
			widthPct = min(widthPct, compactOverlayWidthPct)
		}
	}
	availW := screenW
	if availW > 0 && z > 0 {
		availW = max(min(availW, 24), availW*widthPct/100)
		availW = max(1, availW-4)
	}
	page := p.pageNode(screen, lp, prefix, z, inOverlay, true, availW, acc)
	if z == 0 {
		header := []ochazukeui.ViewNode{tabStrip(screen.Tabs(), "tabs", false)}
		if trail, ok := trailNode(screen, layer); ok {
			header = append(header, trail)
		}
		page.Children = append(header, page.Children...)
		return page
	}
	overlayProps := map[string]any{"widthPct": widthPct}
	if fixedModal {
		overlayProps["heightPct"] = clampModalPct(p.settings.Int("modal.heightPct", defaultModalHeightPct), defaultModalHeightPct)
	} else if compact {
		if screenH >= 10 {
			page.Box.MaxH = screenH - 6
		} else if screenH >= 6 {
			page.Box.MaxH = screenH - 4
		}
	} else {
		overlayProps["heightPct"] = defaultOverlayHeightPct
	}
	return ochazukeui.ViewNode{
		ID: fmt.Sprintf("z%d", z), Kind: ochazukeui.KindOverlay, Title: lp.Title(), Border: true,
		Props:    overlayProps,
		Facts:    map[string]any{"isolate": true, "z": z},
		Children: []ochazukeui.ViewNode{page}, Badges: page.Badges,
	}
}

func tabStrip(tabs values.TabBar, id string, inner bool) ochazukeui.ViewNode {
	pages := tabs.Pages()
	facts := map[string]any{"active": tabs.Active(), "tabs": len(pages)}
	if inner {
		runs := make([]ochazukeui.InlineRun, 0, len(pages))
		for i, page := range pages {
			label, tone := page.TabTitle(), "muted"
			if i == tabs.Active() {
				label, tone = label+" *", "accent"
			}
			label = "[" + label + "]"
			if i > 0 {
				label = "  " + label
			}
			runs = append(runs, ochazukeui.InlineRun{Text: label, Tone: tone})
		}
		return ochazukeui.ViewNode{
			ID: id, Kind: ochazukeui.KindText, Box: layout.Constraints{FixedH: 1},
			Props: map[string]any{"runs": runs}, Facts: facts,
		}
	}
	kids := make([]ochazukeui.ViewNode, 0, len(pages)+1)
	for i, page := range pages {
		label, tone := page.Title(), "muted"
		active := i == tabs.Active()
		if active {
			label, tone = "["+label+"]", "accent"
		}
		tab := textNode(fmt.Sprintf("%s/%d", id, i), label, tone)
		tab.Box = layout.Constraints{FixedW: len([]rune(label)), FixedH: 1}
		tab.Facts = map[string]any{"active": active}
		kids = append(kids, tab)
	}
	kids = append(kids, ochazukeui.ViewNode{ID: id + "/spacer", Kind: ochazukeui.KindText, Box: layout.Constraints{Flex: 1, FixedH: 1}})
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: kids,
		Facts: facts,
	}
}

// trailNode draws the breadcrumbs of the base layer (its own focus, not the top's).
// It suppresses a redundant single-segment breadcrumb that repeats the active tab
// (or active tab + panel title) so single-tab views do not repeat the title three times.
func trailNode(screen values.Screen, layer values.Layer) (ochazukeui.ViewNode, bool) {
	lp := layer.Page()
	crumbs := values.NewScreen(lp, screen.Theme(), screen.Size()).Trail()
	labels := make([]string, len(crumbs))
	for i, c := range crumbs {
		labels[i] = c.Label
	}
	labels = cleanTrail(labels)
	if len(labels) == 0 {
		return ochazukeui.ViewNode{}, false
	}
	if len(labels) == 1 && redundantSingleTrail(screen, lp, labels[0]) {
		return ochazukeui.ViewNode{}, false
	}
	n := textNode("trail", strings.Join(labels, " › "), "muted")
	n.Box = layout.Constraints{FixedH: 1}
	return n, true
}

func redundantSingleTrail(screen values.Screen, lp values.Page, label string) bool {
	tabTitle := strings.TrimSpace(lp.Title())
	if pages := screen.Tabs().Pages(); len(pages) > 0 {
		active := screen.Tabs().Active()
		if active >= 0 && active < len(pages) {
			tabTitle = strings.TrimSpace(pages[active].Title())
		}
	}
	if !strings.EqualFold(label, tabTitle) {
		return false
	}
	if len(screen.Tabs().Pages()) <= 1 {
		return true
	}
	if region, ok := lp.FocusedRegion(); ok && strings.EqualFold(label, strings.TrimSpace(region.Title())) {
		return true
	}
	if regions := lp.Regions(); len(regions) > 0 && strings.EqualFold(label, strings.TrimSpace(regions[0].Title())) {
		return true
	}
	return false
}

func (p *Projector) pageNode(screen values.Screen, page values.Page, prefix string, z int, bare, active bool, availW int, acc *projection) ochazukeui.ViewNode {
	regions := page.Regions()
	visibleRegions, narrowThreePane := p.narrowThreePaneRegions(page, regions, availW)
	regionWidths := p.estimateRegionWidths(page, visibleRegions, availW, narrowThreePane)
	projected := make([]ochazukeui.ViewNode, 0, len(visibleRegions))
	for i, r := range visibleRegions {
		innerW := regionWidths[i]
		if !bare && innerW > 0 && r.ViewStyle() != "compact" {
			innerW = max(1, innerW-4)
		}
		rp := RegionProjector{projector: p, page: page, screen: screen, prefix: prefix, z: z, bare: bare, active: active, regionW: innerW, output: acc}
		projected = append(projected, rp.Project(r))
	}
	body := ochazukeui.ViewNode{ID: prefix + "regions", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}, Children: projected}
	switch {
	case narrowThreePane:
		body.Kind = ochazukeui.KindSplit
		body.Ratio = float64(narrowThreePaneLeftPct) / 100
		body.Gap = 1
	case page.Layout() == "three-pane":
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
		if len(projected) >= 2 {
			ratio := max(1, min(p.splitRatio(page, 20), 99))
			rest := len(projected) - 1
			projected[0].Box.Flex = ratio * rest
			for i := 1; i < len(projected); i++ {
				projected[i].Box.Flex = 100 - ratio
			}
		}
	case page.Layout() == "columns":
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
	case page.Layout() == "" && len(visibleRegions) == 2:
		body.Kind = ochazukeui.KindSplit
		body.Ratio = float64(p.splitRatio(page, 55)) / 100
		body.Gap = 1
	}
	var badges []ochazukeui.Badge
	if bare && len(projected) == 1 {
		badges = projected[0].Badges
	}
	return ochazukeui.ViewNode{
		ID: prefix + "page", Kind: ochazukeui.KindVStack, Scope: "page", Title: page.Title(),
		Box:      layout.Constraints{Flex: 1},
		Ref:      &core.Ref{Kind: "ui.page", ID: page.ID()},
		Facts:    map[string]any{"route": page.Route().Key()},
		Children: []ochazukeui.ViewNode{body}, Badges: badges,
	}
}

func (p *Projector) narrowThreePaneRegions(page values.Page, regions []values.Region, availW int) ([]values.Region, bool) {
	if page.Layout() != "three-pane" || len(regions) != 3 {
		return regions, false
	}
	if availW <= 0 || availW >= narrowThreePaneMaxWidth {
		return regions, false
	}
	if !p.settings.Bool("layout.adaptiveNarrow", true) {
		return regions, false
	}
	if focused, ok := page.FocusedRegion(); ok && focused.ID() == regions[2].ID() {
		return regions[1:3], true
	}
	return regions[0:2], true
}

func (p *Projector) splitRatio(page values.Page, fallback int) int {
	ratio := fallback
	if key := page.SplitRatioSetting(); key != "" {
		ratio = p.settings.Int(key, fallback)
	}
	if limit := page.SplitRatioMax(); limit > 0 {
		ratio = max(1, min(ratio, limit))
	}
	return ratio
}

func (p *Projector) estimateRegionWidths(page values.Page, regions []values.Region, availW int, narrowThreePane bool) []int {
	widths := make([]int, len(regions))
	if availW <= 0 || len(regions) == 0 {
		return widths
	}
	switch {
	case narrowThreePane && len(regions) == 2:
		ratio := float64(narrowThreePaneLeftPct) / 100
		free := max(0, availW-1)
		w0 := int(float64(free) * ratio)
		widths[0] = w0
		widths[1] = max(0, free-w0)
	case page.Layout() == "three-pane" && len(regions) >= 2:
		ratio := max(1, min(p.splitRatio(page, 20), 99))
		rest := len(regions) - 1
		free := max(0, availW-(len(regions)-1))
		totalFlex := 100 * rest
		widths[0] = free * (ratio * rest) / totalFlex
		for i := 1; i < len(regions); i++ {
			widths[i] = free * (100 - ratio) / totalFlex
		}
	case page.Layout() == "columns":
		free := max(0, availW-(len(regions)-1))
		colW := free / len(regions)
		for i := range regions {
			widths[i] = colW
		}
	case page.Layout() == "" && len(regions) == 2:
		ratio := float64(p.splitRatio(page, 55)) / 100
		free := max(0, availW-1)
		w0 := int(float64(free) * ratio)
		widths[0] = w0
		widths[1] = max(0, free-w0)
	default:
		for i := range regions {
			widths[i] = availW
		}
	}
	return widths
}

// RegionProjector draws a page's regions and tracks their focus and warnings.
type RegionProjector struct {
	projector *Projector
	page      values.Page
	screen    values.Screen
	prefix    string
	z         int
	bare      bool
	active    bool
	regionW   int
	output    *projection
}

// Project draws a region's content and places the focus for its input.
func (p RegionProjector) Project(r values.Region) ochazukeui.ViewNode {
	id := p.prefix + r.ID()
	region, hasFocus := p.page.FocusedRegion()
	focused := p.active && hasFocus && region.ID() == r.ID()
	if r.HasInnerTabs() {
		return p.projectInnerTabs(r, id, focused)
	}
	content := withRegionSubject(p.BuildContent(r, id+"/view"), r)
	if terminal, ok := p.page.TerminalRegion(r); ok {
		r = terminal
	}
	kids, focusID := p.AttachInput(r, id, content)
	if focused {
		p.output.focus(focusID)
	}
	return p.WrapContainer(r, id, content, kids, focused)
}

func (p RegionProjector) projectInnerTabs(r values.Region, id string, focused bool) ochazukeui.ViewNode {
	tabs := r.InnerTabs()
	strip := tabStrip(tabs, id+"/inner-tabs", true)
	emptyText := values.Args(r.ViewParams()).String("emptyText", "Select a record to inspect")
	content := textNode(id+"/view", emptyText, "muted")
	if child, ok := tabs.ActivePage(); ok {
		prefix := values.InnerRegionPrefix(id)
		p.output.warnings = append(p.output.warnings, child.Warnings()...)
		content = p.projector.pageNode(p.screen, child, prefix, p.z, len(child.Regions()) == 1, focused, p.regionW, p.output)
	} else if focused {
		p.output.focus(content.ID)
	}
	node := p.WrapContainer(r, id, content, []ochazukeui.ViewNode{strip, content}, focused)
	node.Badges = append(node.Badges, content.Badges...)
	return node
}

func withRegionSubject(content ochazukeui.ViewNode, r values.Region) ochazukeui.ViewNode {
	if rec, ok := r.Selected(); ok {
		content.Scope = rec.NounKind()
		content.Ref = coreRef(rec.Ref())
	}
	return content
}

// followInput resolves a Follows region from its sibling's live selection:
// the record, the view drawing it, and the route that keys its scroll state.
func (p RegionProjector) followInput(r values.Region) (values.ViewInput, string, values.Route, bool) {
	rec, ok := p.page.FollowedRecord(r)
	if !ok {
		return values.ViewInput{}, "", values.Route{}, false
	}
	route, err := p.page.DefaultRoute(rec)
	if err != nil {
		p.output.warn(err)
		return values.ViewInput{}, "", values.Route{}, false
	}
	view := r.ViewKey()
	if view == "" {
		view = route.View
	}
	if _, has := p.projector.views.Lookup(view); !has {
		view = "show"
	}
	route.View = view
	return values.ViewInput{Record: &rec, Route: &route}, view, route, true
}

// ResolveInput selects the source and view for a region.
func (p RegionProjector) ResolveInput(r values.Region) (values.ViewInput, string, values.Route, bool) {
	if r.Follows() != "" && r.FollowMode() != values.FollowDebounced && !r.IsCollectionFollower() {
		return p.followInput(r)
	}
	nav := r.Nav()
	route := p.page.Route()
	if r.FollowMode() == values.FollowDebounced {
		// A debounced follower draws the preview its own Nav holds, keyed by
		// the noun it previews; with none loaded there is nothing to draw.
		if r.PreviewKind() == "" {
			return values.ViewInput{}, "", values.Route{}, false
		}
		route = values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: r.PreviewKind()}}
	}
	in := values.ViewInput{Nav: &nav, Route: &route}
	if query, ok := r.Query(); ok {
		in.Query = &query
	}
	if rec, ok := nav.Selected(); ok {
		in.Record = &rec
	}
	return in, r.ViewKey(), route, true
}

func (p RegionProjector) regionParams(r values.Region, contentID, routeKey string) values.Map {
	focused, hasFocus := p.page.FocusedRegion()
	_, hasInput := r.Input()
	activeTheme := p.projector.settings.String("theme", p.screen.Theme())
	if activeTheme == "" {
		activeTheme = "default"
	}
	params := values.Map{
		"markdown":           r.Markdown(),
		"paneID":             r.PaneID(),
		"title":              r.Title(),
		"mode":               r.LocalMode(),
		"columns":            r.Columns(),
		"scroll":             r.ScrollOffset(routeKey),
		"active":             r.FormField(),
		"activeTheme":        activeTheme,
		"activeFocusColor":   p.projector.settings.String("focus.color", "theme"),
		"terminalBadges":     p.projector.settings.Bool("terminal.badges", true),
		"showZeroBadges":     p.projector.settings.Bool("cards.showZeroBadges", false),
		"compactCollections": p.projector.settings.Bool("form.compactCollections", true),
		"adaptiveNarrow":     p.projector.settings.Bool("layout.adaptiveNarrow", true),
		"table.focusMode":    p.projector.settings.String("table.focusMode", values.TableFocusCell),
		"table.overflow":     p.projector.settings.String("table.overflow", "scroll"),
		"tableNavigation":    r.TableNavigationEnabled(),
		"scopeRef":           p.page.ScopeForRegion(r),
	}
	maps.Copy(params, r.ViewParams())
	params["id"] = contentID
	layoutMatches := true
	if rootRect, ok := p.screen.Layout().RectOf("screen"); ok && p.screen.Size().Width > 0 && rootRect.W != p.screen.Size().Width {
		layoutMatches = false
	}
	if rect, ok := p.screen.Layout().InnerRectOf(contentID); ok && rect.W > 0 && layoutMatches {
		params["width"] = rect.W
	} else if p.regionW > 0 {
		params["width"] = p.regionW
	}
	params["focused"] = p.active && hasFocus && focused.ID() == r.ID() && p.z == p.screen.Top().Z() && !hasInput
	return params
}

// BuildContent draws the region's configured view or its loading state.
func (p RegionProjector) BuildContent(r values.Region, contentID string) ochazukeui.ViewNode {
	if kind, count, _, pending := r.PendingPreview(); pending {
		return loadingPreview(contentID, r.PreviewLoadingLabel(), kind, count)
	}
	in, view, route, ok := p.ResolveInput(r)
	if !ok {
		return textNode(contentID, "Nothing is selected.", "muted")
	}
	return p.buildView(r, contentID, in, view, route.Key())
}

func (p RegionProjector) terminalInput(r values.Region, in values.ViewInput) values.ViewInput {
	terminal, ok := p.page.TerminalRegion(r)
	if !ok {
		return in
	}
	in.Params["paneID"] = terminal.PaneID()
	if buffer, ok := p.screen.TerminalBuffer(terminal.PaneID()); ok {
		in.Terminal = &buffer
	}
	viewport, _ := p.screen.Layout().InnerRectOf(p.prefix + r.ID() + "/view")
	in.TerminalSize = values.Size{Width: viewport.W, Height: viewport.H}
	focus, _ := p.page.FocusedRegion()
	if p.active && p.z == p.screen.Top().Z() && focus.ID() == r.ID() {
		in.TerminalInput = terminal.PassThroughKeys()
		in.Params["terminalMode"] = terminal.LocalMode()
	}
	return in
}

func loadingPreview(contentID, label, kind string, count int) ochazukeui.ViewNode {
	n := textNode(contentID, label, "muted")
	n.Facts = map[string]any{"loading": true, "nounKind": kind, "totalItems": count}
	return n
}

func (p RegionProjector) buildView(r values.Region, contentID string, in values.ViewInput, view, routeKey string) ochazukeui.ViewNode {
	in.Decorators = r.Decorators()
	in.Params = p.regionParams(r, contentID, routeKey)
	style := r.ViewStyle()
	if style == "" && view == "show" {
		style = p.projector.settings.String("show.layout", "dossier")
	}
	if style != "" {
		in.Params["style"] = style
	}
	if in.Record != nil {
		in.Params["properties"] = in.Record.PresentProperties()
	}
	in.Params["trail"] = r.DetailTrail()
	in.Params["columnQuery"] = p.tableQueryHeader(r, view) == "column"
	if schema, ok := p.regionSchema(r); ok {
		in.Params["schema"] = schema
	}
	if input, ok := r.Input(); ok && input.InlinePlacement() != "" {
		in.Input = &input
	}
	in = p.terminalInput(r, in)
	node, err := p.projector.views.Build(view, in)
	if err != nil {
		p.output.warn(err)
		return textNode(contentID, err.Error(), "error")
	}
	// Scroll state is keyed by route so it never bleeds across selections.
	scrollKey := r.ID() + "@" + routeKey
	node = propagateScrollKey(node, scrollKey)
	node = styleCollectionTree(node, style)
	return newNodeBuilder(node).WithProp("scrollKey", scrollKey).WithFact("view", view).WithFact("viewStyle", style).Node()
}

func propagateScrollKey(node ochazukeui.ViewNode, scrollKey string) ochazukeui.ViewNode {
	out, _ := propagateScrollKeyChanged(node, scrollKey)
	return out
}

func propagateScrollKeyChanged(node ochazukeui.ViewNode, scrollKey string) (ochazukeui.ViewNode, bool) {
	changed := false
	if node.Kind == ochazukeui.KindScroll {
		node = newNodeBuilder(node).WithProp("scrollKey", scrollKey).Node()
		changed = true
	}
	if len(node.Children) == 0 {
		return node, changed
	}
	var children []ochazukeui.ViewNode
	for i := range node.Children {
		child, childChanged := propagateScrollKeyChanged(node.Children[i], scrollKey)
		if childChanged {
			if children == nil {
				children = slices.Clone(node.Children)
			}
			children[i] = child
		}
	}
	if children != nil {
		node.Children = children
		changed = true
	}
	return node, changed
}

// AttachInput places a region's active input in front of its content.
func (p RegionProjector) AttachInput(r values.Region, id string, content ochazukeui.ViewNode) ([]ochazukeui.ViewNode, string) {
	var prefix []ochazukeui.ViewNode
	var suffix []ochazukeui.ViewNode
	if content.Kind == ochazukeui.KindTable || content.Kind == ochazukeui.KindTree {
		if _, editing := r.Input(); !editing && r.ViewStyle() == "editorial" {
			if rec, ok := r.Selected(); ok {
				prefix = append(prefix, editorialCollectionHeader(id+"/preview", rec))
			}
		}
	}
	if content.Kind == ochazukeui.KindTable {
		view, _ := content.Facts["view"].(string)
		switch p.tableQueryHeader(r, view) {
		case "column":
			prefix = append(prefix, columnQueryHeader(r.Nav(), p.tableHeaderColumns(r), id, p.queryHeaderWidth(content.ID))...)
		case "inline":
			prefix = append(prefix, inlineQueryHeader(r.Nav(), id))
		}
		if badges, ok := content.Props["tableBadges"].([]ochazukeui.Badge); ok {
			prefix = append(prefix, tableStatus(id, badges))
		}
		if content.Facts["empty"] == true {
			if emptyText, _ := content.Props["emptyText"].(string); emptyText != "" {
				headerH := 2
				if content.Facts["columnCount"] == 0 {
					headerH = 1
				}
				content.Box.FixedH = headerH
				emptyNode := textNode(id+"/empty", emptyText, "muted")
				emptyNode.Box = layout.Constraints{Flex: 1}
				suffix = append(suffix, emptyNode)
			}
		}
	}
	prefix = append(prefix, collectionFilterChips(r.Nav(), id)...)
	ti, has := r.Input()
	if has && !ti.AboveTree() && content.Facts["inlineInput"] == true {
		return append(append(prefix, content), suffix...), content.ID
	}
	if !has {
		focusID := content.ID
		if target := viewFocusTarget(content); target != "" {
			focusID = target
		}
		return append(append(prefix, content), suffix...), focusID
	}
	input := ochazukeui.ViewNode{
		ID: id + "/input", Kind: ochazukeui.KindInput, Focusable: true,
		Scope: ti.NounKind(), Ref: coreRef(ti.Ref()),
		Box:   layout.Constraints{FixedH: 1},
		Props: map[string]any{"value": ti.Value(), "prefix": ti.Label(), "cursor": ti.Cursor()},
		Facts: map[string]any{"mode": ti.Mode(), "empty": ti.Value() == ""},
	}
	if ti.IsCollectionQuery() {
		return append(append(prefix, queryBar(r.Nav(), id, input), content), suffix...), input.ID
	}
	if r.TableNavigationEnabled() {
		input.Title = ti.Label()
	}
	return append(append(prefix, input, content), suffix...), input.ID
}

func (p RegionProjector) queryHeaderWidth(contentID string) int {
	layoutMatches := true
	if rootRect, ok := p.screen.Layout().RectOf("screen"); ok && p.screen.Size().Width > 0 && rootRect.W != p.screen.Size().Width {
		layoutMatches = false
	}
	if rect, ok := p.screen.Layout().InnerRectOf(contentID); ok && rect.W > 0 && layoutMatches {
		return max(24, rect.W)
	}
	if p.regionW > 0 {
		return max(24, p.regionW)
	}
	return 0
}

func viewFocusTarget(node ochazukeui.ViewNode) string {
	if target, _ := node.Props["focusTarget"].(string); target != "" {
		return target
	}
	for _, child := range node.Children {
		if target := viewFocusTarget(child); target != "" {
			return target
		}
	}
	return ""
}

func (p RegionProjector) regionSchema(r values.Region) (values.Schema, bool) {
	reader := p.page.Reader()
	if reader == nil {
		return values.Schema{}, false
	}
	kind := r.PreviewKind()
	if kind == "" {
		kind = routeKind(p.page.Route())
	}
	if kind == "" {
		return values.Schema{}, false
	}
	return reader.Schema(kind)
}

func (p RegionProjector) tableHeaderColumns(r values.Region) []string {
	if r.Nav().Items().Empty() && len(r.Columns()) == 0 && len(values.Args(r.ViewParams()).Strings("columns")) == 0 {
		if schema, ok := p.regionSchema(r); ok && len(schema.DefaultColumns) > 0 {
			return slices.Clone(schema.DefaultColumns)
		}
	}
	return r.QueryColumns()
}

func (p RegionProjector) tableQueryHeader(r values.Region, view string) string {
	if p.z != 0 || r.Kind() != values.RegionList || r.ViewKey() == "picker" || view == "picker" {
		return ""
	}
	mode := p.projector.settings.String("table.queryHeader", "column")
	if mode == "column" && (view != "table" || !r.ColumnQueryEnabled()) {
		return ""
	}
	return mode
}

func queryBar(nav values.Nav, id string, input ochazukeui.ViewNode) ochazukeui.ViewNode {
	operation := "Filter"
	if nav.Searching() {
		operation = "Search"
	}
	label := fmt.Sprintf("%s · %s /", operation, nav.FilterMode())
	chrome := textNode(id+"/query-label", label, "accent")
	chrome.Box = layout.Constraints{FixedW: len([]rune(label))}
	input.Box.Flex = 1
	input.Facts["operation"] = operation
	input.Facts["matchMode"] = string(nav.FilterMode())
	return ochazukeui.ViewNode{
		ID: id + "/query", Kind: ochazukeui.KindHStack,
		Box: layout.Constraints{FixedH: 1}, Children: []ochazukeui.ViewNode{chrome, input},
	}
}

// WrapContainer supplies the region context and, outside a single-region
// overlay, a panel frame with the title and any pagination badge.
func (p RegionProjector) WrapContainer(r values.Region, id string, content ochazukeui.ViewNode, kids []ochazukeui.ViewNode, focused bool) ochazukeui.ViewNode {
	node := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Scope: r.NounKind(),
		Ref:      &core.Ref{Kind: r.NounKind(), ID: r.ID()},
		Facts:    map[string]any{"focusRegion": true, "regionKind": string(r.Kind()), "focused": focused, "view": r.ViewKey(), "viewStyle": r.ViewStyle()},
		Children: kids,
	}
	node.Badges, _ = content.Props["panelBadges"].([]ochazukeui.Badge)
	if p.bare {
		return node
	}
	if r.ViewStyle() == "compact" {
		node.Box.Flex, node.Title = 1, r.Title()
		heading := textNode(id+"/heading", r.Title(), "accent")
		heading.Box.FixedH = 1
		node.Children = append([]ochazukeui.ViewNode{heading}, node.Children...)
		return node
	}
	node.Kind, node.Title, node.Border = ochazukeui.KindPanel, r.Title(), true
	node.Box = layout.Constraints{Flex: 1}
	if label, ok := content.Props["subtitle"].(string); ok && label != "" {
		node.Badges = append(node.Badges, ochazukeui.Badge{Text: label, Tone: "muted"})
	}
	return node
}

func chordBar(c values.Chord, size values.Size) ochazukeui.ViewNode {
	width := size.Width
	if width <= 0 {
		width = 80
	}
	maxRows := 3
	if size.Height > 0 && size.Height < 12 {
		maxRows = 1
	}
	prefix := strings.Join(c.Keys(), " ")
	hints := c.Hints()
	if len(hints) == 0 {
		runs := []ochazukeui.InlineRun{{Text: prefix, Tone: "accent"}}
		return ochazukeui.ViewNode{
			ID:    "chord",
			Kind:  ochazukeui.KindText,
			Box:   layout.Constraints{FixedH: 1},
			Props: map[string]any{"text": prefix, "runs": runs},
			Facts: map[string]any{"chord": true},
		}
	}

	const sep = " │ "
	const gap = "  "
	prefixW := len([]rune(prefix)) + len([]rune(sep))
	indent := strings.Repeat(" ", prefixW)
	if prefixW >= width/2 {
		indent = "  "
	}
	indentW := len([]rune(indent))
	gapW := len([]rune(gap))

	type chordRow struct {
		items []values.Hint
		width int
		more  int
	}
	hintWidth := func(h values.Hint) int {
		w := len([]rune(h.Key))
		if lbl := strings.TrimSpace(h.Label); lbl != "" {
			w += 1 + len([]rune(lbl))
		}
		return w
	}

	rows := []chordRow{{width: prefixW}}
	rowIdx := 0
	for i, h := range hints {
		h.Label = strings.TrimSpace(h.Label)
		itemW := hintWidth(h)
		cur := &rows[rowIdx]
		addW := itemW
		if len(cur.items) > 0 {
			addW += gapW
		}
		if len(cur.items) > 0 && cur.width+addW > width {
			if rowIdx+1 < maxRows {
				rowIdx++
				rows = append(rows, chordRow{width: indentW})
				cur = &rows[rowIdx]
				addW = itemW
			} else {
				cur.more = len(hints) - i
				for len(cur.items) > 0 {
					moreText := fmt.Sprintf("+%d more", cur.more)
					if cur.width+gapW+len([]rune(moreText)) <= width {
						break
					}
					last := cur.items[len(cur.items)-1]
					cur.items = cur.items[:len(cur.items)-1]
					cur.width -= hintWidth(last)
					if len(cur.items) > 0 {
						cur.width -= gapW
					}
					cur.more++
				}
				break
			}
		}
		avail := width - cur.width
		if len(cur.items) > 0 {
			avail -= gapW
		}
		if itemW > avail && h.Label != "" {
			keyW := len([]rune(h.Key))
			maxLabel := avail - keyW - 1
			if maxLabel >= 2 {
				r := []rune(h.Label)
				h.Label = string(r[:maxLabel-1]) + "…"
				itemW = keyW + 1 + maxLabel
			} else {
				h.Label = ""
				itemW = keyW
			}
			addW = itemW
			if len(cur.items) > 0 {
				addW += gapW
			}
		}
		cur.items = append(cur.items, h)
		cur.width += addW
	}

	var runs []ochazukeui.InlineRun
	var plain strings.Builder
	appendRun := func(text, tone string) {
		if text == "" {
			return
		}
		runs = append(runs, ochazukeui.InlineRun{Text: text, Tone: tone})
		plain.WriteString(text)
	}
	for ri, r := range rows {
		if ri > 0 {
			appendRun("\n", "")
			appendRun(indent, "")
		} else {
			appendRun(prefix, "accent")
			appendRun(sep, "muted")
		}
		for hi, h := range r.items {
			if hi > 0 {
				appendRun(gap, "")
			}
			appendRun(h.Key, "accent")
			if h.Label != "" {
				appendRun(" "+h.Label, "muted")
			}
		}
		if r.more > 0 {
			if len(r.items) > 0 {
				appendRun(gap, "")
			}
			appendRun(fmt.Sprintf("+%d more", r.more), "muted")
		}
	}
	return ochazukeui.ViewNode{
		ID:    "chord",
		Kind:  ochazukeui.KindText,
		Box:   layout.Constraints{FixedH: len(rows)},
		Props: map[string]any{"text": plain.String(), "runs": runs},
		Facts: map[string]any{"chord": true, "rows": len(rows), "hints": len(hints)},
	}
}

func (p *Projector) toastStack(toasts []values.Toast, overlay bool) ochazukeui.ViewNode {
	kids := make([]ochazukeui.ViewNode, 0, len(toasts))
	for i, t := range toasts {
		in := values.ViewInput{Params: values.Map{"id": fmt.Sprintf("toasts/%d", i), "message": t.Message, "tone": t.Tone}}
		node, err := p.views.Build("toast", in)
		if err != nil {
			node = textNode(fmt.Sprintf("toasts/%d", i), t.Message, "error")
		}
		kids = append(kids, node)
	}
	if overlay {
		tone := toastTone(toasts[len(toasts)-1].Tone)
		return ochazukeui.ViewNode{
			ID: "toasts", Kind: ochazukeui.KindOverlay, Tone: tone, Border: true,
			Box:   layout.Constraints{FixedH: len(toasts) + 2},
			Props: map[string]any{"placement": layout.PlacementBottom, "widthPct": 100},
			Facts: map[string]any{"notifications": len(toasts)}, Children: kids,
		}
	}
	return ochazukeui.ViewNode{ID: "toasts", Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: len(toasts)}, Facts: map[string]any{"notifications": len(toasts)}, Children: kids}
}
