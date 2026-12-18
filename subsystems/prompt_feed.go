package subsystems

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/promptfeed"
	"ofam.dev/mtm-next/subsystems/values"
)

// registerPromptFeedProjections registers collection projections used by
// prompt_feed and prompt_card_overlay.
func (p *Prototype) registerPromptFeedProjections() {
	p.ui.RegisterCollectionProjection("promptFeed.turns", p.projectPromptFeedTurns)
	p.ui.RegisterCollectionProjection("promptFeed.turnDots", p.projectPromptFeedTurnDots)
	p.ui.RegisterCollectionProjection("promptFeed.pagination", p.projectPromptFeedPagination)
	p.ui.RegisterCollectionProjection("promptFeed.activeFilters", p.projectPromptFeedActiveFilters)
	p.ui.RegisterCollectionProjection("promptFeed.activePanes", p.projectPromptFeedActivePanes)
	p.ui.RegisterCollectionProjection("promptFeed.targetPanes", p.projectPromptFeedTargetPanes)
	p.ui.RegisterCollectionProjection("promptFeed.activeTasks", p.projectPromptFeedActiveTasks)
	p.ui.RegisterCollectionProjection("promptFeed.activeTags", p.projectPromptFeedActiveTags)
	p.ui.RegisterCollectionProjection("promptFeed.activeHarnesses", p.projectPromptFeedActiveHarnesses)
	p.ui.RegisterCollectionProjection("promptFeed.activeStatuses", p.projectPromptFeedActiveStatuses)
}

// registerPromptFeedSteps registers all Prompt Feed, Turn, and Artifact Dot verbs.
func (p *Prototype) registerPromptFeedSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["promptFeed.submit"] = p.stepPromptFeedSubmit
	steps["promptFeed.pickModel"] = p.stepPromptFeedPickModel
	steps["promptFeed.clearFilters"] = p.stepPromptFeedClearFilters
	steps["promptFeed.removeActiveFilter"] = p.stepPromptFeedRemoveActiveFilter
	steps["promptFeed.stepDown"] = p.stepPromptFeedStepDown
	steps["promptFeed.stepUp"] = p.stepPromptFeedStepUp
	steps["promptFeed.top"] = p.stepPromptFeedTop
	steps["promptFeed.bottom"] = p.stepPromptFeedBottom
	steps["promptFeed.enterDotMode"] = p.stepPromptFeedEnterDotMode
	steps["promptFeed.exitDotMode"] = p.stepPromptFeedExitDotMode
	steps["promptFeed.nextDot"] = p.stepPromptFeedNextDot
	steps["promptFeed.prevDot"] = p.stepPromptFeedPrevDot
	steps["promptFeed.flipCard"] = p.stepPromptFeedFlipCard
	steps["promptFeed.prevPage"] = p.stepPromptFeedPrevPage
	steps["promptFeed.nextPage"] = p.stepPromptFeedNextPage
	steps["promptFeed.activatePagination"] = p.stepPromptFeedActivatePagination
	steps["promptFeed.goToPage"] = p.stepPromptFeedGoToPage
	steps["promptFeed.toggleViewMode"] = p.stepPromptFeedToggleViewMode
	steps["promptFeed.paneTurnStep"] = p.stepPromptFeedPaneTurnStep
	steps["promptReply.submit"] = p.stepPromptReplySubmit
	steps["turn.continue"] = p.stepTurnContinue
	steps["turn.reply"] = p.stepTurnContinue
	steps["turn.steer"] = p.stepTurnSteer
	steps["turn.viewTerminal"] = p.stepTurnViewTerminal
	steps["turn.star"] = p.stepTurnStar
	steps["turn.renamePane"] = p.stepTurnRenamePane
	steps["turn.tag"] = p.stepTurnTag
	steps["turn.assignTask"] = p.stepTurnAssignTask
	steps["turn.archive"] = p.stepTurnArchive
	steps["turn.mark"] = p.stepTurnMark
	steps["turn.toggleRead"] = p.stepTurnToggleRead
	steps["dot.open"] = p.stepDotOpen
	steps["dot.openBrowser"] = p.stepDotOpenBrowser
	steps["dot.reveal"] = p.stepDotReveal
	steps["dot.copyTarget"] = p.stepDotCopyTarget
	steps["dot.pickAction"] = p.stepDotPickAction
	steps["dot.toggleRead"] = p.stepDotToggleRead
	steps["promptCard.scroll"] = p.stepPromptCardScroll
	steps["promptCard.nextDot"] = p.stepPromptCardNextDot
	steps["promptCard.prevDot"] = p.stepPromptCardPrevDot
}

