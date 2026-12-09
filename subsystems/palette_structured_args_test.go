package subsystems_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type mapSettings map[string]any

func (m mapSettings) String(key, fallback string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return fallback
}

func (m mapSettings) Bool(key string, fallback bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return fallback
}

func (m mapSettings) Int(key string, fallback int) int {
	if v, ok := m[key].(int); ok {
		return v
	}
	return fallback
}

func stepCmd(t *testing.T, proto *subsystems.Prototype, screen values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 32}}
	next, _, _, err := proto.Step(screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target)
	if err != nil {
		t.Fatalf("cmd %s: %v", verb, err)
	}
	return next
}

func TestStructuredObjectEditorPersistsSettingWithoutRawJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	ref := values.Ref{Kind: "setting", ID: "theme.scopePalettes"}
	editPage, err := proto.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(editPage)

	// Move to the "value" field on setting:theme.scopePalettes.
	rec := mustLoad(t, proto.Config(), ref)
	valueIdx := slices.IndexFunc(rec.Fields(), func(f values.Field) bool { return f.Name == "value" })
	if valueIdx < 0 {
		t.Fatal("setting missing value field")
	}
	for range valueIdx {
		screen = prototypeKey(t, proto, screen, "j", "")
	}

	// Open structured object_editor without typing raw JSON.
	screen = stepCmd(t, proto, screen, "form.editField", values.Args{"objectEditor": "object_editor"})
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "object_editor" {
		t.Fatalf("expected object_editor modal, got Z=%d view=%s", screen.Top().Z(), screen.ActiveRoute().View)
	}

	// Add "task" -> "nord", add "lane" -> "solarized", rename "lane" -> "portal", edit "task" -> "dracula", delete "portal".
	screen = stepCmd(t, proto, screen, "structured.add", nil)
	screen = prototypeKey(t, proto, screen, "paste", "task")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "paste", "nord")
	screen = prototypeKey(t, proto, screen, "enter", "")

	screen = stepCmd(t, proto, screen, "structured.add", nil)
	screen = prototypeKey(t, proto, screen, "paste", "lane")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "paste", "solarized")
	screen = prototypeKey(t, proto, screen, "enter", "")

	screen = stepCmd(t, proto, screen, "structured.rename", nil)
	screen = prototypeKey(t, proto, screen, "ctrl+u", "")
	screen = prototypeKey(t, proto, screen, "paste", "portal")
	screen = prototypeKey(t, proto, screen, "enter", "")

	// Cursor is on "portal" (index 0); move down to "task" (index 1) and edit via Enter.
	screen = prototypeKey(t, proto, screen, "j", "")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = prototypeKey(t, proto, screen, "ctrl+u", "")
	screen = prototypeKey(t, proto, screen, "paste", "dracula")
	screen = prototypeKey(t, proto, screen, "enter", "")

	// Move back up to "portal" and delete it.
	screen = prototypeKey(t, proto, screen, "k", "")
	screen = stepCmd(t, proto, screen, "structured.delete", nil)

	// Close modal and verify persisted setting map.
	screen = prototypeKey(t, proto, screen, "esc", "")
	if screen.Top().Z() != 0 {
		t.Fatalf("Esc did not close object_editor: Z=%d", screen.Top().Z())
	}
	loaded := mustLoad(t, proto.Config(), ref)
	want := values.Map{"task": "dracula"}
	if !reflect.DeepEqual(loaded.Field("value").Value, want) {
		t.Fatalf("persisted theme.scopePalettes = %#v, want %#v", loaded.Field("value").Value, want)
	}
}

