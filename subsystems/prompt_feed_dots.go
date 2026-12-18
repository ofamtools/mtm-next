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
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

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
	svc := p.promptFeedService()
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
	facts["dotKind"] = dotKind
	facts["hasUrl"] = hasURL
	facts["hasPath"] = hasPath
	facts["hasRef"] = hasRef
	facts["canOpenBrowser"] = hasURL || dotKind == values.DotKindLink || (dotKind == values.DotKindFile && hasPath)
	facts["canReveal"] = hasPath
	return facts
}

func (p *Prototype) dotsForTurnRecord(turn values.Record) []values.TurnDot {
	if dots := values.RecordTurnDots(turn); len(dots) > 0 {
		return dots
	}
	if p.reader == nil || turn.Ref().IsZero() {
		return nil
	}
	dots, _ := p.promptFeedService().DotsForTurn(turn.Ref())
	return dots
}

func (p *Prototype) stepPromptFeedEnterDotMode(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	turn, err := p.resolvePromptFeedTurn(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	dots := p.dotsForTurnRecord(turn)
	if len(dots) == 0 {
		return notify(rs, "No dots on this turn", "info")
	}
	route := clonePromptFeedRoute(page)
	route.Params["dotFocusTurn"] = turn.Ref().ID
	route.Params["dotFocusIdx"] = 0
	route.Params["feedMode"] = "prompt-feed-dots"
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "feed")
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepPromptFeedExitDotMode(rs values.RunState, _ values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	route := clonePromptFeedRoute(page)
	route.Params["dotFocusTurn"] = ""
	route.Params["dotFocusIdx"] = -1
	route.Params["feedMode"] = "prompt-feed-cards"
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "feed")
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepPromptFeedNextDot(rs values.RunState, _ values.Args) values.RunState {
	return p.stepPromptFeedDotDelta(rs, 1)
}

func (p *Prototype) stepPromptFeedPrevDot(rs values.RunState, _ values.Args) values.RunState {
	return p.stepPromptFeedDotDelta(rs, -1)
}

func (p *Prototype) stepPromptFeedDotDelta(rs values.RunState, delta int) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_feed" {
		return rs
	}
	turn, err := p.resolvePromptFeedTurn(rs, nil)
	if err != nil {
		return rs
	}
	dots := p.dotsForTurnRecord(turn)
	if len(dots) == 0 {
		return p.stepPromptFeedExitDotMode(rs, nil)
	}
	route := clonePromptFeedRoute(page)
	cur := values.Args(route.Params).Int("dotFocusIdx", 0)
	nextIdx := max(0, min(cur+delta, len(dots)-1))
	if nextIdx == cur && values.Args(route.Params).String("dotFocusTurn", "") == turn.Ref().ID {
		return rs
	}
	route.Params["dotFocusTurn"] = turn.Ref().ID
	route.Params["dotFocusIdx"] = nextIdx
	route.Params["feedMode"] = "prompt-feed-dots"
	screen, err := p.adoptPromptFeedRoute(rs, region.ID(), route, "feed")
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithScreen(screen)
}

func (p *Prototype) stepDotPickAction(rs values.RunState, args values.Args) values.RunState {
	dot, err := p.resolveDotRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	turn, turnErr := p.resolvePromptFeedTurn(rs, args)
	dotKind := strings.TrimSpace(dot.Field("dotKind").DisplayText())
	url := strings.TrimSpace(dot.Field("url").DisplayText())
	localPath := strings.TrimSpace(dot.Field("path").DisplayText())
	canBrowser := url != "" || dotKind == values.DotKindLink || (dotKind == values.DotKindFile && localPath != "")

	var rows []values.Record
	add := func(id, title, desc, command string) {
		rows = append(rows, values.NewRecord(
			values.Ref{Kind: "choice", ID: id},
			values.Schema{},
			values.Map{"title": title, "description": desc, "command": command},
			nil, nil,
		))
	}
	add("open", "Open / View", "Open in Matomeru, browser, or default app", "dot.open")
	if canBrowser {
		add("openBrowser", "Open in Browser", cmp.Or(url, localPath), "dot.openBrowser")
	}
	if localPath != "" {
		add("reveal", "Reveal in Finder", localPath, "dot.reveal")
	}
	copyTitle := "Copy Ref"
	switch {
	case dotKind == values.DotKindLink && url != "":
		copyTitle = "Copy URL"
	case localPath != "":
		copyTitle = "Copy Absolute Path"
	case url != "":
		copyTitle = "Copy URL"
	}
	add("copyTarget", copyTitle, "Copy target to clipboard", "dot.copyTarget")
	onPickArgs := values.Map{"dot": dot}
	if turnErr == nil && !turn.Ref().IsZero() {
		onPickArgs["ref"] = turn.Ref()
		add("continue", "Continue Conversation", "Reply to this turn's pane in the composer", "turn.continue")
		add("steer", "Steer Turn", "Send a steering instruction to this turn's pane", "turn.steer")
		add("terminal", "View Live Terminal", "Open this turn's live terminal overlay", "turn.viewTerminal")
	}
	pickerTitle := "Dot Actions"
	if title := strings.TrimSpace(dot.Title()); title != "" {
		pickerTitle = "Dot · " + title
	}
	return rs.Invoke(values.Command{
		Verb: "ui.pick",
		Args: values.Args{
			"page":       "modal.picker",
			"title":      pickerTitle,
			"items":      values.NewRecordSet(rows, nil),
			"onPick":     "$picked.command",
			"onPickArgs": onPickArgs,
		},
	})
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
		out := p.openExternalTarget(rs, url)
		if out.Err() == nil {
			out = p.markDotReadBestEffort(out, args, dot)
		}
		return out
	}
	if dotKind == values.DotKindFile && localPath != "" {
		absPath, err := resolveAbsolutePath(localPath)
		if err != nil {
			return rs.Fail(err)
		}
		out := p.openExternalTarget(rs, absPath)
		if out.Err() == nil {
			out = p.markDotReadBestEffort(out, args, dot)
		}
		return out
	}
	if targetRefStr != "" {
		if ref, ok := values.ParseRef(targetRefStr); ok && !ref.IsZero() {
			rs = p.markDotReadBestEffort(rs, args, dot)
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
		out := p.openExternalTarget(rs, url)
		if out.Err() == nil {
			out = p.markDotReadBestEffort(out, args, dot)
		}
		return out
	}
	if localPath != "" {
		absPath, err := resolveAbsolutePath(localPath)
		if err != nil {
			return rs.Fail(err)
		}
		out := p.openExternalTarget(rs, absPath)
		if out.Err() == nil {
			out = p.markDotReadBestEffort(out, args, dot)
		}
		return out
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
	out := p.openExternalTarget(rs, target)
	if out.Err() == nil {
		out = p.markDotReadBestEffort(out, args, dot)
	}
	return out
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
	rs = p.markDotReadBestEffort(rs, args, dot)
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
		Text: text, Kind: clipKind, Field: "target", Origin: rs.Screen().Top().Page().Title(),
	})
	if err := p.yankRegister(val); err != nil {
		return rs.Fail(err)
	}
	note, tone := p.copyToSystem(val)
	rs = p.markDotReadBestEffort(rs, args, dot)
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

