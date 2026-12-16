package ui

import (
	"fmt"
	"maps"

	"ofam.dev/mtm-next/subsystems/values"
)

// noSettings answers every setting with its fallback.
type noSettings struct{}

func (noSettings) String(_, fallback string) string  { return fallback }
func (noSettings) Bool(_ string, fallback bool) bool { return fallback }
func (noSettings) Int(_ string, fallback int) int    { return fallback }
func (noSettings) SettingsRev() (int64, bool)        { return 0, true }

func settingsOrDefault(s values.SettingsReader) values.SettingsReader {
	if s == nil {
		return noSettings{}
	}
	return s
}

// recordPage is the page a view with a record and no page of its own opens.
const recordPage = "record"

// Loader opens Page aggregates from routes. Every page, built in or the
// user's, is a values.PageConfig its PageSource answers for the route's view;
// Open builds it through one pipeline (config_loader.go).
type Loader struct {
	reader      values.GraphReader
	settings    values.SettingsReader
	views       *ViewRegistry
	pages       values.PageSource
	textSources map[string]TextCompletionSource
	collections map[string]values.CollectionProjection
}

// NewLoader returns a Loader over reader and settings that opens the
// built-in pages (subsystems/ui/pages/*.json).
func NewLoader(reader values.GraphReader, settings values.SettingsReader, views *ViewRegistry) *Loader {
	return NewConfigLoader(reader, settings, views, EmbeddedPages())
}

// NewConfigLoader returns a Loader that opens the pages pages answers.
func NewConfigLoader(reader values.GraphReader, settings values.SettingsReader, views *ViewRegistry, pages values.PageSource) *Loader {
	if pages == nil {
		pages = EmbeddedPages()
	}
	return &Loader{reader: reader, settings: settingsOrDefault(settings), views: views, pages: pages}
}

// Open resolves route into a Page: the page named by the route's view, else
// (for a route with a record) the record page.
func (l *Loader) Open(route values.Route) (values.Page, error) {
	if l.reader == nil {
		return values.Page{}, fmt.Errorf("ui: no graph reader")
	}
	cfg, err := l.pageConfig(route)
	if err != nil {
		return values.Page{}, err
	}
	return l.OpenConfig(cfg, route)
}

// OpenConfig opens an in-memory definition through the normal route pipeline.
func (l *Loader) OpenConfig(cfg values.PageConfig, route values.Route) (values.Page, error) {
	return l.build(cfg, cfg.ApplyRouteDefaultsWith(route, l.settings), false)
}

// OpenRefresh resolves route for a background live refresh without running
// synchronous follower assembly (which Hydrate discards and SyncCollectionsAsync
// refreshes off-thread).
func (l *Loader) OpenRefresh(route values.Route) (values.Page, error) {
	if l.reader == nil {
		return values.Page{}, fmt.Errorf("ui: no graph reader")
	}
	cfg, err := l.pageConfig(route)
	if err != nil {
		return values.Page{}, err
	}
	return l.buildWithMode(cfg, cfg.ApplyRouteDefaultsWith(route, l.settings), false, true, nil)
}

// OpenShell builds route's Page shell immediately from PageConfig without
// running SQLite or disk I/O. Data-backed regions are marked loading.
func (l *Loader) OpenShell(route values.Route) (values.Page, error) {
	if l.reader == nil {
		return values.Page{}, fmt.Errorf("ui: no graph reader")
	}
	cfg, err := l.pageConfig(route)
	if err != nil {
		return values.Page{}, err
	}
	return l.build(cfg, cfg.ApplyRouteDefaultsWith(route, l.settings), true)
}

// DefaultRoute resolves the record against this loader's pages and settings.
func (l *Loader) DefaultRoute(record values.Record) (values.Route, error) {
	if source, ok := l.pages.(values.RecordRouteSource); ok {
		return source.DefaultRoute(record, l.settings)
	}
	return record.DefaultRoute(), nil
}

func (l *Loader) pageConfig(route values.Route) (values.PageConfig, error) {
	cfg, found, err := l.findPageConfig(route)
	if err != nil || found {
		return cfg, err
	}
	return values.PageConfig{}, fmt.Errorf("ui: no page for view %q", route.View)
}

