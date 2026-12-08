package ui

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func sampleGChord() values.Chord {
	return values.Chord{}.Extend("g", nil, map[string]values.LiveBinding{
		"/": {Rule: values.BindingRule{Hint: "search"}},
		"b": {Rule: values.BindingRule{Hint: "query group"}},
		"C": {Rule: values.BindingRule{Hint: "themes and colors"}},
		"f": {Rule: values.BindingRule{Hint: "query filter"}},
		"F": {Rule: values.BindingRule{Hint: "clear filters"}},
		"g": {Rule: values.BindingRule{Hint: "top"}},
		"H": {Rule: values.BindingRule{Hint: "view top"}},
		"i": {Rule: values.BindingRule{Hint: "details"}},
		"L": {Rule: values.BindingRule{Hint: "view bottom"}},
		"n": {Rule: values.BindingRule{Hint: "new terminal"}},
		"p": {Rule: values.BindingRule{Hint: "open pages"}},
		"R": {Rule: values.BindingRule{Hint: "clear query"}},
		"s": {Rule: values.BindingRule{Hint: "query sort"}},
		"t": {Rule: values.BindingRule{Hint: "next page"}},
		"T": {Rule: values.BindingRule{Hint: "previous page"}},
		"v": {Rule: values.BindingRule{Hint: "query visibility"}},
	})
}

func TestChordBarRendersKeysAndLabelsDeterministicallyAt80And120Cols(t *testing.T) {
	_, _, loader, proj := setup(t)
	base, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	chord := sampleGChord()

	for _, tc := range []struct {
		name      string
		w, h      int
		wantPairs []string
		wantMore  bool
	}{
		{
			name:      "80x23",
			w:         80,
			h:         23,
			wantPairs: []string{"g │ ", "/ search", "f query filter", "g top", "i details", "p open pages"},
			wantMore:  true,
		},
		{
			name:      "120x38",
			w:         120,
			h:         38,
			wantPairs: []string{"g │ ", "/ search", "f query filter", "g top", "i details", "p open pages", "t next page", "T previous page", "v query visibility"},
			wantMore:  false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := loader.Mount(base).
				WithSize(values.Size{Width: tc.w, Height: tc.h}).
				WithChord(chord)

			var firstRender string
			for run := range 10 {
				tree := proj.Project(screen)
				node, ok := findNode(tree.Root(), "chord")
				if !ok {
					t.Fatal("projected tree missing chord node")
				}
				runs, ok := node.Props["runs"].([]ochazukeui.InlineRun)
				if !ok || len(runs) == 0 {
					t.Fatalf("chord node missing inline runs: %+v", node.Props)
				}
				plain := renderPlain(t, tree.Root(), tree.FocusID(), tc.w, tc.h)
				if run == 0 {
					firstRender = plain
					t.Logf("rendered chord lines at %s:\n%s", tc.name, chordLines(plain, node.Box.FixedH))
				} else if plain != firstRender {
					t.Fatalf("run %d: chord bar output changed across renders", run)
				}

				tail := chordLines(plain, node.Box.FixedH)
				for _, want := range tc.wantPairs {
					if !strings.Contains(tail, want) {
						t.Errorf("rendered %s chord bar missing %q:\n%s", tc.name, want, tail)
					}
				}
				for _, stub := range []string{"deta", "sear", "clea"} {
					if strings.Contains(tail, stub) && !strings.Contains(tail, "details") && !strings.Contains(tail, "search") && !strings.Contains(tail, "clear") {
						t.Errorf("rendered %s chord bar produced truncated stub %q:\n%s", tc.name, stub, tail)
					}
				}
				if tc.wantMore && !strings.Contains(tail, "+") {
					t.Errorf("rendered %s chord bar missing +N more overflow marker:\n%s", tc.name, tail)
				}
				if !tc.wantMore && strings.Contains(tail, "more") {
					t.Errorf("rendered %s chord bar unexpectedly overflowed:\n%s", tc.name, tail)
				}
			}
		})
	}
}

func chordLines(plain string, rows int) string {
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	if rows <= 0 || rows >= len(lines) {
		return plain
	}
	return strings.Join(lines[len(lines)-rows:], "\n")
}
