package ui

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
)

// pageFiles holds the built-in pages, one JSON file each. They are the base
// layer a config store overlays with the user's own pages.
//
//go:embed pages/*.json
var pageFiles embed.FS

// PageFiles returns the built-in page files, one <id>.json per page.
func PageFiles() fs.FS {
	sub, err := fs.Sub(pageFiles, "pages")
	if err != nil {
		panic("subsystems/ui: " + err.Error())
	}
	return sub
}

// embeddedPages answers the built-in pages straight from their files.
type embeddedPages struct{ files fs.FS }

// EmbeddedPages returns a PageSource over the built-in page files.
func EmbeddedPages() values.PageSource { return embeddedPages{files: PageFiles()} }

func (e embeddedPages) PageConfig(id string) (values.PageConfig, bool, error) {
	b, err := fs.ReadFile(e.files, id+".json")
	if errors.Is(err, fs.ErrNotExist) {
		return values.PageConfig{}, false, nil
	}
	if err != nil {
		return values.PageConfig{}, false, fmt.Errorf("ui: page %s: %w", id, err)
	}
	var cfg values.PageConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return values.PageConfig{}, false, fmt.Errorf("ui: page %s: %w", id, err)
	}
	return cfg, true, nil
}

// PageAssembler resolves the subject, regions and page metadata for one route.
type PageAssembler struct {
	loader       *Loader
	reader       values.GraphReader
	settings     values.SettingsReader
	config       values.PageConfig
	route        values.Route
	record       *values.Record
	warnings     []string
	compositions map[string]*composition
	tabAncestors []string
}

// source builds the Nav a region draws, given its resolved title.
type source func(*PageAssembler, values.RegionConfig, string) (values.Nav, error)

// sources are the collections a RegionConfig can name (values.Source*).
var sources = map[string]source{
	values.SourceNone:     func(*PageAssembler, values.RegionConfig, string) (values.Nav, error) { return values.Nav{}, nil },
	values.SourceQuery:    (*PageAssembler).querySource,
	values.SourceRelated:  (*PageAssembler).relatedSource,
	values.SourceRecord:   (*PageAssembler).recordSource,
	values.SourceNouns:    (*PageAssembler).nounsSource,
	values.SourceKinds:    (*PageAssembler).kindsSource,
	values.SourceItems:    (*PageAssembler).itemsSource,
	values.SourcePages:    (*PageAssembler).pagesSource,
	values.SourceProperty: (*PageAssembler).propertySource,

	values.SourcePanes:          (*PageAssembler).panesSource,
	values.SourcePaneCollection: (*PageAssembler).paneCollectionSource,
}

// build turns cfg into the Page route opens.
func (l *Loader) build(cfg values.PageConfig, route values.Route, shell bool) (values.Page, error) {
	return l.buildWithinTabs(cfg, route, shell, nil)
}

func (l *Loader) buildWithinTabs(cfg values.PageConfig, route values.Route, shell bool, ancestors []string) (values.Page, error) {
	return l.buildWithMode(cfg, route, shell, false, ancestors)
}

func (l *Loader) buildWithMode(cfg values.PageConfig, route values.Route, shell, skipFollowers bool, ancestors []string) (values.Page, error) {
	var err error
	cfg, err = cfg.ResolveSettings(l.settings)
	if err != nil {
		return values.Page{}, err
	}
	if slices.Contains(ancestors, route.View) {
		return values.Page{}, fmt.Errorf("ui: cyclic tab page %q", route.View)
	}
	a := PageAssembler{
		tabAncestors: append(slices.Clone(ancestors), route.View),
		config:       cfg, route: route,
		loader: l, reader: l.reader, settings: l.settings,
	}
	// Resolve once, before either path checks whether a route record is needed.
	a.config.Regions = slices.Clone(cfg.Regions)
	for i, region := range cfg.Regions {
		rc, err := region.ResolveSettings(a.settings)
		if err != nil {
			return values.Page{}, err
		}
		if rc, err = rc.ForRoute(route); err != nil {
			return values.Page{}, err
		}
		// A detail follower owns the followed record's property interaction state.
		// Reuse the same record source as explicit record followers.
		followMode := rc.FollowMode
		if rc.FollowModeSetting != "" {
			followMode = a.settings.String(rc.FollowModeSetting, followMode)
		}
		if rc.Kind == values.RegionDetail && rc.Follows != "" && followMode == "" && rc.Source.From == values.SourceNone {
			rc.Source.From = values.SourceRecord
		}
		if shell && rc.TemplateRef == "" && rc.Fit != nil {
			// Include compact-only definitions in the shell's deferred template loading.
			rc.TemplateRef = rc.Fit.CompactTemplateRef
		}
		if !shell {
			if err := a.composeRegion(&rc); err != nil {
				return values.Page{}, fmt.Errorf("region %q: %w", rc.ID, err)
			}
		}
		a.config.Regions[i] = rc
	}
	if shell {
		return a.AssembleShell()
	}
	if skipFollowers {
		return a.AssembleWithoutFollowers()
	}
	return a.Assemble()
}

