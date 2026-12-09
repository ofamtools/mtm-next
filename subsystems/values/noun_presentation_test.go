package values

import (
	"encoding/json"
	"testing"
)

func TestNounPresentationRoundTripAndClone(t *testing.T) {
	orig := &NounPresentation{
		Card: CardSpec{
			Icon:           "☐",
			Color:          "noun.task",
			BgColor:        "noun.task.bg",
			AccentTone:     "info",
			EyebrowFields:  []string{"workStatus", "priority"},
			SubtitleField:  "parent",
			PreviewField:   "description",
			MetaFields:     []string{"repo", "agentAssignee"},
			ToggleFields:   []string{"starStatus", "forAgent"},
			RelationBadges: []string{"lane", "pane"},
		},
		Show: ShowSpec{
			Hero: ShowHeroSpec{
				TitleField:     "title",
				SubtitleFields: []string{"parent", "repo"},
				BadgeFields:    []string{"workStatus", "priority"},
				ToggleFields:   []string{"starStatus"},
			},
			Sections: []ShowSectionSpec{
				{ID: "brief", Title: "Brief", Kind: "prose", Fields: []string{"description"}},
			},
		},
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var decoded NounPresentation
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Card.EffectiveColor() != "noun.task" || decoded.Card.BgColor != "noun.task.bg" {
		t.Fatalf("decoded colors = %+v", decoded.Card)
	}
	cloned := decoded.Clone()
	cloned.Card.EyebrowFields[0] = "mutated"
	cloned.Show.Sections[0].Fields[0] = "mutated"
	if decoded.Card.EyebrowFields[0] != "workStatus" || decoded.Show.Sections[0].Fields[0] != "description" {
		t.Fatalf("Clone did not isolate slices")
	}

	fallback := CardSpec{AccentTone: "accent"}
	if fallback.EffectiveColor() != "accent" {
		t.Fatalf("EffectiveColor fallback = %q, want accent", fallback.EffectiveColor())
	}
}

func TestRecordSetWithPresentations(t *testing.T) {
	taskPres := &NounPresentation{Card: CardSpec{Icon: "☐", Color: "noun.task", BgColor: "noun.task.bg"}}
	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, Schema{Kind: "task"}, Map{"title": "One"}, nil, nil)
	set := NewRecordSet([]Record{rec}, nil).WithPresentations(func(kind string) *NounPresentation {
		if kind == "task" {
			return taskPres
		}
		return nil
	})
	got := set.Items()[0].Schema().Presentation
	if got == nil || got.Card.Color != "noun.task" {
		t.Fatalf("presentation not attached: %+v", got)
	}
}
