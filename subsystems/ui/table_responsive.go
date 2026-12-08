package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func tableFocusMode(in values.ViewInput, params values.Args) string {
	mode := params.String("table.focusMode", values.TableFocusCell)
	if in.Nav != nil && in.Nav.TableFocusMode() != "" {
		mode = in.Nav.TableFocusMode()
	}
	switch mode {
	case values.TableFocusRow, values.TableFocusColumn:
		return mode
	default:
		return values.TableFocusCell
	}
}

func tableModeBadges(mode string, left, right int) []ochazukeui.Badge {
	label := strings.ToUpper(mode)
	if mode == values.TableFocusColumn {
		label = "COL"
	}
	badges := []ochazukeui.Badge{{Text: label, Tone: "accent"}}
	if left > 0 {
		badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("◂ %d", left), Tone: "muted"})
	}
	if right > 0 {
		badges = append(badges, ochazukeui.Badge{Text: fmt.Sprintf("%d ▸", right), Tone: "muted"})
	}
	return badges
}

func tableStatus(id string, badges []ochazukeui.Badge) ochazukeui.ViewNode {
	runs := make([]ochazukeui.InlineRun, 0, len(badges)*2)
	for _, badge := range badges {
		if len(runs) > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: "  "})
		}
		runs = append(runs, ochazukeui.InlineRun{Text: badge.Text, Tone: badge.Tone})
	}
	return ochazukeui.ViewNode{
		ID: id + "/table-status", Kind: ochazukeui.KindText, Box: layout.Constraints{FixedH: 1},
		Props: map[string]any{"runs": runs},
	}
}

func tableNaturalWidths(headers []string, rows []ochazukeui.TableRowSpec, refs []string, leading int) []int {
	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = lipgloss.Width(header)
	}
	for i, row := range rows {
		if refs[i] == "" {
			continue
		}
		for column, cell := range row.Cells {
			text, _ := cell.(string)
			cellWidth := lipgloss.Width(text)
			if column == 0 || leading == 0 {
				cellWidth += 2 // a cursor glyph and its separator
			}
			widths[column] = max(widths[column], cellWidth)
		}
	}
	for i, width := range widths {
		if i < leading {
			widths[i] = min(12, max(3, width))
		} else {
			widths[i] = min(42, max(8, width))
		}
	}
	return widths
}

// fittedTableWidths matches the native table's flexible widths when explicit
// specs are needed to apply a tone to a single header.
func fittedTableWidths(headers []string, rows []ochazukeui.TableRowSpec, width int) []int {
	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = max(1, lipgloss.Width(header))
	}
	for _, row := range rows {
		for i, cell := range row.Cells {
			text, _ := cell.(string)
			cellWidth := lipgloss.Width(text)
			if i < len(row.CellIcons) && row.CellIcons[i] != "" {
				cellWidth += lipgloss.Width(row.CellIcons[i])
				if text != "" {
					cellWidth++
				}
			}
			widths[i] = min(width, max(widths[i], cellWidth))
		}
	}
	total := values.TableColumnGap * (len(widths) - 1)
	for _, columnWidth := range widths {
		total += columnWidth
	}
	for total > width {
		largest := slices.Index(widths, slices.Max(widths))
		if widths[largest] <= 4 {
			break
		}
		widths[largest]--
		total--
	}
	return widths
}

func scrollTableColumns(nav values.Nav, mode string, headers []string, rows []ochazukeui.TableRowSpec, refs []string,
	leading, width, focus int, props, facts map[string]any,
) ([]ochazukeui.TableRowSpec, int) {
	widths := tableNaturalWidths(headers, rows, refs, leading)
	geometry := values.TableViewport{Width: width, ProjectedWidth: width, ColumnWidths: widths[leading:]}
	for _, columnWidth := range widths[:leading] {
		geometry.LeadingWidth += columnWidth + values.TableColumnGap
	}
	nav = nav.WithTableFocusMode(mode).RevealColumn(geometry.ColumnWidths, geometry.DataWidth())
	start, keepLeading := nav.ColOffset(), leading
	if width > 0 && geometry.LeadingWidth >= width && len(geometry.ColumnWidths) > 0 {
		keepLeading = 0
	}
	var right int
	if width > 0 {
		remaining := geometry.DataWidth()
		for i, columnWidth := range geometry.ColumnWidths[start:] {
			if remaining <= 0 || (i > 0 && remaining < columnWidth) {
				right = len(geometry.ColumnWidths) - start - i
				break
			}
			remaining -= columnWidth + values.TableColumnGap
		}
	}
	columns := tableColumnSpecs(headers, widths, leading, keepLeading, start, focus, mode)
	if start != 0 || keepLeading != leading {
		for i := range rows {
			rowStart := leading + start
			if refs[i] == "" {
				rowStart = leading // section labels remain at the head of the window
			}
			rows[i].Cells = tableWindow(rows[i].Cells, keepLeading, rowStart)
			rows[i].CellTones = tableWindow(rows[i].CellTones, keepLeading, rowStart)
		}
	}
	facts["columnCount"] = len(columns)
	facts["colOffset"] = start
	facts["tableViewport"] = geometry
	props["columns"] = columns
	props["tableBadges"] = tableModeBadges(mode, start, right)
	if focus >= 0 {
		focus += keepLeading - start
	}
	return rows, focus
}