func (p *Prototype) promptFeedViewportHeight(args values.Args) int {
	if h := args.Int("viewportHeight", 0); h > 0 {
		return h
	}
	if p.ui != nil && p.ui.Runtime() != nil {
		if h := p.ui.Runtime().Screen().Size().Height; h > 0 {
			return h
		}
	}
	if latest, ok := p.frames.LatestLive(); ok {
		if h := latest.After().Size().Height; h > 0 {
			return h
		}
		if h := latest.Target().Size.Height; h > 0 {
			return h
		}
	}
	return 0
}

func (p *Prototype) promptFeedPageSize(args values.Args, screenH int) int {
	if explicit := args.Int("pageSize", 0); explicit > 0 {
		return min(explicit, 10)
	}
	maxSize := 10
	if p.settings != nil {
		maxSize = p.settings.Int("promptFeed.pageSize", 10)
	}
	maxSize = max(1, min(maxSize, 10))
	fitViewport := true
	if p.settings != nil {
		fitViewport = p.settings.Bool("promptFeed.fitViewport", true)
	}
	if fitViewport && screenH > 0 {
		fit := (screenH - 18) / 8
		return max(min(3, maxSize), min(fit, maxSize))
	}
	return maxSize
}

func (p *Prototype) promptFeedService() *promptfeed.Service {
	if p.promptFeed == nil {
		p.promptFeed = promptfeed.New(p.reader)
	}
	return p.promptFeed
}

func (p *Prototype) promptFeedQuerySpec(route values.Route) promptfeed.QueryFilterSpec {
	args := values.Args(route.Params)
	dedupe := true
	if p.settings != nil {
		dedupe = p.settings.Bool("promptFeed.dedupeTurns", true)
	}
	return promptfeed.QueryFilterSpec{
		Search:          strings.TrimSpace(args.String("search", "")),
		Panes:           args.Strings("panes"),
		Tasks:           args.Strings("tasks"),
		Tags:            args.Strings("tags"),
		Harnesses:       args.Strings("harnesses"),
		Statuses:        args.Strings("statuses"),
		FromDate:        strings.TrimSpace(args.String("fromDate", "")),
		ToDate:          strings.TrimSpace(args.String("toDate", "")),
		Sort:            strings.TrimSpace(args.String("sort", "createdAt desc")),
		Page:            max(1, args.Int("page", 1)),
		PageSize:        p.promptFeedPageSize(args, p.promptFeedViewportHeight(args)),
		DedupeTurns:     dedupe,
		GroupByPane:     p.promptFeedViewMode(route) == "panes",
		PaneTurnIndices: promptFeedPaneTurnIndices(route),
	}
}

