package values

import "slices"

// ShowSectionPlan holds the resolved field indices for one declarative Show section.
type ShowSectionPlan struct {
	ID             string
	Title          string
	Kind           string
	FieldIndices   []int
	FocusRelations []string
}

// ShowDossierPlan partitions a record's DetailFields into visual dossier bands
// so both UI rendering and keyboard traversal follow the exact same order
// while preserving every property (Law 1).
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
	FallbackTitles  []int
	FallbackMeta    []int
	FallbackContent []int
	FallbackShort   []int
}

func hasShowSpec(s ShowSpec) bool {
	return s.Hero.TitleField != "" ||
		len(s.Hero.SubtitleFields) > 0 ||
		len(s.Hero.BadgeFields) > 0 ||
		len(s.Hero.ToggleFields) > 0 ||
		len(s.Sections) > 0
}

// PlanShowDossier builds a deterministic visual layout plan over r.DetailFields().
// Every field index appears in Order() exactly once — zero omitted, zero duplicated.
func (r Record) PlanShowDossier() ShowDossierPlan {
	fields := r.DetailFields()
	schema := r.Schema()
	plan := ShowDossierPlan{HeroTitle: -1}

	if schema.Presentation == nil || !hasShowSpec(schema.Presentation.Show) {
		for i, f := range fields {
			switch f.PropertyGroup(schema) {
			case PropertyTitle:
				plan.FallbackTitles = append(plan.FallbackTitles, i)
			case PropertyMetadata:
				plan.FallbackMeta = append(plan.FallbackMeta, i)
			case PropertyContent:
				plan.FallbackContent = append(plan.FallbackContent, i)
			case PropertyUnset:
				plan.Unset = append(plan.Unset, i)
			default:
				plan.FallbackShort = append(plan.FallbackShort, i)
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
	claimPopulated := func(name string) (int, bool) {
		idx, ok := byName[name]
		if !ok || claimed[idx] || fields[idx].IsUnset() {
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
		if idx, ok := claimPopulated(titleField); ok {
			plan.HeroTitle = idx
		}
	}

	for _, name := range spec.Hero.SubtitleFields {
		if idx, ok := claimPopulated(name); ok {
			plan.HeroSubtitles = append(plan.HeroSubtitles, idx)
		}
	}

	for _, name := range spec.Hero.BadgeFields {
		if slices.Contains(spec.Hero.ToggleFields, name) {
			continue
		}
		if idx, ok := claimPopulated(name); ok {
			plan.HeroBadges = append(plan.HeroBadges, idx)
		}
	}

	for _, name := range spec.Hero.ToggleFields {
		if idx, ok := claimPopulated(name); ok {
			plan.HeroToggles = append(plan.HeroToggles, idx)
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
			if idx, ok := claimPopulated(name); ok {
				sp.FieldIndices = append(sp.FieldIndices, idx)
			}
		}
		if sec.Kind == "relation-graph" || len(sp.FieldIndices) > 0 {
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

// Order returns the visual top-to-bottom traversal indices into DetailFields().
func (p ShowDossierPlan) Order() []int {
	if !p.Tailored {
		total := len(p.FallbackTitles) + len(p.FallbackMeta) + len(p.FallbackContent) + len(p.FallbackShort) + len(p.Unset)
		out := make([]int, 0, total)
		out = append(out, p.FallbackTitles...)
		out = append(out, p.FallbackMeta...)
		out = append(out, p.FallbackContent...)
		out = append(out, p.FallbackShort...)
		out = append(out, p.Unset...)
		return out
	}
	out := make([]int, 0, 1+len(p.HeroSubtitles)+len(p.HeroBadges)+len(p.HeroToggles)+len(p.More)+len(p.Unset))
	if p.HeroTitle >= 0 {
		out = append(out, p.HeroTitle)
	}
	out = append(out, p.HeroSubtitles...)
	out = append(out, p.HeroBadges...)
	out = append(out, p.HeroToggles...)
	for _, sec := range p.Sections {
		out = append(out, sec.FieldIndices...)
	}
	out = append(out, p.More...)
	out = append(out, p.Unset...)
	return out
}
