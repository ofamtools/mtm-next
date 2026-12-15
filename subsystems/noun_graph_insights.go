package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

type nounGraphInsight struct {
	category string
	severity string
	subject  values.Ref
	signal   string
	metric   string
	detail   string
}

func (i nounGraphInsight) row() values.Map {
	kind := i.subject.Kind
	if kind == "noun" {
		kind = i.subject.ID
	}
	return values.Map{
		"category": i.category, "severity": i.severity, "noun": kind,
		"signal": i.signal, "metric": i.metric, "detail": i.detail,
		"targetRef": i.subject.String(), "title": i.signal, "text": i.detail,
	}
}

func (g *nounGraph) buildInsights() []values.Map {
	var rows []nounGraphInsight
	report := func(category, severity string, ref values.Ref, signal, metric, detail string) {
		rows = append(rows, nounGraphInsight{category, severity, ref, signal, metric, detail})
	}
	declared := g.relationStats(report)
	for _, kind := range slices.Sorted(maps.Keys(g.schemas)) {
		noun := schemaNounRef(kind)
		stats := g.schemas[kind]
		total, orphan := g.orphans(kind)
		if len(g.schemaLinks.incident[noun]) == 0 {
			report("isolation", "info", noun, "Isolated noun", "0", "The schema declares no connections to a known noun.")
		}
		if orphan > 0 {
			report("isolation", "info", noun, "Live orphan rate", nounGraphPercent(orphan, total),
				fmt.Sprintf("%d of %d active records have no relation edges.", orphan, total))
		}
		fieldFill, extra := g.fieldStats(kind, stats.schema)
		if total > 0 {
			for _, field := range stats.declared {
				if fieldFill[field] == 0 {
					report("drift", "info", noun, "Empty declared property", "0%",
						fmt.Sprintf("%s is empty across %d active records.", field, total))
				}
			}
			g.surfaceInsights(noun, stats.schema, report)
		}
		for name, count := range extra {
			report("drift", "warning", noun, "Undeclared property", strconv.Itoa(count),
				fmt.Sprintf("%s appears on %d active records and has no schema declaration.", name, count))
		}
		for _, relation := range stats.schema.Relations {
			if declared[nounGraphRelationKey{kind, relation.Kind, cmp.Or(relation.Direction, "outgoing")}] == 0 {
				report("drift", "info", noun, "Unused relation declaration", "0", relation.Kind+" has no active edges for this declaration.")
			}
		}
	}
	g.schemaInsights(report)
	for _, edge := range g.allBroken {
		switch {
		case edge.from.Kind == "noun" && edge.to.Kind == "noun":
			unknown, known := edge.to.ID, edge.from
			if _, exists := g.schemas[edge.to.ID]; exists {
				unknown, known = edge.from.ID, edge.to
			}
			report("integrity", "warning", known, "Missing noun", "1", edge.property+" refers to missing noun "+unknown+".")
		default:
			report("integrity", "warning", edge.from, "Missing "+edge.to.Kind, "1", edge.property+" refers to "+edge.to.String()+".")
		}
	}
	slices.SortFunc(rows, func(a, b nounGraphInsight) int {
		return cmp.Or(cmp.Compare(a.category, b.category), cmp.Compare(a.signal, b.signal),
			compareGraphRef(a.subject, b.subject), cmp.Compare(a.detail, b.detail), cmp.Compare(a.metric, b.metric))
	})
	rows = slices.Compact(rows)
	out := make([]values.Map, 0, len(rows))
	for _, item := range rows {
		out = append(out, item.row())
	}
	return out
}

type nounGraphReport func(category, severity string, ref values.Ref, signal, metric, detail string)

type nounGraphRelationKey struct {
	noun, name, direction string
}

func (g *nounGraph) relationStats(report nounGraphReport) map[nounGraphRelationKey]int {
	used := map[nounGraphRelationKey]int{}
	for _, edge := range g.storedEdges {
		from := g.schemas[edge.from.Kind].schema
		to := g.schemas[edge.to.Kind].schema
		fromDefs := nounGraphDeclarations(from, edge.property, "outgoing", edge.to.Kind)
		toDefs := nounGraphDeclarations(to, edge.property, "incoming", edge.from.Kind)
		for _, def := range fromDefs {
			used[nounGraphRelationKey{edge.from.Kind, def.Kind, cmp.Or(def.Direction, "outgoing")}]++
		}
		for _, def := range toDefs {
			used[nounGraphRelationKey{edge.to.Kind, def.Kind, cmp.Or(def.Direction, "outgoing")}]++
		}
		if len(fromDefs) == 0 && len(toDefs) == 0 {
			report("drift", "warning", edge.from, "Undeclared relation", "1",
				edge.from.String()+" —["+edge.property+"]→ "+edge.to.String())
		}
	}
	return used
}

