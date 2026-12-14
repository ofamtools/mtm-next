package subsystems

import (
	"encoding/json"
	"slices"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

// layeredSettings reads a setting from first, else from then.
type layeredSettings struct {
	first values.SettingsReader
	then  values.SettingsReader
}

func (s layeredSettings) String(key, fallback string) string {
	fallback = s.then.String(key, fallback)
	if s.first == nil {
		return fallback
	}
	return s.first.String(key, fallback)
}

func (s layeredSettings) Bool(key string, fallback bool) bool {
	fallback = s.then.Bool(key, fallback)
	if s.first == nil {
		return fallback
	}
	return s.first.Bool(key, fallback)
}

func (s layeredSettings) Int(key string, fallback int) int {
	fallback = s.then.Int(key, fallback)
	if s.first == nil {
		return fallback
	}
	return s.first.Int(key, fallback)
}

// Map applies the same precedence to object settings as scalar settings.
func (s layeredSettings) Map(key string) values.Map {
	for _, reader := range []values.SettingsReader{s.first, s.then} {
		if objects, ok := reader.(interface{ Map(string) values.Map }); ok {
			if value := objects.Map(key); value != nil {
				return value
			}
		}
	}
	return nil
}

// SettingsRev reports the combined monotonic revision when every active layer
// exposes one, allowing Projector to reuse its SettingsSnapshot in O(1).
func (s layeredSettings) SettingsRev() (int64, bool) {
	thenRev, ok := values.SettingsRev(s.then)
	if !ok {
		return 0, false
	}
	if s.first == nil {
		return thenRev, true
	}
	firstRev, ok := values.SettingsRev(s.first)
	if !ok {
		return 0, false
	}
	return firstRev + thenRev, true
}

// registerConfigs registers every config kind in the registry (a builder
// that creates a config record, a source that pages them) and keeps the
// running catalog in step with the verb and binding records, and the
// records hierarchy with the noun records.
func (p *Prototype) registerConfigs() {
	for _, kind := range p.config.Kinds() {
		p.registry.Register(kind, p.configBuilder(kind))
		p.registry.RegisterSource(kind, pagedSource(p.config.Query, kind))
	}
	p.syncCatalog(p.config.Kinds()...)
	p.syncThemes()
	p.stopConfig = p.config.OnReload(p.applyConfigChange)
}

func (p *Prototype) configBuilder(kind string) func(values.Map) (values.Instance, error) {
	return func(props values.Map) (values.Instance, error) {
		rec, err := p.config.Create(kind, props)
		if err != nil {
			return nil, err
		}
		return rec, nil
	}
}

// applyConfigChange brings the catalog to a changed verb or binding record
// (a moved binding is unbound from where it fired before) and the records
// hierarchy to a changed noun record. Pages, settings and every other kind
// are read live, so they need nothing here.
func (p *Prototype) applyConfigChange(c config.Change) {
	if c.Kind() == "theme" || c.Kind() == "setting" {
		p.syncThemes()
	}
	if c.IsReload() {
		p.syncCatalog(c.Kind())
		return
	}
	if before, ok := c.Before(); ok && c.Kind() == "binding" {
		if rule, err := as[values.BindingRule](before); err == nil {
			_, _ = p.catalog.Writer().Unbind(rule)
		}
	}
	if after, ok := c.After(); ok {
		p.applyConfigRecord(after)
	}
}

// syncCatalog applies every record of kinds to the catalog. On binding reload,
// any binding previously applied from config that is no longer present is
// cleanly unbound so disabling or removing an extension takes effect live.
func (p *Prototype) syncCatalog(kinds ...string) {
	for _, kind := range kinds {
		set, err := p.config.Query(values.QuerySpec{Kind: kind})
		if err != nil {
			continue
		}
		if kind == "binding" {
			next := make(map[string]values.BindingRule, set.Len())
			for _, rec := range set.Items() {
				if rule, err := as[values.BindingRule](rec); err == nil {
					next[catalog.RuleID(rule)] = rule
					_, _ = p.catalog.Writer().Bind(rule)
				}
			}
			for id, oldRule := range p.configBindings {
				if _, kept := next[id]; !kept {
					_, _ = p.catalog.Writer().Unbind(oldRule)
				}
			}
			p.configBindings = next
			continue
		}
		for _, rec := range set.Items() {
			p.applyConfigRecord(rec)
		}
	}
}

// applyConfigRecord registers a verb record, binds a binding record, or
// sets a noun record's place in the records hierarchy and live schema registry.
func (p *Prototype) applyConfigRecord(rec values.Record) {
	switch rec.Kind() {
	case "noun":
		p.applyNounRecord(rec)
	case "verb":
		if v, err := as[values.VerbSpec](rec); err == nil {
			_, _ = p.catalog.Writer().RegisterVerb(v)
		}
	case "binding":
		if rule, err := as[values.BindingRule](rec); err == nil {
			_, _ = p.catalog.Writer().Bind(rule)
			if p.configBindings == nil {
				p.configBindings = map[string]values.BindingRule{}
			}
			p.configBindings[catalog.RuleID(rule)] = rule
		}
	}
}

func (p *Prototype) applyNounRecord(rec values.Record) {
	if spec, err := as[values.HierarchySpec](rec); err == nil && spec.Kind != "" {
		p.applyHierarchy(spec)
	}
	kind := rec.Ref().ID
	if kind == "" || p.config.Owns(kind) || kind == filesystem.Kind || slices.Contains(aitools.Kinds(), kind) {
		return
	}
	if schema, ok := decodeCustomSchema(rec); ok {
		p.records.RegisterSchema(schema)
	}
	if !slices.Contains(p.registry.Kinds(), kind) {
		p.registry.Register(kind, p.recordBuilder(kind))
		p.registry.RegisterSource(kind, p.recordSource(kind))
	}
}

func decodeCustomSchema(rec values.Record) (data.Schema, bool) {
	b, err := json.Marshal(rec.Raw())
	if err != nil {
		return data.Schema{}, false
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return data.Schema{}, false
	}
	if rawFields, ok := raw["fields"].([]any); ok {
		for _, item := range rawFields {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if t, _ := m["type"].(string); t == "" {
				m["type"] = dataFieldTypeFromKind(values.Args(m).String("kind", ""))
			}
			if _, hasEnum := m["enum"]; !hasEnum {
				if enum := fieldChoicesToEnum(m["choices"]); len(enum) > 0 {
					m["enum"] = enum
				}
			}
			if _, hasRefKinds := m["refKinds"]; !hasRefKinds {
				if rk, _ := m["refKind"].(string); rk != "" {
					m["refKinds"] = []string{rk}
				}
			}
		}
	}
	b, err = json.Marshal(raw)
	if err != nil {
		return data.Schema{}, false
	}
	var schema data.Schema
	if err := json.Unmarshal(b, &schema); err != nil || schema.Kind == "" {
		return data.Schema{}, false
	}
	return schema, true
}

func fieldChoicesToEnum(raw any) []string {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		switch v := item.(type) {
		case string:
			if v != "" {
				out = append(out, v)
			}
		case map[string]any:
			if val, _ := v["value"].(string); val != "" {
				out = append(out, val)
			}
		}
	}
	return out
}

