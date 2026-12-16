package values

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
)

// CardFaceSpec declaratively configures one named face/page of a multi-page
// card (e.g. "Back", "Details", "Relations"). Every face keeps the card's
// constant anchor header (title/name + noun icon/color + page indicator).
type CardFaceSpec struct {
	ID     string   `json:"id,omitempty"`
	Label  string   `json:"label,omitempty"`
	Fields []string `json:"fields,omitempty"`
	Kind   string   `json:"kind,omitempty"`
}

// Clone returns an independent copy of CardFaceSpec.
func (f CardFaceSpec) Clone() CardFaceSpec {
	f.Fields = slices.Clone(f.Fields)
	return f
}

// CardSpec declaratively configures how a noun renders inside card collections.
// Color and BgColor accept named theme palette roles (e.g. "noun.task",
// "noun.task.bg"), direct hex colors ("#RRGGBB"), or ANSI-256 indices ("0".."255").
type CardSpec struct {
	Icon           string         `json:"icon,omitempty"`
	Color          string         `json:"color,omitempty"`
	BgColor        string         `json:"bgColor,omitempty"`
	AccentTone     string         `json:"accentTone,omitempty"`
	EyebrowFields  []string       `json:"eyebrowFields,omitempty"`
	SubtitleField  string         `json:"subtitleField,omitempty"`
	PreviewField   string         `json:"previewField,omitempty"`
	MetaFields     []string       `json:"metaFields,omitempty"`
	ToggleFields   []string       `json:"toggleFields,omitempty"`
	RelationBadges []string       `json:"relationBadges,omitempty"`
	Faces          []CardFaceSpec `json:"faces,omitempty"`
}

// EffectiveColor returns the card's primary color token: Color when declared,
// falling back to AccentTone.
func (c CardSpec) EffectiveColor() string {
	if c.Color != "" {
		return c.Color
	}
	return c.AccentTone
}

// Clone returns an independent copy of CardSpec.
func (c CardSpec) Clone() CardSpec {
	c.EyebrowFields = slices.Clone(c.EyebrowFields)
	c.MetaFields = slices.Clone(c.MetaFields)
	c.ToggleFields = slices.Clone(c.ToggleFields)
	c.RelationBadges = slices.Clone(c.RelationBadges)
	if c.Faces != nil {
		faces := make([]CardFaceSpec, len(c.Faces))
		for i, face := range c.Faces {
			faces[i] = face.Clone()
		}
		c.Faces = faces
	}
	return c
}

// ShowHeroSpec declaratively configures the top hero cues of a noun Show page.
// Show still displays every property on the record; hero cues only enhance
// visual hierarchy and scan speed.
type ShowHeroSpec struct {
	TitleField     string   `json:"titleField,omitempty"`
	SubtitleFields []string `json:"subtitleFields,omitempty"`
	BadgeFields    []string `json:"badgeFields,omitempty"`
	ToggleFields   []string `json:"toggleFields,omitempty"`
}

// Clone returns an independent copy of ShowHeroSpec.
func (h ShowHeroSpec) Clone() ShowHeroSpec {
	h.SubtitleFields = slices.Clone(h.SubtitleFields)
	h.BadgeFields = slices.Clone(h.BadgeFields)
	h.ToggleFields = slices.Clone(h.ToggleFields)
	return h
}

// ShowSectionSpec declaratively configures one visual section of a noun Show page.
type ShowSectionSpec struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Kind           string   `json:"kind"`
	Fields         []string `json:"fields,omitempty"`
	FocusRelations []string `json:"focusRelations,omitempty"`
}

// Clone returns an independent copy of ShowSectionSpec.
func (s ShowSectionSpec) Clone() ShowSectionSpec {
	s.Fields = slices.Clone(s.Fields)
	s.FocusRelations = slices.Clone(s.FocusRelations)
	return s
}

// ShowSpec declaratively describes a noun's Show presentation cues.
type ShowSpec struct {
	Hero     ShowHeroSpec      `json:"hero,omitempty"`
	Sections []ShowSectionSpec `json:"sections,omitempty"`
}

// Clone returns an independent copy of ShowSpec.
func (s ShowSpec) Clone() ShowSpec {
	s.Hero = s.Hero.Clone()
	if s.Sections != nil {
		sections := make([]ShowSectionSpec, len(s.Sections))
		for i, sec := range s.Sections {
			sections[i] = sec.Clone()
		}
		s.Sections = sections
	}
	return s
}

