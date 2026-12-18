package subsystems

import (
	"cmp"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/promptfeed"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) promptFeedViewMode(route values.Route) string {
	mode := strings.ToLower(strings.TrimSpace(values.Args(route.Params).String("viewMode", "")))
	if mode == "panes" || mode == "turns" {
		return mode
	}
	if p.settings != nil {
		if configured := strings.ToLower(strings.TrimSpace(p.settings.String("promptFeed.viewMode", "panes"))); configured == "turns" {
			return "turns"
		}
	}
	return "panes"
}

func (p *Prototype) stepTurnPromptAction(rs values.RunState, args values.Args, action string) values.RunState {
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
		if v, ok := rs.Value("input"); ok && v != nil {
			text = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if text == "" {
		return p.openPromptReplyOverlay(rs, turn, paneRef, action)
	}
	rs = p.stepPaneSend(rs, values.Args{"pane": paneRef.ID, "text": text, "enter": true})
	if rs.Err() != nil {
		return rs
	}
	msg := "Sent reply to " + p.promptFeedPaneLabel(paneRef.ID)
	if action == "steer" {
		msg = "Steered " + p.promptFeedPaneLabel(paneRef.ID)
	}
	return notify(rs, msg, "success")
}

func (p *Prototype) openPromptReplyOverlay(rs values.RunState, turn values.Record, paneRef values.Ref, action string) values.RunState {
	paneLabel := p.promptFeedPaneLabel(paneRef.ID)
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "steer" {
		action = "reply"
	}
	composerTitle := "✦ Reply to " + paneLabel
	placeholder := "Write a follow-up prompt… (Enter / Ctrl+S to send · Esc -> normal · Esc again to close)"
	if action == "steer" {
		composerTitle = "✦ Steer " + paneLabel
		placeholder = "Write a steering instruction… (Enter / Ctrl+S to send · Esc -> normal · Esc again to close)"
	}
	turnRef := turn.Ref()
	route := values.Route{
		View: "prompt_reply_overlay",
		Ref:  &turnRef,
		Params: values.Map{
			"paneID":        paneRef.ID,
			"paneLabel":     paneLabel,
			"replyAction":   action,
			"composerTitle": composerTitle,
			"placeholder":   placeholder,
		},
	}
	page, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(rs.Screen().Push(page))
}

func (p *Prototype) stepPromptReplySubmit(rs values.RunState, args values.Args) values.RunState {
	text := args.String("text", "")
	if text == "" {
		if v, ok := rs.Value("input"); ok && v != nil {
			text, _ = v.(string)
			if text == "" {
				text = fmt.Sprint(v)
			}
		}
	}
	if text == "" {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if in, ok := region.Input(); ok {
			text = in.Value()
		}
	}
	if strings.TrimSpace(text) == "" {
		return rs.Fail(fmt.Errorf("enter a message to send"))
	}

	topPage := rs.Screen().Top().Page()
	routeParams := values.Args(topPage.Route().Params)
	paneID := strings.TrimSpace(cmp.Or(args.String("pane", ""), args.String("paneID", ""), routeParams.String("paneID", "")))
	if paneID == "" && topPage.Route().Ref != nil && topPage.Route().Ref.Kind == data.KindTurn && p.reader != nil {
		if turn, err := p.reader.Load(*topPage.Route().Ref); err == nil {
			if paneRef, perr := resolveTurnPaneRef(turn); perr == nil {
				paneID = paneRef.ID
			}
		}
	}
	if paneID == "" {
		return rs.Fail(fmt.Errorf("target pane is required"))
	}

	action := strings.ToLower(strings.TrimSpace(cmp.Or(args.String("replyAction", ""), routeParams.String("replyAction", ""), "reply")))
	label := strings.TrimSpace(cmp.Or(routeParams.String("paneLabel", ""), p.promptFeedPaneLabel(paneID)))

	rs = p.stepPaneSend(rs, values.Args{"pane": paneID, "text": text, "enter": true})
	if rs.Err() != nil {
		return rs
	}

	screen := rs.Screen()
	if screen.Top().Z() > 0 && screen.Top().Page().Route().View == "prompt_reply_overlay" {
		screen = screen.Pop()
	}
	if topPage, topRegion := screen.Top().Page().FocusedLeaf(); topPage.Route().View == "prompt_feed" {
		if updatedRoute, changed := autoIncludeSubmittedPane(topPage.Route(), paneID); changed {
			if adopted, err := p.adoptPromptFeedRoute(rs.WithScreen(screen), topRegion.ID(), updatedRoute, ""); err == nil {
				screen = adopted
			}
		} else if refreshed, err := screen.RefreshTop(); err == nil {
			screen = refreshed
		}
	} else if refreshed, err := screen.RefreshTop(); err == nil {
		screen = refreshed
	}
	msg := "Sent reply to " + label
	if action == "steer" {
		msg = "Steered " + label
	}
	return notify(rs.WithScreen(screen), msg, "success")
}

func (p *Prototype) stepPromptFeedToggleViewMode(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	nextMode := strings.ToLower(strings.TrimSpace(args.String("viewMode", "")))
	if nextMode != "panes" && nextMode != "turns" {
		if p.promptFeedViewMode(page.Route()) == "panes" {
			nextMode = "turns"
		} else {
			nextMode = "panes"
		}
	}

	route := clonePromptFeedRoute(page)
	route.Params["viewMode"] = nextMode
	route.Params["page"] = 1
	route.Params["pageLanding"] = ""
	route.Params["dotFocusTurn"] = ""
	route.Params["dotFocusIdx"] = -1
	route.Params["feedMode"] = "prompt-feed-cards"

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
	msg := "Prompt Feed: Panes view (1 card per pane)"
	if nextMode == "turns" {
		msg = "Prompt Feed: All Turns view"
	}
	return notify(rs.WithScreen(screen), msg, "info")
}

func promptFeedPaneTurnIndices(route values.Route) map[string]int {
	raw, ok := route.Params["paneTurnIndex"]
	if !ok || raw == nil {
		return nil
	}
	out := map[string]int{}
	switch typed := raw.(type) {
	case map[string]int:
		for k, v := range typed {
			if norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(k), data.KindPane+":")); norm != "" && v > 0 {
				out[norm] = v
			}
		}
	case values.Map:
		for k, v := range typed {
			if n := values.Args(values.Map{"v": v}).Int("v", 0); n > 0 {
				if norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(k), data.KindPane+":")); norm != "" {
					out[norm] = n
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p *Prototype) stepPromptFeedPaneTurnStep(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	delta := args.Int("delta", 0)
	to := strings.ToLower(strings.TrimSpace(args.String("to", "")))
	if delta == 0 && to != "latest" {
		return rs
	}

	if page.Route().View == "prompt_card_overlay" {
		return p.stepFlippedOverlayPaneTurn(rs, page, delta, to)
	}
	if page.Route().View != "prompt_feed" || p.promptFeedViewMode(page.Route()) != "panes" {
		return rs
	}
	rec, ok := region.Selected()
	if !ok || rec.Kind() != data.KindTurn {
		return rs
	}
	total := values.Args(rec.Raw()).Int("paneTurnCount", 0)
	if total <= 1 {
		return rs
	}
	paneRef, err := resolveTurnPaneRef(rec)
	if err != nil {
		return rs
	}
	paneKey := strings.ToLower(strings.TrimSpace(paneRef.ID))
	curIdx := values.Args(rec.Raw()).Int("paneTurnIndex", 0)
	nextIdx := 0
	if to != "latest" {
		nextIdx = max(0, min(curIdx+delta, total-1))
	}
	if nextIdx == curIdx {
		return rs
	}

	savedCursor := region.Nav().Window().Cursor
	route := clonePromptFeedRoute(page)
	indices := promptFeedPaneTurnIndices(route)
	if indices == nil {
		indices = map[string]int{}
	} else {
		indices = maps.Clone(indices)
	}
	if nextIdx == 0 {
		delete(indices, paneKey)
	} else {
		indices[paneKey] = nextIdx
	}
	route.Params["paneTurnIndex"] = indices
	route.Params["pageLanding"] = ""
	route.Params["dotFocusTurn"] = ""
	route.Params["dotFocusIdx"] = -1
	route.Params["feedMode"] = "prompt-feed-cards"

	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "feed")
	if err != nil {
		return rs.Fail(err)
	}
	feedID := screen.Top().Page().Route().Key() + "/feed"
	screen = screen.UpdateRegion(feedID, func(r values.Region) values.Region {
		return moveRegionCursorToIndex(r, savedCursor)
	})
	return rs.WithScreen(screen)
}