func (p *Prototype) projectPromptFeedTurns(route values.Route, _ values.Record) (values.RecordSet, error) {
	spec := p.promptFeedQuerySpec(route)
	svc := p.promptFeedService()
	set, err := svc.QueryTurns(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	return set.WithReader(promptFeedPager{inner: p.reader, svc: svc, spec: spec}), nil
}

func (p *Prototype) projectPromptFeedActiveFilters(route values.Route, _ values.Record) (values.RecordSet, error) {
	args := values.Args(route.Params)
	var rows []values.Record
	addBadge := func(id, title, parameter, value, resetTo string, multiple bool) {
		fields := values.Map{
			"title":     title,
			"parameter": parameter,
			"value":     value,
			"multiple":  multiple,
			"active":    true,
			"removable": true,
			"tone":      "info",
		}
		if resetTo != "" {
			fields["resetTo"] = resetTo
		}
		rows = append(rows, values.NewRecord(values.Ref{Kind: "prompt.active_filter", ID: id}, values.Schema{}, fields, nil, nil))
	}
	if search := strings.TrimSpace(args.String("search", "")); search != "" {
		addBadge("search", "✕ ⌕ "+search, "search", search, "", false)
	}
	for _, paneID := range args.Strings("panes") {
		if trimmed := strings.TrimSpace(paneID); trimmed != "" {
			addBadge("pane:"+trimmed, "✕ ◫ "+p.promptFeedPaneLabel(trimmed), "panes", trimmed, "", true)
		}
	}
	for _, taskID := range args.Strings("tasks") {
		if trimmed := strings.TrimSpace(taskID); trimmed != "" {
			addBadge("task:"+trimmed, "✕ ☑ "+p.promptFeedEntityLabel(data.KindTask, trimmed, "Task"), "tasks", trimmed, "", true)
		}
	}
	for _, tagID := range args.Strings("tags") {
		if trimmed := strings.TrimSpace(tagID); trimmed != "" {
			addBadge("tag:"+trimmed, "✕ # "+p.promptFeedEntityLabel("tag", trimmed, ""), "tags", trimmed, "", true)
		}
	}
	for _, h := range args.Strings("harnesses") {
		if trimmed := strings.TrimSpace(h); trimmed != "" {
			addBadge("harness:"+trimmed, "✕ ⚡ "+trimmed, "harnesses", trimmed, "", true)
		}
	}
	for _, st := range args.Strings("statuses") {
		if trimmed := strings.TrimSpace(st); trimmed != "" {
			addBadge("status:"+trimmed, "✕ ◉ "+trimmed, "statuses", trimmed, "", true)
		}
	}
	if fromDate := strings.TrimSpace(args.String("fromDate", "")); fromDate != "" {
		addBadge("fromDate", "✕ ◷ From: "+fromDate, "fromDate", fromDate, "", false)
	}
	if toDate := strings.TrimSpace(args.String("toDate", "")); toDate != "" {
		addBadge("toDate", "✕ ◷ To: "+toDate, "toDate", toDate, "", false)
	}
	if sortVal := strings.TrimSpace(args.String("sort", "")); sortVal != "" && !strings.EqualFold(sortVal, "createdAt desc") {
		addBadge("sort", "✕ ↕ "+promptFeedSortLabel(sortVal), "sort", sortVal, "createdAt desc", false)
	}
	return values.NewRecordSet(rows, nil), nil
}

func promptFeedSortLabel(sortVal string) string {
	switch strings.ToLower(strings.TrimSpace(sortVal)) {
	case "createdat asc":
		return "Oldest"
	case "turnstatus asc":
		return "Status"
	case "panetitle asc":
		return "Pane"
	case "createdat desc":
		return "Newest"
	default:
		return sortVal
	}
}

func (p *Prototype) projectPromptFeedPagination(route values.Route, _ values.Record) (values.RecordSet, error) {
	spec := p.promptFeedQuerySpec(route)
	totalItems, totalPages, page, err := p.promptFeedService().CountTurns(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	totalPages = max(1, totalPages)
	page = min(max(1, page), totalPages)
	hasPrev, hasNext := page > 1, page < totalPages

	prevTone, nextTone, statusTone := "dim", "dim", "muted"
	if hasPrev {
		prevTone = "accent"
	}
	if hasNext {
		nextTone = "accent"
	}
	unit := "turns"
	if spec.GroupByPane {
		unit = "panes"
		if totalItems == 1 {
			unit = "pane"
		}
	} else if totalItems == 1 {
		unit = "turn"
	}
	statusTitle := fmt.Sprintf("Page %d / %d · %d %s", page, totalPages, totalItems, unit)
	if totalPages > 1 {
		statusTone = "info"
		switch {
		case hasPrev && hasNext:
			statusTitle += " · ◀ more ▶"
		case hasNext:
			statusTitle += " · more ▶"
		case hasPrev:
			statusTitle += " · ◀ more"
		}
	}
	pill := func(id, title, tone, action string, disabled, active bool) values.Record {
		return values.NewRecord(
			values.Ref{Kind: "prompt.pagination", ID: id},
			values.Schema{},
			values.Map{
				"title": title, "tone": tone, "disabled": disabled, "active": active, "action": action,
				"page": page, "totalPages": totalPages, "totalItems": totalItems, "hasPrev": hasPrev, "hasNext": hasNext,
			},
			nil, nil,
		)
	}
	rows := []values.Record{
		pill("prev", "◀ Prev", prevTone, "prev", !hasPrev, hasPrev),
		pill("status", statusTitle, statusTone, "goto", false, false),
		pill("next", "Next ▶", nextTone, "next", !hasNext, hasNext),
	}
	return values.NewRecordSet(rows, nil), nil
}

// promptFeedPager routes NextPage/PrevPage on a promptFeed.turns RecordSet back
// through promptfeed.Service so filters, sort, paneTitle, and lazy dot
// hydration are preserved on every page.
type promptFeedPager struct {
	inner values.GraphReader
	svc   *promptfeed.Service
	spec  promptfeed.QueryFilterSpec
}

func (r promptFeedPager) Load(ref values.Ref) (values.Record, error) { return r.inner.Load(ref) }
func (r promptFeedPager) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	return r.inner.Related(from, targetKind)
}
func (r promptFeedPager) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	if edges, ok := r.inner.(interface {
		Relations(values.Ref) ([]values.RelativeRelation, error)
	}); ok {
		return edges.Relations(ref)
	}
	return nil, nil
}
func (r promptFeedPager) Schema(kind string) (values.Schema, bool) { return r.inner.Schema(kind) }
func (r promptFeedPager) Rev() int64                               { return r.inner.Rev() }