// Assemble loads the subject and assembles the page's regions and metadata.
func (a *PageAssembler) Assemble() (values.Page, error) {
	page, err := a.AssembleWithoutFollowers()
	if err != nil {
		return values.Page{}, err
	}
	return page.SyncCollections()
}

// AssembleWithoutFollowers loads the subject and regions and seeds fixed tabs
// without running synchronous follower collection/preview assembly.
func (a *PageAssembler) AssembleWithoutFollowers() (values.Page, error) {
	if err := a.LoadSubjectRecord(); err != nil {
		return values.Page{}, err
	}
	regions, err := a.AssembleRegions()
	if err != nil {
		return values.Page{}, err
	}
	return values.NewPage(a.pageSpec(regions)).SeedInnerTabs()
}

// LoadSubjectRecord loads the route's record when any region draws it.
func (a *PageAssembler) LoadSubjectRecord() error {
	if a.config.TitleFrom == "record" && a.route.Ref != nil {
		return a.loadRouteRecord()
	}
	for _, rc := range a.config.Regions {
		if rc.Follows == "" && rc.Source.ForRoute(a.route).From == values.SourceRecord {
			return a.loadRouteRecord()
		}
	}
	return nil
}

func (a *PageAssembler) loadRouteRecord() error {
	if a.route.Ref == nil {
		return fmt.Errorf("ui: view %q needs a record", a.route.View)
	}
	rec, err := a.reader.Load(*a.route.Ref)
	if err != nil {
		return fmt.Errorf("ui: load %s: %w", a.route.Ref, err)
	}
	a.record = &rec
	return nil
}

// AssembleRegions builds the regions in the page's declared order.
func (a *PageAssembler) AssembleRegions() ([]values.Region, error) {
	regions := make([]values.Region, 0, len(a.config.Regions))
	for _, rc := range a.config.Regions {
		region, err := a.AssembleRegion(rc)
		if err != nil {
			return nil, err
		}
		regions = append(regions, region)
	}
	return regions, nil
}

func (a *PageAssembler) pageSpec(regions []values.Region) values.PageSpec {
	spec := values.PageSpec{
		Layout: a.resolveLayout(), SplitRatioSetting: a.config.SplitRatioSetting, SplitRatioMax: a.config.SplitRatioMax, Live: a.config.Live, InPlaceParams: a.config.InPlaceParams, Domain: a.config.Domain,
		OverlayWidthPct: a.config.OverlayWidthPct, OverlayHeightPct: a.config.OverlayHeightPct,
		ID: a.route.Key(), Title: a.ResolveTitle(regions), Route: a.route,
		Regions: regions, Warnings: a.warnings, FocusID: a.ResolveFocus(regions),
		Reader: a.reader, Settings: a.settings, Loader: a.loader,
	}
	if a.record != nil {
		spec.Record = *a.record
	}
	return spec
}

func (a *PageAssembler) resolveLayout() string {
	if a.config.LayoutSetting != "" {
		if v := strings.TrimSpace(a.settings.String(a.config.LayoutSetting, "")); v != "" {
			return v
		}
	}
	return a.config.Layout
}

// ResolveTitle resolves the configured title, route parameter, or region title.
func (a *PageAssembler) ResolveTitle(regions []values.Region) string {
	if param, ok := strings.CutPrefix(a.config.TitleFrom, "param."); ok {
		return values.Args(a.route.Params).String(param, a.config.Title)
	}
	if a.config.TitleFrom == "record" {
		if a.record != nil {
			return a.record.HumanTitle()
		}
		if a.config.Title != "" {
			return a.config.Title
		}
		if a.route.Ref != nil {
			return a.route.Ref.String()
		}
	}
	if a.config.TitleFrom == "region" && len(regions) > 0 {
		return regions[0].Title()
	}
	return a.config.Title
}

// ResolveFocus returns the configured focusable region or the first focusable region's ID.
func (a *PageAssembler) ResolveFocus(regions []values.Region) string {
	if a.config.Focus != "" {
		id := regionID(a.route, a.config.Focus)
		found := false
		for _, r := range regions {
			if r.ID() == id {
				if r.Focusable() {
					return id
				}
				found = true
				break
			}
		}
		if !found {
			return id
		}
	}
	for _, r := range regions {
		if r.Focusable() {
			return r.ID()
		}
	}
	if len(regions) > 0 {
		return regions[0].ID()
	}
	return ""
}

