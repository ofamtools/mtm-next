package values

import (
	"slices"
	"testing"
)

func TestChordHintsSortedDeterministically(t *testing.T) {
	t.Parallel()
	nextKeys := map[string]LiveBinding{
		"T": {Rule: BindingRule{Hint: "previous page"}},
		"t": {Rule: BindingRule{Hint: "next page"}},
		"p": {Rule: BindingRule{Hint: "open pages"}},
		"F": {Rule: BindingRule{Hint: "clear filters"}},
		"f": {Rule: BindingRule{Hint: "query filter"}},
		"g": {Rule: BindingRule{Hint: "top"}},
		"G": {Rule: BindingRule{Hint: "bottom"}},
		"i": {Rule: BindingRule{Hint: "details"}},
		"/": {Rule: BindingRule{Hint: "search"}},
		"C": {Rule: BindingRule{Hint: "themes and colors"}},
		"b": {Rule: BindingRule{Hint: "query group"}},
	}
	chord := Chord{}.Extend("g", nil, nextKeys)
	wantKeys := []string{"/", "b", "C", "f", "F", "g", "G", "i", "p", "t", "T"}

	for run := range 25 {
		hints := chord.Hints()
		gotKeys := make([]string, len(hints))
		for i, h := range hints {
			gotKeys[i] = h.Key
		}
		if !slices.Equal(gotKeys, wantKeys) {
			t.Fatalf("run %d: Chord.Hints() keys = %v, want %v", run, gotKeys, wantKeys)
		}
	}
}
