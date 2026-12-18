package subsystems

import (
	"cmp"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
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
	if refreshed, err := screen.RefreshTop(); err == nil {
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
