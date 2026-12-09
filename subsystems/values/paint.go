package values

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	// PaintMode is the interactive drawing mode for Paint Canvas regions.
	PaintMode = "paint"
	// PaintTextMode writes printable characters directly onto canvas cells.
	PaintTextMode = "paint-text"

	// PaintDefaultWidth is the default canvas width in terminal cells.
	PaintDefaultWidth = 80
	// PaintDefaultHeight is the default canvas height in terminal cells.
	PaintDefaultHeight = 28
	// PaintMaxWidth caps canvas width to keep rendering and flood-fill bounded.
	PaintMaxWidth = 240
	// PaintMaxHeight caps canvas height to keep rendering and flood-fill bounded.
	PaintMaxHeight = 120
	// PaintMaxUndo bounds the per-region undo stack depth.
	PaintMaxUndo = 64
)

// PaintPoint is a zero-based (X, Y) cell coordinate on a PaintCanvas.
type PaintPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// PaintCell is one styled glyph cell in a PaintCanvas.
type PaintCell struct {
	Ch   string `json:"ch"`
	Fg   string `json:"fg,omitempty"`
	Bg   string `json:"bg,omitempty"`
	Bold bool   `json:"bold,omitempty"`
}

// PaintCellUpdate is a coordinate + cell payload used for batch updates.
type PaintCellUpdate struct {
	X    int       `json:"x"`
	Y    int       `json:"y"`
	Cell PaintCell `json:"cell"`
}

// PaintSwatch is one named truecolor palette entry (empty Hex means transparent/default).
type PaintSwatch struct {
	Name string
	Hex  string
}

//go:embed paint_palette.json
var paintPaletteData []byte

type paintGridSwatchConfig struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type paintGridRowConfig struct {
	Label    string                  `json:"label"`
	Swatches []paintGridSwatchConfig `json:"swatches"`
}

type paintPaletteConfig struct {
	Order        []string             `json:"order"`
	Roles        map[string]string    `json:"roles"`
	Aliases      map[string]string    `json:"aliases"`
	HueColumns   []string             `json:"hueColumns"`
	GridRows     []paintGridRowConfig `json:"gridRows"`
	Brushes      []string             `json:"brushes"`
	BorderStyles []string             `json:"borderStyles"`
}

var (
	defaultPaintPalette      []PaintSwatch
	defaultPaintRoles        map[string]string
	defaultPaintAliases      map[string]string
	defaultPaintBrushes      []string
	defaultPaintBorderStyles []string
)

func init() {
	var cfg paintPaletteConfig
	if err := json.Unmarshal(paintPaletteData, &cfg); err != nil {
		panic("values: decode paint_palette.json: " + err.Error())
	}
	defaultPaintRoles = cfg.Roles
	defaultPaintAliases = cfg.Aliases
	defaultPaintHueColumns = cfg.HueColumns
	defaultPaintGridRows = make([]PaintPaletteRow, 0, len(cfg.GridRows))
	for _, row := range cfg.GridRows {
		sw := make([]PaintSwatch, 0, len(row.Swatches))
		for _, item := range row.Swatches {
			sw = append(sw, PaintSwatch{Name: item.Name, Hex: cfg.Roles[item.Role]})
		}
		defaultPaintGridRows = append(defaultPaintGridRows, PaintPaletteRow{Label: row.Label, Swatches: sw})
	}
	defaultPaintBrushes = cfg.Brushes
	defaultPaintBorderStyles = cfg.BorderStyles
	defaultPaintPalette = make([]PaintSwatch, 0, len(cfg.Order))
	for _, name := range cfg.Order {
		defaultPaintPalette = append(defaultPaintPalette, PaintSwatch{
			Name: name,
			Hex:  cfg.Roles[name],
		})
	}
}

// PaintSwatchHex resolves a swatch name or alias to its configured hex color.
func PaintSwatchHex(name string) string {
	key := strings.TrimSpace(name)
	if hex, ok := defaultPaintRoles[key]; ok {
		return hex
	}
	lower := strings.ToLower(key)
	if hex, ok := defaultPaintRoles[lower]; ok {
		return hex
	}
	if target, ok := defaultPaintAliases[lower]; ok {
		return defaultPaintRoles[target]
	}
	return ""
}

// PaintPalette returns a copy of the curated truecolor swatch table.
func PaintPalette() []PaintSwatch { return slices.Clone(defaultPaintPalette) }

