package values

import (
	"slices"
	"testing"
)

func TestPlanShowDossierPartitionsEveryFieldOnce(t *testing.T) {
	t.Parallel()
	schema := Schema{
		Kind:         "document",
		Title:        "Document",
		SummaryField: "title",
		Fields: []Field{
			{Name: "title", Kind: FieldText},
			{Name: "filePath", Kind: FieldText},
			{Name: "summary", Kind: FieldText},
			{Name: "body", Kind: FieldText},
			{Name: "baseDir", Kind: FieldText},
			{Name: "starStatus", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "unstarred"}, {Value: "starred"}}},
			{Name: "archiveStatus", Kind: FieldChoice, Choices: []ChoiceOption{{Value: "active"}, {Value: "archived"}}},
			{Name: "task", Kind: FieldRef, RefKind: "task"},
		},
		Presentation: &NounPresentation{
			Card: CardSpec{Icon: "▤", AccentTone: "info"},
			Show: ShowSpec{
				Hero: ShowHeroSpec{
					TitleField:     "title",
					SubtitleFields: []string{"filePath", "task"},
					BadgeFields:    []string{"archiveStatus"},
					ToggleFields:   []string{"starStatus", "archiveStatus"},
				},
				Sections: []ShowSectionSpec{
					{ID: "content", Title: "Summary & Body", Kind: "prose", Fields: []string{"summary", "body"}},
					{ID: "source", Title: "Source", Kind: "card-grid", Fields: []string{"filePath", "baseDir", "task"}},
					{ID: "relations", Title: "Relations", Kind: "relation-graph", FocusRelations: []string{"task"}},
				},
			},
		},
	}
	rec := NewRecord(Ref{Kind: "document", ID: "d1"}, schema, Map{
		"title":         "Design Doc",
		"filePath":      "docs/design.md",
		"summary":       "High level overview",
		"body":          "",
		"baseDir":       "/repo",
		"starStatus":    "starred",
		"archiveStatus": "active",
		"extraProp":     "always visible",
	}, nil, nil)

	fields := rec.DetailFields()
	plan := rec.PlanShowDossier()
	if !plan.Tailored {
		t.Fatal("expected tailored plan")
	}
	order := plan.Order()
	if len(order) != len(fields) {
		t.Fatalf("order len = %d, want %d", len(order), len(fields))
	}
	seen := map[int]bool{}
	var orderedNames []string
	for _, idx := range order {
		if seen[idx] {
			t.Fatalf("duplicate field index %d (%s)", idx, fields[idx].Name)
		}
		seen[idx] = true
		orderedNames = append(orderedNames, fields[idx].Name)
	}

	// archiveStatus is in both BadgeFields and ToggleFields; ToggleFields owns it.
	if len(plan.HeroBadges) != 0 {
		t.Fatalf("expected archiveStatus to defer to HeroToggles, got HeroBadges=%v", plan.HeroBadges)
	}
	if len(plan.HeroToggles) != 2 {
		t.Fatalf("HeroToggles len = %d, want 2", len(plan.HeroToggles))
	}
	// filePath is claimed by HeroSubtitles so source section only gets baseDir.
	if got := fields[plan.Sections[1].FieldIndices[0]].Name; len(plan.Sections[1].FieldIndices) != 1 || got != "baseDir" {
		t.Fatalf("source section fields = %v, want only baseDir", plan.Sections[1].FieldIndices)
	}
	// extraProp lands in More; unset body and task land in Unset.
	if !slices.Contains(orderedNames, "extraProp") || !slices.Contains(orderedNames, "body") || !slices.Contains(orderedNames, "task") {
		t.Fatalf("missing fields in order: %v", orderedNames)
	}
	if len(plan.Unset) != 2 {
		t.Fatalf("expected 2 unset fields (body, task), got %d", len(plan.Unset))
	}
	if len(plan.More) != 1 || fields[plan.More[0]].Name != "extraProp" {
		t.Fatalf("expected extraProp in More, got %v", plan.More)
	}
}
