package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

func (p *Prototype) registerPaintSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["paint.open"] = p.stepPaintOpen
	steps["paint.move"] = p.stepPaintMove
	steps["paint.stamp"] = p.stepPaintStamp
	steps["paint.toggleDraw"] = p.stepPaintToggleDraw
	steps["paint.erase"] = p.stepPaintErase
	steps["paint.enterText"] = p.stepPaintEnterText
	steps["paint.typeChar"] = p.stepPaintTypeChar
	steps["paint.textNewline"] = p.stepPaintTextNewline
	steps["paint.textBackspace"] = p.stepPaintTextBackspace
	steps["paint.exitText"] = p.stepPaintExitText
	steps["paint.box"] = p.stepPaintBox
	steps["paint.line"] = p.stepPaintLine
	steps["paint.fill"] = p.stepPaintFill
	steps["paint.text"] = p.stepPaintText
	steps["paint.cells"] = p.stepPaintCells
	steps["paint.cycleFg"] = p.stepPaintCycleFg
	steps["paint.cycleBg"] = p.stepPaintCycleBg
	steps["paint.swapColors"] = p.stepPaintSwapColors
	steps["paint.openPalette"] = p.stepPaintOpenPalette
	steps["paint.paletteMove"] = p.stepPaintPaletteMove
	steps["paint.paletteSwitch"] = p.stepPaintPaletteSwitch
	steps["paint.paletteCommit"] = p.stepPaintPaletteCommit
	steps["paint.paletteCancel"] = p.stepPaintPaletteCancel
	steps["paint.clearColors"] = p.stepPaintClearColors
	steps["paint.cycleBrush"] = p.stepPaintCycleBrush
	steps["paint.cycleBorder"] = p.stepPaintCycleBorder
	steps["paint.eyedrop"] = p.stepPaintEyedrop
	steps["paint.undo"] = p.stepPaintUndo
	steps["paint.clear"] = p.stepPaintClear
	steps["paint.snapshot"] = p.stepPaintSnapshot
}

func (p *Prototype) paintRegion(rs values.RunState) (values.Region, bool) {
	if len(rs.Screen().Layers()) == 0 {
		return values.Region{}, false
	}
	_, r := rs.Screen().Top().Page().FocusedLeaf()
	if r.ViewKey() != "paint" {
		return values.Region{}, false
	}
	return r, true
}

func (p *Prototype) resolvePaintRecord(rs values.RunState, args values.Args) (values.Record, error) {
	if ref, ok := args.Ref("ref"); ok {
		rec, err := p.reader.Load(ref)
		if err != nil {
			return values.Record{}, err
		}
		if rec.Kind() != "paint" {
			return values.Record{}, fmt.Errorf("paint: expected paint record, got %s", rec.Ref())
		}
		return rec, nil
	}
	if subject, ok := rs.Value("$subject"); ok {
		if srec, isRec := subject.(values.Record); isRec && srec.Kind() == "paint" {
			return p.reader.Load(srec.Ref())
		}
		if ref, ok := (values.Args{"ref": subject}).Ref("ref"); ok && ref.Kind == "paint" {
			return p.reader.Load(ref)
		}
	}
	if len(rs.Screen().Layers()) > 0 {
		page, region := rs.Screen().Top().Page().FocusedLeaf()
		if rec, ok := region.Selected(); ok && rec.Kind() == "paint" {
			return p.reader.Load(rec.Ref())
		}
		if rec := page.Record(); rec.Kind() == "paint" && !rec.Ref().IsZero() {
			return p.reader.Load(rec.Ref())
		}
	}
	set, err := p.reader.Query(values.QuerySpec{Kind: "paint", Where: values.Map{"archiveStatus": "active"}})
	if err != nil {
		return values.Record{}, err
	}
	if rec, ok := set.First(); ok {
		return p.reader.Load(rec.Ref())
	}
	return values.Record{}, fmt.Errorf("paint: no paint canvas found (call paint.open first)")
}

