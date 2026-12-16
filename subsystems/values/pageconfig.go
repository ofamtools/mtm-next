package values

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// PageConfig is one page definition as data: a JSON file under
// subsystems/ui/pages/ (built in) or <configDir>/pages/ (the user's). Every
// page, built in or added later, opens through the same loader from one of
// these; no page has Go code of its own.
type PageConfig struct {
	Variants          []RegionVariant  `json:"variants,omitempty"`
	ID                string           `json:"id"`
	Title             string           `json:"title,omitempty"`
	TitleFrom         string           `json:"titleFrom,omitempty"` // "" | "region" (the first region's title) | "record"
	Description       string           `json:"description,omitempty"`
	Origin            string           `json:"origin,omitempty"`
	LegacyKind        string           `json:"legacyKind,omitempty"`
	DefaultContainer  string           `json:"defaultContainer,omitempty"`
	Slots             []PageSlotConfig `json:"slots,omitempty"`
	Presentation      string           `json:"presentation,omitempty"` // "overlay" for pages entered with overlay context
	OverlayWidthPct   int              `json:"overlayWidthPct,omitempty"`
	OverlayHeightPct  int              `json:"overlayHeightPct,omitempty"`
	RouteDefaults     Map              `json:"routeDefaults,omitempty"`
	EntrySetting      string           `json:"entrySetting,omitempty"`  // boolean setting for page picker discovery
	OpenWith          string           `json:"openWith,omitempty"`      // verb that prepares and opens a standalone route
	InPlaceParams     []string         `json:"inPlaceParams,omitempty"` // route parameters edited in place; changing one is not a new visit or jump
	Focus             string           `json:"focus,omitempty"`         // region id; the first region when empty
	Layout            string           `json:"layout,omitempty"`
	LayoutSetting     string           `json:"layoutSetting,omitempty"`
	SplitRatioMax     int              `json:"splitRatioMax,omitempty"`
	SplitRatioSetting string           `json:"splitRatioSetting,omitempty"`
	Live              bool             `json:"live,omitempty"`
	Domain            string           `json:"domain,omitempty"` // app domain whose host page keeps this page in its inner tabs
	Regions           []RegionConfig   `json:"regions"`

	// RouteDefaultSettings fills a route parameter the caller left unset from
	// a setting (parameter -> setting key), ahead of RouteDefaults.
	RouteDefaultSettings map[string]string `json:"routeDefaultSettings,omitempty"`
}

// PageSlotConfig identifies a region that can be rebound when installing a template.
type PageSlotConfig struct {
	ID             string       `json:"id"`
	Region         string       `json:"region"`
	Label          string       `json:"label"`
	Description    string       `json:"description,omitempty"`
	Accepts        []string     `json:"accepts,omitempty"`
	DefaultViewKey string       `json:"defaultViewKey,omitempty"`
	DefaultSource  SourceConfig `json:"defaultSource,omitzero"`
}

// DecodePageConfig reads a registered page record through the page schema.
func DecodePageConfig(rec Record) (PageConfig, error) {
	raw, err := json.Marshal(rec.Raw())
	if err != nil {
		return PageConfig{}, err
	}
	var cfg PageConfig
	err = json.Unmarshal(raw, &cfg)
	return cfg, err
}

// ApplyRouteDefaults fills inputs the caller left unset.
func (p PageConfig) ApplyRouteDefaults(route Route) Route {
	if len(p.RouteDefaults) != 0 {
		params := maps.Clone(p.RouteDefaults)
		maps.Copy(params, route.Params)
		route.Params = params
	}
	return route
}

// ApplyRouteDefaultsWith fills unset inputs from RouteDefaultSettings read
// through settings, then from RouteDefaults.
func (p PageConfig) ApplyRouteDefaultsWith(route Route, settings SettingsReader) Route {
	if len(p.RouteDefaultSettings) > 0 && settings != nil {
		params := maps.Clone(route.Params)
		if params == nil {
			params = Map{}
		}
		for param, key := range p.RouteDefaultSettings {
			if _, set := params[param]; !set {
				if value := settings.String(key, ""); value != "" {
					params[param] = value
				}
			}
		}
		route.Params = params
	}
	return p.ApplyRouteDefaults(route)
}