func TestStructuredListEditorPersistsSliceMutationsWithoutRawJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	ref := values.Ref{Kind: "noun", ID: "task"}
	editPage, err := proto.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(editPage)
	rec := mustLoad(t, proto.Config(), ref)
	colsIdx := slices.IndexFunc(rec.Fields(), func(f values.Field) bool { return f.Name == "defaultColumns" })
	if colsIdx < 0 {
		t.Fatal("noun:task missing defaultColumns field")
	}
	for range colsIdx {
		screen = prototypeKey(t, proto, screen, "j", "")
	}

	screen = stepCmd(t, proto, screen, "form.editField", values.Args{"listEditor": "list_editor"})
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "list_editor" {
		t.Fatalf("expected list_editor modal, got Z=%d view=%s", screen.Top().Z(), screen.ActiveRoute().View)
	}

	// Replace with two known items via structured.rawJson, then add + moveUp + delete natively.
	screen = stepCmd(t, proto, screen, "structured.rawJson", values.Args{"json": `["title","workStatus"]`})
	screen = stepCmd(t, proto, screen, "structured.add", nil)
	screen = prototypeKey(t, proto, screen, "paste", "priority")
	screen = prototypeKey(t, proto, screen, "enter", "")
	screen = stepCmd(t, proto, screen, "structured.moveUp", nil)
	screen = prototypeKey(t, proto, screen, "j", "")
	screen = stepCmd(t, proto, screen, "structured.delete", nil)
	screen = prototypeKey(t, proto, screen, "esc", "")

	loaded := mustLoad(t, proto.Config(), ref)
	want := []any{"title", "priority"}
	if !reflect.DeepEqual(loaded.Field("defaultColumns").Value, want) {
		t.Fatalf("persisted defaultColumns = %#v, want %#v", loaded.Field("defaultColumns").Value, want)
	}
}

