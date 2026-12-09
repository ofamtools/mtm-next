package values

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestFieldPresentationColorfulToggles(t *testing.T) {
	t.Parallel()

	// Active and inactive bool defaults: success / muted with ● / ○.
	boolOn := Field{Name: "forAgent", Label: "For agent", Kind: FieldBool, Value: true}
	text, tone, active := boolOn.Presentation()
	if !active || tone != "success" || text != "● For agent" {
		t.Fatalf("bool on = (%q, %q, %v), want (\"● For agent\", \"success\", true)", text, tone, active)
	}
	boolOff := Field{Name: "forAgent", Label: "For agent", Kind: FieldBool, Value: false}
	text, tone, active = boolOff.Presentation()
	if active || tone != "muted" || text != "○ For agent" {
		t.Fatalf("bool off = (%q, %q, %v), want (\"○ For agent\", \"muted\", false)", text, tone, active)
	}

	// Declarative onTone/offTone/onIcon/offIcon metadata.
	custom := Field{Name: "pinned", Label: "Pinned", Kind: FieldBool, Value: true}.
		WithPresentation(Map{"onTone": "info", "offTone": "dim", "onIcon": "⚑", "offIcon": "⚐"})
	text, tone, active = custom.Presentation()
	if !active || tone != "info" || text != "⚑ Pinned" {
		t.Fatalf("custom on = (%q, %q, %v), want (\"⚑ Pinned\", \"info\", true)", text, tone, active)
	}
	custom.Value = false
	text, tone, active = custom.Presentation()
	if active || tone != "dim" || text != "⚐ Pinned" {
		t.Fatalf("custom off = (%q, %q, %v), want (\"⚐ Pinned\", \"dim\", false)", text, tone, active)
	}

	// Choice-declared tones take priority over defaults.
	cases := []struct {
		name     string
		field    Field
		wantTone string
		wantOn   bool
	}{
		{
			name: "choice-declared starred warning",
			field: Field{
				Name: "starStatus", Label: "Star", Kind: FieldChoice, Value: "starred",
				Choices: []ChoiceOption{
					{Value: "unstarred", Label: "Unstarred"},
					{Value: "starred", Label: "Starred", Tone: "warning"},
				},
			}.WithPresentation(Map{"on": "starred", "off": "unstarred", "onLabel": "★ Starred", "offLabel": "☆ Star"}),
			wantTone: "warning", wantOn: true,
		},
		{
			name: "semantic pinned info",
			field: Field{
				Name: "pinStatus", Label: "Pin", Kind: FieldChoice, Value: "pinned",
				Choices: []ChoiceOption{
					{Value: "unpinned", Label: "Unpinned"},
					{Value: "pinned", Label: "Pinned"},
				},
			}.WithPresentation(Map{"on": "pinned", "off": "unpinned"}),
			wantTone: "info", wantOn: true,
		},
		{
			name: "choice-declared archived error",
			field: Field{
				Name: "archiveStatus", Label: "Archive", Kind: FieldChoice, Value: "archived",
				Choices: []ChoiceOption{
					{Value: "active", Label: "Active"},
					{Value: "archived", Label: "Archived", Tone: "error"},
				},
			}.WithPresentation(Map{"on": "archived", "off": "active"}),
			wantTone: "error", wantOn: true,
		},
		{
			name: "two-choice active success",
			field: Field{
				Name: "status", Label: "Status", Kind: FieldChoice, Value: "done",
				Choices: []ChoiceOption{
					{Value: "todo", Label: "Todo"},
					{Value: "done", Label: "Done"},
				},
			},
			wantTone: "success", wantOn: true,
		},
		{
			name: "inactive choice muted",
			field: Field{
				Name: "starStatus", Label: "Star", Kind: FieldChoice, Value: "unstarred",
				Choices: []ChoiceOption{
					{Value: "unstarred", Label: "Unstarred"},
					{Value: "starred", Label: "Starred", Tone: "warning"},
				},
			}.WithPresentation(Map{"on": "starred", "off": "unstarred"}),
			wantTone: "muted", wantOn: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, gotTone, gotOn := tc.field.Presentation()
			if gotTone != tc.wantTone || gotOn != tc.wantOn {
				t.Fatalf("Presentation() = (tone=%q, active=%v), want (%q, %v)", gotTone, gotOn, tc.wantTone, tc.wantOn)
			}
		})
	}
}

