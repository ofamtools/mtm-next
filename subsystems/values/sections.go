package values

// SectionConfig declares whitespace sections with persistent leading controls
// and an optional cap. Depth applies to source order before query presentation.
type SectionConfig struct {
	DepthSetting string            `json:"depthSetting,omitempty"`
	Depth        int               `json:"depth,omitempty"`
	MaxDepth     int               `json:"maxDepth,omitempty"`
	Leading      []GroupItemConfig `json:"leading,omitempty"`
}

func (s SourceConfig) sectionNav(nav Nav, route Route) Nav {
	if s.Sections == nil {
		return nav
	}
	nav.leading = NewRecordSet((GroupConfig{Items: s.Sections.Leading}).routeItems(route), nil)
	nav.sectionLimit = s.Sections.MaxDepth
	nav.sectionDepth = max(0, min(s.Sections.Depth, nav.sectionLimit))
	nav.sections = true
	nav = nav.rebuild()
	for _, row := range nav.leading.Items() {
		if initial, _ := row.Field("initialFocus").AsBool(); initial {
			return nav.restoreSelection(row.Ref())
		}
	}
	return nav
}

func (r Region) adjustSectionDepth(args Args) Region {
	target := args.Int("value", r.nav.SectionDepth()+args.Int("by", 0))
	r.nav = r.nav.withSectionDepth(target)
	return r
}