// PaintBrushes returns a copy of the curated brush glyph table.
func PaintBrushes() []string { return slices.Clone(defaultPaintBrushes) }

// PaintBorderStyles returns a copy of the supported box border styles.
func PaintBorderStyles() []string { return slices.Clone(defaultPaintBorderStyles) }

// PaintCanvas is an immutable sparse 2D ANSI cell grid.
type PaintCanvas struct {
	width  int
	height int
	cells  map[PaintPoint]PaintCell
}

// NewPaintCanvas returns an empty canvas clamped to valid bounds.
func NewPaintCanvas(width, height int) PaintCanvas {
	if width <= 0 {
		width = PaintDefaultWidth
	}
	if height <= 0 {
		height = PaintDefaultHeight
	}
	width = min(width, PaintMaxWidth)
	height = min(height, PaintMaxHeight)
	return PaintCanvas{
		width:  width,
		height: height,
		cells:  map[PaintPoint]PaintCell{},
	}
}

// PaintCanvasFromRecord decodes a paint Record into an immutable PaintCanvas.
func PaintCanvasFromRecord(rec Record) PaintCanvas {
	w := PaintDefaultWidth
	if v, ok := asInt(rec.Field("width").Value); ok && v > 0 {
		w = v
	}
	h := PaintDefaultHeight
	if v, ok := asInt(rec.Field("height").Value); ok && v > 0 {
		h = v
	}
	canvas := NewPaintCanvas(w, h)
	rawCells := DecodePaintCells(rec.Field("cells").Value)
	if len(rawCells) == 0 {
		return canvas
	}
	cells := make(map[PaintPoint]PaintCell, len(rawCells))
	for pt, cell := range rawCells {
		if canvas.InBounds(pt.X, pt.Y) {
			if norm, keep := normalizePaintCell(cell); keep {
				cells[pt] = norm
			}
		}
	}
	canvas.cells = cells
	return canvas
}

// DecodePaintCells parses sparse map ("x,y" -> cell) or list ([{x,y,ch,fg,bg,bold}]) storage.
func DecodePaintCells(raw any) map[PaintPoint]PaintCell {
	out := map[PaintPoint]PaintCell{}
	switch v := raw.(type) {
	case map[string]any:
		for key, item := range v {
			pt, ok := parsePaintCoord(key)
			if !ok {
				continue
			}
			if cell, ok := decodePaintCell(item); ok {
				out[pt] = cell
			}
		}
	case Args:
		for key, item := range v {
			pt, ok := parsePaintCoord(key)
			if !ok {
				continue
			}
			if cell, ok := decodePaintCell(item); ok {
				out[pt] = cell
			}
		}
	case []any:
		for _, item := range v {
			m := asAnyMap(item)
			if m == nil {
				continue
			}
			x, hasX := asInt(m["x"])
			y, hasY := asInt(m["y"])
			if !hasX || !hasY {
				continue
			}
			if cell, ok := decodePaintCell(m); ok {
				out[PaintPoint{X: x, Y: y}] = cell
			}
		}
	case []Map:
		for _, m := range v {
			x, hasX := asInt(m["x"])
			y, hasY := asInt(m["y"])
			if !hasX || !hasY {
				continue
			}
			if cell, ok := decodePaintCell(m); ok {
				out[PaintPoint{X: x, Y: y}] = cell
			}
		}
	}
	return out
}

func asAnyMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case Args:
		return map[string]any(m)
	}
	return nil
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(n))
		return parsed, err == nil
	}
	return 0, false
}

func parsePaintCoord(key string) (PaintPoint, bool) {
	left, right, ok := strings.Cut(key, ",")
	if !ok {
		return PaintPoint{}, false
	}
	x, errX := strconv.Atoi(strings.TrimSpace(left))
	y, errY := strconv.Atoi(strings.TrimSpace(right))
	if errX != nil || errY != nil {
		return PaintPoint{}, false
	}
	return PaintPoint{X: x, Y: y}, true
}

func encodePaintCoord(pt PaintPoint) string {
	return strconv.Itoa(pt.X) + "," + strconv.Itoa(pt.Y)
}

