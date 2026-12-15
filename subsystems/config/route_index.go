package config

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/expr"
)

const instanceRoutesSetting = "routes.instanceOverrides"

type routeIndex struct {
	revision uint64
	subjects map[string]*subjectRoutes
}

type subjectRoutes struct {
	scopes    map[string][]values.Record
	slots     map[string][]values.Record
	lifecycle map[string][]values.Record
}

func routeSlot(entry values.Record) string {
	fields := values.Args(entry.Raw())
	return cmp.Or(fields.String("behaviorSlot", ""), fields.String("name", ""), entry.Ref().ID)
}

// RouteSubject returns the route's subject address, including legacy
// subjectKind declarations and the universal address.
func RouteSubject(entry values.Record) string {
	raw := values.Args(entry.Raw())
	if subject := raw.String("subjectRef", ""); subject != "" {
		if subject == "*" {
			return "noun:*"
		}
		return subject
	}
	if kind := raw.String("subjectKind", ""); kind != "" {
		return "noun:" + strings.TrimPrefix(kind, "noun:")
	}
	return ""
}

func routeScope(entry values.Record) string {
	return cmp.Or(values.Args(entry.Raw()).String("scope", ""), recordRouteScope)
}

func routeActive(entry values.Record) bool {
	return values.Args(entry.Raw()).String("archiveStatus", "") != "archived"
}

func routeEnabled(entry values.Record) bool {
	return values.Args(entry.Raw()).Bool("enabled", true)
}

func buildRouteIndex(records []values.Record, revision uint64) routeIndex {
	result := routeIndex{revision: revision, subjects: map[string]*subjectRoutes{}}
	slices.SortFunc(records, compareRoutePriority)
	for _, entry := range records {
		subject := RouteSubject(entry)
		if subject == "" || !routeActive(entry) {
			continue
		}
		index := result.subjects[subject]
		if index == nil {
			index = &subjectRoutes{
				scopes: map[string][]values.Record{}, slots: map[string][]values.Record{},
				lifecycle: map[string][]values.Record{},
			}
			result.subjects[subject] = index
		}
		scope := routeScope(entry)
		slot := routeSlot(entry)
		index.slots[slot] = append(index.slots[slot], entry)
		if routeEnabled(entry) {
			index.scopes[scope] = append(index.scopes[scope], entry)
			if scope == recordRouteScope {
				index.lifecycle[slot] = append(index.lifecycle[slot], entry)
			}
		}
	}
	return result
}

func (p *engine) routeIndex() routeIndex {
	p.mu.RLock()
	current := p.routes
	table := p.tables["route"]
	if table == nil {
		p.mu.RUnlock()
		return routeIndex{}
	}
	if current.subjects != nil && current.revision == table.revision {
		p.mu.RUnlock()
		return current
	}
	p.mu.RUnlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.routes.subjects == nil || p.routes.revision != table.revision {
		p.routes = buildRouteIndex(table.records(p, p), table.revision)
	}
	return p.routes
}

func routeSubjects(ref values.Ref, schema, instances bool) []string {
	if schema {
		return slices.Compact([]string{"noun:" + ref.ID, "noun:*"})
	}
	keys := []string{"noun:" + ref.Kind, "noun:*"}
	// Addresses in the noun namespace select a schema. The declaration
	// record's own lifecycle instead resolves against the schema of nouns.
	if instance := ref.String(); instances && ref.ID != "" && !strings.HasPrefix(instance, "noun:") {
		return append([]string{instance}, keys...)
	}
	return keys
}

func (p *engine) applicableRoutes(rec values.Record, live values.SettingsReader, entries iter.Seq[values.Record]) iter.Seq2[values.Record, error] {
	return func(yield func(values.Record, error) bool) {
		var env values.Map
		for entry := range entries {
			if !routeEnabled(entry) {
				continue
			}
			if guardText := entry.Field("when").DisplayText(); guardText != "" {
				guard, err := expr.Parse(guardText)
				if err == nil && env == nil {
					env, err = p.routeEnvironment(rec, live)
				}
				if err != nil {
					yield(values.Record{}, fmt.Errorf("route %s: %w", entry.Ref().ID, err))
					return
				}
				if !guard.Eval(env) {
					continue
				}
			}
			if !yield(entry, nil) {
				return
			}
		}
	}
}

func (p *engine) indexedRoutes(rec values.Record, live values.SettingsReader, selectRows func(*subjectRoutes) []values.Record) iter.Seq[values.Record] {
	if live == nil {
		live = settings{p}
	}
	subjects := routeSubjects(rec.Ref(), false, live.Bool(instanceRoutesSetting, true))
	index := p.routeIndex()
	return func(yield func(values.Record) bool) {
		for _, subject := range subjects {
			if routes := index.subjects[subject]; routes != nil {
				for _, entry := range selectRows(routes) {
					if !yield(entry) {
						return
					}
				}
			}
		}
	}
}
