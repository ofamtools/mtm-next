package values

import "slices"

// ShowSectionPlan holds the resolved DetailFields indices for one Show section.
type ShowSectionPlan struct {
	ID             string
	Title          string
	Kind           string
	FieldIndices   []int
	FocusRelations []string
}

// ShowDossierPlan partitions a record's DetailFields into visual dossier bands
// while guaranteeing every property appears exactly once (Law 1: zero hidden properties).
type ShowDossierPlan struct {
	Tailored      bool
	HeroTitle     int
	HeroSubtitles []int
	HeroBadges    []int
	HeroToggles   []int
	Sections      []ShowSectionPlan
	More          []int
	Unset         []int

	// Non-tailored fallback buckets when no ShowSpec is configured.
	FallbackToggles []int
	FallbackCore    []int
	FallbackRefs    []int
	FallbackMeta    []int
}

// ShowBand is a row-ordered run of property indices in the dossier.
type ShowBand struct {
	ID      string
	Title   string
	Indices []int
	Grid    bool
}

// Bands is the shared traversal and rendering order. A grid consumes its
// indices left-to-right, then top-to-bottom at every viewport width.
func (p ShowDossierPlan) Bands() []ShowBand {
	bands := make([]ShowBand, 0, len(p.Sections)+6)
	add := func(id, title string, indices []int, grid bool) {
		if len(indices) > 0 {
			bands = append(bands, ShowBand{ID: id, Title: title, Indices: indices, Grid: grid})
		}
	}
	if p.Tailored {
		if p.HeroTitle >= 0 {
			add("", "", []int{p.HeroTitle}, false)
		}
		add("", "", p.HeroSubtitles, false)
		add("", "", p.HeroBadges, false)
		add("chips", "", p.HeroToggles, true)
		for _, section := range p.Sections {
			add(section.ID, section.Title, section.FieldIndices, false)
		}
		add("more", "Additional Properties", p.More, false)
	} else {
		add("chips", "", p.FallbackToggles, true)
		add("core", "Core Fields", p.FallbackCore, false)
		add("refs", "References & Links", p.FallbackRefs, false)
		add("meta", "Metadata", p.FallbackMeta, false)
	}
	add("unset", "Unset Fields", p.Unset, false)
	return bands
}

func hasShowSpec(s ShowSpec) bool {
	return s.Hero.TitleField != "" ||
		len(s.Hero.SubtitleFields) > 0 ||
		len(s.Hero.BadgeFields) > 0 ||
		len(s.Hero.ToggleFields) > 0 ||
		len(s.Sections) > 0
}

// PlanShowDossier builds a deterministic visual layout plan over r.DetailFields().
// Every field index appears exactly once across the plan — zero omitted, zero duplicated.
func (r Record) PlanShowDossier() ShowDossierPlan {
	return r.planShowDossier(r.DetailFields())
}

func (r Record) showFieldOrder(fields []Field, geometry string) []int {
	order := make([]int, 0, len(fields))
	if geometry == "dossier" {
		for _, band := range r.planShowDossier(fields).Bands() {
			order = append(order, band.Indices...)
		}
		return order
	}
	for i := range fields {
		order = append(order, i)
	}
	return order
}

func (r Record) planShowDossier(fields []Field) ShowDossierPlan {
	schema := r.Schema()
	plan := ShowDossierPlan{HeroTitle: -1}

	if schema.Presentation == nil || !hasShowSpec(schema.Presentation.Show) {
		for i, f := range fields {
			switch {
			case f.IsToggle():
				plan.FallbackToggles = append(plan.FallbackToggles, i)
			case f.IsUnset():
				plan.Unset = append(plan.Unset, i)
			case f.Section() == "References & Links":
				plan.FallbackRefs = append(plan.FallbackRefs, i)
			case f.Section() == "Metadata":
				plan.FallbackMeta = append(plan.FallbackMeta, i)
			default:
				plan.FallbackCore = append(plan.FallbackCore, i)
			}
		}
		return plan
	}

	plan.Tailored = true
	spec := schema.Presentation.Show
	byName := make(map[string]int, len(fields))
	for i, f := range fields {
		if _, exists := byName[f.Name]; !exists {
			byName[f.Name] = i
		}
	}
	claimed := make([]bool, len(fields))
	claim := func(name string, allowUnset bool) (int, bool) {
		idx, ok := byName[name]
		if !ok || claimed[idx] {
			return -1, false
		}
		if !allowUnset && fields[idx].IsUnset() {
			return -1, false
		}
		claimed[idx] = true
		return idx, true
	}

	titleField := spec.Hero.TitleField
	if titleField == "" {
		titleField = schema.SummaryField
	}
	if titleField != "" {
		if idx, ok := claim(titleField, false); ok {
			plan.HeroTitle = idx
		}
	}

	for _, name := range spec.Hero.SubtitleFields {
		if idx, ok := claim(name, false); ok {
			plan.HeroSubtitles = append(plan.HeroSubtitles, idx)
		}
	}

	for _, name := range spec.Hero.BadgeFields {
		if slices.Contains(spec.Hero.ToggleFields, name) {
			continue
		}
		if idx, ok := claim(name, false); ok {
			plan.HeroBadges = append(plan.HeroBadges, idx)
		}
	}

	// Claim all declared hero toggles AND any remaining boolean/toggle fields
	// into the uniform HeroToggles grid so every toggle badge aligns consistently.
	for _, name := range spec.Hero.ToggleFields {
		if idx, ok := claim(name, true); ok {
			plan.HeroToggles = append(plan.HeroToggles, idx)
		}
	}
	for i, f := range fields {
		if !claimed[i] && f.IsToggle() {
			claimed[i] = true
			plan.HeroToggles = append(plan.HeroToggles, i)
		}
	}

	for _, sec := range spec.Sections {
		sp := ShowSectionPlan{
			ID:             sec.ID,
			Title:          sec.Title,
			Kind:           sec.Kind,
			FocusRelations: slices.Clone(sec.FocusRelations),
		}
		for _, name := range sec.Fields {
			if idx, ok := claim(name, false); ok {
				sp.FieldIndices = append(sp.FieldIndices, idx)
			}
		}
		if len(sp.FieldIndices) > 0 {
			plan.Sections = append(plan.Sections, sp)
		}
	}

	for i, f := range fields {
		if claimed[i] {
			continue
		}
		if f.IsUnset() {
			plan.Unset = append(plan.Unset, i)
		} else {
			plan.More = append(plan.More, i)
		}
	}
	return plan
}