// CanOpenStandalone reports whether the page can be entered without context
// from a caller. Its record remains inspectable in either case.
func (p PageConfig) CanOpenStandalone() bool {
	if p.Presentation == "overlay" && p.DefaultContainer == "" {
		return false
	}
	if p.OpenWith != "" {
		return true
	}
	route := p.ApplyRouteDefaults(Route{})
	for _, region := range p.Regions {
		source := region.Source.ForRoute(route)
		switch source.From {
		case SourceRecord:
			if region.Follows == "" && route.Ref == nil {
				return false
			}
		case SourceRelated:
			if region.Follows == "" && source.ScopeFrom == "" {
				return false
			}
		case SourceQuery:
			if region.Follows == "" && source.Kind == "" && Args(route.Params).String("kind", "") == "" {
				return false
			}
		case SourceItems:
			if len(source.Items) == 0 && source.Projection == "" {
				return false
			}
		}
	}
	return true
}

// RegionTabConfig declares a fixed tab and its route scope.
type RegionTabConfig struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Route    Route  `json:"route"`
	ScopeRef *bool  `json:"scopeRef,omitempty"`
}

// RegionConfig is one region of a PageConfig.
type RegionFit struct {
	RowsPerItem        int    `json:"rowsPerItem,omitempty"`
	Chrome             int    `json:"chrome,omitempty"`
	Max                int    `json:"max,omitempty"`
	CompactBelow       int    `json:"compactBelow,omitempty"`
	CompactRows        int    `json:"compactRows,omitempty"`
	CompactTemplateRef string `json:"compactTemplateRef,omitempty"`
}

