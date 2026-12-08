package values

import "maps"

// TableColumnGap is the table renderer's width between adjoining columns.
const TableColumnGap = 2

// TableFocusMode returns the table-local mode override, or "" for the default.
func (n Nav) TableFocusMode() string { return n.tableFocusMode }

func (n Nav) WithTableFocusMode(mode string) Nav {
	switch mode {
	case TableFocusCell, TableFocusRow, TableFocusColumn:
		n.tableFocusMode = mode
	default:
		n.tableFocusMode = ""
	}
	return n
}

// ColOffset is the first data column in the horizontal window.
func (n Nav) ColOffset() int { return n.colOffset }

func (n Nav) WithColOffset(offset int) Nav {
	n.colOffset = max(0, offset)
	return n
}

// RevealColumn adjusts the window just enough to show the focused column.
// Row mode keeps the manually panned offset within the scrollable range.
func (n Nav) RevealColumn(colWidths []int, viewportWidth int) Nav {
	if len(colWidths) == 0 {
		return n.WithColOffset(0)
	}
	last := len(colWidths) - 1
	n = n.MoveColumn(0, len(colWidths)).WithColOffset(min(n.colOffset, last))
	if viewportWidth <= 0 {
		return n
	}
	maxOffset, used := last, colWidths[last]
	for maxOffset > 0 && used+TableColumnGap+colWidths[maxOffset-1] <= viewportWidth {
		maxOffset--
		used += TableColumnGap + colWidths[maxOffset]
	}
	n.colOffset = min(n.colOffset, maxOffset)
	if n.tableFocusMode == TableFocusRow {
		return n
	}
	n.colOffset = min(n.colOffset, n.focusedColumn)
	used = colWidths[n.focusedColumn]
	for i := n.colOffset; i < n.focusedColumn; i++ {
		used += colWidths[i] + TableColumnGap
	}
	for n.colOffset < n.focusedColumn && used > viewportWidth {
		used -= colWidths[n.colOffset] + TableColumnGap
		n.colOffset++
	}
	return n
}

// TableViewport carries measured width and the natural data column widths.
type TableViewport struct {
	Width          int
	ProjectedWidth int
	LeadingWidth   int
	ColumnWidths   []int
}

// DataWidth leaves room for data when pinned chrome alone fills the viewport.
func (v TableViewport) DataWidth() int {
	if v.Width <= v.LeadingWidth {
		return v.Width
	}
	return v.Width - v.LeadingWidth
}

func (l Layout) WithTableViewports(viewports map[string]TableViewport) Layout {
	l.tableViewports = maps.Clone(viewports)
	return l
}
