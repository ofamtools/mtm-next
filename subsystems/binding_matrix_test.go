package subsystems_test

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestBindingMatrixWorkbench(t *testing.T) {
	h := newConfigEditorHarness(t)
	for _, rule := range []values.Map{
		{"id": "matrix-one", "nounKind": "task", "keys": []string{"g", "p"}, "verb": "record.inspect"},
		{"id": "matrix-two", "nounKind": "task", "keys": []string{"ctrl+p"}, "verb": "record.inspect"},
		{"id": "matrix-three", "nounKind": "task", "keys": []string{"x", "p"}, "verb": "record.inspect", "when": "facts.hasSelection"},
	} {
		if _, err := h.proto.Config().Create("binding", rule); err != nil {
			t.Fatal(err)
		}
	}
	command := func(verb string, args values.Args) {
		h.step(values.CommandEvent{Command: values.Command{Verb: verb, Args: args}})
	}
	command("bindingMatrix.open", values.Args{"nounKind": "task", "mode": "browse"})
	h.assertView("binding_keyboard", 1)
	cap := func(key string) values.KeyboardKey {
		t.Helper()
		region, _ := h.screen.Top().Page().RegionByID(h.screen.Top().Page().Route().Key() + "/actions")
		record, ok := region.Selected()
		if !ok {
			t.Fatalf("no action row\n%s", h.frame.String())
		}
		board, err := values.DecodeKeyboard(record.Field("keyboard").Value)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range board.Rows {
			for _, item := range row.Keys {
				if item.Key == key {
					return item
				}
			}
		}
		for _, item := range board.OtherKeys {
			if item.Key == key {
				return item
			}
		}
		t.Fatalf("no cap %s", key)
		return values.KeyboardKey{}
	}
	if got := cap("g"); got.State != "prefix" || got.Badge == "" {
		t.Fatalf("prefix cap: %+v", got)
	}
	command("bindingMatrix.enter", values.Args{"key": "g"})
	raw, err := json.Marshal(h.screen.Top().Page().Route().Params["matrix"])
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Prefix []string `json:"prefix"`
	}
	if err = json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Prefix) != 1 || state.Prefix[0] != "g" {
		t.Fatalf("prefix=%v", state.Prefix)
	}
	if got := cap("p"); got.State != "dimmed" {
		t.Fatalf("bound suffix: %+v", got)
	}

	h.key("f")
	if got := cap("p"); got.State != "highlighted" {
		t.Fatalf("used flip: %+v\n%s", got, h.frame.String())
	}
	h.key("backspace")
	h.key("tab")
	if h.screen.Top().Page().FocusID() != h.screen.Top().Page().Route().Key()+"/actions" {
		t.Fatalf("Tab focus = %s", h.screen.Top().Page().FocusID())
	}
	region, _ := h.screen.Top().Page().RegionByID(h.screen.Top().Page().Route().Key() + "/actions")
	for _, row := range region.Nav().VisibleItems().Items() {
		if row.Field("verb").DisplayText() == "record.inspect" {
			command("page.selectRecord", values.Args{"ref": row.Ref(), "region": "actions"})
			break
		}
	}
	beforeRegion, _ := h.screen.Top().Page().RegionByID(h.screen.Top().Page().Route().Key() + "/actions")
	beforeRecord, _ := beforeRegion.Selected()
	before := beforeRecord.Field("keys").DisplayText()
	h.key("enter")
	if !strings.Contains(h.screen.Top().Page().Route().Params["title"].(string), "· actions ·") {
		t.Fatal("list.accept did not activate Actions mode")
	}
	h.key("n")
	afterRegion, _ := h.screen.Top().Page().RegionByID(h.screen.Top().Page().Route().Key() + "/actions")
	afterRecord, _ := afterRegion.Selected()
	if got := afterRecord.Field("keys").DisplayText(); got == before || afterRecord.Ref() != beforeRecord.Ref() {
		t.Fatalf("alternative did not cycle while retaining action: %q / %q", before, got)
	}
	command("bindingMatrix.change", values.Args{"key": "p", "probe": true})
	if got := cap("p"); got.State != "depressed" {
		t.Fatalf("probe state: %+v", got)
	}
	region, _ = h.screen.Top().Page().RegionByID(h.screen.Top().Page().Route().Key() + "/actions")
	if region.Nav().VisibleItems().Len() < 3 {
		t.Fatalf("all combos missing: %d", region.Nav().VisibleItems().Len())
	}
	h.key("ctrl+p")
	if got := cap("ctrl"); got.State != "depressed" {
		t.Fatalf("physical modifier capture: %+v", got)
	}
	h.key("esc")
	command("bindingMatrix.change", values.Args{"key": "v", "prefix": true, "focus": "keyboard"})
	command("bindingMatrix.create", values.Args{"key": "b"})
	h.assertView("binding_create", 2)
	record := h.record()
	if got := record.Field("keys").DisplayText(); !strings.Contains(got, "v") || !strings.Contains(got, "b") {
		t.Fatalf("prefill: %q", got)
	}
	if record.Field("nounKind").DisplayText() != "task" {
		t.Fatalf("context prefill: %v", record.Raw())
	}
	if !strings.Contains(h.frame.String(), "not registered in the catalog") {
		t.Fatalf("diagnostics absent:\n%s", h.frame.String())
	}
	focusBindingField(t, h, "verb")
	h.key("e")
	if h.screen.Top().Z() != 3 {
		t.Fatalf("verb ref picker did not open: %s", h.frame.String())
	}
	_, picker := h.screen.Top().Page().FocusedLeaf()
	h.screen = h.screen.UpdateRegion(picker.ID(), func(r values.Region) values.Region {
		return r.FocusChoice(values.Ref{Kind: "verb", ID: "record.inspect"})
	})
	h.key("enter")
	h.assertView("binding_create", 2)
	if got := h.record().Field("verb").DisplayText(); got != "record.inspect" {
		t.Fatalf("picked verb = %q", got)
	}
	h.key("enter")
	h.assertView("binding_keyboard", 1)
	saved, err := h.proto.Config().Load(record.Ref())
	if err != nil || saved.Field("verb").DisplayText() != "record.inspect" {
		t.Fatalf("saved binding = %v, %v", saved, err)
	}
	if got := cap("b"); got.Facts["bound"] != true {
		t.Fatalf("saved binding occupancy was not refreshed: %+v", got)
	}

}
