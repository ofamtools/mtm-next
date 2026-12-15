package subsystems

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

type extractContextBridgeStub struct{ requests []ContextExtractRequest }

func (b *extractContextBridgeStub) ExtractContext(_ context.Context, req ContextExtractRequest) (ContextExtractResult, error) {
	b.requests = append(b.requests, req)
	return ContextExtractResult{Target: req.Target, DryRun: req.DryRun, Adapter: values.Map{"hydrated": true, "props": values.Map{"body": "Content"}, "relations": []any{values.Map{"key": "relation:link", "relation": "context", "targetKind": "link", "props": values.Map{"url": "https://example.org"}}}, "notes": []string{"Preview note"}}}, nil
}

func TestExtractContextCommandLifecycle(t *testing.T) {
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "extract.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	bridge := &extractContextBridgeStub{}
	p := NewPrototype(store, nil, WithContextBridge(bridge))
	source, err := p.Records().Create("slack.message", values.Map{"body": "Focused message"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "slack.message"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	invoke := func(verb string, args values.Args) {
		t.Helper()
		var err error
		screen, _, _, err = p.Step(screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target)
		if err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
	}
	invoke("record.extractContext", values.Args{"by": "owner"})
	if bridge.requests[0].Target != source.Ref().String() {
		t.Fatal("did not extract focused record")
	}
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "extract_context" {
		t.Fatal("expected reusable overlay")
	}
	_, region := screen.Top().Page().FocusedLeaf()
	if region.LocalMode() != "extract-context" {
		t.Fatalf("mode %s", region.LocalMode())
	}
	if !screen.Top().ExclusiveKeys() {
		t.Fatal("overlay does not isolate bindings")
	}
	for _, subject := range screen.ResponderPath(nil) {
		if page, ok := subject.(values.Page); ok && page.Route().View != "extract_context" {
			t.Fatal("underlying page leaked into responder chain")
		}
	}
	focusedBefore := screen.Top().Page().FocusID()
	var focusErr error
	screen, _, _, focusErr = p.Step(screen, values.KeyEvent{Key: "tab"}, target)
	if focusErr != nil {
		t.Fatal(focusErr)
	}
	if screen.Top().Z() != 1 || screen.Top().Page().FocusID() != focusedBefore {
		t.Fatal("tab escaped the only overlay region")
	}
	frame, err := p.Rendering().Paint(p.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), "Hydrated via adapter") || !strings.Contains(frame.String(), "Props") || !strings.Contains(frame.String(), "Relations") {
		t.Fatalf("missing preview: %s", frame.String())
	}
	invoke("extractContext.toggleItem", values.Args{"key": "prop:body"})
	invoke("extractContext.toggleTagContext", nil)
	invoke("extractContext.toggleDepth", nil)
	last := bridge.requests[len(bridge.requests)-1]
	if last.Depth != 1 || !last.TagContext {
		t.Fatalf("depth/tag lost: %+v", last)
	}
	invoke("extractContext.refresh", nil)
	last = bridge.requests[len(bridge.requests)-1]
	if !last.ForceHydrate {
		t.Fatal("refresh did not force hydration")
	}
	invoke("extractContext.apply", nil)
	last = bridge.requests[len(bridge.requests)-1]
	if last.DryRun || last.Preview == nil || last.ForceHydrate || !last.TagContext || len(last.SelectedKeys) != 2 || last.SelectedKeys[0] != "relation:link" {
		t.Fatalf("apply did not preserve selection/preview: %+v", last)
	}
	if last.ActorID != "owner" {
		t.Fatalf("actor lost: %q", last.ActorID)
	}
	if screen.Top().Z() != 0 {
		t.Fatal("apply did not close overlay")
	}
	invoke("record.extractContext", values.Args{"ref": values.Ref{Kind: "task", ID: "source"}})
	count := len(bridge.requests)
	invoke("page.close", nil)
	if screen.Top().Z() != 0 || len(bridge.requests) != count {
		t.Fatal("cancel wrote or failed to close")
	}
}

func TestExtractContextMCPSelectionAndNounRoundtrip(t *testing.T) {
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "extract.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	cfg, err := config.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bridge := &extractContextBridgeStub{}
	p := NewConfiguredPrototype(store, nil, cfg, WithContextBridge(bridge))
	defer p.DetachConfig()
	noun, err := cfg.Load(values.Ref{Kind: "noun", ID: "slack.message"})
	if err != nil {
		t.Fatal(err)
	}
	schema, ok := decodeCustomSchema(noun)
	if !ok || schema.ContentAdapter == nil || schema.ContentAdapter.Select == nil {
		t.Fatal("inspectable noun lost adapter declaration")
	}
	declaration := extractMap(toValuesMap(schema.ContentAdapter))
	declaration["whenEmptyFields"] = []string{"body", "url"}
	if _, err = noun.Set("contentAdapter", declaration); err != nil {
		t.Fatal(err)
	}
	edited, err := cfg.Load(noun.Ref())
	if err != nil {
		t.Fatal(err)
	}
	editedSchema, ok := decodeCustomSchema(edited)
	if !ok || len(editedSchema.ContentAdapter.WhenEmptyFields) != 2 {
		t.Fatal("adapter edit did not roundtrip")
	}
	for _, selection := range []any{nil, []string{}} {
		args := values.Args{"target": "task:source", "dryRun": true, "selectedKeys": selection}
		mustCallPhase2MCP(t, p.Serving(), serving.CallContext{}, "data.extract", values.Map(args))
		got := bridge.requests[len(bridge.requests)-1]
		if (selection == nil) != (got.SelectedKeys == nil) {
			t.Fatalf("nil/empty distinction lost: %+v", got.SelectedKeys)
		}
	}
}