func (p *Prototype) stepFlippedOverlayPaneTurn(rs values.RunState, overlayPage values.Page, delta int, to string) values.RunState {
	var curTurn values.Record
	if content, ok := overlayPage.RegionByID(overlayPage.Route().Key() + "/content"); ok {
		if rec, ok := content.ViewParams()["turnRecord"].(values.Record); ok && !rec.Ref().IsZero() {
			curTurn = rec
		}
	}
	if curTurn.Ref().IsZero() {
		loaded, err := p.resolvePromptFeedTurn(rs, nil)
		if err != nil {
			return rs
		}
		curTurn = loaded
	}
	paneRef, err := resolveTurnPaneRef(curTurn)
	if err != nil {
		return rs
	}
	curIdx := values.Args(curTurn.Raw()).Int("paneTurnIndex", 0)
	total := values.Args(curTurn.Raw()).Int("paneTurnCount", 0)
	nextIdx := 0
	if to != "latest" {
		if total > 0 {
			nextIdx = max(0, min(curIdx+delta, total-1))
		} else {
			nextIdx = max(0, curIdx+delta)
		}
	}
	baseSpec := promptfeed.QueryFilterSpec{DedupeTurns: true, GroupByPane: true}
	for _, layer := range rs.Screen().Layers() {
		if layer.Page().Route().View == "prompt_feed" {
			baseSpec = p.promptFeedQuerySpec(layer.Page().Route())
			break
		}
	}
	nextRec, resolvedIdx, resolvedTotal, ok := p.promptFeedService().PaneTurnAt(baseSpec, paneRef.ID, nextIdx)
	if !ok || (resolvedTotal <= 1 && nextRec.Ref() == curTurn.Ref()) || (resolvedIdx == curIdx && nextRec.Ref() == curTurn.Ref()) {
		return rs
	}
	ref := nextRec.Ref()
	route := values.Route{View: "prompt_card_overlay", Ref: &ref, Params: values.Map{"turnRecord": nextRec}}
	nextPage, err := p.openPageForScreen(route)
	if err != nil {
		return rs.Fail(err)
	}
	nextPage = nextPage.WithRegions(func(r values.Region) values.Region {
		if r.ViewKey() == "prompt.card.detail" {
			return r.WithViewParams(values.Map{"turnRecord": nextRec, "scrollOffset": 0})
		}
		return r
	})
	screen := rs.Screen().Pop().Push(nextPage)
	return rs.WithScreen(screen)
}

