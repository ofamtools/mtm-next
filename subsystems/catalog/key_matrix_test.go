package catalog

import (
	"ofam.dev/mtm-next/subsystems/values"
	"reflect"
	"testing"
)

func TestKeyMatrixPrefixesAlternativesAndCombos(t *testing.T) {
	rules := []values.BindingRule{
		{Keys: []string{"g", "g", "p"}, Verb: "record.open", When: "facts.selected"},
		{Keys: []string{"g", "g", "p"}, Verb: "record.open", When: "!facts.selected"},
		{Keys: []string{"ctrl+p"}, Verb: "record.open"},
		{Keys: []string{"x", "P"}, Verb: "record.open"},
	}
	layout := values.KeyboardSpec{Rows: []values.KeyboardRow{{Keys: []values.KeyboardKey{{Key: "p", ShiftedKey: "P"}}}}}
	m := NewKeyMatrix(rules)
	rules[0].Keys[0] = "changed"
	layer := m.Layer([]string{"g"})
	if len(layer) != 1 || layer[0].Key != "g" || !reflect.DeepEqual(layer[0].Children, []string{"p"}) {
		t.Fatalf("layer: %+v", layer)
	}
	if got := m.Alternatives("record.open"); len(got) != 4 {
		t.Fatalf("alternatives=%d", len(got))
	}
	for key, want := range map[string]int{"p": 4, "ctrl": 1, "shift": 1, "g": 2} {
		if got := len(m.Combos(key, layout)); got != want {
			t.Fatalf("combos %s=%d want %d", key, got, want)
		}
	}
	if got := StrokeKeys("ctrl+P", layout); !reflect.DeepEqual(got, []string{"ctrl", "shift", "p"}) {
		t.Fatal(got)
	}
}
