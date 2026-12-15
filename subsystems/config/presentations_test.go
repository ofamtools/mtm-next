package config

import (
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

var expectedWorkUserNouns = []string{
	// Work & Planning
	"task", "project", "lane", "queue", "checklist", "checklist_item", "reminder", "refinement", "review_deck",
	// Pipelines & Presets
	"context.preset", "pipeline.phase", "pipeline", "pipeline.config", "pipeline.run", "pipeline.step",
	// Agent & Session
	"pane", "topic", "turn", "run", "question", "message", "signal", "agent.profile", "agent.role",
	// Knowledge & Context
	"document", "note", "context", "capture", "clip", "attachment", "artifact", "command", "ui.page", "tag",
	"link", "snippet", "file.ref", "image", "reference",
	// Code & Infra
	"repo", "branch", "worktree", "pr", "service", "schedule", "commit", "error",
}

var metaSystemNouns = []string{
	"noun", "page", "verb", "binding", "trait", "component", "setting", "mode", "route", "field",
}

func TestDefaultNounPresentationsCoverAllWorkUserNouns(t *testing.T) {
	cfg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	all := cfg.Presentations()
	if len(all) != len(expectedWorkUserNouns) {
		t.Fatalf("loaded %d presentations, want %d", len(all), len(expectedWorkUserNouns))
	}
	seenColors := map[string]string{}
	seenBgs := map[string]string{}
	for _, kind := range expectedWorkUserNouns {
		pres := cfg.Presentation(kind)
		if pres == nil {
			t.Fatalf("missing default presentation for work/user noun %q", kind)
		}
		if pres.Card.Icon == "" {
			t.Errorf("%s: missing card icon", kind)
		}
		if pres.Card.Color != "noun."+kind {
			t.Errorf("%s: card.color = %q, want %q", kind, pres.Card.Color, "noun."+kind)
		}
		if pres.Card.BgColor != "noun."+kind+".bg" {
			t.Errorf("%s: card.bgColor = %q, want %q", kind, pres.Card.BgColor, "noun."+kind+".bg")
		}
		if prev, dup := seenColors[pres.Card.Color]; dup {
			t.Errorf("%s duplicates color token %q from %s", kind, pres.Card.Color, prev)
		}
		seenColors[pres.Card.Color] = kind
		if prev, dup := seenBgs[pres.Card.BgColor]; dup {
			t.Errorf("%s duplicates bgColor token %q from %s", kind, pres.Card.BgColor, prev)
		}
		seenBgs[pres.Card.BgColor] = kind
		if len(pres.Card.Faces) == 0 {
			t.Errorf("%s: missing back face spec", kind)
		}
		if pres.Show.Hero.TitleField == "" {
			t.Errorf("%s: missing show hero titleField", kind)
		}
	}
	for _, meta := range metaSystemNouns {
		if cfg.Presentation(meta) != nil {
			t.Errorf("meta/system noun %q should not have a default work presentation", meta)
		}
	}
}

func TestUserOverrideAndInlineNounPresentation(t *testing.T) {
	dir := t.TempDir()
	override := `{
  "task": {
    "card": {
      "icon": "★",
      "color": "#ff6600",
      "bgColor": "236",
      "eyebrowFields": ["workStatus"],
      "previewField": "description"
    }
  }
}`
	if err := os.WriteFile(filepath.Join(dir, nounPresentationsFile), []byte(override), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	taskPres := cfg.Presentation("task")
	if taskPres == nil || taskPres.Card.Icon != "★" || taskPres.Card.Color != "#ff6600" || taskPres.Card.BgColor != "236" {
		t.Fatalf("user override did not apply: %+v", taskPres)
	}

	// Inline presentation on a custom noun record goes through the exact same pipeline.
	if _, err := cfg.Create("noun", values.Map{
		"kind":  "widget",
		"title": "Widget",
		"presentation": values.Map{
			"card": values.Map{
				"icon":  "⚙",
				"color": "208",
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	widgetPres := cfg.Presentation("widget")
	if widgetPres == nil || widgetPres.Card.Icon != "⚙" || widgetPres.Card.Color != "208" {
		t.Fatalf("inline noun presentation not synced: %+v", widgetPres)
	}
}