func (p *Prototype) persistPaintCanvas(rs values.RunState, rec values.Record, prev, next values.PaintCanvas, pushUndo bool, updateState func(values.PaintState) values.PaintState) values.RunState {
	saved, err := rec.Set("cells", next.ToRecordMap())
	if err != nil {
		return rs.Fail(err)
	}
	screen := rs.Screen()
	if region, ok := p.paintRegion(rs); ok {
		screen = screen.UpdateRegion(region.ID(), func(cur values.Region) values.Region {
			return cur.UpdatePaintState(func(st values.PaintState) values.PaintState {
				if pushUndo {
					st = st.PushUndo(prev)
				}
				if updateState != nil {
					st = updateState(st)
				}
				return st.ClampCursor(next.Width(), next.Height())
			})
		})
	}
	if len(screen.Layers()) > 0 {
		screen = screen.AtRev(saved.Rev())
		refreshed, err := screen.RefreshTop()
		if err != nil {
			return rs.Fail(err)
		}
		screen = refreshed
	}
	fresh := saved.Record()
	return rs.WithScreen(screen).WithValue("", next.SnapshotSummary(fresh))
}

func (p *Prototype) updatePaintStateOnly(rs values.RunState, fn func(values.PaintState) values.PaintState) values.RunState {
	region, ok := p.paintRegion(rs)
	if !ok {
		return rs
	}
	next := rs.Screen().UpdateRegion(region.ID(), func(cur values.Region) values.Region {
		return cur.UpdatePaintState(fn)
	})
	return rs.WithScreen(next)
}

func (p *Prototype) stepPaintOpen(rs values.RunState, args values.Args) values.RunState {
	var rec values.Record
	var err error
	if ref, ok := args.Ref("ref"); ok {
		rec, err = p.reader.Load(ref)
		if err != nil {
			return rs.Fail(err)
		}
		if rec.Kind() != "paint" {
			return rs.Fail(fmt.Errorf("paint.open: expected paint record, got %s", rec.Ref()))
		}
	} else {
		createNew := args.Bool("new", false)
		if !createNew {
			set, qerr := p.reader.Query(values.QuerySpec{Kind: "paint", Where: values.Map{"archiveStatus": "active"}})
			if qerr != nil {
				return rs.Fail(qerr)
			}
			if existing, ok := set.First(); ok {
				rec, err = p.reader.Load(existing.Ref())
				if err != nil {
					return rs.Fail(err)
				}
			}
		}
		if rec.Ref().IsZero() {
			title := strings.TrimSpace(args.String("title", ""))
			if title == "" {
				title = "Untitled Canvas"
			}
			w := args.Int("width", values.PaintDefaultWidth)
			if w <= 0 {
				w = values.PaintDefaultWidth
			}
			h := args.Int("height", values.PaintDefaultHeight)
			if h <= 0 {
				h = values.PaintDefaultHeight
			}
			rec, err = p.records.Create("paint", values.Map{
				"title":   title,
				"width":   w,
				"height":  h,
				"cells":   values.Map{},
				"palette": []any{},
				"notes":   args.String("notes", ""),
			})
			if err != nil {
				return rs.Fail(err)
			}
		}
	}
	summary := values.PaintCanvasFromRecord(rec).SnapshotSummary(rec)
	if len(rs.Screen().Layers()) == 0 {
		return rs.WithValue("", summary)
	}
	openArgs := values.Args{"ref": rec.Ref(), "view": "paint"}
	if tabTarget := args.String("tabTarget", ""); tabTarget != "" {
		openArgs["tabTarget"] = tabTarget
	}
	out := p.stepRouteOpen(rs, openArgs)
	if out.Err() != nil {
		return out
	}
	return out.WithValue("", summary)
}

func (p *Prototype) stepPaintMove(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	if !hasRegion {
		return rs
	}
	prevState := region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	nextState := prevState
	if _, hasX := args["x"]; hasX {
		nextState.CursorX = args.Int("x", prevState.CursorX)
	} else {
		nextState.CursorX += args.Int("dx", 0)
	}
	if _, hasY := args["y"]; hasY {
		nextState.CursorY = args.Int("y", prevState.CursorY)
	} else {
		nextState.CursorY += args.Int("dy", 0)
	}
	nextState = nextState.ClampCursor(canvas.Width(), canvas.Height())
	if !prevState.DrawMode {
		return p.updatePaintStateOnly(rs, func(_ values.PaintState) values.PaintState { return nextState })
	}
	drawn := canvas.DrawLine(prevState.CursorX, prevState.CursorY, nextState.CursorX, nextState.CursorY, prevState.Brush(), prevState.Fg(), prevState.Bg())
	return p.persistPaintCanvas(rs, rec, canvas, drawn, true, func(st values.PaintState) values.PaintState {
		st.CursorX, st.CursorY = nextState.CursorX, nextState.CursorY
		return st
	})
}

