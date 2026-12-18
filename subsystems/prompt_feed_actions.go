package subsystems

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) projectPromptFeedActiveTasks(route values.Route, _ values.Record) (values.RecordSet, error) {
	tasks, err := p.promptFeedService().ActiveRootTasks()
	if err != nil {
		return values.RecordSet{}, err
	}
	tasks = p.mergeSelectedFilterRecords(tasks, values.Args(route.Params).Strings("tasks"), data.KindTask, "Task")
	return values.NewRecordSet(tasks, p.reader), nil
}

func (p *Prototype) projectPromptFeedActiveTags(route values.Route, _ values.Record) (values.RecordSet, error) {
	tags, err := p.promptFeedService().ActiveTags()
	if err != nil {
		return values.RecordSet{}, err
	}
	tags = p.mergeSelectedFilterRecords(tags, values.Args(route.Params).Strings("tags"), data.KindTag, "")
	return values.NewRecordSet(tags, p.reader), nil
}

func (p *Prototype) projectPromptFeedActiveHarnesses(route values.Route, _ values.Record) (values.RecordSet, error) {
	harnesses, err := p.promptFeedService().ActiveHarnesses()
	if err != nil {
		return values.RecordSet{}, err
	}
	harnesses = p.mergeSelectedFilterRecords(harnesses, values.Args(route.Params).Strings("harnesses"), "harness", "")
	return values.NewRecordSet(harnesses, p.reader), nil
}

func (p *Prototype) projectPromptFeedActiveStatuses(route values.Route, _ values.Record) (values.RecordSet, error) {
	statuses, err := p.promptFeedService().ActiveStatuses()
	if err != nil {
		return values.RecordSet{}, err
	}
	seen := make(map[string]bool, len(statuses))
	for _, rec := range statuses {
		key := strings.ToLower(strings.TrimSpace(cmp.Or(rec.Field("value").DisplayText(), rec.Ref().ID)))
		if key != "" {
			seen[key] = true
		}
	}
	for _, rawStatus := range values.Args(route.Params).Strings("statuses") {
		id := strings.TrimSpace(rawStatus)
		if id == "" {
			continue
		}
		norm := strings.ToLower(id)
		if seen[norm] {
			continue
		}
		seen[norm] = true
		statuses = append(statuses, values.NewRecord(
			values.Ref{Kind: "choice", ID: id},
			values.Schema{},
			values.Map{"id": id, "title": promptFeedStatusTitle(id), "value": id},
			nil,
			nil,
		))
	}
	return values.NewRecordSet(statuses, p.reader), nil
}

func (p *Prototype) mergeSelectedFilterRecords(rows []values.Record, selected []string, kind, fallbackPrefix string) []values.Record {
	seen := make(map[string]bool, len(rows))
	for _, rec := range rows {
		key := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rec.Ref().ID), kind+":"))
		if key != "" {
			seen[key] = true
		}
	}
	for _, rawID := range selected {
		id := strings.TrimPrefix(strings.TrimSpace(rawID), kind+":")
		if id == "" {
			continue
		}
		norm := strings.ToLower(id)
		if seen[norm] {
			continue
		}
		seen[norm] = true
		var rec values.Record
		if p.reader != nil {
			if loaded, lerr := p.reader.Load(values.Ref{Kind: kind, ID: id}); lerr == nil && !loaded.Ref().IsZero() {
				rec = loaded
			}
		}
		if rec.Ref().IsZero() {
			rec = values.NewRecord(
				values.Ref{Kind: kind, ID: id},
				values.Schema{},
				values.Map{"id": id, "title": p.promptFeedEntityLabel(kind, id, fallbackPrefix)},
				nil,
				nil,
			)
		} else if strings.TrimSpace(rec.Field("title").DisplayText()) == "" {
			raw := rec.Raw()
			raw["title"] = p.promptFeedEntityLabel(kind, id, fallbackPrefix)
			rec = rec.WithProperties(raw)
		}
		rows = append(rows, rec)
	}
	return rows
}

func promptFeedStatusTitle(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running":
		return "Running"
	case "done":
		return "Done"
	case "needs_input":
		return "Needs Input"
	case "interrupted":
		return "Interrupted"
	default:
		return strings.TrimSpace(status)
	}
}