func tableColumnSpecs(headers []string, widths []int, leading, keepLeading, start, focus int, mode string) []map[string]any {
	specs := make([]map[string]any, len(headers))
	for i, header := range headers {
		specs[i] = map[string]any{"title": header, "width": widths[i]}
		if i == leading+focus && focus >= 0 && mode == values.TableFocusColumn {
			specs[i]["headerTone"] = "accent"
		}
	}
	return tableWindow(specs, keepLeading, leading+start)
}

func tableWindow[T any](cells []T, leading, start int) []T {
	if leading == start {
		return cells
	}
	return slices.Concat(cells[:min(leading, len(cells))], cells[min(start, len(cells)):])
}

const (
	narrowTableMinColWidth   = 10
	narrowTableColBudget     = 12
	narrowTableMinCols       = 2
	narrowTableTriggerCols   = 3
	narrowEditCompactWidth   = 38
	narrowEditUltraThinWidth = 27
)

// fitNarrowTableColumns trims wide multi-column tables when rendered in narrow
// panes (e.g. 80x23 splits) so columns stay readable instead of crushing to 3-5
// chars. Active sort/filter/group columns and the focused column are always
// preserved, and callers can opt out via adaptive=false (layout.adaptiveNarrow).
// It also returns the resolved focused column index within the returned slice.
func fitNarrowTableColumns(cols []string, in values.ViewInput, width int, adaptive, columnQuery bool) ([]string, int) {
	focusIdx := 0
	focusedName := ""
	if in.Nav != nil && len(cols) > 0 && columnQuery {
		focusIdx = in.Nav.MoveColumn(0, len(cols)).FocusedColumn()
		focusedName = cols[focusIdx]
	}
	if !adaptive || width <= 0 || len(cols) <= narrowTableTriggerCols || width >= len(cols)*narrowTableMinColWidth {
		return cols, focusIdx
	}
	maxCols := min(len(cols), max(narrowTableMinCols, width/narrowTableColBudget))
	if maxCols >= len(cols) {
		return cols, focusIdx
	}
	keep := make([]bool, len(cols))
	keep[0] = true
	kept := 1

	mark := func(name string) {
		if idx := slices.Index(cols, name); idx >= 0 && !keep[idx] {
			keep[idx] = true
			kept++
		}
	}

	if in.Nav != nil {
		for _, rule := range in.Nav.SortRules() {
			mark(rule.Field)
		}
		filter := in.Nav.Filter()
		for _, col := range cols {
			if filter.ReferencesField(col) || (filter.Field == col && filter.Query != "") {
				mark(col)
			}
		}
		for _, field := range in.Nav.GroupFields() {
			mark(field)
		}
		if focusedName != "" {
			mark(focusedName)
		}
	}

	for i := 1; i < len(cols) && kept < maxCols; i++ {
		if !keep[i] {
			keep[i] = true
			kept++
		}
	}

	out := make([]string, 0, kept)
	for i, col := range cols {
		if keep[i] {
			out = append(out, col)
		}
	}
	if focusedName != "" {
		if idx := slices.Index(out, focusedName); idx >= 0 {
			focusIdx = idx
		} else {
			focusIdx = 0
		}
	}
	return out, focusIdx
}

// editSubmitLabel returns a width-aware footer hint for Record Edit forms so
// narrow panes never clip the label mid-word.
func editSubmitLabel(width int) string {
	switch {
	case width > 0 && width < narrowEditUltraThinWidth:
		return "Enter edit · saves"
	case width > 0 && width < narrowEditCompactWidth:
		return "Enter edit · auto-saves"
	default:
		return "Enter edit field · auto-saves"
	}
}

// cleanNounPlural normalizes a schema plural string: un-pluralized lowercase
// kind fallbacks ("project") and dotted plurals ("Trait.Overlays") become clean
// human labels ("Projects", "Trait Overlays").
func cleanNounPlural(kind, plural string) string {
	plural = strings.TrimSpace(plural)
	if plural == "" || plural == kind {
		return defaultNounPlural(kind)
	}
	if strings.Contains(plural, ".") {
		parts := strings.Split(plural, ".")
		words := make([]string, 0, len(parts))
		for _, part := range parts {
			if w := titleWord(part); w != "" {
				words = append(words, w)
			}
		}
		if len(words) > 0 {
			return strings.Join(words, " ")
		}
	}
	return plural
}

// defaultNounPlural turns a raw noun kind ("project", "trait.overlay",
// "trait.split") into a title-cased English plural ("Projects",
// "Trait Overlays", "Trait Splits").
func defaultNounPlural(kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return "Records"
	}
	rawParts := strings.FieldsFunc(kind, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || unicode.IsSpace(r)
	})
	if len(rawParts) == 0 {
		return "Records"
	}
	words := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if w := titleWord(p); w != "" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return "Records"
	}
	last := len(words) - 1
	words[last] = pluralizeWord(words[last])
	return strings.Join(words, " ")
}

func titleWord(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func pluralizeWord(w string) string {
	lower := strings.ToLower(w)
	switch {
	case len(lower) > 1 && strings.HasSuffix(lower, "y") && !isEnglishVowel(lower[len(lower)-2]):
		return w[:len(w)-1] + "ies"
	case strings.HasSuffix(lower, "s"), strings.HasSuffix(lower, "x"), strings.HasSuffix(lower, "z"),
		strings.HasSuffix(lower, "ch"), strings.HasSuffix(lower, "sh"):
		return w + "es"
	default:
		return w + "s"
	}
}

func isEnglishVowel(b byte) bool {
	return b == 'a' || b == 'e' || b == 'i' || b == 'o' || b == 'u'
}