func (p *Prototype) stepPaintStamp(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}
	x := args.Int("x", state.CursorX)
	y := args.Int("y", state.CursorY)
	cell := state.ActiveCell()
	if !hasRegion {
		cell = values.PaintCell{Ch: "█"}
	}
	if _, given := args["ch"]; given {
		cell.Ch = args.String("ch", "")
	}
	if _, given := args["fg"]; given {
		cell.Fg = args.String("fg", "")
	}
	if _, given := args["bg"]; given {
		cell.Bg = args.String("bg", "")
	}
	if _, given := args["bold"]; given {
		cell.Bold = args.Bool("bold", false)
	}
	next := canvas.SetCell(x, y, cell)
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, nil)
}

func (p *Prototype) stepPaintToggleDraw(rs values.RunState, args values.Args) values.RunState {
	region, hasRegion := p.paintRegion(rs)
	if !hasRegion {
		return rs
	}
	state := region.PaintState()
	enable := !state.DrawMode
	if !enable {
		return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
			st.DrawMode = false
			return st
		})
	}
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	state = state.ClampCursor(canvas.Width(), canvas.Height())
	next := canvas.SetCell(state.CursorX, state.CursorY, state.ActiveCell())
	return p.persistPaintCanvas(rs, rec, canvas, next, true, func(st values.PaintState) values.PaintState {
		st.DrawMode = true
		st.BoxAnchor = nil
		st.LineAnchor = nil
		return st
	})
}

func (p *Prototype) stepPaintErase(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}
	x := args.Int("x", state.CursorX)
	y := args.Int("y", state.CursorY)
	next := canvas.EraseCell(x, y)
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, nil)
}

func (p *Prototype) stepPaintEnterText(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		st.TextMode = true
		st.TextAnchorX = st.CursorX
		st.DrawMode = false
		st.BoxAnchor = nil
		st.LineAnchor = nil
		return st
	})
}

func (p *Prototype) stepPaintTypeChar(rs values.RunState, args values.Args) values.RunState {
	text := args.String("text", "")
	if text == "" {
		return rs
	}
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}
	cx, cy := state.CursorX, state.CursorY
	anchorX := state.TextAnchorX
	fg, bg := state.Fg(), state.Bg()
	next := canvas
	for _, r := range text {
		if r == '\r' {
			continue
		}
		if r == '\n' {
			cx = anchorX
			if cy+1 < canvas.Height() {
				cy++
			}
			continue
		}
		if next.InBounds(cx, cy) {
			next = next.SetCell(cx, cy, values.PaintCell{Ch: string(r), Fg: fg, Bg: bg})
		}
		if cx+1 < canvas.Width() {
			cx++
		}
	}
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, func(st values.PaintState) values.PaintState {
		st.CursorX, st.CursorY = cx, cy
		return st
	})
}

func (p *Prototype) stepPaintTextNewline(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		st.CursorX = st.TextAnchorX
		st.CursorY = min(canvas.Height()-1, st.CursorY+1)
		return st.ClampCursor(canvas.Width(), canvas.Height())
	})
}

func (p *Prototype) stepPaintTextBackspace(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	if !hasRegion {
		return rs
	}
	state := region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	nx := max(0, state.CursorX-1)
	next := canvas.EraseCell(nx, state.CursorY)
	return p.persistPaintCanvas(rs, rec, canvas, next, true, func(st values.PaintState) values.PaintState {
		st.CursorX = nx
		return st
	})
}

func (p *Prototype) stepPaintExitText(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		st.TextMode = false
		return st
	})
}

