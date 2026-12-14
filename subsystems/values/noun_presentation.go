package values

import (
	"maps"
	"slices"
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

// NounPresentation holds declarative Card and Show presentation specs for one noun kind.
type NounPresentation struct {
	Card             CardSpec          `json:"card,omitempty"`
	Show             ShowSpec          `json:"show,omitempty"`
	StatusField      string            `json:"statusField,omitempty"`
	StatusGlyphs     map[string]string `json:"statusGlyphs,omitempty"`
	StatusTonePrefix string            `json:"statusTonePrefix,omitempty"`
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
