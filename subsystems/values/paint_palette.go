package values

import (
	"slices"
	"strings"
)

// PaintPaletteMode navigates the 2D truecolor palette drawer with live preview.
const PaintPaletteMode = "paint-palette"

// PaintPaletteRow is one horizontal luminance/neutral band in the 2D color picker.
type PaintPaletteRow struct {
	Label    string        `json:"label"`
	Swatches []PaintSwatch `json:"swatches"`
}

var (
	defaultPaintHueColumns []string
	defaultPaintGridRows   []PaintPaletteRow
)

// PaintHueColumns returns the short 12-hue column headers for the 2D palette.
func PaintHueColumns() []string { return slices.Clone(defaultPaintHueColumns) }

// PaintPaletteGrid returns a deep copy of the 2D truecolor palette matrix.
func PaintPaletteGrid() []PaintPaletteRow {
	out := make([]PaintPaletteRow, len(defaultPaintGridRows))
	for i, row := range defaultPaintGridRows {
		out[i] = PaintPaletteRow{
			Label:    row.Label,
			Swatches: slices.Clone(row.Swatches),
		}
	}
	return out
}

// PaintColorName returns a human-readable color name from either the 2D matrix
// or the quick swatch list, falling back to hex.
func PaintColorName(hex string) string {
	trimmed := strings.TrimSpace(hex)
	if trimmed == "" {
		return "none"
	}
	lower := strings.ToLower(trimmed)
	for _, row := range defaultPaintGridRows {
		for _, sw := range row.Swatches {
			if strings.ToLower(sw.Hex) == lower {
				return sw.Name
			}
		}
	}
	for _, sw := range defaultPaintPalette {
		if strings.ToLower(sw.Hex) == lower {
			return sw.Name
		}
	}
	return trimmed
}

// PaintPaletteLocate finds the (row, col) of hex inside the 2D palette matrix.
// Returns (3, 7) (Cyan Bright) when no exact swatch matches a non-empty hex.
func PaintPaletteLocate(hex string) (int, int) {
	lower := strings.ToLower(strings.TrimSpace(hex))
	for r, row := range defaultPaintGridRows {
		for c, sw := range row.Swatches {
			if strings.ToLower(sw.Hex) == lower {
				return r, c
			}
		}
	}
	if len(defaultPaintGridRows) > 3 && len(defaultPaintGridRows[3].Swatches) > 7 {
		return 3, 7
	}
	return 0, 0
}

// SwapColors exchanges foreground and background colors immediately.
func (s PaintState) SwapColors() PaintState {
	fg, bg := s.Fg(), s.Bg()
	s = s.SetFg(bg)
	s = s.SetBg(fg)
	if s.PaletteOpen {
		active := s.Fg()
		if s.PaletteTarget == "bg" {
			active = s.Bg()
		}
		s.PaletteRow, s.PaletteCol = PaintPaletteLocate(active)
	}
	return s
}

// OpenPalette opens the 2D palette drawer for target ("fg" or "bg") and saves
// the prior colors so Esc cancels cleanly.
func (s PaintState) OpenPalette(target string) PaintState {
	if strings.ToLower(strings.TrimSpace(target)) != "bg" {
		target = "fg"
	} else {
		target = "bg"
	}
	if !s.PaletteOpen {
		s.PalettePrevFg = s.Fg()
		s.PalettePrevBg = s.Bg()
	}
	s.PaletteOpen = true
	s.PaletteTarget = target
	active := s.Fg()
	if target == "bg" {
		active = s.Bg()
	}
	s.PaletteRow, s.PaletteCol = PaintPaletteLocate(active)
	return s
}

// TogglePaletteTarget switches the open 2D palette drawer between FG and BG
// without closing it, updating the cursor to the newly active slot's color.
func (s PaintState) TogglePaletteTarget() PaintState {
	if !s.PaletteOpen {
		return s.OpenPalette("fg")
	}
	if s.PaletteTarget == "bg" {
		s.PaletteTarget = "fg"
		s.PaletteRow, s.PaletteCol = PaintPaletteLocate(s.Fg())
	} else {
		s.PaletteTarget = "bg"
		s.PaletteRow, s.PaletteCol = PaintPaletteLocate(s.Bg())
	}
	return s
}

// HoveredPaletteSwatch returns the swatch currently focused in the 2D palette.
func (s PaintState) HoveredPaletteSwatch() PaintSwatch {
	if len(defaultPaintGridRows) == 0 {
		return PaintSwatch{Name: "None"}
	}
	row := max(0, min(s.PaletteRow, len(defaultPaintGridRows)-1))
	swatches := defaultPaintGridRows[row].Swatches
	if len(swatches) == 0 {
		return PaintSwatch{Name: "None"}
	}
	col := max(0, min(s.PaletteCol, len(swatches)-1))
	return swatches[col]
}

// MovePalette moves the 2D palette cursor by (dx, dy) and live-previews the
// hovered color on the active FG or BG slot.
func (s PaintState) MovePalette(dx, dy int) PaintState {
	if len(defaultPaintGridRows) == 0 {
		return s
	}
	row := wrapIndex(s.PaletteRow+dy, len(defaultPaintGridRows))
	rowLen := len(defaultPaintGridRows[row].Swatches)
	col := s.PaletteCol
	if rowLen <= 1 {
		col = 0
	} else if dx != 0 {
		col = wrapIndex(col+dx, rowLen)
	} else {
		col = max(0, min(col, rowLen-1))
	}
	s.PaletteRow = row
	s.PaletteCol = col
	sw := s.HoveredPaletteSwatch()
	if s.PaletteTarget == "bg" {
		s = s.SetBg(sw.Hex)
	} else {
		s = s.SetFg(sw.Hex)
	}
	return s
}

// CommitPalette keeps the live-previewed color and closes the 2D palette drawer.
func (s PaintState) CommitPalette() PaintState {
	if s.PaletteOpen {
		sw := s.HoveredPaletteSwatch()
		if s.PaletteTarget == "bg" {
			s = s.SetBg(sw.Hex)
		} else {
			s = s.SetFg(sw.Hex)
		}
	}
	s.PaletteOpen = false
	return s
}

// CancelPalette restores the pre-palette FG/BG colors and closes the drawer.
func (s PaintState) CancelPalette() PaintState {
	if s.PaletteOpen {
		s = s.SetFg(s.PalettePrevFg)
		s = s.SetBg(s.PalettePrevBg)
	}
	s.PaletteOpen = false
	return s
}