type RegionConfig struct {
	Fit               *RegionFit        `json:"fit,omitempty"`
	CollapseWhen      string            `json:"collapseWhen,omitempty"`
	ViewRef           string            `json:"viewRef,omitempty"`
	TemplateRef       string            `json:"templateRef,omitempty"`
	ScopeRef          string            `json:"scopeRef,omitempty"`
	Variants          []RegionVariant   `json:"variants,omitempty"`
	ID                string            `json:"id,omitempty"` // the route's view when empty
	Title             string            `json:"title,omitempty"`
	TitleFrom         string            `json:"titleFrom,omitempty"`  // "" | "plural" | "record" | "param.<key>"
	TrailField        string            `json:"trailField,omitempty"` // field whose value replaces the page breadcrumb trail
	Kind              RegionKind        `json:"kind"`
	Focusable         *bool             `json:"focusable,omitempty"` // nil defaults to true; false skips region in focus traversal
	Outline           *OutlineConfig    `json:"outline,omitempty"`
	OutlineFrom       string            `json:"outlineFrom,omitempty"` // "" | "param.<key>" (a route param holding an outline)
	ViewKeys          []string          `json:"viewKeys,omitempty"`
	Scopes            []ScopeConfig     `json:"scopes,omitempty"`
	BaseMode          string            `json:"baseMode,omitempty"`  // a mode whose bindings this region inherits
	BaseModes         []string          `json:"baseModes,omitempty"` // further inherited modes, in order, after baseMode
	Mode              string            `json:"mode,omitempty"`
	ViewKey           string            `json:"viewKey,omitempty"`
	ViewParams        Map               `json:"viewParams,omitempty"`
	ViewParamSettings map[string]string `json:"viewParamSettings,omitempty"`
	ViewParamsFrom    map[string]string `json:"viewParamsFrom,omitempty"` // view param -> "param.<key>" read from the route
	ViewKeySetting    string            `json:"viewKeySetting,omitempty"` // a setting that overrides ViewKey
	ViewKeyFrom       string            `json:"viewKeyFrom,omitempty"`    // "" | "route" (the route's view) | "param.<key>"
	Follows           string            `json:"follows,omitempty"`        // a sibling region id
	FollowMode        string            `json:"followMode,omitempty"`
	FollowModeSetting string            `json:"followModeSetting,omitempty"`
	FollowFocus       string            `json:"followFocus,omitempty"` // "" (what the sibling focuses) | "row" (its selected row)
	Decorators        []string          `json:"decorators,omitempty"`
	Columns           []string          `json:"columns,omitempty"`
	ItemMode          string            `json:"itemMode,omitempty"` // the binding mode of the region's rows
	Tabs              []RegionTabConfig `json:"tabs,omitempty"`
	DefaultTab        string            `json:"defaultTab,omitempty"`
	DefaultTabSetting string            `json:"defaultTabSetting,omitempty"`
	InnerTabs         bool              `json:"innerTabs,omitempty"`
	QueryScope        string            `json:"queryScope,omitempty"`
	ScopeView         string            `json:"scopeView,omitempty"`
	ScopeViews        map[string]string `json:"scopeViews,omitempty"`
	ScopeViewSettings map[string]string `json:"scopeViewSettings,omitempty"`
	ModeFrom          string            `json:"modeFrom,omitempty"`
	ScopeKind         string            `json:"scopeKind,omitempty"`
	ScopeKinds        []string          `json:"scopeKinds,omitempty"`
	ScopeKindSetting  string            `json:"scopeKindSetting,omitempty"`
	TabTarget         string            `json:"tabTarget,omitempty"`
	TabReturn         string            `json:"tabReturn,omitempty"`
	FilterSubmit      string            `json:"onFilterSubmit,omitempty"` // a verb run after the filter is accepted
	Source            SourceConfig      `json:"source,omitzero"`
	SourceFrom        string            `json:"sourceFrom,omitempty"` // "param.<key>" (a route param naming the source adapter)

	// Stacked layouts ("nav-stack") size each stacked region by its share of
	// the column: heightPct, or the setting heightPctSetting names. A region
	// with neither shares what the others leave.
	HeightPct        int    `json:"heightPct,omitempty"`
	HeightPctSetting string `json:"heightPctSetting,omitempty"`
}

// ForRoute resolves a region's source adapter and outline before assembly.
func (r RegionConfig) ForRoute(route Route) (RegionConfig, error) {
	r, err := resolveVariants(r, r.Variants, func(variant RegionVariant) bool {
		value, ok := route.Params[variant.Param]
		return variant.Param != "" && ok && fmt.Sprint(value) == variant.Value
	})
	if err != nil {
		return r, err
	}
	if name, ok := strings.CutPrefix(r.SourceFrom, "param."); ok {
		r.Source.From = Args(route.Params).String(name, r.Source.From)
	}
	r, err = r.routeOutline(route)
	if err != nil || r.Outline == nil || r.Outline.RootRef == nil {
		return r, err
	}
	outline := *r.Outline
	if outline.RootRef == "ref" && route.Ref != nil {
		outline.RootRef = *route.Ref
	}
	root, ok := Args{"root": outline.RootRef}.Ref("root")
	if !ok {
		return r, fmt.Errorf("region %q: invalid outline rootRef %v", r.ID, outline.RootRef)
	}
	outline.RootRef = root
	if scope := r.Source.RouteScope[root.Kind]; scope.Where != "" {
		outline.ScopeField = scope.Where
	}
	r.Outline = &outline
	return r, nil
}

func (r RegionConfig) routeOutline(route Route) (RegionConfig, error) {
	param, ok := strings.CutPrefix(r.OutlineFrom, "param.")
	if !ok {
		return r, nil
	}
	value, present := route.Params[param]
	if !present || value == nil {
		return r, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return r, err
	}
	var outline OutlineConfig
	if err = json.Unmarshal(raw, &outline); err != nil {
		return r, fmt.Errorf("region %q: route param %q is not an outline: %w", r.ID, param, err)
	}
	r.Outline = &outline
	return r, nil
}