func (r promptFeedPager) Query(qs values.QuerySpec) (values.RecordSet, error) {
	if qs.Kind == data.KindTurn && qs.Page != nil {
		next := r.spec
		next.Page = max(1, qs.Page.PageNumber())
		if sz := qs.Page.MaxSize(); sz > 0 {
			next.PageSize = min(sz, 10)
		}
		svc := r.svc
		if svc == nil {
			svc = promptfeed.NewService(r.inner)
		}
		set, err := svc.QueryTurns(next)
		if err != nil {
			return values.RecordSet{}, err
		}
		return set.WithReader(promptFeedPager{inner: r.inner, svc: svc, spec: next}), nil
	}
	return r.inner.Query(qs)
}

func (r promptFeedPager) RecordBindingFactNames(rec values.Record) []string {
	if src, ok := r.inner.(interface{ RecordBindingFactNames(values.Record) []string }); ok {
		return src.RecordBindingFactNames(rec)
	}
	return nil
}

func (r promptFeedPager) RecordBindingFacts(rec values.Record) values.Map {
	if src, ok := r.inner.(interface {
		RecordBindingFacts(values.Record) values.Map
	}); ok {
		return src.RecordBindingFacts(rec)
	}
	return nil
}

func clonePromptFeedRoute(page values.Page) values.Route {
	route := page.Route()
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	return route
}

func (p *Prototype) adoptPromptFeedRoute(rs values.RunState, regionID string, route values.Route, focusSuffix string) (values.Screen, error) {
	next, err := p.openPageForScreen(route)
	if err != nil {
		return values.Screen{}, err
	}
	screen := rs.Screen().AdoptRegionPage(regionID, next)
	if focusSuffix != "" {
		screen = screen.FocusRegion(next.Route().Key() + "/" + focusSuffix)
	}
	return screen, nil
}

func promptFeedVerticalOrder(page values.Page) []string {
	prefix := page.Route().Key() + "/"
	var order []string
	for _, suffix := range []string{"composer", "controls", "activeFilters", "feed", "pagination"} {
		id := prefix + suffix
		reg, ok := page.RegionByID(id)
		if !ok || reg.Collapsed() || !reg.Focusable() {
			continue
		}
		if suffix == "activeFilters" && reg.Nav().VisibleItems().Len() == 0 {
			continue
		}
		order = append(order, id)
	}
	return order
}