func (p *Prototype) markTurnReadStatus(rs values.RunState, turn values.Record, status string) values.RunState {
	status = strings.ToLower(strings.TrimSpace(status))
	if turn.Ref().IsZero() || p.records == nil || (status != "read" && status != "unread") {
		return rs
	}
	if p.reader != nil {
		if fresh, err := p.reader.Load(turn.Ref()); err == nil && !fresh.Ref().IsZero() {
			turn = fresh
		}
	}
	if strings.EqualFold(strings.TrimSpace(turn.Field("turnStatus").DisplayText()), "running") {
		return rs
	}
	cur := strings.ToLower(strings.TrimSpace(turn.Field("readStatus").DisplayText()))
	if cur == status {
		return rs
	}
	saved, err := p.records.Writer().Patch(turn.Ref(), values.Map{"readStatus": status})
	if err != nil {
		return rs
	}
	rev := saved.Rev()
	if rev == 0 && p.reader != nil {
		rev = p.reader.Rev()
	}
	if rev > 0 {
		rs = rs.WithScreen(rs.Screen().AtRev(rev))
	}
	return rs
}

func (p *Prototype) stepTurnToggleRead(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if p.reader != nil {
		if fresh, lerr := p.reader.Load(turn.Ref()); lerr == nil && !fresh.Ref().IsZero() {
			turn = fresh
		}
	}
	if strings.EqualFold(strings.TrimSpace(turn.Field("turnStatus").DisplayText()), "running") {
		return notify(rs, "Turn is still working", "info")
	}
	if p.records == nil {
		return rs.Fail(fmt.Errorf("record writer unavailable"))
	}
	isRead := strings.EqualFold(strings.TrimSpace(turn.Field("readStatus").DisplayText()), "read")
	nextStatus := "read"
	msg := "Marked turn read"
	if isRead {
		nextStatus = "unread"
		msg = "Marked turn unread"
	}
	saved, err := p.records.Writer().Patch(turn.Ref(), values.Map{"readStatus": nextStatus})
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	rev := saved.Rev()
	if rev == 0 && p.reader != nil {
		rev = p.reader.Rev()
	}
	if rev > 0 {
		screen = screen.AtRev(rev)
	}
	if screen.Top().Page().Route().View == "prompt_card_overlay" {
		updated := saved.Record()
		if p.reader != nil {
			if fresh, lerr := p.reader.Load(turn.Ref()); lerr == nil && !fresh.Ref().IsZero() {
				updated = fresh
			}
		}
		hydrated := p.promptFeedService().HydrateTurn(updated)
		screen = p.refreshPromptCardOverlay(screen, hydrated)
	} else if refreshed, rerr := screen.RefreshTop(); rerr == nil {
		screen = refreshed
	}
	return notify(rs.WithScreen(screen), msg, "info")
}

func (p *Prototype) setDotReadState(rs values.RunState, turn values.Record, dot values.TurnDot, read bool) (values.Record, error) {
	_ = rs
	if turn.Ref().IsZero() {
		return turn, fmt.Errorf("missing parent turn")
	}
	dotID := strings.TrimSpace(cmp.Or(dot.ID, dot.Ref.String()))
	if dotID == "" {
		return turn, fmt.Errorf("artifact dot has no id")
	}
	if p.records == nil {
		return turn, fmt.Errorf("record writer unavailable")
	}
	if p.reader != nil {
		if fresh, err := p.reader.Load(turn.Ref()); err == nil && !fresh.Ref().IsZero() {
			turn = fresh
		}
	}
	curDots := values.Args(turn.Raw()).Strings("readDots")
	nextDots := make([]string, 0, len(curDots)+1)
	seen := make(map[string]bool, len(curDots)+1)
	for _, id := range curDots {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if !read && id == dotID {
			continue
		}
		seen[id] = true
		nextDots = append(nextDots, id)
	}
	if read && !seen[dotID] {
		nextDots = append(nextDots, dotID)
	}
	saved, err := p.records.Writer().Patch(turn.Ref(), values.Map{"readDots": nextDots})
	if err != nil {
		return turn, err
	}
	if !dot.Ref.IsZero() && dot.Ref != turn.Ref() {
		shouldPatchTarget := false
		if p.reader != nil {
			if schema, ok := p.reader.Schema(dot.Ref.Kind); ok {
				if _, hasField := schema.FieldDef("readStatus"); hasField {
					shouldPatchTarget = true
				}
			}
		}
		if shouldPatchTarget {
			targetStatus := "unread"
			if read {
				targetStatus = "read"
			}
			_, _ = p.records.Writer().Patch(dot.Ref, values.Map{"readStatus": targetStatus})
		}
	}
	updated := saved.Record()
	if p.reader != nil {
		if fresh, lerr := p.reader.Load(turn.Ref()); lerr == nil && !fresh.Ref().IsZero() {
			updated = fresh
		}
	}
	return p.promptFeedService().HydrateTurn(updated), nil
}

