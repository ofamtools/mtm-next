package ui

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// Projector compiles a Screen into a ViewTree through the view registry.
type Projector struct {
	views        *ViewRegistry
	runtime      *Runtime
	settings     values.SettingsReader
	statusHints  func(values.Screen) []values.Hint
	mu           sync.Mutex
	cache        *projectionCache
	settingsSnap *settingsSnapshot
	ephemeral    bool
	homeDir      string
}

// SetStatusHints wires a callback that supplies live contextual key hints for
// binding.footer regions on the active screen.
func (p *Projector) SetStatusHints(fn func(values.Screen) []values.Hint) {
	p.mu.Lock()
	p.statusHints = fn
	p.mu.Unlock()
}

// SetStatusHints wires a callback that supplies live contextual key hints for
// binding.footer regions on the active screen.
func (u *UI) SetStatusHints(fn func(values.Screen) []values.Hint) {
	u.projector.SetStatusHints(fn)
}

// NewProjector returns a Projector drawing with views and settings.
func NewProjector(views *ViewRegistry, settings values.SettingsReader) *Projector {
	home, _ := os.UserHomeDir()
	return &Projector{
		views: views, settings: settingsOrDefault(settings),
		cache: newProjectionCache(maxProjectionCacheEntries), homeDir: home,
	}
}

func newEphemeralProjector(views *ViewRegistry, settings values.SettingsReader, home string) *Projector {
	return &Projector{
		views: views, settings: settingsOrDefault(settings),
		ephemeral: true, homeDir: home,
	}
}

// projection accumulates the focus target and warnings while compiling.
type projection struct {
	focusID           string
	warnings          []string
	now               time.Time
	readers           []readerRevision
	nonIndexedReaders []readerRevision
	settings          *settingsSnapshot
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
	p.mu.Lock()
	defer p.mu.Unlock()
	acc := projection{now: time.Now(), settings: p.settingsSnapshot()}
	var kids []ochazukeui.ViewNode
	// Each layer resets the focus, so the highest Z ends up owning it.
	for _, layer := range screen.Layers() {
		acc.focus("")
		kids = append(kids, p.layerNode(screen, layer, &acc))
	}
	if !screen.Chord().Idle() {
		kids = append(kids, chordBar(screen.Chord()))
	}
	if toasts := screen.Notifications(); len(toasts) > 0 {
		kids = append(kids, p.toastStack(toasts))
	}
	root := ochazukeui.ViewNode{ID: "screen", Kind: ochazukeui.KindVStack, Scope: "screen", Ref: coreRef(screen.Ref()), Children: kids}
	return acc.tree(root, screen)
}

