package values

import "slices"

// CardSpec declaratively controls how a noun renders inside collection cards.
type CardSpec struct {
	Icon           string   `json:"icon,omitempty"`
	AccentTone     string   `json:"accentTone,omitempty"`
	EyebrowFields  []string `json:"eyebrowFields,omitempty"`
	SubtitleField  string   `json:"subtitleField,omitempty"`
	PreviewField   string   `json:"previewField,omitempty"`
	MetaFields     []string `json:"metaFields,omitempty"`
	ToggleFields   []string `json:"toggleFields,omitempty"`
	RelationBadges []string `json:"relationBadges,omitempty"`
}

// Clone returns an independent copy of CardSpec.
func (c CardSpec) Clone() CardSpec {
	c.EyebrowFields = slices.Clone(c.EyebrowFields)
	c.MetaFields = slices.Clone(c.MetaFields)
	c.ToggleFields = slices.Clone(c.ToggleFields)
	c.RelationBadges = slices.Clone(c.RelationBadges)
	return c
}

// ShowHeroSpec declaratively configures the top hero band of a noun Show page.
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

// ShowSectionSpec declaratively configures one body section of a noun Show page.
// Kind is one of "prose", "card-grid", "badges", or "relation-graph".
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

// ShowSpec declaratively describes a noun's Show layout (hero + ordered sections).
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

// NounPresentation holds declarative Card and Show presentation specs for one noun kind.
type NounPresentation struct {
	Card CardSpec `json:"card,omitempty"`
	Show ShowSpec `json:"show,omitempty"`
}

// Clone returns a deep copy of NounPresentation (nil when p is nil).
func (p *NounPresentation) Clone() *NounPresentation {
	if p == nil {
		return nil
	}
	cp := NounPresentation{
		Card: p.Card.Clone(),
		Show: p.Show.Clone(),
	}
	return &cp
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

// WithRelationCounts attaches precomputed relation count badges onto a Nav.
func (n Nav) WithRelationCounts(counts map[Ref][]ChoiceOption) Nav {
	if len(counts) == 0 {
		n.relationCounts = nil
		return n
	}
	next := make(map[Ref][]ChoiceOption, len(counts))
	for ref, list := range counts {
		next[ref] = slices.Clone(list)
	}
	n.relationCounts = next
	return n
}