// Source names the collection a region draws.
const (
	SourceNone     = ""         // a follower: it draws what its sibling selects
	SourceRelated  = "related"  // records of Kind related to the route ref
	SourceQuery    = "query"    // a page of the route's (or Kind's) records
	SourceRecord   = "record"   // the route's record
	SourceNouns    = "nouns"    // one count row per noun kind
	SourceKinds    = "kinds"    // one group per noun kind, each a page of its records
	SourceItems    = "items"    // the records the route hands over in its "items" param
	SourceProperty = "property" // rows read from a list-valued record property
	SourcePages    = "pages"    // one row per registered page with a standalone entry
)

// SourceConfig is the collection a region draws: where its records come from
// and how they are grouped.
type SourceConfig struct {
	DedupeBy                 string                `json:"dedupeBy,omitempty"`
	DedupeSetting            string                `json:"dedupeSetting,omitempty"`
	IncludeOtherRelated      bool                  `json:"includeOtherRelated,omitempty"`
	OtherRelatedLimit        int                   `json:"otherRelatedLimit,omitempty"`
	OtherRelatedLimitSetting string                `json:"otherRelatedLimitSetting,omitempty"`
	Via                      []string              `json:"via,omitempty"`
	ViaWhere                 Map                   `json:"viaWhere,omitempty"` // filters targets reached through Via, keeping direct links
	Activity                 *ActivityConfig       `json:"activity,omitempty"`
	ActivityFrom             string                `json:"activityFrom,omitempty"`
	ActivityView             string                `json:"activityView,omitempty"`
	From                     string                `json:"from,omitempty"`
	Kind                     string                `json:"kind,omitempty"`     // a fixed kind; the route's kind when empty
	KindFrom                 string                `json:"kindFrom,omitempty"` // param.<key> identifies a projected collection's noun
	Kinds                    []string              `json:"kinds,omitempty"`    // nouns/kinds sources; the route's "kinds" param wins
	Seed                     *QuerySpec            `json:"seed,omitempty"`
	SeedSetting              string                `json:"seedSetting,omitempty"`
	ShowDeadSetting          string                `json:"showDeadSetting,omitempty"`
	FallbackAll              bool                  `json:"fallbackAll,omitempty"`
	Sections                 *SectionConfig        `json:"sections,omitempty"`
	GroupsFrom               string                `json:"groupsFrom,omitempty"`
	RelationCounts           []RelationCountConfig `json:"relationCounts,omitempty"`
	Groups                   []GroupConfig         `json:"groups,omitempty"`    // labelled groups over the source
	ScopeFrom                string                `json:"scopeFrom,omitempty"` // sibling region supplying the current scope
	PageSize                 int                   `json:"pageSize,omitempty"`
	ScopeKinds               []string              `json:"scopeKinds,omitempty"` // related groups: traverse these kinds from broader to narrower scope
	ScopeFields              []string              `json:"scopeFields,omitempty"`
	TreeParentFields         []string              `json:"treeParentFields,omitempty"` // expand related rows to their complete record trees
	Unpaged                  bool                  `json:"unpaged,omitempty"`
	Selection                string                `json:"selectionProperty,omitempty"`
	SortBy                   string                `json:"sortBy,omitempty"`
	Sort                     []SortRule            `json:"sort,omitempty"`
	Where                    Map                   `json:"where,omitempty"`
	CreateFields             Map                   `json:"createFields,omitempty"` // initial properties when creating in this collection
	Record                   string                `json:"record,omitempty"`       // fixed ref for property sources
	Metadata                 string                `json:"metadata,omitempty"`     // catalog supplying item labels and descriptions
	Property                 string                `json:"property,omitempty"`
	Fallback                 string                `json:"fallbackProperty,omitempty"`
	FilterField              string                `json:"filterField,omitempty"`      // property matched by the inline filter
	FilterItemsParam         string                `json:"filterItemsParam,omitempty"` // alternate record set for a segmented filter
	QueryFilter              bool                  `json:"queryFilter,omitempty"`      // filter the whole query, across pages
	GroupBy                  string                `json:"groupBy,omitempty"`          // static property name or expression to group collection rows by
	GroupByParam             string                `json:"groupByParam,omitempty"`     // query source: a route param naming a field to group by
	GroupCollapsed           bool                  `json:"groupCollapsed,omitempty"`   // collapse each group to one summary line by default
	Items                    []Map                 `json:"items,omitempty"`            // items source: rows used when the route supplies none
	Projection               string                `json:"projection,omitempty"`       // items source: a registered collection projection
	WithoutItems             *SourceConfig         `json:"withoutItems,omitempty"`     // alternative when no route or static items are supplied
	WithoutRef               *SourceConfig         `json:"withoutRef,omitempty"`       // alternative for a route with no record subject
	PresetDefaults           Map                   `json:"presetDefaults,omitempty"`
	PresetDefaultOffWhen     map[string]string     `json:"presetDefaultOffWhen,omitempty"`
	IncludeArchived          bool                  `json:"includeArchived,omitempty"`
	Panes                    *PanesNavConfig       `json:"panes,omitempty"`     // panes sources: the Live Panes rail as data
	PanesFrom                string                `json:"panesFrom,omitempty"` // "page/region" whose panes config this source shares
	// ScopeAncestor walks a related source's subject up its scopeFields to
	// the first record of this kind, which becomes the subject.
	ScopeAncestor string `json:"scopeAncestor,omitempty"`
	// RouteScope narrows a query source by the route record's kind: rows
	// whose property equals the route ref, or an outline focused on it.
	RouteScope map[string]RouteScopeRule `json:"routeScope,omitempty"`
	// ClosestScope draws the records related to the nearest record on the
	// subject's scope chain (the subject, then each record its first set
	// scopeFields property names) that has any.
	ClosestScope bool `json:"closestScope,omitempty"`
	// RootField replaces each row by its root: the last record reached by
	// following this property, deduplicated. RootSetting names a boolean
	// setting that turns the rollup off when false.
	RootField   string `json:"rootField,omitempty"`
	RootSetting string `json:"rootSetting,omitempty"`
}

