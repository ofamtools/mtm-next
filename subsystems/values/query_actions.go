package values

import (
	"fmt"
	"slices"
)

func (r Region) Query() (QueryDraft, bool) {
	if r.query == nil {
		return QueryDraft{}, false
	}
	return *r.query, true
}

const (
	queryWideOverlayPct    = 70
	queryMediumOverlayPct  = 80
	queryMediumOverlayMaxW = 140
	queryNarrowOverlayPct  = 92
	queryNarrowOverlayMaxW = 90
)

// QueryBadgeColumns returns the effective badge column count for a configured
// maximum and available content width.
func QueryBadgeColumns(configured, width int) int {
	configured = max(1, configured)
	if width > 0 {
		return min(configured, max(1, width/24))
	}
	return min(configured, 2)
}

func overlayContentWidth(screenW, z int) int {
	if screenW <= 0 || z <= 0 {
		return screenW
	}
	widthPct := queryWideOverlayPct
	switch {
	case screenW <= queryNarrowOverlayMaxW:
		widthPct = queryNarrowOverlayPct
	case screenW <= queryMediumOverlayMaxW:
		widthPct = queryMediumOverlayPct
	}
	availW := max(min(screenW, 24), screenW*widthPct/100)
	return max(1, availW-4)
}

func queryRegionWidth(screen Screen, regionID string) int {
	z := screen.Top().Z()
	layout := screen.Layout()
	layoutMatches := true
	if rootRect, ok := layout.RectOf("screen"); ok && screen.Size().Width > 0 && rootRect.W != screen.Size().Width {
		layoutMatches = false
	}
	if layoutMatches {
		if rect, ok := layout.InnerRectOf(RegionViewID(z, regionID)); ok && rect.W > 0 {
			return rect.W
		}
		if rect, ok := layout.InnerRectOf(regionID); ok && rect.W > 0 {
			return rect.W
		}
	}
	return overlayContentWidth(screen.Size().Width, z)
}

func (r Region) openCollectionQuery(rs RunState, args Args) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("collection query requires a page loader"))
	}
	draft, err := r.nav.QueryDraft(QueryMode(args.String("mode", "")), r.QueryColumns())
	if err != nil {
		return rs.Fail(err)
	}
	page, err := loader.Open(Route{View: args.String("page", "")})
	if err != nil {
		return rs.Fail(err)
	}
	width := overlayContentWidth(rs.Screen().Size().Width, rs.Screen().Top().Z()+1)
	page = page.UpdateRegion(page.FocusID(), func(editor Region) Region {
		configured := max(1, Args(editor.viewParams).Int("badgeColumns", 4))
		draft.badgeCols = QueryBadgeColumns(configured, width)
		editor.query = &draft
		editor.queryTarget = r.ID()
		return editor
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

func (r Region) QueryColumns() []string {
	if columns := Args(r.viewParams).Strings("columns"); len(columns) > 0 {
		return columns
	}
	if len(r.columns) > 0 {
		return r.Columns()
	}
	if r.ViewKey() == "table" {
		return r.nav.TableColumns()
	}
	if record, ok := r.nav.Items().First(); ok && len(record.Schema().DefaultColumns) > 0 {
		return slices.Clone(record.Schema().DefaultColumns)
	}
	source, err := r.nav.querySourceCapped()
	if err != nil {
		source = r.nav.Items()
	}
	return collectionFieldNames(source)
}

// TableColumns returns the collection's default data columns, without chrome.
func (n Nav) TableColumns() []string {
	source := n.items
	if n.querySource != nil {
		source = *n.querySource
	}
	if record, ok := source.First(); ok && len(record.Schema().DefaultColumns) > 0 {
		return slices.Clone(record.Schema().DefaultColumns)
	}
	return collectionFieldNames(source)
}

func collectionFieldNames(source RecordSet) []string {
	fields := source.AllFields()
	columns := make([]string, len(fields))
	for i, field := range fields {
		columns[i] = field.Name
	}
	return columns
}

func (n Nav) VisibleColumns(columns []string) []string {
	return slices.DeleteFunc(slices.Clone(columns), func(column string) bool {
		return slices.Contains(n.hiddenColumns, column)
	})
}

func (r Region) queryCapabilities() []Capability {
	id := r.id
	return []Capability{
		{
			Name: "query.edit", Hint: "edit query", Owner: r.Ref(),
			Apply: func(rs RunState, args Args) RunState {
				width := queryRegionWidth(rs.Screen(), id)
				return rs.WithScreen(rs.Screen().UpdateRegion(id, func(cur Region) Region {
					return cur.editCollectionQueryAtWidth(args, width)
				}))
			},
		},
		{Name: "query.apply", Hint: "apply query", Owner: r.Ref(), Apply: r.applyCollectionQuery},
	}
}

func (r Region) editCollectionQueryAtWidth(args Args, width int) Region {
	draft := *r.query
	configured := max(1, Args(r.viewParams).Int("badgeColumns", 4))
	draft.badgeCols = QueryBadgeColumns(configured, width)
	delta := args.Int("by", 1)
	switch args.String("action", "") {
	case "type":
		draft = draft.editText(args.String("text", ""), false)
	case "backspace":
		draft = draft.editText("", true)
	case "focus":
		draft = draft.moveZone(delta)
	case "move":
		draft = draft.move(delta, args.String("axis", ""))
	case "toggle":
		draft = draft.toggle()
	case "commit":
		draft = draft.commitMode()
	case "reset":
		draft = draft.resetMode()
	case "resetAll":
		draft = draft.resetAll()
	default:
		draft = draft.configure(args.String("action", ""), "")
	}
	r.query = &draft
	return r
}

func (r Region) applyCollectionQuery(rs RunState, _ Args) RunState {
	return rs.WithScreen(rs.Screen().Pop().applyCollectionQuery(r.queryTarget, *r.query))
}

func (d QueryDraft) modeSuffix() string {
	switch {
	case d.zone == QueryInput:
		return "-input"
	case d.EditingPattern():
		return "-pattern"
	case d.zone == QueryBadges:
		return "-badges"
	default:
		return "-config"
	}
}