func (p *Prototype) stepPromptFeedStepDown(rs values.RunState, _ values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	if isPromptFeedPillRegion(region.ID()) {
		if nextIdx, ok := nextVisualChipIndex(rs.Screen(), region, +1); ok {
			screen := rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region {
				return moveRegionCursorToIndex(r, nextIdx)
			})
			return rs.WithScreen(screen)
		}
	}
	order := promptFeedVerticalOrder(page)
	idx := slices.Index(order, region.ID())
	if idx < 0 || idx >= len(order)-1 {
		return rs
	}
	target := order[idx+1]
	screen := rs.Screen().FocusRegion(target)
	if strings.HasSuffix(target, "/feed") {
		screen = screen.UpdateRegion(target, func(r values.Region) values.Region {
			return r.Move(values.Motion{Direction: values.DirTop, Unit: values.UnitEdge})
		})
	} else if isPromptFeedPillRegion(target) {
		if targetReg, ok := screen.Top().Page().RegionByID(target); ok {
			edgeIdx := edgeVisualChipIndex(screen, targetReg, true)
			screen = screen.UpdateRegion(target, func(r values.Region) values.Region {
				return moveRegionCursorToIndex(r, edgeIdx)
			})
		}
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepPromptFeedStepUp(rs values.RunState, _ values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	if isPromptFeedPillRegion(region.ID()) {
		if prevIdx, ok := nextVisualChipIndex(rs.Screen(), region, -1); ok {
			screen := rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region {
				return moveRegionCursorToIndex(r, prevIdx)
			})
			return rs.WithScreen(screen)
		}
	}
	order := promptFeedVerticalOrder(page)
	idx := slices.Index(order, region.ID())
	if idx <= 0 {
		return rs
	}
	target := order[idx-1]
	screen := rs.Screen().FocusRegion(target)
	if strings.HasSuffix(target, "/feed") {
		screen = screen.UpdateRegion(target, func(r values.Region) values.Region {
			return r.Move(values.Motion{Direction: values.DirBottom, Unit: values.UnitEdge})
		})
	} else if isPromptFeedPillRegion(target) {
		if targetReg, ok := screen.Top().Page().RegionByID(target); ok {
			edgeIdx := edgeVisualChipIndex(screen, targetReg, false)
			screen = screen.UpdateRegion(target, func(r values.Region) values.Region {
				return moveRegionCursorToIndex(r, edgeIdx)
			})
		}
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepPromptFeedTop(rs values.RunState, _ values.Args) values.RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	target := page.Route().Key() + "/composer"
	if reg, ok := page.RegionByID(target); ok && reg.Focusable() {
		return rs.WithScreen(rs.Screen().FocusRegion(target))
	}
	return rs
}

func (p *Prototype) stepPromptFeedBottom(rs values.RunState, _ values.Args) values.RunState {
	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	prefix := page.Route().Key() + "/"
	feedID, paginationID := prefix+"feed", prefix+"pagination"
	if pagReg, hasPag := page.RegionByID(paginationID); hasPag && pagReg.Focusable() {
		return rs.WithScreen(rs.Screen().FocusRegion(paginationID))
	}
	if feedReg, hasFeed := page.RegionByID(feedID); hasFeed && feedReg.Focusable() && feedReg.Nav().VisibleItems().Len() > 0 {
		screen := rs.Screen().FocusRegion(feedID).UpdateRegion(feedID, func(r values.Region) values.Region {
			return r.Move(values.Motion{Direction: values.DirBottom, Unit: values.UnitEdge})
		})
		return rs.WithScreen(screen)
	}
	return rs
}

func (p *Prototype) stepPromptFeedSubmit(rs values.RunState, args values.Args) values.RunState {
	text := args.String("text", "")
	if text == "" {
		if v, ok := rs.Value("input"); ok {
			text, _ = v.(string)
		}
	}
	if text == "" {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if input, ok := region.Input(); ok {
			text = input.Value()
		}
	}
	if strings.TrimSpace(text) == "" {
		return rs.Fail(fmt.Errorf("enter a prompt to send"))
	}

	page, _ := rs.Screen().Top().Page().FocusedLeaf()
	routeParams := values.Args(page.Route().Params)
	targetPane := strings.TrimSpace(cmp.Or(args.String("targetPane", ""), args.String("pane", ""), routeParams.String("targetPane", "")))
	harness := strings.TrimSpace(cmp.Or(args.String("harness", ""), routeParams.String("harness", "")))
	model := strings.TrimSpace(cmp.Or(args.String("model", ""), routeParams.String("model", "")))
	reasoningLevel := strings.TrimSpace(cmp.Or(args.String("reasoningLevel", ""), routeParams.String("reasoningLevel", "")))
	agentProfile := strings.TrimSpace(cmp.Or(args.String("agentProfile", ""), routeParams.String("agentProfile", "")))

	var message string
	var submittedPaneID string
	if targetPane != "" {
		rs = p.stepPaneSend(rs, values.Args{"pane": targetPane, "text": text, "enter": true})
		if rs.Err() != nil {
			return rs
		}
		submittedPaneID = strings.TrimPrefix(targetPane, data.KindPane+":")
		message = "Sent prompt to " + p.promptFeedPaneLabel(targetPane)
	} else {
		spawnArgs := values.Args{"prompt": text}
		if title := firstPromptLine(text, 60); title != "" {
			spawnArgs["title"] = title
		}
		if harness != "" {
			spawnArgs["harness"] = harness
		}
		if model != "" {
			spawnArgs["model"] = model
		}
		if agentProfile != "" {
			if ref, ok := values.ParseRef(agentProfile); ok && ref.Kind == data.KindAgentProfile {
				spawnArgs["agentProfile"] = ref
			} else {
				spawnArgs["agentProfile"] = values.Ref{Kind: data.KindAgentProfile, ID: strings.TrimPrefix(agentProfile, data.KindAgentProfile+":")}
			}
		}
		if reasoningLevel != "" {
			spawnArgs["env"] = map[string]any{"MTM_REASONING_LEVEL": reasoningLevel}
		}
		if scope := projectScopeRef(p.settings); !scope.IsZero() && scope.Kind == "project" {
			spawnArgs["project"] = scope.ID
		}
		rs = p.stepPaneSpawn(rs, spawnArgs)
		if rs.Err() != nil {
			return rs
		}
		message = "Spawned pane with prompt"
		if out, ok := rs.Value("$prev"); ok {
			if m, ok := out.(values.Map); ok {
				if paneMap, ok := m["pane"].(values.Map); ok {
					submittedPaneID = strings.TrimPrefix(strings.TrimSpace(values.Args(paneMap).String("id", "")), data.KindPane+":")
					if paneTitle := values.Args(paneMap).String("title", ""); paneTitle != "" {
						message = "Spawned " + paneTitle
					}
				}
				if submittedPaneID == "" {
					submittedPaneID = strings.TrimPrefix(strings.TrimSpace(values.Args(m).String("id", "")), data.KindPane+":")
				}
			}
		}
	}

	screen := rs.Screen().UpdateFocusedText(func(t values.TextInput) values.TextInput {
		return t.Clear().EnterNormal()
	})
	if updatedRoute, changed := autoIncludeSubmittedPane(page.Route(), submittedPaneID); changed {
		_, focusedRegion := screen.Top().Page().FocusedLeaf()
		if adopted, err := p.adoptPromptFeedRoute(rs.WithScreen(screen), focusedRegion.ID(), updatedRoute, "composer"); err == nil {
			screen = adopted.UpdateFocusedText(func(t values.TextInput) values.TextInput {
				return t.Clear().EnterNormal()
			})
		}
	} else if refreshed, err := screen.RefreshTop(); err == nil {
		screen = refreshed
	}
	return notify(rs.WithScreen(screen), message, "success")
}

func (p *Prototype) stepPromptFeedClearFilters(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	route := clonePromptFeedRoute(page)
	params := args.Strings("parameters")
	if len(params) == 0 {
		params = []string{"search", "panes", "tasks", "tags", "harnesses", "statuses", "fromDate", "toDate", "page"}
	}
	for _, key := range params {
		switch key {
		case "panes", "tasks", "tags", "harnesses", "statuses":
			route.Params[key] = []string{}
		case "page":
			route.Params[key] = 1
		default:
			route.Params[key] = ""
		}
	}
	route.Params["pageLanding"] = ""
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "")
	if err != nil {
		return rs.Fail(err)
	}
	feedID := screen.Top().Page().Route().Key() + "/feed"
	screen = screen.UpdateRegion(feedID, func(cur values.Region) values.Region {
		if turned, perr := cur.GoToPage(1); perr == nil {
			return turned
		}
		return cur
	})
	if strings.HasSuffix(region.ID(), "/activeFilters") {
		screen = screen.FocusRegion(feedID)
	}
	return notify(rs.WithScreen(screen), "Cleared prompt feed filters", "info")
}