func regionID(route values.Route, id string) string { return route.Key() + "/" + id }

// AssembleRegion builds a region from its declared source and view.
func (a *PageAssembler) AssembleRegion(rc values.RegionConfig) (values.Region, error) {
	rc, err := a.configureRegionAdapter(rc)
	if err != nil {
		return values.Region{}, err
	}
	rc, spec, src, err := a.resolveRegionSpec(rc)
	if err != nil {
		return values.Region{}, err
	}
	return a.populateRegion(rc, spec, src)
}

// populateRegion mounts both ready shell regions and fully loaded regions.
func (a *PageAssembler) populateRegion(rc values.RegionConfig, spec values.RegionSpec, src source) (values.Region, error) {
	return a.populateRegionForLoad(rc, spec, src, false)
}

func (a *PageAssembler) populateRegionForLoad(rc values.RegionConfig, spec values.RegionSpec, src source, shell bool) (values.Region, error) {
	nav, err := src(a, rc, spec.Title)
	if err != nil {
		return values.Region{}, err
	}
	if rc.Outline != nil {
		nav = a.routeFocus(rc, nav.WithOutline(*rc.Outline))
		spec.Decorators = slices.Clone(spec.Decorators)
		for _, decorator := range rc.Outline.Decorators {
			if !slices.Contains(spec.Decorators, decorator) {
				spec.Decorators = append(spec.Decorators, decorator)
			}
		}
	}
	if nav.Title() != "" {
		spec.Title = nav.Title()
	}
	spec.Nav = nav
	if !shell || rc.Source.From == values.SourceNone {
		a.mountTextEditor(rc, &spec)
	}
	if !shell {
		if rc.Fit != nil && rc.Fit.CompactTemplateRef != "" {
			compact := values.RegionConfig{TemplateRef: rc.Fit.CompactTemplateRef, Source: rc.Source}
			assembly := PageAssembler{loader: a.loader, reader: a.reader, settings: a.settings}
			if err := assembly.composeRegion(&compact); err != nil {
				return values.Region{}, fmt.Errorf("region %q compactTemplateRef: %w", rc.ID, err)
			}
			spec.CompactParams = compact.ViewParams
		}
	}
	a.recordContent(rc, &spec)
	if spec.Kind == values.RegionMarkdown {
		if err := a.prepareMarkdownSource(&spec); err != nil {
			return values.Region{}, err
		}
	}
	region := values.NewRegion(spec)
	if !region.IsCollectionFollower() {
		kinds := append(slices.Clone(rc.Source.Kinds), rc.Source.Kind)
		kinds = append(kinds, values.Args(a.route.Params).String("kind", ""))
		defaults, _ := a.route.Params["presetDefaults"].(values.Map)
		region = region.WithCollectionPresets(a.reader, a.settings, kinds, defaults)
	}
	return a.withRegionTabs(region, rc, shell)
}