func (p *Prototype) stepDotToggleRead(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View == "prompt_card_overlay" {
		if !values.Args(region.ViewParams()).Bool("dotActive", false) {
			return p.stepTurnToggleRead(rs, args)
		}
	}
	dotRec, err := p.resolveDotRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	dot := turnDotFromRecord(dotRec)
	currentlyRead := dot.Read
	if !currentlyRead && p.reader != nil {
		if fresh, lerr := p.reader.Load(turn.Ref()); lerr == nil && !fresh.Ref().IsZero() {
			turn = fresh
			if slices.Contains(values.Args(fresh.Raw()).Strings("readDots"), dot.ID) {
				currentlyRead = true
			}
		}
	}
	nextRead := !currentlyRead
	hydrated, err := p.setDotReadState(rs, turn, dot, nextRead)
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	if p.reader != nil {
		screen = screen.AtRev(p.reader.Rev())
	}
	if screen.Top().Page().Route().View == "prompt_card_overlay" {
		screen = p.refreshPromptCardOverlay(screen, hydrated)
	} else if refreshed, rerr := screen.RefreshTop(); rerr == nil {
		screen = refreshed
	}
	msg := "Marked dot read"
	if !nextRead {
		msg = "Marked dot unread"
	}
	return notify(rs.WithScreen(screen), msg, "info")
}

func (p *Prototype) markDotReadBestEffort(rs values.RunState, args values.Args, dotRec values.Record) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil || turn.Ref().IsZero() {
		return rs
	}
	dot := turnDotFromRecord(dotRec)
	hydrated, err := p.setDotReadState(rs, turn, dot, true)
	if err != nil {
		return rs
	}
	screen := rs.Screen()
	if p.reader != nil {
		screen = screen.AtRev(p.reader.Rev())
	}
	if screen.Top().Page().Route().View == "prompt_card_overlay" {
		screen = p.refreshPromptCardOverlay(screen, hydrated)
	} else if refreshed, rerr := screen.RefreshTop(); rerr == nil {
		screen = refreshed
	}
	return rs.WithScreen(screen)
}

func turnDotFromRecord(rec values.Record) values.TurnDot {
	read, _ := rec.Field("read").AsBool()
	var targetRef values.Ref
	if rawRef := strings.TrimSpace(rec.Field("targetRef").DisplayText()); rawRef != "" {
		if parsed, ok := values.ParseRef(rawRef); ok {
			targetRef = parsed
		}
	}
	return values.TurnDot{
		ID:      strings.TrimSpace(rec.Ref().ID),
		DotKind: strings.TrimSpace(rec.Field("dotKind").DisplayText()),
		Icon:    strings.TrimSpace(rec.Field("icon").DisplayText()),
		Tone:    strings.TrimSpace(rec.Field("tone").DisplayText()),
		Label:   strings.TrimSpace(rec.Field("label").DisplayText()),
		Title:   strings.TrimSpace(rec.Title()),
		Target:  strings.TrimSpace(rec.Field("target").DisplayText()),
		Path:    strings.TrimSpace(rec.Field("path").DisplayText()),
		URL:     strings.TrimSpace(rec.Field("url").DisplayText()),
		Ref:     targetRef,
		Read:    read,
	}
}

func (p *Prototype) refreshPromptCardOverlay(screen values.Screen, hydrated values.Record) values.Screen {
	top := screen.Top().Page()
	if top.Route().View != "prompt_card_overlay" {
		return screen
	}
	contentID := top.Route().Key() + "/content"
	var prevDotActive bool
	var hasDotActive bool
	var prevScroll any
	var hasScroll bool
	var prevCursor int
	if content, ok := top.RegionByID(contentID); ok {
		vp := content.ViewParams()
		if _, exists := vp["dotActive"]; exists {
			prevDotActive = values.Args(vp).Bool("dotActive", false)
			hasDotActive = true
		}
		if v, exists := vp["scrollOffset"]; exists {
			prevScroll = v
			hasScroll = true
		}
		prevCursor = content.Nav().Window().Cursor
		if prevTurn, ok := vp["turnRecord"].(values.Record); ok {
			if cnt := values.Args(prevTurn.Raw()).Int("paneTurnCount", 0); cnt > 0 && values.Args(hydrated.Raw()).Int("paneTurnCount", 0) == 0 {
				raw := hydrated.Raw()
				raw["paneTurnCount"] = cnt
				raw["paneTurnIndex"] = values.Args(prevTurn.Raw()).Int("paneTurnIndex", 0)
				hydrated = hydrated.WithProperties(raw)
			}
		}
	}
	route := clonePromptFeedRoute(top)
	route.Params["turnRecord"] = hydrated
	if reloaded, err := screen.ReloadTopRoute(route); err == nil {
		screen = reloaded
	}
	contentID = screen.Top().Page().Route().Key() + "/content"
	return screen.UpdateRegion(contentID, func(r values.Region) values.Region {
		params := values.Map{"turnRecord": hydrated}
		if hasDotActive {
			params["dotActive"] = prevDotActive
		}
		if hasScroll {
			params["scrollOffset"] = prevScroll
		}
		if r.Nav().VisibleItems().Len() > 0 && prevCursor >= 0 && prevCursor < r.Nav().VisibleItems().Len() {
			r = moveRegionCursorToIndex(r, prevCursor)
		}
		return r.WithViewParams(params)
	})
}