func decodePaintCell(raw any) (PaintCell, bool) {
	m := asAnyMap(raw)
	if m == nil {
		return PaintCell{}, false
	}
	cell := PaintCell{}
	if ch, ok := m["ch"].(string); ok {
		cell.Ch = ch
	}
	if fg, ok := m["fg"].(string); ok {
		cell.Fg = strings.TrimSpace(fg)
	}
	if bg, ok := m["bg"].(string); ok {
		cell.Bg = strings.TrimSpace(bg)
	}
	if bold, ok := m["bold"].(bool); ok {
		cell.Bold = bold
	}
	return normalizePaintCell(cell)
}

func normalizePaintCell(cell PaintCell) (PaintCell, bool) {
	cell.Fg = strings.TrimSpace(cell.Fg)
	cell.Bg = strings.TrimSpace(cell.Bg)
	if cell.Ch == "" {
		if cell.Bg == "" {
			return PaintCell{}, false
		}
		cell.Ch = " "
	} else {
		runes := []rune(cell.Ch)
		if len(runes) > 1 {
			cell.Ch = string(runes[0])
		}
	}
	if cell.Ch == " " && cell.Bg == "" && cell.Fg == "" && !cell.Bold {
		return PaintCell{}, false
	}
	return cell, true
}

func (c PaintCanvas) Width() int     { return c.width }
func (c PaintCanvas) Height() int    { return c.height }
func (c PaintCanvas) CellCount() int { return len(c.cells) }

// InBounds reports whether (x, y) lies inside the canvas dimensions.
func (c PaintCanvas) InBounds(x, y int) bool {
	return x >= 0 && x < c.width && y >= 0 && y < c.height
}

// Cell returns the styled cell at (x, y), if present.
func (c PaintCanvas) Cell(x, y int) (PaintCell, bool) {
	cell, ok := c.cells[PaintPoint{X: x, Y: y}]
	return cell, ok
}

// Cells returns a defensive copy of the sparse cell map.
func (c PaintCanvas) Cells() map[PaintPoint]PaintCell {
	if len(c.cells) == 0 {
		return map[PaintPoint]PaintCell{}
	}
	return maps.Clone(c.cells)
}

func (c PaintCanvas) cloneCells() map[PaintPoint]PaintCell {
	out := make(map[PaintPoint]PaintCell, len(c.cells))
	maps.Copy(out, c.cells)
	return out
}

// ToRecordMap serializes the canvas into compact sparse "x,y" -> cell map storage.
func (c PaintCanvas) ToRecordMap() Map {
	out := make(Map, len(c.cells))
	for pt, cell := range c.cells {
		entry := Map{"ch": cell.Ch}
		if cell.Fg != "" {
			entry["fg"] = cell.Fg
		}
		if cell.Bg != "" {
			entry["bg"] = cell.Bg
		}
		if cell.Bold {
			entry["bold"] = true
		}
		out[encodePaintCoord(pt)] = entry
	}
	return out
}

// SetCell returns a new PaintCanvas with (x, y) set to cell (or erased when empty).
func (c PaintCanvas) SetCell(x, y int, cell PaintCell) PaintCanvas {
	if !c.InBounds(x, y) {
		return c
	}
	next := c.cloneCells()
	pt := PaintPoint{X: x, Y: y}
	if norm, keep := normalizePaintCell(cell); keep {
		next[pt] = norm
	} else {
		delete(next, pt)
	}
	c.cells = next
	return c
}

// SetCells applies a batch of cell updates in a single immutable transition.
func (c PaintCanvas) SetCells(updates []PaintCellUpdate) PaintCanvas {
	if len(updates) == 0 {
		return c
	}
	next := c.cloneCells()
	for _, upd := range updates {
		if !c.InBounds(upd.X, upd.Y) {
			continue
		}
		pt := PaintPoint{X: upd.X, Y: upd.Y}
		if norm, keep := normalizePaintCell(upd.Cell); keep {
			next[pt] = norm
		} else {
			delete(next, pt)
		}
	}
	c.cells = next
	return c
}

// EraseCell returns a new PaintCanvas with (x, y) removed.
func (c PaintCanvas) EraseCell(x, y int) PaintCanvas {
	pt := PaintPoint{X: x, Y: y}
	if _, exists := c.cells[pt]; !exists {
		return c
	}
	next := c.cloneCells()
	delete(next, pt)
	c.cells = next
	return c
}

