package values

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// CrossRefStatus describes the presence and equality of a comparison row.
type CrossRefStatus int

const (
	CrossRefDifferent CrossRefStatus = iota
	CrossRefAOnly
	CrossRefBOnly
	CrossRefSame
)

func (s CrossRefStatus) String() string {
	return [...]string{"Shared • DIFF", "A-only", "B-only", "Shared • SAME"}[s]
}

// CrossRefRow is one aligned property, verb, binding, or relation. A and B
// are canonical JSON, with an empty string denoting an absent side.
type CrossRefRow struct {
	Dimension string
	Name      string
	A         string
	B         string
	Status    CrossRefStatus
}

// CrossRefDiff is an immutable, ordered comparison snapshot.
type CrossRefDiff struct {
	rows   []CrossRefRow
	counts [4]int
}

func (d CrossRefDiff) Rows() []CrossRefRow        { return slices.Clone(d.rows) }
func (d CrossRefDiff) Count(s CrossRefStatus) int { return d.counts[s] }

// RelativeRelation is an immediate edge as seen from a compared record.
// It names the other endpoint and preserves the edge's order and properties.
type RelativeRelation struct {
	Direction string `json:"direction"`
	Kind      string `json:"kind"`
	Target    Ref    `json:"target"`
	Position  int    `json:"position"`
	Meta      Map    `json:"meta,omitempty"`
}

// RelationCaption names an edge from the record's perspective, preserving its kind.
func (r Record) RelationCaption(edge RelativeRelation) string {
	title := edge.Direction + " " + edge.Kind
	if edge.Direction == "incoming" {
		for _, spec := range r.schema.Relations {
			if spec.Kind == edge.Kind && spec.InverseLabel != "" && (len(spec.TargetKinds) == 0 || slices.Contains(spec.TargetKinds, edge.Target.Kind)) {
				return relationCaption(edge.Kind, edge.Direction, spec.InverseLabel, title)
			}
		}
	}
	return title
}

func relationCaption(kind, direction, inverse, title string) string {
	if direction == "incoming" && inverse != "" {
		return "← " + kind + " (" + inverse + ")"
	}
	return title
}

type relationReader interface {
	Relations(Ref) ([]RelativeRelation, error)
}

// Relations returns the edges kept separately from the record's properties by
// its store. Readers that keep references as properties expose them in Fields.
func (r Record) Relations() ([]RelativeRelation, error) {
	if reader, ok := r.reader.(relationReader); ok {
		return reader.Relations(r.Ref())
	}
	return nil, nil
}

// NounSnapshot combines the projected schema with its original declaration.
// The latter carries any additional metadata supplied by its config source.
type NounSnapshot struct {
	Schema      Schema
	Declaration Map
	Profile     NounProfile
}

// CompareNouns compares schemas and their noun-scoped catalog definitions.
func CompareNouns(a, b NounSnapshot) (CrossRefDiff, error) {
	left, right := nounEntries(a), nounEntries(b)
	return compareEntries(left, right)
}

// RecordSnapshot carries a record and the catalog and edges read for it.
type RecordSnapshot struct {
	Record    Record
	Relations []RelativeRelation
	Profile   NounProfile
	Common    NounProfile
	Wildcard  NounProfile
}

// CompareRecords compares all record properties, immediate edges, and catalog
// definitions without contacting the store or invoking any behavior.
func CompareRecords(a, b RecordSnapshot) (CrossRefDiff, error) {
	return compareEntries(recordEntries(a), recordEntries(b))
}

type crossRefKey struct {
	dimension string
	name      string
}

type crossRefValue struct {
	display any
	match   any
}

type crossRefEntries map[crossRefKey]crossRefValue

func (e crossRefEntries) add(dimension, name string, value any) {
	e[crossRefKey{dimension, name}] = crossRefValue{display: value}
}

func nounEntries(n NounSnapshot) crossRefEntries {
	e := crossRefEntries{}
	s := n.Schema
	metadata := Map{
		"kind": s.Kind, "title": s.Title, "plural": s.Plural, "icon": s.Icon,
		"summaryField": s.SummaryField, "parent": s.Parent, "refs": s.Refs,
		"paths": s.Paths, "defaultColumns": s.DefaultColumns,
	}
	for name, value := range n.Declaration {
		if name != "fields" {
			metadata[name] = value
		}
	}
	for name, value := range metadata {
		e.add("Schema", name, value)
	}
	var order []string
	for _, item := range declarationFields(n.Declaration["fields"]) {
		if name, ok := item["name"].(string); ok && name != "" {
			e.add("Property", name, item)
			order = append(order, name)
		}
	}
	for _, field := range s.Fields {
		// A declaration may have richer metadata than the projected Field.
		// The projection also supplies properties shared across all nouns.
		if _, declared := e[crossRefKey{"Property", field.Name}]; !declared {
			e.add("Property", field.Name, field)
			order = append(order, field.Name)
		}
	}
	e.add("Schema", "fields", order)
	e.addProfile(n.Profile, "")
	return e
}

