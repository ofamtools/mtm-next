package values

import (
	"reflect"
	"strings"
	"testing"
)

func spotlightFixture() ComposerConfig {
	return ComposerConfig{Modes: []ComposerMode{
		{ID: "first", SubmitVerb: "fixture.first"},
		{ID: "second", SubmitVerb: "fixture.second", SubmitArgs: Map{"static": "base", "priority": "static"},
			Fields: []ComposerField{
				{Name: "notes", Label: "Notes", Type: "markdown"},
				{Name: "priority", Type: "enum", Enum: []string{"low", "medium", "high"}},
				{Name: "target", Label: "Target Record", Type: "ref", AllowNew: true, NewLabel: "+ New target"},
				{Name: "path", Type: "path"},
				{Name: "enabled", Type: "bool"},
				{Name: "title", Type: "string"},
				{Name: "extras", Type: "multi", RefKinds: []string{"example"}},
			}},
	}}
}

func TestSpotlightModeTransition(t *testing.T) {
	cfg := spotlightFixture()
	start := NewSpotlightComposer(cfg, nil, nil)
	if start.Stage() != StageChooseMode || start.Facts()["canSubmit"] != false {
		t.Fatalf("stage facts = %v", start.Facts())
	}
	next := start.MoveMode(-1)
	if next.ModeIndex() != 1 || next.Stage() != StageChooseMode || start.ModeIndex() != 0 {
		t.Fatalf("mode selection = %v, previous = %v", next.Facts(), start.Facts())
	}
	chosen := next.SelectMode(next.ModeIndex())
	if chosen.Stage() != StagePickField || chosen.ActiveMode().ID != "second" || chosen.WidthPct() != 60 {
		t.Fatalf("selected mode = %v", chosen.Facts())
	}
	if items, _ := chosen.Input().Completions(); len(items) != 7 {
		t.Fatalf("field choices = %v", items)
	}
	cfg.InitialMode = "second"
	if got := NewSpotlightComposer(cfg, nil, nil); got.ActiveMode().ID != "second" || got.Stage() != StagePickField {
		t.Fatalf("explicit initial mode = %v", got.Facts())
	}
	cfg.Modes, cfg.InitialMode = cfg.Modes[1:], "unknown"
	if got := NewSpotlightComposer(cfg, nil, nil); got.Stage() != StagePickField || got.SwitchToModeStage().Stage() != StagePickField {
		t.Fatalf("single mode = %v", got.Facts())
	}
}

func TestSpotlightFieldEditingAndSubmission(t *testing.T) {
	const id = "f3703f37f370"
	cfg := spotlightFixture()
	cfg.InitialMode = "second"
	base := NewSpotlightComposer(cfg, Map{"priority": "medium", "target": id, "enabled": true, "empty": ""}, Map{"target": "Inherited target"}).
		WithAllChoices(map[string][]CompletionChoice{
			"target": {{Value: id, Label: "First target"}, {Value: "8a8a8a8a8a8a", Label: "Second target"}},
			"extras": {{Value: "aaaa", Label: "First extra"}, {Value: "bbbb", Label: "Second extra"}},
		})
	items, _ := base.Input().Completions()
	for _, item := range items {
		if strings.Contains(item.Detail, id) {
			t.Fatalf("completion displays raw reference ID: %v", item)
		}
		if item.Value == "target" && item.Detail != "ref · Inherited target (default)" {
			t.Fatalf("target completion = %v", item)
		}
	}
	editText := func(c SpotlightComposer, name, text string) SpotlightComposer {
		t.Helper()
		editing := c.SelectField(name)
		if editing.Input().AllowsMultiline() != (name == "notes") {
			t.Fatalf("%s multiline = %v", name, editing.Input().AllowsMultiline())
		}
		return editing.UpdateInput(func(input TextInput) TextInput { return input.Insert(text) }).CommitCurrent()
	}
	draft := editText(base, "notes", "line 1\nline 2")
	draft = draft.SelectField("enabled").MoveOption(1).CommitCurrent()
	draft = draft.SelectField("target").UpdateInput(func(input TextInput) TextInput { return input.Insert("scnt") }).CommitCurrent()
	draft = editText(draft, "path", "~/work")
	draft = draft.SelectField("priority").MoveOption(1).CommitCurrent()
	extras := draft.SelectField("extras").UpdateInput(func(input TextInput) TextInput { return input.Insert("scnd") })
	if got, _ := extras.Input().Completions(); len(got) != 1 || got[0].Label != "Second extra" {
		t.Fatalf("filtered multi options = %v", got)
	}
	draft = extras.ToggleMulti().ToggleMulti("aaaa").CommitCurrent()
	draft = editText(draft, "title", "ready")
	if draft.LandedField() != "title" || draft.Stage() != StagePickField || draft.Facts()["filledCount"] != 7 {
		t.Fatalf("finished draft = %v, landed = %s", draft.Facts(), draft.LandedField())
	}
	if base.IsDraft("notes") || base.DisplayLabel("target") != "Inherited target" || base.DisplayLabel("enabled") != "Yes" {
		t.Fatalf("original changed: %v", base.Facts())
	}
	if draft.DisplayLabel("target") != "Second target" || draft.DisplayLabel("extras") != "First extra, Second extra" {
		t.Fatalf("reference labels = %q and %q", draft.DisplayLabel("target"), draft.DisplayLabel("extras"))
	}
	draft = draft.SelectField("title").UpdateInput(TextInput.Clear).BackToFields()
	cmd, err := draft.SubmitCommand()
	want := Args{
		"static": "base", "notes": "line 1\nline 2", "enabled": false, "target": "8a8a8a8a8a8a",
		"path": "~/work", "priority": "high", "extras": []string{"aaaa", "bbbb"}, "title": "ready",
	}
	if err != nil || cmd.Verb != "fixture.second" || !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("submit = %#v, %v; want %#v", cmd, err, want)
	}

	fresh := base.SelectField("target")
	choice, ok := fresh.CurrentChoice()
	if !ok || choice.Value != ComposerNewChoice || choice.Label != "+ New target" {
		t.Fatalf("new choice = %#v, %v", choice, ok)
	}
	if result := fresh.CommitCurrent(); result.Stage() != StageEditValue || result.IsDraft("target") {
		t.Fatalf("new choice must await caller's resolved value: %v", result.Facts())
	}
}