// DrawText writes text runes starting at (x, y), wrapping lines on '\n'.
func (c PaintCanvas) DrawText(x, y int, text, fg, bg string, bold ...bool) PaintCanvas {
	if text == "" {
		return c
	}
	isBold := len(bold) > 0 && bold[0]
	next := c.cloneCells()
	cx, cy := x, y
	for _, r := range text {
		if r == '\r' {
			continue
		}
		if r == '\n' {
			cx = x
			cy++
			continue
		}
		if c.InBounds(cx, cy) {
			pt := PaintPoint{X: cx, Y: cy}
			cell := PaintCell{Ch: string(r), Fg: fg, Bg: bg, Bold: isBold}
			if norm, keep := normalizePaintCell(cell); keep {
				next[pt] = norm
			} else {
				delete(next, pt)
			}
		}
		cx++
	}
	c.cells = next
	return c
}

type boxGlyphSet struct {
	tl, tr, bl, br, h, v string
}

func borderGlyphs(style string) boxGlyphSet {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "rounded":
		return boxGlyphSet{tl: "╭", tr: "╮", bl: "╰", br: "╯", h: "─", v: "│"}
	case "heavy":
		return boxGlyphSet{tl: "┏", tr: "┓", bl: "┗", br: "┛", h: "━", v: "┃"}
	case "double":
		return boxGlyphSet{tl: "╔", tr: "╗", bl: "╚", br: "╝", h: "═", v: "║"}
	default:
		return boxGlyphSet{tl: "┌", tr: "┐", bl: "└", br: "┘", h: "─", v: "│"}
	}
}

// DrawBox draws a box border from (x1, y1) to (x2, y2) with optional title on the top edge.
func (c PaintCanvas) DrawBox(x1, y1, x2, y2 int, style, fg, bg, title string) PaintCanvas {
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	g := borderGlyphs(style)
	next := c.cloneCells()
	put := func(x, y int, ch string, bold bool) {
		if !c.InBounds(x, y) {
			return
		}
		if norm, keep := normalizePaintCell(PaintCell{Ch: ch, Fg: fg, Bg: bg, Bold: bold}); keep {
			next[PaintPoint{X: x, Y: y}] = norm
		}
	}
	switch {
	case x1 == x2 && y1 == y2:
		put(x1, y1, g.tl, false)
	case y1 == y2:
		for x := x1; x <= x2; x++ {
			put(x, y1, g.h, false)
		}
	case x1 == x2:
		for y := y1; y <= y2; y++ {
			put(x1, y, g.v, false)
		}
	default:
		put(x1, y1, g.tl, false)
		put(x2, y1, g.tr, false)
		put(x1, y2, g.bl, false)
		put(x2, y2, g.br, false)
		for x := x1 + 1; x < x2; x++ {
			put(x, y1, g.h, false)
			put(x, y2, g.h, false)
		}
		for y := y1 + 1; y < y2; y++ {
			put(x1, y, g.v, false)
			put(x2, y, g.v, false)
		}
		if title = strings.TrimSpace(title); title != "" && x2-x1 >= 3 {
			label := []rune(" " + title + " ")
			maxRunes := x2 - x1 - 1
			if len(label) > maxRunes {
				label = label[:maxRunes]
			}
			for i, r := range label {
				put(x1+1+i, y1, string(r), true)
			}
		}
	}
	c.cells = next
	return c
}

// DrawLine draws a Bresenham line from (x1, y1) to (x2, y2).
func (c PaintCanvas) DrawLine(x1, y1, x2, y2 int, ch, fg, bg string) PaintCanvas {
	if ch == "" {
		switch {
		case x1 == x2 && y1 == y2:
			ch = "█"
		case y1 == y2:
			ch = "─"
		case x1 == x2:
			ch = "│"
		case (x2-x1)*(y2-y1) > 0:
			ch = "╲"
		default:
			ch = "╱"
		}
	}
	next := c.cloneCells()
	dx := x2 - x1
	if dx < 0 {
		dx = -dx
	}
	sx := 1
	if x1 > x2 {
		sx = -1
	}
	dy := y2 - y1
	if dy < 0 {
		dy = -dy
	}
	sy := 1
	if y1 > y2 {
		sy = -1
	}
	err := dx - dy
	x, y := x1, y1
	for {
		if c.InBounds(x, y) {
			if norm, keep := normalizePaintCell(PaintCell{Ch: ch, Fg: fg, Bg: bg}); keep {
				next[PaintPoint{X: x, Y: y}] = norm
			} else {
				delete(next, PaintPoint{X: x, Y: y})
			}
		}
		if x == x2 && y == y2 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x += sx
		}
		if e2 < dx {
			err += dx
			y += sy
		}
	}
	c.cells = next
	return c
}