func TestFieldHasDropdownAndChoiceTone(t *testing.T) {
	t.Parallel()

	multiChoice := Field{
		Name: "workStatus", Kind: FieldChoice, Value: "blocked",
		Choices: []ChoiceOption{
			{Value: "todo", Tone: "state.planned"},
			{Value: "active", Tone: "state.working"},
			{Value: "blocked", Tone: "state.blocked"},
			{Value: "done", Tone: "state.done.dim"},
		},
	}
	if !multiChoice.HasDropdown() {
		t.Fatal("4-option FieldChoice should have dropdown")
	}
	if got := multiChoice.ChoiceTone(); got != "state.blocked" {
		t.Fatalf("ChoiceTone() = %q, want state.blocked", got)
	}

	priority := Field{
		Name: "priority", Kind: FieldChoice, Value: "P0",
		Choices: []ChoiceOption{{Value: "P0"}, {Value: "P1"}, {Value: "P2"}},
	}
	if !priority.HasDropdown() || priority.ChoiceTone() != "error" {
		t.Fatalf("priority dropdown=%v tone=%q, want true / error", priority.HasDropdown(), priority.ChoiceTone())
	}

	refField := Field{Name: "parent", Kind: FieldRef, RefKind: "task"}
	if !refField.HasDropdown() {
		t.Fatal("FieldRef should have dropdown")
	}

	toggleField := Field{
		Name: "starStatus", Kind: FieldChoice,
		Choices: []ChoiceOption{{Value: "unstarred"}, {Value: "starred"}},
	}
	if toggleField.HasDropdown() {
		t.Fatal("2-option toggle FieldChoice should not have dropdown")
	}

	boolField := Field{Name: "forAgent", Kind: FieldBool}
	if boolField.HasDropdown() {
		t.Fatal("FieldBool should not have dropdown")
	}

	// Setting record with optionsField="options" and populated options.
	var settingValDef Field
	if err := json.Unmarshal([]byte(`{"name":"value","label":"Value","optionsField":"options"}`), &settingValDef); err != nil {
		t.Fatal(err)
	}
	settingSchema := Schema{Kind: "setting", Fields: []Field{
		{Name: "key", Kind: FieldText},
		settingValDef,
		{Name: "options", Kind: FieldList},
	}}
	withOpts := NewRecord(Ref{Kind: "setting", ID: "cards.style"}, settingSchema, Map{
		"key": "cards.style", "value": "tailored", "options": []string{"tailored", "editorial", "compact", "classic"},
	}, nil, nil)
	if !withOpts.Field("value").HasDropdown() {
		t.Fatal("setting with options should have dropdown")
	}
	withoutOpts := NewRecord(Ref{Kind: "setting", ID: "ui.quiet"}, settingSchema, Map{
		"key": "ui.quiet", "value": true,
	}, nil, nil)
	if withoutOpts.Field("value").HasDropdown() {
		t.Fatal("bool setting without options should not have dropdown")
	}

	// Plain text field should not pick up semantic choice tones.
	plainText := Field{Name: "title", Kind: FieldText, Value: "active"}
	if plainText.HasDropdown() || plainText.ChoiceTone() != "" {
		t.Fatalf("plain text dropdown=%v tone=%q, want false / empty", plainText.HasDropdown(), plainText.ChoiceTone())
	}
}

func TestSchemaPresentationRoundtripAndClone(t *testing.T) {
	t.Parallel()

	orig := Schema{
		Kind:  "task",
		Title: "Task",
		Presentation: &NounPresentation{
			Card: CardSpec{
				Icon:           "☐",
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
					ToggleFields:   []string{"starStatus", "forAgent"},
				},
				Sections: []ShowSectionSpec{
					{ID: "brief", Title: "Brief", Kind: "prose", Fields: []string{"description"}},
					{ID: "relations", Title: "Relations", Kind: "relation-graph", FocusRelations: []string{"parent", "lane"}},
				},
			},
		},
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var decoded Schema
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	if decoded.Presentation == nil {
		t.Fatal("decoded schema lost Presentation")
	}
	if decoded.Presentation.Card.Icon != "☐" || !slices.Equal(decoded.Presentation.Card.EyebrowFields, []string{"workStatus", "priority"}) {
		t.Fatalf("decoded CardSpec = %+v", decoded.Presentation.Card)
	}
	if len(decoded.Presentation.Show.Sections) != 2 || decoded.Presentation.Show.Sections[1].Kind != "relation-graph" {
		t.Fatalf("decoded ShowSpec = %+v", decoded.Presentation.Show)
	}

	cloned := orig.Clone()
	cloned.Presentation.Card.EyebrowFields[0] = "mutated"
	cloned.Presentation.Show.Sections[0].Fields[0] = "mutated"
	if orig.Presentation.Card.EyebrowFields[0] != "workStatus" || orig.Presentation.Show.Sections[0].Fields[0] != "description" {
		t.Fatal("Schema.Clone did not isolate Presentation slices")
	}

	rec := NewRecord(Ref{Kind: "task", ID: "t1"}, Schema{Kind: "task"}, Map{"title": "Ship"}, nil, nil)
	attached := rec.WithPresentation(orig.Presentation)
	if attached.Schema().Presentation == nil || attached.Schema().Presentation.Card.Icon != "☐" {
		t.Fatalf("WithPresentation failed: %+v", attached.Schema().Presentation)
	}
	set := NewRecordSet([]Record{rec}, nil).WithPresentations(func(kind string) *NounPresentation {
		if kind == "task" {
			return orig.Presentation
		}
		return nil
	})
	first, ok := set.First()
	if !ok || first.Schema().Presentation == nil || first.Schema().Presentation.Card.AccentTone != "info" {
		t.Fatalf("RecordSet.WithPresentations failed: %+v", first.Schema().Presentation)
	}
}
