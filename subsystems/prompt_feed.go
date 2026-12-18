package subsystems

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/promptfeed"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

// registerPromptFeedProjections registers collection projections used by
// prompt_feed and prompt_card_overlay.
func (p *Prototype) registerPromptFeedProjections() {
	p.ui.RegisterCollectionProjection("promptFeed.turns", p.projectPromptFeedTurns)
	p.ui.RegisterCollectionProjection("promptFeed.turnDots", p.projectPromptFeedTurnDots)
	p.ui.RegisterCollectionProjection("promptFeed.pagination", p.projectPromptFeedPagination)
}

// registerPromptFeedSteps registers all Prompt Feed, Turn, and Artifact Dot verbs.
func (p *Prototype) registerPromptFeedSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["promptFeed.submit"] = p.stepPromptFeedSubmit
	steps["promptFeed.clearFilters"] = p.stepPromptFeedClearFilters
	steps["promptFeed.flipCard"] = p.stepPromptFeedFlipCard
	steps["promptFeed.prevPage"] = p.stepPromptFeedPrevPage
	steps["promptFeed.nextPage"] = p.stepPromptFeedNextPage
	steps["promptFeed.activatePagination"] = p.stepPromptFeedActivatePagination
	steps["turn.continue"] = p.stepTurnContinue
	steps["turn.reply"] = p.stepTurnContinue
	steps["turn.steer"] = p.stepTurnSteer
	steps["turn.viewTerminal"] = p.stepTurnViewTerminal
	steps["dot.open"] = p.stepDotOpen
	steps["dot.openBrowser"] = p.stepDotOpenBrowser
	steps["dot.reveal"] = p.stepDotReveal
	steps["dot.copyTarget"] = p.stepDotCopyTarget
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

func (p *Prototype) promptFeedQuerySpec(route values.Route) promptfeed.QueryFilterSpec {
	args := values.Args(route.Params)
	return promptfeed.QueryFilterSpec{
		Search:    strings.TrimSpace(args.String("search", "")),
		Panes:     args.Strings("panes"),
		Tags:      args.Strings("tags"),
		Harnesses: args.Strings("harnesses"),
		Statuses:  args.Strings("statuses"),
		FromDate:  strings.TrimSpace(args.String("fromDate", "")),
		ToDate:    strings.TrimSpace(args.String("toDate", "")),
		Sort:      strings.TrimSpace(args.String("sort", "createdAt desc")),
		Page:      max(1, args.Int("page", 1)),
		PageSize:  p.promptFeedPageSize(args, p.promptFeedViewportHeight(args)),
	}
}

func (p *Prototype) projectPromptFeedTurns(route values.Route, _ values.Record) (values.RecordSet, error) {
	spec := p.promptFeedQuerySpec(route)
	set, err := promptfeed.NewService(p.reader).QueryTurns(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	return set.WithReader(promptFeedPager{inner: p.reader, spec: spec}), nil
}

func (p *Prototype) projectPromptFeedPagination(route values.Route, _ values.Record) (values.RecordSet, error) {
	spec := p.promptFeedQuerySpec(route)
	set, err := promptfeed.NewService(p.reader).QueryTurns(spec)
	if err != nil {
		return values.RecordSet{}, err
	}
	totalItems := set.TotalItems()
	totalPages := max(1, set.TotalPages())
	page := min(max(1, set.PageNumber()), totalPages)
	hasPrev := page > 1
	hasNext := page < totalPages

	prevTone := "dim"
	if hasPrev {
		prevTone = "accent"
	}
	nextTone := "dim"
	if hasNext {
		nextTone = "accent"
	}
	statusTone := "muted"
	statusTitle := fmt.Sprintf("Page %d / %d · %d turns", page, totalPages, totalItems)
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
				"title":      title,
				"tone":       tone,
				"disabled":   disabled,
				"active":     active,
				"action":     action,
				"page":       page,
				"totalPages": totalPages,
				"totalItems": totalItems,
				"hasPrev":    hasPrev,
				"hasNext":    hasNext,
			},
			nil,
			nil,
		)
	}
	rows := []values.Record{
		pill("prev", "◀ Prev", prevTone, "prev", !hasPrev, hasPrev),
		pill("status", statusTitle, statusTone, "status", true, false),
		pill("next", "Next ▶", nextTone, "next", !hasNext, hasNext),
	}
	return values.NewRecordSet(rows, nil), nil
}

