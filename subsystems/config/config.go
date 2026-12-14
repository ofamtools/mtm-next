package config

import "ofam.dev/mtm-next/subsystems/values"

// Config is the config subsystem's entry point: every config record (noun,
// page, verb, binding, route, theme, setting) read, edited and written back
// to its JSON file through the one record pipeline.
type Config struct {
	engine        *engine
	presentations *presentationStore
}

// New returns the config of dir ("" keeps every change in memory).
func New(dir string) (*Config, error) {
	return newConfig(dir)
}

// Dir returns the config directory ("" when changes stay in memory).
func (c *Config) Dir() string { return c.engine.Dir() }

// Kinds lists the config kinds.
func (c *Config) Kinds() []string { return c.engine.Kinds() }

// Owns reports whether kind is stored as config.
func (c *Config) Owns(kind string) bool { return c.engine.Owns(kind) }

// Load returns the config record ref names.
func (c *Config) Load(ref values.Ref) (values.Record, error) { return c.engine.Load(ref) }

// Query reads config records of spec.Kind.
func (c *Config) Query(spec values.QuerySpec) (values.RecordSet, error) {
	return c.engine.Query(spec)
}

// Create adds a config record of kind.
func (c *Config) Create(kind string, fields values.Map) (values.Record, error) {
	return c.engine.Create(kind, fields)
}

// OnReload adds a hook told of every config change.
func (c *Config) OnReload(fn func(Change)) func() { return c.engine.OnReload(fn) }

// Reload reads the config directory again.
func (c *Config) Reload() error { return c.reloadConfig() }

// SetContributions replaces external extension contributions layered above
// built-in defaults and below user overrides, and notifies OnReload hooks.
func (c *Config) SetContributions(contribs []values.ConfigContribution) error {
	return c.engine.SetContributions(contribs)
}

// HasOverride reports whether kind/id has an explicit user override.
func (c *Config) HasOverride(kind, id string) bool {
	return c.engine.HasOverride(kind, id)
}

// Pages answers page definitions from the page records.
func (c *Config) Pages() values.PageSource { return c.engine }

// Over returns one reader of primary's records and the config records.
func (c *Config) Over(primary values.GraphReader) values.GraphReader {
	return c.overReader(primary)
}

// DefaultRoute resolves the configured page for a record using live settings.
func (c *Config) DefaultRoute(rec values.Record, live values.SettingsReader) (values.Route, error) {
	return c.engine.defaultRecordRoute(rec, live)
}

// DefaultAction resolves a configured Enter action using the same guards and
// priority as default page routes. Explicit page opens use DefaultRoute.
func (c *Config) DefaultAction(rec values.Record, live values.SettingsReader) (string, error) {
	return c.engine.defaultAction(rec, live)
}

// RecordActions selects matching choice routes for the record. A noun can
// override a generic choice by declaring a matching route with the same name.
func (c *Config) RecordActions(rec values.Record, live values.SettingsReader) (values.RecordSet, error) {
	return c.engine.recordActions(rec, live)
}

// DefaultPageRoute resolves a configured default alternate for route's page.
func (c *Config) DefaultPageRoute(route values.Route, live values.SettingsReader) (values.Route, error) {
	return c.engine.defaultPageRoute(route, live)
}

// Defaults returns the built-in default rows for kind (or all kinds when empty).
func (c *Config) Defaults(kind string) (any, error) { return c.engine.Defaults(kind) }

// Sources returns the built-in and user override layer metadata for each kind.
func (c *Config) Sources() []SourceInfo { return c.engine.Sources() }