func projectContext(screen values.Screen, root ochazukeui.ViewNode, focusID string) []core.ContextFrame {
	projected := ochazukeui.ContextChain(root, focusID, map[string]any{"z": screen.Top().Z(), "theme": screen.Theme()})
	path := values.ContextPath(screen.ResponderPath(nil))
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

func (p *Projector) layerNode(screen values.Screen, layer values.Layer, acc *projection) ochazukeui.ViewNode {
	z, lp := layer.Z(), layer.Page()
	prefix := values.LayerNodePrefix(z)
	inOverlay := z > 0 && len(lp.Regions()) == 1
	page := p.pageNode(screen, lp, prefix, z, inOverlay, true, acc)
	snap := p.activeSettings(acc)
	if z == 0 {
		page.Children = append([]ochazukeui.ViewNode{p.chromeRow(screen, tabStrip(screen.Tabs(), "tabs", false, false, nil), snap), trailNode(screen, layer)}, page.Children...)
		return page
	}
	return ochazukeui.ViewNode{
		ID: fmt.Sprintf("z%d", z), Kind: ochazukeui.KindOverlay, Title: lp.Title(), Border: true,
		Props:    pageOverlayProps(lp, snap),
		Facts:    map[string]any{"isolate": true, "z": z},
		Children: []ochazukeui.ViewNode{page}, Badges: page.Badges,
	}
}

func pageOverlayProps(page values.Page, snap *settingsSnapshot) values.Map {
	props := snap.overlayProps()
	if width, height := page.OverlayWidthPct(), page.OverlayHeightPct(); width > 0 || height > 0 {
		if props == nil {
			props = make(values.Map, 2)
		}
		if width > 0 {
			props["widthPct"] = width
		}
		if height > 0 {
			props["heightPct"] = height
		}
	}
	return props
}

func tabStrip(tabs values.TabBar, id string, inner, badges bool, params values.Map) ochazukeui.ViewNode {
	pages := tabs.Pages()
	facts := map[string]any{"active": tabs.Active(), "tabs": len(pages)}
	if inner {
		runs := make([]ochazukeui.InlineRun, 0, len(pages))
		for i, page := range pages {
			label, tone := page.TabTitle(), "muted"
			if i > 0 {
				runs = append(runs, ochazukeui.InlineRun{Text: " "})
			}
			if values.Args(params).Bool("distinctFlagStyling", true) {
				for _, flag := range flagGutter(page.Record(), params) {
					if flag.Text != "" {
						runs = append(runs, ochazukeui.InlineRun{Text: flag.Text + " ", Tone: flag.Tone})
					}
				}
			}
			if badges {
				tone = "badge.off"
				if i == tabs.Active() {
					tone = "badge.accent"
				}
				runs = append(runs, ochazukeui.InlineRun{Kind: "badge", Label: " " + label + " ", Tone: tone})
				continue
			}
			if i == tabs.Active() {
				label, tone = label+" *", "accent"
			}
			label = "[" + label + "]"
			if i > 0 {
				label = " " + label
			}
			runs = append(runs, ochazukeui.InlineRun{Text: label, Tone: tone})
		}
		return ochazukeui.ViewNode{
			ID: id, Kind: ochazukeui.KindText, Box: layout.Constraints{FixedH: 1},
			Props: map[string]any{"runs": runs}, Facts: facts,
		}
	}
	kids := make([]ochazukeui.ViewNode, 0, len(pages))
	for i, page := range pages {
		tone := "muted"
		if i == tabs.Active() {
			tone = "accent"
		}
		kids = append(kids, textNode(fmt.Sprintf("%s/%d", id, i), page.Title(), tone))
	}
	return ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: kids,
		Facts: facts,
	}
}

// trailNode draws the breadcrumbs of the base layer (its own focus, not the top's).
func trailNode(screen values.Screen, layer values.Layer) ochazukeui.ViewNode {
	crumbs := layer.Page().Trail()
	labels := make([]string, len(crumbs))
	for i, c := range crumbs {
		labels[i] = c.Label
	}
	n := textNode("trail", strings.Join(labels, " › "), "muted")
	n.Box = layout.Constraints{FixedH: 1}
	return withActiveProjectBadge(n, screen.ActiveProject())
}

func (p *Projector) pageNode(screen values.Screen, page values.Page, prefix string, z int, bare, active bool, acc *projection) ochazukeui.ViewNode {
	regions := page.Regions()
	navCollapsed := len(regions) > 0 && regions[0].Collapsed()
	facts := values.Map{"route": page.Route().Key()}
	presence := make(values.Map)
	visible := regions[:0]
	for _, r := range regions {
		if regionFacts := r.PresenceFacts(); regionFacts != nil {
			presence[r.ID()] = regionFacts
		}
		if !r.Collapsed() {
			visible = append(visible, r)
		}
	}
	if len(presence) > 0 {
		facts["regions"] = presence
	}
	regions = visible
	projected := make([]ochazukeui.ViewNode, 0, len(regions))
	rp := RegionProjector{projector: p, page: page, screen: screen, prefix: prefix, z: z, bare: bare, active: active, output: acc}
	for _, r := range regions {
		projected = append(projected, rp.Project(r))
	}
	body := ochazukeui.ViewNode{ID: prefix + "regions", Kind: ochazukeui.KindVStack, Box: layout.Constraints{Flex: 1}, Children: projected}
	switch {
	case page.Layout() == "three-pane":
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
		if len(projected) >= 2 {
			ratio := max(1, min(p.activeSettings(acc).splitRatio(page, 20), 99))
			rest := len(projected) - 1
			projected[0].Box.Flex = ratio * rest
			for i := 1; i < len(projected); i++ {
				projected[i].Box.Flex = 100 - ratio
			}
		}
	case page.Layout() == "nav-stack" && navCollapsed:
		applyStackWeights(regions, projected)
	case page.Layout() == "nav-stack" && len(projected) >= 2:
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
		body.Children = p.navStack(page, regions, projected, prefix, acc)
	case page.Layout() == "rows" && slices.ContainsFunc(regions, func(r values.Region) bool { return r.HeightPct() > 0 }):
		applyStackWeights(regions, projected)
	case page.Layout() == "columns":
		body.Kind, body.Gap = ochazukeui.KindHStack, 1
	case page.Layout() == "" && len(regions) == 2:
		body.Kind = ochazukeui.KindSplit
		body.Ratio = float64(p.activeSettings(acc).splitRatio(page, 55)) / 100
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
		Facts:    facts,
		Children: []ochazukeui.ViewNode{body}, Badges: badges,
	}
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
	output    *projection
}