func (p *Prototype) stepPaintBox(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}

	_, hasW := args["w"]
	_, hasH := args["h"]
	_, hasX2 := args["x2"]
	_, hasY2 := args["y2"]
	direct := hasW || hasH || hasX2 || hasY2

	if !direct {
		if !hasRegion {
			return rs.Fail(fmt.Errorf("paint.box: supply x, y, w, h (or x1, y1, x2, y2)"))
		}
		if state.BoxAnchor == nil {
			pt := values.PaintPoint{X: state.CursorX, Y: state.CursorY}
			return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
				st.BoxAnchor = &pt
				st.LineAnchor = nil
				return st
			})
		}
		x1, y1 := state.BoxAnchor.X, state.BoxAnchor.Y
		x2, y2 := state.CursorX, state.CursorY
		next := canvas.DrawBox(x1, y1, x2, y2, state.BorderStyle(), state.Fg(), state.Bg(), args.String("title", ""))
		return p.persistPaintCanvas(rs, rec, canvas, next, true, func(st values.PaintState) values.PaintState {
			st.BoxAnchor = nil
			return st
		})
	}

	x1 := args.Int("x1", args.Int("x", state.CursorX))
	y1 := args.Int("y1", args.Int("y", state.CursorY))
	var x2, y2 int
	if hasX2 || hasY2 {
		x2 = args.Int("x2", x1)
		y2 = args.Int("y2", y1)
	} else {
		w := max(1, args.Int("w", 1))
		h := max(1, args.Int("h", 1))
		x2 = x1 + w - 1
		y2 = y1 + h - 1
	}
	style := args.String("style", "")
	if style == "" {
		style = state.BorderStyle()
	}
	fg := args.String("fg", "")
	bg := args.String("bg", "")
	if hasRegion {
		if _, given := args["fg"]; !given {
			fg = state.Fg()
		}
		if _, given := args["bg"]; !given {
			bg = state.Bg()
		}
	}
	next := canvas.DrawBox(x1, y1, x2, y2, style, fg, bg, args.String("title", ""))
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, func(st values.PaintState) values.PaintState {
		st.BoxAnchor = nil
		return st
	})
}

func (p *Prototype) stepPaintLine(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}

	_, hasX2 := args["x2"]
	_, hasY2 := args["y2"]
	direct := hasX2 || hasY2

	if !direct {
		if !hasRegion {
			return rs.Fail(fmt.Errorf("paint.line: supply x1, y1, x2, y2"))
		}
		if state.LineAnchor == nil {
			pt := values.PaintPoint{X: state.CursorX, Y: state.CursorY}
			return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
				st.LineAnchor = &pt
				st.BoxAnchor = nil
				return st
			})
		}
		x1, y1 := state.LineAnchor.X, state.LineAnchor.Y
		x2, y2 := state.CursorX, state.CursorY
		next := canvas.DrawLine(x1, y1, x2, y2, state.Brush(), state.Fg(), state.Bg())
		return p.persistPaintCanvas(rs, rec, canvas, next, true, func(st values.PaintState) values.PaintState {
			st.LineAnchor = nil
			return st
		})
	}

	x1 := args.Int("x1", args.Int("x", state.CursorX))
	y1 := args.Int("y1", args.Int("y", state.CursorY))
	x2 := args.Int("x2", x1)
	y2 := args.Int("y2", y1)
	ch := args.String("ch", "")
	fg := args.String("fg", "")
	bg := args.String("bg", "")
	if hasRegion {
		if _, given := args["ch"]; !given {
			ch = state.Brush()
		}
		if _, given := args["fg"]; !given {
			fg = state.Fg()
		}
		if _, given := args["bg"]; !given {
			bg = state.Bg()
		}
	}
	next := canvas.DrawLine(x1, y1, x2, y2, ch, fg, bg)
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, func(st values.PaintState) values.PaintState {
		st.LineAnchor = nil
		return st
	})
}

func (p *Prototype) stepPaintFill(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}
	x := args.Int("x", state.CursorX)
	y := args.Int("y", state.CursorY)
	ch := args.String("ch", "")
	fg := args.String("fg", "")
	bg := args.String("bg", "")
	if hasRegion {
		if _, given := args["ch"]; !given {
			ch = state.Brush()
		}
		if _, given := args["fg"]; !given {
			fg = state.Fg()
		}
		if _, given := args["bg"]; !given {
			bg = state.Bg()
		}
	} else if ch == "" && bg == "" {
		ch = "█"
	}
	next := canvas.FloodFill(x, y, ch, fg, bg)
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, nil)
}

func (p *Prototype) stepPaintText(rs values.RunState, args values.Args) values.RunState {
	text := args.String("text", "")
	if text == "" {
		return rs.Fail(fmt.Errorf("paint.text: text is required"))
	}
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	state := values.DefaultPaintState()
	if hasRegion {
		state = region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	}
	x := args.Int("x", state.CursorX)
	y := args.Int("y", state.CursorY)
	fg := args.String("fg", "")
	bg := args.String("bg", "")
	if hasRegion {
		if _, given := args["fg"]; !given {
			fg = state.Fg()
		}
		if _, given := args["bg"]; !given {
			bg = state.Bg()
		}
	}
	bold := args.Bool("bold", false)
	next := canvas.DrawText(x, y, text, fg, bg, bold)
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, nil)
}