func (p *Prototype) resolveDotRecord(rs values.RunState, args values.Args) (values.Record, error) {
	for _, key := range []string{"dot", "record"} {
		if rec, ok := args[key].(values.Record); ok {
			return rec, nil
		}
	}
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if rec, ok := region.Selected(); ok && rec.Kind() == "turn.dot" {
		return rec, nil
	}
	routeArgs := values.Args(page.Route().Params)
	if turnID, idx := strings.TrimSpace(routeArgs.String("dotFocusTurn", "")), routeArgs.Int("dotFocusIdx", -1); turnID != "" && idx >= 0 {
		var turn values.Record
		if sel, ok := region.Selected(); ok && sel.Kind() == data.KindTurn && (sel.Ref().ID == turnID || sel.Ref().String() == turnID) {
			turn = sel
		} else if p.reader != nil {
			turn, _ = p.reader.Load(values.Ref{Kind: data.KindTurn, ID: strings.TrimPrefix(turnID, data.KindTurn+":")})
		}
		if dots := p.dotsForTurnRecord(turn); idx < len(dots) {
			return values.DotToRecord(dots[idx]).WithReader(dotFactReader{inner: p.reader}), nil
		}
	}
	if sub, ok := rs.Value("$subject"); ok {
		if rec, ok := sub.(values.Record); ok && rec.Kind() == "turn.dot" {
			return rec, nil
		}
	}
	return values.Record{}, fmt.Errorf("select an artifact dot")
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

func (p *Prototype) stepPromptCardScroll(rs values.RunState, args values.Args) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_card_overlay" {
		return rs
	}
	cur := values.Args(region.ViewParams()).Int("scrollOffset", 0)
	if cur < 0 {
		cur = 0
	}
	next := cur
	switch args.String("to", "") {
	case "top":
		next = 0
	case "bottom":
		next = 99999
	default:
		next = max(0, cur+args.Int("delta", 2))
	}
	updated := rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region {
		return r.WithViewParams(values.Map{"scrollOffset": next})
	})
	return rs.WithScreen(updated)
}

func (p *Prototype) stepPromptCardDotDelta(rs values.RunState, delta int) values.RunState {
	page, region := rs.Screen().Top().Page().FocusedLeaf()
	if page.Route().View != "prompt_card_overlay" {
		return rs
	}
	count := region.Nav().VisibleItems().Len()
	if count == 0 {
		return rs
	}
	dotActive := values.Args(region.ViewParams()).Bool("dotActive", false)
	cur := region.Nav().Window().Cursor
	var nextIdx int
	if !dotActive {
		if delta >= 0 {
			nextIdx = 0
		} else {
			nextIdx = count - 1
		}
	} else {
		nextIdx = (cur + delta + count) % count
	}
	updated := rs.Screen().UpdateRegion(region.ID(), func(r values.Region) values.Region {
		r = moveRegionCursorToIndex(r, nextIdx)
		return r.WithViewParams(values.Map{"dotActive": true, "scrollOffset": -1})
	})
	return rs.WithScreen(updated)
}

func (p *Prototype) stepPromptCardNextDot(rs values.RunState, _ values.Args) values.RunState {
	return p.stepPromptCardDotDelta(rs, 1)
}

func (p *Prototype) stepPromptCardPrevDot(rs values.RunState, _ values.Args) values.RunState {
	return p.stepPromptCardDotDelta(rs, -1)
}