// Project draws a region's content and places the focus for its input.
func (p RegionProjector) Project(r values.Region) (node ochazukeui.ViewNode) {
	height, compact, fitted := r.FitGeometry(p.pageHeight())
	if facts := r.PresenceFacts(); facts != nil {
		defer func() {
			maps.Copy(node.Facts, facts)
			if fitted && !(node.Facts["disabled"] == true && node.Box.FixedH == 0) {
				node.Box.FixedH = height
			}
		}()
	}
	id := p.prefix + r.ID()
	region, _ := p.page.FocusedRegion()
	focused := p.active && region.ID() == r.ID()
	if r.HasInnerTabs() && compact == nil {
		return p.projectInnerTabs(r, id, focused)
	}
	content := withRegionSubject(p.BuildContent(r, id+"/view"), r)
	if fitted && content.Box.FixedH > height {
		height = content.Box.FixedH
		if maxH := r.FitMax(); maxH > 0 && height > maxH {
			height = maxH
		}
	}
	if terminal, ok := p.page.TerminalRegion(r); ok {
		r = terminal
	}
	kids, focusID := p.AttachInput(r, id, content)
	if focused {
		p.output.focus(focusID)
	}
	return p.WrapContainer(r, id, content, kids, focused)
}

func (p RegionProjector) pageHeight() int {
	height := p.screen.Size().Height
	if p.prefix != values.LayerNodePrefix(0) {
		if rect, ok := p.screen.Layout().RectOf(p.prefix + "page"); ok && rect.H > 0 {
			height = min(height, rect.H)
		}
	}
	return height
}

func (p RegionProjector) projectInnerTabs(r values.Region, id string, focused bool) ochazukeui.ViewNode {
	tabs := r.InnerTabs()
	params := values.Args(r.ViewParams())
	snap := p.projector.activeSettings(p.output)
	strip := tabStrip(tabs, id+"/inner-tabs", true, params.Bool("badgeTabs", false), snap.baseParams)
	content := textNode(id+"/view", "No tabs open.", "muted")
	if r.IsLoading() {
		content = loadingRegion(id+"/view", r)
		if focused {
			p.output.focus(content.ID)
		}
	} else if child, ok := tabs.ActivePage(); ok {
		prefix := values.InnerRegionPrefix(id)
		p.output.warnings = append(p.output.warnings, child.Warnings()...)
		content = p.projector.pageNode(p.screen, child, prefix, p.z, len(child.Regions()) == 1, focused, p.output)
	} else if focused {
		p.output.focus(content.ID)
	}
	kids := []ochazukeui.ViewNode{strip}
	if params.Bool("showTabHeader", false) && !r.IsLoading() && r.ViewKey() != "" {
		record, rows := p.page.Record(), r.Nav().Items()
		in := values.ViewInput{Record: &record, Set: &rows}
		headerID := id + "/tab-header"
		in.Params = p.regionParams(r, headerID, p.page.Route().Key())
		in.Params["homeDir"] = p.projector.homeDir
		if values.Args(in.Params).Bool("headerRelatedLiveOnly", false) && in.Params["now"] == nil {
			in.Params["now"] = p.output.now
		}
		if buffer, ok := p.screen.TerminalBuffer(record.Ref().ID); ok {
			in.Terminal = &buffer
		}
		kids = append(kids, p.projectView(r, headerID, in, r.ViewKey(), p.page.Route().Key()))
	}
	if params.Bool("outsideTabFrame", false) {
		frame := p.WrapContainer(r, id, content, []ochazukeui.ViewNode{content}, focused)
		frame.ID, frame.Kind, frame.Title, frame.Border = id+"/content-frame", ochazukeui.KindPanel, r.Title(), true
		frame.Box = layout.Constraints{Flex: 1}
		frame.Scope, frame.Ref, frame.Facts = "", nil, nil
		frame.Badges = append(frame.Badges, content.Badges...)
		outer := p
		outer.bare = true
		node := outer.WrapContainer(r, id, content, append(kids, frame), focused)
		node.Badges = nil
		node.Box = layout.Constraints{Flex: 1}
		return node
	}
	node := p.WrapContainer(r, id, content, append(kids, content), focused)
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
	return p.resolveInput(r.WithPickerHints(p.page.Settings()))
}