// FloodFill performs a bounded 4-connected BFS flood fill starting at (x, y).
func (c PaintCanvas) FloodFill(x, y int, ch, fg, bg string) PaintCanvas {
	if !c.InBounds(x, y) {
		return c
	}
	target := c.cells[PaintPoint{X: x, Y: y}]
	replacement, keep := normalizePaintCell(PaintCell{Ch: ch, Fg: fg, Bg: bg})
	if keep && target == replacement {
		return c
	}
	if !keep && target == (PaintCell{}) {
		return c
	}
	next := c.cloneCells()
	visited := make([]bool, c.width*c.height)
	queue := []PaintPoint{{X: x, Y: y}}
	visited[y*c.width+x] = true
	for len(queue) > 0 {
		pt := queue[0]
		queue = queue[1:]
		if keep {
			next[pt] = replacement
		} else {
			delete(next, pt)
		}
		for _, neighbor := range [4]PaintPoint{
			{X: pt.X + 1, Y: pt.Y},
			{X: pt.X - 1, Y: pt.Y},
			{X: pt.X, Y: pt.Y + 1},
			{X: pt.X, Y: pt.Y - 1},
		} {
			if !c.InBounds(neighbor.X, neighbor.Y) {
				continue
			}
			idx := neighbor.Y*c.width + neighbor.X
			if visited[idx] {
				continue
			}
			if c.cells[neighbor] != target {
				continue
			}
			visited[idx] = true
			queue = append(queue, neighbor)
		}
	}
	c.cells = next
	return c
}

// Clear returns an empty canvas keeping the same dimensions.
func (c PaintCanvas) Clear() PaintCanvas {
	return PaintCanvas{
		width:  c.width,
		height: c.height,
		cells:  map[PaintPoint]PaintCell{},
	}
}

// Eyedrop reads the styled cell at (x, y).
func (c PaintCanvas) Eyedrop(x, y int) (PaintCell, bool) {
	return c.Cell(x, y)
}

// SnapshotASCII returns coordinate-aligned plain text lines (0-based row y, col x)
// trimmed of trailing spaces and empty trailing rows for concise agent inspection.
func (c PaintCanvas) SnapshotASCII() string {
	if len(c.cells) == 0 {
		return ""
	}
	maxY := 0
	for pt := range c.cells {
		if pt.Y > maxY {
			maxY = pt.Y
		}
	}
	lines := make([]string, maxY+1)
	rowBuf := make([]rune, c.width)
	for y := 0; y <= maxY; y++ {
		for x := range rowBuf {
			rowBuf[x] = ' '
		}
		lastNonSpace := -1
		for x := 0; x < c.width; x++ {
			if cell, ok := c.cells[PaintPoint{X: x, Y: y}]; ok && cell.Ch != "" {
				r := []rune(cell.Ch)[0]
				rowBuf[x] = r
				if r != ' ' {
					lastNonSpace = x
				}
			}
		}
		if lastNonSpace >= 0 {
			lines[y] = string(rowBuf[:lastNonSpace+1])
		}
	}
	return strings.Join(lines, "\n")
}

// SnapshotSummary builds the structured agent-readable canvas summary.
func (c PaintCanvas) SnapshotSummary(rec Record) Map {
	return Map{
		"ref":       rec.Ref().String(),
		"title":     rec.Title(),
		"width":     c.width,
		"height":    c.height,
		"cellCount": len(c.cells),
		"ascii":     c.SnapshotASCII(),
		"notes":     rec.Field("notes").DisplayText(),
	}
}

// PaintState holds per-region interactive cursor, tool, color, anchor and undo state.
type PaintState struct {
	CursorX       int
	CursorY       int
	DrawMode      bool
	TextMode      bool
	TextAnchorX   int
	BoxAnchor     *PaintPoint
	LineAnchor    *PaintPoint
	BrushIndex    int
	FgIndex       int
	BgIndex       int
	BorderIndex   int
	CustomBrush   string
	CustomFg      string
	CustomBg      string
	PaletteOpen   bool
	PaletteTarget string
	PaletteRow    int
	PaletteCol    int
	PalettePrevFg string
	PalettePrevBg string
	UndoStack     []PaintCanvas
}

