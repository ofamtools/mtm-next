package values

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// OutlineGutterColumn describes a fixed-width row cell. Present picks how the
// matches across Sources show (see work_dots.go): "first" (the default) is the
// first source that supplies a value, "count" (the default when CountPrefix
// is set) the number of distinct matches, "dots" one glyph per match and
// "parts" toned numeric segments summed over the matches.
type OutlineGutterColumn struct {
	Width       int                   `json:"width"`
	Tone        string                `json:"tone,omitempty"`
	CountPrefix string                `json:"countPrefix,omitempty"`
	Sources     []OutlineGutterSource `json:"sources"`
	// Enabled false drops the column from the row; nil keeps it.
	Enabled *bool `json:"enabled,omitempty"`
	// CollapseEmpty drops the column when it is empty on every row, so a
	// tree without matches does not reserve its width.
	CollapseEmpty bool `json:"collapseEmpty,omitempty"`
	// Side places the column in the left gutter ("" or "left") or right-aligned
	// row metadata ("right").
	Side string `json:"side,omitempty"`
	WorkDots
}

// OutlineGutterSource selects properties from the row, its outline ancestors,
// or a graph path. Maps give known property values their glyph and theme tone.
type OutlineGutterSource struct {
	Path        []string                `json:"path,omitempty"`
	Where       []PropertyPredicate     `json:"where,omitempty"`
	Fact        string                  `json:"fact,omitempty"`
	Field       string                  `json:"field,omitempty"`
	Ancestors   bool                    `json:"ancestors,omitempty"`
	PreferRef   string                  `json:"preferRef,omitempty"`
	RefTitle    bool                    `json:"refTitle,omitempty"`
	Map         map[string]ChoiceOption `json:"map,omitempty"`
	Tone        string                  `json:"tone,omitempty"`
	CountPrefix string                  `json:"countPrefix,omitempty"`
	WhenAny     *ChoiceOption           `json:"whenAny,omitempty"`
}

// ProjectGutters projects value cells without coupling the graph to a widget.
// Read each distinct path in batches across the outline, including shared
// prefixes. Counts and dots deduplicate a record reachable by more than one
// path. Each column yields toned runs: one for first and count, several for
// dots and parts.
func (o Outline) ProjectGutters(rows []Record, columns []OutlineGutterColumn) (map[Ref][][]ChoiceOption, error) {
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
	result := make(map[Ref][][]ChoiceOption, len(rows))
	for _, record := range rows {
		cells := make([][]ChoiceOption, len(columns))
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

func (g gutterGraph) cell(row Record, column OutlineGutterColumn) []ChoiceOption {
	present := column.presentation()
	if present == GutterPresentComposite {
		return g.composite(row, column)
	}
	matches := g.matched(row, column, present != GutterPresentFirst)
	switch present {
	case GutterPresentCount:
		if len(matches) == 0 {
			return nil
		}
		return []ChoiceOption{{Label: column.CountPrefix + strconv.Itoa(len(matches)), Tone: column.Tone}}
	case GutterPresentDots:
		return column.dots(row, matches)
	case GutterPresentParts:
		return column.parts(matches)
	}
	for _, match := range matches {
		if value := match.source.value(match.record, column.Tone); value.Label != "" {
			return []ChoiceOption{value}
		}
	}
	return nil
}

// composite evaluates each source independently and concatenates their non-empty
// toned runs in declaration order (e.g. an unread dot + symbol + active count).
func (g gutterGraph) composite(row Record, column OutlineGutterColumn) []ChoiceOption {
	separator := ""
	if column.Separator != nil {
		separator = *column.Separator
	}
	var out []ChoiceOption
	for _, source := range column.Sources {
		matches := g.matchedSource(row, source, true, nil)
		if len(matches) == 0 {
			continue
		}
		run := source.compositeRun(matches, column.Tone)
		if run.Label == "" {
			continue
		}
		if len(out) > 0 && separator != "" {
			out = append(out, ChoiceOption{Label: separator, Tone: column.Tone})
		}
		out = append(out, run)
	}
	return out
}

func (source OutlineGutterSource) compositeRun(matches []Record, fallbackTone string) ChoiceOption {
	tone := cmp.Or(source.Tone, fallbackTone)
	if source.WhenAny != nil {
		return ChoiceOption{Label: source.WhenAny.Label, Tone: cmp.Or(source.WhenAny.Tone, tone)}
	}
	if source.CountPrefix != "" {
		return ChoiceOption{Label: source.CountPrefix + strconv.Itoa(len(matches)), Tone: tone}
	}
	if source.Field == "" && source.Map != nil {
		if mark, ok := source.Map["*"]; ok {
			return ChoiceOption{Label: mark.Label, Tone: cmp.Or(mark.Tone, tone)}
		}
	}
	if source.Field != "" {
		for _, rec := range matches {
			if value := source.value(rec, tone); value.Label != "" {
				return value
			}
		}
	}
	return ChoiceOption{}
}

// gutterMatch is one record a column source matched, with that source.
type gutterMatch struct {
	record Record
	source OutlineGutterSource
}

// matched lists the records the column's sources match for row, in source
// order. With distinct, a record reachable through several sources or paths
// counts once; without it each source tries the record for its own field.
func (g gutterGraph) matched(row Record, column OutlineGutterColumn, distinct bool) []gutterMatch {
	seen := map[Ref]bool{}
	var out []gutterMatch
	for _, source := range column.Sources {
		for _, candidate := range g.matchedSource(row, source, distinct, seen) {
			out = append(out, gutterMatch{record: candidate, source: source})
		}
	}
	return out
}

func (g gutterGraph) matchedSource(row Record, source OutlineGutterSource, distinct bool, seen map[Ref]bool) []Record {
	if seen == nil {
		seen = map[Ref]bool{}
	}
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
	var out []Record
	for _, candidate := range candidates {
		if (distinct && seen[candidate.Ref()]) || !g.matches(source, candidate) {
			continue
		}
		seen[candidate.Ref()] = true
		out = append(out, candidate)
	}
	return out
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