func (p RegionProjector) resolveInput(r values.Region) (values.ViewInput, string, values.Route, bool) {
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
	selected := nav.Selected
	if r.Kind() == values.RegionForm && r.InContainer() {
		selected = r.ActiveDetailRecord
	}
	if rec, ok := selected(); ok {
		in.Record = &rec
	} else if r.Kind() == values.RegionDetail && r.Follows() != "" {
		return values.ViewInput{}, "", values.Route{}, false
	}
	return in, r.ViewKey(), route, true
}

func (p RegionProjector) regionParams(r values.Region, contentID, routeKey string) values.Map {
	focused, _ := p.page.FocusedRegion()
	_, hasInput := r.Input()
	snap := p.projector.activeSettings(p.output)
	hintKeys, _, _ := snap.pickerHints(p.page.Settings())
	params := make(values.Map, len(snap.baseParams)+14+len(r.ViewParams()))
	maps.Copy(params, snap.baseParams)
	params["markdown"] = r.Markdown()
	params["paneID"] = r.PaneID()
	params["title"] = r.Title()
	params["mode"] = r.LocalMode()
	params["columns"] = r.Columns()
	params["scroll"] = r.ScrollOffset(routeKey)
	params["active"] = r.FormField()
	if r.Kind() == values.RegionForm {
		params["containerFacts"] = r.ContainerFacts()
		params["containerTrail"] = r.ContainerTrail()
	}
	params["scopeRef"] = p.page.ScopeForRegion(r)
	params["hintKeys"] = !hasInput && hintKeys
	maps.Copy(params, r.ViewParams())
	params["id"] = contentID
	params["markdownScrolled"] = r.MarkdownScrolled()
	if rect, ok := p.screen.Layout().InnerRectOf(contentID); ok {
		params["width"] = rect.W
	}
	if composer := r.Composer(); composer != nil {
		params["composer"] = composer
		params["composerTitle"] = p.page.Title()
		width, height := spotlightViewport(p.screen.Size(), p.z > 0, pageOverlayProps(p.page, snap))
		if rect, ok := p.screen.Layout().InnerRectOf(contentID); ok && rect.W > 0 && rect.H > 0 {
			width, height = rect.W, rect.H
		}
		params["composerWidth"], params["composerHeight"] = width, height
	}
	params["focused"] = focused.ID() == r.ID() && p.z == p.screen.Top().Z() && !hasInput
	return params
}