// RouteScopeRule scopes a collection to a route record of one kind. Where
// keeps rows whose property refers to the route record. Focus zooms the
// outline on the route record ("ref") or on the record a property of the
// route record names.
type RouteScopeRule struct {
	Where string `json:"where,omitempty"`
	Focus string `json:"focus,omitempty"`
}

// Refine applies the configured property filters and sort to resolved rows.
func (s SourceConfig) Refine(set RecordSet) RecordSet {
	set = refineWhere(set, s.Where)
	if s.SortBy != "" {
		set = set.SortBy(s.SortBy, false)
	}
	return set
}

func refineWhere(set RecordSet, where Map) RecordSet {
	for _, field := range slices.Sorted(maps.Keys(where)) {
		set = set.Where(field, where[field])
	}
	return set
}

// ForRoute resolves explicitly declared alternatives for missing route context.
func (s SourceConfig) ForRoute(route Route) SourceConfig {
	if route.Ref == nil && s.WithoutRef != nil {
		return s.WithoutRef.ForRoute(route)
	}
	if route.Params["items"] == nil && len(s.Items) == 0 && s.Projection == "" && s.WithoutItems != nil {
		return s.WithoutItems.ForRoute(route)
	}
	return s
}

// ProjectedKind resolves the noun a source declares from a route parameter.
func (s SourceConfig) ProjectedKind(route Route) string {
	if name, ok := strings.CutPrefix(s.KindFrom, "param."); ok {
		return Args(route.Params).String(name, "")
	}
	return ""
}

// KindsForRoute returns the declared kinds with any route override applied.
func (s SourceConfig) KindsForRoute(route Route) []string {
	if kinds := Args(route.Params).Strings("kinds"); len(kinds) > 0 {
		return kinds
	}
	return slices.Clone(s.Kinds)
}