func nounGraphDeclarations(schema values.Schema, name, direction, target string) []values.RelationSpec {
	var out []values.RelationSpec
	for _, rel := range schema.Relations {
		d := cmp.Or(rel.Direction, "outgoing")
		if rel.Kind == name && (d == direction || d == "both") &&
			(len(rel.TargetKinds) == 0 || slices.Contains(rel.TargetKinds, target) || slices.Contains(rel.TargetKinds, "*")) {
			out = append(out, rel)
		}
	}
	return out
}

func (g *nounGraph) fieldStats(kind string, schema values.Schema) (map[string]int, map[string]int) {
	fields := map[string]bool{}
	for _, field := range schema.Fields {
		fields[field.Name] = true
	}
	filled, extra := map[string]int{}, map[string]int{}
	for _, ref := range g.recordKinds[kind] {
		for name, value := range g.records[ref].Raw() {
			if !fields[name] {
				extra[name]++
			} else if nounGraphValueFilled(value) {
				filled[name]++
			}
		}
	}
	return filled, extra
}

func nounGraphValueFilled(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case []any:
		return len(v) != 0
	case []string:
		return len(v) != 0
	case values.Map:
		return len(v) != 0
	default:
		return true
	}
}

func (g *nounGraph) surfaceInsights(noun values.Ref, schema values.Schema, report nounGraphReport) {
	if len(g.capabilities) == 0 {
		return
	}
	var properties values.Map
	if encoded, err := json.Marshal(schema); err == nil {
		_ = json.Unmarshal(encoded, &properties)
	}
	seen := g.surfaces[noun.ID]
	for _, capability := range g.capabilities {
		args := values.Args(capability.Raw())
		byReference := slices.ContainsFunc(args.Strings("sourceKinds"), func(kind string) bool { return seen[strings.TrimPrefix(kind, "noun:")] })
		byProperty := slices.ContainsFunc(args.Strings("propertyPaths"), func(path string) bool {
			return nounGraphValueFilled(nounGraphPropertyAt(properties, path))
		})
		if !byReference && !byProperty {
			report("capabilities", "info", noun, capability.HumanTitle(), "0", args.String("description", ""))
		}
	}
}

func nounGraphPropertyAt(properties values.Map, path string) any {
	name, trailing, more := strings.Cut(path, ".")
	value := properties[name]
	if !more {
		return value
	}
	if nested, ok := value.(values.Map); ok {
		return nounGraphPropertyAt(nested, trailing)
	}
	return nil
}

func (g *nounGraph) schemaInsights(report nounGraphReport) {
	refs := make([]values.Ref, 0, len(g.schemas))
	for _, kind := range slices.Sorted(maps.Keys(g.schemas)) {
		refs = append(refs, schemaNounRef(kind))
	}
	for _, ref := range refs {
		for _, edge := range g.schemaLinks.outgoing[ref] {
			// A declaration of an incoming relation generates an edge. Only
			// outgoing declarations (including ref fields) can be asymmetric.
			source := g.schemas[edge.from.ID].schema
			if edge.source == nounGraphRelation && len(nounGraphDeclarations(source, edge.property, "outgoing", edge.to.ID)) == 0 {
				continue
			}
			if edge.from == edge.to {
				report("structure", "info", edge.from, "Self-reference", "1", edge.property+" connects the noun to itself.")
				continue
			}
			target := g.schemas[edge.to.ID].schema
			if len(nounGraphDeclarations(target, edge.property, "incoming", edge.from.ID)) == 0 {
				report("integrity", "info", edge.from, "One-way connection", "1",
					edge.property+" reaches "+edge.to.ID+" without a reciprocal incoming declaration.")
			}
		}
	}
	for _, articulation := range g.schemaLinks.articulationPoints(refs) {
		report("structure", "info", articulation, "Articulation noun", "1", "Removing this noun disconnects part of its schema component.")
	}
	for _, cycle := range g.schemaLinks.directedCycles(refs) {
		report("structure", "info", cycle[0], "Directed cycle", strconv.Itoa(len(cycle)),
			"Mutually reachable nouns: "+nounGraphList(cycle, true)+".")
	}
	for _, ref := range g.schemaLinks.highestDegrees(refs) {
		degree := len(g.schemaLinks.incident[ref])
		report("structure", "info", ref, "Schema degree hotspot", strconv.Itoa(degree),
			fmt.Sprintf("%d labeled schema edges meet at %s.", degree, ref.ID))
	}
	for _, ref := range g.liveLinks.highestDegrees(slices.SortedFunc(maps.Keys(g.records), compareGraphRef)) {
		degree := len(g.liveLinks.incident[ref])
		report("structure", "info", ref, "Record degree hotspot", strconv.Itoa(degree),
			fmt.Sprintf("%d live edges meet at %s.", degree, ref.String()))
	}
}

func (l nounGraphLinks) highestDegrees(refs []values.Ref) []values.Ref {
	refs = slices.DeleteFunc(slices.Clone(refs), func(ref values.Ref) bool { return len(l.incident[ref]) == 0 })
	slices.SortFunc(refs, func(a, b values.Ref) int {
		return cmp.Or(cmp.Compare(len(l.incident[b]), len(l.incident[a])), compareGraphRef(a, b))
	})
	return refs[:min(10, len(refs))]
}