func (p *Prototype) projectPromptFeedTurnDots(route values.Route, subject values.Record) (values.RecordSet, error) {
	var turnRef values.Ref
	switch {
	case route.Ref != nil && !route.Ref.IsZero():
		turnRef = *route.Ref
	default:
		if ref, ok := values.Args(route.Params).Ref("turn"); ok && !ref.IsZero() {
			turnRef = ref
		} else if !subject.Ref().IsZero() {
			turnRef = subject.Ref()
		}
	}
	if turnRef.IsZero() {
		return values.NewRecordSet(nil, p.reader), nil
	}
	svc := promptfeed.NewService(p.reader)
	dots, err := svc.DotsForTurn(turnRef)
	if err != nil {
		return values.RecordSet{}, err
	}
	if route.Params != nil {
		if _, has := route.Params["turnRecord"].(values.Record); !has {
			var turn values.Record
			if !subject.Ref().IsZero() && subject.Ref() == turnRef {
				turn = subject
			} else if loaded, lerr := p.reader.Load(turnRef); lerr == nil && !loaded.Ref().IsZero() {
				turn = loaded
			}
			if !turn.Ref().IsZero() {
				route.Params["turnRecord"] = svc.HydrateTurn(turn)
			}
		}
	}
	reader := dotFactReader{inner: p.reader}
	rows := make([]values.Record, 0, len(dots))
	for _, dot := range dots {
		rows = append(rows, values.DotToRecord(dot).WithReader(reader))
	}
	return values.NewRecordSet(rows, reader), nil
}

// promptFeedPager routes NextPage/PrevPage on a promptFeed.turns RecordSet back
// through promptfeed.Service so filters, sort, paneTitle, and lazy dot
// hydration are preserved on every page.
type promptFeedPager struct {
	inner values.GraphReader
	spec  promptfeed.QueryFilterSpec
}

func (r promptFeedPager) Load(ref values.Ref) (values.Record, error) { return r.inner.Load(ref) }
func (r promptFeedPager) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	return r.inner.Related(from, targetKind)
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
		set, err := promptfeed.NewService(r.inner).QueryTurns(next)
		if err != nil {
			return values.RecordSet{}, err
		}
		return set.WithReader(promptFeedPager{inner: r.inner, spec: next}), nil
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

// dotFactReader exposes truthful per-dot binding facts on projected turn.dot
// records so bindings and the sticky footer adapt to each dot's capabilities.
type dotFactReader struct {
	inner values.GraphReader
}

func (r dotFactReader) Load(ref values.Ref) (values.Record, error) { return r.inner.Load(ref) }
func (r dotFactReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return r.inner.Query(spec)
}
func (r dotFactReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	return r.inner.Related(from, targetKind)
}
func (r dotFactReader) Schema(kind string) (values.Schema, bool) { return r.inner.Schema(kind) }
func (r dotFactReader) Rev() int64                               { return r.inner.Rev() }

func (r dotFactReader) RecordBindingFactNames(rec values.Record) []string {
	names := []string{"dotKind", "hasUrl", "hasPath", "hasRef", "canOpenBrowser", "canReveal"}
	if src, ok := r.inner.(interface{ RecordBindingFactNames(values.Record) []string }); ok {
		names = append(names, src.RecordBindingFactNames(rec)...)
	}
	return names
}