func (l *Loader) findPageConfig(route values.Route) (values.PageConfig, bool, error) {
	cfg, found, err := l.pages.PageConfig(route.View)
	if err == nil && !found && route.Ref != nil {
		return l.pages.PageConfig(recordPage)
	}
	return cfg, found, err
}

// Mount puts base on a fresh Screen at Z=0 with the configured theme and size.
func (l *Loader) Mount(base values.Page) values.Screen {
	if base.Settings() == nil {
		base = base.WithSettings(l.settings)
	}
	size := values.Size{Width: l.settings.Int("screen.width", 120), Height: l.settings.Int("screen.height", 40)}
	return values.NewScreen(base, l.settings.String("theme", "default"), size)
}

func routeKind(route values.Route) string {
	if route.SetSpec != nil && route.SetSpec.Kind != "" {
		return route.SetSpec.Kind
	}
	if k, ok := route.Params["kind"].(string); ok {
		return k
	}
	return ""
}

// pagedQuerySpec names the route's set or the requested fixed kind.
// It supplies page 1 when the route gives no pagination.
func pagedQuerySpec(route values.Route, fixed string) values.QuerySpec {
	spec := values.QuerySpec{Kind: routeKind(route)}
	if route.SetSpec != nil {
		spec = *route.SetSpec
	}
	if fixed != "" {
		spec.Kind = fixed
	}
	if spec.Page == nil {
		spec.Page = &values.Pagination{}
	}
	return spec
}

func (a *PageAssembler) querySet(spec values.QuerySpec) (values.RecordSet, error) {
	set, err := a.reader.Query(spec)
	if err != nil {
		return values.RecordSet{}, fmt.Errorf("ui: query %s: %w", spec.Kind, err)
	}
	return set, nil
}

func (a *PageAssembler) pluralTitle(kind string) string {
	if s, ok := a.reader.Schema(kind); ok && s.Plural != "" {
		return s.Plural
	}
	if kind == "" {
		return "Records"
	}
	return kind
}

// nounColumns are the columns a nouns source draws.
var nounColumns = []string{"kind", "plural", "count"}

// nounRecord is the noun record naming kind, with the count of its records.
func (a *PageAssembler) nounRecord(kind string, count int) values.Record {
	schema, _ := a.reader.Schema("noun")
	schema.Kind, schema.SummaryField, schema.DefaultColumns = "noun", "kind", nounColumns
	fields := values.Map{}
	if rec, err := a.reader.Load(values.Ref{Kind: "noun", ID: kind}); err == nil {
		maps.Copy(fields, rec.Raw())
	}
	if target, ok := a.reader.Schema(kind); ok {
		setIfAbsent(fields, "title", target.Title)
		setIfAbsent(fields, "plural", target.Plural)
		setIfAbsent(fields, "icon", target.Icon)
		setIfAbsent(fields, "summaryField", target.SummaryField)
		if len(target.SummaryFields) > 0 {
			setIfAbsent(fields, "summaryFields", target.SummaryFields)
		}
		if len(target.DefaultColumns) > 0 {
			setIfAbsent(fields, "defaultColumns", target.DefaultColumns)
		}
		if target.Parent != "" {
			setIfAbsent(fields, "parent", values.Ref{Kind: "noun", ID: target.Parent})
		}
		if len(target.Refs) > 0 {
			setIfAbsent(fields, "refs", target.Refs)
		}
		if len(target.Paths) > 0 {
			setIfAbsent(fields, "paths", target.Paths)
		}
		if len(target.Fields) > 0 {
			setIfAbsent(fields, "fields", target.Fields)
		}
	}
	fields["kind"] = kind
	if s, _ := fields["plural"].(string); s == "" {
		fields["plural"] = a.pluralTitle(kind)
	}
	fields["count"] = count
	return values.NewRecord(values.Ref{Kind: "noun", ID: kind}, schema, fields, a.reader, nil)
}

func setIfAbsent(fields values.Map, key string, value any) {
	if value == nil {
		return
	}
	if s, ok := value.(string); ok && s == "" {
		return
	}
	if existing, ok := fields[key]; !ok || existing == nil || existing == "" {
		fields[key] = value
	}
}