func dataFieldTypeFromKind(kind string) string {
	switch kind {
	case string(values.FieldNumber):
		return "int"
	case string(values.FieldBool):
		return "bool"
	case string(values.FieldRef):
		return "ref"
	case string(values.FieldList), string(values.FieldMulti):
		return "list"
	case string(values.FieldObject):
		return "object"
	default:
		return "string"
	}
}

// as reads rec's properties into a T.
func as[T any](rec values.Record) (T, error) {
	var out T
	b, err := json.Marshal(rec.Raw())
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

// applyHierarchy sets want's parent, refs and paths in the records
// hierarchy wherever they differ from the live ones.
func (p *Prototype) applyHierarchy(want values.HierarchySpec) {
	cur := p.records.Hierarchy()[want.Kind]
	if cur.Parent != want.Parent || !slices.Equal(cur.Refs, want.Refs) {
		p.records.SetHierarchy(want.Kind, want.Parent, want.Refs)
	}
	for name := range cur.Paths {
		if _, kept := want.Paths[name]; !kept {
			p.records.SetPath(want.Kind, name, nil)
		}
	}
	for name, hops := range want.Paths {
		if !slices.Equal(cur.Paths[name], hops) {
			p.records.SetPath(want.Kind, name, hops)
		}
	}
}

// syncThemes projects the live theme catalog into a renderer-owned snapshot.
func (p *Prototype) syncThemes() {
	set, err := p.config.Query(values.QuerySpec{Kind: "theme"})
	if err == nil {
		var scope values.Record
		scope, err = p.config.Load(values.Ref{Kind: "setting", ID: "theme.scopePalettes"})
		if err == nil {
			overrides, _ := scope.Field("value").Value.(map[string]any)
			err = p.rendering.SetThemes(set.Items(), overrides)
		}
	}
	p.rendering.SetThemeError(err)
}
