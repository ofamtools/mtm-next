package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestContextualSettingsFormNavigation(t *testing.T) {
	h := newContextualSettingsFormHarness(t)
	initial := h.record().Ref()
	assertContextualSettingsForm(t, h, initial)

	h.key("j")
	next := h.record().Ref()
	if next == initial {
		t.Fatal("j did not move the settings selection")
	}
	assertContextualSettingsForm(t, h, next)
	h.key("k")
	assertContextualSettingsForm(t, h, initial)

	for _, key := range []string{"l", "right", "tab", "enter"} {
		h.key(key)
		if h.region().ID() != "contextual_settings/details" {
			t.Fatalf("%s focused %s, want the setting form", key, h.region().ID())
		}
		h.key("shift+tab")
		if h.region().ID() != "contextual_settings/settings" {
			t.Fatalf("shift+tab focused %s, want the settings list", h.region().ID())
		}
	}

	h.key("/")
	h.key("l")
	h.key("q")
	if input, editing := h.region().Input(); !editing || input.Value() != "lq" || h.region().ID() != "contextual_settings/settings" {
		t.Fatal("follower and close bindings intercepted the active settings filter")
	}
	h.key("ctrl+c")

	for _, close := range []struct {
		key   string
		right bool
	}{{"esc", true}, {"q", false}, {"ctrl+w", true}} {
		background := h.screen.Layers()[0].Page()
		backgroundRegion, _ := background.FocusedRegion()
		backgroundRecord, _ := backgroundRegion.Selected()
		h.key("j")
		if close.right {
			h.key("tab")
			h.key("j")
		}
		h.key(close.key)
		h.assertView("index", 0)
		if current := h.record(); current.Ref() != backgroundRecord.Ref() || h.region().ID() != backgroundRegion.ID() {
			t.Fatalf("%s changed the background selection or focus to %s in %s", close.key, current.Ref(), h.region().ID())
		}
		h.key("g")
		h.key(",")
	}
}