// DefaultPaintState initializes a ready-to-draw tool state.
func DefaultPaintState() PaintState {
	return PaintState{
		BrushIndex:  0,
		FgIndex:     1, // cyan
		BgIndex:     0, // none
		BorderIndex: 1, // rounded
	}
}

// Clone returns an independent copy of PaintState.
func (s PaintState) Clone() PaintState {
	if s.BoxAnchor != nil {
		pt := *s.BoxAnchor
		s.BoxAnchor = &pt
	}
	if s.LineAnchor != nil {
		pt := *s.LineAnchor
		s.LineAnchor = &pt
	}
	if len(s.UndoStack) > 0 {
		s.UndoStack = slices.Clone(s.UndoStack)
	}
	return s
}

// Brush returns the active brush glyph.
func (s PaintState) Brush() string {
	if s.CustomBrush != "" {
		return s.CustomBrush
	}
	idx := wrapIndex(s.BrushIndex, len(defaultPaintBrushes))
	return defaultPaintBrushes[idx]
}

// Fg returns the active foreground color hex (or "" for none).
func (s PaintState) Fg() string {
	if s.CustomFg != "" {
		return s.CustomFg
	}
	idx := wrapIndex(s.FgIndex, len(defaultPaintPalette))
	return defaultPaintPalette[idx].Hex
}

// FgName returns a human-readable foreground swatch name.
func (s PaintState) FgName() string {
	if s.CustomFg != "" {
		return PaintColorName(s.CustomFg)
	}
	idx := wrapIndex(s.FgIndex, len(defaultPaintPalette))
	return defaultPaintPalette[idx].Name
}

// Bg returns the active background color hex (or "" for transparent/none).
func (s PaintState) Bg() string {
	if s.CustomBg != "" {
		return s.CustomBg
	}
	idx := wrapIndex(s.BgIndex, len(defaultPaintPalette))
	return defaultPaintPalette[idx].Hex
}

// BgName returns a human-readable background swatch name.
func (s PaintState) BgName() string {
	if s.CustomBg != "" {
		return PaintColorName(s.CustomBg)
	}
	idx := wrapIndex(s.BgIndex, len(defaultPaintPalette))
	return defaultPaintPalette[idx].Name
}

// BorderStyle returns the active box border style name.
func (s PaintState) BorderStyle() string {
	idx := wrapIndex(s.BorderIndex, len(defaultPaintBorderStyles))
	return defaultPaintBorderStyles[idx]
}

// ActiveCell returns a PaintCell constructed from the current brush, fg and bg.
func (s PaintState) ActiveCell() PaintCell {
	return PaintCell{Ch: s.Brush(), Fg: s.Fg(), Bg: s.Bg()}
}

// ClampCursor keeps the cursor within [0..width-1, 0..height-1].
func (s PaintState) ClampCursor(width, height int) PaintState {
	if width <= 0 {
		width = PaintDefaultWidth
	}
	if height <= 0 {
		height = PaintDefaultHeight
	}
	s.CursorX = max(0, min(s.CursorX, width-1))
	s.CursorY = max(0, min(s.CursorY, height-1))
	return s
}

// MoveCursor shifts the cursor by (dx, dy) and clamps to canvas bounds.
func (s PaintState) MoveCursor(dx, dy, width, height int) PaintState {
	s.CursorX += dx
	s.CursorY += dy
	return s.ClampCursor(width, height)
}

// CycleFg advances the foreground swatch by delta (default +1).
func (s PaintState) CycleFg(delta int) PaintState {
	if delta == 0 {
		delta = 1
	}
	s.CustomFg = ""
	s.FgIndex = wrapIndex(s.FgIndex+delta, len(defaultPaintPalette))
	return s
}

// CycleBg advances the background swatch by delta (default +1).
func (s PaintState) CycleBg(delta int) PaintState {
	if delta == 0 {
		delta = 1
	}
	s.CustomBg = ""
	s.BgIndex = wrapIndex(s.BgIndex+delta, len(defaultPaintPalette))
	return s
}

// SetFg selects a swatch matching hex or stores it as CustomFg.
func (s PaintState) SetFg(hex string) PaintState {
	hex = strings.TrimSpace(hex)
	if idx := findSwatchIndex(hex); idx >= 0 {
		s.FgIndex = idx
		s.CustomFg = ""
		return s
	}
	s.CustomFg = hex
	return s
}