func (p *Prototype) stepPaintCells(rs values.RunState, args values.Args) values.RunState {
	raw, ok := args["cells"]
	if !ok || raw == nil {
		return rs.Fail(fmt.Errorf("paint.cells: cells list or map is required"))
	}
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	decoded := values.DecodePaintCells(raw)
	updates := make([]values.PaintCellUpdate, 0, len(decoded))
	for pt, cell := range decoded {
		updates = append(updates, values.PaintCellUpdate{X: pt.X, Y: pt.Y, Cell: cell})
	}
	_, hasRegion := p.paintRegion(rs)
	next := canvas.SetCells(updates)
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, nil)
}

func (p *Prototype) stepPaintCycleFg(rs values.RunState, args values.Args) values.RunState {
	if color := args.String("color", ""); color != "" {
		return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.SetFg(color) })
	}
	delta := args.Int("delta", 1)
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.CycleFg(delta) })
}

func (p *Prototype) stepPaintCycleBg(rs values.RunState, args values.Args) values.RunState {
	if color := args.String("color", ""); color != "" {
		return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.SetBg(color) })
	}
	delta := args.Int("delta", 1)
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.CycleBg(delta) })
}

func (p *Prototype) stepPaintClearColors(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, values.PaintState.ClearColors)
}

func (p *Prototype) stepPaintCycleBrush(rs values.RunState, args values.Args) values.RunState {
	if brush := args.String("brush", ""); brush != "" {
		return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.SetBrush(brush) })
	}
	delta := args.Int("delta", 1)
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.CycleBrush(delta) })
}

func (p *Prototype) stepPaintCycleBorder(rs values.RunState, args values.Args) values.RunState {
	if style := args.String("style", ""); style != "" {
		return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.SetBorder(style) })
	}
	delta := args.Int("delta", 1)
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState { return st.CycleBorder(delta) })
}

func (p *Prototype) stepPaintEyedrop(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	region, hasRegion := p.paintRegion(rs)
	if !hasRegion {
		return rs
	}
	state := region.PaintState().ClampCursor(canvas.Width(), canvas.Height())
	x := args.Int("x", state.CursorX)
	y := args.Int("y", state.CursorY)
	cell, ok := canvas.Eyedrop(x, y)
	if !ok {
		return rs
	}
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		return st.ApplyEyedrop(cell)
	})
}

func (p *Prototype) stepPaintUndo(rs values.RunState, args values.Args) values.RunState {
	region, hasRegion := p.paintRegion(rs)
	if !hasRegion {
		return rs
	}
	prevCanvas, nextState, ok := region.PaintState().PopUndo()
	if !ok {
		return rs
	}
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	current := values.PaintCanvasFromRecord(rec)
	return p.persistPaintCanvas(rs, rec, current, prevCanvas, false, func(_ values.PaintState) values.PaintState {
		return nextState
	})
}

func (p *Prototype) stepPaintClear(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	_, hasRegion := p.paintRegion(rs)
	next := canvas.Clear()
	return p.persistPaintCanvas(rs, rec, canvas, next, hasRegion, func(st values.PaintState) values.PaintState {
		st.BoxAnchor = nil
		st.LineAnchor = nil
		return st
	})
}

func (p *Prototype) stepPaintSnapshot(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.resolvePaintRecord(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	canvas := values.PaintCanvasFromRecord(rec)
	return rs.WithValue("", canvas.SnapshotSummary(rec))
}

func (p *Prototype) stepPaintSwapColors(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		return st.SwapColors()
	})
}

func (p *Prototype) stepPaintOpenPalette(rs values.RunState, args values.Args) values.RunState {
	target := args.String("target", "fg")
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		st.TextMode = false
		return st.OpenPalette(target)
	})
}

func (p *Prototype) stepPaintPaletteMove(rs values.RunState, args values.Args) values.RunState {
	dx := args.Int("dx", 0)
	dy := args.Int("dy", 0)
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		return st.MovePalette(dx, dy)
	})
}

func (p *Prototype) stepPaintPaletteSwitch(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		return st.TogglePaletteTarget()
	})
}

func (p *Prototype) stepPaintPaletteCommit(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		return st.CommitPalette()
	})
}

func (p *Prototype) stepPaintPaletteCancel(rs values.RunState, _ values.Args) values.RunState {
	return p.updatePaintStateOnly(rs, func(st values.PaintState) values.PaintState {
		return st.CancelPalette()
	})
}
