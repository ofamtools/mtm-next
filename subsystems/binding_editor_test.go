package subsystems_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func bindingEditorHarness(t *testing.T, surface string) (*configEditorHarness, values.Ref) {
	t.Helper()
	h := newConfigEditorHarness(t)
	ref := values.Ref{Kind: "binding", ID: "binding-editor-test"}
	if _, err := h.proto.Config().Create(ref.Kind, values.Map{"id": ref.ID, "nounKind": "app", "keys": []string{"f23"}, "verb": "app.help"}); err != nil {
		t.Fatal(err)
	}
	if surface == "configs" {
		h.selectRecord(ref)
	} else {
		h.step(values.CommandEvent{Command: values.Command{Verb: "designer.open", Args: values.Args{"definition": ref}}})
		h.key("tab")
	}
	return h, ref
}

func focusBindingField(t *testing.T, h *configEditorHarness, name string) values.Region {
	t.Helper()
	_, initial := h.screen.Top().Page().FocusedLeaf()
	if initial.Kind() != values.RegionForm {
		h.step(values.CommandEvent{Command: values.Command{Verb: "form.firstField"}})
	}
	for i := 0; i < 100; i++ {
		_, r := h.screen.Top().Page().FocusedLeaf()
		rec, ok := r.ActiveDetailRecord()
		if ok {
			fields := rec.Fields()
			if r.Kind() != values.RegionForm {
				fields = rec.DetailFields()
			}
			if r.FormField() < len(fields) && fields[r.FormField()].Name == name {
				return r
			}
		}
		h.step(values.CommandEvent{Command: values.Command{Verb: "form.nextField"}})
	}
	_, r := h.screen.Top().Page().FocusedLeaf()
	t.Fatalf("cannot focus %s in %s (%s)", name, r.ID(), r.LocalMode())
	return r
}

func TestBindingEditorChordCapture(t *testing.T) {
	for _, surface := range []string{"configs", "studio"} {
		t.Run(surface, func(t *testing.T) {
			h, ref := bindingEditorHarness(t, surface)
			for _, keys := range [][]string{{"ctrl+k"}, {"g", ","}, {"ctrl+w", "h"}, {"enter", "space", "ctrl+c", "?"}} {
				focusBindingField(t, h, "keys")
				h.key("alt+c")
				for _, key := range keys {
					h.key(key)
				}
				_, r := h.screen.Top().Page().FocusedLeaf()
				input, ok := r.Input()
				if !ok || input.Mode() != "chord" {
					t.Fatalf("capture not active: %v %q", ok, input.Mode())
				}
				want := values.Field{Kind: values.FieldList, Value: keys}.DisplayText()
				got, err := (values.Field{Kind: values.FieldList}).ParseText(input.Value())
				if err != nil || !reflect.DeepEqual(got, keys) {
					t.Fatalf("captured %s want %s (%v)", input.Value(), want, err)
				}
				if surface == "configs" {
					live, _ := h.proto.Config().Load(ref)
					if reflect.DeepEqual(live.Field("keys").Value, got) {
						t.Fatal("capture persisted before finish")
					}
				}
				h.key("ctrl+s")
				_, r = h.screen.Top().Page().FocusedLeaf()
				rec, _ := r.ActiveDetailRecord()
				if got := rec.Field("keys").DisplayText(); got != want {
					t.Fatalf("saved %q want %q", got, want)
				}
			}
			focusBindingField(t, h, "keys")
			h.key("alt+c")
			h.key("x")
			h.key("esc")
			_, r := h.screen.Top().Page().FocusedLeaf()
			if _, ok := r.Input(); ok {
				t.Fatal("cancel retained input")
			}
			h.key("alt+e")
			h.key("ctrl+u")
			h.text(`["esc","ctrl+s"]`)
			h.key("enter")
			_, r = h.screen.Top().Page().FocusedLeaf()
			rec, _ := r.ActiveDetailRecord()
			if got := rec.Field("keys").DisplayText(); got != "esc, ctrl+s" {
				t.Fatalf("manual reserved key edit: %q", got)
			}
		})
	}
}