func TestSpotlightPresetDefaultsPreserveExplicitDraft(t *testing.T) {
	cfg := spotlightFixture()
	cfg.InitialMode = "second"
	base := NewSpotlightComposer(cfg, Map{"enabled": true, "title": "inherited"}, nil)
	explicit := base.SelectField("enabled").CommitFieldValue(false, "").SelectField("title").CommitFieldValue("", "")
	first := explicit.ApplyPresetDefaults(Map{"enabled": true, "title": "preset", "target": "aaaa", "extras": []string{"cccc"}}, Map{"target": "First target"})
	next := first.ApplyPresetDefaults(Map{"target": "bbbb"}, Map{"target": "Second target"})
	if first.DisplayLabel("target") != "First target" || next.DisplayLabel("target") != "Second target" || base.IsDraft("target") {
		t.Fatal("preset choice did not replace the prior default immutably")
	}
	cmd, err := next.SubmitCommand()
	if err != nil || cmd.Args["enabled"] != false || cmd.Args["target"] != "bbbb" {
		t.Fatalf("preset submit = %#v, %v", cmd, err)
	}
	if _, ok := cmd.Args["title"]; ok {
		t.Fatal("explicitly cleared title was restored by preset")
	}
	cmd.Args["extras"].([]string)[0] = "changed"
	if value, _ := next.Value("extras"); !reflect.DeepEqual(value, []string{"cccc"}) {
		t.Fatalf("submission mutated draft: %v", value)
	}
}

func TestSpotlightDelegatesTextCapabilities(t *testing.T) {
	cfg := spotlightFixture()
	cfg.InitialMode = "second"
	c := NewSpotlightComposer(cfg, nil, nil)
	region := NewRegion(RegionSpec{ID: "region", Kind: RegionDetail}).WithComposer(c).WithInput(textBuffer("original"))
	page := NewPage(PageSpec{ID: "page", FocusID: "region", Regions: []Region{region}})
	rs := NewRunState(NewScreen(page, "", Size{}), nil)
	apply := func(verb string, args Args) {
		t.Helper()
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		for _, cap := range region.Composer().Capabilities() {
			if cap.Name == verb {
				rs = cap.Apply(rs, args)
				return
			}
		}
		t.Fatalf("missing capability %s", verb)
	}
	apply("text.insert", Args{"text": "t"})
	apply("text.completionNext", nil)
	apply("text.completionNext", nil)
	apply("text.completionAccept", nil)
	apply("composer.pickField", nil)
	_, current := rs.Screen().Top().Page().FocusedLeaf()
	if current.Composer().ActiveField().Name != "target" {
		t.Fatalf("delegated selection landed at %v", current.Composer().Facts())
	}
	if input, ok := current.Input(); !ok || input.Value() != "original" {
		t.Fatalf("the region's existing editor changed: %q", input.Value())
	}
	if c.Stage() != StagePickField || c.Input().Value() != "" {
		t.Fatal("delegated edit mutated source composer")
	}
}