func TestContextualSettingsFormEditsAndSwitchesView(t *testing.T) {
	h := newContextualSettingsFormHarness(t)

	boolean := selectContextualSettingsFormRecord(h, "portal.navSpacing")
	h.edit("value")
	h.assertView("contextual_settings", 1)
	if _, editing := h.region().Input(); editing {
		t.Fatal("boolean toggle opened a text input")
	}
	h.assertSaved(boolean, "value", false)

	number := selectContextualSettingsFormRecord(h, "details.listWidth")
	h.edit("value")
	if _, editing := h.region().Input(); !editing {
		t.Fatal("numeric value did not open an editor")
	}
	h.key("ctrl+w")
	h.assertView("contextual_settings", 1)
	if input, editing := h.region().Input(); !editing || input.Value() != "" {
		t.Fatal("ctrl+w did not stay in the active numeric input")
	}
	h.text("35")
	h.key("enter")
	h.assertSaved(number, "value", float64(35))

	h.edit("description")
	h.key("ctrl+u")
	h.key("q")
	h.assertView("contextual_settings", 1)
	if input, editing := h.region().Input(); !editing || input.Value() != "q" {
		t.Fatal("q did not stay in the active text input")
	}
	h.key("esc")
	h.assertView("contextual_settings", 1)
	if input, editing := h.region().Input(); !editing || input.Mode() != "normal" {
		t.Fatal("escape did not switch the active text input to normal mode")
	}
	h.key("esc")
	h.assertView("contextual_settings", 1)
	if _, editing := h.region().Input(); editing {
		t.Fatal("escape did not cancel the text input")
	}
	h.editText("description", "Updated contextual setting")
	h.assertSaved(number, "description", "Updated contextual setting")

	const options = "custom.contextualOptions"
	if _, err := h.proto.Config().Create("setting", values.Map{
		"key": options, "value": []string{"one"}, "options": []string{"one", "two", "three"},
	}); err != nil {
		t.Fatal(err)
	}
	list := selectContextualSettingsFormRecord(h, options)
	h.edit("value")
	h.assertView("multi_picker", 2)
	h.pickValue("two", "space")
	h.key("ctrl+s")
	h.assertView("contextual_settings", 1)
	h.assertSaved(list, "value", []any{"one", "two"})

	choice := selectContextualSettingsFormRecord(h, "table.queryHeader")
	h.edit("value")
	h.assertView("modal.picker", 2)
	h.key("esc")
	h.assertView("contextual_settings", 1)
	if h.region().ID() != "contextual_settings/details" {
		t.Fatalf("dismissing the nested picker focused %s", h.region().ID())
	}
	assertContextualSettingsForm(t, h, choice)
	h.key("enter")
	h.assertView("modal.picker", 2)
	h.pickValue("modal", "enter")
	h.assertView("contextual_settings", 1)
	if h.region().ID() != "contextual_settings/details" {
		t.Fatalf("confirming the nested picker focused %s", h.region().ID())
	}
	assertContextualSettingsForm(t, h, choice)
	h.assertSaved(choice, "value", "modal")

	view := selectContextualSettingsFormRecord(h, "settings.contextualView")
	if choices := h.record().Field("value").Choices; len(choices) != 2 || choices[0].Value != "edit" || choices[1].Value != "show" {
		t.Fatalf("contextual view choices = %v, want edit and show", choices)
	}
	h.edit("value")
	h.assertView("contextual_settings", 1)
	if r := h.region(); r.ID() != "contextual_settings/details" || r.Kind() != values.RegionDetail || r.ViewKey() != "show" || r.LocalMode() != "browse" {
		t.Fatalf("switching to show focused %s (%s, %s, %s)", r.ID(), r.Kind(), r.ViewKey(), r.LocalMode())
	}
	showRendered := false
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if strings.HasPrefix(node.ID, "z1/contextual_settings/details/") && node.Facts["layout"] != nil && node.Props["fieldNames"] != nil {
			showRendered = true
			break
		}
	}
	if !showRendered {
		t.Fatal("the contextual settings overlay did not render Show")
	}
	h.assertSaved(view, "value", "show")

	h.screen = detailsField(t, h.proto, h.screen, "value")
	h.key("e")
	h.assertView("contextual_settings", 1)
	if h.region().ID() != "contextual_settings/details" {
		t.Fatalf("switching back to edit focused %s", h.region().ID())
	}
	assertContextualSettingsForm(t, h, view)
	h.assertSaved(view, "value", "edit")
}

func newContextualSettingsFormHarness(t *testing.T) *configEditorHarness {
	t.Helper()
	dir := t.TempDir()
	proto, _ := openConfiguredPrototype(t, dir)
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	h := &configEditorHarness{t: t, proto: proto, dir: dir, screen: proto.UI().Mount(page)}
	h.key("g")
	h.key(",")
	h.assertView("contextual_settings", 1)
	if h.region().ID() != "contextual_settings/settings" {
		t.Fatalf("g , focused %s, want settings list", h.region().ID())
	}
	return h
}

func selectContextualSettingsFormRecord(h *configEditorHarness, id string) values.Ref {
	h.t.Helper()
	ref := values.Ref{Kind: "setting", ID: id}
	h.step(values.CommandEvent{Command: values.Command{Verb: "page.selectRecord", Args: values.Args{
		"ref": ref, "region": "settings", "focus": "details",
	}}})
	assertContextualSettingsForm(h.t, h, ref)
	return ref
}

func assertContextualSettingsForm(t *testing.T, h *configEditorHarness, ref values.Ref) {
	t.Helper()
	const id = "contextual_settings/details"
	r, _ := h.screen.Top().Page().RegionByID(id)
	rec, _ := r.Selected()
	if r.Kind() != values.RegionForm || r.ViewKey() != "edit" || r.LocalMode() != "config-edit" || rec.Ref() != ref {
		t.Fatalf("details contains %s (%s, %s, %s), want %s in the config edit form", rec.Ref(), r.Kind(), r.ViewKey(), r.LocalMode(), ref)
	}
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if node.Kind == "form" && strings.HasPrefix(node.ID, "z1/"+id+"/") && node.Ref != nil && node.Ref.Kind == ref.Kind && node.Ref.ID == ref.ID {
			return
		}
	}
	t.Fatalf("no projected edit form for %s", ref)
}