func (p *Prototype) stepPromptFeedGoToPage(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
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

	rawPage := strings.TrimSpace(cmp.Or(args.String("page", ""), args.String("text", "")))
	if rawPage == "" {
		if v, ok := args["page"]; ok && v != nil {
			rawPage = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if rawPage == "" {
		if v, ok := rs.Value("input"); ok && v != nil {
			rawPage = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if rawPage == "" {
		return rs.Invoke(values.Command{
			Verb: "input.open",
			Args: values.Args{
				"label":       fmt.Sprintf("Go to page (1-%d)", totalPages),
				"initial":     strconv.Itoa(curPage),
				"submitVerb":  "promptFeed.goToPage",
				"submitField": "page",
			},
		})
	}
	parsed, perr := strconv.Atoi(rawPage)
	if perr != nil || parsed < 1 {
		return rs.Fail(fmt.Errorf("enter a valid page number (1-%d)", totalPages))
	}
	targetPage := max(1, min(parsed, totalPages))
	route.Params["page"] = targetPage
	route.Params["pageLanding"] = "first"
	route.Params["dotFocusTurn"] = ""
	route.Params["dotFocusIdx"] = -1
	route.Params["feedMode"] = "prompt-feed-cards"
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "feed")
	if err != nil {
		return rs.Fail(err)
	}
	feedID := screen.Top().Page().Route().Key() + "/feed"
	screen = screen.UpdateRegion(feedID, func(cur values.Region) values.Region {
		if turned, gerr := cur.GoToPage(targetPage, spec.PageSize); gerr == nil {
			cur = turned
		}
		return applyLandingMotion(cur, "first")
	})
	return rs.WithScreen(screen)
}
