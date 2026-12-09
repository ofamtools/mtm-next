package ui

import (
	"fmt"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const paintCSI = "\x1b["

func paintSGR(params string) string {
	return paintCSI + params + "m"
}

func buildPaint(in values.ViewInput) (ochazukeui.ViewNode, error) {
	rec, err := inputRecord(in)
	if err != nil {
		return ochazukeui.ViewNode{}, err
	}
	canvas := values.PaintCanvasFromRecord(rec)
	state := values.DefaultPaintState()
	if in.Paint != nil {
		state = in.Paint.Clone()
	}
	state = state.ClampCursor(canvas.Width(), canvas.Height())
	args := values.Args(in.Params)
	showGrid := args.Bool("showGrid", args.Bool("paintShowGrid", true))
	focused := args.Bool("focused", true)

	id := nodeID(in, "paint")
	toolbarLine := paintToolbarLine(canvas, state)
	gridLines := paintCanvasLines(canvas, state, showGrid, focused)
	cursorShape := "block"
	if state.TextMode {
		cursorShape = "bar"
	}

	facts := recordFacts(rec, values.Map{
		"width":         canvas.Width(),
		"height":        canvas.Height(),
		"cellCount":     canvas.CellCount(),
		"cursorX":       state.CursorX,
		"cursorY":       state.CursorY,
		"drawMode":      state.DrawMode,
		"textMode":      state.TextMode,
		"showGrid":      showGrid,
		"brush":         state.Brush(),
		"fg":            state.Fg(),
		"bg":            state.Bg(),
		"borderStyle":   state.BorderStyle(),
		"hasBoxAnchor":  state.BoxAnchor != nil,
		"hasLineAnchor": state.LineAnchor != nil,
		"undoDepth":     len(state.UndoStack),
	})

	toolbar := ochazukeui.ViewNode{
		ID:   id + "/toolbar",
		Kind: ochazukeui.KindRaw,
		Box:  layout.Constraints{FixedH: 1},
		Props: map[string]any{
			"lines": []string{toolbarLine},
		},
	}

	grid := ochazukeui.ViewNode{
		ID:        id + "/grid",
		Kind:      ochazukeui.KindRaw,
		Focusable: true,
		Scope:     "paint",
		Ref:       coreRef(rec.Ref()),
		Box:       layout.Constraints{Flex: 1},
		Traits:    []string{"scroll"},
		Facts:     facts,
		Props: map[string]any{
			"lines": gridLines,
			"cursor": values.Map{
				"x":     state.CursorX,
				"y":     state.CursorY,
				"shape": cursorShape,
			},
		},
	}

	children := []ochazukeui.ViewNode{toolbar}
	if state.PaletteOpen {
		palLines := paintPaletteDrawerLines(state)
		children = append(children, ochazukeui.ViewNode{
			ID:   id + "/palette",
			Kind: ochazukeui.KindRaw,
			Box:  layout.Constraints{FixedH: len(palLines)},
			Props: map[string]any{
				"lines": palLines,
			},
		})
	}
	children = append(children, grid)

	return ochazukeui.ViewNode{
		ID:       id,
		Kind:     ochazukeui.KindVStack,
		Title:    rec.HumanTitle(),
		Scope:    "paint",
		Ref:      coreRef(rec.Ref()),
		Box:      layout.Constraints{Flex: 1},
		Facts:    facts,
		Props:    map[string]any{"focusTarget": grid.ID},
		Children: children,
	}, nil
}

func paintToolbarLine(canvas values.PaintCanvas, state values.PaintState) string {
	reset := paintSGR("0")
	bold := paintSGR("1")
	mutedFg := ansiFgSeq(values.PaintSwatchHex("toolbarMuted"))
	darkInk := ansiFgSeq(values.PaintSwatchHex("black"))

	var b strings.Builder

	// Mode pill
	pillRole := "cyan"
	switch {
	case state.TextMode:
		pillRole = "amber"
	case state.BoxAnchor != nil || state.LineAnchor != nil:
		pillRole = "lavender"
	case state.DrawMode:
		pillRole = "mint"
	}
	b.WriteString(bold)
	b.WriteString(ansiBgSeq(values.PaintSwatchHex(pillRole)))
	b.WriteString(darkInk)
	b.WriteString(" ")
	b.WriteString(state.FormatPaintStatusLabel())
	b.WriteString(" ")
	b.WriteString(reset)
	b.WriteString(" ")

	// Brush swatch
	b.WriteString(mutedFg + "Brush:" + reset + "[")
	b.WriteString(stylePaintCell(state.ActiveCell()))
	b.WriteString("] ")

	// FG swatch
	b.WriteString(mutedFg + "FG:" + reset)
	if fg := state.Fg(); fg != "" {
		b.WriteString(ansiFgSeq(fg) + "██" + reset + " " + state.FgName())
	} else {
		b.WriteString(mutedFg + "none" + reset)
	}
	b.WriteString(" ")

	// BG swatch
	b.WriteString(mutedFg + "BG:" + reset)
	if bg := state.Bg(); bg != "" {
		b.WriteString(ansiBgSeq(bg) + "  " + reset + " " + state.BgName())
	} else {
		b.WriteString(mutedFg + "none" + reset)
	}
	b.WriteString(" ")

	// Border, coordinates and cell count
	fmt.Fprintf(&b, "%sBox:%s%s (%d,%d) %dx%d · %dc ",
		mutedFg, reset, state.BorderStyle(),
		state.CursorX, state.CursorY, canvas.Width(), canvas.Height(), canvas.CellCount(),
	)

	// Mode-sensitive hints
	b.WriteString(mutedFg)
	switch {
	case state.PaletteOpen:
		b.WriteString("hjkl:pick swatch · Tab:FG/BG · s:swap · 0:clear · Enter/Space:apply · Esc:cancel")
	case state.TextMode:
		b.WriteString("type directly · Enter:newline · Backspace:erase · Esc:done")
	default:
		b.WriteString("hjkl:move spc:stamp d:draw i:text b:box v:line f:fill p/c:fg-pal P/C:bg-pal s:swap []:brush B:box y:drop u:undo X:clear")
	}
	b.WriteString(reset)
	return b.String()
}

func paintPaletteDrawerLines(state values.PaintState) []string {
	reset := paintSGR("0")
	bold := paintSGR("1")
	mutedFg := ansiFgSeq(values.PaintSwatchHex("toolbarMuted"))
	accentBg := ansiBgSeq(values.PaintSwatchHex("cyan"))
	amberBg := ansiBgSeq(values.PaintSwatchHex("amber"))
	darkInk := ansiFgSeq(values.PaintSwatchHex("black"))
	whiteFg := ansiFgSeq(values.PaintSwatchHex("white"))

	sw := state.HoveredPaletteSwatch()
	hexLabel := sw.Hex
	if hexLabel == "" {
		hexLabel = "transparent"
	}

	var hdr strings.Builder
	if state.PaletteTarget != "bg" {
		hdr.WriteString(bold + accentBg + darkInk + " FG " + reset + " ")
	} else {
		hdr.WriteString(mutedFg + " FG " + reset + " ")
	}
	if state.PaletteTarget == "bg" {
		hdr.WriteString(bold + amberBg + darkInk + " BG " + reset + " ")
	} else {
		hdr.WriteString(mutedFg + " BG " + reset + " ")
	}
	hdr.WriteString(mutedFg + "Preview:" + reset + "[" + stylePaintCell(state.ActiveCell()) + "] ")
	if sw.Hex != "" {
		hdr.WriteString(ansiFgSeq(sw.Hex) + "██" + reset + " ")
	}
	fmt.Fprintf(&hdr, "%s%s%s %s(%s)%s  %sTab:FG/BG · s:swap · 0:clear · Enter:pick · Esc:cancel%s",
		bold, sw.Name, reset, mutedFg, hexLabel, reset, mutedFg, reset)

	cols := values.PaintHueColumns()
	var colHdr strings.Builder
	colHdr.WriteString(fmt.Sprintf("%s%-10s%s", mutedFg, "", reset))
	for _, name := range cols {
		colHdr.WriteString(fmt.Sprintf("%s %-3s%s", mutedFg, name, reset))
	}

	grid := values.PaintPaletteGrid()
	lines := make([]string, 0, len(grid)+2)
	lines = append(lines, hdr.String(), colHdr.String())
	for r, row := range grid {
		var line strings.Builder
		line.WriteString(fmt.Sprintf("%s%-10s%s", mutedFg, row.Label, reset))
		for c, swatch := range row.Swatches {
			selected := r == state.PaletteRow && c == state.PaletteCol
			if swatch.Hex == "" {
				if selected {
					line.WriteString(bold + whiteFg + "[··]" + reset)
				} else {
					line.WriteString(mutedFg + " ·· " + reset)
				}
				continue
			}
			block := ansiBgSeq(swatch.Hex) + "  " + reset
			if selected {
				line.WriteString(bold + whiteFg + "[" + reset + block + bold + whiteFg + "]" + reset)
			} else {
				line.WriteString(" " + block + " ")
			}
		}
		lines = append(lines, line.String())
	}
	return lines
}

func paintCanvasLines(canvas values.PaintCanvas, state values.PaintState, showGrid, focused bool) []string {
	reset := paintSGR("0")
	bold := paintSGR("1")
	darkInk := ansiFgSeq(values.PaintSwatchHex("black"))
	anchorBg := ansiBgSeq(values.PaintSwatchHex("lavender"))
	gridDot := ansiFgSeq(values.PaintSwatchHex("gridDot")) + "·" + reset

	w, h := canvas.Width(), canvas.Height()
	lines := make([]string, h)
	cursorRole := "cyan"
	switch {
	case state.TextMode:
		cursorRole = "amber"
	case state.DrawMode:
		cursorRole = "mint"
	}
	cursorBg := ansiBgSeq(values.PaintSwatchHex(cursorRole))

	for y := 0; y < h; y++ {
		var row strings.Builder
		for x := 0; x < w; x++ {
			cell, has := canvas.Cell(x, y)
			isCursor := focused && x == state.CursorX && y == state.CursorY
			isAnchor := (state.BoxAnchor != nil && state.BoxAnchor.X == x && state.BoxAnchor.Y == y) ||
				(state.LineAnchor != nil && state.LineAnchor.X == x && state.LineAnchor.Y == y)

			switch {
			case isCursor:
				ch := cell.Ch
				if !has || ch == "" {
					if showGrid {
						ch = "·"
					} else {
						ch = " "
					}
				}
				row.WriteString(bold)
				row.WriteString(cursorBg)
				row.WriteString(darkInk)
				row.WriteString(ch)
				row.WriteString(reset)
			case isAnchor:
				ch := cell.Ch
				if !has || ch == "" {
					ch = "+"
				}
				row.WriteString(bold)
				row.WriteString(anchorBg)
				row.WriteString(darkInk)
				row.WriteString(ch)
				row.WriteString(reset)
			case has:
				row.WriteString(stylePaintCell(cell))
			case showGrid:
				row.WriteString(gridDot)
			default:
				row.WriteByte(' ')
			}
		}
		lines[y] = row.String()
	}
	return lines
}

func stylePaintCell(cell values.PaintCell) string {
	ch := cell.Ch
	if ch == "" {
		ch = " "
	}
	fgSeq := ansiFgSeq(cell.Fg)
	bgSeq := ansiBgSeq(cell.Bg)
	if !cell.Bold && fgSeq == "" && bgSeq == "" {
		return ch
	}
	var b strings.Builder
	if cell.Bold {
		b.WriteString(paintSGR("1"))
	}
	b.WriteString(fgSeq)
	b.WriteString(bgSeq)
	b.WriteString(ch)
	b.WriteString(paintSGR("0"))
	return b.String()
}

func ansiFgSeq(color string) string {
	if r, g, b, ok := parsePaintColor(color); ok {
		return paintSGR(fmt.Sprintf("38;2;%d;%d;%d", r, g, b))
	}
	if n, ok := parseANSI256(color); ok {
		return paintSGR(fmt.Sprintf("38;5;%d", n))
	}
	return ""
}

func ansiBgSeq(color string) string {
	if r, g, b, ok := parsePaintColor(color); ok {
		return paintSGR(fmt.Sprintf("48;2;%d;%d;%d", r, g, b))
	}
	if n, ok := parseANSI256(color); ok {
		return paintSGR(fmt.Sprintf("48;5;%d", n))
	}
	return ""
}

func parsePaintColor(color string) (r, g, b uint8, ok bool) {
	c := strings.TrimSpace(color)
	if c == "" {
		return 0, 0, 0, false
	}
	if !strings.HasPrefix(c, "#") {
		if hex := values.PaintSwatchHex(c); hex != "" {
			c = hex
		}
	}
	hex := strings.TrimPrefix(c, "#")
	switch len(hex) {
	case 3:
		r64, err1 := strconv.ParseUint(hex[0:1]+hex[0:1], 16, 8)
		g64, err2 := strconv.ParseUint(hex[1:2]+hex[1:2], 16, 8)
		b64, err3 := strconv.ParseUint(hex[2:3]+hex[2:3], 16, 8)
		if err1 == nil && err2 == nil && err3 == nil {
			return uint8(r64), uint8(g64), uint8(b64), true
		}
	case 6:
		r64, err1 := strconv.ParseUint(hex[0:2], 16, 8)
		g64, err2 := strconv.ParseUint(hex[2:4], 16, 8)
		b64, err3 := strconv.ParseUint(hex[4:6], 16, 8)
		if err1 == nil && err2 == nil && err3 == nil {
			return uint8(r64), uint8(g64), uint8(b64), true
		}
	}
	return 0, 0, 0, false
}

func parseANSI256(color string) (int, bool) {
	c := strings.TrimSpace(color)
	if c == "" {
		return 0, false
	}
	n, err := strconv.Atoi(c)
	if err != nil || n < 0 || n > 255 {
		return 0, false
	}
	return n, true
}
