package values

import (
	"cmp"
	"encoding/json"
	"slices"
	"unicode"
	"unicode/utf8"
)

// Dot-rows defaults: the strip caps and the glyph a record without a
// one-cell schema icon draws.
const (
	dotRowsDefaultMax   = 12
	dotRowsFallbackDot  = "•"
	dotRowsDefaultTone  = "accent"
	dotRowsDefaultField = "stepStatus"
)

// DotRowsConfig is the data a dot-rows view and its region share: which
// records a row's dots are. All of it is view params ("dotRows"), so a page
// picks the kinds and the phase strip without code.
type DotRowsConfig struct {
	// Kinds are one-hop relations (kind or relation names) whose records are
	// the row's associated dots, in this order. A row never draws its own
	// kind.
	Kinds []string `json:"kinds,omitempty"`
	// Where keeps only associated records every predicate matches.
	Where []PropertyPredicate `json:"where,omitempty"`
	// Max caps the associated dots of one row. Zero means 12.
	Max int `json:"max,omitempty"`
	// Phases draws the stage strip of the row's pipeline run on its own
	// line; nil (or Enabled false) draws none.
	Phases *DotPhases `json:"phases,omitempty"`
}

// DotPhases is the stage strip of a row's pipeline run: the run is the row
// itself when the row is of RunKind, else its newest related run. Each step
// of the run is a dot laid out by the run's universe list, exactly as a
// gutter dots column lays it out.
type DotPhases struct {
	Enabled  *bool  `json:"enabled,omitempty"`
	RunKind  string `json:"runKind"`
	StepKind string `json:"stepKind"`
	// Field is the step property whose schema choice gives the dot.
	Field string `json:"field,omitempty"`
	WorkDots
}

// On reports whether the phase strip draws.
func (p *DotPhases) On() bool {
	return p != nil && p.RunKind != "" && p.StepKind != "" && (p.Enabled == nil || *p.Enabled)
}

// Dot is one focusable one-cell glyph: a real record, the glyph and tone its
// noun schema gives it, and its title.
type Dot struct {
	Ref   Ref    `json:"ref"`
	Glyph string `json:"glyph"`
	Tone  string `json:"tone,omitempty"`
	Label string `json:"label,omitempty"`
	// Phase marks a dot of the pipeline strip; Pending one whose stage has no
	// step yet (its Ref is the run).
	Phase   bool `json:"phase,omitempty"`
	Pending bool `json:"pending,omitempty"`
}

// DotRow is a row's dots: its phase strip (empty when it has no pipeline)
// and its associated records.
type DotRow struct {
	Row     Ref   `json:"row"`
	Phases  []Dot `json:"phases,omitempty"`
	Related []Dot `json:"related,omitempty"`
}

// Dots lists every focusable dot of the row in focus order: phases, then
// associated records.
func (d DotRow) Dots() []Dot { return append(slices.Clone(d.Phases), d.Related...) }

// DecodeDotRowsConfig reads the "dotRows" view param; a "showPhases" view
// param (a setting, through viewParamSettings) switches the phase strip.
func DecodeDotRowsConfig(params Map) (DotRowsConfig, bool) {
	raw, ok := params["dotRows"]
	if !ok || raw == nil {
		return DotRowsConfig{}, false
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return DotRowsConfig{}, false
	}
	var cfg DotRowsConfig
	if err := json.Unmarshal(encoded, &cfg); err != nil {
		return DotRowsConfig{}, false
	}
	if show, set := params["showPhases"].(bool); set && cfg.Phases != nil {
		phases := *cfg.Phases
		phases.Enabled = &show
		cfg.Phases = &phases
	}
	return cfg, true
}