func (r dotFactReader) RecordBindingFacts(rec values.Record) values.Map {
	facts := values.Map{}
	if src, ok := r.inner.(interface {
		RecordBindingFacts(values.Record) values.Map
	}); ok {
		maps.Copy(facts, src.RecordBindingFacts(rec))
	}
	if rec.Kind() != "turn.dot" {
		return facts
	}
	dotKind := strings.TrimSpace(rec.Field("dotKind").DisplayText())
	hasURL := strings.TrimSpace(rec.Field("url").DisplayText()) != ""
	hasPath := strings.TrimSpace(rec.Field("path").DisplayText()) != ""
	hasRef := strings.TrimSpace(rec.Field("targetRef").DisplayText()) != ""
	canOpenBrowser := hasURL || dotKind == values.DotKindLink || (dotKind == values.DotKindFile && hasPath)
	facts["dotKind"] = dotKind
	facts["hasUrl"] = hasURL
	facts["hasPath"] = hasPath
	facts["hasRef"] = hasRef
	facts["canOpenBrowser"] = canOpenBrowser
	facts["canReveal"] = hasPath
	return facts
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

	var message string
	if targetPane != "" {
		rs = p.stepPaneSend(rs, values.Args{
			"pane":  targetPane,
			"text":  text,
			"enter": true,
		})
		if rs.Err() != nil {
			return rs
		}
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
					if paneTitle := values.Args(paneMap).String("title", ""); paneTitle != "" {
						message = "Spawned " + paneTitle
					}
				}
			}
		}
	}

	screen := rs.Screen().UpdateFocusedText(func(t values.TextInput) values.TextInput {
		return t.Clear().EnterNormal()
	})
	if refreshed, err := screen.RefreshTop(); err == nil {
		screen = refreshed
	}
	return notify(rs.WithScreen(screen), message, "success")
}

func (p *Prototype) stepPromptFeedClearFilters(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	route := page.Route()
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	params := args.Strings("parameters")
	if len(params) == 0 {
		params = []string{"search", "panes", "tags", "harnesses", "statuses", "fromDate", "toDate", "page"}
	}
	for _, key := range params {
		switch key {
		case "panes", "tags", "harnesses", "statuses":
			route.Params[key] = []string{}
		case "page":
			route.Params[key] = 1
		default:
			route.Params[key] = ""
		}
	}
	next, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen().AdoptRegionPage(region.ID(), next)
	feedID := next.Route().Key() + "/feed"
	screen = screen.UpdateRegion(feedID, func(cur values.Region) values.Region {
		if turned, perr := cur.GoToPage(1); perr == nil {
			return turned
		}
		return cur
	})
	return notify(rs.WithScreen(screen), "Cleared prompt feed filters", "info")
}

func (p *Prototype) stepPromptFeedFlipCard(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	hydrated := promptfeed.NewService(p.reader).HydrateTurn(turn)
	ref := hydrated.Ref()
	route := values.Route{
		View:   "prompt_card_overlay",
		Ref:    &ref,
		Params: values.Map{"turnRecord": hydrated},
	}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	page = page.WithRegions(func(r values.Region) values.Region {
		if r.ViewKey() == "prompt.card.detail" {
			return r.WithViewParams(values.Map{"turnRecord": hydrated})
		}
		return r
	})
	return rs.WithScreen(rs.Screen().Push(page))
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
	default:
		return rs
	}
}