func (p *Prototype) stepPromptFeedRemoveActiveFilter(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	rec, ok := region.Selected()
	if !ok || rec.Kind() != "prompt.active_filter" {
		if af, exists := page.RegionByID(page.Route().Key() + "/activeFilters"); exists {
			rec, ok = af.Selected()
		}
	}
	param := strings.TrimSpace(args.String("parameter", ""))
	value := strings.TrimSpace(args.String("value", ""))
	resetTo := strings.TrimSpace(args.String("resetTo", ""))
	multiple := args.Bool("multiple", false)
	if ok {
		param = cmp.Or(param, strings.TrimSpace(rec.Field("parameter").DisplayText()))
		value = cmp.Or(value, strings.TrimSpace(rec.Field("value").DisplayText()))
		resetTo = cmp.Or(resetTo, strings.TrimSpace(rec.Field("resetTo").DisplayText()))
		if !multiple {
			multiple, _ = rec.Field("multiple").AsBool()
		}
	}
	if param == "" {
		return rs
	}
	route := clonePromptFeedRoute(page)
	if multiple {
		cur := values.Args(route.Params).Strings(param)
		filtered := make([]string, 0, len(cur))
		for _, item := range cur {
			if strings.TrimSpace(item) != value {
				filtered = append(filtered, item)
			}
		}
		route.Params[param] = filtered
	} else {
		route.Params[param] = resetTo
	}
	route.Params["page"] = 1
	route.Params["pageLanding"] = ""
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "")
	if err != nil {
		return rs.Fail(err)
	}
	prefix := screen.Top().Page().Route().Key() + "/"
	screen = screen.UpdateRegion(prefix+"feed", func(cur values.Region) values.Region {
		if turned, perr := cur.GoToPage(1); perr == nil {
			return turned
		}
		return cur
	})
	if afReg, exists := screen.Top().Page().RegionByID(prefix + "activeFilters"); !exists || afReg.Collapsed() || afReg.Nav().VisibleItems().Len() == 0 {
		screen = screen.FocusRegion(prefix + "feed")
	} else {
		screen = screen.FocusRegion(prefix + "activeFilters")
	}
	return notify(rs.WithScreen(screen), "Removed filter", "info")
}

func (p *Prototype) stepPromptFeedFlipCard(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	paneTurnCount := values.Args(turn.Raw()).Int("paneTurnCount", 0)
	paneTurnIndex := values.Args(turn.Raw()).Int("paneTurnIndex", 0)
	rs = p.markTurnReadStatus(rs, turn, "read")
	if p.reader != nil {
		if fresh, lerr := p.reader.Load(turn.Ref()); lerr == nil && !fresh.Ref().IsZero() {
			turn = fresh
		}
	}
	hydrated := p.promptFeedService().HydrateTurn(turn)
	if paneTurnCount > 0 {
		raw := hydrated.Raw()
		raw["paneTurnCount"] = paneTurnCount
		raw["paneTurnIndex"] = paneTurnIndex
		hydrated = hydrated.WithProperties(raw)
	}
	screen := rs.Screen()
	if screen.Top().Page().Route().View == "prompt_feed" {
		if refreshed, rerr := screen.RefreshTop(); rerr == nil {
			screen = refreshed
		}
	}
	ref := hydrated.Ref()
	route := values.Route{View: "prompt_card_overlay", Ref: &ref, Params: values.Map{"turnRecord": hydrated}}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	page = page.WithRegions(func(r values.Region) values.Region {
		if r.ViewKey() == "prompt.card.detail" {
			return r.WithViewParams(values.Map{"turnRecord": hydrated, "dotActive": false})
		}
		return r
	})
	return rs.WithScreen(screen.Push(page))
}

