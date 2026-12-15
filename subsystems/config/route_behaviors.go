package config

import (
	"maps"
	"slices"

	"ofam.dev/mtm-next/subsystems/values"
)

// BehaviorResolution holds a slot's applicable declaration, its universal
// declaration, and the first disabled override that falls back to another route.
type BehaviorResolution struct {
	Slot      string
	Scope     string
	Effective values.Record
	Default   values.Record
	Disabled  values.Record
	Origin    string
}

// RecordBehavior resolves a named lifecycle slot through the route index.
func (c *Config) RecordBehavior(rec values.Record, live values.SettingsReader, slot string) (values.Record, error) {
	return c.engine.recordBehavior(rec, live, slot)
}

func (p *engine) recordBehavior(rec values.Record, live values.SettingsReader, slot string) (values.Record, error) {
	for entry, err := range p.applicableRoutes(rec, live, p.indexedRoutes(rec, live, func(routes *subjectRoutes) []values.Record {
		return routes.lifecycle[slot]
	})) {
		if err != nil {
			return values.Record{}, err
		}
		if routeVerb(entry) != "" {
			return entry, nil
		}
		if _, found, err := p.routePage(rec, entry); err != nil || found {
			return entry, err
		}
	}
	return values.Record{}, nil
}

// BehaviorPage resolves a behavior's configured page using the same template
// evaluation as its other route entry points.
func (c *Config) BehaviorPage(rec, entry values.Record) (values.Route, bool, error) {
	return c.engine.routePage(rec, entry)
}

// OwnedBehavior locates an exact subject's own route for a slot, including a
// disabled route, so editing it keeps its identity and disabled state.
func (c *Config) OwnedBehavior(subject values.Ref, slot, scope string) values.Record {
	return c.engine.ownedBehavior(subject, slot, scope)
}

func (p *engine) ownedBehavior(subject values.Ref, slot, scope string) values.Record {
	routes := p.routeIndex().subjects[subject.String()]
	if routes == nil {
		return values.Record{}
	}
	for _, entry := range routes.slots[slot] {
		if routeScope(entry) == scope {
			return entry
		}
	}
	return values.Record{}
}

// Behaviors projects the same precedence as runtime resolution, keeping
// disabled declarations reachable as editable routes and reporting the
// actual effective fallback beside them.
func (c *Config) Behaviors(subject values.Ref, rec values.Record, schema bool, live values.SettingsReader) ([]BehaviorResolution, error) {
	return c.engine.behaviors(subject, rec, schema, live)
}

func (p *engine) behaviors(subject values.Ref, rec values.Record, schema bool, live values.SettingsReader) ([]BehaviorResolution, error) {
	if live == nil {
		live = settings{p}
	}
	keys := routeSubjects(subject, schema, live.Bool(instanceRoutesSetting, true))
	index := p.routeIndex()
	slotNames := map[string]bool{}
	for _, key := range keys {
		if routes := index.subjects[key]; routes != nil {
			for slot := range routes.slots {
				slotNames[slot] = true
			}
		}
	}
	var rows []BehaviorResolution
	for _, slot := range slices.Sorted(maps.Keys(slotNames)) {
		row, err := p.behaviorResolution(index, keys, subject, rec, schema, live, slot)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (p *engine) behaviorResolution(index routeIndex, keys []string, subject values.Ref, rec values.Record, schema bool, live values.SettingsReader, slot string) (BehaviorResolution, error) {
	row := BehaviorResolution{Slot: slot, Origin: "inherited"}
	// When a name occurs in both the primary lifecycle and a secondary route
	// scope, the lifecycle declaration represents the slot.
	for _, key := range keys {
		if routes := index.subjects[key]; routes != nil {
			for _, entry := range routes.slots[slot] {
				if row.Scope == "" || routeScope(entry) == recordRouteScope {
					row.Scope = routeScope(entry)
				}
			}
		}
	}
	for _, key := range keys {
		routes := index.subjects[key]
		if routes == nil {
			continue
		}
		for entry, err := range p.applicableRoutes(rec, live, func(yield func(values.Record) bool) {
			for _, entry := range routes.slots[slot] {
				if routeScope(entry) != row.Scope {
					continue
				}
				if row.Effective.Ref().IsZero() && row.Disabled.Ref().IsZero() && !routeEnabled(entry) {
					row.Disabled = entry
				}
				if !yield(entry) {
					return
				}
			}
		}) {
			if err != nil {
				return BehaviorResolution{}, err
			}
			if key == "noun:*" {
				row.Default = entry
			}
			if row.Effective.Ref().IsZero() {
				row.Effective = entry
				switch {
				case key == "noun:*":
					row.Origin = "inherited"
				case !schema && key == subject.String():
					row.Origin = "instance-override"
				default:
					row.Origin = "noun-override"
				}
			}
			break
		}
	}
	if !row.Disabled.Ref().IsZero() {
		row.Origin = "disabled"
	}
	return row, nil
}