func declarationFields(raw any) []Map {
	switch items := raw.(type) {
	case []Map:
		return items
	case []any:
		fields := make([]Map, 0, len(items))
		for _, item := range items {
			if field, ok := item.(Map); ok {
				fields = append(fields, field)
			}
		}
		return fields
	default:
		return nil
	}
}

func recordEntries(r RecordSnapshot) crossRefEntries {
	e := crossRefEntries{}
	for _, field := range r.Record.Fields() {
		e.add("Property", field.Name, field.Value)
	}
	for _, edge := range r.Relations {
		e.add("Relation", edge.Direction+" "+edge.Kind+" "+edge.Target.String(), edge)
	}
	e.addProfile(r.Profile, "")
	e.addProfile(r.Common, "record.")
	e.addProfile(r.Wildcard, "*.")
	return e
}

func (e crossRefEntries) addProfile(profile NounProfile, scope string) {
	prefix := profile.Kind() + "."
	for _, verb := range profile.Verbs() {
		method := strings.TrimPrefix(verb.ID, prefix)
		relative := verb
		relative.ID = method
		relative.NounKind = ""
		e[crossRefKey{"Verb", scope + method}] = crossRefValue{display: verb, match: relative}
	}
	for _, binding := range profile.BindingRules() {
		name := bindingName(binding)
		relative := binding
		relative.NounKind = ""
		if method, ownVerb := strings.CutPrefix(relative.Verb, prefix); ownVerb {
			relative.Verb = "." + method
		}
		e[crossRefKey{"Binding", scope + name}] = crossRefValue{display: binding, match: relative}
	}
}

func bindingName(rule BindingRule) string {
	trigger := strings.Join(rule.Keys, " ")
	if rule.Class != "" {
		trigger = fmt.Sprintf("%s [%s]", trigger, rule.Class)
	}
	context := []string{rule.Mode, trigger}
	if rule.Capture {
		context = append(context, "capture")
	}
	return strings.TrimSpace(strings.Join(context, " "))
}

func compareEntries(a, b crossRefEntries) (CrossRefDiff, error) {
	keys := make(map[crossRefKey]struct{}, len(a)+len(b))
	for key := range a {
		keys[key] = struct{}{}
	}
	for key := range b {
		keys[key] = struct{}{}
	}
	diff := CrossRefDiff{rows: make([]CrossRefRow, 0, len(keys))}
	for key := range keys {
		left, hasA := a[key]
		right, hasB := b[key]
		row, err := compareEntry(key, left, right, hasA, hasB)
		if err != nil {
			return CrossRefDiff{}, fmt.Errorf("compare %s %q: %w", key.dimension, key.name, err)
		}
		diff.counts[row.Status]++
		diff.rows = append(diff.rows, row)
	}
	slices.SortFunc(diff.rows, func(a, b CrossRefRow) int {
		return cmp.Or(cmp.Compare(a.Status, b.Status), cmp.Compare(a.Dimension, b.Dimension), cmp.Compare(a.Name, b.Name))
	})
	return diff, nil
}

func compareEntry(key crossRefKey, a, b crossRefValue, hasA, hasB bool) (CrossRefRow, error) {
	row := CrossRefRow{Dimension: key.dimension, Name: key.name}
	var err error
	if hasA {
		row.A, err = crossRefJSON(a.display)
		if err != nil {
			return row, err
		}
	}
	if hasB {
		row.B, err = crossRefJSON(b.display)
		if err != nil {
			return row, err
		}
	}
	switch {
	case !hasA:
		row.Status = CrossRefBOnly
	case !hasB:
		row.Status = CrossRefAOnly
	default:
		left, err := a.matchJSON(row.A)
		if err != nil {
			return row, err
		}
		right, err := b.matchJSON(row.B)
		if err != nil {
			return row, err
		}
		if left == right {
			row.Status = CrossRefSame
		}
	}
	return row, nil
}

func (v crossRefValue) matchJSON(display string) (string, error) {
	if v.match == nil {
		return display, nil
	}
	return crossRefJSON(v.match)
}

func crossRefJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	return string(data), err
}