func (p *Prototype) stepPromptFeedPageDelta(rs values.RunState, delta int) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	route := page.Route()
	route.Params = maps.Clone(route.Params)
	if route.Params == nil {
		route.Params = values.Map{}
	}
	curPage := max(1, values.Args(route.Params).Int("page", 1))
	if feedReg, ok := page.RegionByID(route.Key() + "/feed"); ok && feedReg.Nav().Items().IsPaged() {
		if pno := feedReg.Nav().Items().PageNumber(); pno > 0 {
			curPage = pno
		}
	}
	spec := p.promptFeedQuerySpec(route)
	set, err := promptfeed.NewService(p.reader).QueryTurns(spec)
	if err != nil {
		return rs.Fail(err)
	}
	totalPages := max(1, set.TotalPages())
	targetPage := max(1, min(curPage+delta, totalPages))
	if targetPage == curPage && values.Args(route.Params).Int("page", 1) == targetPage {
		return rs
	}
	route.Params["page"] = targetPage
	next, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen().AdoptRegionPage(region.ID(), next)
	feedID := next.Route().Key() + "/feed"
	screen = screen.UpdateRegion(feedID, func(cur values.Region) values.Region {
		if turned, perr := cur.GoToPage(targetPage, spec.PageSize); perr == nil {
			return turned
		}
		return cur
	})
	return rs.WithScreen(screen)
}