// BuildContent draws the region's configured view or its loading state.
func (p RegionProjector) BuildContent(r values.Region, contentID string) ochazukeui.ViewNode {
	if r.IsLoading() {
		return loadingRegion(contentID, r)
	}
	if _, compact, _ := r.FitGeometry(p.pageHeight()); compact != nil {
		in, _, route, ok := p.resolveInput(r)
		if !ok {
			route = p.page.Route()
			in = values.ViewInput{Route: &route}
		}
		return p.buildView(r, contentID, in, "composition", route.Key(), compact)
	}
	if sample, ok := r.ViewParams()["samplePage"].(values.Page); ok && sample.ID() != "" {
		// Samples share page projection without joining the host focus chain.
		p.output.warnings = append(p.output.warnings, sample.Warnings()...)
		sampleProj := newEphemeralProjector(p.projector.views, sample.Settings(), p.projector.homeDir)
		sampleAcc := projection{now: p.output.now, settings: sampleProj.settingsSnapshot()}
		node := sampleProj.pageNode(p.screen, sample, contentID+"/", p.z, false, false, &sampleAcc)
		p.output.warnings = append(p.output.warnings, sampleAcc.warnings...)
		return node
	}
	if kind, count, _, pending := r.PendingPreview(); pending {
		return loadingPreview(contentID, r.PreviewLoadingLabel(), kind, count)
	}
	in, view, route, ok := p.resolveInput(r)
	if !ok {
		return textNode(contentID, "Nothing is selected.", "muted")
	}
	return p.buildView(r, contentID, in, view, route.Key(), nil)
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

func loadingRegion(contentID string, r values.Region) ochazukeui.ViewNode {
	params := values.Args(r.ViewParams())
	if count := params.Int("skeletonCards", 0); count > 0 {
		cardGap := max(1, params.Int("cardGap", 1))
		cardMaxWidth := max(0, params.Int("cardMaxWidth", 0))
		cardAlign := params.String("cardAlign", "center")
		if cardAlign == "" {
			cardAlign = "center"
		}
		cardBorder := params.String("cardBorder", "rounded")
		if cardBorder == "" {
			cardBorder = "rounded"
		}
		scrollProps := map[string]any{
			"cardStyle":  "bordered",
			"cardBorder": cardBorder,
			"cardAlign":  cardAlign,
		}
		if cardMaxWidth > 0 {
			scrollProps["cardMaxWidth"] = cardMaxWidth
		}
		cards := make([]ochazukeui.ViewNode, 0, count+1)
		cards = append(cards, ochazukeui.ViewNode{
			ID:        contentID + "/loading-banner",
			Kind:      ochazukeui.KindText,
			Tone:      "info",
			Focusable: false,
			Box:       layout.Constraints{FixedH: 1},
			Facts:     map[string]any{"loading": true, "loadingBanner": true},
			Props: map[string]any{
				"text": " ◌ Loading turns… ",
				"runs": []ochazukeui.InlineRun{{Kind: "badge", Label: " ◌ Loading turns… ", Tone: "info"}},
			},
		})
		for i := range count {
			cid := fmt.Sprintf("%s/skeleton/%d", contentID, i)
			cards = append(cards, ochazukeui.ViewNode{
				ID:        cid,
				Kind:      ochazukeui.KindCard,
				Focusable: false,
				Tone:      "muted",
				Facts:     map[string]any{"loading": true, "skeleton": true, "skeletonIndex": i},
				Props: map[string]any{
					"cardAccent": "muted",
					"cardIndex":  i,
					"titleRuns": []ochazukeui.InlineRun{
						{Text: "◌ ", Tone: "muted"},
						{Text: "▓▓▓▓▓▓▓▓▓▓▓▓", Tone: "muted"},
					},
				},
				Children: []ochazukeui.ViewNode{
					skeletonBarLine(cid+"/prompt", "▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓", "muted"),
					skeletonBarLine(cid+"/response/0", "░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░", "dim"),
					skeletonBarLine(cid+"/response/1", "░░░░░░░░░░░░░░░░░░░░░░░░", "dim"),
					skeletonBarLine(cid+"/dots", "○  ○  ○", "muted"),
				},
			})
		}
		return ochazukeui.ViewNode{
			ID:       contentID,
			Kind:     ochazukeui.KindScroll,
			Traits:   []string{"scroll"},
			Gap:      cardGap,
			Box:      layout.Constraints{Flex: 1},
			Facts:    map[string]any{"loading": true, "skeleton": true, "skeletonCards": count, "regionID": r.ID()},
			Props:    scrollProps,
			Children: cards,
		}
	}
	label := r.LoadingLabel()
	if label == "" {
		title := r.Title()
		if title == "" {
			title = r.ID()
		}
		label = fmt.Sprintf("Loading %s...", title)
	}
	n := textNode(contentID, label, "muted")
	n.Facts = map[string]any{"loading": true, "regionID": r.ID()}
	return n
}

func skeletonBarLine(id, bar, tone string) ochazukeui.ViewNode {
	return ochazukeui.ViewNode{
		ID:        id,
		Kind:      ochazukeui.KindText,
		Tone:      tone,
		Focusable: false,
		Box:       layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"text": "  " + bar,
			"runs": []ochazukeui.InlineRun{{Text: "  "}, {Text: bar, Tone: tone}},
		},
	}
}

