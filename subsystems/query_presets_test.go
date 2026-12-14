package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func queryPresetsPicker(t *testing.T, proto *subsystems.Prototype, screen values.Screen) values.Screen {
	t.Helper()
	screen = listKeys(t, proto, screen, "g", "q")
	assertViewLayer(t, screen, "multi_picker", 1)
	if got := collectionRegion(t, screen).Nav().Title(); !strings.HasPrefix(got, "Filter presets") {
		t.Fatalf("picker title = %q", got)
	}
	return screen
}

func queryPresetChecks(t *testing.T, screen values.Screen) map[string]bool {
	t.Helper()
	checks := map[string]bool{}
	for _, row := range collectionRegion(t, screen).Nav().Items().Items() {
		id := row.Field("value").DisplayText()
		checked, ok := row.Field("selected").AsBool()
		if id == "" || !ok {
			t.Fatalf("invalid option %q: %v", row.Title(), row.Raw())
		}
		if _, duplicate := checks[id]; duplicate {
			t.Fatalf("duplicate option %q", id)
		}
		checks[id] = checked
	}
	return checks
}

func setQueryPresetChecks(t *testing.T, proto *subsystems.Prototype, picker values.Screen, changes ...string) values.Screen {
	t.Helper()
	for _, id := range changes {
		nav := collectionRegion(t, picker).Nav()
		index := slices.IndexFunc(nav.VisibleItems().Items(), func(row values.Record) bool {
			return row.Field("value").DisplayText() == id
		})
		if index < 0 {
			t.Fatalf("picker has no %q option in %v", id, queryPresetChecks(t, picker))
		}
		delta := index - nav.Window().Cursor
		for range max(0, delta) {
			picker = listKeys(t, proto, picker, "down")
		}
		for range max(0, -delta) {
			picker = listKeys(t, proto, picker, "up")
		}
		checked := queryPresetChecks(t, picker)[id]
		picker = listKeys(t, proto, picker, "space")
		if queryPresetChecks(t, picker)[id] == checked {
			t.Fatalf("Space did not toggle option %q", id)
		}
	}
	screen := listKeys(t, proto, picker, "enter")
	if screen.Top().Z() != 0 {
		t.Fatalf("picker commit left an overlay: %s", screen.FormatSummary())
	}
	return screen
}

func assertPresetRows(t *testing.T, rows []values.Record, kind string, want ...string) {
	t.Helper()
	var titles []string
	for _, row := range rows {
		if row.Kind() == kind {
			titles = append(titles, row.Title())
		}
	}
	slices.Sort(titles)
	slices.Sort(want)
	if !slices.Equal(titles, want) {
		t.Fatalf("visible %s rows = %v, want %v", kind, titles, want)
	}
}

func TestQueryPresetsTaskOutline(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	root := createPortalRecord(t, proto, "task", values.Map{"title": "Root", "workStatus": "active"})
	done := createPortalRecord(t, proto, "task", values.Map{"title": "Done child", "workStatus": "done", "parent": root.Ref()})
	createPortalRecord(t, proto, "task", values.Map{"title": "Unstarred child", "workStatus": "active", "parent": root.Ref()})
	archived := createPortalRecord(t, proto, "task", values.Map{"title": "Archived root", "workStatus": "active"})
	mustSet(t, archived, "archiveStatus", "archived")
	for _, record := range []values.Record{root, done, archived} {
		mustSet(t, record, "starStatus", "starred")
	}

	screen := openQueryCollection(t, proto, values.Route{View: "outline"}, "")
	nav := collectionRegion(t, screen).Nav()
	if outline, ok := nav.Outline(); !ok || outline.Parent(done.Ref()) != root.Ref() {
		t.Fatal("fixture did not mount a parent-child task outline")
	}
	assertPresetRows(t, nav.VisibleItems().Items(), "task", "Root", "Done child", "Unstarred child")

	picker := queryPresetsPicker(t, proto, screen)
	checks := queryPresetChecks(t, picker)
	if got, ok := checks["hide-archived"]; !ok || !got {
		t.Fatalf("hide-archived must start checked: %v", checks)
	}
	for _, id := range []string{"hide-done-tasks", "starred-only", "pinned-only", "unread-only"} {
		if got, ok := checks[id]; !ok || got {
			t.Fatalf("%s must start unchecked: %v", id, checks)
		}
	}
	for _, id := range []string{"hide-closed-lanes", "hide-defunct-panes", "open-questions"} {
		if _, found := checks[id]; found {
			t.Fatalf("task picker includes %s: %v", id, checks)
		}
	}
	screen = setQueryPresetChecks(t, proto, picker, "hide-done-tasks", "starred-only")
	assertPresetRows(t, collectionRegion(t, screen).Nav().VisibleItems().Items(), "task", "Root")

	picker = queryPresetsPicker(t, proto, screen)
	checks = queryPresetChecks(t, picker)
	if !checks["hide-done-tasks"] || !checks["starred-only"] {
		t.Fatalf("selection not reflected after reopening: %v", checks)
	}
	screen = setQueryPresetChecks(t, proto, picker, "hide-archived")
	assertPresetRows(t, collectionRegion(t, screen).Nav().VisibleItems().Items(), "task", "Root", "Archived root")

	picker = queryPresetsPicker(t, proto, screen)
	screen = setQueryPresetChecks(t, proto, picker, "hide-done-tasks", "starred-only")
	assertPresetRows(t, collectionRegion(t, screen).Nav().VisibleItems().Items(), "task", "Root", "Archived root", "Done child", "Unstarred child")
	screen = listKeys(t, proto, screen, "g", "F")
	picker = queryPresetsPicker(t, proto, screen)
	if checks := queryPresetChecks(t, picker); !checks["hide-archived"] || checks["hide-done-tasks"] || checks["starred-only"] {
		t.Fatalf("clear filters did not restore the default preset selection: %v", checks)
	}
}