// GroupConfig describes a labelled collection drawn from a set, related
// records, an independent query or declared links.
type GroupConfig struct {
	EmptyGroupLabel string            `json:"emptyGroupLabel,omitempty"`
	Limit           int               `json:"limit,omitempty"`
	LimitSetting    string            `json:"limitSetting,omitempty"`
	WhereNot        Map               `json:"whereNot,omitempty"`
	Label           string            `json:"label"`
	Tone            string            `json:"tone,omitempty"`
	Recent          string            `json:"recent,omitempty"`
	ScopeProperty   string            `json:"scopeProperty,omitempty"`
	SubjectOnly     bool              `json:"subjectOnly,omitempty"`
	Related         []string          `json:"related,omitempty"`
	Query           *QuerySpec        `json:"query,omitempty"`
	Items           []GroupItemConfig `json:"items,omitempty"`
	Where           Map               `json:"where,omitempty"`
	GroupBy         string            `json:"groupBy,omitempty"`
	Dedupe          bool              `json:"dedupe,omitempty"`
	DedupeSetting   string            `json:"dedupeSetting,omitempty"`
}

// GroupItemConfig declares a route-bearing item in a collection.
type GroupItemConfig struct {
	SelectionKey      string            `json:"selectionKey,omitempty"`
	ID                string            `json:"id"`
	Kind              string            `json:"kind"`
	Title             string            `json:"title"`
	Route             Route             `json:"route"`
	RouteViews        map[string]string `json:"routeViews,omitempty"`
	RouteViewSettings map[string]string `json:"routeViewSettings,omitempty"`
	ScopeRef          bool              `json:"scopeRef,omitempty"`
	ScopeKinds        []string          `json:"scopeKinds,omitempty"`
	Tone              string            `json:"tone,omitempty"`
	GapBefore         bool              `json:"gapBefore,omitempty"`
	DepthControl      bool              `json:"depthControl,omitempty"`
	InitialFocus      bool              `json:"initialFocus,omitempty"`
	Action            *Command          `json:"action,omitempty"`
}

// PageSource answers page definitions by id (a route's view): false when it
// holds no page of that id, an error when the page's data does not parse.
type PageSource interface {
	PageConfig(id string) (PageConfig, bool, error)
}

// RegionVariant overlays declarative page or region values for a setting value.
type RegionVariant struct {
	Setting string `json:"setting,omitempty"`
	Param   string `json:"param,omitempty"`
	Value   string `json:"value"`
	Config  Map    `json:"config"`
}

// ResolveSettings overlays only the keys declared by matching variants.
func (r RegionConfig) ResolveSettings(settings SettingsReader) (RegionConfig, error) {
	return resolveSettingVariants(r, r.Variants, settings)
}

// ResolveSettings applies page variants with the same shallow overlay semantics
// as region variants. A regions array is an ordinary replaceable layout value.
func (p PageConfig) ResolveSettings(settings SettingsReader) (PageConfig, error) {
	return resolveSettingVariants(p, p.Variants, settings)
}

func resolveSettingVariants[T any](value T, variants []RegionVariant, settings SettingsReader) (T, error) {
	return resolveVariants(value, variants, func(variant RegionVariant) bool {
		return variant.Param == "" && settings.String(variant.Setting, "") == variant.Value
	})
}

func resolveVariants[T any](value T, variants []RegionVariant, matches func(RegionVariant) bool) (T, error) {
	for _, variant := range variants {
		if !matches(variant) {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return value, err
		}
		var fields Map
		if err = json.Unmarshal(raw, &fields); err != nil {
			return value, err
		}
		maps.Copy(fields, variant.Config)
		raw, err = json.Marshal(fields)
		if err != nil {
			return value, err
		}
		var next T
		if err = json.Unmarshal(raw, &next); err != nil {
			return value, err
		}
		value = next
	}
	return value, nil
}