// SetBg selects a swatch matching hex or stores it as CustomBg.
func (s PaintState) SetBg(hex string) PaintState {
	hex = strings.TrimSpace(hex)
	if idx := findSwatchIndex(hex); idx >= 0 {
		s.BgIndex = idx
		s.CustomBg = ""
		return s
	}
	s.CustomBg = hex
	return s
}

// ClearColors resets foreground and background colors to transparent/none.
func (s PaintState) ClearColors() PaintState {
	s.FgIndex = 0
	s.BgIndex = 0
	s.CustomFg = ""
	s.CustomBg = ""
	return s
}

// CycleBrush advances the brush glyph by delta (default +1).
func (s PaintState) CycleBrush(delta int) PaintState {
	if delta == 0 {
		delta = 1
	}
	s.CustomBrush = ""
	s.BrushIndex = wrapIndex(s.BrushIndex+delta, len(defaultPaintBrushes))
	return s
}

// SetBrush sets a specific brush glyph.
func (s PaintState) SetBrush(ch string) PaintState {
	if ch == "" {
		return s
	}
	ch = string([]rune(ch)[0])
	if idx := slices.Index(defaultPaintBrushes, ch); idx >= 0 {
		s.BrushIndex = idx
		s.CustomBrush = ""
		return s
	}
	s.CustomBrush = ch
	return s
}

// CycleBorder advances the box border style by delta (default +1).
func (s PaintState) CycleBorder(delta int) PaintState {
	if delta == 0 {
		delta = 1
	}
	s.BorderIndex = wrapIndex(s.BorderIndex+delta, len(defaultPaintBorderStyles))
	return s
}

// SetBorder selects a named border style when valid.
func (s PaintState) SetBorder(style string) PaintState {
	if idx := slices.Index(defaultPaintBorderStyles, strings.ToLower(strings.TrimSpace(style))); idx >= 0 {
		s.BorderIndex = idx
	}
	return s
}

// ApplyEyedrop adopts the brush, foreground and background from cell.
func (s PaintState) ApplyEyedrop(cell PaintCell) PaintState {
	if cell.Ch != "" {
		s = s.SetBrush(cell.Ch)
	}
	s = s.SetFg(cell.Fg)
	s = s.SetBg(cell.Bg)
	return s
}

// PushUndo saves canvas onto the bounded undo stack.
func (s PaintState) PushUndo(canvas PaintCanvas) PaintState {
	stack := slices.Clone(s.UndoStack)
	stack = append(stack, PaintCanvas{
		width:  canvas.width,
		height: canvas.height,
		cells:  canvas.cloneCells(),
	})
	if len(stack) > PaintMaxUndo {
		stack = stack[len(stack)-PaintMaxUndo:]
	}
	s.UndoStack = stack
	return s
}

// PopUndo pops the most recent snapshot from the undo stack.
func (s PaintState) PopUndo() (PaintCanvas, PaintState, bool) {
	if len(s.UndoStack) == 0 {
		return PaintCanvas{}, s, false
	}
	last := s.UndoStack[len(s.UndoStack)-1]
	s.UndoStack = slices.Clone(s.UndoStack[:len(s.UndoStack)-1])
	return last, s, true
}

func findSwatchIndex(hex string) int {
	lower := strings.ToLower(strings.TrimSpace(hex))
	for i, sw := range defaultPaintPalette {
		if strings.ToLower(sw.Hex) == lower || (lower != "" && strings.ToLower(sw.Name) == lower) {
			return i
		}
	}
	return -1
}

func wrapIndex(idx, n int) int {
	if n <= 0 {
		return 0
	}
	return ((idx % n) + n) % n
}

// FormatPaintStatusLabel builds a compact summary of the active paint mode.
func (s PaintState) FormatPaintStatusLabel() string {
	switch {
	case s.PaletteOpen:
		if s.PaletteTarget == "bg" {
			return "PALETTE:BG"
		}
		return "PALETTE:FG"
	case s.TextMode:
		return "TEXT"
	case s.BoxAnchor != nil:
		return fmt.Sprintf("BOX(%d,%d)", s.BoxAnchor.X, s.BoxAnchor.Y)
	case s.LineAnchor != nil:
		return fmt.Sprintf("LINE(%d,%d)", s.LineAnchor.X, s.LineAnchor.Y)
	case s.DrawMode:
		return "DRAW"
	default:
		return "PAINT"
	}
}