func TestQueryPresetsLivePanesRail(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Studio"})
	for _, fixture := range []struct {
		title, status string
		starred       bool
	}{
		{"Needs review", "needs_you", true},
		{"Running build", "running", true},
		{"Unstarred prompt", "needs_you", false},
		{"Defunct build", "exited", true},
	} {
		record := createPortalRecord(t, proto, "pane", values.Map{
			"title": fixture.title, "runStatus": fixture.status, "project": project.Ref(),
		})
		if fixture.starred {
			mustSet(t, record, "starStatus", "starred")
		}
	}
	h := mountPanes(t, proto)
	assertPresetRows(t, h.rail(), "pane", "Needs review", "Running build", "Unstarred prompt")

	picker := queryPresetsPicker(t, proto, h.screen)
	checks := queryPresetChecks(t, picker)
	if !checks["hide-defunct-panes"] {
		t.Fatalf("hide-defunct-panes must start checked: %v", checks)
	}
	h.screen = setQueryPresetChecks(t, proto, picker, "hide-defunct-panes", "starred-only")
	assertPresetRows(t, h.rail(), "pane", "Needs review", "Running build", "Defunct build")
	h.wantGroup("Everywhere", everywhereTitles()...)

	h.selectRow("Studio")
	h.key("F")
	picker = queryPresetsPicker(t, proto, h.screen)
	h.screen = setQueryPresetChecks(t, proto, picker, "needs-attention")
	assertPresetRows(t, h.rail(), "pane", "Needs review")
	if titles := h.railTitles(); !slices.Contains(titles, "← Back to all projects") {
		t.Fatalf("filtered scoped rail lost its Back row: %v", titles)
	}
	h.selectRow("← Back to all projects")
	h.key("enter")
	h.wantGroup("Everywhere", everywhereTitles()...)
	assertPresetRows(t, h.rail(), "pane", "Needs review")
}

func TestQueryPresetsLivePanesCollection(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	pinned := createPortalRecord(t, proto, "document", values.Map{"title": "Pinned notes"})
	createPortalRecord(t, proto, "document", values.Map{"title": "Loose notes"})
	mustSet(t, pinned, "pinStatus", "pinned")
	h := mountPanes(t, proto)
	list := h.collectionList("Documents")
	assertPresetRows(t, list.Nav().VisibleItems().Items(), "document", "Pinned notes", "Loose notes")
	h.key("enter")

	picker := queryPresetsPicker(t, proto, h.screen)
	h.screen = setQueryPresetChecks(t, proto, picker, "pinned-only")
	page := h.focusPage()
	if page.Route().View != "panes_collection" {
		t.Fatalf("preset commit returned to %s, want pane collection", page.Route().View)
	}
	list, ok := page.FocusedRegion()
	if !ok {
		t.Fatal("pane collection has no focused list")
	}
	assertTitles(t, list.Nav(), "Pinned notes")
	h.wantGroup("Everywhere", everywhereTitles()...)
}