func (p *Prototype) stepPromptFeedPrevPage(rs values.RunState, _ values.Args) values.RunState {
	return p.stepPromptFeedPageDelta(rs, -1)
}

func (p *Prototype) stepPromptFeedNextPage(rs values.RunState, _ values.Args) values.RunState {
	return p.stepPromptFeedPageDelta(rs, 1)
}

func (p *Prototype) stepPromptFeedActivatePagination(rs values.RunState, args values.Args) values.RunState {
	action := strings.TrimSpace(args.String("action", ""))
	if action == "" {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if rec, ok := region.Selected(); ok {
			action = strings.TrimSpace(cmp.Or(rec.Field("action").DisplayText(), rec.Ref().ID))
		}
	}
	switch action {
	case "prev":
		return p.stepPromptFeedPrevPage(rs, args)
	case "next":
		return p.stepPromptFeedNextPage(rs, args)
	case "goto", "status":
		return p.stepPromptFeedGoToPage(rs, args)
	default:
		return rs
	}
}

func (p *Prototype) stepPromptFeedPageDelta(rs values.RunState, delta int) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	route := clonePromptFeedRoute(page)
	curPage := max(1, values.Args(route.Params).Int("page", 1))
	if feedReg, ok := page.RegionByID(route.Key() + "/feed"); ok && feedReg.Nav().Items().IsPaged() {
		if pno := feedReg.Nav().Items().PageNumber(); pno > 0 {
			curPage = pno
		}
	}
	spec := p.promptFeedQuerySpec(route)
	_, totalPages, _, err := p.promptFeedService().CountTurns(spec)
	if err != nil {
		return rs.Fail(err)
	}
	totalPages = max(1, totalPages)
	targetPage := max(1, min(curPage+delta, totalPages))
	if targetPage == curPage && values.Args(route.Params).Int("page", 1) == targetPage {
		return rs
	}
	route.Params["page"] = targetPage
	route.Params["dotFocusTurn"] = ""
	route.Params["dotFocusIdx"] = -1
	route.Params["feedMode"] = "prompt-feed-cards"
	landing := "first"
	if delta < 0 {
		landing = "last"
	}
	route.Params["pageLanding"] = landing
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "feed")
	if err != nil {
		return rs.Fail(err)
	}
	feedID := screen.Top().Page().Route().Key() + "/feed"
	screen = screen.UpdateRegion(feedID, func(cur values.Region) values.Region {
		if turned, perr := cur.GoToPage(targetPage, spec.PageSize); perr == nil {
			cur = turned
		}
		return applyLandingMotion(cur, landing)
	})
	return rs.WithScreen(screen)
}

func applyLandingMotion(r values.Region, landing string) values.Region {
	switch landing {
	case "first":
		return r.Move(values.Motion{Direction: values.DirTop, Unit: values.UnitEdge})
	case "last":
		return r.Move(values.Motion{Direction: values.DirBottom, Unit: values.UnitEdge})
	default:
		return r
	}
}

func applyScreenPageLanding(screen values.Screen) values.Screen {
	page, region := screen.Top().Page().FocusedLeaf()
	landing := strings.TrimSpace(values.Args(page.Route().Params).String("pageLanding", ""))
	if landing == "" {
		return screen
	}
	targetID := region.ID()
	if feedID := page.Route().Key() + "/feed"; targetID != feedID {
		if feedReg, ok := page.RegionByID(feedID); ok && feedReg.Focusable() {
			targetID = feedID
			screen = screen.FocusRegion(feedID)
		}
	}
	return screen.UpdateRegion(targetID, func(r values.Region) values.Region {
		return applyLandingMotion(r, landing)
	})
}

func (p *Prototype) stepTurnContinue(rs values.RunState, args values.Args) values.RunState {
	return p.stepTurnPromptAction(rs, args, "reply")
}

func (p *Prototype) stepTurnSteer(rs values.RunState, args values.Args) values.RunState {
	return p.stepTurnPromptAction(rs, args, "steer")
}

func (p *Prototype) stepTurnViewTerminal(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rs = p.markTurnReadStatus(rs, turn, "read")
	paneRef, err := resolveTurnPaneRef(turn)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	if screen.Top().Z() > 0 && screen.Top().Page().Route().View == "prompt_card_overlay" {
		screen = screen.Pop()
	}
	if screen.Top().Page().Route().View == "prompt_feed" {
		if refreshed, rerr := screen.RefreshTop(); rerr == nil {
			screen = refreshed
		}
	}
	page, err := p.openPageForScreen(values.Route{View: "terminal_overlay", Ref: &paneRef})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.Push(page))
}

