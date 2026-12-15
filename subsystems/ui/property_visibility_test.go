package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func detailFilterFixture() values.Record {
	schema := values.Schema{Kind: "example", Fields: []values.Field{
		{Name: "empty", Kind: values.FieldText},
		{Name: "zero", Label: "Zero", Kind: values.FieldNumber},
		{Name: "short", Kind: values.FieldText},
		{Name: "unicodeLabel", Label: "視窗視窗視窗視窗視窗 Long Label", Kind: values.FieldText},
		{Name: "false", Kind: values.FieldBool},
		{Name: "emptySet", Kind: values.FieldList},
		{Name: "emptyMap", Kind: values.FieldObject},
		{Name: "emptyRef", Kind: values.FieldRef},
	}}
	return values.NewRecord(values.Ref{Kind: "example", ID: "one"}, schema, values.Map{
		"empty": "", "zero": 0, "short": "short val", "unicodeLabel": "long val", "false": false,
		"emptySet": []string{}, "emptyMap": values.Map{}, "emptyRef": values.Ref{},
	}, nil, nil)
}

func TestCardBackAndExpansionUseLiveEmptyFilter(t *testing.T) {
	rec := detailFilterFixture()
	views := NewViewRegistry(nil)
	for _, back := range []bool{true, false} {
		nav := values.NewNav("Example", rec.AsSet())
		if back {
			nav = nav.WithCardPage(rec.Ref(), 1)
		} else {
			nav = nav.WithCardExpanded(rec.Ref(), true)
		}
		for _, hideEmpty := range []bool{true, false} {
			params := values.Map{"width": 75, "customTemplates": false}
			if !hideEmpty {
				params["cardBackHideEmpty"] = false // true is the configured default
			}
			node, err := views.Build("cards", values.ViewInput{Nav: &nav, Params: params})
			if err != nil {
				t.Fatal(err)
			}
			card := node.Children[0]
			var hidden, propertyRows, labelEnd int
			for _, row := range card.Children {
				if count, ok := row.Facts["filteredEmptyProperties"].(int); ok {
					if hidden != 0 || len(row.Actions) != 1 || row.Actions[0].Command != "view.switches" {
						t.Fatalf("missing single actionable filter indicator: %+v", row)
					}
					hidden = count
				}
				if !strings.Contains(row.ID, "/prop/") {
					continue
				}
				propertyRows++
				runs := row.Props["runs"].([]ochazukeui.InlineRun)
				current := ansi.StringWidth(runs[0].Text + runs[1].Text)
				if labelEnd != 0 && current != labelEnd {
					t.Fatalf("property values start at differing columns %d, %d", labelEnd, current)
				}
				labelEnd = current
			}
			wantHidden := 0
			if hideEmpty {
				wantHidden = 4
			}
			if hidden != wantHidden || propertyRows != len(rec.DetailFields())-wantHidden {
				t.Fatalf("back=%t hideEmpty=%t: rows=%d, hidden=%d, want hidden=%d", back, hideEmpty, propertyRows, hidden, wantHidden)
			}
			for _, field := range []string{"false", "zero"} {
				if _, ok := findNode(card, card.ID+"/prop/"+field); !ok {
					t.Fatalf("back=%t hideEmpty=%t: lost %s", back, hideEmpty, field)
				}
			}
		}
	}
}

func TestShowEmptyFilterPreservesEditablePropertiesAndColumnAlignment(t *testing.T) {
	rec := detailFilterFixture()
	views := NewViewRegistry(nil)
	fields := rec.DetailFields()
	active := slices.IndexFunc(fields, func(f values.Field) bool { return f.Name == "empty" })
	for _, geometry := range []string{"dossier", "details", "classic", "ledger", "stacked"} {
		for _, hideEmpty := range []bool{true, false} {
			node, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{
				"id": "show", "layout": geometry, "active": active, "width": 38,
				"showHideEmpty": hideEmpty, "showAlignColumns": false,
			}})
			if err != nil {
				t.Fatal(err)
			}
			wantCount := len(fields)
			if hideEmpty {
				wantCount -= 4
			}
			names := node.Props["propertyOrder"].([]string)
			if len(names) != wantCount || !slices.Contains(names, "false") || !slices.Contains(names, "zero") {
				t.Fatalf("%s hideEmpty=%t: property order = %v", geometry, hideEmpty, names)
			}
			footer, hasFooter := findNode(node, "show/empty-properties")
			if hasFooter != hideEmpty || hasFooter && footer.Facts["filteredEmptyProperties"] != 4 {
				t.Fatalf("%s hideEmpty=%t: filter indicator = %+v", geometry, hideEmpty, footer)
			}
			focus := node.Props["focusTarget"].(string)
			if child, ok := findNode(node, focus); !ok || !child.Focusable || child.Facts["selected"] != true {
				t.Fatalf("%s hideEmpty=%t: focus %s misses an editable property", geometry, hideEmpty, focus)
			}
			if geometry != "stacked" {
				short, _ := findNode(node, "show/short/label")
				long, _ := findNode(node, "show/unicodeLabel/label")
				if short.Box.FixedW != long.Box.FixedW || !strings.HasSuffix(long.Props["text"].(string), "…") {
					t.Fatalf("%s hideEmpty=%t: misaligned or untruncated labels", geometry, hideEmpty)
				}
			}
		}
	}

	edit, err := views.Build("edit", values.ViewInput{Record: &rec, Params: values.Map{"showHideEmpty": true}})
	if err != nil {
		t.Fatal(err)
	}
	specs := edit.Props["fields"].([]core.ParamSpec)
	if !slices.ContainsFunc(specs, func(spec core.ParamSpec) bool { return spec.Name == "empty" }) {
		t.Fatalf("edit form failed to expose the empty field: %v", specs)
	}
}
