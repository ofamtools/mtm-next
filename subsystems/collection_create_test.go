package subsystems_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestUniversalCreateAgentProfileKeystrokes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	p := openCollectionCreatePrototype(t, path)
	harness := values.Ref{Kind: "harness", ID: "codex"}
	model := values.Ref{Kind: "model", ID: "mm-new"}
	existing := mustCreate(t, p.Records(), "agent.profile", values.Map{
		"name": "Existing longer profile", "harness": harness, "model": values.Ref{Kind: "model", ID: "mm-old"},
	})
	route := values.Route{View: "agent_profiles"}
	screen := mountRegionRoute(t, p, route)
	assertCollectionCreateDiscovery(t, p, screen)

	// The standalone page also resolves through the actual Open Page picker.
	picker := listKeys(t, p, screen, "g", "p")
	opened := listKeys(t, p, libraryFilter(t, p, picker, "Agent Profiles"), "enter")
	assertViewLayer(t, opened, route.View, 0)
	if !slices.ContainsFunc(collectionRegion(t, opened).Nav().Items().Items(), func(row values.Record) bool {
		return row.Ref() == existing.Ref()
	}) {
		t.Fatal("Open Page did not show the existing profile")
	}

	screen = listKeys(t, p, screen, "g", "c")
	assertViewLayer(t, screen, route.View, 0)
	profile, ok := collectionRegion(t, screen).Selected()
	if !ok || profile.Kind() != "agent.profile" || profile.Ref() == existing.Ref() ||
		screen.Top().Page().FocusID() != "agent_profiles/detail" {
		t.Fatalf("create did not focus the new profile's follower: %s", screen.FormatSummary())
	}
	assertCreatedCollectionRow(t, screen.Top().Page(), "agent_profiles/profiles", profile.Ref())

	screen = editCreatedProperty(t, p, screen, "name", "Keyboard profile")
	screen = editCreatedProperty(t, p, screen, "harness", harness.String())
	screen = editCreatedProperty(t, p, screen, "model", model.String())
	assertCreatedCollectionRow(t, screen.Top().Page(), "agent_profiles/profiles", profile.Ref())

	reopened := openCollectionCreatePrototype(t, path)
	persisted := mustLoadRecord(t, reopened, profile.Ref())
	if got := persisted.Field("name").DisplayText(); got != "Keyboard profile" {
		t.Errorf("persisted name = %q", got)
	}
	for field, want := range map[string]values.Ref{"harness": harness, "model": model} {
		if got, ok := persisted.Field(field).AsRef(); !ok || got != want {
			t.Errorf("persisted %s = %v, want %v", field, got, want)
		}
	}
	reloaded := mountRegionRoute(t, reopened, route)
	assertProfileTableAlignment(t, reopened, reloaded, mustLoadRecord(t, reopened, existing.Ref()), persisted)
}

func TestUniversalCreateOnEmptyNounCollectionKeystrokes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	p := openCollectionCreatePrototype(t, path)
	route := values.Route{View: "panes_collection", Params: values.Map{
		"kind": "note", "title": "Notes",
	}}
	screen := mountRegionRoute(t, p, route)
	if !collectionRegion(t, screen).Nav().Items().Empty() {
		t.Fatal("expected an empty collection")
	}
	assertCollectionCreateDiscovery(t, p, screen)

	screen = listKeys(t, p, screen, "g", "c")
	assertViewLayer(t, screen, "edit", 1)
	note, ok := collectionRegion(t, screen).Selected()
	ref := note.Ref()
	if !ok || ref.Kind != "note" {
		t.Fatalf("created %v, want a note", ref)
	}
	assertCreatedCollectionRow(t, screen.Layers()[0].Page(), route.Key()+"/list", ref)
	screen = editCreatedProperty(t, p, screen, "title", "Keyboard note")
	editCreatedProperty(t, p, screen, "body", "Written through the inline editor")

	reopened := openCollectionCreatePrototype(t, path)
	persisted := mustLoadRecord(t, reopened, ref)
	if persisted.Title() != "Keyboard note" || persisted.Field("body").DisplayText() != "Written through the inline editor" {
		t.Fatalf("incorrectly persisted note: %v", persisted.Raw())
	}
	reloaded := mountRegionRoute(t, reopened, route)
	assertCreatedCollectionRow(t, reloaded.Top().Page(), route.Key()+"/list", ref)
}

func TestTriageRuleCollectionCreateRetainsDraftDefaults(t *testing.T) {
	_, p := openPrototypeStore(t)
	screen := mountRegionRoute(t, p, values.Route{View: "triage_rules"})
	screen = listKeys(t, p, screen, "g", "c")
	rule, ok := collectionRegion(t, screen).Selected()
	if !ok || rule.Kind() != "triage.rule" || rule.Title() != "New triage rule" || rule.Raw()["enabled"] != false {
		t.Fatalf("create did not focus a disabled rule draft: %s (%v)", screen.FormatSummary(), rule.Raw())
	}
	assertCreatedCollectionRow(t, screen.Top().Page(), "triage_rules/rules", rule.Ref())
}

