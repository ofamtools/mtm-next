package ui

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestInlineInteractivePrimitives(t *testing.T) {
	views := NewViewRegistry(NewDecoratorRegistry())
	rec := values.NewRecord(
		values.Ref{Kind: "pipeline.run", ID: "run-7"},
		values.Schema{Kind: "pipeline.run", Title: "Run"},
		values.Map{
			"title":     "Ship auth flow",
			"requireQA": true,
			"docURL":    "https://example.test/runs/run-7",
		},
		nil,
		nil,
	)

	t.Run("primitive.check renders unchecked and checked states with interpolation and actions", func(t *testing.T) {
		unchecked, err := views.Build("primitive.check", values.ViewInput{
			Record: &rec,
			Params: values.Map{
				"label":   "Require QA for {{title}}",
				"checked": false,
				"command": "pipeline.qa.toggle",
				"args":    values.Map{"run": "{{ref}}"},
			},
		})
		if err != nil {
			t.Fatalf("build unchecked: %v", err)
		}
		if unchecked.Kind != ochazukeui.KindText || !unchecked.Focusable {
			t.Fatalf("unchecked node = %+v", unchecked)
		}
		if got := unchecked.Props["text"]; got != "☐ Require QA for Ship auth flow" {
			t.Errorf("unchecked text = %q", got)
		}
		if unchecked.Facts["primitive"] != "check" || unchecked.Facts["checked"] != false {
			t.Errorf("unchecked facts = %+v", unchecked.Facts)
		}
		if len(unchecked.Actions) != 2 || unchecked.Actions[0].Key != "space" || unchecked.Actions[1].Key != "enter" {
			t.Fatalf("unchecked actions = %+v", unchecked.Actions)
		}
		if unchecked.Actions[0].Command != "pipeline.qa.toggle" || unchecked.Actions[0].Args["run"] != "pipeline.run:run-7" {
			t.Errorf("unchecked action payload = %+v", unchecked.Actions[0])
		}

		checked, err := views.Build("primitive.check", values.ViewInput{
			Record: &rec,
			Params: values.Map{
				"checked": "{{requireQA}}",
				"tone":    "accent",
			},
		})
		if err != nil {
			t.Fatalf("build checked: %v", err)
		}
		if got := checked.Props["text"]; got != "☑" {
			t.Errorf("checked bare text = %q, want ☑", got)
		}
		if checked.Tone != "accent" || checked.Facts["checked"] != true {
			t.Errorf("checked tone/facts = %q %+v", checked.Tone, checked.Facts)
		}
		if len(checked.Actions) != 0 {
			t.Errorf("expected no actions without command, got %+v", checked.Actions)
		}
	})

	t.Run("primitive.button renders focusable badge button with glyph and enter action", func(t *testing.T) {
		node, err := views.Build("primitive.button", values.ViewInput{
			Record: &rec,
			Params: values.Map{
				"glyph":   "▶",
				"label":   "Check {{id}}",
				"tone":    "success",
				"command": "pipeline.check",
				"args":    values.Map{"run": "{{ref}}"},
			},
		})
		if err != nil {
			t.Fatalf("build button: %v", err)
		}
		if node.Kind != ochazukeui.KindText || !node.Focusable || node.Tone != "success" {
			t.Fatalf("button node = %+v", node)
		}
		if got := node.Props["text"]; got != "[ ▶ Check run-7 ]" {
			t.Errorf("button text = %q", got)
		}
		if node.Facts["primitive"] != "button" {
			t.Errorf("button facts = %+v", node.Facts)
		}
		runs, ok := node.Props["runs"].([]ochazukeui.InlineRun)
		if !ok || len(runs) != 1 || runs[0].Kind != "badge" || runs[0].Command != "pipeline.check" {
			t.Fatalf("button runs = %+v", node.Props["runs"])
		}
		if len(node.Actions) != 1 || node.Actions[0].Key != "enter" || node.Actions[0].Command != "pipeline.check" || node.Actions[0].Args["run"] != "pipeline.run:run-7" {
			t.Fatalf("button actions = %+v", node.Actions)
		}
	})

	t.Run("primitive.link renders focusable link InlineRun with href and enter action", func(t *testing.T) {
		node, err := views.Build("primitive.link", values.ViewInput{
			Record: &rec,
			Params: values.Map{
				"label":   "Open {{title}}",
				"href":    "{{docURL}}",
				"tone":    "info",
				"command": "route.open",
				"args":    values.Map{"view": "pipeline_workspace", "ref": "{{ref}}"},
			},
		})
		if err != nil {
			t.Fatalf("build link: %v", err)
		}
		if node.Kind != ochazukeui.KindText || !node.Focusable || node.Tone != "info" {
			t.Fatalf("link node = %+v", node)
		}
		if got := node.Props["text"]; got != "Open Ship auth flow" {
			t.Errorf("link text = %q", got)
		}
		if got := node.Props["href"]; got != "https://example.test/runs/run-7" {
			t.Errorf("link href = %q", got)
		}
		if node.Facts["primitive"] != "link" {
			t.Errorf("link facts = %+v", node.Facts)
		}
		runs, ok := node.Props["runs"].([]ochazukeui.InlineRun)
		if !ok || len(runs) != 1 || runs[0].Kind != "link" || runs[0].Href != "https://example.test/runs/run-7" || runs[0].Command != "route.open" {
			t.Fatalf("link runs = %+v", node.Props["runs"])
		}
		if len(node.Actions) != 1 || node.Actions[0].Key != "enter" || node.Actions[0].Command != "route.open" || node.Actions[0].Args["ref"] != "pipeline.run:run-7" {
			t.Fatalf("link actions = %+v", node.Actions)
		}
	})
}