// ProjectDotRows reads every row's dots in batches: one related read per
// kind across all rows, then one for the runs' steps.
func ProjectDotRows(rows []Record, cfg DotRowsConfig) (map[Ref]DotRow, error) {
	out := make(map[Ref]DotRow, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	reader := rows[0].Reader()
	refs := make([]Ref, len(rows))
	for i, row := range rows {
		refs[i] = row.Ref()
		out[row.Ref()] = DotRow{Row: row.Ref()}
	}
	if reader == nil {
		return out, nil
	}
	hops := slices.Clone(cfg.Kinds)
	if cfg.Phases.On() && !slices.Contains(hops, cfg.Phases.RunKind) {
		hops = append(hops, cfg.Phases.RunKind)
	}
	related, err := ReadRelatedBatch(reader, refs, hops)
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(cfg.Max, dotRowsDefaultMax)
	for _, row := range rows {
		dots := out[row.Ref()]
		seen := map[Ref]bool{row.Ref(): true}
		for _, hop := range cfg.Kinds {
			for _, rec := range related[row.Ref()][hop] {
				if len(dots.Related) >= limit {
					break
				}
				if rec.Kind() == row.Kind() || seen[rec.Ref()] || !matchesAll(cfg.Where, rec) {
					continue
				}
				seen[rec.Ref()] = true
				dots.Related = append(dots.Related, recordDot(rec.WithReader(reader)))
			}
		}
		out[row.Ref()] = dots
	}
	if cfg.Phases.On() {
		if err := projectPhaseDots(rows, related, *cfg.Phases, reader, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func projectPhaseDots(rows []Record, related map[Ref]map[string][]Record, phases DotPhases, reader GraphReader, out map[Ref]DotRow) error {
	runs := map[Ref]Record{}
	var runRefs []Ref
	for _, row := range rows {
		run, ok := row, row.Kind() == phases.RunKind
		if !ok {
			run, ok = newestRecord(related[row.Ref()][phases.RunKind])
		}
		if !ok {
			continue
		}
		runs[row.Ref()] = run.WithReader(reader)
		runRefs = append(runRefs, run.Ref())
	}
	if len(runRefs) == 0 {
		return nil
	}
	steps, err := ReadRelatedBatch(reader, runRefs, []string{phases.StepKind})
	if err != nil {
		return err
	}
	column := OutlineGutterColumn{WorkDots: phases.WorkDots, Sources: []OutlineGutterSource{{Field: cmp.Or(phases.Field, dotRowsDefaultField)}}}
	column.Max = cmp.Or(column.Max, -1)
	for _, row := range rows {
		run, ok := runs[row.Ref()]
		if !ok {
			continue
		}
		var matches []gutterMatch
		for _, step := range steps[run.Ref()][phases.StepKind] {
			matches = append(matches, gutterMatch{record: step.WithReader(reader), source: column.Sources[0]})
		}
		dots := out[row.Ref()]
		for _, d := range column.strip(run, matches) {
			dot := Dot{Ref: d.match.record.Ref(), Glyph: oneCellGlyph(d.mark.Label), Tone: d.mark.Tone, Phase: true}
			if dot.Ref.IsZero() {
				dot.Ref, dot.Pending, dot.Label = run.Ref(), true, d.mark.Value
			} else {
				dot.Label = cmp.Or(d.match.record.Field("stageSlug").DisplayText(), d.match.record.HumanTitle())
			}
			dots.Phases = append(dots.Phases, dot)
		}
		out[row.Ref()] = dots
	}
	return nil
}

// recordDot gives a record its schema's glyph: the icon and tone of its
// status choice when it has one, else the noun's own icon.
func recordDot(rec Record) Dot {
	dot := Dot{Ref: rec.Ref(), Label: rec.HumanTitle(), Glyph: oneCellGlyph(rec.Schema().Icon), Tone: dotRowsDefaultTone}
	if field, ok := recordStatusField(rec); ok {
		if choice, chosen := field.Choice(); chosen {
			if choice.Icon != "" {
				dot.Glyph = oneCellGlyph(choice.Icon)
			}
			dot.Tone = cmp.Or(choice.Tone, field.Tone, dot.Tone)
		}
	}
	return dot
}

// newestRecord picks the record created last (by createdAt, then position).
func newestRecord(records []Record) (Record, bool) {
	if len(records) == 0 {
		return Record{}, false
	}
	best := records[0]
	for _, rec := range records[1:] {
		if compareFieldValues(rec.Field("createdAt"), best.Field("createdAt")) >= 0 {
			best = rec
		}
	}
	return best, true
}

func matchesAll(preds []PropertyPredicate, rec Record) bool {
	for _, pred := range preds {
		if !pred.matches(rec.Field(pred.Field)) {
			return false
		}
	}
	return true
}

// oneCellGlyph keeps a glyph that fills exactly one terminal cell, or the
// first such rune of a longer label, or a bullet.
func oneCellGlyph(label string) string {
	for _, r := range label {
		if narrowRune(r) {
			return string(r)
		}
	}
	return dotRowsFallbackDot
}

func narrowRune(r rune) bool {
	if r == utf8.RuneError || unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Mn, r) || r == 0xFE0F {
		return false
	}
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFF00 && r <= 0xFF60, r >= 0x1F000:
		return false
	}
	return true
}

// StatusField is the property that states the record's status, if any.
func (r Record) StatusField() (Field, bool) { return recordStatusField(r) }
