package ui

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
)

// UI is the ui subsystem's entry point: Open, Mount, Project.
type UI struct {
	runtime   *Runtime
	loader    *Loader
	projector *Projector
}

// New wires the view and decorator registries, page loader and projector.
func New(reader values.GraphReader, settings values.SettingsReader) *UI {
	views := NewViewRegistry(NewDecoratorRegistry())
	return newUI(reader, settings, NewLoader(reader, settings, views), views)
}

// NewConfigured is New opening the pages pages answers.
func NewConfigured(reader values.GraphReader, settings values.SettingsReader, pages values.PageSource) *UI {
	views := NewViewRegistry(NewDecoratorRegistry())
	return newUI(reader, settings, NewConfigLoader(reader, settings, views, pages), views)
}

func newUI(reader values.GraphReader, settings values.SettingsReader, loader *Loader, views *ViewRegistry) *UI {
	runtime := NewRuntime(reader)
	projector := NewProjector(views, settings)
	projector.runtime = runtime
	return &UI{runtime: runtime, loader: loader, projector: projector}
}

// Open loads route into a Page aggregate.
func (u *UI) Open(route values.Route) (values.Page, error) { return u.loader.Open(route) }

// OpenRefresh loads route for a background refresh without synchronously
// opening follower regions or preview tabs that Hydrate preserves and
// SyncCollectionsAsync refreshes independently.
func (u *UI) OpenRefresh(route values.Route) (values.Page, error) {
	return u.loader.OpenRefresh(route)
}

// PageConfig finds the same registered definition Open uses for the route.
func (u *UI) PageConfig(route values.Route) (values.PageConfig, bool, error) {
	return u.loader.findPageConfig(route)
}

// OpenShell constructs route's Page layout and regions immediately from config
// with zero SQLite or disk I/O; data-backed regions carry loading placeholders.
func (u *UI) OpenShell(route values.Route) (values.Page, error) { return u.loader.OpenShell(route) }

// Mount puts base on a live Screen at Z=0.
func (u *UI) Mount(base values.Page) values.Screen {
	screen := u.loader.Mount(base)
	u.runtime.Sync(screen)
	return screen
}

// Project compiles screen into a ViewTree for rendering.
func (u *UI) Project(screen values.Screen) viewtree.ViewTree {
	return u.projector.Project(screen)
}

// Runtime returns the live mounted-value peer.
func (u *UI) Runtime() *Runtime { return u.runtime }

// Preview opens draft data with exactly the same registered views and settings as Open.
func (u *UI) Preview(reader values.GraphReader, cfg values.PageConfig, route values.Route) (values.Page, error) {
	loader := *u.loader
	loader.reader = reader
	return loader.OpenConfig(cfg, route)
}

// RegisterTextCompletionSource supplies a named provider for input templates.
func (u *UI) RegisterTextCompletionSource(name string, source TextCompletionSource) {
	if u.loader.textSources == nil {
		u.loader.textSources = make(map[string]TextCompletionSource)
	}
	u.loader.textSources[name] = source
}

// RegisterCollectionProjection supplies a named items source for configured regions.
func (u *UI) RegisterCollectionProjection(name string, project values.CollectionProjection) {
	if u.loader.collections == nil {
		u.loader.collections = make(map[string]values.CollectionProjection)
	}
	u.loader.collections[name] = project
}

// CollectionProjection returns a registered named collection projection.
func (u *UI) CollectionProjection(name string) (values.CollectionProjection, bool) {
	if u == nil || u.loader == nil || u.loader.collections == nil {
		return nil, false
	}
	fn, ok := u.loader.collections[name]
	return fn, ok
}

// InvalidateProjection drops derived views after a change to external content.
func (u *UI) InvalidateProjection() { u.projector.invalidate() }