func TestUniversalCreateDiscoversProjectedNounKind(t *testing.T) {
	_, p := openPrototypeStore(t)
	screen := mountRegionRoute(t, p, values.Route{View: "panes_collection", Params: values.Map{
		"kind": "pane", "title": "Panes",
	}})
	hints := p.Actions().StatusHints(screen)
	if !slices.ContainsFunc(hints, func(hint values.Hint) bool { return hint.Key == "g c" }) {
		t.Fatalf("projected Pane collection is missing the create chord: %v", hints)
	}
}

func openCollectionCreatePrototype(t *testing.T, path string) *subsystems.Prototype {
	t.Helper()
	store, err := data.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return subsystems.NewPrototype(store, nil)
}

func assertCollectionCreateDiscovery(t *testing.T, p *subsystems.Prototype, screen values.Screen) {
	t.Helper()
	hasCreate := func(row values.Record) bool {
		return row.Field("verb").DisplayText() == "collection.create" &&
			slices.Contains(strings.Split(row.Field("keys").DisplayText(), ", "), "g c")
	}
	help := listKeys(t, p, screen, "?")
	if !slices.ContainsFunc(collectionRegion(t, help).Nav().Items().Items(), hasCreate) {
		t.Fatal("Help is missing the live create chord")
	}
	picker := listKeys(t, p, screen, ";")
	if !slices.ContainsFunc(actPickerRegion(t, picker, "actions").Nav().Items().Items(), hasCreate) {
		t.Fatal("Act Picker is missing the live create chord")
	}
}

func assertProfileTableAlignment(t *testing.T, p *subsystems.Prototype, screen values.Screen, existing, created values.Record) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 250, Height: 40}}
	frame, err := p.Rendering().Paint(p.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	positions := func(profile values.Record) ([3]int, string) {
		name := profile.Field("name").DisplayText()
		harness := profile.Field("harness").DisplayText()
		model := profile.Field("model").DisplayText()
		for _, line := range strings.Split(frame.String(), "\n") {
			if !strings.Contains(line, name) || !strings.Contains(line, model) {
				continue
			}
			var columns [3]int
			for i, marker := range []string{name, harness, model} {
				if start := strings.Index(line, marker); start >= 0 {
					// The plain-text fixture uses ASCII cell values and
					// single-cell box borders.
					columns[i] = utf8.RuneCountInString(line[:start])
				} else {
					t.Fatalf("missing table cell %q in %q", marker, line)
				}
			}
			return columns, line
		}
		t.Fatalf("profile table row %q missing cell %q:\n%s", name, model, frame.String())
		return [3]int{}, ""
	}
	old, oldLine := positions(existing)
	next, nextLine := positions(created)
	if old != next {
		t.Errorf("name, harness and model columns differ: existing %v, created %v\n%s\n%s", old, next, oldLine, nextLine)
	}
}

func assertCreatedCollectionRow(t *testing.T, page values.Page, id string, ref values.Ref) {
	t.Helper()
	region, ok := page.RegionByID(id)
	if !ok {
		t.Fatalf("missing collection %s", id)
	}
	selected, ok := region.Selected()
	if !ok || selected.Ref() != ref || !slices.ContainsFunc(region.Nav().VisibleItems().Items(), func(row values.Record) bool {
		return row.Ref() == ref
	}) {
		t.Fatalf("%v is not the visible selected row in %s (selected %v)", ref, id, selected.Ref())
	}
}

func editCreatedProperty(t *testing.T, p *subsystems.Prototype, screen values.Screen, field, text string) values.Screen {
	t.Helper()
	region := collectionRegion(t, screen)
	record, _ := region.ActiveDetailRecord()
	fields := record.Fields()
	if region.Kind() != values.RegionForm {
		fields = record.DetailFields()
		screen = listKeys(t, p, screen, "g", "g")
	}
	// Show may present properties in a visual order different from schema order.
	for range len(fields) {
		region = collectionRegion(t, screen)
		if index := region.FormField(); index < len(fields) && fields[index].Name == field {
			screen = listKeys(t, p, screen, "alt+e")
			if in, ok := collectionRegion(t, screen).Input(); !ok || in.Title() != field {
				t.Fatalf("inline %s editor did not open", field)
			}
			screen = listKeys(t, p, screen, "ctrl+u")
			screen = prototypeKey(t, p, screen, "paste", text)
			return listKeys(t, p, screen, "enter")
		}
		screen = listKeys(t, p, screen, "j")
	}
	t.Fatalf("property %s is not reachable through keyboard motion", field)
	return screen
}