func TestQueryPresetsIndexPreservesManualQuery(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	starred := createPortalRecord(t, proto, "task", values.Map{"title": "Ship starred", "workStatus": "active"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Ship plain", "workStatus": "active"})
	createPortalRecord(t, proto, "task", values.Map{"title": "Ship done", "workStatus": "done"})
	mustSet(t, starred, "starStatus", "starred")
	screen := openQueryCollection(t, proto, values.Route{View: "index", Params: values.Map{"kind": "task"}}, "")
	screen = listKeys(t, proto, screen, "g", "f")
	screen = selectQueryBadge(t, proto, screen, "f", "workStatus")
	screen = listKeys(t, proto, screen, "space")
	screen = toggleQueryChoiceOption(t, proto, screen, "workStatus", "active")
	screen = listKeys(t, proto, screen, "enter")
	screen = listKeys(t, proto, screen, "g", "/")
	screen = prototypeKey(t, proto, screen, "paste", "Ship")
	screen = listKeys(t, proto, screen, "enter")
	nav := collectionRegion(t, screen).Nav()
	manual := nav.Filter().Rules()
	if !slices.ContainsFunc(manual, func(rule values.FilterRule) bool { return rule.Field == "workStatus" }) {
		t.Fatalf("g f did not install the manual rule: %v", manual)
	}
	assertPresetRows(t, nav.VisibleItems().Items(), "task", "Ship plain", "Ship starred")

	picker := queryPresetsPicker(t, proto, screen)
	screen = setQueryPresetChecks(t, proto, picker, "starred-only")
	nav = collectionRegion(t, screen).Nav()
	if nav.SearchQuery() != "Ship" {
		t.Fatalf("picker replaced the search: %q", nav.SearchQuery())
	}
	assertTitles(t, nav, "Ship starred")

	screen = commandCollection(t, proto, screen, "query.preset.toggle", values.Args{"id": "starred-only"})
	nav = collectionRegion(t, screen).Nav()
	if nav.SearchQuery() != "Ship" || !slices.EqualFunc(nav.Filter().Rules(), manual, func(a, b values.FilterRule) bool {
		return a.Field == b.Field && a.Or == b.Or && slices.Equal(a.Alternatives, b.Alternatives)
	}) {
		t.Fatalf("toggle changed the manual query: search=%q rules=%+v", nav.SearchQuery(), nav.Filter().Rules())
	}
	assertPresetRows(t, nav.VisibleItems().Items(), "task", "Ship plain", "Ship starred")

	screen = listKeys(t, proto, screen, "g", "Q")
	if _, ok := collectionRegion(t, screen).Input(); !ok {
		t.Fatal("g Q did not open the preset name input")
	}
	screen = prototypeKey(t, proto, screen, "paste", "Active shipping tasks")
	screen = listKeys(t, proto, screen, "enter")
	picker = queryPresetsPicker(t, proto, screen)
	if got := collectionRegion(t, picker).Nav().Items().Items(); !slices.ContainsFunc(got, func(row values.Record) bool {
		return row.Title() == "Active shipping tasks"
	}) {
		t.Fatal("saved query preset did not appear in the picker")
	}
}

func TestQueryPresetsOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	setSetting(t, proto, "query.presetsEnabled", false)
	for _, view := range []string{"index", "panes"} {
		t.Run(view, func(t *testing.T) {
			screen := openQueryCollection(t, proto, values.Route{View: view}, "")
			screen = listKeys(t, proto, screen, "g", "q")
			assertViewLayer(t, screen, view, 0)
		})
	}
}

func TestQueryPresetsConfigRecord(t *testing.T) {
	t.Parallel()
	h := newConfigEditorHarness(t)
	ref := values.Ref{Kind: "preset", ID: "hide-done-tasks"}
	h.selectRecord(ref)
	fields := h.record().Fields()
	for _, name := range []string{"id", "title", "description", "presetKind", "kinds", "rules", "defaultOn", "priority", "group"} {
		if !slices.ContainsFunc(fields, func(field values.Field) bool { return field.Name == name }) {
			t.Fatalf("preset field %q absent from Configs editor: %+v", name, fields)
		}
	}
	h.editText("rules", `[{"field":"workStatus","alternatives":[{"op":"neq","value":"blocked"}]}]`)
	h.assertSaved(ref, "rules", []any{values.Map{
		"field":        "workStatus",
		"alternatives": []any{values.Map{"op": "neq", "value": "blocked"}},
	}})
	h.edit("defaultOn")
	h.assertSaved(ref, "defaultOn", true)
}
