package values

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// OutlineGutterColumn describes a fixed-width row cell. A nonempty CountPrefix
// presents the number of distinct matches across Sources, otherwise the first
// source that supplies a value wins.
type OutlineGutterColumn struct {
	Width       int                   `json:"width"`
	Tone        string                `json:"tone,omitempty"`
	CountPrefix string                `json:"countPrefix,omitempty"`
	Sources     []OutlineGutterSource `json:"sources"`
}

// OutlineGutterSource selects properties from the row, its outline ancestors,
// or a graph path. Maps give known property values their glyph and theme tone.
type OutlineGutterSource struct {
	Path      []string                `json:"path,omitempty"`
	Where     []PropertyPredicate     `json:"where,omitempty"`
	Fact      string                  `json:"fact,omitempty"`
	Field     string                  `json:"field,omitempty"`
	Ancestors bool                    `json:"ancestors,omitempty"`
	PreferRef string                  `json:"preferRef,omitempty"`
	RefTitle  bool                    `json:"refTitle,omitempty"`
	Map       map[string]ChoiceOption `json:"map,omitempty"`
}

// ProjectGutters projects value cells without coupling the graph to a widget.
// Read each distinct path in batches across the outline, including shared
// prefixes. Counts deduplicate a record reachable by more than one path.
func (o Outline) ProjectGutters(rows []Record, columns []OutlineGutterColumn) (map[Ref][]ChoiceOption, error) {
	if len(rows) == 0 || len(columns) == 0 {
		return nil, nil
	}
	graph := gutterGraph{
		reader: rows[0].Reader(), paths: map[string]map[Ref][]Record{"": {}},
		ancestors: map[Ref][]Record{}, facts: map[Ref]Map{},
	}
	usesAncestors := slices.ContainsFunc(columns, func(column OutlineGutterColumn) bool {
		return slices.ContainsFunc(column.Sources, func(source OutlineGutterSource) bool { return source.Ancestors })
	})
	for _, record := range rows {
		graph.paths[""][record.Ref()] = []Record{record}
		if usesAncestors {
			ancestors := o.Ancestors(record)
			graph.ancestors[record.Ref()] = ancestors
			for _, ancestor := range ancestors {
				graph.paths[""][ancestor.Ref()] = []Record{ancestor}
			}
		}
	}
	for _, column := range columns {
		for _, source := range column.Sources {
			if err := graph.load(source.Path); err != nil {
				return nil, err
			}
		}
	}
	result := make(map[Ref][]ChoiceOption, len(rows))
	for _, record := range rows {
		cells := make([]ChoiceOption, len(columns))
		for i, column := range columns {
			cells[i] = graph.cell(record, column)
		}
		result[record.Ref()] = cells
	}
	return result, nil
}

type gutterGraph struct {
	reader    GraphReader
	paths     map[string]map[Ref][]Record
	ancestors map[Ref][]Record
	facts     map[Ref]Map
}

func (g gutterGraph) load(path []string) error {
	key := strings.Join(path, "\x00")
	if _, exists := g.paths[key]; exists || g.reader == nil {
		return nil
	}
	prefix, hop := path[:len(path)-1], path[len(path)-1]
	if err := g.load(prefix); err != nil {
		return err
	}
	from := g.paths[strings.Join(prefix, "\x00")]
	refs := map[Ref]bool{}
	var frontier []Ref
	for _, records := range from {
		for _, record := range records {
			if ref := record.Ref(); !refs[ref] {
				refs[ref] = true
				frontier = append(frontier, ref)
			}
		}
	}
	batch, err := ReadRelatedBatch(g.reader, frontier, []string{hop})
	if err != nil {
		return fmt.Errorf("outline gutter path %v: %w", path, err)
	}
	next := make(map[Ref][]Record, len(from))
	for origin, records := range from {
		seen := map[Ref]bool{}
		for _, record := range records {
			for _, related := range batch[record.Ref()][hop] {
				if ref := related.Ref(); !seen[ref] {
					seen[ref] = true
					next[origin] = append(next[origin], related.WithReader(g.reader))
				}
			}
		}
	}
	g.paths[key] = next
	return nil
}

func (g gutterGraph) cell(row Record, column OutlineGutterColumn) ChoiceOption {
	seen := map[Ref]bool{}
	for _, source := range column.Sources {
		path := g.paths[strings.Join(source.Path, "\x00")]
		candidates := path[row.Ref()]
		if source.Ancestors {
			candidates = slices.Clone(candidates)
			for _, ancestor := range g.ancestors[row.Ref()] {
				candidates = append(candidates, path[ancestor.Ref()]...)
			}
		}
		if prefer, ok := row.Field(source.PreferRef).AsRef(); ok {
			candidates = preferGutterRecord(candidates, prefer)
		}
		for _, candidate := range candidates {
			if !g.matches(source, candidate) {
				continue
			}
			if column.CountPrefix != "" {
				seen[candidate.Ref()] = true
				continue
			}
			if value := source.value(candidate, column.Tone); value.Label != "" {
				return value
			}
		}
	}
	if len(seen) > 0 {
		return ChoiceOption{Label: column.CountPrefix + strconv.Itoa(len(seen)), Tone: column.Tone}
	}
	return ChoiceOption{}
}

func preferGutterRecord(records []Record, ref Ref) []Record {
	if i := slices.IndexFunc(records, func(record Record) bool { return record.Ref() == ref }); i > 0 {
		return append([]Record{records[i]}, slices.Delete(slices.Clone(records), i, i+1)...)
	}
	return records
}

func (g gutterGraph) matches(source OutlineGutterSource, record Record) bool {
	for _, pred := range source.Where {
		if !pred.matches(record.Field(pred.Field)) {
			return false
		}
	}
	if source.Fact == "" {
		return true
	}
	facts, known := g.facts[record.Ref()]
	if !known {
		facts = record.BindingFacts()
		g.facts[record.Ref()] = facts
	}
	return Args(facts).Bool(source.Fact, false)
}

func (source OutlineGutterSource) value(record Record, tone string) ChoiceOption {
	field := record.Field(source.Field)
	if field.isEmpty() {
		return ChoiceOption{}
	}
	label := field.DisplayText()
	if source.Map != nil {
		return source.Map[label]
	}
	if source.RefTitle {
		if ref, ok := field.AsRef(); ok {
			label = ref.ID
			if record.Reader() != nil {
				if target, err := record.Reader().Load(ref); err == nil {
					label = target.Title()
				}
			}
		}
	}
	return ChoiceOption{Label: label, Tone: tone}
}