// resolveRegionSpec resolves rc's settings, references, layout metadata, and
// source function purely from in-memory config without performing data I/O.
func (a *PageAssembler) resolveRegionSpec(rc values.RegionConfig) (values.RegionConfig, values.RegionSpec, source, error) {
	rc.Source = rc.Source.ForRoute(a.route)
	if ref := rc.Source.ActivityFrom; ref != "" {
		page, id, _ := strings.Cut(ref, "/")
		cfg, found, err := a.loader.pages.PageConfig(page)
		if err != nil {
			return values.RegionConfig{}, values.RegionSpec{}, nil, err
		}
		if found {
			for _, origin := range cfg.Regions {
				if origin.ID == id {
					rc.Source.Activity = origin.Source.Activity
					break
				}
			}
		}
		if rc.Source.Activity == nil {
			return values.RegionConfig{}, values.RegionSpec{}, nil, fmt.Errorf("ui: no activity source at %q", ref)
		}
	}
	if ref := rc.Source.GroupsFrom; ref != "" {
		page, id, _ := strings.Cut(ref, "/")
		cfg, found, err := a.loader.pages.PageConfig(page)
		if err != nil {
			return values.RegionConfig{}, values.RegionSpec{}, nil, err
		}
		var groups []values.GroupConfig
		if found {
			for _, origin := range cfg.Regions {
				if origin.ID == id {
					groups = origin.Source.Groups
					break
				}
			}
		}
		if len(groups) == 0 {
			return values.RegionConfig{}, values.RegionSpec{}, nil, fmt.Errorf("ui: region %q: no groups at %q", rc.ID, ref)
		}
		rc.Source.Groups = slices.Concat(rc.Source.Groups, groups)
	}
	if err := a.shareDrawers(&rc); err != nil {
		return values.RegionConfig{}, values.RegionSpec{}, nil, err
	}
	src, ok := sources[rc.Source.From]
	if !ok {
		return values.RegionConfig{}, values.RegionSpec{}, nil, fmt.Errorf("ui: region %q: no source %q", rc.ID, rc.Source.From)
	}
	if rc.Source.Sections != nil {
		sections := *rc.Source.Sections
		if sections.DepthSetting != "" {
			sections.Depth = a.settings.Int(sections.DepthSetting, sections.Depth)
		}
		sections.Leading = resolveGroupItemSettings(sections.Leading, a.settings)
		rc.Source.Sections = &sections
	}
	if len(rc.Source.Groups) > 0 {
		groups := slices.Clone(rc.Source.Groups)
		for i := range groups {
			groups[i].Items = resolveGroupItemSettings(groups[i].Items, a.settings)
		}
		rc.Source.Groups = groups
	}
	if rc.Source.Seed != nil && rc.Source.SeedSetting != "" {
		seed := *rc.Source.Seed
		seed.Kind = a.settings.String(rc.Source.SeedSetting, seed.Kind)
		rc.Source.Seed = &seed
	}
	if rc.Source.ScopeFrom != "" {
		rc.Source.ScopeFrom = regionID(a.route, rc.Source.ScopeFrom)
	}
	id := rc.ID
	if id == "" {
		id = a.route.View
	}
	scopeKind := rc.ScopeKind
	if rc.ScopeKindSetting != "" {
		scopeKind = a.settings.String(rc.ScopeKindSetting, scopeKind)
	}
	scopeViews := applyViewSettings(rc.ScopeViews, rc.ScopeViewSettings, a.settings)
	spec := values.RegionSpec{
		ID: regionID(a.route, id), Title: a.regionTitle(rc), Kind: rc.Kind,
		Fit:          rc.Fit,
		NonFocusable: rc.Focusable != nil && !*rc.Focusable,
		ViewKey:      a.viewKey(rc), ViewParams: a.viewParams(rc), FollowMode: rc.FollowMode, Decorators: rc.Decorators, Columns: rc.Columns,
		Mode: rc.Mode, BaseMode: rc.BaseMode, BaseModes: rc.BaseModes, HeightPct: a.heightPct(rc), ViewKeys: rc.ViewKeys, Source: rc.Source,
		InnerTabs: rc.InnerTabs, ScopeKind: scopeKind, ScopeKinds: rc.ScopeKinds, ScopeView: rc.ScopeView, ScopeViews: scopeViews, QueryScope: rc.QueryScope,
		TrailField: rc.TrailField, ItemMode: rc.ItemMode, FilterSubmit: values.Command{Verb: rc.FilterSubmit},
		Scopes:                 rc.Scopes,
		DisableUniversalViews:  !a.settings.Bool("region.universalViews", true),
		DisableUniversalScopes: !a.settings.Bool("region.universalScopes", true),
	}
	if source := strings.TrimSpace(rc.CollapseWhen); source != "" {
		guard, err := expr.Parse(source)
		if err != nil {
			spec.CollapseWarning = fmt.Sprintf("region %q collapseWhen: %v", spec.ID, err)
		} else {
			spec.CollapseGuard = guard
		}
	}
	if rc.Source.Projection != "" {
		spec.Projection = a.loader.collections[rc.Source.Projection]
	}
	spec.ViewParams = maps.Clone(spec.ViewParams)
	if spec.ViewParams == nil {
		spec.ViewParams = values.Map{}
	}
	spec.ViewParams["showFocusViews"] = a.settings.Bool("show.focusViews", true)
	if objects, ok := a.settings.(interface{ Map(string) values.Map }); ok {
		spec.ViewParams["viewLabels"] = objects.Map("ui.viewLabels")
	}
	c := a.compositions[rc.ID]
	if c != nil {
		spec.TemplateNavigation = c.navigationFor
	}
	if c != nil || rc.ScopeRef != "" {
		spec.ContextScopes = func(in values.ViewInput) []values.Ref {
			var refs []values.Ref
			if c != nil {
				refs = c.contextScopes(in, rc.ViewRef)
			}
			if rc.ScopeRef != "" {
				refs = append(refs, values.Ref{Kind: "view.scope", ID: strings.TrimPrefix(rc.ScopeRef, "view.scope:")})
			}
			return refs
		}
	}
	if name, ok := strings.CutPrefix(rc.ModeFrom, "param."); ok {
		spec.Mode = values.Args(a.route.Params).String(name, spec.Mode)
	}
	if rc.FollowModeSetting != "" {
		spec.FollowMode = a.settings.String(rc.FollowModeSetting, spec.FollowMode)
	}
	if rc.Follows != "" && rc.Source.From == values.SourceNone && spec.ViewKey == "" && spec.FollowMode == "" {
		spec.FollowMode = "route"
	}
	if rc.Follows != "" {
		spec.Follows = regionID(a.route, rc.Follows)
	}
	if rc.TabTarget != "" {
		spec.TabTarget = regionID(a.route, rc.TabTarget)
	}
	if rc.TabReturn != "" {
		spec.TabReturn = regionID(a.route, rc.TabReturn)
	}
	return rc, spec, src, nil
}