func (p *Prototype) stepTurnStar(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rs = p.stepRecordCapability(rs, values.Args{"record": turn.Ref()}, "record.star")
	if rs.Err() != nil {
		return rs
	}
	top := rs.Screen().Top().Page()
	if top.Route().View == "prompt_card_overlay" && p.reader != nil {
		if updated, lerr := p.reader.Load(turn.Ref()); lerr == nil {
			hydrated := p.promptFeedService().HydrateTurn(updated)
			contentID := top.Route().Key() + "/content"
			rs = rs.WithScreen(rs.Screen().UpdateRegion(contentID, func(r values.Region) values.Region {
				return r.WithViewParams(values.Map{"turnRecord": hydrated})
			}))
		}
	}
	return rs
}

func (p *Prototype) resolvePromptFeedTurn(rs values.RunState, args values.Args) (values.Record, error) {
	for _, key := range []string{"ref", "turn"} {
		if rec, ok := args[key].(values.Record); ok && !rec.Ref().IsZero() {
			return rec, nil
		}
		if ref, ok := args.Ref(key); ok && !ref.IsZero() {
			return p.reader.Load(ref)
		}
	}
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if routeRef := page.Route().Ref; routeRef != nil && routeRef.Kind == data.KindTurn {
		return p.reader.Load(*routeRef)
	}
	if topRef := rs.Screen().Top().Page().Route().Ref; topRef != nil && topRef.Kind == data.KindTurn {
		return p.reader.Load(*topRef)
	}
	if rec, ok := region.Selected(); ok && rec.Kind() == data.KindTurn {
		return rec, nil
	}
	if turnID := strings.TrimSpace(values.Args(page.Route().Params).String("dotFocusTurn", "")); turnID != "" && p.reader != nil {
		return p.reader.Load(values.Ref{Kind: data.KindTurn, ID: strings.TrimPrefix(turnID, data.KindTurn+":")})
	}
	if sub, ok := rs.Value("$subject"); ok {
		if rec, ok := sub.(values.Record); ok && rec.Kind() == data.KindTurn {
			return rec, nil
		}
		if ref, ok := (values.Args{"ref": sub}).Ref("ref"); ok && ref.Kind == data.KindTurn {
			return p.reader.Load(ref)
		}
	}
	return values.Record{}, fmt.Errorf("select a turn first")
}

func resolveTurnPaneRef(turn values.Record) (values.Ref, error) {
	if ref, ok := turn.Field("pane").AsRef(); ok && !ref.IsZero() {
		return ref, nil
	}
	raw := strings.TrimSpace(turn.Field("pane").DisplayText())
	if raw == "" {
		return values.Ref{}, fmt.Errorf("turn %s has no linked pane", turn.Ref())
	}
	if ref, ok := values.ParseRef(raw); ok && !ref.IsZero() {
		return ref, nil
	}
	return values.Ref{Kind: data.KindPane, ID: strings.TrimPrefix(raw, data.KindPane+":")}, nil
}

func (p *Prototype) promptFeedPaneLabel(paneID string) string {
	if strings.TrimSpace(paneID) == "" {
		return "New Pane"
	}
	return p.promptFeedEntityLabel(data.KindPane, paneID, "Pane")
}

func (p *Prototype) promptFeedEntityLabel(kind, rawID, fallbackPrefix string) string {
	id := strings.TrimPrefix(strings.TrimSpace(rawID), kind+":")
	if id == "" {
		return fallbackPrefix
	}
	if p.reader != nil {
		if rec, err := p.reader.Load(values.Ref{Kind: kind, ID: id}); err == nil && !rec.Ref().IsZero() {
			if title := strings.TrimSpace(rec.HumanTitle()); title != "" && title != id {
				return title
			}
		}
		if set, err := p.reader.Query(values.QuerySpec{Kind: kind, IncludeArchived: true}); err == nil {
			for _, rec := range set.Items() {
				if rec.Ref().ID == id {
					if title := strings.TrimSpace(rec.HumanTitle()); title != "" && title != id {
						return title
					}
					break
				}
			}
		}
	}
	if fallbackPrefix == "" {
		return id
	}
	if runes := []rune(id); len(runes) > 6 {
		return fallbackPrefix + " " + string(runes[:6])
	}
	return fallbackPrefix + " " + id
}

func firstPromptLine(text string, maxRunes int) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		runes := []rune(line)
		if len(runes) > maxRunes && maxRunes > 1 {
			return string(runes[:maxRunes-1]) + "…"
		}
		return line
	}
	return ""
}