func (p RegionProjector) buildView(r values.Region, contentID string, in values.ViewInput, view, routeKey string, viewParams values.Map) ochazukeui.ViewNode {
	in.Decorators = r.Decorators()
	in.Params = p.regionParams(r, contentID, routeKey)
	maps.Copy(in.Params, viewParams)
	in.Params["trail"] = r.DetailTrail()
	target, scopeIndex, scopeTotal := r.ScopeSelection()
	if scopeIndex > 0 {
		in.ScopeTarget = &target
	}
	if input, ok := r.Input(); ok && (input.InlinePlacement() != "" || input.Placement() != "") {
		in.Input = &input
	}
	if view == "paint" {
		paintState := r.PaintState()
		in.Paint = &paintState
	}
	focusedRegion, _ := p.page.FocusedRegion()
	in.Params["regionFocused"] = focusedRegion.ID() == r.ID() && p.z == p.screen.Top().Z()
	pageLoading := anyRegionLoading(p.page)
	in.Params["pageLoading"] = pageLoading
	if view == "cards" && pageLoading {
		in.Params["loading"] = true
	}
	if view == "binding.footer" {
		if p.projector.statusHints != nil {
			in.FooterHints = p.projector.statusHints(p.screen)
		}
		if _, hasW := in.Params["width"]; !hasW && p.screen.Size().Width > 0 {
			in.Params["width"] = p.screen.Size().Width
		}
	}
	in = p.terminalInput(r, in)
	return withScopeProps(p.projectView(r, contentID, in, view, routeKey), r, in.ScopeTarget, scopeIndex, scopeTotal)
}

// AttachInput places a region's active input in front of its content.
func (p RegionProjector) AttachInput(r values.Region, id string, content ochazukeui.ViewNode) ([]ochazukeui.ViewNode, string) {
	prefix := p.richOutlineHeader(r, id)
	if len(prefix) > 0 {
		content.Box.MinH = max(1, content.Box.MinH)
	}
	view, _ := content.Facts["view"].(string)
	if p.tableQueryHeader(r, view) == "inline" {
		prefix = append(prefix, inlineQueryHeader(r.Nav(), id))
	}
	prefix = append(prefix, collectionFilterChips(r.Nav(), id, p.bare)...)
	ti, has := r.Input()
	if has && ti.Placement() != "" {
		if target := textEditorFocus(content, ti.Ref()); target != "" {
			return append(prefix, content), target
		}
	}
	if has && !ti.AboveTree() && content.Facts["inlineInput"] == true {
		focusID := content.ID
		if target, _ := content.Props["focusTarget"].(string); target != "" {
			focusID = target
		}
		return append(prefix, content), focusID
	}
	if !has {
		focusID := content.ID
		if target, _ := content.Props["focusTarget"].(string); target != "" {
			focusID = target
		}
		return append(prefix, content), focusID
	}
	input := textInputNode(id+"/input", ti, "", 1, 1)
	if ti.IsCollectionQuery() {
		prefix = append(prefix, queryBar(r.Nav(), id, input))
		width := min(64, p.screen.Size().Width)
		if rect, ok := p.screen.Layout().InnerRectOf(id); ok && rect.W > 0 {
			width = rect.W
		}
		prefix = append(prefix, inputActionNodes(id+"/query-actions", ti.ActionHint(), width)...)
		return append(prefix, content), input.ID
	}
	return append(prefix, input, content), input.ID
}