// pagesSource reads the registered page collection without pagination.
func (a *PageAssembler) pagesSource(_ values.RegionConfig, title string) (values.Nav, error) {
	set, err := a.reader.Query(values.QuerySpec{Kind: "page"})
	if err != nil {
		return values.Nav{}, err
	}
	mode := a.settings.String("pages.pickerSort", "frecency")
	usage, latest, err := a.pagePickerUsage()
	if err != nil {
		return values.Nav{}, err
	}
	shortcuts := a.pageShortcuts()
	rows := make([]values.Record, 0, set.Len())
	for _, rec := range set.Items() {
		cfg, err := values.DecodePageConfig(rec)
		if err != nil || !cfg.CanOpenStandalone() || (cfg.EntrySetting != "" && !a.settings.Bool(cfg.EntrySetting, true)) {
			continue
		}
		raw := rec.Raw()
		raw["keys"] = pageShortcutKeys(cfg, shortcuts)
		raw["description"] = pageUsageSummary(rec.Field("description").DisplayText(), usage[rec.Ref().ID])
		rows = append(rows, values.NewRecord(rec.Ref(), rec.Schema(), raw, a.reader, nil))
	}
	orderPagePickerRows(rows, usage, latest, mode)
	return values.NewNav(title, values.NewRecordSet(rows, a.reader)), nil
}

type pageBindingIndex struct {
	byView map[string][]string
	byVerb map[string][]string
}

func (a *PageAssembler) pageShortcuts() pageBindingIndex {
	idx := pageBindingIndex{
		byView: map[string][]string{},
		byVerb: map[string][]string{},
	}
	set, err := a.reader.Query(values.QuerySpec{Kind: "binding"})
	if err != nil {
		return idx
	}
	for _, rec := range set.Items() {
		raw := rec.Raw()
		args := values.Args(raw)
		if !args.Bool("enabled", true) || args.Bool("unbind", false) || args.String("nounKind", "") != "app" || args.String("mode", "") != "" {
			continue
		}
		keys := args.Strings("keys")
		if len(keys) == 0 {
			continue
		}
		key := strings.Join(keys, " ")
		verb := args.String("verb", "")
		if verb == "" {
			continue
		}
		appendUniqueShortcut(idx.byVerb, verb, key)
		if verb == "route.open" || verb == "route.push" {
			if view := mapArg(raw, "args").String("view", ""); view != "" {
				appendUniqueShortcut(idx.byView, view, key)
			}
		}
	}
	return idx
}

func appendUniqueShortcut(target map[string][]string, bucket, key string) {
	if !slices.Contains(target[bucket], key) {
		target[bucket] = append(target[bucket], key)
	}
}

func mapArg(raw values.Map, key string) values.Args {
	switch m := raw[key].(type) {
	case values.Args:
		return m
	case map[string]any:
		return values.Args(m)
	}
	return nil
}

