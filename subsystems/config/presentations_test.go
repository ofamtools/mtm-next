package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

var expectedWorkUserNouns = []string{
	// Work & Planning
	"task", "project", "lane", "queue", "checklist", "checklist_item", "reminder", "refinement", "review_deck",
	// Pipelines & Presets
	"context.preset", "pipeline.phase", "pipeline", "pipeline.config", "pipeline.run", "pipeline.step",
	// Agent & Session
	"pane", "topic", "turn", "run", "decision", "question", "message", "signal", "agent.profile", "agent.role",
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

type batchCountingGraph struct {
	relatedCalls      int
	relatedBatchCalls int
	records           map[values.Ref]values.Record
	edges             map[values.Ref]map[string][]values.Record
	listingFields     map[string][]string
}

func (g *batchCountingGraph) Load(ref values.Ref) (values.Record, error) {
	return g.records[ref], nil
}
func (g *batchCountingGraph) Query(values.QuerySpec) (values.RecordSet, error) {
	return values.NewRecordSet(nil, g), nil
}
func (g *batchCountingGraph) Related(from values.Ref, hop string) ([]values.Record, error) {
	g.relatedCalls++
	return g.edges[from][hop], nil
}
func (g *batchCountingGraph) RelatedBatch(from []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	g.relatedBatchCalls++
	out := make(map[values.Ref]map[string][]values.Record, len(from))
	for _, ref := range from {
		byHop := make(map[string][]values.Record, len(hops))
		for _, hop := range hops {
			byHop[hop] = g.edges[ref][hop]
		}
		out[ref] = byHop
	}
	return out, nil
}
func (g *batchCountingGraph) QueryListingFields(kind string) []string {
	return g.listingFields[kind]
}
func (g *batchCountingGraph) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}
func (g *batchCountingGraph) Rev() int64 { return 1 }

func TestConfigReaderForwardsRelatedBatchAndQueryListingFields(t *testing.T) {
	cfg, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	t1 := values.Ref{Kind: "task", ID: "t1"}
	t2 := values.Ref{Kind: "task", ID: "t2"}
	paneRec := values.NewRecord(values.Ref{Kind: "pane", ID: "p1"}, values.Schema{Kind: "pane"}, values.Map{"title": "Worker"}, nil, nil)
	primary := &batchCountingGraph{
		records: map[values.Ref]values.Record{
			t1: values.NewRecord(t1, values.Schema{Kind: "task"}, values.Map{"title": "One"}, nil, nil),
			t2: values.NewRecord(t2, values.Schema{Kind: "task"}, values.Map{"title": "Two"}, nil, nil),
		},
		edges: map[values.Ref]map[string][]values.Record{
			t1: {"pane": {paneRec}},
			t2: {"pane": {}},
		},
		listingFields: map[string][]string{"task": {"title", "workStatus"}},
	}

	reader := cfg.Over(primary)
	batch, err := values.ReadRelatedBatch(reader, []values.Ref{t1, t2}, []string{"pane"})
	if err != nil {
		t.Fatal(err)
	}
	if primary.relatedBatchCalls != 1 || primary.relatedCalls != 0 {
		t.Fatalf("RelatedBatch calls=%d Related calls=%d, want 1 and 0", primary.relatedBatchCalls, primary.relatedCalls)
	}
	got := batch[t1]["pane"]
	if len(got) != 1 || got[0].Schema().Presentation == nil {
		t.Fatalf("expected presentation-wrapped pane record, got %+v", got)
	}
	if gotFields := values.QueryListingFields(reader, "task"); !reflect.DeepEqual(gotFields, []string{"title", "workStatus"}) {
		t.Fatalf("QueryListingFields = %v, want [title workStatus]", gotFields)
	}
}

func TestConfigPatchCoercesListFieldFromString(t *testing.T) {
	dir := t.TempDir()
	cfg, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ref := values.Ref{Kind: "binding", ID: "terminal|terminal-leader|||q"}
	res, err := cfg.engine.Patch(ref, values.Map{"keys": "d"})
	if err != nil {
		t.Fatal(err)
	}
	var rule values.BindingRule
	raw, err := json.Marshal(res.Record().Raw())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rule); err != nil {
		t.Fatalf("patched binding must unmarshal cleanly into BindingRule: %v", err)
	}
	if !reflect.DeepEqual(rule.Keys, []string{"d"}) {
		t.Fatalf("patched Keys = %#v, want [\"d\"]", rule.Keys)
	}
	reloaded, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := reloaded.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Raw()["keys"].([]any); !ok {
		t.Fatalf("persisted keys type = %T (%#v), want JSON array", loaded.Raw()["keys"], loaded.Raw()["keys"])
	}
}
