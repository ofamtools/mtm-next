package ui

import (
	"fmt"

	"ofam.dev/mtm-next/subsystems/values"
)

// buildShell turns cfg into an instant Page shell with zero SQLite or disk I/O.
func (l *Loader) buildShell(cfg values.PageConfig, route values.Route) (values.Page, error) {
	a := PageAssembler{
		config: cfg, route: route,
		loader: l, reader: l.reader, settings: l.settings,
	}
	return a.AssembleShell()
}

// AssembleShell builds the page layout and regions purely from in-memory config.
// Regions backed by in-memory items populate immediately; regions needing store
// or file I/O mount with loading placeholders and mark the page as loading.
func (a *PageAssembler) AssembleShell() (values.Page, error) {
	if err := a.validateShellSubject(); err != nil {
		return values.Page{}, err
	}
	resolved := make([]resolvedShellRegion, 0, len(a.config.Regions))
	pageLoads := a.config.TitleFrom == "record" && a.route.Ref != nil
	for _, rc := range a.config.Regions {
		rc, spec, src, err := a.resolveRegionSpec(rc)
		if err != nil {
			return values.Page{}, err
		}
		needsIO := shellRegionNeedsIO(rc, spec, a.route)
		if needsIO {
			pageLoads = true
		}
		resolved = append(resolved, resolvedShellRegion{rc: rc, spec: spec, src: src, needsIO: needsIO})
	}
	regions := make([]values.Region, 0, len(resolved))
	for _, item := range resolved {
		region, err := a.buildShellRegion(item, pageLoads)
		if err != nil {
			return values.Page{}, err
		}
		regions = append(regions, region)
	}
	spec := a.pageSpec(regions)
	spec.Loading = pageLoads
	page := values.NewPage(spec)
	if !pageLoads {
		return page.SyncCollections()
	}
	return page, nil
}

type resolvedShellRegion struct {
	rc      values.RegionConfig
	spec    values.RegionSpec
	src     source
	needsIO bool
}

func (a *PageAssembler) validateShellSubject() error {
	for _, rc := range a.config.Regions {
		src := rc.Source.ForRoute(a.route)
		if rc.Follows == "" && src.From == values.SourceRecord && a.route.Ref == nil {
			return fmt.Errorf("ui: view %q needs a record", a.route.View)
		}
		if rc.Follows == "" && src.From == values.SourceRelated && src.ScopeFrom == "" && a.route.Ref == nil {
			return fmt.Errorf("ui: related source requires a record")
		}
	}
	return nil
}

func shellRegionNeedsIO(rc values.RegionConfig, spec values.RegionSpec, route values.Route) bool {
	readsSource := rc.Source.From != values.SourceNone &&
		(rc.Source.From != values.SourceItems || hasPrioritizedItemsQuery(route.Params["items"]))
	return (rc.Follows == "" && readsSource) || (spec.InnerTabs && spec.ScopeKind != "")
}

func (a *PageAssembler) buildShellRegion(item resolvedShellRegion, pageLoads bool) (values.Region, error) {
	rc, spec := item.rc, item.spec
	if item.needsIO || (pageLoads && rc.Follows != "") {
		nav := values.NewNav(spec.Title, values.NewRecordSet(nil, a.reader))
		if rc.Outline != nil {
			nav = nav.WithOutline(*rc.Outline)
		}
		spec.Nav = nav
		spec.Loading = true
		spec.LoadingLabel = shellLoadingLabel(spec)
		return values.NewRegion(spec), nil
	}
	nav, err := item.src(a, rc, spec.Title)
	if err != nil {
		return values.Region{}, err
	}
	if rc.Outline != nil {
		nav = nav.WithOutline(*rc.Outline)
	}
	if nav.Title() != "" {
		spec.Title = nav.Title()
	}
	spec.Nav = nav
	if spec.Kind == values.RegionMarkdown && spec.Markdown == "" {
		spec.Markdown = values.Args(a.route.Params).String("markdown", "")
	}
	return values.NewRegion(spec), nil
}

func shellLoadingLabel(spec values.RegionSpec) string {
	title := spec.Title
	if title == "" {
		title = spec.ID
	}
	return fmt.Sprintf("Loading %s...", title)
}
