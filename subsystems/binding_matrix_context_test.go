package subsystems

import (
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestBindingMatrixContextUsesDispatchAndRetainsDeclarations(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "matrix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := NewPrototype(store, nil)
	for _, row := range []values.Map{
		{"id": "matrix-base", "nounKind": "list", "mode": "matrix-base", "keys": []string{"F22"}, "verb": "list.down"},
		{"id": "matrix-shadow", "nounKind": "list", "mode": "matrix-child", "keys": []string{"F22"}, "verb": "list.up"},
		{"id": "matrix-free", "nounKind": "list", "mode": "matrix-base", "keys": []string{"F23"}, "verb": "list.down"},
		{"id": "matrix-unbind", "nounKind": "list", "mode": "matrix-child", "keys": []string{"F23"}, "unbind": true},
		{"id": "matrix-guard", "nounKind": "list", "mode": "matrix-child", "keys": []string{"F24"}, "verb": "list.down", "when": "false"},
		{"id": "matrix-class", "nounKind": "list", "mode": "matrix-child", "class": "digit", "verb": "list.down"},
	} {
		if _, err := p.config.Create("binding", row); err != nil {
			t.Fatal(err)
		}
	}
	region := values.NewRegion(values.RegionSpec{ID: "items", Kind: values.RegionList, Mode: "matrix-child", BaseMode: "matrix-base"})
	page := values.NewPage(values.PageSpec{ID: "matrix-context", FocusID: "items", Regions: []values.Region{region}, Reader: p.reader, Settings: p.settings})
	screen := values.NewScreen(page, "default", values.Size{Width: 120, Height: 40})
	for _, args := range []values.Args{nil, {"nounKind": "list", "mode": "matrix-child"}} {
		got, err := p.bindingMatrixContext(screen, args)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"F23", "F24"} {
			if slices.ContainsFunc(got.Rules, func(rule values.BindingRule) bool { return slices.Contains(rule.Keys, key) }) {
				t.Errorf("unavailable key %s claimed", key)
			}
		}
		if !slices.ContainsFunc(got.Rules, func(rule values.BindingRule) bool { return slices.Contains(rule.Keys, "F22") && rule.Verb == "list.up" }) {
			t.Error("local-mode override missing")
		}
		if !slices.ContainsFunc(got.Rules, func(rule values.BindingRule) bool { return rule.Class == "digit" }) {
			t.Error("class binding missing")
		}
		if !slices.ContainsFunc(got.Declarations, func(rule values.BindingRule) bool { return rule.Unbind }) {
			t.Error("unbind declaration missing")
		}
		if !slices.ContainsFunc(got.Declarations, func(rule values.BindingRule) bool { return rule.When == "false" }) {
			t.Error("disabled conditional declaration missing")
		}
	}
}

func TestBindingMatrixProjectionSettingsAndLayers(t *testing.T) {
	store, err := data.Open(filepath.Join(t.TempDir(), "matrix-settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := NewPrototype(store, nil)
	layout, params, err := p.bindingMatrixLayout()
	if err != nil {
		t.Fatal(err)
	}
	state := bindingMatrixState{Rules: []values.BindingRule{{Keys: []string{"P"}, Verb: "record.inspect"}, {Keys: []string{"ctrl+a", "x"}, Verb: "record.inspect"}}, View: "free-prefix", Key: "a"}
	matrix := catalog.NewKeyMatrix(state.Rules)
	find := func(board values.KeyboardSpec, key string) (values.KeyboardKey, bool) {
		for _, row := range board.Rows {
			for _, cap := range row.Keys {
				if cap.Key == key {
					return cap, true
				}
			}
		}
		for _, cap := range board.OtherKeys {
			if cap.Key == key {
				return cap, true
			}
		}
		return values.KeyboardKey{}, false
	}
	board := p.projectBindingKeyboard(state, matrix, layout, params, values.BindingRule{})
	if cap, ok := find(board, "P"); !ok || cap.State != "dimmed" {
		t.Fatalf("shifted declaration disappeared: %+v %v", cap, ok)
	}
	state.Modifiers = []string{"shift"}
	board = p.projectBindingKeyboard(state, matrix, layout, params, values.BindingRule{})
	if cap, _ := find(board, "p"); cap.State != "dimmed" || cap.Legend != "P" {
		t.Fatalf("shifted layer: %+v", cap)
	}
	state.Modifiers = []string{"ctrl"}
	board = p.projectBindingKeyboard(state, matrix, layout, params, values.BindingRule{})
	if cap, _ := find(board, "a"); cap.State != "prefix" || cap.Facts["stroke"] != "ctrl+a" {
		t.Fatalf("modified prefix: %+v", cap)
	}

	for _, modifiers := range [][]string{{"alt", "ctrl"}, {"shift", "alt", "ctrl"}} {
		state.Modifiers = modifiers
		board = p.projectBindingKeyboard(state, matrix, layout, params, values.BindingRule{})
		want := "ctrl+alt+a"
		if len(modifiers) == 3 {
			want = "ctrl+alt+shift+a"
		}
		if cap, _ := find(board, "a"); cap.Facts["stroke"] != want {
			t.Fatalf("canonical layer %v: %+v", modifiers, cap)
		}
	}
	setting, err := p.config.Load(values.Ref{Kind: "setting", ID: "bindingMatrix.showModifiers"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = setting.Set("value", false); err != nil {
		t.Fatal(err)
	}
	board = p.projectBindingKeyboard(state, matrix, layout, params, values.BindingRule{})
	if _, ok := find(board, "shift"); ok {
		t.Fatal("modifier opt out not applied")
	}
	if _, err = setting.Set("value", true); err != nil {
		t.Fatal(err)
	}
	board = p.projectBindingKeyboard(state, matrix, layout, params, values.BindingRule{})
	if _, ok := find(board, "shift"); !ok {
		t.Fatal("modifier opt in not applied")
	}
}
