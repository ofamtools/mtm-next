package subsystems_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestConfigEditorMultiSelect(t *testing.T) {
	h := newConfigEditorHarness(t)
	ref := values.Ref{Kind: "binding", ID: "multi-test"}
	_, err := h.proto.Config().Create(ref.Kind, values.Map{
		"id": ref.ID, "nounKind": "app", "keys": []string{"f23"}, "verb": "app.help",
		"exceptModes": []string{"browse", "extension-mode"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.selectRecord(ref)
	if got := h.record().Field("exceptModes").Kind; got != values.FieldMulti {
		t.Fatalf("exceptModes kind = %q", got)
	}
	h.edit("exceptModes")
	h.assertView("multi_picker", 1)
	if frame := h.frame.String(); !strings.Contains(frame, "[x]") || !strings.Contains(frame, "[ ]") {
		t.Fatalf("picker does not show both check states\n%s", frame)
	}
	h.filter("browse")
	if count := h.region().Nav().VisibleItems().Len(); count >= h.region().Nav().Items().Len() {
		t.Fatal("filter did not narrow the picker")
	}
	h.pickValue("browse", "space")
	h.filter("terminal")
	h.pickValue("terminal", "space")
	h.key("enter")
	h.assertView("configs", 0)
	h.assertSaved(ref, "exceptModes", []any{"extension-mode", "terminal"})

	h.edit("exceptModes")
	h.filter("terminal")
	h.pickValue("terminal", "space")
	h.key("esc")
	h.assertView("configs", 0)
	h.assertSaved(ref, "exceptModes", []any{"extension-mode", "terminal"})

	h.edit("exceptModes")
	h.pickValue("extension-mode", "space")
	h.pickValue("terminal", "space")
	h.filter("no-matching-option")
	if !h.region().Nav().VisibleItems().Empty() {
		t.Fatal("expected empty filtered picker")
	}
	h.key("enter")
	h.assertView("configs", 0)
	h.assertSaved(ref, "exceptModes", []any{})
}

func TestConfigEditorChoiceAndBool(t *testing.T) {
	h := newConfigEditorHarness(t)
	setting := values.Ref{Kind: "setting", ID: "table.queryHeader"}
	h.selectRecord(setting)
	h.edit("value")
	h.assertView("modal.picker", 1)
	h.pickValue("modal", "enter")
	h.assertView("configs", 0)
	h.assertSaved(setting, "value", "modal")

	setting.ID = "portal.navSpacing"
	h.selectRecord(setting)
	h.edit("value")
	h.assertView("configs", 0)
	if _, ok := h.region().Input(); ok {
		t.Fatal("boolean edit opened a text input")
	}
	h.assertSaved(setting, "value", false)
	h.key("enter")
	h.assertSaved(setting, "value", true)
}

func TestConfigEditorAllKindsAndPersistence(t *testing.T) {
	h := newConfigEditorHarness(t)
	wantKinds := []string{"noun", "page", "verb", "binding", "route", "theme", "setting", "handler"}
	var kinds []string
	for _, group := range h.region().Nav().Groups() {
		rec, ok := group.Items.At(0)
		if !ok {
			t.Fatalf("empty config group %s", group.Label)
		}
		kinds = append(kinds, rec.Kind())
	}
	if !slices.Equal(kinds, wantKinds) {
		t.Fatalf("config kinds = %v, want %v", kinds, wantKinds)
	}

	noun := values.Ref{Kind: "noun", ID: "note"}
	h.selectRecord(noun)
	h.editText("paths", `{"owner":["task","project"]}`)
	h.assertSaved(noun, "paths", values.Map{"owner": []any{"task", "project"}})
	h.edit("parent")
	h.assertView("ref_picker", 1)
	h.filter("task")
	h.pick("kind", "task", "enter")
	h.assertSaved(noun, "parent", "task")

	page := values.Ref{Kind: "page", ID: "show"}
	h.selectRecord(page)
	h.edit("presentation")
	h.assertView("modal.picker", 1)
	h.pickValue("overlay", "enter")
	h.assertSaved(page, "presentation", "overlay")
	h.editText("titleFrom", "param.heading")
	h.assertSaved(page, "titleFrom", "param.heading")
	h.editText("regions", `[{"id":"content","kind":"detail","viewKey":"show","source":{"from":"record"}}]`)
	h.assertSaved(page, "regions", []any{values.Map{
		"id": "content", "kind": "detail", "viewKey": "show", "source": values.Map{"from": "record"},
	}})

	legacyPage := values.Ref{Kind: "page", ID: "日本語"}
	legacyPath := filepath.Join(h.dir, "pages", legacyPage.ID+".json")
	if err := os.WriteFile(legacyPath, []byte(`{"title":"Existing page"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	h.selectRecord(legacyPage)
	h.editText("title", "Updated page")
	h.assertSaved(legacyPage, "title", "Updated page")
	if raw, err := os.ReadFile(legacyPath); err != nil || !strings.Contains(string(raw), "Updated page") {
		t.Fatalf("existing page file was not updated: %s (%v)", raw, err)
	}

	verb := values.Ref{Kind: "verb", ID: "app.help"}
	h.selectRecord(verb)
	h.editText("description", "Show the available commands")
	h.assertSaved(verb, "description", "Show the available commands")

	binding := findBinding(t, h.proto.Config(), "app.help").Ref()
	h.selectRecord(binding)
	h.editText("args", `{"title":"Help","scopes":["page","region"]}`)
	h.assertSaved(binding, "args", values.Map{"title": "Help", "scopes": []any{"page", "region"}})

	route := values.Ref{Kind: "route", ID: "/editor-test"}
	if _, err := h.proto.Config().Create(route.Kind, values.Map{"path": route.ID}); err != nil {
		t.Fatal(err)
	}
	h.selectRecord(route)
	h.editText("priority", "25")
	h.assertSaved(route, "priority", float64(25))

	theme := values.Ref{Kind: "theme", ID: "default"}
	h.selectRecord(theme)
	h.editText("tones", `{"focus":{"bold":true}}`)
	h.assertSaved(theme, "tones", values.Map{"focus": values.Map{"bold": true}})

	handler := values.Ref{Kind: "handler", ID: "system-html"}
	h.selectRecord(handler)
	h.edit("mediaKinds")
	h.assertView("multi_picker", 1)
	h.pickValue("markdown", "space")
	h.key("enter")
	h.assertSaved(handler, "mediaKinds", []any{"markdown"})
}

func TestConfigEditorCreateFromKindPicker(t *testing.T) {
	h := newConfigEditorHarness(t)
	wantKinds := []string{"noun", "page", "verb", "binding", "route", "theme", "setting", "handler"}
	h.key("n")
	h.assertView("modal.picker", 1)
	var kinds []string
	for _, rec := range h.region().Nav().Items().Items() {
		kinds = append(kinds, rec.Field("kind").DisplayText())
	}
	if !slices.Equal(kinds, wantKinds) {
		t.Fatalf("create picker kinds = %v, want %v", kinds, wantKinds)
	}
	h.key("esc")
	h.assertView("configs", 0)
	h.filter("no-matching-config")
	for _, kind := range wantKinds {
		h.key("n")
		h.assertView("modal.picker", 1)
		h.pickKind(kind)
		h.assertView("configs", 0)
		if h.region().ID() != "configs/editor" || h.region().FormField() != 0 {
			t.Fatalf("new %s did not focus the first field in the right-hand editor", kind)
		}
		ref := h.record().Ref()
		if ref.Kind != kind || ref.ID == "" {
			t.Fatalf("created %s, want a new %s", ref, kind)
		}
		switch kind {
		case "verb":
			h.editText("description", "A config editor test verb")
			h.assertSaved(ref, "description", "A config editor test verb")
		case "binding":
			h.editText("nounKind", "app")
			h.assertSaved(ref, "nounKind", "app")
		case "page":
			h.editText("id", "editor/new")
			ref.ID = "editor/new"
			h.editText("title", "New page")
			h.assertSaved(ref, "title", "New page")
			if _, err := h.proto.UI().Open(values.Route{View: ref.ID}); err != nil {
				t.Fatal(err)
			}
		default:
			h.assertSaved(ref, kindIDFields[kind], ref.ID)
		}
	}
}

var kindIDFields = map[string]string{
	"noun": "kind", "page": "id", "verb": "id", "binding": "id",
	"route": "path", "theme": "name", "setting": "key", "handler": "id",
}

type configEditorHarness struct {
	t      *testing.T
	proto  *subsystems.Prototype
	dir    string
	screen values.Screen
	frame  values.Frame
}

func newConfigEditorHarness(t *testing.T) *configEditorHarness {
	t.Helper()
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	h := &configEditorHarness{t: t, proto: proto, dir: dir, screen: proto.UI().Mount(page)}
	h.key("5")
	h.assertView("configs", 0)
	return h
}

func (h *configEditorHarness) step(event values.InputEvent) {
	h.t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 145, Height: 37}}
	screen, frame, _, err := h.proto.Step(h.screen, event, target)
	if err != nil {
		h.t.Fatalf("step %#v: %v", event, err)
	}
	h.screen, h.frame = screen, frame
}

func (h *configEditorHarness) key(key string) {
	h.t.Helper()
	h.step(values.KeyEvent{Key: key})
}

func (h *configEditorHarness) text(text string) {
	h.t.Helper()
	h.step(values.KeyEvent{Key: "paste", Text: text})
}

func (h *configEditorHarness) assertView(view string, z int) {
	h.t.Helper()
	if got := h.screen.ActiveRoute().View; got != view || h.screen.Top().Z() != z {
		h.t.Fatalf("active route = %s (Z=%d), want %s (Z=%d)\n%s", got, h.screen.Top().Z(), view, z, h.frame.String())
	}
}

func (h *configEditorHarness) region() values.Region {
	r, _ := h.screen.Top().Page().FocusedRegion()
	return r
}

func (h *configEditorHarness) record() values.Record {
	h.t.Helper()
	r := h.region()
	record, ok := r.Selected()
	if !ok {
		h.t.Fatalf("no selected record in %s\n%s", r.ID(), h.frame.String())
	}
	return record
}

func (h *configEditorHarness) selectRecord(ref values.Ref) {
	h.t.Helper()
	h.step(values.CommandEvent{Command: values.Command{Verb: "page.selectRecord", Args: values.Args{
		"ref": ref, "region": "catalog", "focus": "editor",
	}}})
	if h.region().ID() != "configs/editor" || h.record().Ref() != ref {
		h.t.Fatalf("editor did not select %s", ref)
	}
}

func (h *configEditorHarness) edit(field string) {
	h.t.Helper()
	fields := h.record().Fields()
	for range fields {
		if fields[h.region().FormField()].Name == field {
			h.key("enter")
			return
		}
		h.key("down")
	}
	h.t.Fatalf("no %s field on %s", field, h.record().Ref())
}

func (h *configEditorHarness) editText(field, value string) {
	h.t.Helper()
	h.edit(field)
	h.key("ctrl+u")
	h.text(value)
	h.key("enter")
}

func (h *configEditorHarness) filter(query string) {
	h.t.Helper()
	h.key("/")
	h.key("ctrl+u")
	h.text(query)
	h.key("enter")
}

func (h *configEditorHarness) pickValue(value, key string) {
	h.t.Helper()
	h.pick("value", value, key)
}

func (h *configEditorHarness) pickKind(kind string) {
	h.t.Helper()
	h.pick("kind", kind, "enter")
}

func (h *configEditorHarness) pick(field, target, key string) {
	h.t.Helper()
	h.key("g")
	h.key("g")
	for range h.region().Nav().VisibleItems().Len() {
		if h.record().Field(field).DisplayText() == target {
			h.key(key)
			return
		}
		h.key("down")
	}
	h.t.Fatalf("picker has no %s %q", field, target)
}

func (h *configEditorHarness) assertSaved(ref values.Ref, field string, want any) {
	h.t.Helper()
	if got := h.record(); got.Ref() != ref || !reflect.DeepEqual(got.Field(field).Value, want) {
		h.t.Fatalf("editor %s.%s = %#v, want %#v", got.Ref(), field, got.Field(field).Value, want)
	}
	fresh, err := config.New(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	if got := mustLoad(h.t, fresh, ref).Field(field).Value; !reflect.DeepEqual(got, want) {
		h.t.Fatalf("on disk %s.%s = %#v, want %#v", ref, field, got, want)
	}
	if ref.Kind == "page" {
		files, err := filepath.Glob(filepath.Join(h.dir, "pages", "*.json"))
		if err != nil {
			h.t.Fatal(err)
		}
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				h.t.Fatal(err)
			}
			var row values.Map
			if err := json.Unmarshal(raw, &row); err != nil {
				h.t.Fatal(err)
			}
			if row["id"] == ref.ID && reflect.DeepEqual(row[field], want) {
				return
			}
		}
		h.t.Fatalf("no page JSON file contains %s.%s = %#v", ref, field, want)
	}
	file := filepath.Join(h.dir, ref.Kind+"s.json")
	row, ok := rowWith(readRows(h.t, file), kindIDFields[ref.Kind], ref.ID)
	if !ok || !reflect.DeepEqual(row[field], want) {
		h.t.Fatalf("%s %s.%s = %#v, want %#v", file, ref, field, row[field], want)
	}
}