// StatusBadgeSpec projects a field value or a related-record count onto a badge.
type StatusBadgeSpec struct {
	Field           string              `json:"field,omitempty"`
	Prefix          string              `json:"prefix,omitempty"`
	WhenPresent     string              `json:"whenPresent,omitempty"`
	SkipValues      []string            `json:"skipValues,omitempty"`
	Tone            string              `json:"tone,omitempty"`
	ToneMap         map[string]string   `json:"toneMap,omitempty"`
	RelatedKind     string              `json:"relatedKind,omitempty"`
	RelatedRelation string              `json:"relatedRelation,omitempty"`
	RelatedWhere    []PropertyPredicate `json:"relatedWhere,omitempty"`
	CountPrefix     string              `json:"countPrefix,omitempty"`
	Setting         string              `json:"setting,omitempty"`
}

// StatusBadge is the label and theme tone of a projected badge.
type StatusBadge struct {
	Label string
	Tone  string
}

// NounPresentation holds declarative presentation specs for one noun kind.
type NounPresentation struct {
	Card             CardSpec          `json:"card,omitempty"`
	Show             ShowSpec          `json:"show,omitempty"`
	StatusField      string            `json:"statusField,omitempty"`
	StatusGlyphs     map[string]string `json:"statusGlyphs,omitempty"`
	StatusTonePrefix string            `json:"statusTonePrefix,omitempty"`
	StatusBadges     []StatusBadgeSpec `json:"statusBadges,omitempty"`
}

// Clone returns a deep copy of NounPresentation (nil when p is nil).
func (p *NounPresentation) Clone() *NounPresentation {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Card = p.Card.Clone()
	cp.Show = p.Show.Clone()
	cp.StatusGlyphs = maps.Clone(p.StatusGlyphs)
	cp.StatusBadges = slices.Clone(p.StatusBadges)
	for i := range cp.StatusBadges {
		spec := &cp.StatusBadges[i]
		spec.SkipValues = slices.Clone(spec.SkipValues)
		spec.ToneMap = maps.Clone(spec.ToneMap)
		spec.RelatedWhere = slices.Clone(spec.RelatedWhere)
	}
	return &cp
}

// HasRelatedStatusBadges reports whether any declared badge reads related records.
func (p *NounPresentation) HasRelatedStatusBadges() bool {
	if p == nil {
		return false
	}
	for _, spec := range p.StatusBadges {
		if spec.Field == "" && (spec.RelatedRelation != "" || spec.RelatedKind != "") {
			return true
		}
	}
	return false
}

// StatusBadgeSettings returns the distinct per-badge setting keys declared on p.
func (p *NounPresentation) StatusBadgeSettings() []string {
	if p == nil {
		return nil
	}
	var keys []string
	for _, spec := range p.StatusBadges {
		if spec.Setting != "" && !slices.Contains(keys, spec.Setting) {
			keys = append(keys, spec.Setting)
		}
	}
	return keys
}

// StatusBadgeRelatedKinds returns the distinct noun kinds consulted by related
// status badges on p (used to subscribe projection caches to graph changes).
func (p *NounPresentation) StatusBadgeRelatedKinds() []string {
	if p == nil {
		return nil
	}
	var kinds []string
	for _, spec := range p.StatusBadges {
		if spec.Field != "" {
			continue
		}
		if spec.RelatedKind != "" && !slices.Contains(kinds, spec.RelatedKind) {
			kinds = append(kinds, spec.RelatedKind)
		}
	}
	return kinds
}

// ProjectStatusBadges evaluates the configured badges in declaration order.
func (p *NounPresentation) ProjectStatusBadges(rec Record, reader GraphReader, settings SettingsReader) []StatusBadge {
	if p == nil {
		return nil
	}
	if reader == nil {
		reader = rec.Reader()
	}
	return p.projectStatusBadges(rec, settings, func(hop string) []Record {
		if reader == nil || hop == "" {
			return nil
		}
		related, err := reader.Related(rec.Ref(), hop)
		if err != nil {
			return nil
		}
		return related
	})
}

