package ui

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func makeChoiceField(name string, count int, selected string) values.Field {
	choices := make([]values.ChoiceOption, 0, count)
	for i := range count {
		v := fmt.Sprintf("opt-%03d", i)
		choices = append(choices, values.ChoiceOption{Value: v, Label: v})
	}
	return values.Field{
		Name:    name,
		Label:   name,
		Kind:    values.FieldChoice,
		Choices: choices,
		Value:   selected,
	}
}

func collectNodeText(n ochazukeui.ViewNode) string {
	text, _ := n.Props["text"].(string)
	for _, child := range n.Children {
		text += "\n" + collectNodeText(child)
	}
	return text
}

func TestFieldPillsInlineThresholdAndDropdownCollapse(t *testing.T) {
	views := NewViewRegistry(nil)

	t.Run("at or below default threshold stays inline pills", func(t *testing.T) {
		for _, count := range []int{5, 6} {
			f := makeChoiceField("layout", count, "opt-001")
			node, err := views.Build("field-pills", values.ViewInput{
				Params: values.Map{"fieldValue": f, "width": 120},
			})
			if err != nil {
				t.Fatalf("count=%d: %v", count, err)
			}
			text := collectNodeText(node)
			if !strings.Contains(text, "● opt-001") || !strings.Contains(text, "○ opt-000") {
				t.Fatalf("count=%d expected inline pills, got %q", count, text)
			}
			if node.Facts["dropdown"] == true {
				t.Fatalf("count=%d unexpectedly collapsed to dropdown: %v", count, node.Facts)
			}
			if node.Facts["optionCount"] != count {
				t.Fatalf("count=%d optionCount=%v", count, node.Facts["optionCount"])
			}
		}
	})

	t.Run("above threshold collapses 110 noun kinds to one-row dropdown trigger", func(t *testing.T) {
		f := makeChoiceField("recordKind", 110, "opt-042")
		node, err := views.Build("field-pills", values.ViewInput{
			Params: values.Map{"fieldValue": f, "width": 100},
		})
		if err != nil {
			t.Fatal(err)
		}
		if node.Kind != ochazukeui.KindText || node.Box.FixedH != 1 {
			t.Fatalf("expected single-row KindText dropdown, got kind=%s fixedH=%d children=%d", node.Kind, node.Box.FixedH, len(node.Children))
		}
		text := collectNodeText(node)
		if !strings.Contains(text, "▾ opt-042") || !strings.Contains(text, "(110)") {
			t.Fatalf("dropdown text = %q, want ▾ opt-042 and (110)", text)
		}
		if strings.Contains(text, "○ ") || strings.Contains(text, "● ") {
			t.Fatalf("dropdown still drew radio dots: %q", text)
		}
		if node.Facts["dropdown"] != true || node.Facts["optionCount"] != 110 || node.Facts["selectedCount"] != 1 {
			t.Fatalf("dropdown facts = %v", node.Facts)
		}
	})

	t.Run("unset choice above threshold shows (none) dropdown trigger", func(t *testing.T) {
		f := makeChoiceField("recordKind", 12, "")
		node, err := views.Build("field-pills", values.ViewInput{
			Params: values.Map{"fieldValue": f, "width": 100},
		})
		if err != nil {
			t.Fatal(err)
		}
		text := collectNodeText(node)
		if !strings.Contains(text, "▾ (none)") || !strings.Contains(text, "(12)") {
			t.Fatalf("unset dropdown text = %q, want ▾ (none) and (12)", text)
		}
		if node.Facts["dropdown"] != true || node.Facts["optionCount"] != 12 || node.Facts["selectedCount"] != 0 {
			t.Fatalf("unset dropdown facts = %v", node.Facts)
		}
	})

	t.Run("maxInlineOptions zero opts out of collapsing", func(t *testing.T) {
		f := makeChoiceField("recordKind", 110, "opt-042")
		node, err := views.Build("field-pills", values.ViewInput{
			Params: values.Map{"fieldValue": f, "width": 100, "maxInlineOptions": 0},
		})
		if err != nil {
			t.Fatal(err)
		}
		text := collectNodeText(node)
		if !strings.Contains(text, "● opt-042") || !strings.Contains(text, "○ ") {
			t.Fatalf("opt-out expected inline pills, got %q", text)
		}
		if node.Facts["dropdown"] == true {
			t.Fatalf("opt-out still set dropdown fact: %v", node.Facts)
		}
	})

	t.Run("ui.inlineOptionsMax setting flows through Show", func(t *testing.T) {
		g := newFakeGraph()
		choices := make([]values.ChoiceOption, 0, 12)
		for i := range 12 {
			v := fmt.Sprintf("kind-%02d", i)
			choices = append(choices, values.ChoiceOption{Value: v, Label: v})
		}
		g.schemas["item"] = values.Schema{
			Kind:  "item",
			Title: "Item",
			Fields: []values.Field{
				{Name: "title", Label: "Title", Kind: values.FieldText},
				{Name: "kind", Label: "Kind", Kind: values.FieldChoice, Choices: choices},
			},
		}
		g.add("template", values.FieldWidgetChoice, values.Map{
			"root": values.Map{"leaf": values.Map{"viewKey": "field-pills", "on": "●", "off": "○", "onTone": "badge.on", "offBadge": false, "maxRows": 3}},
		})
		g.add("item", "i1", values.Map{"title": "One", "kind": "kind-03"})

		findField := func(root ochazukeui.ViewNode, name string) (ochazukeui.ViewNode, bool) {
			var walk func(ochazukeui.ViewNode) (ochazukeui.ViewNode, bool)
			walk = func(n ochazukeui.ViewNode) (ochazukeui.ViewNode, bool) {
				if n.Facts["field"] == name {
					return n, true
				}
				for _, c := range n.Children {
					if found, ok := walk(c); ok {
						return found, true
					}
				}
				return ochazukeui.ViewNode{}, false
			}
			return walk(root)
		}

		// Default (6): 12 options collapse to dropdown.
		rec, err := g.Load(values.Ref{Kind: "item", ID: "i1"})
		if err != nil {
			t.Fatal(err)
		}
		showNode, err := views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"width": 100}})
		if err != nil {
			t.Fatal(err)
		}
		row, ok := findField(showNode, "kind")
		if !ok || len(row.Children) < 2 {
			t.Fatalf("missing kind row on show: %v", ok)
		}
		if row.Children[1].Facts["dropdown"] != true || !strings.Contains(collectNodeText(row.Children[1]), "▾ kind-03") {
			t.Fatalf("default Show did not collapse 12-option choice: facts=%v text=%q", row.Children[1].Facts, collectNodeText(row.Children[1]))
		}

		// Setting ui.inlineOptionsMax=0 disables collapsing.
		g.add("setting", "ui.inlineOptionsMax", values.Map{"key": "ui.inlineOptionsMax", "value": 0})
		showNode, err = views.Build("show", values.ViewInput{Record: &rec, Params: values.Map{"width": 100}})
		if err != nil {
			t.Fatal(err)
		}
		row, ok = findField(showNode, "kind")
		if !ok || len(row.Children) < 2 {
			t.Fatalf("missing kind row after opt-out: %v", ok)
		}
		if row.Children[1].Facts["dropdown"] == true || !strings.Contains(collectNodeText(row.Children[1]), "● kind-03") {
			t.Fatalf("ui.inlineOptionsMax=0 did not disable collapsing: facts=%v text=%q", row.Children[1].Facts, collectNodeText(row.Children[1]))
		}
	})

	t.Run("field-chips stays inline even above threshold", func(t *testing.T) {
		f := makeChoiceField("tags", 10, "")
		f.Kind = values.FieldMulti
		f.Value = []string{"opt-001", "opt-003"}
		node, err := views.Build("field-chips", values.ViewInput{
			Params: values.Map{"fieldValue": f, "width": 120},
		})
		if err != nil {
			t.Fatal(err)
		}
		if node.Facts["dropdown"] == true {
			t.Fatalf("field-chips should not collapse to dropdown: %v", node.Facts)
		}
		if text := collectNodeText(node); !strings.Contains(text, "● opt-001") || !strings.Contains(text, "○ opt-000") {
			t.Fatalf("field-chips expected inline chips, got %q", text)
		}
	})
}