func (p *Prototype) activePromptFeedViewMode(screen values.Screen) string {
	layers := screen.Layers()
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].Page().Route().View == "prompt_feed" {
			return p.promptFeedViewMode(layers[i].Page().Route())
		}
	}
	return p.promptFeedViewMode(values.Route{})
}

func (p *Prototype) stepTurnRenamePane(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	paneRef, err := resolveTurnPaneRef(turn)
	if err != nil {
		return rs.Fail(err)
	}
	currentTitle := ""
	if p.reader != nil {
		if paneRec, lerr := p.reader.Load(paneRef); lerr == nil && !paneRec.Ref().IsZero() {
			currentTitle = strings.TrimSpace(paneRec.Field("title").DisplayText())
		}
	}
	applyRename := func(state values.RunState, rawTitle string) values.RunState {
		title := strings.TrimSpace(rawTitle)
		if title == "" {
			return notify(state, "Pane title unchanged", "info")
		}
		if p.records == nil {
			return state.Fail(fmt.Errorf("record writer unavailable"))
		}
		saved, perr := p.records.Writer().Patch(paneRef, values.Map{"title": title})
		if perr != nil {
			return state.Fail(perr)
		}
		screen := state.Screen()
		rev := saved.Rev()
		if rev == 0 && p.reader != nil {
			rev = p.reader.Rev()
		}
		if rev > 0 {
			screen = screen.AtRev(rev)
		}
		if screen.Top().Page().Route().View == "prompt_card_overlay" && p.reader != nil {
			if freshTurn, lerr := p.reader.Load(turn.Ref()); lerr == nil && !freshTurn.Ref().IsZero() {
				screen = p.refreshPromptCardOverlay(screen, p.promptFeedService().HydrateTurn(freshTurn))
			}
		} else if refreshed, rerr := screen.RefreshTop(); rerr == nil {
			screen = refreshed
		}
		return notify(state.WithScreen(screen), "Renamed pane to "+title, "success")
	}
	if title := strings.TrimSpace(args.String("title", "")); title != "" {
		return applyRename(rs, title)
	}
	return p.openTextPrompt(rs, "arguments", "Rename Pane", "Enter new pane title", currentTitle, applyRename)
}

func (p *Prototype) stepTurnTag(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	targetRef := turn.Ref()
	if p.activePromptFeedViewMode(rs.Screen()) == "panes" {
		if paneRef, perr := resolveTurnPaneRef(turn); perr == nil && !paneRef.IsZero() {
			targetRef = paneRef
		}
	}
	return rs.Invoke(values.Command{
		Verb: "tag.pick",
		Args: values.Args{"ref": targetRef},
	})
}

func (p *Prototype) stepTurnAssignTask(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	paneRef, err := resolveTurnPaneRef(turn)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.Invoke(values.Command{
		Verb: "pane.pickTask",
		Args: values.Args{"pane": paneRef},
	})
}

func (p *Prototype) stepTurnArchive(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if rs.Screen().Top().Z() > 0 && rs.Screen().Top().Page().Route().View == "prompt_card_overlay" {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	rs = p.stepRecordCapability(rs, values.Args{"record": turn.Ref()}, "record.archive")
	if rs.Err() != nil {
		return rs
	}
	screen := rs.Screen()
	if p.reader != nil {
		screen = screen.AtRev(p.reader.Rev())
	}
	if refreshed, rerr := screen.RefreshTop(); rerr == nil {
		screen = refreshed
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepTurnMark(rs values.RunState, args values.Args) values.RunState {
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	rs = p.stepRecordCapability(rs, values.Args{
		"record": turn.Ref(),
		"field":  "markStatus",
		"on":     "marked",
		"off":    "unmarked",
	}, "record.prop.toggle")
	if rs.Err() != nil {
		return rs
	}
	screen := rs.Screen()
	if p.reader != nil {
		screen = screen.AtRev(p.reader.Rev())
	}
	if screen.Top().Page().Route().View == "prompt_card_overlay" && p.reader != nil {
		if freshTurn, lerr := p.reader.Load(turn.Ref()); lerr == nil && !freshTurn.Ref().IsZero() {
			screen = p.refreshPromptCardOverlay(screen, p.promptFeedService().HydrateTurn(freshTurn))
		}
	} else if refreshed, rerr := screen.RefreshTop(); rerr == nil {
		screen = refreshed
	}
	return rs.WithScreen(screen)
}