func (p RegionProjector) tableQueryHeader(r values.Region, view string) string {
	if p.z != 0 || r.Kind() != values.RegionList || r.ViewKey() == "picker" || view == "picker" {
		return ""
	}
	return values.Args(r.ViewParams()).String("queryHeader", p.projector.activeSettings(p.output).tableQueryHeader)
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
	rect, _ := p.screen.Layout().RectOf(id)
	node := ochazukeui.ViewNode{
		ID: id, Kind: ochazukeui.KindVStack, Scope: r.NounKind(),
		Ref:      &core.Ref{Kind: r.NounKind(), ID: r.ID()},
		Facts:    map[string]any{"focusRegion": true, "regionKind": string(r.Kind()), "focused": focused},
		Children: regionContentGeometry(r, id, kids, rect.W),
	}
	node.Badges, _ = content.Props["panelBadges"].([]ochazukeui.Badge)
	if props := regionScopeProps(content); props != nil {
		node.Props = props
		if p.showScopeBadge() {
			node.Badges = append(slices.Clone(node.Badges), scopeBadge(props))
		}
	}
	node = p.viewSwitcherDropdown(node, r)
	if content.Facts["enabled"] == false && content.Box.FixedH == 0 {
		node.Box = layout.Constraints{FixedH: 0}
		node.Facts["disabled"] = true
		return node
	}
	if !values.Args(r.ViewParams()).Bool("regionBorder", !p.bare) {
		if content.Facts["stickyFooter"] == true && content.Box.FixedH > 0 && node.Box.FixedH == 0 {
			node.Box.FixedH = content.Box.FixedH
		}
		return node
	}
	node.Kind, node.Title, node.Border = ochazukeui.KindPanel, r.Title(), true
	node.Box = layout.Constraints{Flex: 1}
	if label, ok := content.Props["subtitle"].(string); ok && label != "" {
		node.Badges = append(node.Badges, ochazukeui.Badge{Text: label, Tone: "muted"})
	}
	if badge, ok := collectionPresetBadge(r.Nav()); ok {
		node.Badges = append(slices.Clone(node.Badges), badge)
	}
	return node
}

func anyRegionLoading(page values.Page) bool {
	if page.IsLoading() || page.LoadToken() > 0 {
		return true
	}
	for _, r := range page.Regions() {
		if r.IsLoading() {
			return true
		}
	}
	return false
}

func chordBar(c values.Chord) ochazukeui.ViewNode {
	hints := c.Hints()
	kids := []ochazukeui.ViewNode{textNode("chord/prefix", strings.Join(c.Keys(), " "), "accent")}
	for i, h := range hints {
		n := textNode(fmt.Sprintf("chord/%d", i), h.Label, "")
		n.Badges = []ochazukeui.Badge{{Text: h.Key, Tone: "accent"}}
		kids = append(kids, n)
	}
	return ochazukeui.ViewNode{ID: "chord", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1}, Children: kids, Facts: map[string]any{"chord": true}}
}

func (p *Projector) toastStack(toasts []values.Toast) ochazukeui.ViewNode {
	kids := make([]ochazukeui.ViewNode, 0, len(toasts))
	for i, t := range toasts {
		in := values.ViewInput{Params: values.Map{"id": fmt.Sprintf("toasts/%d", i), "message": t.Message, "tone": t.Tone}}
		node, err := p.views.Build("toast", in)
		if err != nil {
			node = textNode(fmt.Sprintf("toasts/%d", i), t.Message, "error")
		}
		kids = append(kids, node)
	}
	return ochazukeui.ViewNode{ID: "toasts", Kind: ochazukeui.KindVStack, Box: layout.Constraints{FixedH: len(toasts)}, Facts: map[string]any{"notifications": len(toasts)}, Children: kids}
}