func (p *Prototype) stepTurnContinue(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	paneRef, err := resolveTurnPaneRef(turn)
	if err != nil {
		return rs.Fail(err)
	}

	screen := rs.Screen()
	if screen.Top().Z() > 0 && screen.Top().Page().Route().View == "prompt_card_overlay" {
		screen = screen.Pop()
	}
	page, region := screen.Top().Page().FocusedLeaf()
	if page.Route().View == "prompt_feed" {
		route := page.Route()
		route.Params = maps.Clone(route.Params)
		if route.Params == nil {
			route.Params = values.Map{}
		}
		route.Params["targetPane"] = paneRef.ID
		next, err := p.openPageForScreen(route)
		if err != nil {
			return rs.Fail(err)
		}
		screen = screen.AdoptRegionPage(region.ID(), next)
		screen = screen.FocusRegion(next.Route().Key() + "/composer")
		screen = screen.UpdateFocusedText(values.TextInput.EnterInsert)
		return notify(rs.WithScreen(screen), "Replying to "+p.promptFeedPaneLabel(paneRef.ID), "info")
	}

	text := strings.TrimSpace(cmp.Or(args.String("text", ""), args.String("message", "")))
	if text == "" {
		if v, ok := rs.Value("input"); ok {
			text = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if text == "" {
		return rs.WithScreen(screen).Invoke(values.Command{
			Verb: "input.open",
			Args: values.Args{
				"label":       "Reply to " + p.promptFeedPaneLabel(paneRef.ID),
				"submitVerb":  "turn.continue",
				"submitField": "text",
				"ref":         turn.Ref(),
			},
		})
	}
	rs = p.stepPaneSend(rs.WithScreen(screen), values.Args{"pane": paneRef.ID, "text": text, "enter": true})
	if rs.Err() != nil {
		return rs
	}
	return notify(rs, "Sent reply to "+p.promptFeedPaneLabel(paneRef.ID), "success")
}

func (p *Prototype) stepTurnSteer(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	paneRef, err := resolveTurnPaneRef(turn)
	if err != nil {
		return rs.Fail(err)
	}
	text := strings.TrimSpace(cmp.Or(args.String("text", ""), args.String("message", "")))
	if text == "" {
		if v, ok := rs.Value("input"); ok {
			text = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if text == "" {
		return rs.Invoke(values.Command{
			Verb: "input.open",
			Args: values.Args{
				"label":       "Steer " + p.promptFeedPaneLabel(paneRef.ID),
				"submitVerb":  "turn.steer",
				"submitField": "text",
				"ref":         turn.Ref(),
			},
		})
	}
	rs = p.stepPaneSend(rs, values.Args{"pane": paneRef.ID, "text": text, "enter": true})
	if rs.Err() != nil {
		return rs
	}
	return notify(rs, "Steered "+p.promptFeedPaneLabel(paneRef.ID), "success")
}

func (p *Prototype) stepTurnViewTerminal(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	paneRef, err := resolveTurnPaneRef(turn)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	if screen.Top().Z() > 0 && screen.Top().Page().Route().View == "prompt_card_overlay" {
		screen = screen.Pop()
	}
	route := values.Route{View: "terminal_overlay", Ref: &paneRef}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen.Push(page))
}

func (p *Prototype) stepDotOpen(rs values.RunState, args values.Args) values.RunState {
	dot, err := p.resolveDotRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	dotKind := strings.TrimSpace(cmp.Or(args.String("dotKind", ""), dot.Field("dotKind").DisplayText()))
	url := strings.TrimSpace(cmp.Or(args.String("url", ""), dot.Field("url").DisplayText()))
	localPath := strings.TrimSpace(cmp.Or(args.String("path", ""), dot.Field("path").DisplayText()))
	targetRefStr := strings.TrimSpace(cmp.Or(args.String("targetRef", ""), dot.Field("targetRef").DisplayText()))

	if dotKind == values.DotKindLink && url != "" {
		return p.openExternalTarget(rs, url)
	}
	if dotKind == values.DotKindFile && localPath != "" {
		absPath, err := resolveAbsolutePath(localPath)
		if err != nil {
			return rs.Fail(err)
		}
		return p.openExternalTarget(rs, absPath)
	}
	if targetRefStr != "" {
		if ref, ok := values.ParseRef(targetRefStr); ok && !ref.IsZero() {
			screen := rs.Screen()
			if screen.Top().Z() > 0 && screen.Top().Page().Route().View == "prompt_card_overlay" {
				screen = screen.Pop()
			}
			return rs.WithScreen(screen).Invoke(values.Command{
				Verb: "route.open",
				Args: values.Args{"ref": ref, "behaviorSlot": "open"},
			})
		}
	}
	if url != "" {
		return p.openExternalTarget(rs, url)
	}
	if localPath != "" {
		absPath, err := resolveAbsolutePath(localPath)
		if err != nil {
			return rs.Fail(err)
		}
		return p.openExternalTarget(rs, absPath)
	}
	return rs.Fail(fmt.Errorf("artifact dot has no target to open"))
}

func (p *Prototype) stepDotOpenBrowser(rs values.RunState, args values.Args) values.RunState {
	dot, err := p.resolveDotRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	target := strings.TrimSpace(cmp.Or(args.String("url", ""), dot.Field("url").DisplayText()))
	if target == "" {
		rawPath := strings.TrimSpace(cmp.Or(args.String("path", ""), dot.Field("path").DisplayText(), args.String("target", ""), dot.Field("target").DisplayText()))
		if rawPath == "" {
			return rs.Fail(fmt.Errorf("artifact dot has no URL or file path to open"))
		}
		if isURLTarget(rawPath) {
			target = rawPath
		} else {
			absPath, err := resolveAbsolutePath(rawPath)
			if err != nil {
				return rs.Fail(err)
			}
			target = absPath
		}
	}
	return p.openExternalTarget(rs, target)
}

func (p *Prototype) stepDotReveal(rs values.RunState, args values.Args) values.RunState {
	dot, err := p.resolveDotRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rawPath := strings.TrimSpace(cmp.Or(args.String("path", ""), dot.Field("path").DisplayText()))
	if rawPath == "" {
		if candidate := strings.TrimSpace(dot.Field("target").DisplayText()); candidate != "" && !isURLTarget(candidate) {
			rawPath = candidate
		}
	}
	if rawPath == "" {
		return rs.Fail(fmt.Errorf("artifact dot has no local path to reveal"))
	}
	absPath, err := resolveAbsolutePath(rawPath)
	if err != nil {
		return rs.Fail(err)
	}
	if p.shell == nil {
		return rs.Fail(fmt.Errorf("shell runner not available"))
	}
	res := p.shell.Run(context.Background(), shellio.Request{Argv: []string{"open", "-R", absPath}})
	if !res.OK() {
		return rs.Fail(fmt.Errorf("reveal %s: %s", absPath, cmp.Or(res.Error, strings.TrimSpace(res.Stderr), fmt.Sprintf("exit %d", res.ExitCode))))
	}
	return notify(rs.WithValue("", absPath), "Revealed "+absPath, "success")
}

func (p *Prototype) stepDotCopyTarget(rs values.RunState, args values.Args) values.RunState {
	dot, err := p.resolveDotRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	dotKind := strings.TrimSpace(dot.Field("dotKind").DisplayText())
	url := strings.TrimSpace(dot.Field("url").DisplayText())
	rawPath := strings.TrimSpace(dot.Field("path").DisplayText())
	targetRef := strings.TrimSpace(dot.Field("targetRef").DisplayText())
	fallback := strings.TrimSpace(dot.Field("target").DisplayText())

	var text, clipKind string
	switch {
	case dotKind == values.DotKindLink && url != "":
		text, clipKind = url, "url"
	case rawPath != "":
		absPath, err := resolveAbsolutePath(rawPath)
		if err != nil {
			absPath = rawPath
		}
		text, clipKind = absPath, data.ClipKindPath
	case url != "":
		text, clipKind = url, "url"
	case targetRef != "":
		text, clipKind = targetRef, data.ClipKindRef
	case fallback != "":
		text, clipKind = fallback, "text"
	default:
		return rs.Fail(fmt.Errorf("artifact dot has nothing to copy"))
	}

	val := clipboard.NewValue(clipboard.ValueSpec{
		Text:   text,
		Kind:   clipKind,
		Field:  "target",
		Origin: rs.Screen().Top().Page().Title(),
	})
	if err := p.yankRegister(val); err != nil {
		return rs.Fail(err)
	}
	note, tone := p.copyToSystem(val)
	return notify(rs.WithValue("", text), "Copied "+text+note, tone)
}

func (p *Prototype) openExternalTarget(rs values.RunState, target string) values.RunState {
	if p.shell == nil {
		return rs.Fail(fmt.Errorf("shell runner not available"))
	}
	res := p.shell.Run(context.Background(), shellio.Request{Argv: []string{"open", target}})
	if !res.OK() {
		return rs.Fail(fmt.Errorf("open %s: %s", target, cmp.Or(res.Error, strings.TrimSpace(res.Stderr), fmt.Sprintf("exit %d", res.ExitCode))))
	}
	return notify(rs.WithValue("", target), "Opened "+target, "success")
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

func (p *Prototype) resolveDotRecord(rs values.RunState, args values.Args) (values.Record, error) {
	for _, key := range []string{"dot", "record"} {
		if rec, ok := args[key].(values.Record); ok {
			return rec, nil
		}
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if rec, ok := region.Selected(); ok && rec.Kind() == "turn.dot" {
		return rec, nil
	}
	if sub, ok := rs.Value("$subject"); ok {
		if rec, ok := sub.(values.Record); ok && rec.Kind() == "turn.dot" {
			return rec, nil
		}
	}
	return values.Record{}, fmt.Errorf("select an artifact dot")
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
	id := strings.TrimPrefix(strings.TrimSpace(paneID), data.KindPane+":")
	if id == "" {
		return "New Pane"
	}
	if p.reader != nil {
		if rec, err := p.reader.Load(values.Ref{Kind: data.KindPane, ID: id}); err == nil && !rec.Ref().IsZero() {
			if title := strings.TrimSpace(rec.HumanTitle()); title != "" && title != id {
				return title
			}
		}
		if set, err := p.reader.Query(values.QuerySpec{Kind: data.KindPane, IncludeArchived: true}); err == nil {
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
	if runes := []rune(id); len(runes) > 6 {
		return "Pane " + string(runes[:6])
	}
	return "Pane " + id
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

func resolveAbsolutePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty path")
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if trimmed == "~" {
				trimmed = home
			} else {
				trimmed = filepath.Join(home, trimmed[2:])
			}
		}
	}
	return filepath.Abs(trimmed)
}

func isURLTarget(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "file://")
}