func TestPaletteStructuredArgsFormNativeControlsValidationAndRawFallback(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task, err := proto.Records().Create("task", values.Map{"title": "Structured args target"})
	if err != nil {
		t.Fatal(err)
	}
	// Register a composite verb with bool, enum, object, list, and required string params.
	_, err = proto.Catalog().Writer().RegisterVerb(values.VerbSpec{
		ID:          "demo.configure",
		Description: "Configure target with typed parameters",
		Params: []values.ParamSpec{
			{Name: "label", Type: "string", Required: true},
			{Name: "enabled", Type: "bool"},
			{Name: "mode", Type: "enum", Enum: []string{"fast", "safe", "strict"}},
			{Name: "metadata", Type: "object"},
			{Name: "tags", Type: "list"},
		},
		ComposedOf: []values.StepSpec{
			{Verb: "record.set", Args: values.Args{"record": task.Ref(), "field": "title", "value": ".label"}},
			{Verb: "record.set", Args: values.Args{"record": task.Ref(), "field": "forAgent", "value": ".enabled"}},
			{Verb: "record.set", Args: values.Args{"record": task.Ref(), "field": "priority", "value": ".mode"}},
			{Verb: "record.set", Args: values.Args{"record": task.Ref(), "field": "metadata", "value": ".metadata"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	origin := proto.UI().Mount(page)

	openDemoArgs := func(base values.Screen) values.Screen {
		t.Helper()
		s := prototypeKey(t, proto, base, ":", "")
		s = prototypeKey(t, proto, s, "paste", "demo.configure")
		s = prototypeKey(t, proto, s, "enter", "")
		if s.ActiveRoute().View != "arguments" || s.Top().Z() != 2 {
			t.Fatalf("demo.configure did not open arguments form: %s", s.FormatSummary())
		}
		return s
	}

	// 1. Submitting with missing required "label" reports a validation error and stays open.
	formScreen := openDemoArgs(origin)
	formScreen = stepCmd(t, proto, formScreen, "form.submit", nil)
	if formScreen.Top().Z() != 2 || !slices.ContainsFunc(formScreen.Notifications(), func(n values.Toast) bool {
		return n.Tone == "error" && strings.Contains(n.Message, "label")
	}) {
		t.Fatalf("missing required arg did not fail cleanly: Z=%d toasts=%+v", formScreen.Top().Z(), formScreen.Notifications())
	}

	// 2. Edit every param natively:
	// - label (string -> TextInput)
	formScreen = prototypeKey(t, proto, formScreen.ClearToasts(), "enter", "")
	formScreen = prototypeKey(t, proto, formScreen, "paste", "Configured natively")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")

	// - enabled (bool -> immediate toggle on Enter, zero TextInput)
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")

	// - mode (enum -> modal.picker, choose "strict")
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	if formScreen.ActiveRoute().View != "modal.picker" {
		t.Fatalf("enum param did not open modal.picker: %s", formScreen.FormatSummary())
	}
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	if formScreen.ActiveRoute().View != "arguments" {
		t.Fatalf("modal.picker did not return to arguments: %s", formScreen.FormatSummary())
	}

	// - metadata (object -> object_editor, add key "env" = "staging" without raw JSON)
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	if formScreen.ActiveRoute().View != "object_editor" {
		t.Fatalf("object param did not open object_editor: %s", formScreen.FormatSummary())
	}
	formScreen = stepCmd(t, proto, formScreen, "structured.add", nil)
	formScreen = prototypeKey(t, proto, formScreen, "paste", "env")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	formScreen = prototypeKey(t, proto, formScreen, "paste", "staging")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	formScreen = prototypeKey(t, proto, formScreen, "esc", "")
	if formScreen.ActiveRoute().View != "arguments" {
		t.Fatalf("object_editor Esc did not return to arguments: %s", formScreen.FormatSummary())
	}

	// - tags (list -> list_editor, add "release")
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	if formScreen.ActiveRoute().View != "list_editor" {
		t.Fatalf("list param did not open list_editor: %s", formScreen.FormatSummary())
	}
	formScreen = stepCmd(t, proto, formScreen, "structured.add", nil)
	formScreen = prototypeKey(t, proto, formScreen, "paste", "release")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	formScreen = prototypeKey(t, proto, formScreen, "esc", "")

	// - Move to Submit row (j) and press Enter to run the command!
	formScreen = prototypeKey(t, proto, formScreen, "j", "")
	formScreen = prototypeKey(t, proto, formScreen, "enter", "")
	if formScreen.Top().Z() != 0 {
		t.Fatalf("structured arguments submit did not close overlays: Z=%d toasts=%+v", formScreen.Top().Z(), formScreen.Notifications())
	}

	updated, err := proto.Records().Load(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title() != "Configured natively" {
		t.Errorf("title = %q, want Configured natively", updated.Title())
	}
	if enabled, _ := updated.Field("forAgent").AsBool(); !enabled {
		t.Errorf("forAgent = %v, want true", updated.Field("forAgent").Value)
	}
	if got := updated.Field("priority").DisplayText(); got != "strict" {
		t.Errorf("priority = %q, want strict", got)
	}
	if got := updated.Field("metadata").Value; !reflect.DeepEqual(got, values.Map{"env": "staging"}) {
		t.Errorf("metadata = %#v, want map[env:staging]", got)
	}

	// 3. Raw JSON escape hatch (form.rawJson) still accepts raw JSON directly.
	rawScreen := openDemoArgs(origin)
	rawScreen = stepCmd(t, proto, rawScreen, "form.rawJson", nil)
	rawScreen = prototypeKey(t, proto, rawScreen, "paste", `{"label":"Via raw JSON","enabled":false,"mode":"fast","metadata":{"via":"raw"}}`)
	rawScreen = prototypeKey(t, proto, rawScreen, "enter", "")
	if rawScreen.Top().Z() != 0 {
		t.Fatalf("raw JSON fallback did not invoke command: Z=%d toasts=%+v", rawScreen.Top().Z(), rawScreen.Notifications())
	}
	updated, err = proto.Records().Load(task.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title() != "Via raw JSON" || updated.Field("priority").DisplayText() != "fast" {
		t.Fatalf("raw JSON fallback saved title=%q priority=%q", updated.Title(), updated.Field("priority").DisplayText())
	}
}

func TestPaletteStructuredArgsOptOutOpensDirectTextInput(t *testing.T) {
	t.Parallel()
	store, err := data.Open(t.TempDir() + "/mtm.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, mapSettings{"palette.structuredArgs": false})
	task, err := proto.Records().Create("task", values.Map{"title": "Legacy opt-out"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	screen = prototypeKey(t, proto, screen, ":", "")
	screen = prototypeKey(t, proto, screen, "paste", "record.set")
	screen = prototypeKey(t, proto, screen, "enter", "")
	if screen.ActiveRoute().View != "arguments" || screen.Top().Z() != 2 {
		t.Fatalf("record.set did not open arguments: %s", screen.FormatSummary())
	}
	region, _ := screen.Top().Page().FocusedRegion()
	if _, hasInput := region.Input(); !hasInput {
		t.Fatal("palette.structuredArgs=false did not open direct TextInput")
	}
	screen = prototypeKey(t, proto, screen, "paste", `field=title value="Updated legacy"`)
	screen = prototypeKey(t, proto, screen, "enter", "")
	loaded, err := proto.Records().Load(task.Ref())
	if err != nil || loaded.Title() != "Updated legacy" || screen.Top().Z() != 0 {
		t.Fatalf("legacy opt-out submit failed: title=%q err=%v Z=%d", loaded.Title(), err, screen.Top().Z())
	}
}