func pageShortcutKeys(cfg values.PageConfig, idx pageBindingIndex) string {
	var keys []string
	for _, k := range idx.byView[cfg.ID] {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if cfg.OpenWith != "" {
		for _, k := range idx.byVerb[cfg.OpenWith] {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	return strings.Join(keys, ", ")
}

// regionTitle is rc's own title, or the one its titleFrom names.
func (a *PageAssembler) regionTitle(rc values.RegionConfig) string {
	if param, ok := strings.CutPrefix(rc.TitleFrom, "param."); ok {
		return values.Args(a.route.Params).String(param, rc.Title)
	}
	switch rc.TitleFrom {
	case "plural":
		kind := rc.Source.Kind
		if kind == "" {
			kind = routeKind(a.route)
		}
		return a.pluralTitle(kind)
	case "record":
		if a.record != nil {
			return a.record.HumanTitle()
		}
		if rc.Title != "" {
			return rc.Title
		}
		if a.route.Ref != nil {
			return a.route.Ref.String()
		}
	}
	return rc.Title
}

// viewKey is the adapter key rc draws with: the route's view, a route
// param's value, a setting's value, or rc's own key.
func (a *PageAssembler) viewKey(rc values.RegionConfig) string {
	if rc.ViewKeyFrom == "route" {
		return a.route.View
	}
	if param, ok := strings.CutPrefix(rc.ViewKeyFrom, "param."); ok {
		if key := values.Args(a.route.Params).String(param, ""); key != "" {
			return key
		}
	}
	if rc.ViewKeySetting != "" {
		return a.settings.String(rc.ViewKeySetting, rc.ViewKey)
	}
	return rc.ViewKey
}

func (a *PageAssembler) viewParams(rc values.RegionConfig) values.Map {
	if len(rc.ViewParamSettings)+len(rc.ViewParamsFrom) == 0 {
		return rc.ViewParams
	}
	params := maps.Clone(rc.ViewParams)
	if params == nil {
		params = values.Map{}
	}
	for name, from := range rc.ViewParamsFrom {
		key, _ := strings.CutPrefix(from, "param.")
		if value, ok := a.route.Params[key]; ok {
			params[name] = value
		}
	}
	for name, key := range rc.ViewParamSettings {
		switch fallback := params[name].(type) {
		case bool:
			params[name] = a.settings.Bool(key, fallback)
		case float64:
			params[name] = a.settings.Int(key, int(fallback))
		case int:
			params[name] = a.settings.Int(key, fallback)
		default:
			params[name] = a.settings.String(key, values.Args(params).String(name, ""))
		}
	}
	return params
}

func applyViewSettings(base, settingKeys map[string]string, settings values.SettingsReader) map[string]string {
	if len(settingKeys) == 0 || settings == nil {
		return base
	}
	out := maps.Clone(base)
	if out == nil {
		out = make(map[string]string, len(settingKeys))
	}
	for kind, key := range settingKeys {
		out[kind] = settings.String(key, out[kind])
	}
	return out
}

func resolveGroupItemSettings(items []values.GroupItemConfig, settings values.SettingsReader) []values.GroupItemConfig {
	if len(items) == 0 || settings == nil {
		return items
	}
	var out []values.GroupItemConfig
	for i, item := range items {
		if len(item.RouteViewSettings) == 0 {
			continue
		}
		if out == nil {
			out = slices.Clone(items)
		}
		out[i].RouteViews = applyViewSettings(item.RouteViews, item.RouteViewSettings, settings)
	}
	if out == nil {
		return items
	}
	return out
}

// recordContent fills what a record region of a terminal or markdown kind
// draws from its record: the pane it mounts, or the Markdown it shows.
func (a *PageAssembler) recordContent(rc values.RegionConfig, spec *values.RegionSpec) {
	if a.record == nil || rc.Source.From != values.SourceRecord {
		return
	}
	switch spec.Kind {
	case values.RegionTerminal:
		if rc.Source.Kind != "" && a.record.Kind() != rc.Source.Kind {
			return
		}
		spec.PaneID = a.record.Ref().ID
	case values.RegionMarkdown:
		spec.Markdown = a.record.Field(a.settings.String("markdown.field", "body")).DisplayText()
	}
	a.loadRecordContent(spec)
}

// itemsSource draws route-supplied records or the items defined in the source.
func (a *PageAssembler) itemsSource(rc values.RegionConfig, title string) (values.Nav, error) {
	if rc.Source.Projection != "" {
		project := a.loader.collections[rc.Source.Projection]
		if project == nil {
			return values.Nav{}, fmt.Errorf("ui: unknown collection projection %q", rc.Source.Projection)
		}
		if rc.Follows != "" {
			return a.emptySource(rc, title)
		}
		items, err := project(a.route, values.Record{})
		if err != nil {
			return values.Nav{}, err
		}
		return a.itemsNav(items, rc.Source, title)
	}
	provided := rc.Source.Items
	switch items := a.route.Params["items"].(type) {
	case values.PrioritizedItems:
		return a.prioritizedItemsSource(items, rc.Source, title)
	case values.Map:
		if !hasPrioritizedItemsQuery(items) {
			break
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return values.Nav{}, err
		}
		var recipe values.PrioritizedItems
		if err := json.Unmarshal(raw, &recipe); err != nil {
			return values.Nav{}, err
		}
		return a.prioritizedItemsSource(recipe, rc.Source, title)
	case values.RecordSet:
		return a.itemsNav(items, rc.Source, title)
	case []values.Record:
		return a.itemsNav(values.NewRecordSet(items, nil), rc.Source, title)
	case []values.Map:
		provided = items
	}
	rows := make([]values.Record, 0, len(provided))
	for index, item := range provided {
		id := values.Args(item).String("id", fmt.Sprint(index+1))
		ref := values.Ref{Kind: rc.Source.Kind, ID: regionID(a.route, rc.ID+"/"+id)}
		rows = append(rows, values.NewRecord(ref, values.Schema{}, item, nil, nil))
	}
	return a.itemsNav(values.NewRecordSet(rows, nil), rc.Source, title)
}

func hasPrioritizedItemsQuery(items any) bool {
	if _, ok := items.(values.PrioritizedItems); ok {
		return true
	}
	obj, _ := items.(values.Map)
	_, ok := obj["query"]
	return ok
}

func (a *PageAssembler) prioritizedItemsSource(recipe values.PrioritizedItems, source values.SourceConfig, title string) (values.Nav, error) {
	if recipe.Query.Kind == "" || recipe.Field == "" {
		return values.Nav{}, fmt.Errorf("ui: prioritized items require a query kind and match field")
	}
	groups, err := recipe.Groups(a.reader, a.settings, source)
	if err != nil {
		return values.Nav{}, err
	}
	return values.NewGroupedNav(title, groups...), nil
}

func (a *PageAssembler) recordSource(rc values.RegionConfig, title string) (values.Nav, error) {
	if rc.Follows != "" {
		return a.emptySource(rc, title)
	}
	return values.NewNav(title, values.NewRecordSet([]values.Record{*a.record}, a.reader)), nil
}

// querySource draws page 1 of the route's set (or rc's fixed kind), as
// labelled groups when rc names them or the route names a field to group by.
func (a *PageAssembler) querySource(rc values.RegionConfig, title string) (values.Nav, error) {
	if rc.Follows != "" {
		return a.emptySource(rc, title)
	}
	spec := pagedQuerySpec(a.route, rc.Source.Kind)
	if spec.SortBy == "" && len(spec.Sort) == 0 {
		spec.SortBy, spec.Sort = rc.Source.SortBy, rc.Source.Sort
	}
	spec.IncludeArchived = spec.IncludeArchived || rc.Source.IncludeArchived
	if rc.Source.PageSize > 0 {
		spec.Page = values.NewPagination(spec.Page.PageNumber(), rc.Source.PageSize)
	}
	if rc.Source.Unpaged || rc.Outline != nil || len(rc.Source.Groups) > 0 ||
		(rc.Source.GroupByParam != "" && values.Args(a.route.Params).String(rc.Source.GroupByParam, "") != "") {
		spec.Page = nil
	}
	if len(rc.Source.Where) != 0 {
		where := maps.Clone(rc.Source.Where)
		maps.Copy(where, spec.Where)
		spec.Where = where
	}
	return rc.Source.NewQueryNav(title, spec, a.route, a.reader, func(spec values.QuerySpec) (values.RecordSet, error) {
		query := spec
		if rc.Source.DedupeEnabled(a.settings) {
			query.Page = nil
		}
		set, err := a.queryKinds(query, rc.Source)
		if err != nil {
			return values.RecordSet{}, err
		}
		set = rc.Source.RollUpRoots(a.routeWhere(rc.Source, set), a.reader, a.settings)
		if len(rc.Source.Groups) == 0 {
			set = rc.Source.CollapseDuplicates(set, a.settings)
			if spec.Page != nil && query.Page == nil {
				return set.Page(spec.Page.PageNumber(), spec.Page.MaxSize())
			}
		}
		return set, nil
	}, a.settings)
}

func (a *PageAssembler) itemsNav(set values.RecordSet, src values.SourceConfig, title string) (values.Nav, error) {
	var nav values.Nav
	if len(src.Groups) == 0 {
		nav = values.NewNav(title, src.CollapseDuplicates(set, a.settings))
	} else {
		groups, err := src.ConfiguredGroups(set, a.route, a.reader, a.settings)
		if err != nil {
			return values.Nav{}, err
		}
		nav = values.NewGroupedNav(title, groups...)
	}
	if src.QueryFilter {
		nav = nav.WithQueryFilter()
	}
	if src.FilterField != "" {
		nav = nav.WithFilter(values.FilterSpec{Field: src.FilterField})
	}
	order := src.Sort
	if len(order) == 0 && src.SortBy != "" {
		order = []values.SortRule{{Field: src.SortBy}}
	}
	nav = nav.WithQueryDefaults(nil, order, src.QueryGroupFields(a.route))
	if src.GroupCollapsed {
		nav = nav.WithDefaultGroupCollapsed(true)
	}
	return nav, nil
}

func (a *PageAssembler) emptySource(_ values.RegionConfig, title string) (values.Nav, error) {
	return values.NewNav(title, values.NewRecordSet(nil, a.reader)), nil
}

func (a *PageAssembler) relatedSource(rc values.RegionConfig, title string) (values.Nav, error) {
	if rc.Source.ScopeFrom != "" {
		return rc.Source.RelatedNavWithSettings(title, values.Record{}, a.route, a.reader, nil, a.settings)
	}
	if rc.Follows != "" {
		return a.emptySource(rc, title)
	}
	if a.route.Ref == nil {
		return values.Nav{}, fmt.Errorf("ui: related source requires a record")
	}
	record := values.NewRecord(*a.route.Ref, values.Schema{}, nil, nil, nil)
	if len(rc.Source.ScopeFields) != 0 {
		var err error
		record, err = a.reader.Load(*a.route.Ref)
		if err != nil {
			return values.Nav{}, err
		}
		record = rc.Source.ScopeSubject(record, a.reader)
	}
	return rc.Source.RelatedNavWithSettings(title, record, a.route, a.reader, nil, a.settings)
}

// nounsSource lists one row per kind with the count of its records (one
// COUNT(*) and a one-row page: no noun's records are loaded).
func (a *PageAssembler) nounsSource(rc values.RegionConfig, title string) (values.Nav, error) {
	kinds := rc.Source.KindsForRoute(a.route)
	nouns := make([]values.Record, 0, len(kinds))
	for _, kind := range kinds {
		set, err := a.reader.Query(values.QuerySpec{Kind: kind, Page: values.NewPagination(1, 1)})
		if err != nil {
			a.warnings = append(a.warnings, fmt.Sprintf("ui: count %s: %v", kind, err))
		}
		nouns = append(nouns, a.nounRecord(kind, set.TotalItems()))
	}
	return values.NewNav(title, values.NewRecordSet(nouns, a.reader)), nil
}

// kindsSource lists one group per kind, each page 1 of its records.
func (a *PageAssembler) kindsSource(rc values.RegionConfig, title string) (values.Nav, error) {
	kinds := rc.Source.KindsForRoute(a.route)
	groups := make([]values.Group, 0, len(kinds))
	for _, kind := range kinds {
		spec := values.QuerySpec{Kind: kind}
		if !rc.Source.Unpaged {
			spec.Page = &values.Pagination{}
		}
		set, err := a.reader.Query(spec)
		if err != nil {
			a.warnings = append(a.warnings, fmt.Sprintf("ui: query %s: %v", kind, err))
			set = values.NewRecordSet(nil, a.reader)
		}
		groups = append(groups, values.NewGroup(a.pluralTitle(kind), set))
	}
	return values.NewGroupedNav(title, groups...), nil
}

// panesConfig is rc's own panes config, or the one its panesFrom names.
func (a *PageAssembler) panesConfig(rc values.RegionConfig) (values.PanesNavConfig, error) {
	if rc.Source.Panes != nil {
		return *rc.Source.Panes, nil
	}
	page, id, _ := strings.Cut(rc.Source.PanesFrom, "/")
	cfg, found, err := a.loader.pages.PageConfig(page)
	if err != nil {
		return values.PanesNavConfig{}, err
	}
	if found {
		for _, origin := range cfg.Regions {
			if origin.ID == id && origin.Source.Panes != nil {
				return *origin.Source.Panes, nil
			}
		}
	}
	return values.PanesNavConfig{}, fmt.Errorf("ui: region %q: no panes config at %q", rc.ID, rc.Source.PanesFrom)
}

// panesSource draws live panes grouped by project above the app-wide entries.
func (a *PageAssembler) panesSource(rc values.RegionConfig, title string) (values.Nav, error) {
	cfg, err := a.panesConfig(rc)
	if err != nil {
		return values.Nav{}, err
	}
	return cfg.PanesNav(title, a.route, a.reader, a.settings)
}

// paneCollectionSource draws one app-wide collection in the panes rank order.
func (a *PageAssembler) paneCollectionSource(rc values.RegionConfig, title string) (values.Nav, error) {
	cfg, err := a.panesConfig(rc)
	if err != nil {
		return values.Nav{}, err
	}
	return cfg.CollectionNav(title, a.route, a.reader, a.settings)
}