// ProjectStatusBadgesBatch evaluates StatusBadges across every record in rows,
// reading any related hops in a single batched pass per distinct reader.
func ProjectStatusBadgesBatch(rows []Record, reader GraphReader, settings SettingsReader) map[Ref][]StatusBadge {
	if len(rows) == 0 {
		return nil
	}
	var refs []Ref
	var hops []string
	seenRef := map[Ref]bool{}
	activeReader := reader
	for _, rec := range rows {
		p := rec.Schema().Presentation
		if p == nil || len(p.StatusBadges) == 0 {
			continue
		}
		if activeReader == nil {
			activeReader = rec.Reader()
		}
		for _, spec := range p.StatusBadges {
			if spec.Setting != "" && settings != nil && !settings.Bool(spec.Setting, true) {
				continue
			}
			if spec.Field != "" {
				continue
			}
			hop := cmp.Or(spec.RelatedRelation, spec.RelatedKind)
			if hop == "" {
				continue
			}
			if !seenRef[rec.Ref()] {
				seenRef[rec.Ref()] = true
				refs = append(refs, rec.Ref())
			}
			if !slices.Contains(hops, hop) {
				hops = append(hops, hop)
			}
		}
	}
	var batch map[Ref]map[string][]Record
	if activeReader != nil && len(refs) > 0 && len(hops) > 0 {
		batch, _ = ReadRelatedBatch(activeReader, refs, hops)
	}
	out := make(map[Ref][]StatusBadge, len(rows))
	for _, rec := range rows {
		p := rec.Schema().Presentation
		if p == nil || len(p.StatusBadges) == 0 {
			continue
		}
		ref := rec.Ref()
		badges := p.projectStatusBadges(rec, settings, func(hop string) []Record {
			if batch != nil {
				return batch[ref][hop]
			}
			r := activeReader
			if r == nil {
				r = rec.Reader()
			}
			if r == nil || hop == "" {
				return nil
			}
			related, err := r.Related(ref, hop)
			if err != nil {
				return nil
			}
			return related
		})
		if len(badges) > 0 {
			out[ref] = badges
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p *NounPresentation) projectStatusBadges(rec Record, settings SettingsReader, related func(hop string) []Record) []StatusBadge {
	var badges []StatusBadge
	for _, spec := range p.StatusBadges {
		if spec.Setting != "" && settings != nil && !settings.Bool(spec.Setting, true) {
			continue
		}
		if spec.Field != "" {
			val := rec.Field(spec.Field).DisplayText()
			if val == "" {
				continue
			}
			if spec.WhenPresent != "" {
				badges = append(badges, StatusBadge{Label: spec.WhenPresent, Tone: spec.Tone})
			} else if !slices.Contains(spec.SkipValues, val) {
				badges = append(badges, StatusBadge{Label: spec.Prefix + val, Tone: cmp.Or(spec.ToneMap[val], spec.Tone)})
			}
		} else if count := spec.countRelatedFrom(related(cmp.Or(spec.RelatedRelation, spec.RelatedKind))); count > 0 {
			badges = append(badges, StatusBadge{Label: spec.CountPrefix + strconv.Itoa(count), Tone: spec.Tone})
		}
	}
	return badges
}

func (spec StatusBadgeSpec) countRelatedFrom(related []Record) int {
	if len(related) == 0 {
		return 0
	}
	matches := FilterSpec{predicates: spec.RelatedWhere}.matcher()
	count := 0
	for _, candidate := range related {
		if (spec.RelatedKind == "" || candidate.Ref().Kind == spec.RelatedKind) && matches(candidate) {
			count++
		}
	}
	return count
}

// Clone returns a deep copy of Schema, including its NounPresentation.
func (s Schema) Clone() Schema {
	s.SummaryFields = slices.Clone(s.SummaryFields)
	s.DefaultColumns = slices.Clone(s.DefaultColumns)
	if s.Fields != nil {
		fields := make([]Field, len(s.Fields))
		for i, f := range s.Fields {
			fields[i] = f.clone()
		}
		s.Fields = fields
	}
	s.Refs = slices.Clone(s.Refs)
	if s.Paths != nil {
		paths := make(map[string][]string, len(s.Paths))
		for k, v := range s.Paths {
			paths[k] = slices.Clone(v)
		}
		s.Paths = paths
	}
	s.Presentation = s.Presentation.Clone()
	return s
}

// WithPresentation returns a copy of r whose schema carries p.
func (r Record) WithPresentation(p *NounPresentation) Record {
	if p == nil {
		return r
	}
	r.schema.Presentation = p
	return r
}

// WithPresentations attaches declarative NounPresentations to records in s
// that do not already carry one, without disturbing pagination or metadata.
func (s RecordSet) WithPresentations(lookup func(kind string) *NounPresentation) RecordSet {
	if lookup == nil {
		return s
	}
	var items []Record
	for i, rec := range s.items {
		if rec.schema.Presentation != nil {
			continue
		}
		if p := lookup(rec.Kind()); p != nil {
			if items == nil {
				items = slices.Clone(s.items)
			}
			items[i] = rec.WithPresentation(p)
		}
	}
	if items != nil {
		s.items = items
	}
	var all []Record
	for i, rec := range s.allItems {
		if rec.schema.Presentation != nil {
			continue
		}
		if p := lookup(rec.Kind()); p != nil {
			if all == nil {
				all = slices.Clone(s.allItems)
			}
			all[i] = rec.WithPresentation(p)
		}
	}
	if all != nil {
		s.allItems = all
	}
	return s
}