func TestBindingEditorChordCaptureOptOut(t *testing.T) {
	h, _ := bindingEditorHarness(t, "configs")
	setting, err := h.proto.Config().Load(values.Ref{Kind: "setting", ID: "bindings.chordCapture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", false); err != nil {
		t.Fatal(err)
	}
	focusBindingField(t, h, "keys")
	h.key("alt+c")
	_, r := h.screen.Top().Page().FocusedLeaf()
	if _, ok := r.Input(); ok {
		t.Fatal("disabled capture opened input")
	}
	h.key("alt+e")
	_, r = h.screen.Top().Page().FocusedLeaf()
	if input, ok := r.Input(); !ok || input.Mode() != "insert" {
		t.Fatal("manual edit unavailable")
	}
}

func TestBindingEditorLiveReferences(t *testing.T) {
	for _, surface := range []string{"configs", "studio"} {
		t.Run(surface, func(t *testing.T) {
			h, _ := bindingEditorHarness(t, surface)
			for _, field := range []string{"mode", "nounKind", "verb", "ifSetting"} {
				focusBindingField(t, h, field)
				h.step(values.CommandEvent{Command: values.Command{Verb: "form.editField", Args: values.Args{"picker": "ref_picker"}}})
				_, picker := h.screen.Top().Page().FocusedLeaf()
				wantKind := map[string]string{"mode": "mode", "nounKind": "noun", "verb": "verb", "ifSetting": "setting"}[field]
				rows := picker.Nav().Items().Items()
				if len(rows) == 0 {
					t.Fatalf("%s has no live choices", field)
				}
				if !slices.ContainsFunc(rows, func(r values.Record) bool { return r.Kind() == wantKind }) {
					t.Fatalf("%s picker wrong kind", field)
				}
				wantID := map[string]string{"mode": "browse", "nounKind": "list", "verb": "route.open", "ifSetting": "keys.yankPaste"}[field]
				h.screen = h.screen.UpdateRegion(picker.ID(), func(r values.Region) values.Region { return r.FocusChoice(values.Ref{Kind: wantKind, ID: wantID}) })
				h.key("enter")
				_, editor := h.screen.Top().Page().FocusedLeaf()
				record, _ := editor.ActiveDetailRecord()
				if record.Raw()[field] != wantID {
					t.Fatalf("%s stored %#v want raw ID %q", field, record.Raw()[field], wantID)
				}
				if field == "verb" {
					choices := values.ResolveKeyChoices(record.Field("args"), record.Raw(), h.screen.Top().Page().Reader())
					if !slices.ContainsFunc(choices, func(c values.ChoiceOption) bool { return c.Value == "view" }) {
						t.Fatalf("args choices did not follow selected verb: %v", choices)
					}
				}
			}
			focusBindingField(t, h, "verb")
			h.step(values.CommandEvent{Command: values.Command{Verb: "form.editField", Args: values.Args{"picker": "ref_picker"}}})
			_, verbPicker := h.screen.Top().Page().FocusedLeaf()
			h.screen = h.screen.UpdateRegion(verbPicker.ID(), func(r values.Region) values.Region { return r.FocusChoice(values.Ref{Kind: "verb", ID: "app.help"}) })
			h.key("enter")
			_, editor := h.screen.Top().Page().FocusedLeaf()
			record, _ := editor.ActiveDetailRecord()
			if choices := values.ResolveKeyChoices(record.Field("args"), record.Raw(), h.screen.Top().Page().Reader()); len(choices) != 0 {
				t.Fatalf("args retained stale choices: %v", choices)
			}
			setSetting(t, h.proto, "list.typeBuffer.mode", "instant-filter")
			focusBindingField(t, h, "exceptModes")
			h.step(values.CommandEvent{Command: values.Command{Verb: "form.editField", Args: values.Args{"multiPicker": "multi_picker"}}})
			_, picker := h.screen.Top().Page().FocusedLeaf()
			if !slices.ContainsFunc(picker.Nav().Items().Items(), func(r values.Record) bool { return r.Field("value").DisplayText() == "browse" }) {
				t.Fatal("multi-picker lacks live modes")
			}
			h.key("ctrl+x")
			h.key("ctrl+a")
			_, picker = h.screen.Top().Page().FocusedLeaf()
			for _, row := range picker.Nav().Items().Items() {
				if checked, _ := row.Field("selected").AsBool(); !checked {
					t.Fatalf("Ctrl+A outside the filter did not select %s", row.Title())
				}
			}
			h.key("ctrl+x")
			h.key("ctrl+u")
			h.text("query-")
			h.key("ctrl+a")
			_, picker = h.screen.Top().Page().FocusedLeaf()
			if input, ok := picker.Input(); !ok || input.Cursor() != 0 || input.Value() != "query-" {
				t.Fatalf("Ctrl+A in filter: editor=%v cursor=%d value=%q", ok, input.Cursor(), input.Value())
			}
			h.key("alt+a")
			_, picker = h.screen.Top().Page().FocusedLeaf()
			for _, row := range picker.Nav().Items().Items() {
				checked, _ := row.Field("selected").AsBool()
				if checked != strings.Contains(strings.ToLower(row.Title()), "query-") {
					t.Fatalf("filtered toggle changed %s", row.Title())
				}
			}
			h.key("ctrl+x")
			_, picker = h.screen.Top().Page().FocusedLeaf()
			for _, row := range picker.Nav().Items().Items() {
				if checked, _ := row.Field("selected").AsBool(); checked {
					t.Fatal("clear left checked option")
				}
			}
			h.key("enter")
			if h.screen.Top().Z() != 0 {
				t.Fatal("enter did not confirm multi selection")
			}
		})
	}
}
